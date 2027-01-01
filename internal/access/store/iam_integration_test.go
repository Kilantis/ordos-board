//go:build integration

package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
)

func TestZeroRoleAccountCanBeCreated(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	identity := access.Identity{ID: "beatriz", Kind: access.OfUser, Roles: []access.Role{}, Enabled: true}
	if err := s.CreateIdentity(t.Context(), identity, password, time.Now()); err != nil {
		t.Fatalf("creating a zero-role account: %v", err)
	}
	found, err := s.GetIdentity(t.Context(), "beatriz", access.OfUser)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Roles) != 0 {
		t.Errorf("got roles %v, want none", found.Roles)
	}
}

func TestCustomRolePermissionsUnionWithBuiltinRoles(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	if err := s.SaveRole(t.Context(), access.Role("release-approver"), []access.Permission{access.RunsGet, access.RunsUpdate}, time.Now(), store.RoleCondition{AllowMissing: true}); err != nil {
		t.Fatalf("saving the custom role: %v", err)
	}
	identity := access.Identity{
		ID: "carla", Kind: access.OfUser,
		Roles: []access.Role{access.RoleReader, access.Role("release-approver")}, Enabled: true,
	}
	if err := s.CreateIdentity(t.Context(), identity, password, time.Now()); err != nil {
		t.Fatalf("creating the account: %v", err)
	}
	login := signIn(t, s, "carla")
	caller, err := s.AuthenticateSession(t.Context(), login.Token, login.CSRF, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []access.Permission{access.IntentsGet, access.RunsGet, access.RunsUpdate} {
		if !slices.Contains(caller.Permissions, want) {
			t.Errorf("caller is missing %s from the union of reader and release-approver", want)
		}
	}
	if slices.Contains(caller.Permissions, access.IAMUsersDelete) {
		t.Error("caller holds a permission neither role grants")
	}
}

func TestLastAdministratorGuardCoversACustomAdminEquivalentRole(t *testing.T) {
	s := open(t)
	if err := s.SaveRole(t.Context(), access.Role("super"), []access.Permission{access.IAMUsersUpdate, access.IAMUsersDelete}, time.Now(), store.RoleCondition{AllowMissing: true}); err != nil {
		t.Fatalf("saving the custom role: %v", err)
	}
	identity := access.Identity{ID: "dora", Kind: access.OfUser, Roles: []access.Role{access.Role("super")}, Enabled: true}
	if err := s.CreateIdentity(t.Context(), identity, password, time.Now()); err != nil {
		t.Fatalf("creating the account: %v", err)
	}
	if err := s.DeleteIdentity(t.Context(), "dora", access.OfUser); !errors.Is(err, access.ErrLastAdministrator) {
		t.Errorf("deleting the sole custom-role administrator: got %v, want a refusal", err)
	}
	demoted := access.Identity{ID: "dora", Kind: access.OfUser, Roles: []access.Role{access.RoleReader}, Enabled: true}
	if err := s.UpdateIdentity(t.Context(), demoted, "", time.Now()); !errors.Is(err, access.ErrLastAdministrator) {
		t.Errorf("demoting the sole custom-role administrator: got %v, want a refusal", err)
	}
	if err := s.SaveRole(t.Context(), "super", []access.Permission{access.IAMUsersUpdate}, time.Now(), store.RoleCondition{AllowMissing: true}); !errors.Is(err, access.ErrLastAdministrator) {
		t.Fatalf("removing last administrator permissions: %v", err)
	}
	// With a builtin admin present too, the guard moves on.
	administrator(t, s, "elena")
	if err := s.UpdateIdentity(t.Context(), demoted, "", time.Now()); err != nil {
		t.Errorf("demoting a custom-role administrator with a builtin one present: %v", err)
	}
}

func TestCustomRoleCRUDAndLastAdminReferenceGuard(t *testing.T) {
	s := open(t)
	administrator(t, s, "ana")
	if err := s.SaveRole(t.Context(), access.Role("release-approver"), []access.Permission{access.RunsGet}, time.Now(), store.RoleCondition{AllowMissing: true}); err != nil {
		t.Fatal(err)
	}
	found, err := s.GetRole(t.Context(), access.Role("release-approver"))
	if err != nil {
		t.Fatal(err)
	}
	if found.Builtin || len(found.Permissions) != 1 || found.Permissions[0] != access.RunsGet {
		t.Errorf("got %+v", found)
	}
	// A builtin name cannot be created or replaced as a custom role.
	if err := s.SaveRole(t.Context(), access.RoleAdmin, []access.Permission{access.RunsGet}, time.Now(), store.RoleCondition{AllowMissing: true}); !errors.Is(err, access.ErrBuiltinRole) {
		t.Errorf("replacing a builtin role: got %v, want a refusal", err)
	}
	if err := s.DeleteRole(t.Context(), access.RoleAdmin, ""); !errors.Is(err, access.ErrBuiltinRole) {
		t.Errorf("deleting a builtin role: got %v, want a refusal", err)
	}
	// Referenced by an identity: delete refused.
	identity := access.Identity{ID: "fay", Kind: access.OfUser, Roles: []access.Role{access.Role("release-approver")}, Enabled: true}
	if err := s.CreateIdentity(t.Context(), identity, password, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRole(t.Context(), access.Role("release-approver"), found.ETag()); !errors.Is(err, access.ErrRoleInUse) {
		t.Errorf("deleting a role an identity references: got %v, want a refusal", err)
	}
	// Once nothing references it, delete succeeds.
	identity.Roles = []access.Role{}
	if err := s.UpdateIdentity(t.Context(), identity, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteRole(t.Context(), access.Role("release-approver"), found.ETag()); err != nil {
		t.Errorf("deleting an unreferenced role: %v", err)
	}
}

func TestFederationTrustUpdateChecksCurrentGrantPermissions(t *testing.T) {
	s := open(t)
	now := time.Now()
	f := store.FederationInfo{ID: "external", Issuer: "https://trusted.example", Audiences: []string{"board"}, Attributes: access.AttributeMapping{Subject: access.Subject{Value: "{{sub}}"}}, Enabled: true}
	if err := s.CreateFederation(t.Context(), f, now); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRole(t.Context(), "custom", []access.Permission{access.IntentsGet}, now, store.RoleCondition{AllowMissing: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateGrant(t.Context(), f.ID, "subject", "job", []access.Role{"custom"}, "admin", now); err != nil {
		t.Fatal(err)
	}
	// The granted role now holds a permission the editor below lacks.
	if err := s.SaveRole(t.Context(), "custom", []access.Permission{access.IAMUsersDelete}, now, store.RoleCondition{}); err != nil {
		t.Fatal(err)
	}
	stored, err := s.GetFederation(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.Issuer = "https://replacement.example"
	var denied *access.PermissionError
	if err := s.UpdateFederation(t.Context(), f, stored.ETag, now, []access.Permission{access.FederationsUpdate, access.IntentsGet}); !errors.As(err, &denied) {
		t.Fatalf("trust ceiling: %v", err)
	}
	current, err := s.GetFederation(t.Context(), f.ID)
	if err != nil || current.Issuer != "https://trusted.example" {
		t.Fatalf("trust mutated: %+v %v", current, err)
	}
	if err := s.UpdateFederation(t.Context(), f, stored.ETag, now, access.RoleAdmin.Permissions()); err != nil {
		t.Fatal(err)
	}
}

func TestFederationUpdateRequiresTheStoredVersion(t *testing.T) {
	s := open(t)
	now := time.Now()
	f := store.FederationInfo{ID: "external", Issuer: "https://trusted.example", Audiences: []string{"board"}, Attributes: access.AttributeMapping{Subject: access.Subject{Value: "{{sub}}"}}, Enabled: true}
	if err := s.CreateFederation(t.Context(), f, now); err != nil {
		t.Fatal(err)
	}
	read, err := s.GetFederation(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	admin := access.RoleAdmin.Permissions()
	if err := s.UpdateFederation(t.Context(), f, "", now, admin); !errors.Is(err, store.ErrFederationCondition) {
		t.Fatalf("update without a version: %v", err)
	}
	f.Name = "First editor"
	if err := s.UpdateFederation(t.Context(), f, read.ETag, now.Add(time.Second), admin); err != nil {
		t.Fatalf("update with the stored version: %v", err)
	}
	f.Name = "Second editor"
	if err := s.UpdateFederation(t.Context(), f, read.ETag, now.Add(2*time.Second), admin); !errors.Is(err, store.ErrFederationChanged) {
		t.Fatalf("update with a replaced version: %v", err)
	}
	current, err := s.GetFederation(t.Context(), f.ID)
	if err != nil || current.Name != "First editor" || current.ETag == read.ETag {
		t.Fatalf("stored federation: %+v %v", current, err)
	}
	if err := s.UpdateFederation(t.Context(), f, "\"missing\"", now, admin); !errors.Is(err, store.ErrFederationChanged) {
		t.Fatalf("update with an unknown version: %v", err)
	}
	f.ID = "unknown"
	if err := s.UpdateFederation(t.Context(), f, read.ETag, now, admin); !errors.Is(err, access.ErrNoFederation) {
		t.Fatalf("update of a missing federation: %v", err)
	}
}

func TestNameFiltersIgnoreUnicodeCaseAndKeepAccents(t *testing.T) {
	s := open(t)
	now := time.Now()
	account := access.Identity{ID: "Élodie", Kind: access.OfService, Name: "Équipe", Enabled: true}
	if err := s.CreateIdentity(t.Context(), account, "", now); err != nil {
		t.Fatal(err)
	}
	f := store.FederationInfo{ID: "team", Name: "Équipe", Issuer: "https://team.example", Audiences: []string{"board"}, Attributes: access.AttributeMapping{Subject: access.Subject{Value: "{{sub}}"}}}
	if err := s.CreateFederation(t.Context(), f, now); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]int{"éQU": 1, "equ": 0} {
		accounts, err := s.ListIdentities(t.Context(), account.Kind, query, "", 1)
		if err != nil || len(accounts) != want {
			t.Errorf("accounts matching %q = %v, %v", query, accounts, err)
		}
		federations, err := s.ListFederations(t.Context(), query, "", 1)
		if err != nil || len(federations) != want {
			t.Errorf("federations matching %q = %v, %v", query, federations, err)
		}
	}
	accounts, err := s.ListIdentities(t.Context(), account.Kind, "élo", "", 1)
	if err != nil || len(accounts) != 1 {
		t.Errorf("account ID search = %v, %v", accounts, err)
	}
}
