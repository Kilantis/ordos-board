//go:build integration

package api_test

import (
	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/configuration"
	"net/http"
	"strings"
	"testing"
)

func TestOutgoingKeyRotatesInOneStep(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	var original configuration.Signing
	admin.get(t, "/signingKey").into(t, &original)
	rotated := admin.send(t, request{method: http.MethodPost, path: "/signingKey:rotate", body: map[string]any{"account": "remote-ordos-board"}})
	mustStatus(t, rotated, http.StatusOK, "rotate the signing key")
	if strings.Contains(rotated.raw, "PRIVATE KEY") {
		t.Fatal("private key exposed")
	}
	var next, current configuration.Signing
	rotated.into(t, &next)
	if next.KeyID == original.KeyID {
		t.Fatal("rotating did not generate a new key")
	}
	admin.get(t, "/signingKey").into(t, &current)
	if current.KeyID != next.KeyID || current.Account != "remote-ordos-board" {
		t.Fatal("the rotated key is not active")
	}
	agent := board.program(t, "ordos", access.RoleIntegration)
	mustStatus(t, agent.send(t, request{method: http.MethodPost, path: "/signingKey:rotate", body: map[string]any{"account": "attacker"}}), http.StatusForbidden, "agent cannot rotate server keys")
}
