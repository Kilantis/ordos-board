//go:build integration

package store_test

import (
	"errors"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
)

// publicKeyOf generates a public key for registration in a test.
func publicKeyOf(t *testing.T, account, keyID string) string {
	t.Helper()
	_, public, err := access.GenerateServiceCredentials(account, keyID)
	if err != nil {
		t.Fatalf("generating credentials: %v", err)
	}
	return public
}

// serviceAccount registers a program and returns credentials it can sign with.
func serviceAccount(t *testing.T, s *store.Store, id, keyID string) access.ServiceCredentials {
	t.Helper()
	identity := access.Identity{ID: id, Kind: access.OfService, Roles: []access.Role{access.RoleIntegration}, Enabled: true}
	if err := s.CreateIdentity(t.Context(), identity, "", time.Now()); err != nil {
		t.Fatalf("creating the service account: %v", err)
	}
	private, public, err := access.GenerateServiceCredentials(id, keyID)
	if err != nil {
		t.Fatalf("generating credentials: %v", err)
	}
	if _, err := s.AddKey(t.Context(), id, keyID, public, time.Now()); err != nil {
		t.Fatalf("registering the public key: %v", err)
	}
	return private
}

func exchange(t *testing.T, s *store.Store, private access.ServiceCredentials, now time.Time) access.Login {
	t.Helper()
	assertion, err := private.Assertion(audience, now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	login, err := s.Exchange(t.Context(), assertion, audience, now)
	if err != nil {
		t.Fatalf("exchanging the assertion: %v", err)
	}
	return login
}

func TestServiceAccountExchangesAnAssertionForAToken(t *testing.T) {
	s := open(t)
	private := serviceAccount(t, s, "ordos", "2026-key")
	login := exchange(t, s, private, time.Now())

	caller, err := s.AuthenticateToken(t.Context(), login.Token, time.Now())
	if err != nil {
		t.Fatalf("authenticating the access token: %v", err)
	}
	if caller.ID != "ordos" || caller.Kind != access.OfService || caller.AuthMethod != access.ByAccessToken {
		t.Errorf("got %+v, want ordos authenticated by an access token", caller)
	}
	if len(caller.Roles) != 1 || caller.Roles[0] != access.RoleIntegration {
		t.Errorf("caller holds %v, want the integration role", caller.Roles)
	}
	if login.CSRF != "" {
		t.Error("a service account was issued a CSRF token it has no use for")
	}
}

// One signature buys one token: an assertion captured on the wire must be
// worthless once the server has admitted it.
func TestAssertionCannotBeReplayed(t *testing.T) {
	s := open(t)
	private := serviceAccount(t, s, "ordos", "2026-key")
	now := time.Now()
	assertion, err := private.Assertion(audience, now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	if _, err := s.Exchange(t.Context(), assertion, audience, now); err != nil {
		t.Fatalf("exchanging the assertion: %v", err)
	}
	if _, err := s.Exchange(t.Context(), assertion, audience, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("replaying the assertion: got %v, want a credential refusal", err)
	}
}

func TestAssertionForAnotherBoardIsRefused(t *testing.T) {
	s := open(t)
	private := serviceAccount(t, s, "ordos", "2026-key")
	now := time.Now()
	assertion, err := private.Assertion("https://another.example.net", now)
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	if _, err := s.Exchange(t.Context(), assertion, audience, now); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an assertion addressed elsewhere was accepted: %v", err)
	}
}

// Rotation is: register the new key, move callers to it, revoke the old one.
// Revoking must also stop the tokens that key already issued.
func TestRevokingAKeyStopsItsTokens(t *testing.T) {
	s := open(t)
	private := serviceAccount(t, s, "ordos", "2026-key")
	login := exchange(t, s, private, time.Now())

	newer, public, err := access.GenerateServiceCredentials("ordos", "2027-key")
	if err != nil {
		t.Fatalf("generating the next key: %v", err)
	}
	if _, err := s.AddKey(t.Context(), "ordos", "2027-key", public, time.Now()); err != nil {
		t.Fatalf("registering the next key: %v", err)
	}
	// Both keys work while the caller is being moved across.
	if _, err := s.AuthenticateToken(t.Context(), login.Token, time.Now()); err != nil {
		t.Errorf("the token issued by the old key stopped working during rotation: %v", err)
	}
	next := exchange(t, s, newer, time.Now())

	if err := s.DeleteKey(t.Context(), "ordos", "2026-key"); err != nil {
		t.Fatalf("revoking the old key: %v", err)
	}
	if _, err := s.AuthenticateToken(t.Context(), login.Token, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a token outlived the key that issued it: %v", err)
	}
	if _, err := s.AuthenticateToken(t.Context(), next.Token, time.Now()); err != nil {
		t.Errorf("revoking one key stopped another key's token: %v", err)
	}
	assertion, err := private.Assertion(audience, time.Now())
	if err != nil {
		t.Fatalf("signing with the revoked key: %v", err)
	}
	if _, err := s.Exchange(t.Context(), assertion, audience, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a revoked key still issued tokens: %v", err)
	}
}

func TestKeyIdentifiersAreNotReused(t *testing.T) {
	s := open(t)
	serviceAccount(t, s, "ordos", "2026-key")
	if _, err := s.AddKey(t.Context(), "ordos", "2026-key", publicKeyOf(t, "ordos", "2026-key"), time.Now()); !errors.Is(err, access.ErrIdentityExists) {
		t.Errorf("registering a key over an existing identifier: got %v, want a conflict", err)
	}
	if _, err := s.AddKey(t.Context(), "nobody", "key", publicKeyOf(t, "nobody", "key"), time.Now()); !errors.Is(err, access.ErrNoIdentity) {
		t.Errorf("registering a key for an unknown account: got %v, want not found", err)
	}
	if _, err := s.AddKey(t.Context(), "ordos", "key", "not a key", time.Now()); !errors.Is(err, access.ErrInvalidIdentity) {
		t.Errorf("registering material that is not a key: got %v, want an invalid account", err)
	}
}

func TestDisabledServiceAccountCannotExchangeOrCall(t *testing.T) {
	s := open(t)
	private := serviceAccount(t, s, "ordos", "2026-key")
	login := exchange(t, s, private, time.Now())

	disabled := access.Identity{ID: "ordos", Kind: access.OfService, Roles: []access.Role{access.RoleIntegration}, Enabled: false}
	if err := s.UpdateIdentity(t.Context(), disabled, "", time.Now()); err != nil {
		t.Fatalf("disabling the service account: %v", err)
	}
	if _, err := s.AuthenticateToken(t.Context(), login.Token, time.Now()); err == nil {
		t.Error("a disabled service account kept a working token")
	}
	assertion, err := private.Assertion(audience, time.Now())
	if err != nil {
		t.Fatalf("signing the assertion: %v", err)
	}
	if _, err := s.Exchange(t.Context(), assertion, audience, time.Now()); err == nil {
		t.Error("a disabled service account obtained a token")
	}
}

// The two credentials are stored together but are not interchangeable: a
// session cookie is not a bearer token, and an access token has no CSRF token.
func TestCredentialsAreNotInterchangeable(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	session := signIn(t, s, "ana")
	token := exchange(t, s, serviceAccount(t, s, "ordos", "2026-key"), time.Now())

	if _, err := s.AuthenticateToken(t.Context(), session.Token, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a session cookie was accepted as a bearer token: %v", err)
	}
	if _, err := s.AuthenticateSession(t.Context(), token.Token, "", false, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an access token was accepted as a session: %v", err)
	}
}

func TestCredentialsExpire(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	private := serviceAccount(t, s, "ordos", "2026-key")
	now := time.Now()
	session := signIn(t, s, "ana")
	token := exchange(t, s, private, now)

	after := now.Add(store.SessionLifetime + time.Minute)
	if _, err := s.AuthenticateSession(t.Context(), session.Token, session.CSRF, false, after); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an expired session was accepted: %v", err)
	}
	if _, err := s.AuthenticateToken(t.Context(), token.Token, now.Add(store.TokenLifetime+time.Second)); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("an expired access token was accepted: %v", err)
	}
}

