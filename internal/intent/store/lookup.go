package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"code.kilantis.com/ordos-board/internal/intent"
)

// Folded returns the intents whose identifier, in lowercase with dots read as
// hyphens, is one of the given keys. Another system that normalizes
// identifiers that way, as ordos does for its elements, names intents with
// these keys. The result maps each key to the intents found under it.
func (s *Store) Folded(ctx context.Context, keys []string) (map[string][]intent.Intent, error) {
	found := map[string][]intent.Intent{}
	if len(keys) == 0 {
		return found, nil
	}
	values := make([]any, 0, len(keys))
	for _, key := range keys {
		values = append(values, key)
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			selectIntent+" WHERE lower(replace(id, '.', '-')) IN ("+
				strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",")+")", values...)
		if err != nil {
			return fmt.Errorf("reading the intents by folded identifier: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			one, _, err := scan(rows)
			if err != nil {
				return err
			}
			key := strings.ToLower(strings.ReplaceAll(one.ID, ".", "-"))
			found[key] = append(found[key], one)
		}
		return rows.Err()
	})
	return found, err
}
