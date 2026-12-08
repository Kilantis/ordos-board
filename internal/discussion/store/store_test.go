//go:build integration

package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/discussion"
	"code.kilantis.com/ordos-board/internal/discussion/store"
	"code.kilantis.com/ordos-board/internal/storage"
)

// open returns a discussion store on a real database and object store.
func open(t *testing.T) *store.Store {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	name, schema, err := store.Schema()
	if err != nil {
		t.Fatalf("reading the schema: %v", err)
	}
	if err := database.Migrate(t.Context(), name, schema); err != nil {
		t.Fatalf("migrating the schema: %v", err)
	}
	objects, err := storage.OnDisk(storage.Disk{Path: t.TempDir()})
	if err != nil {
		t.Fatalf("opening the object store: %v", err)
	}
	t.Cleanup(func() { objects.Close() })
	return store.New(database, objects.Files())
}

func person(id string) discussion.Author {
	return discussion.Author{Account: id, Name: id, Kind: access.OfUser}
}

func automation() discussion.Author {
	return discussion.Author{Account: "ordos", Name: "ordos", Kind: access.OfService}
}

func say(t *testing.T, s *store.Store, thread discussion.Thread, author discussion.Author, text string, at time.Time) discussion.Comment {
	t.Helper()
	comment, err := s.Write(t.Context(), discussion.Comment{Thread: thread, Author: author, Text: text}, nil, "", at)
	if err != nil {
		t.Fatalf("writing a comment: %v", err)
	}
	return comment
}

var work = discussion.Thread{About: discussion.OfIntent, ID: "ORD-42"}

func TestConversationIsReadOldestFirst(t *testing.T) {
	s := open(t)
	start := time.Now()
	say(t, s, work, person("ana"), "Can we start this?", start)
	say(t, s, work, automation(), "Coding it now.", start.Add(time.Minute))
	say(t, s, work, person("ana"), "Thank you.", start.Add(2*time.Minute))

	comments, next, err := s.Conversation(t.Context(), work, store.ConversationQuery{Limit: 50})
	if err != nil {
		t.Fatalf("reading the conversation: %v", err)
	}
	if len(comments) != 3 || comments[0].Text != "Can we start this?" {
		t.Fatalf("the conversation reads %v", comments)
	}
	if next != "" {
		t.Errorf("a complete page returned the cursor %q", next)
	}
	// A reply from a workflow step must not be able to look like a person's.
	if comments[1].Author.Kind != access.OfService {
		t.Errorf("an automated reply is recorded as %s", comments[1].Author.Kind)
	}
	total, err := s.Count(t.Context(), work)
	if err != nil || total != 3 {
		t.Errorf("the thread holds %d comments (%v)", total, err)
	}
}

func TestConversationPages(t *testing.T) {
	s := open(t)
	start := time.Now()
	for at := range 5 {
		say(t, s, work, person("ana"), "message", start.Add(time.Duration(at)*time.Minute))
	}
	seen := 0
	after := ""
	for range 3 {
		page, next, err := s.Conversation(t.Context(), work, store.ConversationQuery{After: after, Limit: 2})
		if err != nil {
			t.Fatalf("reading a page: %v", err)
		}
		seen += len(page)
		if after = next; next == "" {
			break
		}
	}
	if seen != 5 {
		t.Errorf("paging read %d comments, want 5", seen)
	}
	if _, _, err := s.Conversation(t.Context(), work, store.ConversationQuery{Limit: 0}); err == nil {
		t.Error("a page size of zero was accepted")
	}
}

func TestEmptyCommentIsRefused(t *testing.T) {
	s := open(t)
	for name, text := range map[string]string{
		"nothing":  "",
		"too long": strings.Repeat("x", discussion.MaxTextBytes+1),
	} {
		_, err := s.Write(t.Context(), discussion.Comment{Thread: work, Author: person("ana"), Text: text}, nil, "", time.Now())
		if err == nil {
			t.Errorf("a comment with %s was written", name)
		}
	}
	_, err := s.Write(t.Context(), discussion.Comment{
		Thread: discussion.Thread{About: "proof", ID: "p1"}, Author: person("ana"), Text: "hello",
	}, nil, "", time.Now())
	if err == nil {
		t.Error("a comment hung on something that is not a conversation")
	}
}

