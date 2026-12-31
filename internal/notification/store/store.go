// Package store persists notifications and their per-account read markers.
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
	"unicode/utf8"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/notification"
)

//go:embed schema
var files embed.FS

// Schema returns the migration name and files. Notifications reference
// intents, so the intent schema is applied first.
func Schema() (string, fs.FS, error) {
	schema, err := fs.Sub(files, "schema")
	if err != nil {
		return "", nil, fmt.Errorf("reading the notification schema: %w", err)
	}
	return "notification", schema, nil
}

// ErrNoNotification reports a notification that does not exist.
var ErrNoNotification = errors.New("notification not found")

// MaxPage bounds one page of notifications.
const MaxPage = 200

// A Store keeps notifications in a database.
type Store struct{ database *db.Database }

// New uses a database whose notification schema has been applied.
func New(database *db.Database) *Store { return &Store{database: database} }

// Record persists one occurrence of an event kind, regardless of whether any
// webhook is configured to receive it.
func (s *Store) Record(ctx context.Context, kind, intent, summary string, now time.Time) (notification.Notification, error) {
	if len(summary) > notification.MaxSummaryBytes {
		end := notification.MaxSummaryBytes
		for end > 0 && !utf8.RuneStart(summary[end]) {
			end--
		}
		summary = summary[:end]
	}
	one := notification.Notification{
		ID: db.NewID("n", now), Kind: kind, Intent: intent, Summary: summary, At: now.UTC(),
	}
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO notifications (id, kind, intent, summary, at) VALUES (?, ?, ?, ?, ?)",
			one.ID, one.Kind, nullable(one.Intent), one.Summary, db.Moment(one.At))
		return err
	})
	if err != nil {
		return notification.Notification{}, fmt.Errorf("recording the notification: %w", err)
	}
	return one, nil
}

// ForIntent returns a page of one intent's notifications, most recent first.
func (s *Store) ForIntent(ctx context.Context, intent, after string, limit int) ([]notification.Notification, string, error) {
	return s.page(ctx, []string{"intent = ?"}, []any{intent}, after, limit)
}

// Query selects a page of the global feed.
type Query struct {
	// Kinds filters event kinds. For PerIntentTop, earlier kinds have higher priority.
	Kinds []string
	// Unread limits the page to notifications this account has not read.
	Unread bool
	// PerIntentTop collapses the page to one row per intent: that intent's
	// highest-ranked unread notification.
	PerIntentTop bool
	Account      string
	After        string
	Limit        int
}

// List answers the global feed, or, with PerIntentTop, one row per intent.
func (s *Store) List(ctx context.Context, q Query) ([]notification.Notification, string, error) {
	where := []string{}
	values := []any{}
	if len(q.Kinds) > 0 {
		where = append(where, "kind IN ("+db.Placeholders(len(q.Kinds))+")")
		for _, kind := range q.Kinds {
			values = append(values, kind)
		}
	}
	if q.Unread || q.PerIntentTop {
		where = append(where, "id NOT IN (SELECT notification FROM notification_reading WHERE account = ?)")
		values = append(values, q.Account)
	}
	if !q.PerIntentTop {
		return s.page(ctx, where, values, q.After, q.Limit)
	}
	return s.topPerIntent(ctx, where, values, q.Kinds, q.After, q.Limit)
}

// topPerIntent ranks all unread candidates before applying the page boundary.
func (s *Store) topPerIntent(ctx context.Context, where []string, values []any, kinds []string, after string, limit int) ([]notification.Notification, string, error) {
	rank := "0"
	var ranks []any
	if len(kinds) > 0 {
		rank = "CASE kind"
		for i, kind := range kinds {
			rank += " WHEN ? THEN ?"
			ranks = append(ranks, kind, i)
		}
		rank += fmt.Sprintf(" ELSE %d END", len(kinds))
	}
	where = append(where, "intent IS NOT NULL")
	query := "WITH ranked AS (" + selectNotification +
		", ROW_NUMBER() OVER (PARTITION BY intent ORDER BY " + rank +
		", at DESC, id DESC) AS position FROM notifications WHERE " + strings.Join(where, " AND ") + ") "
	return s.readPage(ctx, query+selectNotification+" FROM ranked", []string{"position = 1"}, append(ranks, values...), after, limit)
}

// page reads a plain, cursor-paginated feed newest first.
func (s *Store) page(ctx context.Context, where []string, values []any, after string, limit int) ([]notification.Notification, string, error) {
	return s.readPage(ctx, selectNotification+" FROM notifications", where, values, after, limit)
}

