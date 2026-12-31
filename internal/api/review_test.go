//go:build integration

package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

func TestPendingIsPerReader(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	beatriz := board.account(t, "beatriz", access.RoleReader)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		raw: recording("ORD-1", 1, "9f2c1a")}), http.StatusCreated, "ordos filing a proof")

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
		t.Fatalf("a new recording waits on ana (%t) and beatriz (%t)", pending(ana), pending(beatriz))
	}

	proof := ana.get(t, "/intents/ORD-1/proof")
	mustStatus(t, proof, http.StatusOK, "reading the recording")
	var recorded struct {
		ID string `json:"id"`
	}
	proof.into(t, &recorded)

	// Reading the page does not mark it: saying so is a deliberate act.
	if !pending(ana) {
		t.Error("opening a recording marked it read")
	}
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/notifications:markRead"}),
		http.StatusNoContent, "ana acknowledging the intent's notifications")

	if pending(ana) {
		t.Error("a recording ana has read is still waiting on her")
	}
	if !pending(beatriz) {
		t.Error("ana reading a recording marked it read for beatriz")
	}
}

func TestProofReplacementIsPending(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		raw: recording("ORD-1", 1, "9f2c1a")}), http.StatusCreated, "filing the first recording")

	first := ana.get(t, "/intents/ORD-1/proof")
	var filed struct {
		ID  string `json:"id"`
		Run int    `json:"run"`
	}
	first.into(t, &filed)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/notifications:markRead"}),
		http.StatusNoContent, "reading it")

	board.now = board.now.Add(time.Minute)
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		raw: recording("ORD-1", 2, "aa22bb")}), http.StatusCreated, "filing a second recording")

	answered := ana.get(t, "/intents/ORD-1/proof")
	mustStatus(t, answered, http.StatusOK, "reading the recording")
	answered.into(t, &filed)
	if filed.Run != 2 {
		t.Fatalf("the intent holds run %d, want the latest filing", filed.Run)
	}

	one := ana.get(t, "/intents/ORD-1")
	var body struct {
		Pending bool `json:"pending"`
	}
	one.into(t, &body)
	if !body.Pending {
		t.Errorf("a new recording is not pending again")
	}
}

func TestProofCommentUsesIntentThread(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		raw: recording("ORD-1", 1, "9f2c1a")}), http.StatusCreated, "filing the recording")
	proof := ana.get(t, "/intents/ORD-1/proof")
	var recorded struct {
		ID string `json:"id"`
	}
	proof.into(t, &recorded)

	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/topics",
		body: map[string]any{"id": "ideas", "title": "Ideas"}}), http.StatusCreated, "create a brainstorm")
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/topics/ideas/comments",
		body: map[string]any{"text": "Review this proof", "proof": recorded.ID}}), http.StatusUnprocessableEntity, "proof is not a brainstorm comment field")

	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Can we start this?"}}), http.StatusCreated, "commenting on the intent")
	board.now = board.now.Add(time.Minute)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "The second scenario looks wrong.", "proof": recorded.ID}}), http.StatusCreated, "commenting on the recording")

	answered := ana.get(t, "/intents/ORD-1/comments")
	mustStatus(t, answered, http.StatusOK, "reading the conversation")
	var thread struct {
		Items []struct {
			Text  string `json:"text"`
			Proof string `json:"proof"`
			Mine  bool   `json:"mine"`
		} `json:"items"`
	}
	answered.into(t, &thread)
	if len(thread.Items) != 2 {
		t.Fatalf("the conversation holds %d comments, want both", len(thread.Items))
	}
	if thread.Items[1].Proof != recorded.ID {
		t.Errorf("the second comment records %q as which filing it was about", thread.Items[1].Proof)
	}
	if !thread.Items[0].Mine {
		t.Errorf("ana's own comment is not marked as hers")
	}
}

