//go:build integration

package store_test

import (
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"time"

	callStore "code.kilantis.com/ordos-board/internal/calls/store"
	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	discussionStore "code.kilantis.com/ordos-board/internal/discussion/store"
	"code.kilantis.com/ordos-board/internal/intent"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	"code.kilantis.com/ordos-board/internal/notification"
	"code.kilantis.com/ordos-board/internal/notification/store"
	proofStore "code.kilantis.com/ordos-board/internal/proof/store"
)

// open applies the startup schemas and creates two intents for notification tests.
func open(t *testing.T) *store.Store {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	for _, schema := range []func() (string, fs.FS, error){
		configurationStore.Schema, intentStore.Schema, proofStore.Schema,
		discussionStore.Schema, callStore.Schema, store.Schema,
	} {
		name, files, err := schema()
		if err != nil {
			t.Fatalf("reading a schema: %v", err)
		}
		if err := database.Migrate(t.Context(), name, files); err != nil {
			t.Fatalf("migrating %s: %v", name, err)
		}
	}
	intents := intentStore.New(database)
	for _, id := range []string{"ORD-1", "ORD-2"} {
		if _, err := intents.Create(t.Context(), intent.Intent{ID: id, Title: id, State: "written"}, time.Now()); err != nil {
			t.Fatalf("creating %s: %v", id, err)
		}
	}
	if err := database.Write(t.Context(), func(tx *sql.Tx) error { _, err := tx.ExecContext(t.Context(), "DELETE FROM notifications"); return err }); err != nil {
		t.Fatal(err)
	}
	return store.New(database)
}

func TestUnreadTracksOneAccountAtATime(t *testing.T) {
	s := open(t)
	now := time.Now()
	one, err := s.Record(t.Context(), "intent.comment", "ORD-1", "a question", now)
	if err != nil {
		t.Fatalf("recording a notification: %v", err)
	}
	if _, err := s.Record(t.Context(), "proof.created", "ORD-2", "a recording", now); err != nil {
		t.Fatalf("recording a notification: %v", err)
	}

	unread, err := s.Unread(t.Context(), "ana", []string{"ORD-1", "ORD-2"}, []string{"intent.comment"})
	if err != nil {
		t.Fatalf("reading unread: %v", err)
	}
	if !unread["ORD-1"] || unread["ORD-2"] {
		t.Fatalf("unread by kind = %v, want only ORD-1's comment", unread)
	}

	counts, err := s.UnreadCounts(t.Context(), "ana", []string{"ORD-1", "ORD-2"}, nil)
	if err != nil {
		t.Fatalf("counting unread: %v", err)
	}
	if counts["ORD-1"] != 1 || counts["ORD-2"] != 1 {
		t.Fatalf("unread counts = %v, want one each", counts)
	}

	if err := s.MarkRead(t.Context(), "ana", one.ID, now); err != nil {
		t.Fatalf("marking read: %v", err)
	}
	after, err := s.Unread(t.Context(), "ana", []string{"ORD-1"}, []string{"intent.comment"})
	if err != nil || after["ORD-1"] {
		t.Fatalf("after marking read: %v %v", after, err)
	}
	// Somebody else has still not read it: the marker is per account.
	beatriz, err := s.Unread(t.Context(), "beatriz", []string{"ORD-1"}, []string{"intent.comment"})
	if err != nil || !beatriz["ORD-1"] {
		t.Fatalf("beatriz's own unread: %v %v", beatriz, err)
	}
}

