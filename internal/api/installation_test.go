//go:build integration

package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

// settings reads the installation settings as the screen that edits them does.
func settings(t *testing.T, who *caller) map[string]any {
	t.Helper()
	answered := who.get(t, "/settings")
	mustStatus(t, answered, http.StatusOK, "reading the settings")
	var body map[string]any
	answered.into(t, &body)
	return body
}

// editable excludes read-only settings and separately managed resources.
func editable(read map[string]any) map[string]any {
	return map[string]any{
		"ordosAddress": read["ordosAddress"],
		"idPrefix":     read["idPrefix"],
		"version":      read["version"],
		"uploadLimit":  read["uploadLimit"],
	}
}

// process reads the configured process as the screen that edits it does.
func process(t *testing.T, who *caller) map[string]any {
	t.Helper()
	answered := who.get(t, "/process")
	mustStatus(t, answered, http.StatusOK, "reading the process")
	var body map[string]any
	answered.into(t, &body)
	return body
}

func TestSettingsVersionConflict(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	current := settings(t, ana)

	saving := editable(current)
	saving["ordosAddress"] = "https://ordos.example.net"
	answered := ana.send(t, request{method: http.MethodPut, path: "/settings", body: saving})
	mustStatus(t, answered, http.StatusOK, "saving the settings")
	var saved struct {
		Version  int64  `json:"version"`
		OrdosURL string `json:"ordosAddress"`
	}
	answered.into(t, &saved)
	// serve() itself saves once, to configure the intent ID prefix tests rely
	// on, so the version this save produces starts one past a fresh board's.
	if saved.Version != 2 || saved.OrdosURL != "https://ordos.example.net" {
		t.Fatalf("the saved settings are %+v", saved)
	}

	// A save built on the version that was read before somebody else's is
	// refused rather than applied over it.
	stale := ana.send(t, request{method: http.MethodPut, path: "/settings", body: saving})
	mustStatus(t, stale, http.StatusConflict, "saving a stale edit")
	if code := stale.failure(t).Code; code != api.Conflict {
		t.Errorf("the refusal is %s, want CONFLICT", code)
	}
}

func TestUnknownWebhookTrigger(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	refused := ana.send(t, request{method: http.MethodPost, path: "/webhooks", body: map[string]any{
		"id": "start", "name": "Ask ordos", "trigger": "nowhere", "method": "POST",
		"endpoint": "https://ordos.example.net/api/v1/runs", "authentication": "none", "enabled": true,
	}})
	if refused.status != http.StatusBadRequest && refused.status != http.StatusUnprocessableEntity {
		t.Fatalf("configuring a webhook with no such trigger: %s", describe(refused))
	}
	listed := ana.get(t, "/webhooks")
	mustStatus(t, listed, http.StatusOK, "listing the webhooks")
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	listed.into(t, &page)
	if len(page.Items) != 0 {
		t.Errorf("a refused webhook was saved: %+v", page.Items)
	}
}

func TestStateRemovalAndRename(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ana.intent(t, "ORD-1", "Something to do")

	current := process(t, ana)
	states, _ := current["states"].([]any)

	withoutWritten := map[string]any{"version": current["version"]}
	kept := make([]any, 0, len(states))
	for _, one := range states {
		if one.(map[string]any)["key"] != "written" {
			kept = append(kept, one)
		}
	}
	withoutWritten["states"] = kept
	refused := ana.send(t, request{method: http.MethodPut, path: "/process", body: withoutWritten})
	mustStatus(t, refused, http.StatusBadRequest, "removing a state work is in, without covering it in reassign")

	renamed := map[string]any{"version": current["version"]}
	changed := make([]any, 0, len(states))
	for _, one := range states {
		state := one.(map[string]any)
		if state["key"] == "written" {
			state = map[string]any{}
			for k, v := range one.(map[string]any) {
				state[k] = v
			}
			state["name"] = "specified"
		}
		changed = append(changed, state)
	}
	renamed["states"] = changed
	answered := ana.send(t, request{method: http.MethodPut, path: "/process", body: renamed})
	mustStatus(t, answered, http.StatusOK, "renaming a state")

	one := ana.get(t, "/intents/ORD-1")
	mustStatus(t, one, http.StatusOK, "reading the intent")
	var intent struct {
		State string `json:"state"`
	}
	one.into(t, &intent)
	if intent.State != "written" {
		t.Errorf("the intent is in %q, want the key it was in", intent.State)
	}
	after := process(t, ana)
	for _, one := range after["states"].([]any) {
		state := one.(map[string]any)
		if state["key"] == "written" && state["name"] != "specified" {
			t.Errorf("the state is called %q", state["name"])
		}
	}
}

