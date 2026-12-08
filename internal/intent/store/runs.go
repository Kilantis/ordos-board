package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent"
)

// CreateRun records a run ordos has started for an intent. Reporting the same run
// twice is refused: the second report is an update of the first.
func (s *Store) CreateRun(ctx context.Context, run intent.Run, now time.Time) (intent.Run, error) {
	if err := run.Check(); err != nil {
		return intent.Run{}, err
	}
	run.Reported = now.UTC()
	progress, steps, err := encodeRun(run)
	if err != nil {
		return intent.Run{}, err
	}
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO runs (id, intent, workflow, url, branch, request, progress, steps, reported)"+
				" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			run.ID, run.Intent, run.Workflow, run.URL, run.Branch, run.Request, progress, steps, db.Moment(run.Reported))
		if err == nil {
			return nil
		}
		message := strings.ToUpper(err.Error())
		switch {
		case strings.Contains(message, "UNIQUE CONSTRAINT FAILED"):
			return fmt.Errorf("%w: %s", ErrRunExists, run.ID)
		case strings.Contains(message, "FOREIGN KEY CONSTRAINT"):
			return fmt.Errorf("%w: %s", ErrNoIntent, run.Intent)
		}
		return err
	})
	if err != nil {
		return intent.Run{}, err
	}
	return run, nil
}

// ErrRunExists reports a run identifier that is already recorded.
var ErrRunExists = errors.New("a run with this identifier already exists")

// UpdateRun replaces the latest progress reported for a run.
func (s *Store) UpdateRun(ctx context.Context, run intent.Run, now time.Time) (intent.Run, error) {
	if err := run.Check(); err != nil {
		return intent.Run{}, err
	}
	run.Reported = now.UTC()
	progress, steps, err := encodeRun(run)
	if err != nil {
		return intent.Run{}, err
	}
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			"UPDATE runs SET workflow = ?, url = ?, branch = ?, request = ?, progress = ?, steps = ?, reported = ?"+
				" WHERE id = ? AND intent = ?",
			run.Workflow, run.URL, run.Branch, run.Request, progress, steps, db.Moment(run.Reported), run.ID, run.Intent)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: %s", ErrNoRun, run.ID)
		}
		return nil
	})
	if err != nil {
		return intent.Run{}, err
	}
	return run, nil
}

// GetRun returns one reported run.
func (s *Store) GetRun(ctx context.Context, id string) (intent.Run, error) {
	var run intent.Run
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT id, intent, workflow, url, branch, request, progress, steps, reported FROM runs WHERE id = ?", id)
		var err error
		run, err = scanRun(row)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrNoRun, id)
		}
		return err
	})
	return run, err
}

// RunQuery selects reports before pagination.
type RunQuery struct {
	Intent          string
	Search          string
	After           string
	Limit           int
	LatestPerIntent bool
}

// ListRuns returns matching reports, most recently reported first.
func (s *Store) ListRuns(ctx context.Context, q RunQuery) ([]intent.Run, string, error) {
	var where []string
	var values []any
	if q.LatestPerIntent {
		where = append(where, "id = (SELECT latest.id FROM runs latest WHERE latest.intent = runs.intent"+
			" ORDER BY latest.reported DESC, latest.id DESC LIMIT 1)")
	}
	if q.Intent != "" {
		where = append(where, "intent = ?")
		values = append(values, q.Intent)
	}
	if q.Search != "" {
		pattern := "%" + escapeLike(q.Search) + "%"
		where = append(where, `(id LIKE ? ESCAPE '\' OR intent LIKE ? ESCAPE '\' OR EXISTS
			(SELECT 1 FROM intents WHERE intents.id = runs.intent AND title LIKE ? ESCAPE '\'))`)
		values = append(values, pattern, pattern, pattern)
	}
	return s.runsPage(ctx, where, values, q.After, q.Limit)
}

