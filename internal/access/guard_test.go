package access_test

import (
	"errors"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

const served = "https://ordos-board.example.net"

func guard(t *testing.T) *access.Guard {
	t.Helper()
	made, err := access.NewGuard(served)
	if err != nil {
		t.Fatalf("building the guard: %v", err)
	}
	return made
}

// callerWith builds a caller with its permissions resolved from its builtin
// roles, the way the per-request authorize middleware would.
func callerWith(id string, roles ...access.Role) access.Caller {
	return access.Caller{ID: id, Roles: roles, Permissions: access.Grants(roles), AuthMethod: access.BySession}
}

func TestGuardNeedsAnOrigin(t *testing.T) {
	if _, err := access.NewGuard(""); err == nil {
		t.Fatal("a guard was built without the interface origin")
	}
	// A guard built as a zero value would otherwise accept a request with no
	// Origin header, because both values are empty.
	var unbuilt access.Guard
	caller := callerWith("ana", access.RoleAdmin)
	if err := unbuilt.Check(caller, access.IntentsUpdate); err == nil {
		t.Error("an unbuilt guard authorized a mutation")
	}
	if err := unbuilt.Check(caller, access.IntentsGet); err == nil {
		t.Error("an unbuilt guard authorized a read")
	}
}

func TestSessionMutationsRequireTheServedOrigin(t *testing.T) {
	g := guard(t)
	editor := func(origin string) access.Caller {
		caller := callerWith("ana", access.RoleEditor)
		caller.Origin = origin
		return caller
	}
	if err := g.Check(editor(served), access.IntentsTransition); err != nil {
		t.Errorf("a session mutation from the served origin was refused: %v", err)
	}
	for _, origin := range []string{"", "https://elsewhere.example.net", served + "."} {
		err := g.Check(editor(origin), access.IntentsTransition)
		if !errors.Is(err, access.ErrForeignOrigin) {
			t.Errorf("origin %q: got %v, want a foreign-origin refusal", origin, err)
		}
	}
	// Reading does not depend on the origin: a browser reads with its session
	// on the first request of a page, before anything is submitted.
	if err := g.Check(editor(""), access.IntentsGet); err != nil {
		t.Errorf("a session read without an origin was refused: %v", err)
	}
}

// A service account presents its token deliberately, so no browser can be made
// to send it from another page.
func TestAccessTokensDoNotNeedAnOrigin(t *testing.T) {
	g := guard(t)
	ordos := callerWith("ordos", access.RoleIntegration)
	ordos.Kind, ordos.AuthMethod = access.OfService, access.ByAccessToken
	if err := g.Check(ordos, access.IntentsTransition); err != nil {
		t.Errorf("a service account was refused a state change: %v", err)
	}
}

// A federated caller is bearer-authenticated deliberately too, so it needs no
// origin check either.
func TestFederatedCallersDoNotNeedAnOrigin(t *testing.T) {
	g := guard(t)
	caller := callerWith("fed:github-actions:subject:x", access.RoleIntegration)
	caller.AuthMethod = access.ByFederation
	if err := g.Check(caller, access.IntentsTransition); err != nil {
		t.Errorf("a federated caller was refused a state change: %v", err)
	}
}

func TestRefusalNamesTheMissingPermission(t *testing.T) {
	g := guard(t)
	reader := callerWith("ana", access.RoleReader)
	reader.Origin = served
	err := g.Check(reader, access.IntentsTransition)
	var refusal *access.PermissionError
	if !errors.As(err, &refusal) {
		t.Fatalf("got %v, want a refusal", err)
	}
	if refusal.Want != access.IntentsTransition || len(refusal.Roles) != 1 || refusal.Roles[0] != access.RoleReader {
		t.Errorf("refusal reports %s for %v", refusal.Want, refusal.Roles)
	}
}

// An unknown authentication method must not inherit the exemption granted to
// access tokens, and the zero value is one such method.
func TestUnsupportedAuthenticationIsRefused(t *testing.T) {
	g := guard(t)
	for _, proof := range []access.AuthMethod{"", "job-token", "basic"} {
		caller := callerWith("ana", access.RoleAdmin)
		caller.AuthMethod, caller.Origin = proof, served
		err := g.Check(caller, access.IntentsGet)
		if err == nil {
			t.Errorf("proof %q was accepted", proof)
			continue
		}
		var refusal *access.PermissionError
		if errors.As(err, &refusal) {
			t.Errorf("proof %q was reported as a missing permission", proof)
		}
	}
}

// A route declaring a permission the server does not know is a wiring mistake,
// not something an administrator could grant, so it must not read as a refusal
// an operator would try to fix by changing a role.
func TestUnknownPermissionIsAWiringError(t *testing.T) {
	g := guard(t)
	caller := callerWith("ana", access.RoleAdmin)
	caller.Origin = served
	err := g.Check(caller, access.Permission("intents.publish"))
	if err == nil {
		t.Fatal("an unknown permission was authorized")
	}
	var refusal *access.PermissionError
	if errors.As(err, &refusal) {
		t.Error("an unknown permission was reported as a missing permission")
	}
}

func TestCheckCeilingRefusesGrantingMoreThanYouHold(t *testing.T) {
	if err := access.CheckCeiling(access.Grants([]access.Role{access.RoleAdmin}), access.RoleEditor.Permissions()); err != nil {
		t.Errorf("an administrator could not grant the editor role: %v", err)
	}
	if err := access.CheckCeiling(access.Grants([]access.Role{access.RoleEditor}), access.RoleReader.Permissions()); err != nil {
		t.Errorf("an editor could not grant the reader role: %v", err)
	}
	var refusal *access.PermissionError
	if err := access.CheckCeiling(access.Grants([]access.Role{access.RoleEditor}), access.RoleAdmin.Permissions()); !errors.As(err, &refusal) {
		t.Errorf("an editor granted the admin role: %v", err)
	}
	// The integration role holds writes an editor does not, such as creating
	// intents, so an editor cannot grant it either.
	if err := access.CheckCeiling(access.Grants([]access.Role{access.RoleEditor}), access.RoleIntegration.Permissions()); !errors.As(err, &refusal) {
		t.Errorf("an editor granted the integration role: %v", err)
	}
}