func TestEditingKeepsTheCommentWhereItWasSaid(t *testing.T) {
	s := open(t)
	start := time.Now()
	first := say(t, s, work, person("ana"), "Can we start this?", start)
	say(t, s, work, person("beatriz"), "I think so.", start.Add(time.Minute))

	edited, err := s.Edit(t.Context(), first.ID, "Can we start this today?", start.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("editing the comment: %v", err)
	}
	if edited.Edited == nil {
		t.Error("an edited comment does not say it was edited")
	}
	comments, _, err := s.Conversation(t.Context(), work, store.ConversationQuery{Limit: 50})
	if err != nil {
		t.Fatalf("reading the conversation: %v", err)
	}
	if comments[0].ID != first.ID || comments[0].Text != "Can we start this today?" {
		t.Errorf("editing moved the comment: %v", comments)
	}
	if _, err := s.Edit(t.Context(), "cnothing", "text", time.Now()); !errors.Is(err, store.ErrNoComment) {
		t.Errorf("editing an absent comment: got %v, want not found", err)
	}
}

func TestDeletingACommentLeavesTheRest(t *testing.T) {
	s := open(t)
	start := time.Now()
	first := say(t, s, work, person("ana"), "one", start)
	say(t, s, work, person("ana"), "two", start.Add(time.Minute))

	if err := s.Delete(t.Context(), first.ID); err != nil {
		t.Fatalf("deleting the comment: %v", err)
	}
	comments, _, err := s.Conversation(t.Context(), work, store.ConversationQuery{Limit: 50})
	if err != nil {
		t.Fatalf("reading the conversation: %v", err)
	}
	if len(comments) != 1 || comments[0].Text != "two" {
		t.Errorf("the conversation reads %v", comments)
	}
	if err := s.Delete(t.Context(), first.ID); !errors.Is(err, store.ErrNoComment) {
		t.Errorf("deleting it twice: got %v, want not found", err)
	}
}

// A comment that never got its answer is retried; the retry must not say the
// same thing twice.
func TestRetriedCommentIsWrittenOnce(t *testing.T) {
	s := open(t)
	one := discussion.Comment{Thread: work, Author: automation(), Text: "Coding it now."}
	first, err := s.Write(t.Context(), one, nil, "report-4", time.Now())
	if err != nil {
		t.Fatalf("writing the comment: %v", err)
	}
	again, err := s.Write(t.Context(), one, nil, "report-4", time.Now())
	if err != nil {
		t.Fatalf("retrying the comment: %v", err)
	}
	if again.ID != first.ID {
		t.Errorf("the retry wrote %s, want the comment %s already written", again.ID, first.ID)
	}
	total, err := s.Count(t.Context(), work)
	if err != nil || total != 1 {
		t.Errorf("the thread holds %d comments, want one (%v)", total, err)
	}
}

func TestIdempotencyKeyBelongsToOneCommentRequest(t *testing.T) {
	s := open(t)
	original := discussion.Comment{Thread: work, Author: person("ana"), Text: "A comment"}
	first, err := s.Write(t.Context(), original, nil, "request-1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Write(t.Context(), original, nil, "request-1", time.Now())
	if err != nil || again.ID != first.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	changedThread, changedAuthor, changedText := original, original, original
	changedThread.Thread.ID = "ORD-43"
	changedAuthor.Author = person("bob")
	changedText.Text = "Different comment"
	for _, changed := range []discussion.Comment{changedThread, changedAuthor, changedText} {
		if _, err := s.Write(t.Context(), changed, nil, "request-1", time.Now()); !errors.Is(err, db.ErrIdempotency) {
			t.Fatalf("reused key: %v", err)
		}
	}
}
