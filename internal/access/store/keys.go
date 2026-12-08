package store

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

// maxKeyIDBytes bounds a key identifier, which appears in the assertion header
// a caller signs.
const maxKeyIDBytes = 120

// AddKey registers a public key for a service account. An account may hold
// several keys so callers can be moved to a new one before the old is revoked.
// Registering an identifier that already exists is refused: replacing a key's
// material in place would silently change a credential.
func (s *Store) AddKey(ctx context.Context, account, keyID, publicPEM string, now time.Time) (access.ServiceKey, error) {
	if err := access.CheckIdentityID(keyID); err != nil {
		return access.ServiceKey{}, fmt.Errorf("key id: %w", err)
	}
	if len(keyID) > maxKeyIDBytes {
		return access.ServiceKey{}, fmt.Errorf("%w: key id must contain at most %d UTF-8 bytes",
			access.ErrInvalidIdentity, maxKeyIDBytes)
	}
	public, err := access.ParseServicePublicKey(publicPEM)
	if err != nil {
		return access.ServiceKey{}, err
	}
	key := access.ServiceKey{ID: keyID, PublicKey: publicPEM, Created: now.UTC()}
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		var kind string
		err := tx.QueryRowContext(ctx, "SELECT kind FROM identities WHERE id = ?", account).Scan(&kind)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrNoIdentity
		}
		if err != nil {
			return err
		}
		if access.Kind(kind) != access.OfService {
			return fmt.Errorf("%w: only a service account has public keys", access.ErrInvalidIdentity)
		}
		_, err = tx.ExecContext(ctx,
			"INSERT INTO service_keys (account_id, key_id, public_key, created) VALUES (?, ?, ?, ?)",
			account, keyID, []byte(public), db.Moment(now))
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: key %s already exists; issue a new key, then delete the old one", access.ErrIdentityExists, keyID)
		}
		return err
	})
	if err != nil {
		return access.ServiceKey{}, err
	}
	return key, nil
}

// GetKey returns one registered public key.
func (s *Store) GetKey(ctx context.Context, account, keyID string) (access.ServiceKey, error) {
	var key access.ServiceKey
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT key_id, public_key, created FROM service_keys WHERE account_id = ? AND key_id = ?", account, keyID)
		return scanKey(row, &key)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return access.ServiceKey{}, access.ErrNoIdentity
	}
	return key, err
}

// ListKeys returns a page of an account's public keys.
func (s *Store) ListKeys(ctx context.Context, account, after string, limit int) ([]access.ServiceKey, error) {
	if err := checkLimit(limit); err != nil {
		return nil, err
	}
	keys := []access.ServiceKey{}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT key_id, public_key, created FROM service_keys WHERE account_id = ? AND key_id > ? ORDER BY key_id LIMIT ?",
			account, after, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		keys = keys[:0]
		for rows.Next() {
			var key access.ServiceKey
			if err := scanKey(rows, &key); err != nil {
				return err
			}
			keys = append(keys, key)
		}
		return rows.Err()
	})
	return keys, err
}

// DeleteKey revokes a public key and the access tokens issued through it.
func (s *Store) DeleteKey(ctx context.Context, account, keyID string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM service_keys WHERE account_id = ? AND key_id = ?", account, keyID)
		if err := requireRow(result, err); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id = ? AND key_id = ?", account, keyID)
		return err
	})
}

// scanKey reads one key row and re-encodes its stored public key.
func scanKey(row interface{ Scan(...any) error }, into *access.ServiceKey) error {
	var public []byte
	var created string
	if err := row.Scan(&into.ID, &public, &created); err != nil {
		return err
	}
	encoded, err := access.EncodeServicePublicKey(ed25519.PublicKey(public))
	if err != nil {
		return err
	}
	at, err := db.ReadMoment(created)
	if err != nil {
		return err
	}
	into.PublicKey, into.Created = encoded, at
	return nil
}
