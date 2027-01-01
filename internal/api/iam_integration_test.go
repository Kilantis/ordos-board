//go:build integration

package api_test

import (
	"net/http"
	"net/url"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
)

func TestRoleCatalog(t *testing.T) {
	b := serve(t)
	reader := b.account(t, "ana", access.RoleReader)
	answered := reader.get(t, "/iam/roles")
	if answered.status != http.StatusOK {
		t.Fatalf("a reader listing roles: %d %s", answered.status, answered.raw)
	}
	var roles []map[string]any
	answered.into(t, &roles)
	found := map[string]bool{}
	for _, role := range roles {
		found[role["name"].(string)] = role["builtin"].(bool)
		if _, listed := role["permissions"]; listed {
			t.Errorf("the role list shows the permissions of %v", role["name"])
		}
	}
	for _, want := range []string{"reader", "editor", "admin", "integration"} {
		if !found[want] {
			t.Errorf("builtin role %s missing from the catalog", want)
		}
	}

	one := reader.get(t, "/iam/roles/editor")
	var role struct {
		Permissions []string `json:"permissions"`
	}
	one.into(t, &role)
	if one.status != http.StatusOK || len(role.Permissions) == 0 {
		t.Errorf("a reader reading a role: %d %s", one.status, one.raw)
	}

	permissions := reader.get(t, "/iam/permissions")
	if permissions.status != http.StatusOK {
		t.Fatalf("a reader listing permissions: %d %s", permissions.status, permissions.raw)
	}

	// Integration administers no identity and reads no role.
	integration := b.account(t, "ops", access.RoleIntegration)
	for _, path := range []string{"/iam/roles", "/iam/roles/editor"} {
		if refused := integration.get(t, path); refused.status != http.StatusForbidden {
			t.Errorf("integration reading %s: %d", path, refused.status)
		}
	}
	if catalog := integration.get(t, "/iam/permissions"); catalog.status != http.StatusOK {
		t.Errorf("integration listing permissions: %d", catalog.status)
	}
}

func TestRolePermissionCeiling(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	if err := b.accounts.SaveRole(t.Context(), "role-manager", []access.Permission{access.IAMRolesUpdate}, b.now, accessStore.RoleCondition{AllowMissing: true}); err != nil {
		t.Fatal(err)
	}
	manager := b.account(t, "beatriz", "role-manager")

	// The caller can update roles but cannot grant iam.users.delete.
	refused := manager.send(t, request{method: http.MethodPut, path: "/iam/roles/super?allowMissing=true", headers: map[string]string{"If-None-Match": "*"},
		body: map[string]any{"permissions": []string{"iam.users.delete"}}})
	mustStatus(t, refused, http.StatusForbidden, "granting a permission the caller lacks")
	if got := refused.failure(t).Args["permission"]; got != "iam.users.delete" {
		t.Errorf("missing permission = %q, want iam.users.delete", got)
	}

	// A builtin name cannot be replaced.
	builtin := admin.send(t, request{method: http.MethodPut, path: "/iam/roles/admin", headers: map[string]string{"If-Match": `"v1"`},
		body: map[string]any{"permissions": []string{"runs.get"}}})
	if builtin.status != http.StatusForbidden {
		t.Errorf("a builtin role was replaced: %d %s", builtin.status, builtin.raw)
	}

	// Without allowMissing, a write cannot create a role.
	notFound := admin.send(t, request{method: http.MethodPut, path: "/iam/roles/release-approver",
		body: map[string]any{"permissions": []string{"runs.get"}}})
	if notFound.status != http.StatusNotFound {
		t.Errorf("PUT without allowMissing on a new role: %d %s", notFound.status, notFound.raw)
	}

	// An administrator can create a custom role within its own ceiling.
	created := admin.send(t, request{method: http.MethodPut, path: "/iam/roles/release-approver?allowMissing=true", headers: map[string]string{"If-None-Match": "*"},
		body: map[string]any{"permissions": []string{"runs.get", "runs.update"}}})
	if created.status != http.StatusOK {
		t.Fatalf("creating a custom role: %d %s", created.status, created.raw)
	}

	// Referenced by a binding: delete refused (409); then succeeds once unreferenced.
	if err := b.accounts.CreateIdentity(t.Context(), access.Identity{ID: "fay", Kind: access.OfUser, Enabled: true}, password, b.now); err != nil {
		t.Fatalf("creating a zero-role account: %v", err)
	}
	bound := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/fay?allowMissing=true",
		headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"roles": []string{"release-approver"}}})
	if bound.status != http.StatusOK {
		t.Fatalf("binding a custom role: %d %s", bound.status, bound.raw)
	}
	inUse := admin.send(t, request{method: http.MethodDelete, path: "/iam/roles/release-approver", headers: map[string]string{"If-Match": created.header.Get("ETag")}})
	if inUse.status != http.StatusConflict {
		t.Errorf("deleting a referenced role: %d %s", inUse.status, inUse.raw)
	}
	cleared := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/fay", headers: map[string]string{"If-Match": admin.get(t, "/iam/bindings/principals/fay").header.Get("ETag")},
		body: map[string]any{"roles": []string{}}})
	if cleared.status != http.StatusOK {
		t.Fatalf("clearing the binding: %d %s", cleared.status, cleared.raw)
	}
	mustStatus(t, admin.send(t, request{method: http.MethodDelete, path: "/iam/roles/release-approver", headers: map[string]string{"If-Match": `"stale"`}}), http.StatusPreconditionFailed, "stale role deletion")
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/iam/roles/release-approver", body: map[string]any{"permissions": []string{"runs.get"}}}), http.StatusOK, "replacement without a version")
	deleted := admin.send(t, request{method: http.MethodDelete, path: "/iam/roles/release-approver"})
	if deleted.status != http.StatusNoContent {
		t.Errorf("deleting an unreferenced role: %d %s", deleted.status, deleted.raw)
	}
}

