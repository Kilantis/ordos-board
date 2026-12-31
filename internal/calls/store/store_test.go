//go:build integration

package store_test

import (
	"context"
	"database/sql"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/calls/store"
	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/discussion"
	discussionStore "code.kilantis.com/ordos-board/internal/discussion/store"
	"code.kilantis.com/ordos-board/internal/intent"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	proofStore "code.kilantis.com/ordos-board/internal/proof/store"
	"code.kilantis.com/ordos-board/internal/storage"
)

func database(t *testing.T, path string) *db.Database {
	t.Helper()
	database, err := db.Open(t.Context(), db.Settings{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range []func() (string, fs.FS, error){configurationStore.Schema, intentStore.Schema, proofStore.Schema, discussionStore.Schema, store.Schema} {
		name, files, err := schema()
		if err != nil {
			t.Fatal(err)
		}
		if err := database.Migrate(t.Context(), name, files); err != nil {
			t.Fatal(err)
		}
	}
	return database
}
func execute(t *testing.T, d *db.Database, query string, args ...any) {
	t.Helper()
	if err := d.Write(t.Context(), func(tx *sql.Tx) error { _, err := tx.ExecContext(t.Context(), query, args...); return err }); err != nil {
		t.Fatal(err)
	}
}
func configure(t *testing.T, d *db.Database, endpoint string) {
	execute(t, d, `INSERT INTO calls(id,name,trigger_on,method,endpoint,body,position) VALUES('comment','Comment','intent.comment','POST',?,'{"message":"{{message}}"}',0)`, endpoint)
}
func comment(t *testing.T, d *db.Database, id, kind, at string) {
	execute(t, d, `INSERT INTO comments(id,thread_about,thread_id,author,author_kind,text,at,idempotency) VALUES(?,'intent','ORD-1','author',?,'Hello',?,?) ON CONFLICT(idempotency) DO NOTHING`, id, kind, at, id)
}
func TestRetrySurvivesReopeningAndKeepsRequestIdentity(t *testing.T) {
	var ids, bodies []string
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ids = append(ids, r.Header.Get("Idempotency-Key"))
		bodies = append(bodies, string(body))
		if len(ids) == 1 {
			w.WriteHeader(503)
		} else {
			w.WriteHeader(204)
		}
	}))
	defer endpoint.Close()
	path := filepath.Join(t.TempDir(), "board.db")
	d := database(t, path)
	configure(t, d, endpoint.URL)
	now := time.Now().UTC()
	comment(t, d, "message", "user", db.Moment(now))
	sender := calls.NewSender(access.ServiceCredentials{}, "", nil)
	queue := store.New(d)
	if done, err := queue.ProcessNext(t.Context(), sender, now); err != nil || !done {
		t.Fatalf("first attempt: %t %v", done, err)
	}
	pending, _, err := queue.List(t.Context(), "", 10)
	if err != nil || len(pending) != 1 || pending[0].State != "pending" || pending[0].Attempts != 1 || pending[0].Status != 503 {
		t.Fatalf("pending: %+v %v", pending, err)
	}
	if done, err := queue.ProcessNext(t.Context(), sender, now.Add(time.Second)); err != nil || done {
		t.Fatalf("early retry: %t %v", done, err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d = database(t, path)
	defer d.Close()
	queue = store.New(d)
	retryAt, err := time.Parse(time.RFC3339Nano, pending[0].NextAttempt)
	if err != nil {
		t.Fatal(err)
	}
	// Editing or removing configuration must not alter an accepted event.
	execute(t, d, "DELETE FROM calls")
	if done, err := queue.ProcessNext(t.Context(), sender, retryAt); err != nil || !done {
		t.Fatalf("retry: %t %v", done, err)
	}
	sent, _, err := queue.List(t.Context(), "", 10)
	if err != nil || sent[0].State != "delivered" || sent[0].Attempts != 2 {
		t.Fatalf("delivered: %+v %v", sent, err)
	}
	if len(ids) != 2 || ids[0] == "" || ids[0] != ids[1] || bodies[0] != bodies[1] {
		t.Fatalf("requests: %v %v", ids, bodies)
	}
}
func TestEventsAreAtomicAndIncludeServiceComments(t *testing.T) {
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	configure(t, d, "http://localhost/webhook")
	now := db.Moment(time.Now())
	comment(t, d, "human", "user", now)
	comment(t, d, "human", "user", now)
	comment(t, d, "machine", "service", now)
	execute(t, d, `INSERT INTO calls(id,name,trigger_on,method,endpoint,position) VALUES('state','State','coding','POST','http://localhost/webhook',1)`)
	execute(t, d, `INSERT INTO intents(id,title,state,created,updated,moved,position) VALUES('ORD-1','Task','written',?,?,?,0)`, now, now, now)
	execute(t, d, `UPDATE intents SET state = 'coding' WHERE id='ORD-1'`)
	execute(t, d, `UPDATE intents SET state = 'coding' WHERE id='ORD-1'`)
	err := d.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), `INSERT INTO comments(id,thread_about,thread_id,author,text,at) VALUES('rolled-back','intent','ORD-1','human','Rollback',?)`, now)
		if err != nil {
			return err
		}
		return context.Canceled
	})
	if err == nil {
		t.Fatal("expected rollback")
	}
	items, _, err := store.New(d).List(t.Context(), "", 10)
	if err != nil || len(items) != 3 {
		t.Fatalf("two comments and one state delivery: %+v %v", items, err)
	}
}
func TestPermanentFailureCanBeRetriedAndTransientFailuresAreBounded(t *testing.T) {
	status := 400
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
	defer endpoint.Close()
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	configure(t, d, endpoint.URL)
	now := time.Now()
	comment(t, d, "event", "user", db.Moment(now))
	queue := store.New(d)
	sender := calls.NewSender(access.ServiceCredentials{}, "", nil)
	if _, err := queue.ProcessNext(t.Context(), sender, now); err != nil {
		t.Fatal(err)
	}
	items, _, err := queue.List(t.Context(), "", 10)
	if err != nil || items[0].State != "failed" {
		t.Fatalf("permanent failure: %+v %v", items, err)
	}
	if err := queue.Retry(t.Context(), items[0].ID, now); err != nil {
		t.Fatal(err)
	}
	status = 503
	for i := range 8 {
		if done, err := queue.ProcessNext(t.Context(), sender, now.Add(time.Duration(i)*10*time.Minute)); err != nil || !done {
			t.Fatalf("attempt %d: %t %v", i, done, err)
		}
	}
	items, _, err = queue.List(t.Context(), "", 10)
	if err != nil || items[0].State != "failed" || items[0].Attempts != 8 {
		t.Fatalf("exhausted: %+v %v", items, err)
	}
}

