//go:build integration

package api_test

import (
	"net/http"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

// Exercise route permissions and resource-specific authorization through HTTP.

func TestReaderReadsAndChangesNothing(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ana.intent(t, "ORD-1", "Something to do")
	reader := board.account(t, "reader", access.RoleReader)

	for _, path := range []string{"/intents", "/intents/ORD-1", "/process",
		"/topics", "/runs", "/intents/ORD-1/comments", "/notifications"} {
		mustStatus(t, reader.get(t, path), http.StatusOK, "a reader reading "+path)
	}
	for _, refused := range []request{
		{method: http.MethodPost, path: "/intents", body: map[string]any{"title": "No"}},
		{method: http.MethodPost, path: "/intents/ORD-1:transition", body: map[string]any{"state": "coding"}},
		{method: http.MethodPost, path: "/intents/ORD-1/comments", body: map[string]any{"text": "no"}},
		{method: http.MethodPost, path: "/intents/ORD-1:reorder", body: map[string]any{"position": 0}},
		{method: http.MethodPost, path: "/topics", body: map[string]any{"title": "No"}},
	} {
		answered := reader.send(t, refused)
		mustStatus(t, answered, http.StatusForbidden, "a reader sending "+refused.method+" "+refused.path)
		refusal := answered.failure(t)
		if refusal.Code != api.InsufficientPermission {
			t.Errorf("%s: the refusal is %s, want INSUFFICIENT_PERMISSION", refused.path, refusal.Code)
		}
		// A caller who authenticated is told what was missing, so somebody can
		// be asked for it.
		if refusal.Args["permission"] == "" {
			t.Errorf("%s: the refusal names no permission", refused.path)
		}
	}
}

func TestEditorMovesWorkButDoesNotConfigureTheBoard(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "ana", access.RoleAdmin)
	admin.intent(t, "ORD-1", "Something to do")
	editor := board.account(t, "editor", access.RoleEditor)

	mustStatus(t, editor.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Looks right to me."}}), http.StatusCreated, "an editor commenting")
	mustStatus(t, editor.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:reorder",
		body: map[string]any{"position": 0}}), http.StatusOK, "an editor reordering")
	mustStatus(t, editor.get(t, "/settings"), http.StatusOK, "an editor reading the settings")

	for _, refused := range []request{
		{method: http.MethodPut, path: "/settings", body: map[string]any{"version": 0}},
		{method: http.MethodPut, path: "/process", body: map[string]any{"states": []any{}, "statuses": []any{}, "version": 0}},
		{method: http.MethodPost, path: "/iam/users/x", body: map[string]any{"password": password}},
	} {
		mustStatus(t, editor.send(t, refused), http.StatusForbidden,
			"an editor sending "+refused.method+" "+refused.path)
	}
}

// A push credential must not be able to add an account or delete recorded work.
func TestIntegrationReportsWorkAndAdministersNothing(t *testing.T) {
	board := serve(t)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ordos.intent(t, "ORD-1", "Written by ordos")

	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/runs",
		body: map[string]any{"id": "run-1", "intent": "ORD-1"}}), http.StatusCreated, "ordos reporting a run")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		raw: recording("ORD-1", 1, "9f2c1a")}), http.StatusCreated, "ordos filing a proof")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Coding it now.", "step": "code"}}), http.StatusCreated, "ordos commenting")

	for _, refused := range []request{
		{method: http.MethodPost, path: "/iam/users/x", body: map[string]any{"password": password}},
		{method: http.MethodPost, path: "/iam/serviceAccounts/x", body: map[string]any{}},
		{method: http.MethodPut, path: "/settings", body: map[string]any{"version": 0}},
		{method: http.MethodGet, path: "/iam/users"},
	} {
		mustStatus(t, ordos.send(t, refused), http.StatusForbidden,
			"ordos sending "+refused.method+" "+refused.path)
	}
}

// An installation must not lose its last administrator through the API.
func TestLastAdministratorCannotBeRemoved(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	answered := ana.send(t, request{method: http.MethodDelete, path: "/iam/users/ana"})
	mustStatus(t, answered, http.StatusConflict, "deleting the last administrator")
	disabled := ana.send(t, request{method: http.MethodPatch, path: "/iam/users/ana",
		body: map[string]any{"enabled": false}})
	mustStatus(t, disabled, http.StatusConflict, "disabling the last administrator")
	demoted := ana.send(t, request{method: http.MethodPatch, path: "/iam/bindings/principals/ana",
		body: map[string]any{"remove": []string{"admin"}}})
	mustStatus(t, demoted, http.StatusConflict, "revoking the last administrator's role")
}