func TestAutomatedCommentAuthor(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Coding it now.", "step": "code"}}), http.StatusCreated, "ordos commenting")

	answered := ana.get(t, "/intents/ORD-1/comments")
	mustStatus(t, answered, http.StatusOK, "reading the conversation")
	var thread struct {
		Items []struct {
			Author struct {
				Account string `json:"account"`
				Kind    string `json:"kind"`
			} `json:"author"`
			Step string `json:"step"`
			Mine bool   `json:"mine"`
		} `json:"items"`
		Unread int `json:"unread"`
	}
	answered.into(t, &thread)
	if len(thread.Items) != 1 {
		t.Fatalf("the conversation holds %d comments", len(thread.Items))
	}
	if thread.Items[0].Mine {
		t.Error("an automated reply is marked as ana's own comment")
	}
	if thread.Items[0].Author.Kind != "service" || thread.Items[0].Step != "code" {
		t.Errorf("the comment is recorded as %+v", thread.Items[0])
	}
	if thread.Unread != 1 {
		t.Errorf("%d comments are unread, want the one ordos wrote", thread.Unread)
	}
}

func TestNewCommentsRemainUnread(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "A question."}}), http.StatusCreated, "ordos asking")

	unread := func() int {
		t.Helper()
		answered := ana.get(t, "/intents/ORD-1/comments")
		mustStatus(t, answered, http.StatusOK, "reading the conversation")
		var body struct {
			Unread int `json:"unread"`
		}
		answered.into(t, &body)
		return body.Unread
	}
	if unread() != 1 {
		t.Fatalf("%d comments are unread, want the one ordos wrote", unread())
	}
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/notifications:markRead"}),
		http.StatusNoContent, "marking the intent's notifications read")
	if unread() != 0 {
		t.Errorf("%d comments are unread after marking them read", unread())
	}

	board.now = board.now.Add(time.Minute)
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Another question."}}), http.StatusCreated, "ordos asking again")
	if unread() != 1 {
		t.Errorf("%d comments are unread, want the one written afterwards", unread())
	}
}

func TestIntentListSummaries(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	ordos := board.program(t, "ordos", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	ana.intent(t, "ORD-2", "Something else")
	mustStatus(t, ordos.send(t, request{method: http.MethodPut, path: "/intents/ORD-1/proof",
		raw: recording("ORD-1", 1, "9f2c1a")}), http.StatusCreated, "filing a recording")
	mustStatus(t, ordos.send(t, request{method: http.MethodPost, path: "/intents/ORD-2/comments",
		body: map[string]any{"text": "A question about ORD-2."}}), http.StatusCreated, "ordos asking")

	answered := ana.get(t, "/intents")
	mustStatus(t, answered, http.StatusOK, "reading the intent list")
	var listed struct {
		Items []api.IntentBody `json:"items"`
	}
	answered.into(t, &listed)
	if len(listed.Items) != 2 {
		t.Fatalf("the list reads %+v", listed)
	}
	for _, item := range listed.Items {
		switch item.ID {
		case "ORD-1":
			if item.Proof == nil || !item.Pending {
				t.Errorf("ORD-1 reads %+v", item)
			}
		case "ORD-2":
			if item.Comments != 1 || item.Unread != 1 || !item.Pending {
				t.Errorf("ORD-2 reads %+v", item)
			}
		}
		if item.Written {
			t.Errorf("%s has no document and reports itself written", item.ID)
		}
	}
	// A subsequent comment from the reader must not replace the unread preview.
	board.now = board.now.Add(time.Minute)
	mustStatus(t, ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-2/comments",
		body: map[string]any{"text": "My own note."}}), http.StatusCreated, "adding a personal note")
	top := ana.get(t, "/notifications?unread=true&perIntent=top")
	mustStatus(t, top, http.StatusOK, "reading pending notifications")
	var pending struct {
		Items []api.NotificationBody `json:"items"`
	}
	top.into(t, &pending)
	found := false
	for _, one := range pending.Items {
		if one.Intent == "ORD-2" {
			found = true
		}
	}
	if !found {
		t.Error("the unread comment disappeared from the pending notifications")
	}
}

