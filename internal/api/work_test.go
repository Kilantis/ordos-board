//go:build integration

package api_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

func TestRoutePermissionAllowsOpenStateChanges(t *testing.T) {
	board := serve(t)
	human := board.account(t, "ana", access.RoleEditor)
	agent := board.program(t, "ordos", access.RoleIntegration)
	agent.intent(t, "ORD-1", "Something to do")
	for _, who := range []*caller{human, agent} {
		for _, state := range []string{"coding", "review", "written"} {
			mustStatus(t, who.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition", body: map[string]any{"state": state}}), http.StatusOK, "changing state with route permission")
		}
	}
	mustStatus(t, human.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition", body: map[string]any{"state": "missing"}}), http.StatusBadRequest, "unknown state")
	reader := board.account(t, "reader", access.RoleReader)
	mustStatus(t, reader.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition", body: map[string]any{"state": "coding"}}), http.StatusForbidden, "missing route permission")
}

// A person and ordos can both be moving one intent. A change that starts from a
// state the intent has left is refused rather than applied to whatever it is in.
func TestAStateChangeStartsFromWhatTheCallerSaw(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")

	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition",
		body: map[string]any{"state": "coding"}}), http.StatusOK, "ordos moving the intent")

	stale := ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition",
		body: map[string]any{"state": "released", "from": "written"}})
	mustStatus(t, stale, http.StatusConflict, "a change built on a state the intent has left")
}

// Editing a document is not moving work, and moving work is not reordering the
// roadmap. Each has its own operation and its own permission.
func TestDocumentStateAndOrderAreSeparate(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "First")
	ana.intent(t, "ORD-2", "Second")

	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition",
		body: map[string]any{"state": "coding"}}), http.StatusOK, "ordos moving the intent")
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-2:reorder",
		body: map[string]any{"position": 0}}), http.StatusOK, "reordering")

	answered := ana.send(t, request{method: http.MethodPut, path: "/intents/ORD-1",
		body: map[string]any{"title": "First, rewritten", "state": "released"}})
	mustStatus(t, answered, http.StatusOK, "rewriting the document")
	var body struct {
		Title string `json:"title"`
		State string `json:"state"`
	}
	answered.into(t, &body)
	if body.Title != "First, rewritten" {
		t.Errorf("the document was not rewritten: %+v", body)
	}
	if body.State != "coding" {
		t.Errorf("rewriting a document moved the intent to %s", body.State)
	}
	order := ana.get(t, "/intents?order=priority")
	mustStatus(t, order, http.StatusOK, "reading the priority order")
	var ordering struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	order.into(t, &ordering)
	if len(ordering.Items) != 2 || ordering.Items[0].ID != "ORD-2" {
		t.Errorf("the order is %+v, want the one that was set", ordering.Items)
	}
}

// The interface asks for a page at a time. A cursor belongs to the query it
// came from, so changing the filter halfway through is refused rather than
// answered with a page of something else.
func TestPagesAndCursors(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	for at := 1; at <= 5; at++ {
		ana.intent(t, fmt.Sprintf("ORD-%d", at), fmt.Sprintf("Intent %d", at))
	}
	first := ana.get(t, "/intents?limit=2")
	mustStatus(t, first, http.StatusOK, "reading the first page")
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Next  string `json:"next"`
		Total int    `json:"total"`
	}
	first.into(t, &page)
	if len(page.Items) != 2 || page.Total != 5 || page.Next == "" {
		t.Fatalf("the first page is %+v", page)
	}
	second := ana.get(t, "/intents?limit=2&cursor="+page.Next)
	mustStatus(t, second, http.StatusOK, "reading the second page")

	// The same cursor with another filter belongs to another query.
	mismatched := ana.get(t, "/intents?limit=2&search=Intent+3&cursor="+page.Next)
	mustStatus(t, mismatched, http.StatusBadRequest, "sending a cursor with another query")
	if code := mismatched.failure(t).Code; code != api.InvalidArgument {
		t.Errorf("the refusal is %s, want INVALID_ARGUMENT", code)
	}
	unreadable := ana.get(t, "/intents?cursor=not-a-cursor")
	mustStatus(t, unreadable, http.StatusBadRequest, "sending a cursor that cannot be read")

	// A filter nobody declared is a request for something other than what would
	// be answered. The framework's own validation answers 422, which is still
	// the one error format and the same category.
	for name, path := range map[string]string{
		"an unknown filter":                "/intents?limit=2&colour=blue",
		"a page bigger than the maximum":   "/intents?limit=500",
		"an order the board does not have": "/intents?order=colour",
	} {
		answered := ana.get(t, path)
		if answered.status != http.StatusUnprocessableEntity && answered.status != http.StatusBadRequest {
			t.Errorf("sending %s: %s", name, describe(answered))
			continue
		}
		refusal := answered.failure(t)
		if refusal.Code != api.InvalidArgument || len(refusal.Details) == 0 {
			t.Errorf("sending %s: the refusal is %+v", name, refusal)
		}
	}
}

