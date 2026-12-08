//go:build integration

package api_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

func TestIntentListPagesFiltersAndTracksPending(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	for i := 1; i <= 31; i++ {
		ana.intent(t, fmt.Sprintf("ORD-%d", i), fmt.Sprintf("Task %d", i))
	}
	// The only match is beyond the first page.
	mustStatus(t, ana.send(t, request{method: http.MethodPatch, path: "/intents/ORD-31", body: map[string]any{
		"want": "reduce the deploy window",
	}}), http.StatusOK, "editing the summary")
	read := func(path string) (ids []string, next string) {
		t.Helper()
		response := ana.get(t, "/intents"+path)
		mustStatus(t, response, http.StatusOK, "reading an intent page")
		var body struct {
			Items []api.IntentBody `json:"items"`
			Next  string           `json:"next"`
		}
		response.into(t, &body)
		for _, row := range body.Items {
			ids = append(ids, row.ID)
		}
		return ids, body.Next
	}
	_, next := read("?limit=10")
	if next == "" {
		t.Fatal("missing continuation")
	}
	// Appending an intent after the first page must preserve the continuation.
	ana.intent(t, "ORD-32", "Earlier, appended after")
	ids, _ := read("?limit=10&cursor=" + url.QueryEscape(next))
	if fmt.Sprint(ids) != "[ORD-11 ORD-12 ORD-13 ORD-14 ORD-15 ORD-16 ORD-17 ORD-18 ORD-19 ORD-20]" {
		t.Fatalf("second page: %v", ids)
	}
	mustStatus(t, ana.get(t, "/intents?order=updated&cursor="+url.QueryEscape(next)), http.StatusBadRequest, "reusing a cursor with another order")
	ids, next = read("?limit=10&search=deploy")
	if fmt.Sprint(ids) != "[ORD-31]" || next != "" {
		t.Fatalf("search: %v next=%s", ids, next)
	}
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-30/comments", body: map[string]any{"text": "Please review"}}), http.StatusCreated, "commenting")
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-29/comments", body: map[string]any{"text": "My own comment"}}), http.StatusCreated, "commenting oneself")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-31/proof", raw: recording("ORD-31", 1, "abcd")}), http.StatusCreated, "recording a proof")

	pending, pendingNext := read("?limit=1&pending=true")
	if len(pending) != 1 || pendingNext == "" {
		t.Fatalf("pending page: %v %q", pending, pendingNext)
	}
	rest, _ := read("?limit=1&pending=true&cursor=" + url.QueryEscape(pendingNext))
	pending = append(pending, rest...)
	mustStatus(t, ana.get(t, "/intents?pending=false&cursor="+url.QueryEscape(pendingNext)), http.StatusBadRequest, "pending cursor query")
	foundPending := map[string]bool{}
	for _, id := range pending {
		foundPending[id] = true
	}
	if !foundPending["ORD-30"] || !foundPending["ORD-31"] {
		t.Fatalf("pending intents: %v, want ORD-30 (unread comment) and ORD-31 (unread proof)", pending)
	}
	if foundPending["ORD-29"] {
		t.Fatalf("pending intents: %v, ORD-29's comment is the caller's own", pending)
	}

	markAllRead := ana.send(t, request{method: http.MethodPost, path: "/notifications:markRead"})
	mustStatus(t, markAllRead, http.StatusNoContent, "marking everything read")
	after, _ := read("?limit=50&pending=true")
	if len(after) != 0 {
		t.Fatalf("pending after marking read: %v", after)
	}

	mustStatus(t, ana.get(t, "/intents?group=active"), http.StatusUnprocessableEntity, "removed group filter")
	mustStatus(t, ana.get(t, "/intents?cursor=invalid"), http.StatusBadRequest, "invalid cursor")
}

