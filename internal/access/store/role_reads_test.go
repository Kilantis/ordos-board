//go:build integration

package store_test

import (
	"database/sql"
	"testing"

	"code.kilantis.com/ordos-board/internal/access/store"
	"code.kilantis.com/ordos-board/internal/db"
)

func TestRoleReadsMigration(t *testing.T) {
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
	if err := database.Migrate(ctx, name, schemaBefore(t, schema, "0004")); err != nil {
		t.Fatal(err)
	}
	err = database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO auth_custom_roles(name,permissions,created,updated) VALUES
			('assigner','["iam.bindings.get","iam.bindings.update"]','',''),
			('designer','["iam.roles.update"]','',''),
			('pruner','["iam.roles.delete","iam.roles.list"]','',''),
			('reader','["intents.list"]','','')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, name, schema); err != nil {
		t.Fatal(err)
	}
	checkCustomRoles(t, database, map[string]string{
		"assigner": `["iam.bindings.get","iam.bindings.update","iam.roles.list"]`,
		"designer": `["iam.roles.update","iam.roles.list","iam.roles.get"]`,
		"pruner":   `["iam.roles.delete","iam.roles.list","iam.roles.get"]`,
		"reader":   `["intents.list"]`,
	})
}