func TestInvalidQueuedTemplateFailsWithoutRetry(t *testing.T) {
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	configure(t, d, "http://localhost/webhook")
	execute(t, d, `UPDATE calls SET body = '{"message":{{message}}}'`)
	now := time.Now()
	comment(t, d, "event", "user", db.Moment(now))
	queue := store.New(d)
	sender := calls.NewSender(access.ServiceCredentials{}, "", nil)
	if done, err := queue.ProcessNext(t.Context(), sender, now); err != nil || !done {
		t.Fatalf("attempt: %t %v", done, err)
	}
	items, _, err := queue.List(t.Context(), "", 10)
	if err != nil || len(items) != 1 || items[0].State != "failed" || items[0].Attempts != 1 {
		t.Fatalf("invalid template: %+v %v", items, err)
	}
	if done, err := queue.ProcessNext(t.Context(), sender, now.Add(time.Hour)); err != nil || done {
		t.Fatalf("retried invalid template: %t %v", done, err)
	}
}

func TestTopicLifecycleDeliversSourceEventsWithoutDeleteStorm(t *testing.T) {
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	for i, event := range []string{"topic.created", "topic.updated", "topic.archived", "topic.unarchived", "topic.deleted", "topic.message.deleted"} {
		execute(t, d, `INSERT INTO calls(id,name,trigger_on,method,endpoint,position) VALUES(?,?,?,'POST','http://localhost/events',?)`, event, event, event, i)
	}
	topics := discussionStore.New(d, nil)
	now := time.Now()
	ctx := t.Context()
	if _, err := topics.StartTopic(ctx, "design", "Design", "", discussion.Author{}, now); err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct {
		title    string
		archived bool
	}{{"Design revised", false}, {"Design revised", true}, {"Design revised", true}, {"Design revised", false}} {
		if _, err := topics.UpdateTopic(ctx, "design", change.title, change.archived, now); err != nil {
			t.Fatal(err)
		}
	}
	// Only the parent deletion should be delivered when an entire conversation goes away.
	execute(t, d, `INSERT INTO comments(id,thread_about,thread_id,author,text,at) VALUES('a','topic','design','human','A',?),('b','topic','design','human','B',?)`, db.Moment(now), db.Moment(now))
	if err := topics.DeleteTopic(ctx, "design"); err != nil {
		t.Fatal(err)
	}
	deliveries, _, err := store.New(d).List(ctx, "", 20)
	if err != nil || len(deliveries) != 5 {
		t.Fatalf("lifecycle: %+v %v", deliveries, err)
	}
	seen := map[string]bool{}
	for _, delivery := range deliveries {
		seen[delivery.Call.Trigger] = true
	}
	for _, event := range []string{"topic.created", "topic.updated", "topic.archived", "topic.unarchived", "topic.deleted"} {
		if !seen[event] {
			t.Errorf("missing %s", event)
		}
	}
}

