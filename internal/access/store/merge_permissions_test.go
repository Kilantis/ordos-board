//go:build integration

package store_test

import (
	"database/sql"
	"encoding/json"
	"io/fs"
	"testing"
	"testing/fstest"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/db"
)

func TestMergedPermissionsMigration(t *testing.T) {
	ctx := t.Context()
	database, err := db.Memory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	name, schema, err := store.Schema()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, name, schemaBefore(t, schema, "0003")); err != nil {
		t.Fatal(err)
	}
	err = database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO auth_custom_roles(name,permissions,created,updated) VALUES
			('commenter','["intents.comments.get","objects.metadata.get","objects.get","topics.comments.get","intents.comments.create"]','',''),
			('assigner','["iam.bindings.principals.get","iam.bindings.roles.update","iam.bindings.replaceAll","iam.bindings.roles.get"]','',''),
			('keys','["iam.serviceAccounts.keys.list","iam.serviceAccounts.keys.get","iam.serviceAccounts.keys.create"]','',''),
			('opener','["intents.open","intents.close"]','','')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, name, schemaBefore(t, schema, "0004")); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"commenter": `["intents.comments.list","objects.get","topics.comments.list","intents.comments.create"]`,
		"assigner":  `["iam.bindings.get","iam.bindings.update"]`,
		"keys":      `["iam.serviceAccounts.get","iam.serviceAccounts.keys.create"]`,
		"opener":    `["intents.open","intents.close"]`,
	}
	checkCustomRoles(t, database, want)
}

// schemaBefore returns the migrations whose names sort before first.
func schemaBefore(t *testing.T, schema fs.FS, first string) fstest.MapFS {
	t.Helper()
	previous := fstest.MapFS{}
	err := fs.WalkDir(schema, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Name() >= first {
			return err
		}
		data, err := fs.ReadFile(schema, path)
		if err != nil {
			return err
		}
		previous[path] = &fstest.MapFile{Data: data}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return previous
}

// checkCustomRoles compares every custom role's stored permissions with want
// and checks that each one is in the catalog.
func checkCustomRoles(t *testing.T, database *db.Database, want map[string]string) {
	t.Helper()
	ctx := t.Context()
	err := database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT name,permissions FROM auth_custom_roles ORDER BY name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		count := 0
		for rows.Next() {
			count++
			var role, permissions string
			if err := rows.Scan(&role, &permissions); err != nil {
				return err
			}
			if permissions != want[role] {
				t.Errorf("%s permissions = %s, want %s", role, permissions, want[role])
			}
			var parsed []access.Permission
			if err := json.Unmarshal([]byte(permissions), &parsed); err != nil {
				return err
			}
			for _, permission := range parsed {
				if !permission.Valid() {
					t.Errorf("%s keeps unknown permission %s", role, permission)
				}
			}
		}
		if count != len(want) {
			t.Errorf("found %d custom roles after migration, want %d", count, len(want))
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
}
