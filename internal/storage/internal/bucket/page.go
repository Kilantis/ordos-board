package bucket

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/minio/minio-go/v7"
)

func (s *Store) KeysPage(ctx context.Context, prefix, after string, limit int) ([]string, error) {
	keys := []string{}
	if after == "" {
		if _, err := s.client.StatObject(ctx, s.name, prefix, minio.StatObjectOptions{}); err == nil {
			keys = append(keys, prefix)
		} else if cause := sanitizeError(err); !errors.Is(cause, fs.ErrNotExist) {
			return nil, fmt.Errorf("listing prefix %s: %w", prefix, cause)
		}
	}
	if len(keys) == limit {
		return keys, nil
	}
	for object := range s.client.ListObjectsIter(ctx, s.name, minio.ListObjectsOptions{Prefix: prefix + "/", StartAfter: after, Recursive: true, MaxKeys: limit - len(keys)}) {
		if object.Err != nil {
			return nil, fmt.Errorf("listing prefix %s: %w", prefix, sanitizeError(object.Err))
		}
		keys = append(keys, object.Key)
		if len(keys) == limit {
			break
		}
	}
	return keys, nil
}