func TestACustomRoleGrantsWhatItLists(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	if answered := admin.send(t, request{method: http.MethodPut, path: "/iam/roles/release-approver?allowMissing=true", headers: map[string]string{"If-None-Match": "*"},
		body: map[string]any{"permissions": []string{"runs.list", "runs.get", "runs.update"}}}); answered.status != http.StatusOK {
		t.Fatalf("creating the role: %d %s", answered.status, answered.raw)
	}
	identity := access.Identity{ID: "carla", Kind: access.OfUser, Roles: []access.Role{access.Role("release-approver")}, Enabled: true}
	if err := b.accounts.CreateIdentity(t.Context(), identity, password, b.now); err != nil {
		t.Fatalf("creating the account: %v", err)
	}
	carla := b.signIn(t, "carla")
	if answered := carla.get(t, "/runs"); answered.status != http.StatusOK {
		t.Errorf("a custom-role holder reading runs: %d %s", answered.status, answered.raw)
	}

	// Editing the role away takes effect on the very next request, not only
	// after a fresh sign-in.
	if answered := admin.send(t, request{method: http.MethodPut, path: "/iam/roles/release-approver", headers: map[string]string{"If-Match": admin.get(t, "/iam/roles/release-approver").header.Get("ETag")},
		body: map[string]any{"permissions": []string{}}}); answered.status != http.StatusOK {
		t.Fatalf("emptying the role: %d %s", answered.status, answered.raw)
	}
	if answered := carla.get(t, "/runs"); answered.status != http.StatusForbidden {
		t.Errorf("a role edit was not visible on the next request: %d %s", answered.status, answered.raw)
	}
}

