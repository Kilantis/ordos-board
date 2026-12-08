//go:build integration

package store

import (
	"database/sql"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
	"golang.org/x/crypto/bcrypt"
)

func TestPasswordCostIsPerStoreAndDefaultsToProductionCost(t *testing.T) {
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	name, schema, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(t.Context(), name, schema); err != nil {
		t.Fatal(err)
	}
	fast, err := NewWithPasswordCost(database, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		id    string
		store *Store
		cost  int
	}{
		{"fast", fast, bcrypt.MinCost}, {"normal", New(database), bcrypt.DefaultCost},
	} {
		identity := access.Identity{ID: one.id, Kind: access.OfUser, Roles: []access.Role{access.RoleReader}, Enabled: true}
		if err := one.store.CreateIdentity(t.Context(), identity, "a long enough password", time.Now()); err != nil {
			t.Fatal(err)
		}
		var hash []byte
		if err := database.Read(t.Context(), func(tx *sql.Tx) error {
			return tx.QueryRowContext(t.Context(), "SELECT password FROM identities WHERE id = ?", one.id).Scan(&hash)
		}); err != nil {
			t.Fatal(err)
		}
		if cost, err := bcrypt.Cost(hash); err != nil || cost != one.cost {
			t.Fatalf("%s password cost: %d %v", one.id, cost, err)
		}
		if cost, err := bcrypt.Cost(one.store.absentHash); err != nil || cost != one.cost {
			t.Fatalf("%s absent account cost: %d %v", one.id, cost, err)
		}
	}
}
