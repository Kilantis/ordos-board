//go:build integration

package federation_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/federation"
)

// issuerServer serves a discovery document and a JWKS over TLS, the way a
// real external identity provider would. Its self-signed certificate is
// exposed as a PEM CA bundle for the federation's ca_bundle field.
type issuerServer struct {
	server *httptest.Server
	kid    string
	public ed25519.PublicKey
	// fetched counts what the verifier asked this issuer for, so a test can
	// state that a token was refused without any work being done for it.
	fetched atomic.Int64
}

func newIssuerServer(t *testing.T, kid string, public ed25519.PublicKey) *issuerServer {
	t.Helper()
	mux := http.NewServeMux()
	one := &issuerServer{kid: kid, public: public}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"issuer":   one.issuer(),
			"jwks_uri": one.issuer() + "/jwks.json",
		})
	})
	mux.HandleFunc("/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: public, KeyID: kid, Use: "sig", Algorithm: "EdDSA"},
		}}
		json.NewEncoder(w).Encode(set)
	})
	one.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one.fetched.Add(1)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(one.server.Close)
	return one
}

func (i *issuerServer) issuer() string { return i.server.URL }

func (i *issuerServer) caBundle() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: i.server.Certificate().Raw}))
}

// openStore builds a fresh store on a real (in-memory) SQLite database, with
// the access schema applied: exactly what the verifier reads federations and
// grants from.
func openStore(t *testing.T) *store.Store {
	t.Helper()
	return store.New(openDatabase(t))
}

func openDatabase(t *testing.T) *db.Database {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	name, schema, err := store.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), name, schema); err != nil {
		t.Fatal(err)
	}
	return database
}

const testAudience = "https://ordos-board.example.net"

func createTestFederation(t *testing.T, s *store.Store, id, issuer, caBundle string, enabled bool) {
	t.Helper()
	info := store.FederationInfo{
		ID: id, Issuer: issuer, Audiences: []string{testAudience}, CABundle: caBundle,
		Attributes: access.AttributeMapping{
			Attributes: []access.Attribute{{Name: "team", Value: "{{team}}"}, {Name: "env", Value: "{{deployment/environment}}"}},
			Subject:    access.Subject{Value: "{{sub}}"},
		},
		Enabled: enabled,
	}
	if err := s.CreateFederation(t.Context(), info, time.Now()); err != nil {
		t.Fatalf("creating the federation: %v", err)
	}
}

func signToken(t *testing.T, private ed25519.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	return signRawPayload(t, private, kid, raw)
}

func signRawPayload(t *testing.T, private ed25519.PrivateKey, kid string, payload []byte) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{
		Algorithm: jose.EdDSA, Key: jose.JSONWebKey{Key: private, KeyID: kid, Algorithm: "EdDSA", Use: "sig"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	compact, err := signed.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return compact
}

func baseClaims(issuer, subject string, now time.Time) map[string]any {
	return map[string]any{
		"iss": issuer, "aud": testAudience, "sub": subject,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"team": "core", "deployment": map[string]any{"environment": "prod"},
	}
}

func TestFederationVerifySucceedsAndMatchesAGrant(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core",
		[]access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}

	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	token := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now))
	caller, err := verifier.Verify(t.Context(), token, now)
	if err != nil {
		t.Fatalf("verifying a valid token: %v", err)
	}
	if len(caller.Roles) != 1 || caller.Roles[0] != access.RoleReader {
		t.Errorf("got roles %v, want [reader]", caller.Roles)
	}
	if caller.AuthMethod != access.ByFederation {
		t.Errorf("got auth method %s, want federation", caller.AuthMethod)
	}
	wantID := "fed:gh:subject:workflow-1"
	if caller.ID != wantID {
		t.Errorf("caller id is %q, want %q", caller.ID, wantID)
	}
}

