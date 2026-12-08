package disk

import (
	"context"
	"strings"

	"go.etcd.io/bbolt"
)

func (s *Store) KeysPage(ctx context.Context, prefix, after string, limit int) ([]string, error) {
	keys := []string{}
	err := s.keys.View(func(tx *bbolt.Tx) error {
		cursor := tx.Bucket(keysBucket).Cursor()
		if after == "" {
			if key, _ := cursor.Seek([]byte(prefix)); string(key) == prefix {
				keys = append(keys, prefix)
			}
		}
		start := prefix + "/"
		if after > start {
			start = after
		}
		for key, _ := cursor.Seek([]byte(start)); key != nil && strings.HasPrefix(string(key), prefix+"/"); key, _ = cursor.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(keys) == limit {
				break
			}
			if string(key) > after {
				keys = append(keys, string(key))
			}
		}
		return nil
	})
	if err != nil {
		return nil, sanitizedError{message: "cannot read key index", cause: err}
	}
	return keys, nil
}
