package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/configuration"
	"code.kilantis.com/ordos-board/internal/db"
)

// SigningKeys stores encrypted outgoing credentials. The encryption key stays outside SQLite.
type SigningKeys struct {
	database *db.Database
	cipher   cipher.AEAD
}

// HasSigningKeys checks for encrypted data before creating an installation key.
func HasSigningKeys(ctx context.Context, database *db.Database) (bool, error) {
	var found bool
	err := database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM outgoing_keys)").Scan(&found)
	})
	return found, err
}

func NewSigningKeys(database *db.Database, key []byte) (*SigningKeys, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("encryption key must contain 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SigningKeys{database, aead}, nil
}

func (s *SigningKeys) Ensure(ctx context.Context, now time.Time) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM outgoing_keys WHERE active = 1").Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		_, err := s.generate(ctx, tx, "ordos-board", true, now)
		return err
	})
}

// Prepare leaves the active key unchanged until the public key has been registered remotely.
func (s *SigningKeys) Prepare(ctx context.Context, account string, now time.Time) (configuration.Signing, error) {
	var out configuration.Signing
	err := s.database.Write(ctx, func(tx *sql.Tx) error { var err error; out, err = s.generate(ctx, tx, account, false, now); return err })
	return out, err
}

// Rotate generates a new outgoing key and activates it immediately, in one
// transaction: the previous active key starts its retention window at the
// same moment the new one takes over.
func (s *SigningKeys) Rotate(ctx context.Context, account string, now time.Time) (configuration.Signing, error) {
	var out configuration.Signing
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		next, err := s.generate(ctx, tx, account, false, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE outgoing_keys SET active = 0, retired = ? WHERE active = 1 AND id <> ?", db.Moment(now), next.KeyID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE outgoing_keys SET active = 1, retired = '' WHERE id = ?", next.KeyID); err != nil {
			return err
		}
		out = next
		return nil
	})
	return out, err
}

func (s *SigningKeys) generate(ctx context.Context, tx *sql.Tx, account string, active bool, now time.Time) (configuration.Signing, error) {
	id := db.NewID("key", now)
	credentials, public, err := access.GenerateServiceCredentials(account, id)
	if err != nil {
		return configuration.Signing{}, err
	}
	plain, err := json.Marshal(credentials)
	if err != nil {
		return configuration.Signing{}, err
	}
	nonce := make([]byte, s.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return configuration.Signing{}, err
	}
	sealed := s.cipher.Seal(nonce, nonce, plain, []byte(id))
	_, err = tx.ExecContext(ctx, "INSERT INTO outgoing_keys (id, account, public_key, ciphertext, active, created) VALUES (?, ?, ?, ?, ?, ?)", id, account, public, sealed, active, db.Moment(now))
	return configuration.Signing{Account: account, KeyID: id, PublicKey: public}, err
}

// Retain retired keys for the token lifetime plus clock skew.
const retention = 6 * time.Minute

// Activate switches the signing key and starts the old key's retention window.
func (s *SigningKeys) Activate(ctx context.Context, id string, now time.Time) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var found string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM outgoing_keys WHERE id = ?", id).Scan(&found); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE outgoing_keys SET active = 0, retired = ? WHERE active = 1 AND id <> ?", db.Moment(now), id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE outgoing_keys SET active = 1, retired = '' WHERE id = ?", id)
		return err
	})
}

func (s *SigningKeys) Credentials(ctx context.Context) (access.ServiceCredentials, error) {
	var id string
	var sealed []byte
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT id, ciphertext FROM outgoing_keys WHERE active = 1").Scan(&id, &sealed)
	})
	// Let the sender classify missing credentials separately from storage failures.
	if errors.Is(err, sql.ErrNoRows) {
		return access.ServiceCredentials{}, nil
	}
	if err != nil {
		return access.ServiceCredentials{}, err
	}
	n := s.cipher.NonceSize()
	if len(sealed) < n {
		return access.ServiceCredentials{}, errors.New("cannot decrypt outgoing credential")
	}
	plain, err := s.cipher.Open(nil, sealed[:n], sealed[n:], []byte(id))
	if err != nil {
		return access.ServiceCredentials{}, errors.New("cannot decrypt outgoing credential")
	}
	var out access.ServiceCredentials
	if err := json.Unmarshal(plain, &out); err != nil {
		return out, errors.New("invalid stored outgoing credential")
	}
	return out, nil
}

// Published returns the active key, replacements prepared since it, and keys
// retired less than retention ago.
func (s *SigningKeys) Published(ctx context.Context, now time.Time) ([]configuration.Signing, error) {
	var keys []configuration.Signing
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, account, public_key FROM outgoing_keys
                        WHERE active = 1
                           OR (retired = '' AND created >= (SELECT created FROM outgoing_keys WHERE active = 1))
                           OR retired > ?
                        ORDER BY active DESC, created DESC, id DESC`, db.Moment(now.Add(-retention)))
		if err != nil {
			return err
		}
		defer rows.Close()
		keys = nil
		for rows.Next() {
			var one configuration.Signing
			if err := rows.Scan(&one.KeyID, &one.Account, &one.PublicKey); err != nil {
				return err
			}
			keys = append(keys, one)
		}
		return rows.Err()
	})
	return keys, err
}

func (s *SigningKeys) Public(ctx context.Context) (configuration.Signing, error) {
	var out configuration.Signing
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, "SELECT id, account, public_key FROM outgoing_keys WHERE active = 1").Scan(&out.KeyID, &out.Account, &out.PublicKey)
	})
	return out, err
}
