//go:build integration

package api_test

import (
	"net/http"
	"strings"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

func TestIntentPatchRollsBackOnInvalidDependencies(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	admin.intent(t, "ORD-1", "Original")
	mustStatus(t, admin.send(t, request{method: http.MethodPatch, path: "/intents/ORD-1", body: map[string]any{"title": "Changed", "dependencies": []string{"ORD-1"}}}), http.StatusConflict, "cyclic dependency")
	var one api.IntentBody
	admin.get(t, "/intents/ORD-1").into(t, &one)
	if one.Title != "Original" {
		t.Fatal("failed patch changed the document")
	}
	var feed struct {
		Items []api.NotificationBody `json:"items"`
	}
	admin.get(t, "/intents/ORD-1/notifications").into(t, &feed)
	if len(feed.Items) != 1 {
		t.Fatalf("failed patch emitted events: %+v", feed.Items)
	}
}

func TestEventsAreRecordedOnce(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	agent := b.program(t, "ordos", access.RoleIntegration)
	admin.intent(t, "ORD-1", "First")
	comment := request{method: http.MethodPost, path: "/intents/ORD-1/comments", body: map[string]any{"text": "Review this"}, headers: map[string]string{"Idempotency-Key": "comment-1"}}
	for range 2 {
		mustStatus(t, agent.send(t, comment), http.StatusCreated, "retry comment")
	}
	proof := request{method: http.MethodPut, path: "/intents/ORD-1/proof", raw: recording("ORD-1", 1, "tip"), headers: map[string]string{"Idempotency-Key": "proof-1"}}
	for range 2 {
		mustStatus(t, agent.send(t, proof), http.StatusCreated, "retry proof")
	}
	run := map[string]any{"id": "run-1", "intent": "ORD-1", "request": "!42"}
	mustStatus(t, agent.send(t, request{method: http.MethodPost, path: "/runs", body: run}), http.StatusCreated, "ready merge request")
	for range 2 {
		mustStatus(t, agent.send(t, request{method: http.MethodPut, path: "/runs/run-1", body: run}), http.StatusOK, "repeat run report")
	}
	var feed struct {
		Items []api.NotificationBody `json:"items"`
	}
	admin.get(t, "/intents/ORD-1/notifications").into(t, &feed)
	counts := map[string]int{}
	for _, one := range feed.Items {
		counts[one.Kind]++
	}
	for _, kind := range []string{"intent.created", "intent.comment", "proof.created", "run.mergeRequest.ready"} {
		if counts[kind] != 1 {
			t.Fatalf("event counts: %v", counts)
		}
	}
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/notifications:markRead"}), http.StatusNoContent, "acknowledge events")
	var one api.IntentBody
	admin.get(t, "/intents/ORD-1").into(t, &one)
	if one.Pending || one.Unread != 0 {
		t.Fatalf("acknowledged intent remains pending: %+v", one)
	}
	mustStatus(t, admin.get(t, "/intents/missing/comments"), http.StatusNotFound, "missing parent")
}

// A rejected first message leaves neither the topic nor its events behind.
func TestTopicFirstMessageFailureLeavesNoTopicOrEvents(t *testing.T) {
	b := serve(t)
	user := b.account(t, "author", access.RoleAdmin)
	// Huma counts characters; storage enforces bytes. This reaches domain validation.
	rejected := user.send(t, request{method: http.MethodPost, path: "/topics", body: map[string]any{
		"id": "atomic", "title": "First message", "message": strings.Repeat("é", 10001),
	}})
	mustStatus(t, rejected, http.StatusBadRequest, "reject oversized message")
	mustStatus(t, user.get(t, "/topics/atomic"), http.StatusNotFound, "failed creation leaves no topic")
	var feed struct {
		Items []api.NotificationBody `json:"items"`
	}
	response := user.get(t, "/notifications")
	mustStatus(t, response, http.StatusOK, "read events")
	response.into(t, &feed)
	if len(feed.Items) != 0 {
		t.Fatalf("failed creation emitted events: %+v", feed.Items)
	}
	created := user.send(t, request{method: http.MethodPost, path: "/topics", body: map[string]any{
		"id": "atomic", "title": "First message", "message": "Hello",
	}})
	mustStatus(t, created, http.StatusCreated, "retry corrected creation")
	var topic api.TopicBody
	created.into(t, &topic)
	if topic.Comments != 1 {
		t.Fatalf("topic: %+v", topic)
	}
	var conversation struct {
		Items []api.CommentBody `json:"items"`
	}
	user.get(t, "/topics/atomic/comments").into(t, &conversation)
	if len(conversation.Items) != 1 || conversation.Items[0].Author.Account != "author" || !conversation.Items[0].Mine {
		t.Fatalf("first message: %+v", conversation)
	}
	user.get(t, "/notifications").into(t, &feed)
	if len(feed.Items) != 2 {
		t.Fatalf("creation events: %+v", feed.Items)
	}
}

func TestIntentEditDetectsConcurrentChanges(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "admin", access.RoleAdmin)
	admin.intent(t, "ORD-1", "Original")
	admin.intent(t, "ORD-2", "Dependency")
	const path = "/intents/ORD-1"
	read := admin.get(t, path)
	var body api.IntentBody
	read.into(t, &body)
	original := read.header.Get("ETag")
	if original == "" || body.ETag != original {
		t.Fatalf("ETag header %q, body %q", original, body.ETag)
	}
	send := func(method, etag string, body map[string]any) answer {
		t.Helper()
		headers := map[string]string{}
		if etag != "" {
			headers["If-Match"] = etag
		}
		return admin.send(t, request{method: method, path: path, headers: headers, body: body})
	}
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: path + ":transition", body: map[string]any{"state": "coding"}}), http.StatusOK, "transition")
	edited := send(http.MethodPatch, original, map[string]any{"title": "Updated", "dependencies": []string{"ORD-2"}})
	mustStatus(t, edited, http.StatusOK, "edit at the version read, after a transition")
	mustStatus(t, send(http.MethodPatch, original, map[string]any{"title": "Lost", "dependencies": []string{}}), http.StatusPreconditionFailed, "stale edit")
	mustStatus(t, send(http.MethodPut, original, map[string]any{"title": "Lost"}), http.StatusPreconditionFailed, "stale replacement")
	if got := admin.get(t, path).header.Get("ETag"); got != edited.header.Get("ETag") {
		t.Fatal("a refused edit changed the document")
	}
	var links struct{ After []api.IntentBody }
	admin.get(t, path+"/dependencies").into(t, &links)
	if len(links.After) != 1 {
		t.Fatalf("a refused edit changed the dependencies: %+v", links.After)
	}
	mustStatus(t, send(http.MethodPut, edited.header.Get("ETag"), map[string]any{"title": "Replaced"}), http.StatusOK, "replacement at the version read")
	mustStatus(t, send(http.MethodPatch, "", map[string]any{"title": "Any version"}), http.StatusOK, "edit without a version")
}