// runsPage paginates matching runs, newest first.
func (s *Store) runsPage(ctx context.Context, where []string, values []any, after string, limit int) ([]intent.Run, string, error) {
	if limit < 1 || limit > MaxPage {
		return nil, "", fmt.Errorf("field limit: page size must be between 1 and %d, got %d", MaxPage, limit)
	}
	if after != "" {
		reported, id, found := strings.Cut(after, db.CursorSeparator)
		if !found {
			return nil, "", db.ErrCursor
		}
		where = append(where, "(reported, id) < (?, ?)")
		values = append(values, reported, id)
	}
	query := "SELECT id, intent, workflow, url, branch, request, progress, steps, reported FROM runs"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY reported DESC, id DESC LIMIT ?"

	var found []intent.Run
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, append(values, limit)...)
		if err != nil {
			return fmt.Errorf("reading the runs: %w", err)
		}
		defer rows.Close()
		found = nil
		for rows.Next() {
			run, err := scanRun(rows)
			if err != nil {
				return err
			}
			found = append(found, run)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(found) == limit {
		last := found[len(found)-1]
		next = db.Moment(last.Reported) + db.CursorSeparator + last.ID
	}
	return found, next, nil
}

// LatestRuns returns the most recently reported run of each named intent, which
// is what a list of intents shows without asking once per row.
func (s *Store) LatestRuns(ctx context.Context, ids []string) (map[string]intent.Run, error) {
	latest := map[string]intent.Run{}
	if len(ids) == 0 {
		return latest, nil
	}
	values := make([]any, 0, len(ids))
	for _, id := range ids {
		values = append(values, id)
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"WITH requested(intent_id) AS (VALUES "+strings.TrimSuffix(strings.Repeat("(?),", len(ids)), ",")+") "+
				"SELECT id, intent, workflow, url, branch, request, progress, steps, reported FROM runs"+
				" JOIN requested r ON runs.id = (SELECT latest.id FROM runs latest"+
				" WHERE latest.intent = r.intent_id ORDER BY latest.reported DESC, latest.id DESC LIMIT 1)", values...)
		if err != nil {
			return fmt.Errorf("reading the latest runs: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			run, err := scanRun(rows)
			if err != nil {
				return err
			}
			latest[run.Intent] = run
		}
		return rows.Err()
	})
	return latest, err
}

// scanRun reads one run row.
func scanRun(row interface{ Scan(...any) error }) (intent.Run, error) {
	var run intent.Run
	var progress sql.NullString
	var steps, reported string
	if err := row.Scan(&run.ID, &run.Intent, &run.Workflow, &run.URL, &run.Branch, &run.Request,
		&progress, &steps, &reported); err != nil {
		return intent.Run{}, err
	}
	if progress.Valid {
		var reading intent.Progress
		if err := json.Unmarshal([]byte(progress.String), &reading); err != nil {
			return intent.Run{}, fmt.Errorf("reading the progress of the run %s: %w", run.ID, err)
		}
		run.Progress = &reading
	}
	if err := json.Unmarshal([]byte(steps), &run.Steps); err != nil {
		return intent.Run{}, fmt.Errorf("reading the steps of the run %s: %w", run.ID, err)
	}
	at, err := db.ReadMoment(reported)
	if err != nil {
		return intent.Run{}, err
	}
	run.Reported = at
	return run, nil
}

// encodeRun prepares the parts of a run stored as documents.
func encodeRun(run intent.Run) (progress any, steps string, err error) {
	if run.Progress != nil {
		encoded, err := json.Marshal(run.Progress)
		if err != nil {
			return nil, "", fmt.Errorf("encoding the run's progress: %w", err)
		}
		progress = string(encoded)
	}
	encoded, err := json.Marshal(run.Steps)
	if err != nil {
		return nil, "", fmt.Errorf("encoding the run's steps: %w", err)
	}
	return progress, string(encoded), nil
}
