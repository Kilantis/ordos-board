// Package store keeps proof metadata in SQL and documents in object storage.
// A proof is a singleton of its intent: filing a new one replaces whatever
// was recorded before, including its stored document. Documents are uploaded
// before committing their metadata. A failed commit attempts cleanup; failed
// cleanup can leave an unreferenced object.
package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"sync"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/proof"
	"code.kilantis.com/ordos-board/internal/storage"
)

//go:embed schema
var files embed.FS

// Schema returns the migration name and files. Proofs reference intents, so the
// intent schema is applied first.
func Schema() (string, fs.FS, error) {
	schema, err := fs.Sub(files, "schema")
	if err != nil {
		return "", nil, fmt.Errorf("reading the proof schema: %w", err)
	}
	return "proof", schema, nil
}

// Errors callers distinguish with errors.Is.
var (
	// ErrNoProof reports an intent with no proof filed.
	ErrNoProof = errors.New("no proof has been filed for this intent")

	// ErrNoIntent reports a recording about work the board does not have.
	ErrNoIntent = errors.New("the recording is about an intent this board does not have")

	// ErrIntentMismatch reports a recording whose own intent does not match
	// the intent it was filed against.
	ErrIntentMismatch = errors.New("the recording is about a different intent than the one it was filed against")
)

// A Store keeps proofs in a database and an object store.
type Store struct {
	documents sync.RWMutex
	database  *db.Database
	files     *storage.Files
}

// New uses a database whose proof schema has been applied, and the object store
// the documents are kept in.
func New(database *db.Database, objects *storage.Files) *Store {
	return &Store{database: database, files: objects}
}

// File replaces an intent's proof. The document must identify the same intent.
// Reusing an idempotency key requires identical document bytes.
func (s *Store) File(ctx context.Context, intent string, document []byte, idempotency string, now time.Time) (proof.Proof, error) {
	recording, err := proof.Read(document)
	if err != nil {
		return proof.Proof{}, err
	}
	if recording.Intent != intent {
		return proof.Proof{}, fmt.Errorf("%w: got %s, want %s", ErrIntentMismatch, recording.Intent, intent)
	}
	if idempotency != "" {
		existing, found, err := s.byIdempotency(ctx, idempotency, document)
		if err != nil {
			return proof.Proof{}, err
		}
		if found {
			return existing, nil
		}
	}
	fingerprint := sha256.Sum256(document)
	counted, verdict := recording.Summarize()
	filed := proof.Proof{
		ID: db.NewID("p", now), Intent: recording.Intent, Title: recording.Title, Verdict: verdict,
		Run: recording.Run, Scenarios: counted,
		Recorded: now.UTC(), Size: int64(len(document)),
	}
	key := documentKey(filed.ID)
	if err := s.files.Write(ctx, key, bytes.NewReader(document), int64(len(document))); err != nil {
		return proof.Proof{}, fmt.Errorf("storing the recorded proof: %w", err)
	}
	// Keep replacement cleanup from removing a document while a reader opens it.
	s.documents.Lock()
	defer s.documents.Unlock()
	var previousKey string
	var replay *proof.Proof
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		if idempotency != "" {
			row := tx.QueryRowContext(ctx, selectProof+", request_hash FROM proofs WHERE idempotency = ?", idempotency)
			var saved []byte
			existing, err := scan(row, &saved)
			if err == nil {
				if !bytes.Equal(saved, fingerprint[:]) {
					return db.ErrIdempotency
				}
				replay = &existing
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		row := tx.QueryRowContext(ctx, "SELECT object_key FROM proofs WHERE intent = ?", filed.Intent)
		switch err := row.Scan(&previousKey); {
		case errors.Is(err, sql.ErrNoRows):
			previousKey = ""
		case err != nil:
			return err
		}
		_, err := tx.ExecContext(ctx,
			"INSERT INTO proofs (intent, id, title, verdict, run, passed, stopped, kinds, failed, skipped,"+
				" object_key, size, recorded, idempotency, request_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"+
				" ON CONFLICT(intent) DO UPDATE SET id = excluded.id, title = excluded.title, verdict = excluded.verdict,"+
				" run = excluded.run, passed = excluded.passed, stopped = excluded.stopped, kinds = excluded.kinds,"+
				" failed = excluded.failed, skipped = excluded.skipped, object_key = excluded.object_key,"+
				" size = excluded.size, recorded = excluded.recorded, idempotency = excluded.idempotency,"+
				" request_hash = excluded.request_hash",
			filed.Intent, filed.ID, filed.Title, string(filed.Verdict), filed.Run,
			counted.Passed, counted.Interrupted, counted.Surfaces, counted.Failed, counted.Skipped, key, filed.Size,
			db.Moment(filed.Recorded), nullable(idempotency), fingerprint[:])
		if err != nil && strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY CONSTRAINT") {
			return fmt.Errorf("%w: %s", ErrNoIntent, filed.Intent)
		}
		return err
	})
	if err != nil || replay != nil {
		// Remove the uploaded object if the transaction did not use it.
		if removal := s.files.Delete(ctx, key); removal != nil && !errors.Is(removal, storage.ErrNotFound) {
			return proof.Proof{}, errors.Join(err, fmt.Errorf("removing the unreferenced document %s: %w", key, removal))
		}
		if replay != nil {
			return *replay, nil
		}
		if idempotency != "" && strings.Contains(strings.ToUpper(err.Error()), "UNIQUE CONSTRAINT") {
			existing, found, readErr := s.byIdempotency(ctx, idempotency, document)
			if readErr != nil {
				return proof.Proof{}, readErr
			}
			if found {
				return existing, nil
			}
		}
		return proof.Proof{}, err
	}
	if previousKey != "" && previousKey != key {
		if removal := s.files.Delete(ctx, previousKey); removal != nil && !errors.Is(removal, storage.ErrNotFound) {
			// The replacement is committed. A cleanup failure must not report it as failed.
			return filed, nil
		}
	}
	return filed, nil
}