func TestBrainstormPagesSearchMessagesAndReturnPreviews(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	for i := 1; i <= 12; i++ {
		response := ana.send(t, request{method: http.MethodPost, path: "/topics", body: map[string]any{"id": fmt.Sprintf("topic-%02d", i), "title": fmt.Sprintf("Idea %d", i), "message": "First message"}})
		mustStatus(t, response, http.StatusCreated, "starting a brainstorm")
	}
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/topics", body: map[string]any{"id": "roadmap", "title": "Roadmap"}}), http.StatusCreated, "starting roadmap discussion")
	board.now = board.now.Add(time.Second)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/topics/topic-01/comments", body: map[string]any{"text": "Réduire les requêtes"}}), http.StatusCreated, "replying")
	read := func(path string) (items []api.TopicBody, next string) {
		t.Helper()
		response := ana.get(t, "/topics"+path)
		mustStatus(t, response, http.StatusOK, "reading brainstorms")
		var body struct {
			Items []api.TopicBody `json:"items"`
			Next  string          `json:"next"`
		}
		response.into(t, &body)
		return body.Items, body.Next
	}
	_, next := read("?limit=10")
	items, next := read("?limit=10&cursor=" + url.QueryEscape(next))
	if len(items) != 2 || next != "" {
		t.Fatalf("second page: %+v %s", items, next)
	}
	items, next = read("?limit=10&search=requetes")
	if len(items) != 1 || items[0].ID != "topic-01" || items[0].Preview != "Réduire les requêtes" || next != "" {
		t.Fatalf("message search: %+v", items)
	}
	mustStatus(t, ana.send(t, request{method: http.MethodPut, path: "/topics/topic-01", body: map[string]any{"title": "Idea 1", "archived": true}}), http.StatusOK, "archiving")
	items, next = read("?search=requetes")
	if len(items) != 0 || next != "" {
		t.Fatalf("archived topic in open list: %+v", items)
	}
	items, next = read("?archived=true&search=requetes")
	if len(items) != 1 || next != "" {
		t.Fatalf("archived search: %+v", items)
	}
}

func TestNotificationsFeedAndMarkRead(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "First")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments", body: map[string]any{"text": "Question"}}), http.StatusCreated, "commenting")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof", raw: recording("ORD-1", 1, "abcd")}), http.StatusCreated, "filing a proof")

	read := func(path string) []api.NotificationBody {
		t.Helper()
		response := ana.get(t, path)
		mustStatus(t, response, http.StatusOK, "reading notifications")
		var body struct {
			Items []api.NotificationBody `json:"items"`
			Next  string                 `json:"next"`
		}
		response.into(t, &body)
		return body.Items
	}
	global := read("/notifications")
	if len(global) < 3 {
		t.Fatalf("global feed: %+v, want at least created/comment/proof", global)
	}
	perIntent := read("/intents/ORD-1/notifications")
	if len(perIntent) < 3 {
		t.Fatalf("per-intent feed: %+v", perIntent)
	}
	top := read("/notifications?unread=true&perIntent=top")
	if len(top) != 1 || top[0].Intent != "ORD-1" {
		t.Fatalf("top pending notification: %+v", top)
	}
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/notifications:markRead"}), http.StatusNoContent, "marking an intent's notifications read")
	after := read("/notifications?unread=true&perIntent=top")
	if len(after) != 0 {
		t.Fatalf("after marking read: %+v", after)
	}
}

func TestMalformedCursorPositionIsBadRequest(t *testing.T) {
	b := serve(t)
	user := b.account(t, "author", access.RoleAdmin)
	user.intent(t, "ORD-1", "Work")
	for path, query := range map[string]string{
		"/intents":                     `intents:["priority","",null,null,null,""]`,
		"/runs":                        `runs:["","",""]`,
		"/objects":                     "objects",
		"/notifications":               `notifications:[null,false,""]`,
		"/intents/ORD-1/comments":      `comments:["intent","ORD-1","","asc"]`,
		"/intents/ORD-1/notifications": `intent-notifications:["ORD-1"]`,
	} {
		t.Run(path, func(t *testing.T) {
			raw, err := json.Marshal(map[string]string{"query": query, "position": "broken"})
			if err != nil {
				t.Fatal(err)
			}
			response := user.get(t, path+"?cursor="+base64.RawURLEncoding.EncodeToString(raw))
			mustStatus(t, response, http.StatusBadRequest, "reject invalid position")
			if response.failure(t).Message != "invalid cursor position" {
				t.Fatalf("did not reach position validation: %s", response.raw)
			}
		})
	}
}
