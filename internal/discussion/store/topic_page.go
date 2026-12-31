package store

import (
	"context"
	"database/sql"
	"fmt"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/discussion"
)

// TopicPage searches titles and messages without loading every conversation.
// The reserved roadmap discussion is excluded from this brainstorm screen.
func (s *Store) TopicPage(ctx context.Context, archived, searchComments bool, search string, after string, limit int) ([]discussion.Topic, string, error) {
	if limit < 1 || limit > MaxPage {
		return nil, "", fmt.Errorf("field limit: invalid page size")
	}
	where := " WHERE t.archived = ? AND t.id <> 'roadmap'"
	values := []any{archived}
	if search != "" {
		where += " AND (instr(search_text(t.title), search_text(?)) > 0"
		values = append(values, search)
		if searchComments {
			where += ` OR EXISTS(
   SELECT 1 FROM comments c WHERE c.thread_about = 'topic' AND c.thread_id = t.id
   AND instr(search_text(c.text), search_text(?)) > 0)`
			values = append(values, search)
		}
		where += ")"
	}
	next := ""
	if after != "" {
		position, err := db.DecodePosition(after)
		if err != nil {
			return nil, "", err
		}
		where += " AND (t.updated < ? OR (t.updated = ? AND t.id < ?))"
		values = append(values, position.Value, position.Value, position.ID)
	}
	var topics []discussion.Topic
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, selectTopic+where+" ORDER BY t.updated DESC, t.id DESC LIMIT ?", append(values, limit+1)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			topic, err := scanTopic(rows)
			if err != nil {
				return err
			}
			topics = append(topics, topic)
		}
		return rows.Err()
	})
	if len(topics) > limit {
		topics = topics[:limit]
		last := topics[len(topics)-1]
		next = db.EncodePosition(db.Moment(last.Updated), last.ID)
	}
	return topics, next, err
}