func (s *Store) readPage(ctx context.Context, query string, where []string, values []any, after string, limit int) ([]notification.Notification, string, error) {
	if limit < 1 || limit > MaxPage {
		return nil, "", fmt.Errorf("field limit: page size must be between 1 and %d, got %d", MaxPage, limit)
	}
	if after != "" {
		at, id, found := strings.Cut(after, db.CursorSeparator)
		if !found {
			return nil, "", db.ErrCursor
		}
		where = append(where, "(at, id) < (?, ?)")
		values = append(values, at, id)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY at DESC, id DESC LIMIT ?"

	var found []notification.Notification
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, append(values, limit+1)...)
		if err != nil {
			return fmt.Errorf("reading the notifications: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			one, err := scan(rows)
			if err != nil {
				return err
			}
			found = append(found, one)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(found) > limit {
		found = found[:limit]
		last := found[len(found)-1]
		next = db.Moment(last.At) + db.CursorSeparator + last.ID
	}
	return found, next, nil
}

// MarkRead acknowledges one notification.
func (s *Store) MarkRead(ctx context.Context, account, id string, now time.Time) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			"INSERT INTO notification_reading (account, notification, at) VALUES (?, ?, ?)"+
				" ON CONFLICT(account, notification) DO UPDATE SET at = excluded.at",
			account, id, db.Moment(now))
		if err != nil {
			if strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY CONSTRAINT") {
				return fmt.Errorf("%w: %s", ErrNoNotification, id)
			}
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: %s", ErrNoNotification, id)
		}
		return nil
	})
}

// MarkAllRead acknowledges everything up to now, across the whole project.
func (s *Store) MarkAllRead(ctx context.Context, account string, now time.Time) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO notification_reading (account, notification, at)"+
				" SELECT ?, id, ? FROM notifications WHERE at <= ?"+
				" AND id NOT IN (SELECT notification FROM notification_reading WHERE account = ?)",
			account, db.Moment(now), db.Moment(now), account)
		return err
	})
}

// MarkIntentRead acknowledges one intent's notifications, up to now.
func (s *Store) MarkIntentRead(ctx context.Context, account, intent string, now time.Time) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO notification_reading (account, notification, at)"+
				" SELECT ?, id, ? FROM notifications WHERE intent = ? AND at <= ?"+
				" AND id NOT IN (SELECT notification FROM notification_reading WHERE account = ?)",
			account, db.Moment(now), intent, db.Moment(now), account)
		return err
	})
}

// Unread reports whether each intent has unread notifications of the given kinds.
func (s *Store) Unread(ctx context.Context, account string, intents []string, kinds []string) (map[string]bool, error) {
	pending := map[string]bool{}
	if len(intents) == 0 {
		return pending, nil
	}
	var values []any
	where := []string{"intent IN (" + db.Placeholders(len(intents)) + ")"}
	for _, id := range intents {
		values = append(values, id)
	}
	if len(kinds) > 0 {
		where = append(where, "kind IN ("+db.Placeholders(len(kinds))+")")
		for _, kind := range kinds {
			values = append(values, kind)
		}
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT DISTINCT intent FROM notifications n WHERE "+strings.Join(where, " AND ")+
				" AND NOT EXISTS (SELECT 1 FROM notification_reading r WHERE r.account = ? AND r.notification = n.id)",
			append(values, account)...)
		if err != nil {
			return fmt.Errorf("reading the unread notifications: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			pending[id] = true
		}
		return rows.Err()
	})
	return pending, err
}

// UnreadCounts counts unread notifications of the given kinds per intent.
func (s *Store) UnreadCounts(ctx context.Context, account string, intents []string, kinds []string) (map[string]int, error) {
	counts := map[string]int{}
	if len(intents) == 0 {
		return counts, nil
	}
	var values []any
	where := []string{"intent IN (" + db.Placeholders(len(intents)) + ")"}
	for _, id := range intents {
		values = append(values, id)
	}
	if len(kinds) > 0 {
		where = append(where, "kind IN ("+db.Placeholders(len(kinds))+")")
		for _, kind := range kinds {
			values = append(values, kind)
		}
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT intent, COUNT(*) FROM notifications n WHERE "+strings.Join(where, " AND ")+
				" AND NOT EXISTS (SELECT 1 FROM notification_reading r WHERE r.account = ? AND r.notification = n.id)"+
				" GROUP BY intent", append(values, account)...)
		if err != nil {
			return fmt.Errorf("counting the unread notifications: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var count int
			if err := rows.Scan(&id, &count); err != nil {
				return err
			}
			counts[id] = count
		}
		return rows.Err()
	})
	return counts, err
}

const selectNotification = "SELECT id, kind, COALESCE(intent, '') AS intent, summary, at"

func scan(row interface{ Scan(...any) error }) (notification.Notification, error) {
	var one notification.Notification
	var at string
	if err := row.Scan(&one.ID, &one.Kind, &one.Intent, &one.Summary, &at); err != nil {
		return notification.Notification{}, err
	}
	written, err := db.ReadMoment(at)
	if err != nil {
		return notification.Notification{}, err
	}
	one.At = written
	return one, nil
}

// nullable maps an empty optional intent reference to SQL NULL.
func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}