func TestMarkAllReadAndMarkIntentRead(t *testing.T) {
	s := open(t)
	now := time.Now()
	if _, err := s.Record(t.Context(), "intent.comment", "ORD-1", "one", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(t.Context(), "intent.comment", "ORD-2", "two", now); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkIntentRead(t.Context(), "ana", "ORD-1", now); err != nil {
		t.Fatalf("marking one intent read: %v", err)
	}
	unread, err := s.Unread(t.Context(), "ana", []string{"ORD-1", "ORD-2"}, nil)
	if err != nil || unread["ORD-1"] || !unread["ORD-2"] {
		t.Fatalf("after marking one intent read: %v %v", unread, err)
	}
	if err := s.MarkAllRead(t.Context(), "ana", now); err != nil {
		t.Fatalf("marking everything read: %v", err)
	}
	unread, err = s.Unread(t.Context(), "ana", []string{"ORD-1", "ORD-2"}, nil)
	if err != nil || unread["ORD-1"] || unread["ORD-2"] {
		t.Fatalf("after marking everything read: %v %v", unread, err)
	}
}

func TestNotificationOrderAndPriority(t *testing.T) {
	s := open(t)
	start := time.Now()
	if _, err := s.Record(t.Context(), "intent.comment", "ORD-1", "a comment", start); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(t.Context(), "proof.created", "ORD-1", "a proof", start.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(t.Context(), "intent.comment", "ORD-2", "another comment", start.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}

	feed, next, err := s.List(t.Context(), store.Query{Account: "ana", Limit: 50})
	if err != nil {
		t.Fatalf("listing: %v", err)
	}
	if next != "" || len(feed) != 3 || feed[0].Kind != "intent.comment" || feed[0].Intent != "ORD-2" {
		t.Fatalf("global feed = %+v, want newest first", feed)
	}

	top, _, err := s.List(t.Context(), store.Query{
		Account: "ana", Unread: true, PerIntentTop: true,
		Kinds: []string{"proof.created", "intent.comment"}, Limit: 50,
	})
	if err != nil {
		t.Fatalf("listing top per intent: %v", err)
	}
	byIntent := map[string]string{}
	for _, one := range top {
		byIntent[one.Intent] = one.Kind
	}
	if len(top) != 2 || byIntent["ORD-1"] != "proof.created" || byIntent["ORD-2"] != "intent.comment" {
		t.Fatalf("top per intent = %+v, want ORD-1's proof (ranked above its comment) and ORD-2's comment", top)
	}
}

func TestForIntentPagesOneIntentsFeed(t *testing.T) {
	s := open(t)
	now := time.Now()
	if _, err := s.Record(t.Context(), "intent.created", "ORD-1", "created", now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(t.Context(), "intent.comment", "ORD-2", "not this one", now); err != nil {
		t.Fatal(err)
	}
	found, next, err := s.ForIntent(t.Context(), "ORD-1", "", 50)
	if err != nil || next != "" || len(found) != 1 || found[0].Intent != "ORD-1" {
		t.Fatalf("ORD-1's own feed = %+v %q %v", found, next, err)
	}
}

func TestTopPerIntentUsesFullHistory(t *testing.T) {
	s := open(t)
	now := time.Now()
	for _, id := range []string{"ORD-1", "ORD-2"} {
		if _, err := s.Record(t.Context(), "proof.created", id, "Old proof", now); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 2001 {
		if _, err := s.Record(t.Context(), "intent.comment", "ORD-1", "New comment", now.Add(time.Duration(i+1)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	query := store.Query{Account: "ana", PerIntentTop: true, Kinds: []string{"proof.created", "intent.comment"}, Limit: 1}
	first, next, err := s.List(t.Context(), query)
	if err != nil || len(first) != 1 || first[0].Kind != "proof.created" || next == "" {
		t.Fatalf("first page: %+v %q %v", first, next, err)
	}
	if err := s.MarkRead(t.Context(), "ana", first[0].ID, now); err != nil {
		t.Fatal(err)
	}
	query.After = next
	second, next, err := s.List(t.Context(), query)
	if err != nil || len(second) != 1 || second[0].Intent == first[0].Intent || next != "" {
		t.Fatalf("second page: %+v %q %v", second, next, err)
	}
}

func TestSummaryStopsAtACharacterBoundary(t *testing.T) {
	s := open(t)
	prefix := strings.Repeat("a", notification.MaxSummaryBytes-1)
	n, err := s.Record(t.Context(), "intent.comment", "ORD-1", prefix+"é", time.Now())
	if err != nil || n.Summary != prefix {
		t.Fatalf("invalid truncation at byte %d: %v", len(n.Summary), err)
	}
}