// Two distinct external identities sharing every named attribute must
// produce distinct Caller.IDs, and both must still match the same
// attribute grant: the caller identity derives from the identity template
// alone, not from the attribute a grant happens to require.
func TestDistinctSubjectsGetDistinctCallerIDsButMatchTheSameGrant(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core",
		[]access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}

	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	first, err := verifier.Verify(t.Context(), signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now)), now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := verifier.Verify(t.Context(), signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-2", now)), now)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Errorf("distinct subjects collapsed into one caller id: %q", first.ID)
	}
	if len(first.Roles) != 1 || len(second.Roles) != 1 || first.Roles[0] != access.RoleReader || second.Roles[0] != access.RoleReader {
		t.Errorf("both callers must still match the team=core grant: %v, %v", first.Roles, second.Roles)
	}
}

// Requiring the rendered identity grants one exact caller, and nobody else
// in the federation, however many attributes they share.
func TestFederationVerifyIdentityGrantMatchesOneCaller(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", access.SubjectAttribute, "workflow-1",
		[]access.Role{access.RoleEditor}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}

	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	caller, err := verifier.Verify(t.Context(), signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now)), now)
	if err != nil {
		t.Fatalf("verifying the bound identity: %v", err)
	}
	if caller.ID != "fed:gh:subject:workflow-1" || len(caller.Roles) != 1 || caller.Roles[0] != access.RoleEditor {
		t.Errorf("got %+v, want the bound identity holding editor", caller)
	}
	// Same team, same env, different identity: nothing matches.
	other := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-2", now))
	if _, err := verifier.Verify(t.Context(), other, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("another identity sharing every attribute: got %v, want a credential refusal", err)
	}
}

// A token satisfying more than one grant's criterion must match all of them
// and union their roles — not just the most specific one.
func TestFederationVerifyUnionsRolesFromEveryMatchedGrant(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	// An identity grant, a team grant and an env grant: a token satisfying
	// all three criteria must match all three at once.
	if _, err := s.CreateGrant(t.Context(), "gh", access.SubjectAttribute, "workflow-1",
		[]access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core",
		[]access.Role{access.RoleEditor}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateGrant(t.Context(), "gh", "env", "prod",
		[]access.Role{access.RoleIntegration}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	// A grant that does not match (wrong env) must contribute nothing.
	if _, err := s.CreateGrant(t.Context(), "gh", "env", "staging",
		[]access.Role{access.RoleAdmin}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}

	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	token := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now)) // team=core, env=prod
	caller, err := verifier.Verify(t.Context(), token, now)
	if err != nil {
		t.Fatalf("verifying: %v", err)
	}
	want := map[access.Role]bool{access.RoleReader: true, access.RoleEditor: true, access.RoleIntegration: true}
	if len(caller.Roles) != len(want) {
		t.Fatalf("got roles %v, want the union of all three matched grants", caller.Roles)
	}
	for _, role := range caller.Roles {
		if !want[role] {
			t.Errorf("unexpected role %s", role)
		}
		delete(want, role)
	}
	if len(want) != 0 {
		t.Errorf("missing roles %v", want)
	}
	if slicesContainRole(caller.Roles, access.RoleAdmin) {
		t.Error("a non-matching grant's role leaked into the result")
	}
}

func slicesContainRole(roles []access.Role, want access.Role) bool {
	for _, role := range roles {
		if role == want {
			return true
		}
	}
	return false
}

func TestFederationVerifyRejectsWrongAudience(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core", []access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	claims := baseClaims(issuer.issuer(), "workflow-1", now)
	claims["aud"] = "https://someone-else.example.net"
	token := signToken(t, private, "kid-1", claims)
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a token with the wrong audience: got %v, want a credential refusal", err)
	}
}

func TestFederationVerifyRejectsUnknownIssuer(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	// No federation created for this issuer at all.
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	token := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now))
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a token from an untrusted issuer: got %v, want a credential refusal", err)
	}
}

func TestFederationVerifyRejectsExpiredToken(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core", []access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	claims := baseClaims(issuer.issuer(), "workflow-1", now.Add(-time.Hour))
	claims["exp"] = now.Add(-5 * time.Minute).Unix()
	token := signToken(t, private, "kid-1", claims)
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an expired token: got %v, want a credential refusal", err)
	}
}

func TestFederationVerifyRejectsADisabledFederation(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), false)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core", []access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	token := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now))
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a token from a disabled federation: got %v, want a credential refusal", err)
	}
}