// A report that never got its answer is retried, and must file one proof and one
// comment rather than two.
func TestRetriedReportsAreRecordedOnce(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")

	first := ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		headers: map[string]string{"Idempotency-Key": "report-1"}, raw: recording("ORD-1", 1, "9f2c1a")})
	mustStatus(t, first, http.StatusCreated, "filing a proof")
	again := ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		headers: map[string]string{"Idempotency-Key": "report-1"}, raw: recording("ORD-1", 1, "9f2c1a")})
	mustStatus(t, again, http.StatusCreated, "retrying the report")
	var filed, retried struct {
		ID string `json:"id"`
	}
	first.into(t, &filed)
	again.into(t, &retried)
	if filed.ID != retried.ID {
		t.Errorf("the retry filed %s, want the proof %s already filed", retried.ID, filed.ID)
	}

	comment := ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		headers: map[string]string{"Idempotency-Key": "comment-1"}, body: map[string]any{"text": "Coding it now."}})
	mustStatus(t, comment, http.StatusCreated, "writing a comment")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		headers: map[string]string{"Idempotency-Key": "comment-1"}, body: map[string]any{"text": "Coding it now."}}),
		http.StatusCreated, "retrying the comment")

	conversation := ana.get(t, "/intents/ORD-1/comments")
	mustStatus(t, conversation, http.StatusOK, "reading the conversation")
	var thread struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	conversation.into(t, &thread)
	if len(thread.Items) != 1 {
		t.Errorf("the conversation holds %d comments, want one", len(thread.Items))
	}
}

// Work that waits for itself can never start.
func TestDependenciesCannotCircle(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ana.intent(t, "ORD-1", "First")
	ana.intent(t, "ORD-2", "Second")

	mustStatus(t, ana.send(t, request{method: http.MethodPatch, path: "/intents/ORD-2",
		body: map[string]any{"dependencies": []string{"ORD-1"}}}), http.StatusOK, "recording a dependency")
	circle := ana.send(t, request{method: http.MethodPatch, path: "/intents/ORD-1",
		body: map[string]any{"dependencies": []string{"ORD-2"}}})
	mustStatus(t, circle, http.StatusConflict, "closing a circle")

	answered := ana.get(t, "/intents/ORD-1/dependencies")
	mustStatus(t, answered, http.StatusOK, "reading the dependencies")
	var both struct {
		After  []map[string]any `json:"after"`
		Before []map[string]any `json:"before"`
	}
	answered.into(t, &both)
	if len(both.After) != 0 || len(both.Before) != 1 {
		t.Errorf("ORD-1 comes after %v and is waited on by %v", both.After, both.Before)
	}
}

func TestFilteringByState(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "First")
	ana.intent(t, "ORD-2", "Second")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition",
		body: map[string]any{"state": "coding"}}), http.StatusOK, "moving one intent")

	page := func(query string) []string {
		t.Helper()
		answered := ana.get(t, "/intents"+query)
		mustStatus(t, answered, http.StatusOK, "listing "+query)
		var listed struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		answered.into(t, &listed)
		found := []string{}
		for _, one := range listed.Items {
			found = append(found, one.ID)
		}
		return found
	}
	if got := page("?state=coding"); len(got) != 1 || got[0] != "ORD-1" {
		t.Errorf("the state filter returned %v", got)
	}
	if got := page("?state=written"); len(got) != 1 || got[0] != "ORD-2" {
		t.Errorf("the backlog holds %v", got)
	}

}

