// Package store persists intents, the project's priority order, what each
// intent comes after, and the runs ordos reports about them.
package store

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent"
	"code.kilantis.com/ordos-board/internal/validate"
)

//go:embed schema
var files embed.FS

// Schema returns the migration name and files. It references the process
// states, so the configuration schema is applied first.
func Schema() (string, fs.FS, error) {
	schema, err := fs.Sub(files, "schema")
	if err != nil {
		return "", nil, fmt.Errorf("reading the intent schema: %w", err)
	}
	return "intent", schema, nil
}

// Errors callers distinguish with errors.Is.
var (
	// ErrNoIntent reports an intent that does not exist.
	ErrNoIntent = errors.New("intent not found")
	ErrClosed   = errors.New("the intent is closed; reopen it before changing it")

	// ErrIntentExists reports creating an intent whose identifier is taken.
	ErrIntentExists = errors.New("an intent with this identifier already exists")

	// ErrStateChanged reports a state change whose starting point is no longer
	// the intent's state: somebody or ordos moved it in between.
	ErrStateChanged = errors.New("the intent is no longer in the state this change started from")

	// ErrUnknownState reports a state the process does not configure. The
	// process is what says which states exist; this is the database refusing a
	// reference to one that does not.
	ErrUnknownState = errors.New("the process does not configure this state")

	// ErrNoRun reports a run that does not exist.
	ErrNoRun = errors.New("run not found")
)

// MaxPage limits the number of intents returned by List.
const MaxPage = 200

// A Store keeps intents in a database whose intent schema has been applied.
type Store struct {
	database *db.Database
}

// New uses a database whose intent schema has been applied.
func New(database *db.Database) *Store { return &Store{database: database} }

// Create adds an intent at the end of the roadmap. The state must be one the
// process configures.
func (s *Store) Create(ctx context.Context, one intent.Intent, now time.Time) (intent.Intent, error) {
	err := s.database.Write(ctx, func(tx *sql.Tx) error { return insertIntent(ctx, tx, &one, now) })
	return one, err
}

// CreateNext assigns an unused identifier and creates the intent in one transaction.
func (s *Store) CreateNext(ctx context.Context, one intent.Intent, prefix string, now time.Time) (intent.Intent, error) {
	if prefix == "" {
		prefix = "I"
	}
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		for {
			var next int64
			if err := tx.QueryRowContext(ctx, "UPDATE intent_id_counter SET value = value + 1 WHERE id = 1 RETURNING value").Scan(&next); err != nil {
				return err
			}
			one.ID = fmt.Sprintf("%s-%d", prefix, next)
			var exists bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM intents WHERE id = ?)", one.ID).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				break
			}
		}
		return insertIntent(ctx, tx, &one, now)
	})
	return one, err
}

func insertIntent(ctx context.Context, tx *sql.Tx, one *intent.Intent, now time.Time) error {
	if err := one.Check(); err != nil {
		return err
	}
	one.Created, one.Updated, one.Moved = now.UTC(), now.UTC(), now.UTC()
	document, points, facts, err := encodeDocument(*one)
	if err != nil {
		return err
	}
	// Positions count from zero; a new intent comes last.
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(position) + 1, 0) FROM intents").Scan(&one.Position); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO intents (id, title, want, state, short, document, points, facts, written_by, published, position, created, updated, moved) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		one.ID, one.Title, one.Want, one.State, one.Short, document, points, facts, one.WrittenBy,
		moment(one.Published), one.Position, db.Moment(one.Created), db.Moment(one.Updated), db.Moment(one.Moved))
	return writeError(err, one.State)
}

// Update replaces an intent's document and title. It does not change the state
// or the priority order: those are separate operations with their own
// permissions, so editing a document can never move work through the process.
func (s *Store) Update(ctx context.Context, one intent.Intent, now time.Time) (intent.Intent, error) {
	return s.Edit(ctx, one.ID, func(current *intent.Intent) {
		current.Title, current.Want, current.Short = one.Title, one.Want, one.Short
		current.Points, current.Document, current.Facts = one.Points, one.Document, one.Facts
		current.WrittenBy, current.Published = one.WrittenBy, one.Published
	}, nil, now)
}

// Edit applies document edits and dependency replacement atomically to the latest intent.
func (s *Store) Edit(ctx context.Context, id string, apply func(*intent.Intent), dependencies *[]string, now time.Time) (intent.Intent, error) {
	var updated intent.Intent
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		current, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		if current.Closed {
			return ErrClosed
		}
		if apply != nil {
			apply(&current)
			if err := current.Check(); err != nil {
				return err
			}
			document, points, facts, err := encodeDocument(current)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				"UPDATE intents SET title = ?, want = ?, short = ?, document = ?, points = ?, facts = ?, written_by = ?, published = ?, updated = ? WHERE id = ?",
				current.Title, current.Want, current.Short, document, points, facts, current.WrittenBy, moment(current.Published), db.Moment(now), id); err != nil {
				return err
			}
		}
		if dependencies != nil {
			if _, err := setDependencies(ctx, tx, id, *dependencies, now); err != nil {
				return err
			}
		}
		updated, err = get(ctx, tx, id)
		return err
	})
	return updated, err
}

