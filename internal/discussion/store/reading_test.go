//go:build integration

package store_test

import (
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/discussion"
)

func TestDelayedReadMarkerDoesNotMoveBackwards(t *testing.T) {
	s := open(t)
	start := time.Now()
	first := say(t, s, work, automation(), "First message", start)
	last := say(t, s, work, automation(), "Second message", start.Add(time.Minute))
	for _, through := range []time.Time{last.At, first.At} {
		if err := s.MarkRead(t.Context(), "ana", work, through, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	unread, err := s.Unread(t.Context(), "ana", discussion.OfIntent, []string{work.ID})
	if err != nil {
		t.Fatal(err)
	}
	if unread[work.ID] != 0 {
		t.Fatal("a delayed marker made already-read messages unread")
	}
}

// What is unread is what somebody else said and this person has not read.
func TestUnreadCountsWhatSomebodyElseSaid(t *testing.T) {
	s := open(t)
	start := time.Now()
	say(t, s, work, person("ana"), "Can we start this?", start)
	say(t, s, work, automation(), "Coding it now.", start.Add(time.Minute))
	last := say(t, s, work, automation(), "One question about the criteria.", start.Add(2*time.Minute))

	unread, err := s.Unread(t.Context(), "ana", discussion.OfIntent, []string{"ORD-42"})
	if err != nil {
		t.Fatalf("counting the unread comments: %v", err)
	}
	if unread["ORD-42"] != 2 {
		t.Errorf("ana has %d unread comments, want the two she did not write", unread["ORD-42"])
	}
	if err := s.MarkRead(t.Context(), "ana", work, last.At, time.Now()); err != nil {
		t.Fatalf("marking the conversation read: %v", err)
	}
	unread, err = s.Unread(t.Context(), "ana", discussion.OfIntent, []string{"ORD-42"})
	if err != nil {
		t.Fatalf("counting again: %v", err)
	}
	if unread["ORD-42"] != 0 {
		t.Errorf("ana has %d unread comments after reading them", unread["ORD-42"])
	}
	// Somebody else has read nothing.
	other, err := s.Unread(t.Context(), "beatriz", discussion.OfIntent, []string{"ORD-42"})
	if err != nil {
		t.Fatalf("counting for another person: %v", err)
	}
	if other["ORD-42"] != 3 {
		t.Errorf("beatriz has %d unread comments, want all three", other["ORD-42"])
	}
}

// A comment written after somebody read the thread is unread again, and reading
// does not acknowledge what was said afterwards.
func TestReadingIsUpToAMomentAndNotForever(t *testing.T) {
	s := open(t)
	start := time.Now()
	first := say(t, s, work, automation(), "Coding it now.", start)
	if err := s.MarkRead(t.Context(), "ana", work, first.At, start.Add(time.Second)); err != nil {
		t.Fatalf("marking the conversation read: %v", err)
	}
	say(t, s, work, automation(), "It is done.", start.Add(time.Minute))

	unread, err := s.Unread(t.Context(), "ana", discussion.OfIntent, []string{"ORD-42"})
	if err != nil {
		t.Fatalf("counting the unread comments: %v", err)
	}
	if unread["ORD-42"] != 1 {
		t.Errorf("ana has %d unread comments, want the one written after she read", unread["ORD-42"])
	}
	through, found, err := s.ReadThrough(t.Context(), "ana", work)
	if err != nil || !found {
		t.Fatalf("reading how far ana read: %v, %t", err, found)
	}
	if !through.Equal(first.At.UTC()) {
		t.Errorf("ana read through %s, want %s", through, first.At)
	}
}

func TestLastCommentOfEachThread(t *testing.T) {
	s := open(t)
	start := time.Now()
	say(t, s, work, person("ana"), "one", start)
	newest := say(t, s, work, automation(), "two", start.Add(time.Minute))
	tied := say(t, s, work, person("ana"), "same timestamp", start.Add(time.Minute))
	if tied.ID > newest.ID {
		newest = tied
	}
	other := discussion.Thread{About: discussion.OfIntent, ID: "ORD-43"}
	say(t, s, other, person("ana"), "elsewhere", start)

	last, err := s.LastComments(t.Context(), discussion.OfIntent, []string{"ORD-42", "ORD-43", "empty"})
	if err != nil {
		t.Fatalf("reading the last comments: %v", err)
	}
	if len(last) != 2 {
		t.Fatalf("last comments: %v", last)
	}
	if last["ORD-42"].ID != newest.ID {
		t.Errorf("the last comment of ORD-42 is %q, want %q", last["ORD-42"].Text, newest.Text)
	}
	if last["ORD-43"].Text != "elsewhere" {
		t.Errorf("the last comment of ORD-43 is %q", last["ORD-43"].Text)
	}
	counts, err := s.CountsOf(t.Context(), discussion.OfIntent, []string{"ORD-42", "ORD-43"})
	if err != nil {
		t.Fatalf("counting the conversations: %v", err)
	}
	if counts["ORD-42"] != 3 || counts["ORD-43"] != 1 {
		t.Errorf("the conversations hold %v", counts)
	}
}
