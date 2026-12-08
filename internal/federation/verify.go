package federation

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/go-jose/go-jose/v4"

	"code.kilantis.com/ordos-board/internal/access"
)

// clockSkew bounds how far apart this server's clock and the token issuer's
// may disagree, applied to exp, iat and nbf alike.
const clockSkew = 60 * time.Second

// maxTokenBytes bounds the compact token itself, before it is parsed: an
// oversized bearer header is refused rather than base64-decoded.
const maxTokenBytes = 64 * 1024

// Verify checks an external token and resolves its current roles and permissions.
func (v *Verifier) Verify(ctx context.Context, token string, now time.Time) (access.Caller, error) {
	if len(token) > maxTokenBytes {
		return access.Caller{}, access.ErrCredentials
	}
	parsed, err := jose.ParseSigned(token, allowedAlgorithms)
	if err != nil || len(parsed.Signatures) != 1 {
		return access.Caller{}, access.ErrCredentials
	}
	header := parsed.Signatures[0].Protected

	// The unverified issuer selects configuration; signature verification follows.
	unverifiedIssuer, ok := unverifiedIssuerOf(parsed)
	if !ok {
		return access.Caller{}, access.ErrCredentials
	}
	federationInfo, err := v.accounts.GetFederationByIssuer(ctx, unverifiedIssuer)
	if errors.Is(err, access.ErrNoFederation) {
		return access.Caller{}, access.ErrCredentials
	}
	if err != nil {
		return access.Caller{}, err
	}
	if !federationInfo.Enabled {
		return access.Caller{}, access.ErrCredentials
	}

	keys, err := v.keysFor(ctx, federationInfo, header.KeyID)
	if err != nil {
		return access.Caller{}, access.ErrCredentials
	}
	key, found := keys[header.KeyID]
	if !found || (key.Algorithm != "" && key.Algorithm != header.Algorithm) {
		return access.Caller{}, access.ErrCredentials
	}

	// Verify the signature before anything in the payload is trusted.
	payload, err := parsed.Verify(key.Key)
	if err != nil {
		return access.Caller{}, access.ErrCredentials
	}

	claims, err := decodeClaims(payload)
	if err != nil {
		return access.Caller{}, access.ErrCredentials
	}

	issuer, _ := claims["iss"].(string)
	if issuer == "" || issuer != federationInfo.Issuer {
		return access.Caller{}, access.ErrCredentials
	}
	if !audienceMatches(claims["aud"], federationInfo.Audiences) {
		return access.Caller{}, access.ErrCredentials
	}
	expires, ok := numericClaim(claims["exp"])
	if !ok || now.Add(-clockSkew).Unix() >= expires {
		return access.Caller{}, access.ErrCredentials
	}
	for _, name := range []string{"iat", "nbf"} {
		if value, present := claims[name]; present {
			at, valid := numericClaim(value)
			if !valid || at > now.Add(clockSkew).Unix() {
				return access.Caller{}, access.ErrCredentials
			}
		}
	}

	resolved, subject, err := resolveIdentity(claims, federationInfo.Attributes)
	if err != nil {
		return access.Caller{}, access.ErrCredentials
	}

	// ErrCredentials passes through; a store failure is not the caller's.
	roles, permissions, err := v.accounts.ResolveFederation(ctx, federationInfo, resolved)
	if err != nil {
		return access.Caller{}, err
	}

	callerID := access.Principal{
		Kind: access.PrincipalFederation, ID: federationInfo.ID,
		Attribute: access.SubjectAttribute, Value: subject,
	}.String()

	return access.Caller{
		ID: callerID, Kind: access.OfService, Roles: roles, Permissions: permissions,
		AuthMethod: access.ByFederation,
	}, nil
}

// unverifiedIssuerOf selects the configured issuer without granting authority.
func unverifiedIssuerOf(parsed *jose.JSONWebSignature) (string, bool) {
	payload := parsed.UnsafePayloadWithoutVerification()
	if len(payload) > maxClaimBytes {
		return "", false
	}
	var partial struct {
		Issuer string `json:"iss"`
	}
	if err := json.Unmarshal(payload, &partial); err != nil {
		return "", false
	}
	return partial.Issuer, partial.Issuer != ""
}

// numericClaim reads a numeric claim decoded via json.Decoder.UseNumber.
func numericClaim(value any) (int64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	asFloat, err := number.Float64()
	if err != nil || math.IsInf(asFloat, 0) || math.IsNaN(asFloat) || asFloat < math.MinInt64 || asFloat >= math.MaxInt64 {
		return 0, false
	}
	return int64(asFloat), true
}

// audienceMatches reports whether aud (a string or a JSON array of strings,
// per the JWT spec) intersects the federation's configured audiences.
func audienceMatches(aud any, configured []string) bool {
	switch value := aud.(type) {
	case string:
		return slices.Contains(configured, value)
	case []any:
		for _, one := range value {
			if text, ok := one.(string); ok && slices.Contains(configured, text) {
				return true
			}
		}
	}
	return false
}