// Get returns one intent.
func (s *Store) Get(ctx context.Context, id string) (intent.Intent, error) {
	var one intent.Intent
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var err error
		one, err = get(ctx, tx, id)
		return err
	})
	return one, err
}

// Order is how intents are read: in the project's priority order, or by when
// they last changed, which is what an activity view shows.
type Order string

const (
	// ByPriority is the roadmap's own order.
	ByPriority Order = "priority"

	// ByUpdated puts the most recently changed first.
	ByUpdated Order = "updated"
)

// Valid reports whether the order is one the store can read in.
func (o Order) Valid() bool { return o == ByPriority || o == ByUpdated }

// Page selects and orders intents. Filters apply before pagination.
type Page struct {
	Closed *bool
	// Pending selects intents with or without unread actionable notifications.
	Pending *bool
	Account string
	// States limits the results to the given workflow states.
	States []string
	// Search matches the title, the short description and the identifier.
	Search string
	// Order is the order rows are returned in.
	Order Order
	// After is the cursor from the previous page.
	After string
	// Limit bounds the page.
	Limit int
}

// List returns a page of intents and the cursor for the next one. An empty
// cursor means the page is the last.
func (s *Store) List(ctx context.Context, page Page) ([]intent.Intent, string, error) {
	if page.Limit < 1 || page.Limit > MaxPage {
		return nil, "", fmt.Errorf("field limit: page size must be between 1 and %d, got %d", MaxPage, page.Limit)
	}
	if page.Order == "" {
		page.Order = ByPriority
	}
	if !page.Order.Valid() {
		return nil, "", fmt.Errorf("field order: want priority or updated, got %q", page.Order)
	}
	query, values, err := page.query()
	if err != nil {
		return nil, "", err
	}
	var found []intent.Intent
	var lastPosition int64
	err = s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, values...)
		if err != nil {
			return fmt.Errorf("reading the intents: %w", err)
		}
		defer rows.Close()
		found, lastPosition = nil, 0
		for rows.Next() {
			one, position, err := scan(rows)
			if err != nil {
				return err
			}
			found = append(found, one)
			lastPosition = position
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(found) == page.Limit {
		next = cursorOf(found[len(found)-1], lastPosition, page.Order)
	}
	return found, next, nil
}

// Count returns how many intents match a page's filters, which is the total a
// paginated screen shows beside its page.
func (s *Store) Count(ctx context.Context, page Page) (int, error) {
	where, values := page.conditions()
	query := "SELECT COUNT(*) FROM intents"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	total := 0
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query, values...).Scan(&total)
	})
	return total, err
}

// conditions builds the filters shared by List and Count.
func (p Page) conditions() ([]string, []any) {
	var where []string
	var values []any
	if len(p.States) > 0 {
		where = append(where, "state IN ("+db.Placeholders(len(p.States))+")")
		for _, state := range p.States {
			values = append(values, state)
		}
	}
	if p.Search != "" {
		// The interface searches every field it displays; the same words must
		// find the same intents once the server is doing the filtering.
		where = append(where, "(id LIKE ? ESCAPE '\\' OR title LIKE ? ESCAPE '\\' OR want LIKE ? ESCAPE '\\' OR short LIKE ? ESCAPE '\\')")
		like := "%" + escapeLike(p.Search) + "%"
		values = append(values, like, like, like, like)
	}
	if p.Closed != nil {
		where = append(where, "closed = ?")
		values = append(values, *p.Closed)
	}
	if p.Pending != nil {
		condition := "EXISTS (SELECT 1 FROM notifications n WHERE n.intent = intents.id AND n.kind IN (?, ?, ?) AND NOT EXISTS (SELECT 1 FROM notification_reading r WHERE r.notification = n.id AND r.account = ?))"
		if !*p.Pending {
			condition = "NOT " + condition
		}
		where = append(where, condition)
		values = append(values, calls.OnProofCreated, calls.OnIntentComment, calls.OnRunMergeRequestReady, p.Account)
	}
	return where, values
}