func TestClosingPreservesContent(t *testing.T) {
	board := serve(t)
	admin := board.account(t, "admin", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	admin.intent(t, "ORD-1", "Keep this work")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments", body: map[string]any{"text": "Recorded discussion"}}), http.StatusCreated, "comment")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof", raw: recording("ORD-1", 1, "tip")}), http.StatusCreated, "proof")

	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:close",
		body: map[string]any{"state": "released"}}), http.StatusOK, "closing the intent")
	view := admin.get(t, "/intents/ORD-1")
	mustStatus(t, view, http.StatusOK, "read the closed intent")
	if !contains(view.raw, "Keep this work") {
		t.Fatalf("lost the document: %s", view.raw)
	}
	mustStatus(t, admin.get(t, "/intents/ORD-1/comments"), http.StatusOK, "read the conversation")
	mustStatus(t, admin.get(t, "/intents/ORD-1/proof"), http.StatusOK, "read the proof")

	var one api.IntentBody
	view.into(t, &one)
	if !one.Closed || one.State != "written" {
		t.Fatalf("closure changed state: %+v", one)
	}

	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:open",
		body: map[string]any{"state": "coding"}}), http.StatusOK, "reopening the intent")
}

func TestClosedIntentPermissionsAndComments(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	agent := b.program(t, "ordos", access.RoleIntegration)
	editor := b.account(t, "eli", access.RoleEditor)
	mustStatus(t, agent.send(t, request{method: http.MethodPost, path: "/intents", body: map[string]any{"title": "Closed", "state": "released"}}), http.StatusCreated, "create intent")
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:close"}), http.StatusOK, "close intent")
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/intents/ORD-1", body: map[string]any{"title": "Changed"}}), http.StatusConflict, "admin closed document")
	mustStatus(t, agent.send(t, request{method: http.MethodPut, path: "/intents/ORD-1", body: map[string]any{"title": "Changed"}}), http.StatusConflict, "closed document")
	mustStatus(t, agent.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition", body: map[string]any{"state": "coding"}}), http.StatusConflict, "ordinary state change")
	mustStatus(t, agent.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:open", body: map[string]any{"state": "coding"}}), http.StatusForbidden, "agent reopen denied")
	mustStatus(t, agent.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments", body: map[string]any{"text": "This is closed."}}), http.StatusCreated, "closed comment")
	mustStatus(t, editor.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:open", body: map[string]any{"state": "coding", "from": "released"}}), http.StatusOK, "editor reopen")
	mustStatus(t, agent.send(t, request{method: http.MethodPut, path: "/intents/ORD-1", body: map[string]any{"title": "Changed"}}), http.StatusOK, "edit reopened")
}

func TestTransitionToTheCurrentStateChangesNothing(t *testing.T) {
	b := serve(t)
	user := b.account(t, "author", access.RoleAdmin)
	user.intent(t, "ORD-1", "Work")
	var before api.IntentBody
	user.get(t, "/intents/ORD-1").into(t, &before)
	b.now = b.now.Add(time.Hour)
	response := user.send(t, request{method: http.MethodPost, path: "/intents/ORD-1:transition", body: map[string]any{"from": before.State, "state": before.State}})
	mustStatus(t, response, http.StatusOK, "repeat current state")
	var after api.IntentBody
	response.into(t, &after)
	if after.Moved != before.Moved || after.Updated != before.Updated {
		t.Fatalf("no-op changed timestamps: before %+v; after %+v", before, after)
	}
}

func TestDuplicateDependenciesAreRefused(t *testing.T) {
	b := serve(t)
	user := b.account(t, "author", access.RoleAdmin)
	user.intent(t, "ORD-1", "Original")
	user.intent(t, "ORD-2", "Dependency")
	duplicate := user.send(t, request{method: http.MethodPatch, path: "/intents/ORD-1", body: map[string]any{
		"title": "Changed", "dependencies": []string{"ORD-2", "ORD-2"},
	}})
	mustStatus(t, duplicate, http.StatusBadRequest, "reject duplicate dependencies")
	var one api.IntentBody
	user.get(t, "/intents/ORD-1").into(t, &one)
	if one.Title != "Original" {
		t.Fatal("rejected dependency edit changed the title")
	}
}

func TestDocumentNumbersSurviveUnrelatedEdit(t *testing.T) {
	user := serve(t).account(t, "author", access.RoleAdmin)
	const numbers = "[9007199254740993,0.1234567890123456789]"
	created := user.send(t, request{method: http.MethodPost, path: "/intents", raw: []byte(`{"title":"Test","document":[{"title":"Results","data":{"samples":` + numbers + `}}]}`)})
	mustStatus(t, created, http.StatusCreated, "create structured document")
	edited := user.send(t, request{method: http.MethodPatch, path: "/intents/ORD-1", body: map[string]string{"title": "Edited"}})
	mustStatus(t, edited, http.StatusOK, "edit only the title")
	if got := user.get(t, "/intents/ORD-1"); !contains(got.raw, numbers) {
		t.Errorf("changed values: %s", got.raw)
	}
}
