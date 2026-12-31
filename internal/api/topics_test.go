//go:build integration

package api_test

import (
	"net/http"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/api"
)

func TestStartingATakenTopicIsAConflict(t *testing.T) {
	b := serve(t)
	user := b.account(t, "author", access.RoleAdmin)
	create := request{method: http.MethodPost, path: "/topics", body: map[string]any{"id": "taken", "title": "First", "message": "Hello"}}
	mustStatus(t, user.send(t, create), http.StatusCreated, "create named topic")
	mustStatus(t, user.send(t, create), http.StatusConflict, "duplicate topic")
	var topic api.TopicBody
	user.get(t, "/topics/taken").into(t, &topic)
	if topic.Comments != 1 {
		t.Fatalf("the duplicate added a message: %+v", topic)
	}
}

func TestTopicReadMarkersBelongToEachReader(t *testing.T) {
	b := serve(t)
	author := b.account(t, "author", access.RoleAdmin)
	reader := b.account(t, "reader", access.RoleReader)
	other := b.account(t, "other", access.RoleReader)
	mustStatus(t, author.send(t, request{method: http.MethodPost, path: "/topics", body: map[string]any{
		"id": "discussion", "title": "Discussion", "message": "A question",
	}}), http.StatusCreated, "start discussion")
	unread := func(who *caller) int {
		t.Helper()
		var topic api.TopicBody
		who.get(t, "/topics/discussion").into(t, &topic)
		return topic.Unread
	}
	if unread(reader) != 1 || unread(other) != 1 || unread(author) != 0 {
		t.Fatal("initial unread counts must exclude only the author")
	}
	mark := request{method: http.MethodPost, path: "/topics/discussion/comments:markRead"}
	mustStatus(t, reader.send(t, mark), http.StatusNoContent, "mark topic read")
	mustStatus(t, reader.send(t, mark), http.StatusNoContent, "repeat marker")
	if unread(reader) != 0 || unread(other) != 1 {
		t.Fatal("read marker must affect only its caller")
	}
	mustStatus(t, reader.send(t, request{method: http.MethodPost, path: "/topics/missing/comments:markRead"}), http.StatusNotFound, "missing parent")
	mustStatus(t, b.anonymous(t, mark), http.StatusForbidden, "anonymous marker")
	if err := b.accounts.CreateIdentity(t.Context(), access.Identity{
		ID: "unassigned", Kind: access.OfUser, Enabled: true,
	}, password, b.now); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, b.signIn(t, "unassigned").send(t, mark), http.StatusForbidden, "marker without read permission")
	b.now = b.now.Add(time.Second)
	mustStatus(t, author.send(t, request{method: http.MethodPost, path: "/topics/discussion/comments", body: map[string]any{
		"text": "A later question",
	}}), http.StatusCreated, "later comment")
	if unread(reader) != 1 || unread(other) != 2 {
		t.Fatal("comments after the marker must remain unread")
	}
}

func TestTopicListWithoutCommentAccess(t *testing.T) {
	b := serve(t)
	admin := b.account(t, "ana", access.RoleAdmin)
	mustStatus(t, admin.send(t, request{method: http.MethodPut, path: "/iam/roles/catalog?allowMissing=true", headers: map[string]string{"If-None-Match": "*"}, body: map[string]any{"permissions": []string{"topics.list"}}}), http.StatusOK, "create catalog role")
	reader := b.account(t, "bea", "catalog")
	mustStatus(t, admin.send(t, request{method: http.MethodPost, path: "/topics", body: map[string]any{"id": "work", "title": "Planning", "message": "Private notes"}}), http.StatusCreated, "create topic")
	mustStatus(t, reader.get(t, "/topics/work/comments"), http.StatusForbidden, "read comments")
	for path, want := range map[string]int{"/topics": 1, "/topics?search=Planning": 1, "/topics?search=Private": 0} {
		var page struct {
			Items []api.TopicBody `json:"items"`
		}
		result := reader.get(t, path)
		mustStatus(t, result, http.StatusOK, path)
		result.into(t, &page)
		if len(page.Items) != want || (want == 1 && page.Items[0].Preview != "") {
			t.Errorf("%s exposed comments: %+v", path, page.Items)
		}
	}
}
