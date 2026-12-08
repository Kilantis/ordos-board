package calls

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
)

// The token a federation call presents is verified by the receiver alone. What
// it says, what signed it and how long it lasts is the whole contract, so these
// read the token the way that receiver does.

const boardOrigin = "https://ordos-board.example.net"

func federationCall() Call {
	return Call{
		ID: "start-coding", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: "https://ordos.example.net/api/v1/runs", Authentication: AsFederation,
		Audience: "https://ordos.example.net", Enabled: true,
	}
}

// signed returns the header and claims of a token, after checking its signature
// against the key that is published for it.
func signed(t *testing.T, token, publicKey string) (map[string]any, map[string]any) {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("the token has %d parts, want three", len(parts))
	}
	key, err := access.ParseServicePublicKey(publicKey)
	if err != nil {
		t.Fatalf("reading the published key: %v", err)
	}
	signature, err := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	if err != nil {
		t.Fatalf("reading the signature: %v", err)
	}
	if !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), signature) {
		t.Fatal("the published key does not verify the token")
	}
	read := func(part string) map[string]any {
		raw, err := base64.RawURLEncoding.Strict().DecodeString(part)
		if err != nil {
			t.Fatalf("reading a token part: %v", err)
		}
		var into map[string]any
		if err := json.Unmarshal(raw, &into); err != nil {
			t.Fatalf("reading a token part: %v", err)
		}
		return into
	}
	return read(parts[0]), read(parts[1])
}

func TestFederationTokenSaysWhoSentItAndWhatFor(t *testing.T) {
	credentials, publicKey, err := access.GenerateServiceCredentials("ordos-board", "key-1")
	if err != nil {
		t.Fatalf("generating the board's key: %v", err)
	}
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	token, err := federationToken(credentials, boardOrigin, federationCall(), now)
	if err != nil {
		t.Fatalf("signing the token: %v", err)
	}
	header, claims := signed(t, token, publicKey)
	if header["alg"] != "EdDSA" || header["typ"] != "JWT" || header["kid"] != "key-1" {
		t.Errorf("the header is %v, want an EdDSA JWT naming key-1", header)
	}
	for field, want := range map[string]any{
		"iss": boardOrigin, "sub": "ordos-board", "aud": "https://ordos.example.net",
		"call": "start-coding", "trigger": "coding",
		"iat": float64(now.Unix()), "exp": float64(now.Add(5 * time.Minute).Unix()),
	} {
		if claims[field] != want {
			t.Errorf("%s is %v, want %v", field, claims[field], want)
		}
	}
	if id, _ := claims["jti"].(string); id == "" {
		t.Error("the token has no jti")
	}
}

// Two tokens of the same call must not be one another: a receiver rejecting a
// replayed jti would otherwise reject the next delivery.
func TestEachFederationTokenIsItsOwn(t *testing.T) {
	credentials, publicKey, err := access.GenerateServiceCredentials("ordos-board", "key-1")
	if err != nil {
		t.Fatalf("generating the board's key: %v", err)
	}
	now := time.Now()
	first, err := federationToken(credentials, boardOrigin, federationCall(), now)
	if err != nil {
		t.Fatalf("signing the first token: %v", err)
	}
	second, err := federationToken(credentials, boardOrigin, federationCall(), now)
	if err != nil {
		t.Fatalf("signing the second token: %v", err)
	}
	_, one := signed(t, first, publicKey)
	_, two := signed(t, second, publicKey)
	if one["jti"] == two["jti"] {
		t.Errorf("both tokens carry the jti %v", one["jti"])
	}
}

// A captured token is worth having until it expires, so the window it is signed
// with is the only thing bounding it.
func TestFederationTokenExpiresWithinFiveMinutes(t *testing.T) {
	credentials, publicKey, err := access.GenerateServiceCredentials("ordos-board", "key-1")
	if err != nil {
		t.Fatalf("generating the board's key: %v", err)
	}
	now := time.Now()
	token, err := federationToken(credentials, boardOrigin, federationCall(), now)
	if err != nil {
		t.Fatalf("signing the token: %v", err)
	}
	_, claims := signed(t, token, publicKey)
	issued, expires := claims["iat"].(float64), claims["exp"].(float64)
	if window := time.Duration(expires-issued) * time.Second; window <= 0 || window > 5*time.Minute {
		t.Errorf("the token lasts %s, want at most five minutes", window)
	}
}

// The issuer is where the receiver fetches the keys. Anything but an HTTPS
// origin could be answered by somebody else, so nothing is signed for it.
func TestFederationTokenRefusesAnIssuerAVerifierCannotTrust(t *testing.T) {
	credentials, _, err := access.GenerateServiceCredentials("ordos-board", "key-1")
	if err != nil {
		t.Fatalf("generating the board's key: %v", err)
	}
	for _, origin := range []string{
		"", "http://ordos-board.example.net", "ordos-board.example.net", "https://",
		"https://user:secret@ordos-board.example.net", "https://ordos-board.example.net/board",
	} {
		if _, err := federationToken(credentials, origin, federationCall(), time.Now()); !errors.Is(err, ErrIssuer) {
			t.Errorf("issuer %q was signed for: %v", origin, err)
		}
	}
}

// Without an outgoing key there is nothing to sign with, and sending the call
// unsigned would change who it comes from.
func TestFederationTokenNeedsTheBoardsOwnKey(t *testing.T) {
	if _, err := federationToken(access.ServiceCredentials{}, boardOrigin, federationCall(), time.Now()); !errors.Is(err, ErrNoCredentials) {
		t.Errorf("a token was signed without credentials: %v", err)
	}
}