func TestFederationVerifyRejectsWhenNoGrantMatches(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "payments",
		[]access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	token := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now)) // team=core, not payments
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a token matching no grant: got %v, want a credential refusal", err)
	}
}

// A wrong algorithm (here, an unsigned "none" JWS built by hand) must never
// reach signature verification at all.
func TestFederationVerifyRejectsUnsupportedAlgorithm(t *testing.T) {
	s := openStore(t)
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	header := base64urlJSON(t, map[string]any{"alg": "none", "typ": "JWT"})
	claims := base64urlJSON(t, baseClaims(issuer.issuer(), "workflow-1", now))
	token := header + "." + claims + "."
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an alg=none token: got %v, want a credential refusal", err)
	}
}

// A duplicate top-level claim key is a spoofing vector and must be rejected
// even though the signature over the raw bytes is otherwise valid.
func TestFederationVerifyRejectsDuplicateClaimKeys(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core", []access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	raw := []byte(fmt.Sprintf(
		`{"iss":%q,"iss":"https://attacker.example.net","aud":%q,"sub":"workflow-1","iat":%d,"exp":%d,"team":"core"}`,
		issuer.issuer(), testAudience, now.Unix(), now.Add(5*time.Minute).Unix()))
	token := signRawPayload(t, private, "kid-1", raw)
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a token with a duplicate iss claim: got %v, want a credential refusal", err)
	}
}

// The federation's ca_bundle is what makes a privately-hosted issuer's
// self-signed certificate trusted at all; without it (system roots only)
// the same fetch must fail closed rather than silently skip verification.
func TestFederationVerifyFailsClosedWithoutTheCABundle(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), "" /* no ca bundle */, true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core", []access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	token := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now))
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a self-signed issuer without a trusted ca bundle: got %v, want a credential refusal", err)
	}
}

func base64urlJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func TestFederationRejectsExpiredKeyCache(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "key", public)
	createTestFederation(t, s, "external", issuer.issuer(), issuer.caBundle(), true)
	now := time.Now()
	if _, err := s.CreateGrant(t.Context(), "external", "team", "core", []access.Role{access.RoleReader}, "operator", now); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, func() time.Time { return now })
	token := signToken(t, private, "key", baseClaims(issuer.issuer(), "job", now))
	if _, err := verifier.Verify(t.Context(), token, now); err != nil {
		t.Fatal(err)
	}
	issuer.server.Close()
	now = now.Add(11 * time.Minute)
	token = signToken(t, private, "key", baseClaims(issuer.issuer(), "job", now))
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Fatalf("expired cache with unavailable issuer: %v", err)
	}
}

func TestFederationRejectsMalformedTimes(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "key", public)
	createTestFederation(t, s, "external", issuer.issuer(), issuer.caBundle(), true)
	now := time.Now()
	if _, err := s.CreateGrant(t.Context(), "external", "team", "core", []access.Role{access.RoleReader}, "operator", now); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	for _, claim := range []string{"iat", "nbf", "exp"} {
		t.Run(claim, func(t *testing.T) {
			claims := baseClaims(issuer.issuer(), "job", now)
			claims[claim] = "invalid"
			if _, err := verifier.Verify(t.Context(), signToken(t, private, "key", claims), now); !errors.Is(err, access.ErrCredentials) {
				t.Fatalf("invalid %s accepted: %v", claim, err)
			}
		})
	}
}

// A bearer token is read from an unauthenticated request. An oversized one is
// refused on its size alone: nothing is parsed from it, and the configured
// issuer is not contacted, so a stranger cannot make this server do work by
// sending a large token.
func TestFederationVerifyRefusesAnOversizedTokenWithoutFetchingKeys(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core",
		[]access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, size := range []struct {
		what    string
		padding int
	}{
		{"a payload larger than any claim body", 32 * 1024},
		{"a token larger than any bearer credential", 128 * 1024},
	} {
		t.Run(size.what, func(t *testing.T) {
			verifier := federation.NewVerifier(s, time.Now)
			claims := baseClaims(issuer.issuer(), "workflow-1", now)
			claims["padding"] = strings.Repeat("x", size.padding)
			before := issuer.fetched.Load()
			token := signToken(t, private, "kid-1", claims)
			if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
				t.Errorf("got %v, want a credential refusal", err)
			}
			if fetched := issuer.fetched.Load() - before; fetched != 0 {
				t.Errorf("the issuer was contacted %d times for a token that was never readable", fetched)
			}
		})
	}
}