// Changing a role revokes the credentials that were issued under the old one.
func TestDemotingAnAccountEndsItsSessions(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/iam/users/beatriz",
		body: map[string]any{"password": password}}),
		http.StatusCreated, "creating another account")
	mustStatus(t, ana.send(t, request{method: http.MethodPut, path: "/iam/bindings/principals/beatriz?allowMissing=true",
		headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"roles": []string{"admin"}}}), http.StatusOK, "making beatriz an administrator")
	beatriz := board.signIn(t, "beatriz")
	mustStatus(t, beatriz.get(t, "/iam/users"), http.StatusOK, "reading the accounts as an administrator")

	mustStatus(t, ana.send(t, request{method: http.MethodPatch, path: "/iam/bindings/principals/beatriz",
		body: map[string]any{"remove": []string{"admin"}}}), http.StatusOK, "demoting beatriz")
	mustStatus(t, beatriz.get(t, "/iam/users"), http.StatusForbidden, "reading with the demoted session")
}

func TestReadingMarkersBelongToTheirOwner(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ana.intent(t, "ORD-1", "Something to do")
	beatriz := board.account(t, "beatriz", access.RoleReader)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Ready for review."}}), http.StatusCreated, "ordos commenting")

	pending := func(who *caller) bool {
		t.Helper()
		answered := who.get(t, "/intents/ORD-1")
		mustStatus(t, answered, http.StatusOK, "reading the intent")
		var body struct {
			Pending bool `json:"pending"`
		}
		answered.into(t, &body)
		return body.Pending
	}
	if !pending(ana) || !pending(beatriz) {
		t.Fatalf("both should see the unread comment pending: ana=%t beatriz=%t", pending(ana), pending(beatriz))
	}

	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/notifications:markRead"}),
		http.StatusNoContent, "ana marking the conversation read")

	// Marking read for ana said nothing about beatriz.
	if pending(ana) {
		t.Error("ana still sees the comment as pending after marking it read")
	}
	if !pending(beatriz) {
		t.Error("ana's own marker also marked it read for beatriz")
	}
}

// An account says whether it may sign in at all, so a screen can show it and
// somebody can put it back.
func TestAnAccountSaysWhetherItMaySignIn(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/iam/users/beatriz",
		body: map[string]any{"password": password}}),
		http.StatusCreated, "creating an account")

	listed := ana.get(t, "/iam/users")
	mustStatus(t, listed, http.StatusOK, "listing the accounts")
	var page struct {
		Items []struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		} `json:"items"`
	}
	listed.into(t, &page)
	for _, one := range page.Items {
		if !one.Enabled {
			t.Errorf("%s is listed as unable to sign in", one.ID)
		}
	}

	mustStatus(t, ana.send(t, request{method: http.MethodPatch, path: "/iam/users/beatriz",
		body: map[string]any{"enabled": false}}), http.StatusOK, "disabling the account")
	if _, err := board.accounts.Login(t.Context(), "beatriz", password, board.now); err == nil {
		t.Error("a disabled account signed in")
	}
	read := ana.get(t, "/iam/users/beatriz")
	mustStatus(t, read, http.StatusOK, "reading the account")
	var one struct {
		Enabled bool `json:"enabled"`
	}
	read.into(t, &one)
	if one.Enabled {
		t.Error("a disabled account reports that it may sign in")
	}

	// Re-enabling and resetting the password are separate operations, so an
	// administrator can give somebody a way back in.
	mustStatus(t, ana.send(t, request{method: http.MethodPatch, path: "/iam/users/beatriz",
		body: map[string]any{"enabled": true}}), http.StatusOK, "restoring the account")
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/iam/users/beatriz:resetPassword",
		body: map[string]any{"password": "another long password"}}), http.StatusNoContent, "resetting the password")
	if _, err := board.accounts.Login(t.Context(), "beatriz", "another long password", board.now); err != nil {
		t.Errorf("signing in with the password an administrator set: %v", err)
	}
}

func TestUpdatingAccountWithoutEnabledPreservesSuspension(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "ana", access.RoleAdmin)
	for _, path := range []string{"/iam/users", "/iam/serviceAccounts"} {
		id := "suspended-user"
		body := map[string]any{"enabled": false, "password": password}
		if path == "/iam/serviceAccounts" {
			id = "suspended-service"
			delete(body, "password")
		}
		mustStatus(t, admin.send(t, request{method: http.MethodPost, path: path + "/" + id, body: body}), http.StatusCreated, "create suspended account")
		updated := admin.send(t, request{method: http.MethodPatch, path: path + "/" + id, body: map[string]any{"name": "renamed"}})
		mustStatus(t, updated, http.StatusOK, "partial update without enabled")
		var account api.Account
		updated.into(t, &account)
		if account.Enabled {
			t.Fatal("partial update enabled suspended account")
		}
	}
}
