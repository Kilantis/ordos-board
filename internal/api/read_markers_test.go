//go:build integration

package api_test

import (
	"net/http"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

var readMarkers = []string{
	"/notifications/missing:markRead",
	"/notifications:markRead",
	"/intents/ORD-1/notifications:markRead",
	"/topics/missing/comments:markRead",
}

// Read markers need the permission to read what they mark, and as changes
// made with a session they come from the board's own origin.
func TestReadMarkersNeedTheirPermissionAndTheOrigin(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "beatriz", access.RoleAdmin)
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/iam/roles/lister?allowMissing=true", headers: map[string]string{"If-None-Match": "*"},
		body: map[string]any{"permissions": []string{"intents.list"}}}), http.StatusOK, "creating the role")
	lister := b.account(t, "carla", "lister")
	reader := b.account(t, "ana", access.RoleReader)
	for _, path := range readMarkers {
		mustStatus(t, lister.send(t, request{method: http.MethodPost, path: path}),
			http.StatusForbidden, "marking without the permission: "+path)
		mustStatus(t, reader.send(t, request{method: http.MethodPost, path: path, origin: "https://elsewhere.example.net"}),
			http.StatusForbidden, "marking from another origin: "+path)
	}
}