// A grant conferring no role admits nobody: a caller holding no role has no
// permission to act, and letting one in would create a session that exists
// only to be refused everywhere.
func TestFederationVerifyRejectsAGrantWithoutRoles(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core",
		nil, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	verifier := federation.NewVerifier(s, time.Now)
	now := time.Now()
	token := signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now))
	if _, err := verifier.Verify(t.Context(), token, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a token matching a grant that confers nothing: got %v, want a credential refusal", err)
	}
}

func TestFederationChangeDuringKeyFetchRejectsInFlightToken(t *testing.T) {
	s := openStore(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	fetching, resume := make(chan struct{}), make(chan struct{})
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/jwks.json" {
			close(fetching)
			select {
			case <-resume:
			case <-r.Context().Done():
				return
			}
			json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: public, KeyID: "key", Use: "sig", Algorithm: "EdDSA"}}})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"issuer": server.URL, "jwks_uri": server.URL + "/jwks.json"})
	}))
	defer server.Close()
	var release sync.Once
	defer release.Do(func() { close(resume) })
	bundle := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	createTestFederation(t, s, "external", server.URL, bundle, true)
	now := time.Now()
	if _, err := s.CreateGrant(t.Context(), "external", "team", "core", []access.Role{access.RoleReader}, "admin", now); err != nil {
		t.Fatal(err)
	}
	token := signToken(t, private, "key", baseClaims(server.URL, "job", now))
	verifier := federation.NewVerifier(s, time.Now)
	result := make(chan error, 1)
	go func() { _, err := verifier.Verify(t.Context(), token, now); result <- err }()
	select {
	case <-fetching:
	case <-time.After(3 * time.Second):
		t.Fatal("key fetch did not start")
	}
	info, err := s.GetFederation(t.Context(), "external")
	if err != nil {
		t.Fatal(err)
	}
	info.Enabled = false
	if err := s.UpdateFederation(t.Context(), info, info.ETag, now.Add(time.Second), access.RoleAdmin.Permissions()); err != nil {
		t.Fatal(err)
	}
	release.Do(func() { close(resume) })
	if err := <-result; !errors.Is(err, access.ErrCredentials) {
		t.Fatalf("disabled federation authenticated in-flight token: %v", err)
	}
}

// A store that cannot read the grants is the board's failure, not a refused
// credential: the caller gets a server error rather than a misleading 403.
func TestFederationVerifyReportsStoreFailures(t *testing.T) {
	database := openDatabase(t)
	s := store.New(database)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := newIssuerServer(t, "kid-1", public)
	createTestFederation(t, s, "gh", issuer.issuer(), issuer.caBundle(), true)
	if _, err := s.CreateGrant(t.Context(), "gh", "team", "core",
		[]access.Role{access.RoleReader}, "ana", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := database.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), "UPDATE auth_federation_grants SET roles = 'unreadable'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_, err = federation.NewVerifier(s, time.Now).Verify(t.Context(), signToken(t, private, "kid-1", baseClaims(issuer.issuer(), "workflow-1", now)), now)
	if err == nil || errors.Is(err, access.ErrCredentials) {
		t.Fatalf("store failure reported as %v, want a server error", err)
	}
}

func TestFederationVerifyReportsIssuerLookupFailure(t *testing.T) {
	database := openDatabase(t)
	accounts := store.New(database)
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	token := signToken(t, private, "key", baseClaims("https://issuer.example", "job", now))
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = federation.NewVerifier(accounts, time.Now).Verify(t.Context(), token, now)
	if err == nil || errors.Is(err, access.ErrCredentials) {
		t.Fatalf("issuer lookup failure reported as %v, want a server error", err)
	}
}