func TestContentAndCommentEventsIdentifyTheirSources(t *testing.T) {
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	for i, event := range []string{"intent.created", "intent.updated", "intent.state.changed", "intent.comment", "intent.comment.updated", "intent.comment.deleted"} {
		execute(t, d, `INSERT INTO calls(id,name,trigger_on,method,endpoint,position) VALUES(?,?,?,'POST','http://localhost/events',?)`, event, event, event, i)
	}
	ctx, now := t.Context(), time.Now()
	intents := intentStore.New(d)
	one, err := intents.Create(ctx, intent.Intent{ID: "ORD-1", Title: "Initial", State: "written"}, now)
	if err != nil {
		t.Fatal(err)
	}
	one.Title = "Revised"
	if _, err = intents.Edit(ctx, one.ID, "", func(stored *intent.Intent) { *stored = one }, nil, now); err != nil {
		t.Fatal(err)
	}
	if _, err = intents.Edit(ctx, one.ID, "", func(stored *intent.Intent) { *stored = one }, nil, now); err != nil {
		t.Fatal(err)
	}
	if _, err = intents.Transition(ctx, one.ID, "written", "coding", now); err != nil {
		t.Fatal(err)
	}
	discussions := discussionStore.New(d, nil)
	message, err := discussions.Write(ctx, discussion.Comment{Thread: discussion.Thread{About: discussion.OfIntent, ID: one.ID}, Author: discussion.Author{Account: "agent", Kind: access.OfService}, Text: "Initial answer"}, nil, "reply-1", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = discussions.Edit(ctx, message.ID, "Revised answer", now); err != nil {
		t.Fatal(err)
	}
	if err = discussions.Delete(ctx, message.ID); err != nil {
		t.Fatal(err)
	}
	deliveries, _, err := store.New(d).List(ctx, "", 20)
	if err != nil || len(deliveries) != 6 {
		t.Fatalf("events: %+v %v", deliveries, err)
	}
	seen := map[string]bool{}
	for _, delivery := range deliveries {
		seen[delivery.Call.Trigger] = true
		if delivery.Values["intent.id"] != one.ID {
			t.Errorf("missing intent: %+v", delivery)
		}
		if strings.HasPrefix(delivery.Call.Trigger, "intent.comment") && delivery.Values["comment.id"] != message.ID {
			t.Errorf("missing comment: %+v", delivery)
		}
	}
	if !seen["intent.updated"] || !seen["intent.comment.updated"] || !seen["intent.comment.deleted"] {
		t.Fatalf("missing content events: %v", seen)
	}
}

func TestProofAndItsTaggedCommentsDeliverBothSourceIDs(t *testing.T) {
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	for i, event := range []string{"proof.created", "intent.comment", "intent.comment.updated", "intent.comment.deleted"} {
		execute(t, d, `INSERT INTO calls(id,name,trigger_on,method,endpoint,position) VALUES(?,?,?,'POST','http://localhost/events',?)`, event, event, event, i)
	}
	objects, err := storage.OnDisk(storage.Disk{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer objects.Close()
	ctx, now := t.Context(), time.Now()
	if _, err = intentStore.New(d).Create(ctx, intent.Intent{ID: "ORD-1", Title: "Test", State: "written"}, now); err != nil {
		t.Fatal(err)
	}
	proofs := proofStore.New(d, objects.Files())
	proof, err := proofs.File(ctx, "ORD-1", []byte(`{"id":"ORD-1","title":"Checks","run":1,"sections":[{"type":"scenarios","title":"API","surface":"api","scenarios":[{"id":"check","title":"Check","status":"passed","steps":[{"type":"custom","title":"Check","data":{"passed":true}}]}]}]}`), "proof-1", now)
	if err != nil {
		t.Fatal(err)
	}
	discussions := discussionStore.New(d, objects.Files())
	message, err := discussions.Write(ctx, discussion.Comment{Thread: discussion.Thread{About: discussion.OfIntent, ID: "ORD-1"}, Author: discussion.Author{Account: "agent", Kind: access.OfService}, Context: proof.ID, Text: "Review"}, nil, "comment-1", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = discussions.Edit(ctx, message.ID, "Revised review", now); err != nil {
		t.Fatal(err)
	}
	if err = discussions.Delete(ctx, message.ID); err != nil {
		t.Fatal(err)
	}
	deliveries, _, err := store.New(d).List(ctx, "", 20)
	if err != nil || len(deliveries) != 4 {
		t.Fatalf("proof and comment events: %+v %v", deliveries, err)
	}
	for _, delivery := range deliveries {
		if delivery.Values["intent.id"] != "ORD-1" {
			t.Errorf("source IDs: %+v", delivery)
		}
		if strings.HasPrefix(delivery.Call.Trigger, "intent.comment") {
			if delivery.Values["comment.id"] != message.ID || delivery.Values["proof.id"] != proof.ID {
				t.Errorf("tagged comment IDs: %+v", delivery)
			}
		}
	}
}

func TestRetryDelayStartsAfterDeliveryFinishes(t *testing.T) {
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer endpoint.Close()
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	configure(t, d, endpoint.URL)
	now := time.Now().UTC()
	comment(t, d, "event", "user", db.Moment(now))
	ticks := 0
	sender := calls.NewSender(access.ServiceCredentials{}, "", func() time.Time {
		ticks++
		if ticks == 1 {
			return now
		}
		return now.Add(4 * time.Second)
	})
	queue := store.New(d)
	if _, err := queue.ProcessNext(t.Context(), sender, now); err != nil {
		t.Fatal(err)
	}
	pending, _, err := queue.List(t.Context(), "", 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending=%+v error=%v", pending, err)
	}
	want := db.Moment(now.Add(9 * time.Second))
	if pending[0].NextAttempt != want {
		t.Fatalf("next=%s want=%s", pending[0].NextAttempt, want)
	}
	if processed, err := queue.ProcessNext(t.Context(), sender, now.Add(8*time.Second)); err != nil || processed {
		t.Fatalf("premature retry: %v %v", processed, err)
	}
}

func TestMissingSigningKeyIsATerminalPreparationFailure(t *testing.T) {
	d := database(t, filepath.Join(t.TempDir(), "board.db"))
	defer d.Close()
	configure(t, d, "https://receiver.example/hook")
	execute(t, d, "UPDATE calls SET authentication='service',audience='https://receiver.example'")
	now := time.Now()
	comment(t, d, "event", "user", db.Moment(now))
	queue := store.New(d)
	if _, err := queue.ProcessNext(t.Context(), calls.NewSender(access.ServiceCredentials{}, "", nil), now); err != nil {
		t.Fatal(err)
	}
	items, _, err := queue.List(t.Context(), "", 10)
	if err != nil || len(items) != 1 || items[0].State != "failed" || items[0].Attempts != 1 ||
		items[0].Problem != calls.ErrNoCredentials.Error() {
		t.Fatalf("deliveries=%+v error=%v", items, err)
	}
}
