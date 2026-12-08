// Package store persists process states and webhooks in one transaction.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/configuration"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/process"
)

//go:embed schema
var files embed.FS

// Schema returns the migration name and files. The first migration seeds a
// starting process, so a new installation is usable before anybody configures
// anything.
func Schema() (string, fs.FS, error) {
	schema, err := fs.Sub(files, "schema")
	if err != nil {
		return "", nil, fmt.Errorf("reading the configuration schema: %w", err)
	}
	return "configuration", schema, nil
}

// A Store keeps the configuration in a database whose schema has been applied.
type Store struct {
	database *db.Database
}

// New uses a database whose configuration schema has been applied.
func New(database *db.Database) *Store { return &Store{database: database} }

// Read returns the whole configuration.
func (s *Store) Read(ctx context.Context) (configuration.Configuration, error) {
	var current configuration.Configuration
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var err error
		current, err = read(ctx, tx)
		return err
	})
	return current, err
}

// Save checks the observed version and atomically replaces the configuration.
// Reassignments run before state removal so intent references remain valid.
func (s *Store) Save(ctx context.Context, next configuration.Configuration, observed int64, reassign map[string]string, now time.Time) (configuration.Configuration, error) {
	if err := next.Check(); err != nil {
		return configuration.Configuration{}, err
	}
	var saved configuration.Configuration
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		var version int64
		if err := tx.QueryRowContext(ctx, "SELECT version FROM configuration WHERE id = 1").Scan(&version); err != nil {
			return err
		}
		if version != observed {
			return fmt.Errorf("%w: it is now at version %d, and this save was built on %d",
				configuration.ErrStale, version, observed)
		}

		if err := upsertStates(ctx, tx, next.Process.States); err != nil {
			return err
		}
		if err := reassignIntents(ctx, tx, reassign, db.Moment(now)); err != nil {
			return err
		}
		if err := deleteRemovedStates(ctx, tx, next.Process.States); err != nil {
			return err
		}
		if err := writeCalls(ctx, tx, next.Calls); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE configuration SET ordos_address = ?, upload_limit = ?, id_prefix = ?, version = version + 1, updated = ? WHERE id = 1",
			next.Connections.OrdosAddress, next.UploadLimit, next.IDPrefix, db.Moment(now)); err != nil {
			return err
		}
		var err error
		saved, err = read(ctx, tx)
		return err
	})
	return saved, err
}

// read loads the whole document inside the caller's transaction, so a page and
// the version it was read at describe the same configuration.
func read(ctx context.Context, tx *sql.Tx) (configuration.Configuration, error) {
	var current configuration.Configuration
	var updated string
	err := tx.QueryRowContext(ctx, "SELECT ordos_address, upload_limit, id_prefix, version, updated FROM configuration WHERE id = 1").
		Scan(&current.Connections.OrdosAddress, &current.UploadLimit, &current.IDPrefix, &current.Version, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return configuration.Configuration{}, ErrNoConfiguration
	}
	if err != nil {
		return configuration.Configuration{}, fmt.Errorf("reading the configuration: %w", err)
	}
	if current.Updated, err = db.ReadMoment(updated); err != nil {
		return configuration.Configuration{}, err
	}
	current.Process.UpdatedAt = current.Updated

	states, err := tx.QueryContext(ctx,
		"SELECT key, name, note, outside FROM process_states ORDER BY position, key")
	if err != nil {
		return configuration.Configuration{}, fmt.Errorf("reading the process states: %w", err)
	}
	defer states.Close()
	for states.Next() {
		var state process.State
		if err := states.Scan(&state.Key, &state.Name,
			&state.Note, &state.Outside); err != nil {
			return configuration.Configuration{}, err
		}

		current.Process.States = append(current.Process.States, state)
	}
	if err := states.Err(); err != nil {
		return configuration.Configuration{}, err
	}

	configured, err := tx.QueryContext(ctx,
		"SELECT id, name, trigger_on, method, endpoint, authentication, audience, body, enabled FROM calls ORDER BY position, id")
	if err != nil {
		return configuration.Configuration{}, fmt.Errorf("reading the calls: %w", err)
	}
	defer configured.Close()
	current.Calls = []calls.Call{}
	for configured.Next() {
		var call calls.Call
		if err := configured.Scan(&call.ID, &call.Name, &call.Trigger, &call.Method, &call.Endpoint,
			&call.Authentication, &call.Audience, &call.Body, &call.Enabled); err != nil {
			return configuration.Configuration{}, err
		}
		current.Calls = append(current.Calls, call)
	}
	return current, configured.Err()
}

// Write destinations before reassigning intents to them.
func upsertStates(ctx context.Context, tx *sql.Tx, states []process.State) error {
	for position, state := range states {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO process_states (key, name, note, outside, position)"+
				" VALUES (?, ?, ?, ?, ?)"+
				" ON CONFLICT(key) DO UPDATE SET name = excluded.name,"+
				" note = excluded.note,"+
				" outside = excluded.outside, position = excluded.position",
			state.Key, state.Name,
			state.Note, state.Outside, position)
		if err != nil {
			return fmt.Errorf("saving the process state %s: %w", state.Key, err)
		}
	}
	return nil
}

// Foreign keys reject removal of a state still referenced by an intent.
func deleteRemovedStates(ctx context.Context, tx *sql.Tx, states []process.State) error {
	keep := map[string]bool{}
	for _, state := range states {
		keep[state.Key] = true
	}
	stored, err := stateKeys(ctx, tx)
	if err != nil {
		return err
	}
	for _, key := range stored {
		if keep[key] {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM process_states WHERE key = ?", key); err != nil {
			if isReferenced(err) {
				return fmt.Errorf("%w: %s", configuration.ErrStateInUse, key)
			}
			return err
		}
	}
	return nil
}

// reassignIntents moves affected intents within the configuration transaction.
func reassignIntents(ctx context.Context, tx *sql.Tx, reassign map[string]string, moment string) error {
	for from, to := range reassign {
		if from == "" || to == "" || from == to {
			return fmt.Errorf("%w: reassign %q to %q is invalid", configuration.ErrInvalidReassign, from, to)
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE intents SET state = ?, moved = ?, updated = ? WHERE state = ?",
			to, moment, moment, from); err != nil {
			return fmt.Errorf("reassigning intents from %s to %s: %w", from, to, err)
		}
	}
	return nil
}

// writeCalls replaces the configured calls.
func writeCalls(ctx context.Context, tx *sql.Tx, configured []calls.Call) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM calls"); err != nil {
		return err
	}
	for position, call := range configured {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO calls (id, name, trigger_on, method, endpoint, authentication, audience, body, enabled, position)"+
				" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			call.ID, call.Name, call.Trigger, call.Method, call.Endpoint,
			string(call.Authentication), call.Audience, call.Body, call.Enabled, position)
		if err != nil {
			return fmt.Errorf("saving the call %s: %w", call.ID, err)
		}
	}
	return nil
}

// stateKeys reads the configured state identifiers.
func stateKeys(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT key FROM process_states")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// isReferenced reports whether a delete failed because another row references
// it. The driver reports the constraint in the message.
func isReferenced(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY CONSTRAINT")
}

// ErrNoConfiguration reports a database whose configuration row is missing,
// which means the schema was not applied.
var ErrNoConfiguration = errors.New("the configuration has not been created; apply the migrations first")
