package calls

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
)

// Federation calls use short-lived bearer tokens.
const federationLifetime = 5 * time.Minute

// ErrIssuer reports an invalid HTTPS issuer origin.
var ErrIssuer = errors.New("federation calls need the board's public origin to be an https origin")

// federationClaims identifies the sender and configured call.
type federationClaims struct {
	Issuer    string `json:"iss"`
	Subject   string `json:"sub"`
	Audience  string `json:"aud"`
	Call      string `json:"call"`
	Trigger   string `json:"trigger"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
	ID        string `json:"jti"`
}

// federationToken signs one call's token with the board's outgoing key.
func federationToken(credentials access.ServiceCredentials, issuer string, call Call, now time.Time) (string, error) {
	if err := checkIssuer(issuer); err != nil {
		return "", err
	}
	if credentials.Account == "" {
		return "", ErrNoCredentials
	}
	if call.Audience == "" {
		return "", fmt.Errorf("the call %s has no audience to address its token to", call.Name)
	}
	unique := make([]byte, 16)
	if _, err := rand.Read(unique); err != nil {
		return "", err
	}
	return credentials.SignedJWT(federationClaims{
		Issuer:    issuer,
		Subject:   credentials.Account,
		Audience:  call.Audience,
		Call:      call.ID,
		Trigger:   call.Trigger,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(federationLifetime).Unix(),
		ID:        base64.RawURLEncoding.EncodeToString(unique),
	})
}

// checkIssuer requires the origin a verifier can reach the board's discovery
// document and keys on.
func checkIssuer(issuer string) error {
	if !httpsOrigin(issuer) {
		return ErrIssuer
	}
	return nil
}

// httpsOrigin reports whether an address is an https origin: a scheme, a host,
// and nothing else. A trailing slash is accepted; a path, a query, a fragment
// or embedded credentials are not.
func httpsOrigin(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Scheme == "https" && parsed.Host != "" && parsed.User == nil &&
		(parsed.Path == "" || parsed.Path == "/") && parsed.RawQuery == "" && parsed.Fragment == ""
}