func TestIAMBindingCoversUserAndServiceAccountPrincipals(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	if err := b.accounts.CreateIdentity(t.Context(), access.Identity{ID: "dora", Kind: access.OfUser, Roles: nil, Enabled: true}, password, b.now); err != nil {
		t.Fatalf("creating a zero-role account: %v", err)
	}
	if err := b.accounts.CreateIdentity(t.Context(), access.Identity{ID: "svc", Kind: access.OfService, Roles: nil, Enabled: true}, "", b.now); err != nil {
		t.Fatalf("creating a zero-role service account: %v", err)
	}

	// A binding cannot create an account that does not exist.
	missing := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/nobody?allowMissing=true",
		headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"roles": []string{"reader"}}})
	if missing.status != http.StatusNotFound {
		t.Errorf("binding a nonexistent user: %d %s", missing.status, missing.raw)
	}

	// Without ?allowMissing=true, a principal without a binding returns 404.
	notFound := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/dora",
		body: map[string]any{"roles": []string{"reader"}}})
	if notFound.status != http.StatusNotFound {
		t.Errorf("PUT without allowMissing on an unbound principal: %d %s", notFound.status, notFound.raw)
	}

	created := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/dora?allowMissing=true",
		headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"roles": []string{"reader"}}})
	if created.status != http.StatusOK {
		t.Fatalf("creating the binding: %d %s", created.status, created.raw)
	}
	var body struct {
		Principal string   `json:"principal"`
		Kind      string   `json:"kind"`
		Roles     []string `json:"roles"`
	}
	created.into(t, &body)
	if body.Principal != "dora" || body.Kind != "user" || len(body.Roles) != 1 || body.Roles[0] != "reader" {
		t.Errorf("got %+v", body)
	}

	// sa: principal reaches the same service-account role storage.
	svcBound := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/sa:svc?allowMissing=true",
		headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"roles": []string{"integration"}}})
	if svcBound.status != http.StatusOK {
		t.Fatalf("binding a service account: %d %s", svcBound.status, svcBound.raw)
	}
	identity, err := b.accounts.GetIdentity(t.Context(), "svc", access.OfService)
	if err != nil {
		t.Fatal(err)
	}
	if len(identity.Roles) != 1 || identity.Roles[0] != access.RoleIntegration {
		t.Errorf("the sa: binding did not reach identity storage: %v", identity.Roles)
	}

	// DELETE clears roles but keeps the identity.
	deleted := admin.send(t, request{method: http.MethodDelete, path: "/iam/bindings/principals/dora"})
	if deleted.status != http.StatusNoContent {
		t.Fatalf("deleting the binding: %d %s", deleted.status, deleted.raw)
	}
	still, err := b.accounts.GetIdentity(t.Context(), "dora", access.OfUser)
	if err != nil {
		t.Fatalf("the identity was removed by an IAM binding delete: %v", err)
	}
	if len(still.Roles) != 0 {
		t.Errorf("roles not cleared: %v", still.Roles)
	}
	// A cleared binding reads back as not found.
	if r := admin.get(t, "/iam/bindings/principals/dora"); r.status != http.StatusNotFound {
		t.Errorf("reading a cleared binding: %d %s", r.status, r.raw)
	}

	// List filters.
	listed := admin.get(t, "/iam/bindings?principal=sa:")
	if listed.status != http.StatusOK {
		t.Fatalf("listing bindings: %d %s", listed.status, listed.raw)
	}
	var page struct {
		Items []struct {
			Principal string `json:"principal"`
		} `json:"items"`
	}
	listed.into(t, &page)
	if len(page.Items) != 1 || page.Items[0].Principal != "sa:svc" {
		t.Errorf("service account bindings = %+v, want only sa:svc", page.Items)
	}
}

func TestServiceAccountPublicJWKS(t *testing.T) {
	b := serve(t)
	if err := b.accounts.CreateIdentity(t.Context(), access.Identity{ID: "ordos", Kind: access.OfService, Roles: []access.Role{access.RoleIntegration}, Enabled: true}, "", b.now); err != nil {
		t.Fatal(err)
	}
	_, public, err := access.GenerateServiceCredentials("ordos", "key-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.accounts.AddKey(t.Context(), "ordos", "key-1", public, b.now); err != nil {
		t.Fatal(err)
	}
	answered := b.anonymous(t, request{method: http.MethodGet, path: "/iam/serviceAccounts/ordos/jwks.json"})
	if answered.status != http.StatusOK {
		t.Fatalf("reading the JWKS: %d %s", answered.status, answered.raw)
	}
	var set struct {
		Keys []struct {
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Kid string `json:"kid"`
			Use string `json:"use"`
			Alg string `json:"alg"`
		} `json:"keys"`
	}
	answered.into(t, &set)
	if len(set.Keys) != 1 {
		t.Fatalf("got %d keys, want 1", len(set.Keys))
	}
	key := set.Keys[0]
	if key.Kty != "OKP" || key.Crv != "Ed25519" || key.Kid != "key-1" || key.Alg != "EdDSA" || key.X == "" {
		t.Errorf("got %+v", key)
	}
}

