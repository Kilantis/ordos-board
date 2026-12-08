// Package store persists conversations: comments, the topics some of them hang
// on, the files attached to them, and how far each person has read.
package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/discussion"
	"code.kilantis.com/ordos-board/internal/storage"
	"code.kilantis.com/ordos-board/internal/validate"
)

//go:embed schema
var files embed.FS

// Schema returns the migration name and files.
func Schema() (string, fs.FS, error) {
	schema, err := fs.Sub(files, "schema")
	if err != nil {
		return "", nil, fmt.Errorf("reading the discussion schema: %w", err)
	}
	return "discussion", schema, nil
}

// Errors callers distinguish with errors.Is.
var (
	ErrNoComment = errors.New("comment not found")
	ErrNoTopic   = errors.New("topic not found")
	ErrNoFile    = errors.New("file not found")
	ErrNoProof   = errors.New("the proof does not belong to this intent")

	// ErrTopicExists reports starting a topic under an identifier already taken.
	ErrTopicExists = errors.New("a topic with this identifier already exists")

	// ErrArchived reports writing to a topic that has been archived. Reopening
	// it is deliberate, which is the point of archiving one.
	ErrArchived = errors.New("this topic is archived; reopen it before adding a message")
)

// MaxPage bounds one page of comments, topics or files.
const MaxPage = 200

// A Store keeps conversations in a database, with attachments in an object
// store.
type Store struct {
	database *db.Database
	files    *storage.Files
}

// New uses a database whose discussion schema has been applied.
func New(database *db.Database, objects *storage.Files) *Store {
	return &Store{database: database, files: objects}
}

// Write stores a comment referencing previously uploaded files. Reusing an
// idempotency key returns the existing comment only for the same creation request.
func (s *Store) Write(ctx context.Context, comment discussion.Comment, attachments []string, idempotency string, now time.Time) (discussion.Comment, error) {
	if err := checkComment(comment, attachments); err != nil {
		return discussion.Comment{}, err
	}
	var id string
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = writeComment(ctx, tx, comment, attachments, idempotency, now)
		return err
	})
	if err != nil {
		return discussion.Comment{}, err
	}
	return s.Comment(ctx, id)
}

// checkComment validates what a comment carries before any write begins, so an
// invalid request does not hold the database writer.
func checkComment(comment discussion.Comment, attachments []string) error {
	if err := discussion.CheckText(comment.Text); err != nil {
		return err
	}
	if !comment.Thread.About.Valid() || comment.Thread.ID == "" {
		return fmt.Errorf("field thread: a comment hangs on an intent or a topic")
	}
	if len(attachments) > discussion.MaxFilesPerComment {
		return fmt.Errorf("field files: at most %d attachments, got %d",
			discussion.MaxFilesPerComment, len(attachments))
	}
	seen := make(map[string]bool, len(attachments))
	for _, file := range attachments {
		if seen[file] {
			return &validate.Errors{Fields: []validate.FieldError{{Field: "files", Want: "distinct file identifiers", Got: validate.Quote(file)}}}
		}
		seen[file] = true
	}
	if len(comment.Context) > discussion.MaxContextBytes {
		return &validate.Errors{Fields: []validate.FieldError{{Field: "proof", Want: fmt.Sprintf("at most %d bytes", discussion.MaxContextBytes), Got: validate.Quote(comment.Context)}}}
	}
	return nil
}

