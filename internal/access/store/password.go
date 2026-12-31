package store

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

// ChangeOwnPassword verifies the current password, replaces it and revokes
// all sessions, including the requesting session.
func (s *Store) ChangeOwnPassword(ctx context.Context, id, current, next string, now time.Time) error {
	if err := access.CheckPassword(next); err != nil {
		return err
	}
	if err := s.logins.admit(now); err != nil {
		return err
	}
	defer s.logins.done()

	var stored []byte
	var enabled bool
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx,
			"SELECT password, enabled FROM identities WHERE id = ? AND kind = 'user'", id).Scan(&stored, &enabled)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrCredentials
	}
	if err != nil {
		return err
	}
	if !enabled || bcrypt.CompareHashAndPassword(stored, []byte(current)) != nil {
		return access.ErrCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(next), s.passwordCost)
	if err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var latest []byte
		if err := tx.QueryRowContext(ctx,
			"SELECT password FROM identities WHERE id = ? AND kind = 'user'", id).Scan(&latest); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return access.ErrCredentials
			}
			return err
		}
		if subtle.ConstantTimeCompare(stored, latest) != 1 {
			return access.ErrCredentials
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE identities SET password = ?, password_changed = ? WHERE id = ?", hash, db.Moment(now), id); err != nil {
			return err
		}
		return revokeAccountSessions(ctx, tx, id)
	})
}

// PasswordChanged reports when a person's password was last changed, and
// whether it ever was. The interface shows it beside the account.
func (s *Store) PasswordChanged(ctx context.Context, id string) (time.Time, bool, error) {
	var changed sql.NullString
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx,
			"SELECT password_changed FROM identities WHERE id = ? AND kind = 'user'", id).Scan(&changed)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, access.ErrNoIdentity
	}
	if err != nil || !changed.Valid {
		return time.Time{}, false, err
	}
	at, err := db.ReadMoment(changed.String)
	return at, err == nil, err
}

// RecoverAdministrator restores access to an installation from the server
// itself. Unlike a password reset it recreates a deleted account and restores
// its role, which is the path back when the last administrator is gone.
func (s *Store) RecoverAdministrator(ctx context.Context, id, password string, now time.Time) error {
	administrator := access.Identity{ID: id, Kind: access.OfUser, Roles: []access.Role{access.RoleAdmin}, Enabled: true}
	hash, err := s.checkIdentity(administrator, password, true)
	if err != nil {
		return err
	}
	roles, err := encodeRoles(administrator.Roles)
	if err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		// Keep the existing display name and creation time. Never convert a service account.
		result, err := tx.ExecContext(ctx, `INSERT INTO identities(id,kind,roles,password,created)
 VALUES (?,'user',?,?,?)
 ON CONFLICT(id) DO UPDATE SET enabled=1, roles=excluded.roles,
 password=excluded.password, password_changed=excluded.created
 WHERE identities.kind='user'`, id, roles, hash, db.Moment(now))
		if err := requireRow(result, err); err != nil {
			if errors.Is(err, access.ErrNoIdentity) {
				return fmt.Errorf("%w: an account's kind cannot change", access.ErrInvalidIdentity)
			}
			return err
		}
		return revokeAccountSessions(ctx, tx, id)
	})
}

// HasAdministrator reports whether any enabled account can administer
// identities. Installation uses it to decide whether a first administrator is
// still needed.
func (s *Store) HasAdministrator(ctx context.Context) (bool, error) {
	var found bool
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var err error
		found, err = hasAdministratorTx(ctx, tx)
		return err
	})
	return found, err
}

func hasAdministratorTx(ctx context.Context, tx *sql.Tx) (bool, error) {
	rows, err := tx.QueryContext(ctx, "SELECT roles FROM identities WHERE kind='user' AND enabled=1")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var encoded string
		if err := rows.Scan(&encoded); err != nil {
			return false, err
		}
		roles, err := decodeRoles(encoded)
		if err != nil {
			return false, err
		}
		manages, err := canManageIdentitiesTx(ctx, tx, roles)
		if err != nil {
			return false, err
		}
		if manages {
			return true, nil
		}
	}
	return false, rows.Err()
}