func TestFederationEditPreservesGrants(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	created := admin.send(t, request{method: http.MethodPost, path: "/federations", body: map[string]any{
		"id": "github-actions", "issuer": "https://token.actions.githubusercontent.com",
		"audiences":  []string{"https://ordos-board.example.net"},
		"attributes": []map[string]string{{"name": "repo", "value": "{{repository}}"}},
		"subject":    map[string]any{"value": "{{repository}}:{{ref}}"},
	}})
	if created.status != http.StatusCreated {
		t.Fatalf("creating the federation: %d %s", created.status, created.raw)
	}
	principal := "fed:github-actions:repo:org/name"
	bound := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/" + escapePrincipal(principal) + "?allowMissing=true",
		headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"roles": []string{"reader"}}})
	if bound.status != http.StatusOK {
		t.Fatalf("creating the grant: %d %s", bound.status, bound.raw)
	}
	version := federationETag(t, admin, "github-actions")
	orphaning := admin.send(t, request{method: http.MethodPut, path: "/federations/github-actions", headers: map[string]string{"If-Match": version}, body: map[string]any{
		"id": "github-actions", "issuer": "https://token.actions.githubusercontent.com",
		"audiences": []string{"https://ordos-board.example.net"}, "attributes": []map[string]string{},
		"subject": map[string]any{"value": "{{repository}}:{{ref}}"},
	}})
	if orphaning.status != http.StatusConflict {
		t.Errorf("dropping a referenced attribute: %d %s", orphaning.status, orphaning.raw)
	}

	disabled := admin.send(t, request{method: http.MethodPut, path: "/federations/github-actions", headers: map[string]string{"If-Match": version}, body: map[string]any{
		"id": "github-actions", "issuer": "https://token.actions.githubusercontent.com",
		"audiences":  []string{"https://ordos-board.example.net"},
		"attributes": []map[string]string{{"name": "repo", "value": "{{repository}}"}},
		"subject":    map[string]any{"value": "{{repository}}:{{ref}}"}, "enabled": false,
	}})
	if disabled.status != http.StatusOK {
		t.Fatalf("disabling the federation: %d %s", disabled.status, disabled.raw)
	}

	deleted := admin.send(t, request{method: http.MethodDelete, path: "/federations/github-actions"})
	if deleted.status != http.StatusNoContent {
		t.Errorf("deleting the federation: %d %s", deleted.status, deleted.raw)
	}
	// Grants cascade with the federation: the binding is gone too.
	gone := admin.get(t, "/iam/bindings/principals/"+escapePrincipal(principal))
	if gone.status != http.StatusNotFound {
		t.Errorf("a grant survived its federation's deletion: %d %s", gone.status, gone.raw)
	}
}

func TestFederationIssuerConflictIsReported(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	body := map[string]any{"id": "first", "issuer": "https://first.example", "audiences": []string{"board"}, "subject": map[string]string{"value": "{{sub}}"}}
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/federations", body: body}), http.StatusCreated, "create first federation")
	body["id"], body["issuer"] = "second", "https://second.example"
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/federations", body: body}), http.StatusCreated, "create second federation")
	body["issuer"] = "https://first.example"
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/federations/second", headers: map[string]string{"If-Match": federationETag(t, admin, "second")}, body: body}), http.StatusConflict, "duplicate issuer is a conflict")
	current, err := b.accounts.GetFederation(t.Context(), "second")
	if err != nil || current.Issuer != "https://second.example" {
		t.Fatalf("conflict changed federation: %+v %v", current, err)
	}
}

func TestFederationReplacementRequiresTheReadVersion(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	body := map[string]any{"id": "external", "issuer": "https://trusted.example", "audiences": []string{"board"}, "subject": map[string]string{"value": "{{sub}}"}}
	created := admin.send(t, request{method: http.MethodPost, path: "/federations", body: body})
	mustStatus(t, created, http.StatusCreated, "create the federation")
	read := federationETag(t, admin, "external")
	if created.header.Get("ETag") != read {
		t.Fatalf("creation ETag %q, read ETag %q", created.header.Get("ETag"), read)
	}
	body["name"] = "Without a version"
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/federations/external", body: body}), http.StatusPreconditionRequired, "replacement without If-Match")
	body["name"] = "First editor"
	first := admin.send(t, request{method: http.MethodPut, path: "/federations/external", headers: map[string]string{"If-Match": read}, body: body})
	mustStatus(t, first, http.StatusOK, "replacement with the read version")
	if saved := first.header.Get("ETag"); saved == "" || saved == read || saved != federationETag(t, admin, "external") {
		t.Fatalf("replacement ETag %q after reading %q", saved, read)
	}
	body["name"] = "Second editor"
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/federations/external", headers: map[string]string{"If-Match": read}, body: body}), http.StatusPreconditionFailed, "replacement with a superseded version")
	current, err := b.accounts.GetFederation(t.Context(), "external")
	if err != nil || current.Name != "First editor" {
		t.Fatalf("stale replacement overwrote the federation: %+v %v", current, err)
	}
}

// federationETag reads the version a replacement must name.
func federationETag(t *testing.T, who *caller, id string) string {
	t.Helper()
	read := who.get(t, "/federations/"+id)
	if read.status != http.StatusOK || read.header.Get("ETag") == "" {
		t.Fatalf("reading federation %s: %d %s", id, read.status, read.raw)
	}
	return read.header.Get("ETag")
}

// escapePrincipal escapes one path segment, including slashes in federated values.
func escapePrincipal(principal string) string {
	return url.PathEscape(principal)
}

