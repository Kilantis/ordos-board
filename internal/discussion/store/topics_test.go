//go:build integration

package store_test

import (
	"errors"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/discussion"
	"code.kilantis.com/ordos-board/internal/discussion/store"
)

func TestTopicHoldsItsOwnConversation(t *testing.T) {
	s := open(t)
	topic, err := s.StartTopic(t.Context(), "", "What should the board help us decide?", "", discussion.Author{}, time.Now())
	if err != nil {
		t.Fatalf("starting the topic: %v", err)
	}
	thread := discussion.Thread{About: discussion.OfTopic, ID: topic.ID}
	say(t, s, thread, person("ana"), "I want to explore ideas first.", time.Now())

	read, err := s.Topic(t.Context(), topic.ID)
	if err != nil {
		t.Fatalf("reading the topic: %v", err)
	}
	if read.Comments != 1 {
		t.Errorf("the topic holds %d messages, want one", read.Comments)
	}
	if !read.Updated.After(topic.Created) {
		t.Error("a message did not move when the topic was last active")
	}
}

// A brainstorm that was put away should not come back on its own, and writing
// to it is deliberate.
func TestArchivedTopicIsPutAway(t *testing.T) {
	s := open(t)
	topic, err := s.StartTopic(t.Context(), "", "An idea", "", discussion.Author{}, time.Now())
	if err != nil {
		t.Fatalf("starting the topic: %v", err)
	}
	if _, err := s.UpdateTopic(t.Context(), topic.ID, topic.Title, true, time.Now()); err != nil {
		t.Fatalf("archiving the topic: %v", err)
	}
	thread := discussion.Thread{About: discussion.OfTopic, ID: topic.ID}
	_, err = s.Write(t.Context(), discussion.Comment{Thread: thread, Author: person("ana"), Text: "more"}, nil, "", time.Now())
	if !errors.Is(err, store.ErrArchived) {
		t.Errorf("writing to an archived topic: got %v, want a refusal", err)
	}
	open, _, err := s.TopicPage(t.Context(), false, "", "", 50)
	if err != nil {
		t.Fatalf("listing the open topics: %v", err)
	}
	if len(open) != 0 {
		t.Errorf("an archived topic is still listed: %v", open)
	}
	archived, _, err := s.TopicPage(t.Context(), true, "", "", 50)
	if err != nil || len(archived) != 1 {
		t.Errorf("the archived topics are %v (%v)", archived, err)
	}
	if _, err := s.UpdateTopic(t.Context(), topic.ID, topic.Title, false, time.Now()); err != nil {
		t.Fatalf("reopening the topic: %v", err)
	}
	if _, err := s.Write(t.Context(), discussion.Comment{Thread: thread, Author: person("ana"), Text: "more"}, nil, "", time.Now()); err != nil {
		t.Errorf("writing to a reopened topic: %v", err)
	}
}

func TestDeletingATopicRemovesItsConversation(t *testing.T) {
	s := open(t)
	topic, err := s.StartTopic(t.Context(), "", "An idea", "", discussion.Author{}, time.Now())
	if err != nil {
		t.Fatalf("starting the topic: %v", err)
	}
	thread := discussion.Thread{About: discussion.OfTopic, ID: topic.ID}
	say(t, s, thread, person("ana"), "a message", time.Now())

	if err := s.DeleteTopic(t.Context(), topic.ID); err != nil {
		t.Fatalf("deleting the topic: %v", err)
	}
	if _, err := s.Topic(t.Context(), topic.ID); !errors.Is(err, store.ErrNoTopic) {
		t.Errorf("the topic survived deletion: %v", err)
	}
	total, err := s.Count(t.Context(), thread)
	if err != nil || total != 0 {
		t.Errorf("the conversation outlived its topic: %d (%v)", total, err)
	}
	if err := s.DeleteTopic(t.Context(), topic.ID); !errors.Is(err, store.ErrNoTopic) {
		t.Errorf("deleting it twice: got %v, want not found", err)
	}
}

func TestWritingToATopicThatIsNotThereIsRefused(t *testing.T) {
	s := open(t)
	thread := discussion.Thread{About: discussion.OfTopic, ID: "tnothing"}
	_, err := s.Write(t.Context(), discussion.Comment{Thread: thread, Author: person("ana"), Text: "hello"}, nil, "", time.Now())
	if !errors.Is(err, store.ErrNoTopic) {
		t.Errorf("got %v, want not found", err)
	}
}