// query continues after the previous page’s final ordering values.
// Concurrent reordering can move an intent across the cursor.
func (p Page) query() (string, []any, error) {
	where, values := p.conditions()
	if p.After != "" {
		position, id, found := strings.Cut(p.After, db.CursorSeparator)
		if !found {
			return "", nil, db.ErrCursor
		}
		switch p.Order {
		case ByPriority:
			where = append(where, "(position, id) > (?, ?)")
		case ByUpdated:
			where = append(where, "(updated, id) < (?, ?)")
		}
		values = append(values, position, id)
	}
	query := selectIntent
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	switch p.Order {
	case ByPriority:
		query += " ORDER BY position, id"
	case ByUpdated:
		query += " ORDER BY updated DESC, id DESC"
	}
	return query + " LIMIT ?", append(values, p.Limit), nil
}

// cursorOf builds the position a page continues from. The identifier breaks
// ties, so two intents sharing a position still page in a stable order.
func cursorOf(last intent.Intent, position int64, order Order) string {
	if order == ByUpdated {
		return db.Moment(last.Updated) + db.CursorSeparator + last.ID
	}
	return strconv.FormatInt(position, 10) + db.CursorSeparator + last.ID
}

const intentColumns = "id, title, want, state, short, document, points, facts, written_by, published," +
	" created, updated, moved, position, closed"

const selectIntent = "SELECT " + intentColumns + " FROM intents"

// get reads one intent inside a transaction.
func get(ctx context.Context, tx *sql.Tx, id string) (intent.Intent, error) {
	row := tx.QueryRowContext(ctx,
		selectIntent+" WHERE id = ?", id)
	one, _, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return intent.Intent{}, fmt.Errorf("%w: %s", ErrNoIntent, id)
	}
	return one, err
}

// scan reads one intent row and the position it holds on the roadmap.
func scan(row interface{ Scan(...any) error }) (intent.Intent, int64, error) {
	var one intent.Intent
	var document, points, facts string
	var published sql.NullString
	var created, updated, moved string
	var position int64
	fields := []any{&one.ID, &one.Title, &one.Want, &one.State, &one.Short, &document, &points, &facts, &one.WrittenBy, &published, &created, &updated, &moved, &position, &one.Closed}
	if err := row.Scan(fields...); err != nil {
		return intent.Intent{}, 0, err
	}
	one.Position = position
	for _, decoding := range []struct {
		text string
		into any
	}{{document, &one.Document}, {points, &one.Points}, {facts, &one.Facts}} {
		if err := json.Unmarshal([]byte(decoding.text), decoding.into); err != nil {
			return intent.Intent{}, 0, fmt.Errorf("reading the intent %s: %w", one.ID, err)
		}
	}
	var err error
	if one.Created, err = db.ReadMoment(created); err != nil {
		return intent.Intent{}, 0, err
	}
	if one.Updated, err = db.ReadMoment(updated); err != nil {
		return intent.Intent{}, 0, err
	}
	if one.Moved, err = db.ReadMoment(moved); err != nil {
		return intent.Intent{}, 0, err
	}
	if published.Valid {
		at, err := db.ReadMoment(published.String)
		if err != nil {
			return intent.Intent{}, 0, err
		}
		one.Published = &at
	}
	return one, position, nil
}

// encodeDocument prepares the parts stored as documents.
func encodeDocument(one intent.Intent) (document, points, facts string, err error) {
	for _, encoding := range []struct {
		value any
		into  *string
		field string
	}{{one.Document, &document, "document"}, {one.Points, &points, "points"}, {one.Facts, &facts, "facts"}} {
		// HTML escaping would make stored text longer than the text validated.
		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(encoding.value); err != nil {
			return "", "", "", fmt.Errorf("encoding the intent's %s: %w", encoding.field, err)
		}
		stored := bytes.TrimSuffix(encoded.Bytes(), []byte("\n"))
		if len(stored) > intent.MaxDocumentBytes {
			return "", "", "", &validate.Errors{Fields: []validate.FieldError{{
				Field: encoding.field, Want: fmt.Sprintf("at most %d bytes once encoded", intent.MaxDocumentBytes), Got: fmt.Sprintf("%d bytes", len(stored)),
			}}}
		}
		*encoding.into = string(stored)
	}
	return document, points, facts, nil
}

// moment formats an optional timestamp for storage.
func moment(at *time.Time) any {
	if at == nil {
		return nil
	}
	return db.Moment(*at)
}

// writeError translates the constraints an intent write can meet.
func writeError(err error, state string) error {
	if err == nil {
		return nil
	}
	message := strings.ToUpper(err.Error())
	switch {
	case strings.Contains(message, "UNIQUE CONSTRAINT FAILED"):
		return ErrIntentExists
	case strings.Contains(message, "FOREIGN KEY CONSTRAINT"):
		return fmt.Errorf("%w: %s", ErrUnknownState, state)
	}
	return err
}

// escapeLike protects the wildcards of a LIKE pattern so a search for "50%"
// looks for that text rather than everything.
func escapeLike(text string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(text)
}