func TestErrorResponseFormat(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)

	missing := ana.get(t, "/intents/ORD-404")
	mustStatus(t, missing, http.StatusNotFound, "reading an intent that does not exist")
	refusal := missing.failure(t)
	if refusal.Code != api.NotFound || refusal.Message == "" {
		t.Errorf("the refusal is %+v", refusal)
	}
	invalid := ana.send(t, request{method: http.MethodPost, path: "/intents",
		body: map[string]any{"title": ""}})
	if invalid.status != http.StatusBadRequest && invalid.status != http.StatusUnprocessableEntity {
		t.Fatalf("writing an intent with no title: %s", describe(invalid))
	}
	fields := invalid.failure(t)
	if fields.Code != api.InvalidArgument || len(fields.Details) == 0 || fields.Details[0].Field == "" {
		t.Errorf("the refusal is %+v, want a named field", fields)
	}
}

func TestCommentParentIsolation(t *testing.T) {
	board := serve(t)
	ana := board.program(t, "agent", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	ana.intent(t, "ORD-2", "Something else")

	written := ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Can we start this?"}})
	mustStatus(t, written, http.StatusCreated, "writing a comment")
	var comment struct {
		ID string `json:"id"`
	}
	written.into(t, &comment)

	mustStatus(t, ana.send(t, request{method: http.MethodDelete,
		path: "/intents/ORD-2/comments/" + comment.ID}), http.StatusNotFound,
		"deleting it under another intent")

	edited := ana.send(t, request{method: http.MethodPut,
		path: "/intents/ORD-1/comments/" + comment.ID,
		body: map[string]any{"text": "Can we start this today?"}})
	mustStatus(t, edited, http.StatusOK, "editing your own comment")
	var read struct {
		Text   string `json:"text"`
		Edited string `json:"edited"`
	}
	edited.into(t, &read)
	if read.Text != "Can we start this today?" || read.Edited == "" {
		t.Errorf("the comment reads %+v", read)
	}
	mustStatus(t, ana.send(t, request{method: http.MethodDelete,
		path: "/intents/ORD-1/comments/" + comment.ID}), http.StatusNoContent, "deleting it")
}

func TestIntegrationCanEditIntentCommentsAndReaderCannot(t *testing.T) {
	board := serve(t)
	ana := board.account(t, "ana", access.RoleAdmin)
	agent := board.program(t, "agent", access.RoleIntegration)
	ana.intent(t, "ORD-1", "Something to do")
	written := ana.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments",
		body: map[string]any{"text": "Mine."}})
	mustStatus(t, written, http.StatusCreated, "writing a comment")
	var comment struct {
		ID string `json:"id"`
	}
	written.into(t, &comment)

	// The agent may edit a comment regardless of its author.
	mustStatus(t, agent.send(t, request{method: http.MethodPut,
		path: "/intents/ORD-1/comments/" + comment.ID,
		body: map[string]any{"text": "Changed."}}), http.StatusOK, "an agent changing a comment")

	// Readers cannot edit comments.
	reader := board.account(t, "reader", access.RoleReader)
	mustStatus(t, reader.send(t, request{method: http.MethodPut,
		path: "/intents/ORD-1/comments/" + comment.ID,
		body: map[string]any{"text": "No."}}), http.StatusForbidden, "a reader changing a comment")
}

func TestCommentFieldsAreValidated(t *testing.T) {
	b := serve(t)
	user := b.account(t, "author", access.RoleAdmin)
	user.intent(t, "ORD-1", "Work")
	created := user.send(t, request{method: http.MethodPost, path: "/objects", raw: []byte("hello"), headers: map[string]string{"X-File-Name": "hello.txt"}})
	mustStatus(t, created, http.StatusCreated, "upload attachment")
	var file struct {
		ID string `json:"id"`
	}
	created.into(t, &file)
	for name, body := range map[string]map[string]any{
		"repeated attachment":       {"text": "Hello", "files": []string{file.ID, file.ID}},
		"oversized proof reference": {"text": "Hello", "proof": strings.Repeat("é", 101)},
	} {
		t.Run(name, func(t *testing.T) {
			mustStatus(t, user.send(t, request{method: http.MethodPost, path: "/intents/ORD-1/comments", body: body}), http.StatusBadRequest, "reject "+name)
			var one api.IntentBody
			user.get(t, "/intents/ORD-1").into(t, &one)
			if one.Comments != 0 {
				t.Fatal("rejected comment persisted")
			}
		})
	}
}
