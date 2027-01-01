//go:build integration

package api_test

import (
	"net/http"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

func TestZeroRoleAccountCreationOverHTTP(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	created := admin.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/placeholder",
		body: map[string]any{}})
	mustStatus(t, created, http.StatusCreated, "create a service account without roles")
	var account struct {
		Roles []access.Role `json:"roles"`
	}
	created.into(t, &account)
	if account.Roles == nil || len(account.Roles) != 0 {
		t.Errorf("expected an empty roles array, got %s", created.raw)
	}
}