func TestStateRemovalRequiresReassignment(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ana.intent(t, "ORD-1", "First")
	ana.intent(t, "ORD-2", "Second")

	current := process(t, ana)
	states, _ := current["states"].([]any)
	withoutWritten := func() []any {
		kept := make([]any, 0, len(states))
		for _, one := range states {
			if one.(map[string]any)["key"] != "written" {
				kept = append(kept, one)
			}
		}
		return kept
	}

	// A target that is not itself in the saved states list is refused, and
	// nothing is written: both intents stay where they were.
	badTarget := ana.send(t, request{method: http.MethodPut, path: "/process", body: map[string]any{
		"version":  current["version"],
		"states":   withoutWritten(),
		"reassign": map[string]any{"written": "nonexistent"},
	}})
	mustStatus(t, badTarget, http.StatusBadRequest, "reassigning to a state not being saved")
	unchanged := process(t, ana)
	if unchanged["version"] != current["version"] {
		t.Errorf("a refused reassign moved the version to %v", unchanged["version"])
	}

	// A valid target moves every intent out of the removed state, in the same
	// save that removes it.
	moved := ana.send(t, request{method: http.MethodPut, path: "/process", body: map[string]any{
		"version":  current["version"],
		"states":   withoutWritten(),
		"reassign": map[string]any{"written": "coding"},
	}})
	mustStatus(t, moved, http.StatusOK, "removing an occupied state with reassign")

	after := process(t, ana)
	for _, one := range after["states"].([]any) {
		if one.(map[string]any)["key"] == "written" {
			t.Fatal("the removed state is still configured")
		}
	}
	for _, id := range []string{"ORD-1", "ORD-2"} {
		answered := ana.get(t, "/intents/"+id)
		mustStatus(t, answered, http.StatusOK, "reading "+id)
		var body struct {
			State string `json:"state"`
		}
		answered.into(t, &body)
		if body.State != "coding" {
			t.Errorf("%s is in %q, want coding", id, body.State)
		}
	}
}

func TestWebhookTestPermission(t *testing.T) {
	var requests atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(endpoint.Close)
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	editor := board.account(t, "editor", access.RoleEditor)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/webhooks", body: map[string]any{
		"id": "start", "name": "Ask ordos", "trigger": "coding", "method": "POST",
		"endpoint": endpoint.URL + "/api/v1/runs", "authentication": "none", "enabled": false,
	}}), http.StatusCreated, "configuring a webhook")

	mustStatus(t, editor.send(t, request{method: http.MethodPost, path: "/webhooks/start:test",
		body: map[string]any{"intent": "ORD-1"}}), http.StatusForbidden, "an editor testing a webhook")

	if requests.Load() != 0 {
		t.Fatal("saving or refusing a test request delivered the webhook")
	}
	// Explicit testing sends even a disabled webhook.
	answered := ana.send(t, request{method: http.MethodPost, path: "/webhooks/start:test",
		body: map[string]any{"intent": "ORD-1"}})
	mustStatus(t, answered, http.StatusOK, "testing a webhook")
	var delivery struct {
		Status  int    `json:"status"`
		Problem string `json:"problem"`
	}
	answered.into(t, &delivery)
	if delivery.Status != http.StatusAccepted || delivery.Problem != "" || requests.Load() != 1 {
		t.Errorf("the delivery reports %+v, want one accepted delivery", delivery)
	}
}

func TestGeneratedCredentialsReturnedOnce(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/ordos",
		body: map[string]any{}}), http.StatusCreated, "creating a service account")

	answered := ana.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/ordos/keys",
		body: map[string]any{"mode": "generate", "id": "2026-key"}})
	mustStatus(t, answered, http.StatusCreated, "generating a key")
	var generated struct {
		ID          string `json:"id"`
		PublicKey   string `json:"publicKey"`
		Credentials struct {
			Account    string `json:"account"`
			KeyID      string `json:"keyID"`
			PrivateKey string `json:"privateKey"`
		} `json:"credentials"`
	}
	answered.into(t, &generated)
	if generated.Credentials.PrivateKey == "" || generated.PublicKey == "" {
		t.Fatalf("generating a key answered %+v", generated)
	}
	if generated.Credentials.Account != "ordos" || generated.Credentials.KeyID != generated.ID {
		t.Errorf("the credentials are %+v, want account ordos and key id %s", generated.Credentials, generated.ID)
	}
	if control := answered.header.Get("Cache-Control"); control != "no-store" {
		t.Errorf("the generated credential is cached: %q", control)
	}
	// Reading the key back returns only the public key.
	read := ana.get(t, "/iam/serviceAccounts/ordos/keys/2026-key")
	mustStatus(t, read, http.StatusOK, "reading the key")
	if contains(read.raw, "PRIVATE KEY") {
		t.Error("reading a key returned private material")
	}
	// The same identifier is not reused: replacing material in place would be a
	// silent change of credential.
	again := ana.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/ordos/keys",
		body: map[string]any{"mode": "generate", "id": "2026-key"}})
	mustStatus(t, again, http.StatusConflict, "registering a key over an existing identifier")
}

func TestOpenAPIRoutesAreNotServed(t *testing.T) {
	board := serve(t)
	reader := board.account(t, "reader", access.RoleReader)
	for _, path := range []string{"/openapi.json", "/openapi.yaml", "/schemas/Intent"} {
		mustStatus(t, reader.get(t, path), http.StatusNotFound, "reading removed route "+path)
		mustStatus(t, board.anonymous(t, request{path: path}), http.StatusNotFound, "reading removed route without credentials "+path)
	}
}