// Get returns the proof filed for an intent.
func (s *Store) Get(ctx context.Context, intent string) (proof.Proof, error) {
	var found proof.Proof
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, selectProof+" FROM proofs WHERE intent = ?", intent)
		var err error
		found, err = scan(row)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrNoProof, intent)
		}
		return err
	})
	return found, err
}

// Document returns the stored proof bytes. Uploads enforce the size limit,
// so the document can be read into memory.
func (s *Store) Document(ctx context.Context, intent string) (proof.Proof, []byte, error) {
	s.documents.RLock()
	defer s.documents.RUnlock()
	var found proof.Proof
	var key string
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, selectProof+", object_key FROM proofs WHERE intent = ?", intent)
		var err error
		found, err = scan(row, &key)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrNoProof, intent)
		}
		return err
	})
	if err != nil {
		return proof.Proof{}, nil, err
	}
	content, size, err := s.files.Read(ctx, key)
	if err != nil {
		return proof.Proof{}, nil, fmt.Errorf("reading the recorded proof for %s: %w", intent, err)
	}
	defer content.Close()
	if size > proof.MaxDocumentBytes {
		return proof.Proof{}, nil, fmt.Errorf("the recorded proof for %s exceeds the size limit", intent)
	}
	document, err := io.ReadAll(io.LimitReader(content, proof.MaxDocumentBytes))
	if err != nil {
		return proof.Proof{}, nil, fmt.Errorf("reading the recorded proof for %s: %w", intent, err)
	}
	return found, document, nil
}

// OfIntents reads current proof summaries for multiple intents in one query.
func (s *Store) OfIntents(ctx context.Context, intents []string) (map[string]proof.Proof, error) {
	found := map[string]proof.Proof{}
	if len(intents) == 0 {
		return found, nil
	}
	values := make([]any, 0, len(intents))
	for _, id := range intents {
		values = append(values, id)
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			selectProof+" FROM proofs WHERE intent IN ("+db.Placeholders(len(intents))+")", values...)
		if err != nil {
			return fmt.Errorf("reading the recordings: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			one, err := scan(rows)
			if err != nil {
				return err
			}
			found[one.Intent] = one
		}
		return rows.Err()
	})
	return found, err
}

// selectProof lists the columns a summary is read from. Reading a document adds
// the object key to them, which no response ever carries.
const selectProof = "SELECT id, intent, title, verdict, run, passed, stopped, kinds, failed, skipped, size, recorded"

// byIdempotency returns what a retried creation already filed.
func (s *Store) byIdempotency(ctx context.Context, idempotency string, document []byte) (proof.Proof, bool, error) {
	var found proof.Proof
	filed := false
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, selectProof+", request_hash FROM proofs WHERE idempotency = ?", idempotency)
		var saved []byte
		one, err := scan(row, &saved)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		fingerprint := sha256.Sum256(document)
		if !bytes.Equal(saved, fingerprint[:]) {
			return db.ErrIdempotency
		}
		found, filed = one, true
		return nil
	})
	return found, filed, err
}

// scan reads one proof summary.
func scan(row interface{ Scan(...any) error }, extra ...any) (proof.Proof, error) {
	var one proof.Proof
	var verdict, recorded string
	fields := []any{&one.ID, &one.Intent, &one.Title, &verdict, &one.Run,
		&one.Scenarios.Passed, &one.Scenarios.Interrupted, &one.Scenarios.Surfaces, &one.Scenarios.Failed, &one.Scenarios.Skipped, &one.Size, &recorded}
	err := row.Scan(append(fields, extra...)...)
	if err != nil {
		return proof.Proof{}, err
	}
	one.Verdict = proof.Verdict(verdict)
	at, err := db.ReadMoment(recorded)
	if err != nil {
		return proof.Proof{}, err
	}
	one.Recorded = at
	return one, nil
}

// documentKey is where a proof's document is stored. Keys are the board's own
// addresses: no part of one comes from a caller, and the storage component
// accepts only lowercase letters, digits and hyphens in a key's parts.
func documentKey(id string) string { return "proofs/" + id }

// nullable stores an empty idempotency value as nothing, so the unique index
// does not treat two absent values as the same.
func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}
