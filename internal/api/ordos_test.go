//go:build integration

package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/ordos"
)

// fakeOrdos answers ordos's element list with one page.
func fakeOrdos(t *testing.T, page string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/elements" || r.Header.Get("Authorization") != "Bearer ordos-token" {
			http.Error(w, "unexpected request", http.StatusTeapot)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(page))
	}))
	t.Cleanup(server.Close)
	return server
}

// servedWithOrdos serves a board that reads ordos with a fixed token.
func servedWithOrdos(t *testing.T) *board {
	t.Helper()
	return serveWith(t, func(options *api.Options) {
		options.Ordos = ordos.NewReader(func(context.Context, calls.Authentication, string) (string, error) {
			return "ordos-token", nil
		}, nil)
	})
}

// setOrdosAddress saves the ordos address as an administrator.
func setOrdosAddress(t *testing.T, admin *caller, address string) {
	t.Helper()
	saving := editable(settings(t, admin))
	saving["ordosAddress"] = address
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/settings", body: saving}),
		http.StatusOK, "saving the ordos address")
}

// ordosRuns reads the runs ordos is executing as a caller.
func ordosRuns(t *testing.T, who *caller) api.OrdosRunsBody {
	t.Helper()
	answered := who.get(t, "/ordos/runs")
	mustStatus(t, answered, http.StatusOK, "reading the runs in ordos")
	var body api.OrdosRunsBody
	answered.into(t, &body)
	return body
}

func TestOrdosRunsNameTheirIntents(t *testing.T) {
	ordosServer := fakeOrdos(t, `{"items": [
		{"type": "intent", "id": "ord-1", "active": [
			{"id": "run-7", "workflow": "coding", "state": "running", "step": "implement",
			 "since": "2026-12-01T10:00:00Z",
			 "steps": [{"name": "plan", "state": "done"}, {"name": "implement", "state": "current"}]},
			{"id": "run-8", "workflow": "review", "state": "queued", "since": "2026-12-01T10:05:00Z"}]},
		{"type": "intent", "id": "ord-99", "active": [
			{"id": "run-9", "workflow": "coding", "state": "paused", "since": "2026-12-01T09:00:00Z"}]},
		{"type": "repository", "id": "ord-1", "active": [
			{"id": "run-10", "workflow": "index", "state": "running", "since": "2026-12-01T09:00:00Z"}]}
	]}`)
	board := servedWithOrdos(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ana.intent(t, "ORD-1", "Something to do")
	setOrdosAddress(t, ana, ordosServer.URL+"/")
	reader := board.account(t, "reader", access.RoleReader)

	body := ordosRuns(t, reader)
	if body.Problem != "" {
		t.Fatalf("reading ordos reported %q", body.Problem)
	}
	if len(body.Items) != 3 {
		t.Fatalf("items are %+v, want the three runs of intents", body.Items)
	}
	first := body.Items[0]
	if first.ID != "run-7" || first.Intent != "ORD-1" || first.Title != "Something to do" ||
		first.Step != "implement" || len(first.Steps) != 2 || first.Since != "2026-12-01T10:00:00Z" {
		t.Errorf("the first run is %+v", first)
	}
	if first.URL != ordosServer.URL+"/runs/run-7" {
		t.Errorf("the first run links to %q", first.URL)
	}
	if second := body.Items[1]; second.ID != "run-8" || second.Intent != "ORD-1" || second.State != "queued" {
		t.Errorf("the second run is %+v", second)
	}
	// ordos may run for an intent this board does not hold.
	if unknown := body.Items[2]; unknown.Element != "ord-99" || unknown.Intent != "" || unknown.Title != "" {
		t.Errorf("the run of an unknown intent is %+v", unknown)
	}
}

func TestOrdosRunsExplainWhyOrdosCannotBeRead(t *testing.T) {
	board := servedWithOrdos(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	if body := ordosRuns(t, ana); body.Problem == "" || body.Address != "" || len(body.Items) != 0 {
		t.Errorf("without an address, the answer is %+v", body)
	}

	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret detail", http.StatusForbidden)
	}))
	t.Cleanup(refusing.Close)
	setOrdosAddress(t, ana, refusing.URL)
	body := ordosRuns(t, ana)
	if body.Problem == "" || len(body.Items) != 0 || body.Address != refusing.URL {
		t.Errorf("a refusing ordos is answered with %+v", body)
	}
}

func TestOrdosRunsWithoutSigningKeyExplainIt(t *testing.T) {
	ordosServer := fakeOrdos(t, `{"items": []}`)
	// The default reader uses the sender, which has no signing credentials here.
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	setOrdosAddress(t, ana, ordosServer.URL)
	if body := ordosRuns(t, ana); body.Problem == "" {
		t.Errorf("without a signing key, the answer is %+v", body)
	}
}

func TestOrdosRunsIdentifyTheBoardAsItsCallsToOrdosDo(t *testing.T) {
	var modes []calls.Authentication
	board := serveWith(t, func(options *api.Options) {
		options.Ordos = ordos.NewReader(func(_ context.Context, mode calls.Authentication, _ string) (string, error) {
			modes = append(modes, mode)
			return "", errors.New("no token in this test")
		}, nil)
	})
	ana := board.account(t, "ana", access.RoleAdmin)
	setOrdosAddress(t, ana, "https://ordos.example.net")

	ordosRuns(t, ana)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/webhooks", body: map[string]any{
		"id": "start", "name": "Ask ordos", "trigger": "intent.created", "method": "POST",
		"endpoint": "https://ordos.example.net/api/v1/hooks/board", "authentication": "federation",
		"audience": "https://ordos.example.net", "enabled": true,
	}}), http.StatusCreated, "configuring a federation webhook to ordos")
	ordosRuns(t, ana)

	if len(modes) != 2 || modes[0] != calls.AsService || modes[1] != calls.AsFederation {
		t.Errorf("the board identified itself as %q, want service then federation", modes)
	}
}