// writeComment stores a comment that checkComment accepted.
func writeComment(ctx context.Context, tx *sql.Tx, comment discussion.Comment, attachments []string, idempotency string, now time.Time) (string, error) {
	request, _ := json.Marshal(struct {
		Thread                    discussion.Thread
		Account                   string
		Kind                      string
		Text, Context, Step, Note string
		Files                     []string
	}{comment.Thread, comment.Author.Account, string(comment.Author.Kind), comment.Text, comment.Context, comment.Step, comment.Note, append([]string{}, attachments...)})
	fingerprint := sha256.Sum256(request)
	comment.ID, comment.At = db.NewID("c", now), now.UTC()
	if idempotency != "" {
		var id string
		var saved []byte
		err := tx.QueryRowContext(ctx, "SELECT id, request_hash FROM comments WHERE idempotency = ?", idempotency).Scan(&id, &saved)
		if err == nil {
			if !bytes.Equal(saved, fingerprint[:]) {
				return "", db.ErrIdempotency
			}
			comment.ID = id
			return comment.ID, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	if comment.Context != "" {
		var matches bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM proofs WHERE id = ? AND intent = ?)", comment.Context, comment.Thread.ID).Scan(&matches); err != nil {
			return "", err
		}
		if comment.Thread.About != discussion.OfIntent || !matches {
			return "", ErrNoProof
		}
	}
	if comment.Thread.About == discussion.OfTopic {
		archived, err := topicArchived(ctx, tx, comment.Thread.ID)
		if err != nil {
			return "", err
		}
		if archived {
			return "", ErrArchived
		}
	}
	_, err := tx.ExecContext(ctx,
		"INSERT INTO comments (id, thread_about, thread_id, author, author_name, author_kind, text,"+
			" context, step, note, at, idempotency, request_hash) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		comment.ID, string(comment.Thread.About), comment.Thread.ID, comment.Author.Account,
		comment.Author.Name, string(comment.Author.Kind), comment.Text, comment.Context,
		comment.Step, comment.Note, db.Moment(comment.At), nullable(idempotency), fingerprint[:])
	if err != nil {
		return "", fmt.Errorf("writing the comment: %w", err)
	}
	for position, file := range attachments {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO comment_files (comment, file, position) VALUES (?, ?, ?)", comment.ID, file, position)
		if err != nil {
			if strings.Contains(strings.ToUpper(err.Error()), "FOREIGN KEY CONSTRAINT") {
				return "", fmt.Errorf("%w: %s", ErrNoFile, file)
			}
			return "", err
		}
	}
	if comment.Thread.About == discussion.OfTopic {
		_, err := tx.ExecContext(ctx, "UPDATE topics SET updated = ? WHERE id = ?",
			db.Moment(comment.At), comment.Thread.ID)
		if err != nil {
			return "", err
		}
	}
	return comment.ID, nil
}

// Edit replaces a comment's text and records when. It does not move the comment
// in the conversation: a message stays where it was said.
func (s *Store) Edit(ctx context.Context, id, text string, now time.Time) (discussion.Comment, error) {
	if err := discussion.CheckText(text); err != nil {
		return discussion.Comment{}, err
	}
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			"UPDATE comments SET text = ?, edited = ? WHERE id = ?", text, db.Moment(now), id)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: %s", ErrNoComment, id)
		}
		return nil
	})
	if err != nil {
		return discussion.Comment{}, err
	}
	return s.Comment(ctx, id)
}

// Delete removes one comment and the attachments' references to it. The files
// themselves stay: somebody uploaded them, and another comment may name them.
func (s *Store) Delete(ctx context.Context, id string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM comments WHERE id = ?", id)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return fmt.Errorf("%w: %s", ErrNoComment, id)
		}
		return nil
	})
}

// Comment returns one comment with its attachments.
func (s *Store) Comment(ctx context.Context, id string) (discussion.Comment, error) {
	var comment discussion.Comment
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, selectComment+" WHERE c.id = ?", id)
		var err error
		comment, err = scanComment(row)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrNoComment, id)
		}
		if err != nil {
			return err
		}
		comment.Files, err = attachmentsOf(ctx, tx, id)
		return err
	})
	if err != nil {
		return discussion.Comment{}, err
	}
	return comment, nil
}

// A ConversationQuery selects and orders a page of a thread's comments.
type ConversationQuery struct {
	// Search matches the comment text.
	Search string
	// Direction is asc (oldest first, the default) or desc (newest first).
	Direction string
	After     string
	Limit     int
}

