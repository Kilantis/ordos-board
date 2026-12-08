package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/discussion"
)

// StartTopic creates a topic and, unless message is empty, its first message in
// one transaction.
func (s *Store) StartTopic(ctx context.Context, id, title, message string, author discussion.Author, now time.Time) (discussion.Topic, error) {
	if err := discussion.CheckTitle(title); err != nil {
		return discussion.Topic{}, err
	}
	topic := discussion.Topic{ID: id, Title: title, Created: now.UTC(), Updated: now.UTC()}
	if topic.ID == "" {
		topic.ID = db.NewID("t", now)
	}
	first := discussion.Comment{
		Thread: discussion.Thread{About: discussion.OfTopic, ID: topic.ID},
		Author: author, Text: message,
	}
	if message != "" {
		if err := checkComment(first, nil); err != nil {
			return discussion.Topic{}, err
		}
	}
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO topics (id, title, archived, created, updated) VALUES (?, ?, 0, ?, ?)",
			topic.ID, topic.Title, db.Moment(topic.Created), db.Moment(topic.Updated))
		if err != nil && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE CONSTRAINT FAILED") {
			return ErrTopicExists
		}
		if err != nil {
			return err
		}
		if message != "" {
			_, err = writeComment(ctx, tx, first, nil, "", now)
			if err != nil {
				return err
			}
			topic.Comments = 1
		}
		return nil
	})
	if err != nil {
		return discussion.Topic{}, err
	}
	return topic, nil
}

// UpdateTopic renames a topic, archives it or reopens it.
func (s *Store) UpdateTopic(ctx context.Context, id, title string, archived bool, now time.Time) (discussion.Topic, error) {
	if err := discussion.CheckTitle(title); err != nil {
		return discussion.Topic{}, err
	}
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			"UPDATE topics SET title = ?, archived = ?, updated = ? WHERE id = ?",
			title, archived, db.Moment(now), id)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: %s", ErrNoTopic, id)
		}
		return nil
	})
	if err != nil {
		return discussion.Topic{}, err
	}
	return s.Topic(ctx, id)
}

// Topic returns one topic and how many messages it holds.
func (s *Store) Topic(ctx context.Context, id string) (discussion.Topic, error) {
	var topic discussion.Topic
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, selectTopic+" WHERE t.id = ?", id)
		var err error
		topic, err = scanTopic(row)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrNoTopic, id)
		}
		return err
	})
	return topic, err
}

// DeleteTopic removes a topic and the conversation it held.
func (s *Store) DeleteTopic(ctx context.Context, id string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM topics WHERE id = ?", id)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: %s", ErrNoTopic, id)
		}
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM comments WHERE thread_about = 'topic' AND thread_id = ?", id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			"DELETE FROM thread_reading WHERE thread_about = 'topic' AND thread_id = ?", id)
		return err
	})
}

// selectTopic reads a topic and the size of its conversation.
const selectTopic = "SELECT t.id, t.title, t.archived, t.created, t.updated," +
	" (SELECT COUNT(*) FROM comments c WHERE c.thread_about = 'topic' AND c.thread_id = t.id) FROM topics t"

// scanTopic reads one topic row.
func scanTopic(row interface{ Scan(...any) error }) (discussion.Topic, error) {
	var topic discussion.Topic
	var created, updated string
	if err := row.Scan(&topic.ID, &topic.Title, &topic.Archived, &created, &updated, &topic.Comments); err != nil {
		return discussion.Topic{}, err
	}
	var err error
	if topic.Created, err = db.ReadMoment(created); err != nil {
		return discussion.Topic{}, err
	}
	if topic.Updated, err = db.ReadMoment(updated); err != nil {
		return discussion.Topic{}, err
	}
	return topic, nil
}

// topicArchived reports whether a topic is archived, and refuses a topic that
// does not exist.
func topicArchived(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	archived := false
	err := tx.QueryRowContext(ctx, "SELECT archived FROM topics WHERE id = ?", id).Scan(&archived)
	if errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("%w: %s", ErrNoTopic, id)
	}
	return archived, err
}
