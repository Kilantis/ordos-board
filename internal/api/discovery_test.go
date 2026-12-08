//go:build integration

package api_test

import (
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/configuration"
)

// A server receiving a federation-authenticated call from this board reads the
// token's issuer, fetches these two documents there and verifies the signature
// against the key it finds. Both are read before that server holds any
// credential of this board's, so both answer without one.

// fetchPublic reads a document at the board's root, with no credential at all.
func fetchPublic(t *testing.T, b *board, path string, into any) *http.Response {
	t.Helper()
	answer, err := b.server.Client().Get(b.server.URL + path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	if answer.StatusCode != http.StatusOK {
		t.Fatalf("reading %s: %d %s", path, answer.StatusCode, body)
	}
	if err := json.Unmarshal(body, into); err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return answer
}

// discovery is the metadata a verifier reads at the issuer.
type discovery struct {
	Issuer     string   `json:"issuer"`
	JWKSURI    string   `json:"jwks_uri"`
	Algorithms []string `json:"id_token_signing_alg_values_supported"`
}

func TestDiscoveryPointsAtTheBoardsOwnKeys(t *testing.T) {
	board := serve(t)
	var document discovery
	fetchPublic(t, board, "/.well-known/openid-configuration", &document)
	if document.Issuer != origin {
		t.Errorf("the issuer is %q, want the board's public origin %q", document.Issuer, origin)
	}
	if document.JWKSURI != origin+"/.well-known/jwks.json" {
		t.Errorf("the keys are published at %q", document.JWKSURI)
	}
	if len(document.Algorithms) != 1 || document.Algorithms[0] != "EdDSA" {
		t.Errorf("the document advertises %v, want EdDSA alone", document.Algorithms)
	}
}

// The published key must be the one the board signs with: a verifier that finds
// anything else refuses every call the board makes.
func TestPublishedKeyIsTheOneTheBoardSignsWith(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	var active configuration.Signing
	admin.get(t, "/signingKey").into(t, &active)

	var set jose.JSONWebKeySet
	answer := fetchPublic(t, board, "/.well-known/jwks.json", &set)
	if answer.Header.Get("Cache-Control") == "" {
		t.Error("the key set is published without a cache lifetime")
	}
	published := keysByID(t, set)
	key, found := published[active.KeyID]
	if !found {
		t.Fatalf("the active key %s is not published: %v", active.KeyID, published)
	}
	if key.Algorithm != "EdDSA" || key.Use != "sig" {
		t.Errorf("the key is published as %s/%s, want a signing EdDSA key", key.Algorithm, key.Use)
	}
	if key.PublicKey != active.PublicKey {
		t.Errorf("the published key is not the key the board signs with")
	}
}

func TestRotationPublishesTheReplacementAndRetainsThePreviousKey(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	var active configuration.Signing
	admin.get(t, "/signingKey").into(t, &active)

	board.now = board.now.Add(time.Hour)
	var rotated configuration.Signing
	answer := admin.send(t, request{method: http.MethodPost, path: "/signingKey:rotate", body: map[string]any{"account": "ordos-board"}})
	mustStatus(t, answer, http.StatusOK, "rotate the signing key")
	answer.into(t, &rotated)
	if rotated.KeyID == active.KeyID {
		t.Fatal("rotating did not generate a new key")
	}

	var current configuration.Signing
	admin.get(t, "/signingKey").into(t, &current)
	if current.KeyID != rotated.KeyID {
		t.Errorf("the active key is %s, want the rotated key %s", current.KeyID, rotated.KeyID)
	}

	var set jose.JSONWebKeySet
	fetchPublic(t, board, "/.well-known/jwks.json", &set)
	published := keysByID(t, set)
	if _, found := published[rotated.KeyID]; !found {
		t.Error("the rotated key is not published")
	}
	if _, found := published[active.KeyID]; !found {
		t.Error("a token signed just before the rotation lost the key that verifies it")
	}

	board.now = board.now.Add(6 * time.Minute)
	fetchPublic(t, board, "/.well-known/jwks.json", &set)
	published = keysByID(t, set)
	if _, found := published[active.KeyID]; found {
		t.Error("the replaced key is still published after every token it signed expired")
	}
}

// publishedKey is one key of the set, as a PEM this test can compare with what
// the settings screen reports.
type publishedKey struct {
	KeyID     string
	Algorithm string
	Use       string
	PublicKey string
}

// keysByID reads the published set into comparable keys.
func keysByID(t *testing.T, set jose.JSONWebKeySet) map[string]publishedKey {
	t.Helper()
	keys := map[string]publishedKey{}
	for _, key := range set.Keys {
		public, ok := key.Key.(ed25519.PublicKey)
		if !ok {
			t.Fatalf("the key %s is not an Ed25519 public key", key.KeyID)
		}
		encoded, err := access.EncodeServicePublicKey(public)
		if err != nil {
			t.Fatalf("reading the key %s: %v", key.KeyID, err)
		}
		keys[key.KeyID] = publishedKey{KeyID: key.KeyID, Algorithm: key.Algorithm, Use: key.Use, PublicKey: encoded}
	}
	return keys
}
