package access_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
)

const audience = "https://ordos-board.example.net"

func credentials(t *testing.T) (access.ServiceCredentials, string) {
	t.Helper()
	private, public, err := access.GenerateServiceCredentials("ordos", "2026-key")
	if err != nil {
		t.Fatalf("generating service credentials: %v", err)
	}
	return private, public
}

func publicKey(t *testing.T, encoded string) []byte {
	t.Helper()
	key, err := access.ParseServicePublicKey(encoded)
	if err != nil {
		t.Fatalf("reading the public key: %v", err)
	}
	return key
}

func TestAssertionProvesPossessionOfTheKey(t *testing.T) {
	private, public := credentials(t)
	now := time.Now()
	assertion, err := private.Assertion(audience, now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	claims, keyID, err := access.ReadServiceAssertion(assertion)
	if err != nil {
		t.Fatalf("reading the assertion: %v", err)
	}
	if keyID != "2026-key" || claims.Subject != "ordos" {
		t.Errorf("assertion names %s/%s, want ordos/2026-key", claims.Subject, keyID)
	}
	verified, err := access.VerifyServiceAssertion(assertion, audience, publicKey(t, public), now)
	if err != nil {
		t.Fatalf("verifying the assertion: %v", err)
	}
	if verified.ID == "" {
		t.Error("a verified assertion has no unique identifier to record")
	}
}

func TestAssertionIsRefusedOutsideItsAudienceAndWindow(t *testing.T) {
	private, public := credentials(t)
	now := time.Now()
	assertion, err := private.Assertion(audience, now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	key := publicKey(t, public)

	// Addressed to another server: a captured assertion must not open a session
	// on a board it was never meant for.
	if _, err := access.VerifyServiceAssertion(assertion, "https://other.example.net", key, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an assertion for another audience was accepted: %v", err)
	}
	if _, err := access.VerifyServiceAssertion(assertion, audience, key, now.Add(2*time.Minute)); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an expired assertion was accepted: %v", err)
	}
	// A clock far behind the server's would otherwise widen the window.
	if _, err := access.VerifyServiceAssertion(assertion, audience, key, now.Add(-5*time.Minute)); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an assertion issued in the future was accepted: %v", err)
	}
}

func TestAssertionIsRefusedForAnotherKey(t *testing.T) {
	private, _ := credentials(t)
	_, otherPublic := credentials(t)
	now := time.Now()
	assertion, err := private.Assertion(audience, now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	if _, err := access.VerifyServiceAssertion(assertion, audience, publicKey(t, otherPublic), now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an assertion verified against another account's key: %v", err)
	}
}

func TestTamperedAssertionsAreRefused(t *testing.T) {
	private, public := credentials(t)
	now := time.Now()
	assertion, err := private.Assertion(audience, now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	key := publicKey(t, public)
	header, rest, _ := strings.Cut(assertion, ".")
	body, signature, _ := strings.Cut(rest, ".")

	changed, err := json.Marshal(access.ServiceAssertion{
		Subject: "somebody-else", Audience: audience,
		IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Minute).Unix(), ID: "replaced",
	})
	if err != nil {
		t.Fatalf("building the replaced claims: %v", err)
	}
	encoding := base64.RawURLEncoding
	for name, presented := range map[string]string{
		"replaced claims":  header + "." + encoding.EncodeToString(changed) + "." + signature,
		"missing parts":    header + "." + body,
		"extra part":       assertion + "." + signature,
		"empty assertion":  "",
		"not base64":       "@@@." + body + "." + signature,
		"padded signature": header + "." + body + "." + signature + "=",
	} {
		if _, err := access.VerifyServiceAssertion(presented, audience, key, now); !errors.Is(err, access.ErrCredentials) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
}

// Two readers must not be able to disagree about who signed an assertion or
// which server it addresses, so a repeated field is refused rather than
// resolved by taking one of the two values.
func TestRepeatedClaimsAreRefused(t *testing.T) {
	private, _ := credentials(t)
	now := time.Now()
	assertion, err := private.Assertion(audience, now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	header, rest, _ := strings.Cut(assertion, ".")
	_, signature, _ := strings.Cut(rest, ".")
	encoding := base64.RawURLEncoding
	repeated := []byte(`{"sub":"ordos","sub":"root","aud":"` + audience + `","iat":0,"exp":0,"jti":"one"}`)
	presented := header + "." + encoding.EncodeToString(repeated) + "." + signature
	if _, _, err := access.ReadServiceAssertion(presented); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an assertion naming the same claim twice was accepted: %v", err)
	}
}

func TestPublicKeysAreOneEd25519Block(t *testing.T) {
	_, public := credentials(t)
	if _, err := access.ParseServicePublicKey(public + public); err == nil {
		t.Error("two concatenated keys were accepted as one")
	}
	if _, err := access.ParseServicePublicKey("not a key"); err == nil {
		t.Error("text that is not a key was accepted")
	}
	if _, err := access.ParseServicePublicKey(""); err == nil {
		t.Error("an empty key was accepted")
	}
}

func TestAssertionNeedsAnAccountAndAudience(t *testing.T) {
	private, _ := credentials(t)
	if _, err := private.Assertion("", time.Now()); err == nil {
		t.Error("an assertion was signed without an audience")
	}
	incomplete := access.ServiceCredentials{PrivateKey: private.PrivateKey}
	if _, err := incomplete.Assertion(audience, time.Now()); err == nil {
		t.Error("an assertion was signed without an account")
	}
	invalid := access.ServiceCredentials{Account: "ordos", KeyID: "k", PrivateKey: "not a key"}
	if _, err := invalid.Assertion(audience, time.Now()); err == nil {
		t.Error("an assertion was signed with material that is not a key")
	}
}
