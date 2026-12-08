//go:build integration

package store_test

import (
	"database/sql"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent/store"
)

// A position is the intent's rank in the priority order, so moving an intent
// to its neighbour's position swaps them, also before anyone has reordered.
func TestMovingToANeighboursPositionSwapsThem(t *testing.T) {
	s := open(t)
	for rank, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		if one := create(t, s, written(id, "Intent "+id)); one.Position != int64(rank) {
			t.Fatalf("%s has position %d, want its rank %d", id, one.Position, rank)
		}
	}
	up, _, err := s.Move(t.Context(), "ORD-3", 1, time.Now())
	if err != nil {
		t.Fatalf("moving up: %v", err)
	}
	if !slices.Equal(up, []string{"ORD-1", "ORD-3", "ORD-2"}) {
		t.Fatalf("moving ORD-3 to ORD-2's position gave %v", up)
	}
	down, _, err := s.Move(t.Context(), "ORD-1", 1, time.Now())
	if err != nil {
		t.Fatalf("moving down: %v", err)
	}
	if !slices.Equal(down, []string{"ORD-3", "ORD-1", "ORD-2"}) {
		t.Fatalf("moving ORD-1 to ORD-3's position gave %v", down)
	}
}

func TestPositionsAreRenumberedFromZero(t *testing.T) {
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	name, files, err := configurationStore.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), name, files); err != nil {
		t.Fatal(err)
	}
	name, files, err = store.Schema()
	if err != nil {
		t.Fatal(err)
	}
	earlier := fstest.MapFS{}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "0004-") {
			continue
		}
		data, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		earlier[entry.Name()] = &fstest.MapFile{Data: data}
	}
	if err := database.Migrate(t.Context(), name, earlier); err != nil {
		t.Fatal(err)
	}
	s := store.New(database)
	for _, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		create(t, s, written(id, "Intent "+id))
	}
	// Positions counted from one, with a tie that the identifier breaks.
	if err := database.Write(t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), "UPDATE intents SET position = CASE id WHEN 'ORD-1' THEN 1 ELSE 2 END")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), name, files); err != nil {
		t.Fatal(err)
	}
	for rank, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		one, err := s.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if one.Position != int64(rank) {
			t.Errorf("%s has position %d after renumbering, want %d", id, one.Position, rank)
		}
	}
}
