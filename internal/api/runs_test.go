//go:build integration

package api_test

import (
	"net/http"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

func TestMergeRequestLeavingDraftNotifies(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")

	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/runs", body: map[string]any{
		"id": "run-1", "intent": "ORD-1", "request": "!142 draft",
	}}), http.StatusCreated, "reporting a draft merge request")

	pending := func() bool {
		t.Helper()
		answered := ana.get(t, "/intents/ORD-1")
		mustStatus(t, answered, http.StatusOK, "reading the intent")
		var body struct {
			Pending bool `json:"pending"`
		}
		answered.into(t, &body)
		return body.Pending
	}
	if pending() {
		t.Fatal("a draft merge request is already pending")
	}

	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/runs/run-1", body: map[string]any{
		"intent": "ORD-1", "request": "!142",
	}}), http.StatusOK, "leaving draft")

	if !pending() {
		t.Fatal("leaving draft did not make the intent pending")
	}

	found := ana.get(t, "/intents/ORD-1/notifications")
	mustStatus(t, found, http.StatusOK, "reading the intent's notifications")
	var listed struct {
		Items []api.NotificationBody `json:"items"`
	}
	found.into(t, &listed)
	seen := false
	for _, one := range listed.Items {
		if one.Kind == "run.mergeRequest.ready" {
			seen = true
		}
	}
	if !seen {
		t.Errorf("notifications are %+v, want run.mergeRequest.ready", listed.Items)
	}

	// Reporting progress that still says draft is not a new notification.
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/runs/run-1", body: map[string]any{
		"intent": "ORD-1", "request": "!142 draft",
	}}), http.StatusOK, "back to draft")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/runs/run-1", body: map[string]any{
		"intent": "ORD-1", "request": "!142 draft",
	}}), http.StatusOK, "still draft")
	stillOne := ana.get(t, "/intents/ORD-1/notifications")
	stillOne.into(t, &listed)
	total := 0
	for _, one := range listed.Items {
		if one.Kind == "run.mergeRequest.ready" {
			total++
		}
	}
	if total != 1 {
		t.Errorf("run.mergeRequest.ready fired %d times, want one", total)
	}
}

func TestLatestRunPerIntent(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Has two reports")
	ana.intent(t, "ORD-2", "Has one report")
	ana.intent(t, "ORD-3", "Has none")

	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/runs", body: map[string]any{
		"id": "run-1a", "intent": "ORD-1", "steps": []map[string]any{{"name": "test", "status": "done"}},
	}}), http.StatusCreated, "reporting the first run for ORD-1")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/runs", body: map[string]any{
		"id": "run-1b", "intent": "ORD-1", "steps": []map[string]any{{"name": "code", "status": "done"}, {"name": "test", "status": "now"}},
	}}), http.StatusCreated, "reporting the latest run for ORD-1")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/runs", body: map[string]any{
		"id": "run-2a", "intent": "ORD-2", "steps": []map[string]any{{"name": "code", "status": "done"}},
	}}), http.StatusCreated, "reporting the only run for ORD-2")

	grouped := ana.get(t, "/runs?group=intent")
	mustStatus(t, grouped, http.StatusOK, "listing runs grouped by intent")
	var page struct {
		Items []api.RunBody `json:"items"`
	}
	grouped.into(t, &page)
	if len(page.Items) != 2 {
		t.Fatalf("grouped runs are %+v, want one row for ORD-1 and one for ORD-2", page.Items)
	}
	byIntent := map[string]api.RunBody{}
	for _, one := range page.Items {
		byIntent[one.Intent] = one
	}
	if run, ok := byIntent["ORD-1"]; !ok || run.ID != "run-1b" || len(run.Steps) != 2 {
		t.Errorf("ORD-1's grouped row is %+v, want its latest run with its steps", run)
	}
	if run, ok := byIntent["ORD-2"]; !ok || run.ID != "run-2a" {
		t.Errorf("ORD-2's grouped row is %+v, want its only run", run)
	}
	if _, ok := byIntent["ORD-3"]; ok {
		t.Error("ORD-3 has no reported run and should not appear")
	}

	// The ungrouped listing still reports one row per report.
	ungrouped := ana.get(t, "/runs")
	mustStatus(t, ungrouped, http.StatusOK, "listing runs")
	ungrouped.into(t, &page)
	if len(page.Items) != 3 {
		t.Errorf("ungrouped runs are %+v, want one row per report", page.Items)
	}

	// group=intent with intent= narrows the single grouped row the same way.
	narrowed := ana.get(t, "/runs?group=intent&intent=ORD-1")
	mustStatus(t, narrowed, http.StatusOK, "listing ORD-1's grouped run")
	narrowed.into(t, &page)
	if len(page.Items) != 1 || page.Items[0].ID != "run-1b" {
		t.Errorf("ORD-1's narrowed grouped row is %+v, want just run-1b", page.Items)
	}
}