func TestRenewingReplacesTheSession(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	login := signIn(t, s, "ana")

	renewed, err := s.RenewSession(t.Context(), login.Session.ID, "ana", time.Now())
	if err != nil {
		t.Fatalf("renewing the session: %v", err)
	}
	if renewed.Token == login.Token {
		t.Error("renewing returned the same credential")
	}
	if _, err := s.AuthenticateSession(t.Context(), login.Token, login.CSRF, false, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("the replaced session still worked: %v", err)
	}
	if _, err := s.AuthenticateSession(t.Context(), renewed.Token, renewed.CSRF, true, time.Now()); err != nil {
		t.Errorf("the renewed session did not work: %v", err)
	}
	// Renewing somebody else's session is not a way to take it over.
	if _, err := s.RenewSession(t.Context(), renewed.Session.ID, "somebody-else", time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("renewing another account's session: got %v, want a refusal", err)
	}
}

func TestSigningOutRevokesOnlyThatSession(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	phone := signIn(t, s, "ana")
	laptop := signIn(t, s, "ana")

	sessions, err := s.ListSessions(t.Context(), "ana", "", 50, time.Now())
	if err != nil {
		t.Fatalf("listing sessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("got %d sessions, want 2", len(sessions))
	}
	if err := s.RevokeSession(t.Context(), phone.Session.ID, "ana"); err != nil {
		t.Fatalf("revoking one session: %v", err)
	}
	if _, err := s.AuthenticateSession(t.Context(), phone.Token, phone.CSRF, false, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("the revoked session still worked: %v", err)
	}
	if _, err := s.AuthenticateSession(t.Context(), laptop.Token, laptop.CSRF, false, time.Now()); err != nil {
		t.Errorf("revoking one session ended another: %v", err)
	}
	// Scoping to the account is what keeps one person from revoking another's.
	administrator(t, s, "beatriz")
	if err := s.RevokeSession(t.Context(), laptop.Session.ID, "beatriz"); !errors.Is(err, access.ErrNoIdentity) {
		t.Errorf("revoking another account's session: got %v, want not found", err)
	}
}

func TestChangingYourPasswordNeedsTheCurrentOneAndEndsEverySession(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	phone := signIn(t, s, "ana")
	laptop := signIn(t, s, "ana")

	if err := s.ChangeOwnPassword(t.Context(), "ana", "not the password", "another long password", time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("changing a password without the current one: got %v, want a refusal", err)
	}
	if err := s.ChangeOwnPassword(t.Context(), "ana", password, "short", time.Now()); !errors.Is(err, access.ErrInvalidIdentity) {
		t.Errorf("accepting a password below the length policy: %v", err)
	}
	if err := s.ChangeOwnPassword(t.Context(), "ana", password, "another long password", time.Now()); err != nil {
		t.Fatalf("changing the password: %v", err)
	}
	for name, credential := range map[string]access.Login{"phone": phone, "laptop": laptop} {
		if _, err := s.AuthenticateSession(t.Context(), credential.Token, credential.CSRF, false, time.Now()); !errors.Is(err, access.ErrCredentials) {
			t.Errorf("the %s session survived a password change: %v", name, err)
		}
	}
	if _, err := s.Login(t.Context(), "ana", "another long password", time.Now()); err != nil {
		t.Errorf("signing in with the new password: %v", err)
	}
	changed, ever, err := s.PasswordChanged(t.Context(), "ana")
	if err != nil || !ever {
		t.Fatalf("reading when the password changed: %v, recorded %t", err, ever)
	}
	if time.Since(changed) > time.Minute {
		t.Errorf("password change recorded at %s", changed)
	}
}

// Recovery is what an operator runs on the server when the last administrator
// is gone. It restores the account and its role, and ends its old sessions.
func TestRecoveringAnAdministrator(t *testing.T) {
	s := open(t)
	if has, err := s.HasAdministrator(t.Context()); err != nil || has {
		t.Fatalf("a new installation reports an administrator: %v, %t", err, has)
	}
	if err := s.RecoverAdministrator(t.Context(), "ana", password, time.Now()); err != nil {
		t.Fatalf("creating the first administrator: %v", err)
	}
	if has, err := s.HasAdministrator(t.Context()); err != nil || !has {
		t.Fatalf("the installation has no administrator after recovery: %v, %t", err, has)
	}
	stale := signIn(t, s, "ana")
	if err := s.RecoverAdministrator(t.Context(), "ana", "a replacement password", time.Now()); err != nil {
		t.Fatalf("recovering the existing administrator: %v", err)
	}
	if _, err := s.AuthenticateSession(t.Context(), stale.Token, stale.CSRF, false, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("recovery left an old session working: %v", err)
	}
	if _, err := s.Login(t.Context(), "ana", "a replacement password", time.Now()); err != nil {
		t.Errorf("signing in after recovery: %v", err)
	}
	// A demoted or disabled account is restored, not only re-passworded.
	administrator(t, s, "beatriz")
	demoted := access.Identity{ID: "ana", Kind: access.OfUser, Roles: []access.Role{access.RoleReader}, Enabled: false}
	if err := s.UpdateIdentity(t.Context(), demoted, "", time.Now()); err != nil {
		t.Fatalf("demoting the account: %v", err)
	}
	if err := s.RecoverAdministrator(t.Context(), "ana", password, time.Now()); err != nil {
		t.Fatalf("recovering a demoted administrator: %v", err)
	}
	identity, err := s.GetIdentity(t.Context(), "ana", access.OfUser)
	if err != nil {
		t.Fatalf("reading the recovered account: %v", err)
	}
	if len(identity.Roles) != 1 || identity.Roles[0] != access.RoleAdmin || !identity.Enabled {
		t.Errorf("recovered account is %v, enabled %t", identity.Roles, identity.Enabled)
	}
}

// The password check costs deliberate CPU time, so it is bounded across every
// account. A refused attempt asks the caller to retry; it locks nobody out.
func TestSignInAdmissionIsBounded(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	now := time.Now()
	busy := false
	for range 20 {
		if _, err := s.Login(t.Context(), "ana", "the wrong password", now); errors.Is(err, access.ErrLoginBusy) {
			busy = true
			break
		}
	}
	if !busy {
		t.Fatal("repeated sign-in attempts at one instant were never refused")
	}
	// Credit returns with time, and the account itself was never locked.
	if _, err := s.Login(t.Context(), "ana", password, now.Add(time.Minute)); err != nil {
		t.Errorf("signing in after the burst: %v", err)
	}
}
