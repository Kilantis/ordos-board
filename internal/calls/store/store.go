// Package store persists webhook deliveries and retries across server restarts.
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"time"

	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/db"
)

//go:embed schema/*.sql
var schema embed.FS

func Schema() (string, fs.FS, error) {
	files, err := fs.Sub(schema, "schema")
	return "webhooks", files, err
}

type Store struct{ database *db.Database }

func New(database *db.Database) *Store { return &Store{database} }

// Delivery includes a snapshot of the request, so later configuration edits
// cannot change an event already accepted. Credentials are resolved at send time.
type Delivery struct {
	ID          string            `json:"id"`
	Call        calls.Call        `json:"call"`
	Values      map[string]string `json:"-"`
	State       string            `json:"state"`
	Attempts    int               `json:"attempts"`
	NextAttempt string            `json:"nextAttempt"`
	Status      int               `json:"status"`
	Problem     string            `json:"problem,omitempty"`
	Created     string            `json:"created"`
}

const columns = "id, call_json, values_json, state, attempts, next_attempt, status, problem, created"

func scan(row interface{ Scan(...any) error }) (Delivery, error) {
	var d Delivery
	var call, values string
	if err := row.Scan(&d.ID, &call, &values, &d.State, &d.Attempts, &d.NextAttempt, &d.Status, &d.Problem, &d.Created); err != nil {
		return d, err
	}
	if err := json.Unmarshal([]byte(call), &d.Call); err != nil {
		return d, err
	}
	d.Call.Enabled = true // Only enabled triggers enqueue deliveries.
	return d, json.Unmarshal([]byte(values), &d.Values)
}

// ProcessNext leases one due delivery. No database transaction stays open
// during the network request. A crashed worker's lease expires automatically.
func (s *Store) ProcessNext(ctx context.Context, sender *calls.Sender, now time.Time) (bool, error) {
	var d Delivery
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		var err error
		d, err = scan(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM webhook_deliveries WHERE state = 'pending' AND next_attempt <= ? AND lease_until <= ? ORDER BY next_attempt,id LIMIT 1", db.Moment(now), db.Moment(now)))
		if err != nil {
			return err
		}
		d.Attempts++
		_, err = tx.ExecContext(ctx, "UPDATE webhook_deliveries SET lease_until = ?, attempts = ? WHERE id = ?", db.Moment(now.Add(2*calls.Timeout)), d.Attempts, d.ID)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	result, sendErr := sender.SendDelivery(ctx, d.Call, d.Values, d.ID)
	state := "delivered"
	if sendErr != nil || !result.Delivered() {
		state = "failed"
		if sendErr == nil && d.Attempts < 8 && (result.Status == 0 || result.Status == 408 || result.Status == 429 || result.Status >= 500) {
			state = "pending"
		}
	}
	if sendErr != nil {
		result.Problem = calls.PreparationProblem(sendErr)
	}
	delay := min(5*time.Second*time.Duration(1<<min(d.Attempts-1, 6)), 5*time.Minute)
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE webhook_deliveries SET state = ?, next_attempt = ?, lease_until = '', status = ?, problem = ? WHERE id = ? AND attempts = ?", state, db.Moment(now.Add(result.Elapsed+delay)), result.Status, result.Problem, d.ID, d.Attempts)
		return err
	})
	return true, err
}

func (s *Store) List(ctx context.Context, after string, limit int) ([]Delivery, string, error) {
	if limit < 1 || limit > 200 {
		return nil, "", db.ErrCursor
	}
	where := ""
	args := []any{}
	if after != "" {
		pos, err := db.DecodePosition(after)
		if err != nil {
			return nil, "", err
		}
		where = " WHERE (created,id) < (?,?)"
		args = append(args, pos.Value, pos.ID)
	}
	items := []Delivery{}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT "+columns+" FROM webhook_deliveries"+where+" ORDER BY created DESC,id DESC LIMIT ?", append(args, limit+1)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			one, err := scan(rows)
			if err != nil {
				return err
			}
			items = append(items, one)
		}
		return rows.Err()
	})
	next := ""
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		next = db.EncodePosition(last.Created, last.ID)
	}
	return items, next, err
}

// Retry requeues a terminal failure, retaining its original request and ID.
func (s *Store) Retry(ctx context.Context, id string, now time.Time) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "UPDATE webhook_deliveries SET state = 'pending', attempts = 0, next_attempt = ?, lease_until = '' WHERE id = ? AND state = 'failed'", db.Moment(now), id)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n == 0 {
			return sql.ErrNoRows
		}
		return err
	})
}