func TestFederationTrustChangeChecksExistingGrants(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	body := map[string]any{"id": "external", "issuer": "https://trusted.example", "audiences": []string{"ordos-board"},
		"attributes": []map[string]string{{"name": "team", "value": "{{team}}"}}, "subject": map[string]any{"value": "{{sub}}"}}
	if r := admin.send(t, request{method: http.MethodPost, path: "/federations", body: body}); r.status != http.StatusCreated {
		t.Fatalf("create federation: %d %s", r.status, r.raw)
	}
	if r := admin.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/" + escapePrincipal("fed:external:team:core") + "?allowMissing=true",
		headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"roles": []string{"admin"}}}); r.status != http.StatusOK {
		t.Fatalf("create grant: %d %s", r.status, r.raw)
	}
	if err := b.accounts.SaveRole(t.Context(), "federation-manager", []access.Permission{access.FederationsUpdate}, b.now, accessStore.RoleCondition{AllowMissing: true}); err != nil {
		t.Fatal(err)
	}
	if err := b.accounts.CreateIdentity(t.Context(), access.Identity{ID: "manager", Kind: access.OfUser, Enabled: true, Roles: []access.Role{"federation-manager"}}, password, b.now); err != nil {
		t.Fatal(err)
	}
	manager := b.signIn(t, "manager")
	body["issuer"] = "https://attacker.example"
	if r := manager.send(t, request{method: http.MethodPut, path: "/federations/external", headers: map[string]string{"If-Match": federationETag(t, admin, "external")}, body: body}); r.status != http.StatusForbidden {
		t.Fatalf("trust change: %d %s", r.status, r.raw)
	}
	found, err := b.accounts.GetFederation(t.Context(), "external")
	if err != nil || found.Issuer != "https://trusted.example" {
		t.Fatalf("trust changed: %+v %v", found, err)
	}
}

func TestUserSessionRoutesRejectServiceAccounts(t *testing.T) {
	b := serve(t)
	b.account(t, "admin", access.RoleAdmin)
	program := b.program(t, "automation", access.RoleIntegration)
	if err := b.accounts.SaveRole(t.Context(), "session-manager", []access.Permission{access.IAMUsersSessionsList, access.IAMUsersSessionsRevoke}, b.now, accessStore.RoleCondition{AllowMissing: true}); err != nil {
		t.Fatal(err)
	}
	manager := b.account(t, "manager", "session-manager")
	service, err := b.accounts.AuthenticateToken(t.Context(), program.token, b.now)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"automation", "missing"} {
		mustStatus(t, manager.get(t, "/iam/users/"+id+"/sessions"), http.StatusNotFound, "require user parent")
		mustStatus(t, manager.send(t, request{method: http.MethodDelete, path: "/iam/users/" + id + "/sessions/" + service.Session}), http.StatusNotFound, "require user parent before revoking")
	}
	mustStatus(t, program.get(t, "/auth/me"), http.StatusOK, "service token remains valid")
	own := manager.get(t, "/iam/users/manager/sessions")
	mustStatus(t, own, http.StatusOK, "user sessions remain accessible")
}

func TestFederationEditKeepsDisabledIssuer(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	body := map[string]any{"id": "external", "issuer": "https://trusted.example", "audiences": []string{"board"}, "subject": map[string]string{"value": "{{sub}}"}, "enabled": false}
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/federations", body: body}), http.StatusCreated, "create disabled issuer")
	delete(body, "enabled")
	body["name"] = "Renamed"
	edit := func() answer {
		return admin.send(t, request{method: http.MethodPut, path: "/federations/external", headers: map[string]string{"If-Match": federationETag(t, admin, "external")}, body: body})
	}
	mustStatus(t, edit(), http.StatusOK, "rename")
	current, err := b.accounts.GetFederation(t.Context(), "external")
	if err != nil || current.Enabled || current.Name != "Renamed" {
		t.Errorf("after rename: %+v %v", current, err)
	}
	for field, value := range map[string]any{"id": "other", "issuer": "https://", "discoveryURL": "https://user@example.com", "audiences": []string{"board", " "}} {
		old := body[field]
		body[field] = value
		mustStatus(t, edit(), http.StatusBadRequest, field)
		if old == nil {
			delete(body, field)
		} else {
			body[field] = old
		}
	}
}

func TestListKeysRequiresServiceAccount(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	for _, id := range []string{"admin", "missing"} {
		mustStatus(t, admin.get(t, "/iam/serviceAccounts/"+id+"/keys"), http.StatusNotFound, "require service account parent")
	}
}
