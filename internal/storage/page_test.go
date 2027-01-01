//go:build integration

package storage_test

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestListPageContinuesAfterDeletingLastKey(t *testing.T) {
	for _, backend := range stores(t) {
		t.Run(backend.name, func(t *testing.T) {
			files := backend.store.Files()
			for _, key := range []string{"assets", "assets/a", "assets/b", "assets/c", "assets-other/a"} {
				writeObject(t, files, key, "x")
			}
			first, next, err := files.ListPage(t.Context(), "assets", "", 2)
			if err != nil || !slices.Equal(first, []string{"assets", "assets/a"}) || next != "assets/a" {
				t.Fatalf("%v %q %v", first, next, err)
			}
			if err := files.Delete(t.Context(), next); err != nil {
				t.Fatal(err)
			}
			second, next, err := files.ListPage(t.Context(), "assets", next, 2)
			if err != nil || !slices.Equal(second, []string{"assets/b", "assets/c"}) || next != "assets/c" {
				t.Fatalf("%v %q %v", second, next, err)
			}
			last, next, err := files.ListPage(t.Context(), "assets", next, 2)
			if err != nil || len(last) != 0 || next != "" {
				t.Fatalf("%v %q %v", last, next, err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, _, err := files.ListPage(ctx, "assets", "", 2); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if _, _, err := files.ListPage(t.Context(), "assets", "assets-other/a", 2); err == nil {
				t.Fatal("accepted cursor outside prefix")
			}
		})
	}
}
