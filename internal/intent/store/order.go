package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
)

// MaxOrdered bounds the number of priority updates in one transaction.
const MaxOrdered = 10000

// Order returns every intent identifier in the project's priority order, and
// when that order last changed.
func (s *Store) Order(ctx context.Context) ([]string, time.Time, error) {
	var order []string
	var updated time.Time
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var err error
		if order, err = orderedIDs(ctx, tx); err != nil {
			return err
		}
		updated, err = orderUpdated(ctx, tx)
		return err
	})
	return order, updated, err
}

// Move puts an intent at a position in the priority order, counting from zero.
// A position past the end puts it last. The order is rewritten in one
// transaction, so a concurrent move either happens before or after this one.
func (s *Store) Move(ctx context.Context, id string, to int, now time.Time) ([]string, time.Time, error) {
	if to < 0 {
		return nil, time.Time{}, fmt.Errorf("field position: want a position counted from zero, got %d", to)
	}
	var order []string
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		current, err := orderedIDs(ctx, tx)
		if err != nil {
			return err
		}
		from := slices.Index(current, id)
		if from < 0 {
			return fmt.Errorf("%w: %s", ErrNoIntent, id)
		}
		if to >= len(current) {
			to = len(current) - 1
		}
		order = slices.Delete(current, from, from+1)
		order = slices.Insert(order, to, id)
		for position, one := range order {
			if _, err := tx.ExecContext(ctx, "UPDATE intents SET position = ? WHERE id = ?", position, one); err != nil {
				return fmt.Errorf("ordering the intent %s: %w", one, err)
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE roadmap_order SET updated = ? WHERE id = 1", db.Moment(now))
		return err
	})
	return order, now.UTC(), err
}

// orderUpdated reads when the priority order last changed.
func orderUpdated(ctx context.Context, tx *sql.Tx) (time.Time, error) {
	var updated string
	if err := tx.QueryRowContext(ctx, "SELECT updated FROM roadmap_order WHERE id = 1").Scan(&updated); err != nil {
		return time.Time{}, fmt.Errorf("reading when the priority order changed: %w", err)
	}
	return db.ReadMoment(updated)
}

// orderedIDs reads the priority order inside a transaction.
func orderedIDs(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM intents ORDER BY position, id LIMIT ?", MaxOrdered+1)
	if err != nil {
		return nil, fmt.Errorf("reading the priority order: %w", err)
	}
	defer rows.Close()
	var order []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		order = append(order, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(order) > MaxOrdered {
		return nil, fmt.Errorf("the roadmap holds more than %d intents, which is more than one ordered list can be", MaxOrdered)
	}
	return order, nil
}
