package store

import (
	"context"
	"database/sql"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent"
)

// Transition changes the workflow state of an open intent. From detects a stale move.
func (s *Store) Transition(ctx context.Context, id, from, to string, now time.Time) (intent.Intent, error) {
	var moved intent.Intent
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		current, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		if current.Closed {
			return ErrClosed
		}
		if from != "" && current.State != from {
			return ErrStateChanged
		}
		if current.State == to {
			moved = current
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE intents SET state = ?, moved = ?, updated = ? WHERE id = ?", to, db.Moment(now), db.Moment(now), id); err != nil {
			return writeError(err, to)
		}
		moved, err = get(ctx, tx, id)
		return err
	})
	return moved, err
}

// Close closes an intent without changing its workflow state.
func (s *Store) Close(ctx context.Context, id string, now time.Time) (intent.Intent, error) {
	return s.setClosed(ctx, id, true, now)
}

// Open reopens an intent in its existing workflow state.
func (s *Store) Open(ctx context.Context, id string, now time.Time) (intent.Intent, error) {
	return s.setClosed(ctx, id, false, now)
}

func (s *Store) setClosed(ctx context.Context, id string, closed bool, now time.Time) (intent.Intent, error) {
	var updated intent.Intent
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		current, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		if current.Closed == closed {
			updated = current
			return nil
		}
		if _, err := tx.ExecContext(ctx, "UPDATE intents SET closed = ?, updated = ? WHERE id = ?", closed, db.Moment(now), id); err != nil {
			return err
		}
		updated, err = get(ctx, tx, id)
		return err
	})
	return updated, err
}

func requireOpen(ctx context.Context, tx *sql.Tx, id string) error {
	var closed bool
	err := tx.QueryRowContext(ctx, "SELECT closed FROM intents WHERE id = ?", id).Scan(&closed)
	if err == sql.ErrNoRows {
		return ErrNoIntent
	}
	if err != nil {
		return err
	}
	if closed {
		return ErrClosed
	}
	return nil
}
