//go:build integration

package api_test

import (
	"net/http"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

// A zero-role account cannot demote itself out of "last administrator" if it
// was never one, but creating one at all must succeed as long as another
// administrator remains — this is the ordinary account creation path, not
// the store-level guard test.
func TestZeroRoleAccountCreationOverHTTP(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	created := admin.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/placeholder",
		body: map[string]any{}})
	if created.status != http.StatusCreated {
		t.Fatalf("creating a zero-role service account: %d %s", created.status, created.raw)
	}
}
