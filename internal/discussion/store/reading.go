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

// Reading a conversation is somebody saying they have read it. Opening a page
// does not move a marker, and neither does the interface refreshing itself: a
// question would stop waiting on somebody simply because they walked past it.

// MarkRead records that somebody has read a thread up to a moment. Comments
// written after it stay unread, including one written while the marker was
// being saved. A delayed request cannot move the marker backwards.
func (s *Store) MarkRead(ctx context.Context, account string, thread discussion.Thread, through, now time.Time) error {
	if !thread.About.Valid() || thread.ID == "" {
		return fmt.Errorf("field thread: a reading marker belongs to an intent or a topic")
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO thread_reading (account, thread_about, thread_id, read_through, at) VALUES (?, ?, ?, ?, ?)"+
				" ON CONFLICT(account, thread_about, thread_id) DO UPDATE SET"+
				" read_through = MAX(read_through, excluded.read_through), at = MAX(at, excluded.at)",
			account, string(thread.About), thread.ID, db.Moment(through), db.Moment(now))
		return err
	})
}

// ReadThrough returns how far somebody has read a thread, and whether they have
// read any of it.
func (s *Store) ReadThrough(ctx context.Context, account string, thread discussion.Thread) (time.Time, bool, error) {
	var through time.Time
	found := false
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var stored string
		err := tx.QueryRowContext(ctx,
			"SELECT read_through FROM thread_reading WHERE account = ? AND thread_about = ? AND thread_id = ?",
			account, string(thread.About), thread.ID).Scan(&stored)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		at, err := db.ReadMoment(stored)
		if err != nil {
			return err
		}
		through, found = at, true
		return nil
	})
	return through, found, err
}

// Unread counts what each of several threads holds that this person has not
// read and did not write. Somebody's own comment is not something waiting on
// them, and neither is a thread they have read to the end.
func (s *Store) Unread(ctx context.Context, account string, about discussion.ThreadKind, ids []string) (map[string]int, error) {
	unread := map[string]int{}
	if len(ids) == 0 {
		return unread, nil
	}
	values := []any{account, string(about), account, string(about)}
	for _, id := range ids {
		values = append(values, id)
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT c.thread_id, COUNT(*) FROM comments c"+
				" LEFT JOIN thread_reading r ON r.account = ? AND r.thread_about = ?"+
				" AND r.thread_id = c.thread_id"+
				" WHERE c.author <> ? AND c.thread_about = ?"+
				" AND c.thread_id IN ("+db.Placeholders(len(ids))+")"+
				" AND (r.read_through IS NULL OR c.at > r.read_through)"+
				" GROUP BY c.thread_id", values...)
		if err != nil {
			return fmt.Errorf("counting the unread comments: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var count int
			if err := rows.Scan(&id, &count); err != nil {
				return err
			}
			unread[id] = count
		}
		return rows.Err()
	})
	return unread, err
}

// LastComments reads one preview per thread without loading conversations.
func (s *Store) LastComments(ctx context.Context, about discussion.ThreadKind, ids []string) (map[string]discussion.Comment, error) {
	return s.lastComments(ctx, about, ids, "")
}

// LastReplies returns each thread's latest comment from another account.
// If its unread count is positive, this latest reply is necessarily unread.
func (s *Store) LastReplies(ctx context.Context, account string, about discussion.ThreadKind, ids []string) (map[string]discussion.Comment, error) {
	return s.lastComments(ctx, about, ids, account)
}

func (s *Store) lastComments(ctx context.Context, about discussion.ThreadKind, ids []string, excludeAuthor string) (map[string]discussion.Comment, error) {
	last := map[string]discussion.Comment{}
	if len(ids) == 0 {
		return last, nil
	}
	values := make([]any, 0, len(ids)+1)
	for _, id := range ids {
		values = append(values, id)
	}
	values = append(values, string(about))
	condition := ""
	if excludeAuthor != "" {
		condition = " AND latest.author <> ?"
		values = append(values, excludeAuthor)
	}
	requested := strings.TrimSuffix(strings.Repeat("(?),", len(ids)), ",")
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"WITH requested(thread_id) AS (VALUES "+requested+") "+selectComment+
				" JOIN requested r ON c.id = (SELECT latest.id FROM comments latest"+
				" WHERE latest.thread_about = ? AND latest.thread_id = r.thread_id"+condition+
				" ORDER BY latest.at DESC, latest.id DESC LIMIT 1)", values...)
		if err != nil {
			return fmt.Errorf("reading the last comments: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			comment, err := scanComment(rows)
			if err != nil {
				return err
			}
			last[comment.Thread.ID] = comment
		}
		return rows.Err()
	})
	return last, err
}

// Recent returns the most recent comments of several threads together, newest
// first. It is what an activity feed reads: one query for the whole project
// rather than one conversation at a time.
func (s *Store) Recent(ctx context.Context, about discussion.ThreadKind, ids []string, limit int) ([]discussion.Comment, error) {
	comments := []discussion.Comment{}
	if len(ids) == 0 {
		return comments, nil
	}
	if limit < 1 || limit > MaxPage {
		return nil, fmt.Errorf("field limit: page size must be between 1 and %d, got %d", MaxPage, limit)
	}
	values := []any{string(about)}
	for _, id := range ids {
		values = append(values, id)
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			selectComment+" WHERE c.thread_about = ? AND c.thread_id IN ("+db.Placeholders(len(ids))+
				") ORDER BY c.at DESC, c.id DESC LIMIT ?", append(values, limit)...)
		if err != nil {
			return fmt.Errorf("reading the recent comments: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			comment, err := scanComment(rows)
			if err != nil {
				return err
			}
			comments = append(comments, comment)
		}
		return rows.Err()
	})
	return comments, err
}
