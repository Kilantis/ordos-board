package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/discussion"
	"code.kilantis.com/ordos-board/internal/storage"
	"code.kilantis.com/ordos-board/internal/validate"
)

// File metadata references object keys allocated by the server.

// AddFile uploads content before committing its metadata. The caller must
// validate the declared size and enforce the upload limit.
func (s *Store) AddFile(ctx context.Context, name, mediaType, owner string, size int64, content io.Reader, now time.Time) (discussion.File, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > discussion.MaxFileNameBytes || strings.ContainsAny(name, "/\\") {
		return discussion.File{}, &validate.Errors{Fields: []validate.FieldError{{
			Field: "name", Want: fmt.Sprintf("a file name of 1 to %d bytes without a path", discussion.MaxFileNameBytes), Got: validate.Quote(name),
		}}}
	}
	if size < 0 {
		return discussion.File{}, fmt.Errorf("field size: want the size of the file, got %d", size)
	}
	file := discussion.File{
		ID: db.NewID("f", now), Name: name, Size: size, Type: mediaType, Owner: owner, Created: now.UTC(),
	}
	key := fileKey(file.ID)
	if err := s.files.Write(ctx, key, content, size); err != nil {
		return discussion.File{}, fmt.Errorf("storing the file: %w", err)
	}
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO files (id, name, size, media_type, object_key, owner, created) VALUES (?, ?, ?, ?, ?, ?, ?)",
			file.ID, file.Name, file.Size, file.Type, key, file.Owner, db.Moment(file.Created))
		return err
	})
	if err != nil {
		if removal := s.files.Delete(ctx, key); removal != nil && !errors.Is(removal, storage.ErrNotFound) {
			return discussion.File{}, errors.Join(err, fmt.Errorf("removing the unreferenced file %s: %w", key, removal))
		}
		return discussion.File{}, err
	}
	return file, nil
}

// File returns one file's metadata.
func (s *Store) File(ctx context.Context, id string) (discussion.File, error) {
	var file discussion.File
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT id, name, size, media_type, owner, created FROM files WHERE id = ?", id)
		var err error
		file, err = scanFile(row)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s", ErrNoFile, id)
		}
		return err
	})
	return file, err
}

// OpenFile returns a file's metadata and its content. The caller closes the
// reader, and authorizes the download before calling: opening the object is
// what serving it is.
func (s *Store) OpenFile(ctx context.Context, id string) (discussion.File, io.ReadCloser, error) {
	file, err := s.File(ctx, id)
	if err != nil {
		return discussion.File{}, nil, err
	}
	content, _, err := s.files.Read(ctx, fileKey(id))
	if err != nil {
		return discussion.File{}, nil, fmt.Errorf("reading the file %s: %w", id, err)
	}
	return file, content, nil
}

// ListFiles returns a page of files, most recent first.
func (s *Store) ListFiles(ctx context.Context, after string, limit int) ([]discussion.File, string, error) {
	if limit < 1 || limit > MaxPage {
		return nil, "", fmt.Errorf("field limit: page size must be between 1 and %d, got %d", MaxPage, limit)
	}
	var where []string
	var values []any
	if after != "" {
		created, id, found := strings.Cut(after, db.CursorSeparator)
		if !found {
			return nil, "", db.ErrCursor
		}
		where = append(where, "(created, id) < (?, ?)")
		values = append(values, created, id)
	}
	query := "SELECT id, name, size, media_type, owner, created FROM files"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY created DESC, id DESC LIMIT ?"

	var found []discussion.File
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, query, append(values, limit)...)
		if err != nil {
			return fmt.Errorf("reading the files: %w", err)
		}
		defer rows.Close()
		found = nil
		for rows.Next() {
			file, err := scanFile(rows)
			if err != nil {
				return err
			}
			found = append(found, file)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(found) == limit {
		last := found[len(found)-1]
		next = db.Moment(last.Created) + db.CursorSeparator + last.ID
	}
	return found, next, nil
}

// DeleteFile removes a file and its content. Comments referencing it lose the
// attachment, which is what deleting a file means.
func (s *Store) DeleteFile(ctx context.Context, id string) error {
	var key string
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, "SELECT object_key FROM files WHERE id = ?", id).Scan(&key); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: %s", ErrNoFile, id)
			}
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM files WHERE id = ?", id)
		return err
	})
	if err != nil {
		return err
	}
	if err := s.files.Delete(ctx, key); err != nil && !errors.Is(err, storage.ErrNotFound) {
		return fmt.Errorf("removing the content of the file %s: %w", id, err)
	}
	return nil
}

// attachmentsOf reads the attachments of one comment, in the order they were
// attached.
func attachmentsOf(ctx context.Context, tx *sql.Tx, commentID string) ([]discussion.File, error) {
	byComment, err := attachmentsByComment(ctx, tx, []string{commentID})
	if err != nil {
		return nil, err
	}
	return byComment[commentID], nil
}

// attachmentsByComment reads the attachments of several comments at once.
func attachmentsByComment(ctx context.Context, tx *sql.Tx, comments []string) (map[string][]discussion.File, error) {
	attached := map[string][]discussion.File{}
	if len(comments) == 0 {
		return attached, nil
	}
	values := make([]any, 0, len(comments))
	for _, id := range comments {
		values = append(values, id)
	}
	rows, err := tx.QueryContext(ctx,
		"SELECT a.comment, f.id, f.name, f.size, f.media_type, f.owner, f.created"+
			" FROM comment_files a JOIN files f ON f.id = a.file"+
			" WHERE a.comment IN ("+db.Placeholders(len(comments))+") ORDER BY a.comment, a.position", values...)
	if err != nil {
		return nil, fmt.Errorf("reading the attachments: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var comment string
		var file discussion.File
		var created string
		if err := rows.Scan(&comment, &file.ID, &file.Name, &file.Size, &file.Type, &file.Owner, &created); err != nil {
			return nil, err
		}
		at, err := db.ReadMoment(created)
		if err != nil {
			return nil, err
		}
		file.Created = at
		attached[comment] = append(attached[comment], file)
	}
	return attached, rows.Err()
}

// scanFile reads one file row.
func scanFile(row interface{ Scan(...any) error }) (discussion.File, error) {
	var file discussion.File
	var created string
	if err := row.Scan(&file.ID, &file.Name, &file.Size, &file.Type, &file.Owner, &created); err != nil {
		return discussion.File{}, err
	}
	at, err := db.ReadMoment(created)
	if err != nil {
		return discussion.File{}, err
	}
	file.Created = at
	return file, nil
}

// fileKey is where a file's content is stored. The address is the board's own:
// a caller's filename is shown on screen and never becomes a path.
func fileKey(id string) string { return "files/" + id }
