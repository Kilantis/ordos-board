//go:build integration

package api_test

import (
	"net/http"
	"sync"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
	accessStore "code.kilantis.com/ordos-board/internal/access/store"
)

func TestBindingReplacementPreconditions(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	b.account(t, "alice", access.RoleReader)
	path := "/iam/bindings/principals/alice"
	initial := admin.get(t, path)
	etag := initial.header.Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	update := request{method: http.MethodPut, path: path, body: map[string]any{"roles": []string{"editor"}}}
	mustStatus(t, admin.send(t, update), http.StatusPreconditionRequired, "unconditional replacement")
	update.headers = map[string]string{"If-Match": etag}
	mustStatus(t, admin.send(t, update), http.StatusOK, "conditional replacement")
	update.body = map[string]any{"roles": []string{"reader"}}
	mustStatus(t, admin.send(t, update), http.StatusPreconditionFailed, "stale replacement")
	first := admin.get(t, "/iam/bindings?limit=1")
	filtered := admin.get(t, "/iam/bindings?role=reader&limit=1")
	if first.header.Get("ETag") != filtered.header.Get("ETag") {
		t.Fatal("global ETag depends on the page filter")
	}
	mustStatus(t, admin.get(t, "/iam/bindings/roles/missing"), http.StatusNotFound, "unknown role")
}

func TestBindingChangesAreAtomic(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	b.account(t, "alice", access.RoleReader)
	b.account(t, "bob", access.RoleAdmin)
	before := admin.get(t, "/iam/bindings").header.Get("ETag")
	mustStatus(t, admin.send(t, request{method: http.MethodPatch, path: "/iam/bindings/roles/editor", body: map[string]any{"add": []string{"alice", "missing"}}}), http.StatusNotFound, "invalid second principal")
	if after := admin.get(t, "/iam/bindings").header.Get("ETag"); after != before {
		t.Fatal("failed patch changed assignments")
	}
	mustStatus(t, admin.send(t, request{method: http.MethodDelete, path: "/iam/bindings/roles/admin"}), http.StatusConflict, "remove all administrators")
	if after := admin.get(t, "/iam/bindings").header.Get("ETag"); after != before {
		t.Fatal("failed deletion removed an administrator")
	}
}

func TestConcurrentBindingPatchesPreserveRoles(t *testing.T) {
	b := serve(t)
	b.account(t, "admin", access.RoleAdmin)
	b.account(t, "alice", access.RoleReader)
	principal, err := access.ParsePrincipal("alice")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for _, role := range []access.Role{access.RoleEditor, access.RoleIntegration} {
		wg.Go(func() {
			errors <- b.accounts.ChangeBindings(t.Context(), accessStore.BindingChange{
				Scope: accessStore.BindingScope{Principal: "alice"},
				Add:   []access.BindingEntry{{Principal: principal, Roles: []access.Role{role}}},
				Actor: access.Caller{ID: "admin", Permissions: access.RoleAdmin.Permissions()},
			}, b.now)
		})
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	one, err := b.accounts.GetIdentity(t.Context(), "alice", access.OfUser)
	if err != nil || len(one.Roles) != 3 {
		t.Fatalf("concurrent grants: %+v %v", one, err)
	}
}