// Conversation returns a page of comments, oldest first by default.
func (s *Store) Conversation(ctx context.Context, thread discussion.Thread, q ConversationQuery) ([]discussion.Comment, string, error) {
	if q.Limit < 1 || q.Limit > MaxPage {
		return nil, "", fmt.Errorf("field limit: page size must be between 1 and %d, got %d", MaxPage, q.Limit)
	}
	if q.Direction == "" {
		q.Direction = "asc"
	}
	if q.Direction != "asc" && q.Direction != "desc" {
		return nil, "", fmt.Errorf("field direction: want asc or desc, got %q", q.Direction)
	}
	where := []string{"c.thread_about = ?", "c.thread_id = ?"}
	values := []any{string(thread.About), thread.ID}
	if q.Search != "" {
		where = append(where, "c.text LIKE ? ESCAPE '\\'")
		values = append(values, "%"+escapeLike(q.Search)+"%")
	}
	compare, order := ">", "ASC"
	if q.Direction == "desc" {
		compare, order = "<", "DESC"
	}
	if q.After != "" {
		at, id, found := strings.Cut(q.After, db.CursorSeparator)
		if !found {
			return nil, "", db.ErrCursor
		}
		where = append(where, "(c.at, c.id) "+compare+" (?, ?)")
		values = append(values, at, id)
	}
	query := selectComment + " WHERE " + strings.Join(where, " AND ") + " ORDER BY c.at " + order + ", c.id " + order + " LIMIT ?"

	var comments []discussion.Comment
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, append(values, q.Limit)...)
		if err != nil {
			return fmt.Errorf("reading the conversation: %w", err)
		}
		defer rows.Close()
		comments = nil
		ids := []string{}
		for rows.Next() {
			comment, err := scanComment(rows)
			if err != nil {
				return err
			}
			comments = append(comments, comment)
			ids = append(ids, comment.ID)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		attached, err := attachmentsByComment(ctx, tx, ids)
		if err != nil {
			return err
		}
		for at := range comments {
			comments[at].Files = attached[comments[at].ID]
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(comments) == q.Limit {
		last := comments[len(comments)-1]
		next = db.Moment(last.At) + db.CursorSeparator + last.ID
	}
	return comments, next, nil
}

// escapeLike protects the wildcards of a LIKE pattern.
func escapeLike(text string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(text)
}

// Count returns how many comments a thread holds.
func (s *Store) Count(ctx context.Context, thread discussion.Thread) (int, error) {
	total := 0
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM comments WHERE thread_about = ? AND thread_id = ?",
			string(thread.About), thread.ID).Scan(&total)
	})
	return total, err
}

// CountsOf returns how many comments each of several intents' threads holds,
// which is what a roadmap shows without asking once per row.
func (s *Store) CountsOf(ctx context.Context, about discussion.ThreadKind, ids []string) (map[string]int, error) {
	counts := map[string]int{}
	if len(ids) == 0 {
		return counts, nil
	}
	values := []any{string(about)}
	for _, id := range ids {
		values = append(values, id)
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT thread_id, COUNT(*) FROM comments WHERE thread_about = ? AND thread_id IN ("+
				db.Placeholders(len(ids))+") GROUP BY thread_id", values...)
		if err != nil {
			return fmt.Errorf("counting the comments: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var total int
			if err := rows.Scan(&id, &total); err != nil {
				return err
			}
			counts[id] = total
		}
		return rows.Err()
	})
	return counts, err
}

// DeleteThread removes a conversation and everything hanging on it. It is what
// deleting an intent or a topic calls; a comment does not outlive what it was
// about.
func (s *Store) DeleteThread(ctx context.Context, thread discussion.Thread) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM comments WHERE thread_about = ? AND thread_id = ?",
			string(thread.About), thread.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM thread_reading WHERE thread_about = ? AND thread_id = ?",
			string(thread.About), thread.ID)
		return err
	})
}

// selectComment reads a comment and the author recorded with it.
const selectComment = "SELECT c.id, c.thread_about, c.thread_id, c.author, c.author_name, c.author_kind," +
	" c.text, c.context, c.step, c.note, c.at, c.edited FROM comments c"

// scanComment reads one comment row.
func scanComment(row interface{ Scan(...any) error }) (discussion.Comment, error) {
	var comment discussion.Comment
	var about, kind, at string
	var edited sql.NullString
	if err := row.Scan(&comment.ID, &about, &comment.Thread.ID, &comment.Author.Account,
		&comment.Author.Name, &kind, &comment.Text, &comment.Context, &comment.Step,
		&comment.Note, &at, &edited); err != nil {
		return discussion.Comment{}, err
	}
	comment.Thread.About = discussion.ThreadKind(about)
	comment.Author.Kind = accessKind(kind)
	written, err := db.ReadMoment(at)
	if err != nil {
		return discussion.Comment{}, err
	}
	comment.At = written
	if edited.Valid {
		changed, err := db.ReadMoment(edited.String)
		if err != nil {
			return discussion.Comment{}, err
		}
		comment.Edited = &changed
	}
	return comment, nil
}

// accessKind reads a stored author kind, defaulting to a person: an unreadable
// value must not make a comment look like it came from automation.
func accessKind(stored string) access.Kind {
	if access.Kind(stored) == access.OfService {
		return access.OfService
	}
	return access.OfUser
}

// nullable stores an empty value as nothing, so a unique index does not treat
// two absent values as the same.
func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}
