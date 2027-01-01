package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"code.kilantis.com/ordos-board/internal/access"
)

// InitializeAdministrator creates the first account once, in the same transaction as its marker.
// The marker survives account deletion and prevents startup from restoring old credentials.
func (s *Store) InitializeAdministrator(ctx context.Context, id, password string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var done bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM identity_initialization)").Scan(&done); err != nil {
			return err
		}
		if done {
			return nil
		}
		var existing bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM identities)").Scan(&existing); err != nil {
			return err
		}
		if !existing {
			if err := access.CheckIdentityID(id); err != nil {
				return err
			}
			if len(password) < access.MinPasswordBytes || len(password) > access.MaxPasswordBytes {
				return fmt.Errorf("initial-password must contain %d to %d bytes", access.MinPasswordBytes, access.MaxPasswordBytes)
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx,
				"INSERT INTO identities (id,kind,roles,name,enabled,password,created) VALUES (?,'user','[\"admin\"]','',1,?,?)",
				id, hash, time.Now().UTC().Format(time.RFC3339Nano))
			if err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO identity_initialization VALUES (1)")
		return err
	})
}