func TestRoadmapCommentsDeliverTheRoadmapWebhook(t *testing.T) {
	received := make(chan map[string]string, 2)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		received <- body
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(endpoint.Close)
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/webhooks", body: map[string]any{
		"id": "roadmap", "name": "Roadmap discussion", "trigger": "roadmap.message",
		"method": "POST", "endpoint": endpoint.URL, "authentication": "none", "enabled": true,
		"body": `{"topic":"{{topic.id}}","message":"{{message}}"}`,
	}}), http.StatusCreated, "configure webhook")
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/topics", body: map[string]any{
		"id": "roadmap", "message": "First message",
	}}), http.StatusCreated, "start roadmap discussion")
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/topics/roadmap/comments", body: map[string]any{
		"text": "Follow-up",
	}}), http.StatusCreated, "comment on roadmap")
	messages := map[string]bool{}
	for range 2 {
		select {
		case body := <-received:
			if body["topic"] != "roadmap" {
				t.Errorf("topic = %q", body["topic"])
			}
			messages[body["message"]] = true
		case <-time.After(5 * time.Second):
			t.Fatal("roadmap webhook was not delivered")
		}
	}
	if !messages["First message"] || !messages["Follow-up"] {
		t.Errorf("messages = %v", messages)
	}
}

func TestAccountAndKeyIDsRemainAddressable(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	// An id containing a reserved character is refused, whether or not it
	// needed percent-encoding to stay one URL path segment.
	for _, id := range []string{"team/service", `team\service`} {
		for _, path := range []string{"/iam/users", "/iam/serviceAccounts"} {
			body := map[string]any{}
			if path == "/iam/users" {
				body["password"] = "a valid long password"
			}
			answer := admin.send(t, request{method: http.MethodPost, path: path + "/" + url.PathEscape(id), body: body})
			mustStatus(t, answer, http.StatusBadRequest, "refusing a path-like account id")
		}
	}
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/builder",
		body: map[string]any{}}), http.StatusCreated, "creating account")
	for _, id := range []string{"team/key", `team\key`, ".", ".."} {
		answer := admin.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/builder/keys",
			body: map[string]any{"mode": "generate", "id": id}})
		mustStatus(t, answer, http.StatusBadRequest, "refusing a path-like key id")
	}
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/iam/serviceAccounts/builder/keys",
		body: map[string]any{"mode": "generate", "id": "clé-2026"}}), http.StatusCreated, "creating UTF-8 key")
	path := "/iam/serviceAccounts/builder/keys/cl%C3%A9-2026"
	mustStatus(t, admin.get(t, path), http.StatusOK, "reading UTF-8 key")
	mustStatus(t, admin.send(t, request{method: http.MethodDelete, path: path}), http.StatusNoContent, "revoking UTF-8 key")
	mustStatus(t, admin.get(t, path), http.StatusNotFound, "reading revoked key")
}

func TestStateRenamePreservesIntentClosure(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	admin.intent(t, "ORD-1", "Closed work")
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:close"}), http.StatusOK, "close intent")
	current := process(t, admin)
	for _, one := range current["states"].([]any) {
		state := one.(map[string]any)
		if state["key"] == "written" {
			state["name"] = "Ready"
		}
	}
	delete(current, "updatedAt")
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/process", body: current}), http.StatusOK, "rename state")
	response := admin.get(t, "/intents/ORD-1")
	var one api.IntentBody
	response.into(t, &one)
	if !one.Closed || one.State != "written" {
		t.Fatalf("rename changed closure or state: %+v", one)
	}
}

func TestWebhookStaleWrite(t *testing.T) {
	b := serve(t)
	a := b.account(t, "admin", access.RoleAdmin)
	call := map[string]any{"id": "start", "name": "First", "trigger": "coding", "method": "POST", "endpoint": "https://example.test/run", "authentication": "none", "enabled": false}
	created := a.send(t, request{method: http.MethodPost, path: "/webhooks", body: call})
	mustStatus(t, created, http.StatusCreated, "create")
	const path = "/webhooks/start"
	header := map[string]string{"If-Match": created.header.Get("ETag")}
	call["name"] = "Second"
	mustStatus(t, a.send(t, request{method: http.MethodPut, path: path, body: call, headers: header}), 200, "replace")
	call["name"] = "Lost"
	mustStatus(t, a.send(t, request{method: http.MethodPut, path: path, body: call, headers: header}), 412, "stale replace")
	mustStatus(t, a.send(t, request{method: http.MethodDelete, path: path, headers: header}), 412, "stale removal")
	var list struct{ Items []struct{ Name, ETag string } }
	a.get(t, "/webhooks").into(t, &list)
	if len(list.Items) != 1 || list.Items[0].Name != "Second" || list.Items[0].ETag == "" || list.Items[0].ETag != a.get(t, path).header.Get("ETag") {
		t.Fatal(list)
	}
}
