//go:build integration

package store_test

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/db"
)

const audience = "https://ordos-board.example.net"

// open returns a store on a real SQLite database. The queries under test use
// constraints and joins that only a database can establish.
func open(t *testing.T) *store.Store {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	name, schema, err := store.Schema()
	if err != nil {
		t.Fatalf("reading the schema: %v", err)
	}
	if err := database.Migrate(t.Context(), name, schema); err != nil {
		t.Fatalf("migrating the schema: %v", err)
	}
	accounts, err := store.NewWithPasswordCost(database, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return accounts
}

const password = "a long enough password"

func administrator(t *testing.T, s *store.Store, id string) {
	t.Helper()
	identity := access.Identity{ID: id, Kind: access.OfUser, Roles: []access.Role{access.RoleAdmin}, Enabled: true}
	if err := s.CreateIdentity(t.Context(), identity, password, time.Now()); err != nil {
		t.Fatalf("creating the administrator %s: %v", id, err)
	}
}

func signIn(t *testing.T, s *store.Store, id string) access.Login {
	t.Helper()
	login, err := s.Login(t.Context(), id, password, time.Now())
	if err != nil {
		t.Fatalf("signing %s in: %v", id, err)
	}
	return login
}

func TestSignedInPersonIsIdentifiedByTheirSession(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	login := signIn(t, s, "ana")

	caller, err := s.AuthenticateSession(t.Context(), login.Token, login.CSRF, true, time.Now())
	if err != nil {
		t.Fatalf("authenticating the session: %v", err)
	}
	if caller.ID != "ana" || len(caller.Roles) != 1 || caller.Roles[0] != access.RoleAdmin || caller.AuthMethod != access.BySession {
		t.Errorf("got %+v, want ana as an administrator with a session", caller)
	}
	if caller.Session != login.Session.ID {
		t.Errorf("caller reports session %s, want %s", caller.Session, login.Session.ID)
	}
}

// A browser attaches its cookie to any request a page makes, so a mutation must
// also carry the token only the interface could have read.
func TestMutationsNeedTheSessionCSRFToken(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	login := signIn(t, s, "ana")

	if _, err := s.AuthenticateSession(t.Context(), login.Token, "", false, time.Now()); err != nil {
		t.Errorf("a read without the CSRF token was refused: %v", err)
	}
	for _, presented := range []string{"", "another-token", login.Session.ID} {
		_, err := s.AuthenticateSession(t.Context(), login.Token, presented, true, time.Now())
		if !errors.Is(err, access.ErrCredentials) {
			t.Errorf("a mutation with CSRF token %q: got %v, want a credential refusal", presented, err)
		}
	}
}

func TestUnknownAccountAndWrongPasswordAreTheSameRefusal(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	for _, attempt := range []struct{ id, password string }{
		{"ana", "the wrong password"},
		{"nobody", password},
		{"", ""},
	} {
		if _, err := s.Login(t.Context(), attempt.id, attempt.password, time.Now()); !errors.Is(err, access.ErrCredentials) {
			t.Errorf("signing in as %q: got %v, want a credential refusal", attempt.id, err)
		}
	}
}

func TestDisabledAccountCannotSignInAndItsSessionsStop(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	administrator(t, s, "remaining")
	login := signIn(t, s, "ana")

	disabled := access.Identity{ID: "ana", Kind: access.OfUser, Roles: []access.Role{access.RoleAdmin}, Enabled: false}
	if err := s.UpdateIdentity(t.Context(), disabled, "", time.Now()); err != nil {
		t.Fatalf("disabling the account: %v", err)
	}
	if _, err := s.AuthenticateSession(t.Context(), login.Token, login.CSRF, false, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a disabled account kept its session: %v", err)
	}
	if _, err := s.Login(t.Context(), "ana", password, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a disabled account signed in: %v", err)
	}
}

// A demoted account must not keep a session opened with more authority.
func TestChangingARoleRevokesTheAccountsSessions(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	administrator(t, s, "remaining")
	login := signIn(t, s, "ana")

	demoted := access.Identity{ID: "ana", Kind: access.OfUser, Roles: []access.Role{access.RoleReader}, Enabled: true}
	if err := s.UpdateIdentity(t.Context(), demoted, "", time.Now()); err != nil {
		t.Fatalf("demoting the account: %v", err)
	}
	if _, err := s.AuthenticateSession(t.Context(), login.Token, login.CSRF, false, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a demoted account kept its session: %v", err)
	}
}

func TestInstallationKeepsAnAdministrator(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")

	if err := s.DeleteIdentity(t.Context(), "ana", access.OfUser); !errors.Is(err, access.ErrLastAdministrator) {
		t.Errorf("deleting the last administrator: got %v, want a refusal", err)
	}
	demoted := access.Identity{ID: "ana", Kind: access.OfUser, Roles: []access.Role{access.RoleEditor}, Enabled: true}
	if err := s.UpdateIdentity(t.Context(), demoted, "", time.Now()); !errors.Is(err, access.ErrLastAdministrator) {
		t.Errorf("demoting the last administrator: got %v, want a refusal", err)
	}
	disabled := access.Identity{ID: "ana", Kind: access.OfUser, Roles: []access.Role{access.RoleAdmin}, Enabled: false}
	if err := s.UpdateIdentity(t.Context(), disabled, "", time.Now()); !errors.Is(err, access.ErrLastAdministrator) {
		t.Errorf("disabling the last administrator: got %v, want a refusal", err)
	}

	// With a second administrator, the same change is allowed, and the refusal
	// then moves to whoever is left administering the installation.
	administrator(t, s, "beatriz")
	if err := s.UpdateIdentity(t.Context(), demoted, "", time.Now()); err != nil {
		t.Errorf("demoting an administrator with another one present: %v", err)
	}
	if err := s.DeleteIdentity(t.Context(), "beatriz", access.OfUser); !errors.Is(err, access.ErrLastAdministrator) {
		t.Errorf("deleting the remaining administrator: got %v, want a refusal", err)
	}
}

func TestAccountsAreCreatedOnceAndListedInOrder(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	if err := s.CreateIdentity(t.Context(), access.Identity{ID: "ana", Kind: access.OfUser, Roles: []access.Role{access.RoleReader}, Enabled: true}, password, time.Now()); !errors.Is(err, access.ErrIdentityExists) {
		t.Errorf("creating an account twice: got %v, want a conflict", err)
	}
	for _, id := range []string{"beatriz", "carla"} {
		administrator(t, s, id)
	}
	page, err := s.ListIdentities(t.Context(), access.OfUser, "", "", 2)
	if err != nil {
		t.Fatalf("listing accounts: %v", err)
	}
	if len(page) != 2 || page[0].ID != "ana" || page[1].ID != "beatriz" {
		t.Fatalf("first page is %v, want ana and beatriz", page)
	}
	next, err := s.ListIdentities(t.Context(), access.OfUser, "", page[1].ID, 2)
	if err != nil {
		t.Fatalf("listing the next page: %v", err)
	}
	if len(next) != 1 || next[0].ID != "carla" {
		t.Errorf("second page is %v, want carla", next)
	}
	if _, err := s.ListIdentities(t.Context(), access.OfUser, "", "", 0); err == nil {
		t.Error("a page size of zero was accepted")
	}
}

// The name filter matches a literal, case-insensitive substring of the id or
// the display name, applied before the page is cut, and never as a LIKE
// wildcard even when the caller's text happens to contain one.
func TestListIdentitiesFiltersByNameBeforePagination(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	if err := s.CreateIdentity(t.Context(), access.Identity{ID: "beatriz", Kind: access.OfUser, Name: "Reader Bob", Enabled: true}, password, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateIdentity(t.Context(), access.Identity{ID: "carla", Kind: access.OfUser, Name: "", Enabled: true}, password, time.Now()); err != nil {
		t.Fatal(err)
	}

	byID, err := s.ListIdentities(t.Context(), access.OfUser, "CARLA", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(byID) != 1 || byID[0].ID != "carla" {
		t.Errorf("matching id %q got %v, want only carla", "CARLA", byID)
	}

	byName, err := s.ListIdentities(t.Context(), access.OfUser, "reader", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(byName) != 1 || byName[0].ID != "beatriz" {
		t.Errorf("matching name %q got %v, want only beatriz", "reader", byName)
	}
}

// A literal underscore or percent sign in the search text must not act as a
// LIKE wildcard: it should match only an account that contains that exact
// character, not any single character in its place.
func TestListIdentitiesNameFilterEscapesLikeWildcards(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	if err := s.CreateIdentity(t.Context(), access.Identity{ID: "b_read", Kind: access.OfUser, Enabled: true}, password, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateIdentity(t.Context(), access.Identity{ID: "bxread", Kind: access.OfUser, Enabled: true}, password, time.Now()); err != nil {
		t.Fatal(err)
	}

	found, err := s.ListIdentities(t.Context(), access.OfUser, "b_read", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].ID != "b_read" {
		t.Errorf("the underscore in %q was treated as a wildcard: got %v", "b_read", found)
	}
}

func TestServiceAccountsUseKeysAndPeopleUsePasswords(t *testing.T) {
	s := open(t)
	program := access.Identity{ID: "ordos", Kind: access.OfService, Roles: []access.Role{access.RoleIntegration}, Enabled: true}
	if err := s.CreateIdentity(t.Context(), program, password, time.Now()); !errors.Is(err, access.ErrInvalidIdentity) {
		t.Errorf("a service account was given a password: %v", err)
	}
	if err := s.CreateIdentity(t.Context(), program, "", time.Now()); err != nil {
		t.Fatalf("creating the service account: %v", err)
	}
	if _, err := s.Login(t.Context(), "ordos", password, time.Now()); !errors.Is(err, access.ErrCredentials) {
		t.Errorf("a service account signed in with a password: %v", err)
	}
	person := access.Identity{ID: "ana", Kind: access.OfUser, Roles: []access.Role{access.RoleReader}, Enabled: true}
	if err := s.CreateIdentity(t.Context(), person, "short", time.Now()); !errors.Is(err, access.ErrInvalidIdentity) {
		t.Errorf("a person was created with a password below the length policy: %v", err)
	}
	if err := s.CreateIdentity(t.Context(), person, password, time.Now()); err != nil {
		t.Fatalf("creating the person: %v", err)
	}
	if _, err := s.AddKey(t.Context(), "ana", "key", publicKeyOf(t, "ana", "key"), time.Now()); !errors.Is(err, access.ErrInvalidIdentity) {
		t.Errorf("a person was given a public key: %v", err)
	}
}

func TestCreateIdentityValidatesRoles(t *testing.T) {
	for _, tc := range []struct {
		name  string
		roles []access.Role
	}{
		{"unknown role", []access.Role{"missing"}},
		{"duplicate role", []access.Role{access.RoleReader, access.RoleReader}},
		{"malformed role name", []access.Role{"bad/role"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := open(t)
			err := s.CreateIdentity(t.Context(), access.Identity{ID: "service", Kind: access.OfService, Enabled: true, Roles: tc.roles}, "", time.Now())
			if !errors.Is(err, access.ErrInvalidIdentity) {
				t.Errorf("invalid roles accepted: %v", err)
			}
			if _, err := s.GetIdentity(t.Context(), "service", access.OfService); !errors.Is(err, access.ErrNoIdentity) {
				t.Errorf("failed creation persisted account: %v", err)
			}
		})
	}
}

func TestOIDCRequiresAnEnabledLocalUser(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	administrator(t, s, "remaining")
	ctx := t.Context()
	login, err := s.LoginOIDC(ctx, "ana", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	caller, err := s.AuthenticateSession(ctx, login.Token, login.CSRF, true, time.Now())
	if err != nil || caller.ID != "ana" || len(caller.Roles) != 1 || caller.Roles[0] != access.RoleAdmin {
		t.Fatalf("unexpected local session: %+v, %v", caller, err)
	}
	if err := s.UpdateIdentity(ctx, access.Identity{ID: "ana", Kind: access.OfUser, Enabled: false}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ana", "unknown"} {
		if _, err := s.LoginOIDC(ctx, id, time.Now()); !errors.Is(err, access.ErrCredentials) {
			t.Errorf("OIDC login for %q: %v", id, err)
		}
	}
}
