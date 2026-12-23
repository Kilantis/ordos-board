package store

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

// Login verifies a person's password and opens a session. An unknown account
// and a wrong password are the same failure, checked at the same cost, so the
// answer does not say which accounts exist.
func (s *Store) Login(ctx context.Context, id, password string, now time.Time) (access.Login, error) {
	if err := s.logins.admit(now); err != nil {
		return access.Login{}, err
	}
	defer s.logins.done()

	var hash []byte
	var enabled bool
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx,
			"SELECT password, enabled FROM identities WHERE id = ? AND kind = 'user'", id).Scan(&hash, &enabled)
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Apply bcrypt’s normal cost even when the account does not exist.
		hash, enabled = s.absentHash, true
	case err != nil:
		return access.Login{}, err
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || !enabled {
		return access.Login{}, access.ErrCredentials
	}

	return s.openBrowserSession(ctx, id, hash, now)
}

// LoginOIDC uses the local account selected by a verified issuer and subject.
func (s *Store) LoginOIDC(ctx context.Context, id string, now time.Time) (access.Login, error) {
	return s.openBrowserSession(ctx, id, nil, now)
}

func (s *Store) openBrowserSession(ctx context.Context, id string, verifiedHash []byte, now time.Time) (access.Login, error) {
	login := newLogin(id, true, now, SessionLifetime)
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		// The account may have been disabled or its password changed between
		// the check and this transaction; the credential must reflect what is
		// stored now.
		var current []byte
		var stillEnabled bool
		err := tx.QueryRowContext(ctx,
			"SELECT password, enabled FROM identities WHERE id = ? AND kind = 'user'", id).Scan(&current, &stillEnabled)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrCredentials
		}
		if err != nil {
			return err
		}
		if !stillEnabled || (verifiedHash != nil && subtle.ConstantTimeCompare(verifiedHash, current) != 1) {
			return access.ErrCredentials
		}
		return saveLogin(ctx, tx, login, "")
	})
	if err != nil {
		return access.Login{}, err
	}
	return login, nil
}

// absentAccountHash applies bcrypt’s normal cost to unknown-account attempts.
var absentAccountHash = []byte("$2a$10$7EqJtq98hPqEX7fNZaFWoO5R7S4aDKCnZ9ROOSYXQQphGlvfFxh0i")

// Exchange verifies a service assertion and issues an access token.
// Assertions are single-use; revoking the signing key also revokes its tokens.
func (s *Store) Exchange(ctx context.Context, assertion, audience string, now time.Time) (access.Login, error) {
	claims, keyID, err := access.ReadServiceAssertion(assertion)
	if err != nil {
		return access.Login{}, err
	}
	var stored []byte
	var enabled bool
	err = s.database.Read(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx,
			"SELECT k.public_key, i.enabled FROM service_keys k"+
				" JOIN identities i ON i.id = k.account_id AND i.kind = 'service'"+
				" WHERE k.account_id = ? AND k.key_id = ?", claims.Subject, keyID).Scan(&stored, &enabled)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return access.Login{}, access.ErrCredentials
	}
	if err != nil {
		return access.Login{}, err
	}
	if !enabled {
		return access.Login{}, access.ErrDisabled
	}
	verified, err := access.VerifyServiceAssertion(assertion, audience, ed25519.PublicKey(stored), now)
	if err != nil {
		return access.Login{}, err
	}

	login := newLogin(verified.Subject, false, now, TokenLifetime)
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		// Rotation, revocation or disabling between the check above and this
		// transaction invalidates the assertion.
		var current []byte
		var stillEnabled bool
		err := tx.QueryRowContext(ctx,
			"SELECT k.public_key, i.enabled FROM service_keys k"+
				" JOIN identities i ON i.id = k.account_id"+
				" WHERE k.account_id = ? AND k.key_id = ?", verified.Subject, keyID).Scan(&current, &stillEnabled)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrCredentials
		}
		if err != nil {
			return err
		}
		if !stillEnabled {
			return access.ErrDisabled
		}
		if !bytes.Equal(current, stored) {
			return access.ErrCredentials
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM assertions WHERE expires <= ?", db.Moment(now)); err != nil {
			return err
		}
		// The primary key refuses a second admission of the same assertion, so
		// two concurrent replays cannot both succeed.
		result, err := tx.ExecContext(ctx,
			"INSERT INTO assertions (account_id, assertion_id, expires) VALUES (?, ?, ?) ON CONFLICT DO NOTHING",
			verified.Subject, verified.ID, db.Moment(time.Unix(verified.ExpiresAt, 0)))
		if err != nil {
			return err
		}
		admitted, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if admitted != 1 {
			return access.ErrCredentials
		}
		return saveLogin(ctx, tx, login, keyID)
	})
	if err != nil {
		return access.Login{}, err
	}
	return login, nil
}

// AuthenticateSession identifies a person from a session cookie. Roles are read
// now rather than remembered from sign-in, so a demotion or a disabled account
// takes effect on the next request. A mutation must also present the CSRF token
// issued with the session.
func (s *Store) AuthenticateSession(ctx context.Context, token, csrf string, mutation bool, now time.Time) (access.Caller, error) {
	return s.authenticate(ctx, token, now, func(kind access.Kind, csrfHash []byte) error {
		if kind != access.OfUser || len(csrfHash) == 0 {
			return access.ErrCredentials
		}
		if mutation && (csrf == "" || subtle.ConstantTimeCompare(csrfHash, digest(csrf)) != 1) {
			return access.ErrCredentials
		}
		return nil
	})
}

// AuthenticateToken identifies a service account from its access token. The
// token is refused once its account, its key or the token itself is gone.
func (s *Store) AuthenticateToken(ctx context.Context, token string, now time.Time) (access.Caller, error) {
	return s.authenticate(ctx, token, now, func(kind access.Kind, csrfHash []byte) error {
		if kind != access.OfService || len(csrfHash) != 0 {
			return access.ErrCredentials
		}
		return nil
	})
}

// authenticate resolves a credential to its caller and applies the check that
// belongs to the credential's kind.
func (s *Store) authenticate(ctx context.Context, token string, now time.Time, check func(access.Kind, []byte) error) (access.Caller, error) {
	if token == "" {
		return access.Caller{}, access.ErrCredentials
	}
	var caller access.Caller
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var kind, rolesJSON, expires string
		var csrfHash []byte
		var enabled bool
		err := tx.QueryRowContext(ctx,
			"SELECT i.id, i.kind, i.roles, i.name, i.enabled, s.id, s.csrf_hash, s.expires FROM sessions s"+
				" JOIN identities i ON i.id = s.account_id"+
				// A token issued through a key stops working when that key is
				// revoked, which the join expresses rather than a later check.
				" LEFT JOIN service_keys k ON k.account_id = s.account_id AND k.key_id = s.key_id"+
				" WHERE s.token_hash = ? AND s.expires > ? AND (s.key_id IS NULL OR k.key_id IS NOT NULL)",
			digest(token), db.Moment(now)).
			Scan(&caller.ID, &kind, &rolesJSON, &caller.Name, &enabled, &caller.Session, &csrfHash, &expires)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrCredentials
		}
		if err != nil {
			return err
		}
		if !enabled {
			return access.ErrDisabled
		}
		if err := check(access.Kind(kind), csrfHash); err != nil {
			return err
		}
		if caller.Expires, err = db.ReadMoment(expires); err != nil {
			return err
		}
		roles, err := decodeRoles(rolesJSON)
		if err != nil {
			return err
		}
		// Permissions are resolved fresh on every authenticated request, from
		// this same transaction, never cached: a role edit, a grant delete or
		// a custom role change is visible on the caller's very next request.
		permissions, err := resolvePermissionsTx(ctx, tx, roles)
		if err != nil {
			return err
		}
		caller.Kind, caller.Roles, caller.Permissions = access.Kind(kind), roles, permissions
		caller.AuthMethod = access.ByAccessToken
		if caller.Kind == access.OfUser {
			caller.AuthMethod = access.BySession
			caller.CSRF = access.SessionCSRF(token)
		}
		if caller.Name == "" {
			caller.Name = caller.ID
		}
		return nil
	})
	if err != nil {
		return access.Caller{}, err
	}
	return caller, nil
}

// RenewSession replaces a person's session with a new one, so a working session
// can be extended without the password being presented again. The old
// credential stops working in the same transaction.
func (s *Store) RenewSession(ctx context.Context, sessionID, account string, now time.Time) (access.Login, error) {
	login := newLogin(account, true, now, SessionLifetime)
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			"DELETE FROM sessions WHERE id = ? AND account_id = ? AND csrf_hash IS NOT NULL AND expires > ?",
			sessionID, account, db.Moment(now))
		if err := requireRow(result, err); err != nil {
			if errors.Is(err, access.ErrNoIdentity) {
				return access.ErrCredentials
			}
			return err
		}
		return saveLogin(ctx, tx, login, "")
	})
	if err != nil {
		return access.Login{}, err
	}
	return login, nil
}

// RevokeSession deletes one browser session. An account restricts the deletion to
// that account's own credentials; an empty account is an administrator
// revoking somebody else's.
func (s *Store) RevokeSession(ctx context.Context, id, account string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		query, values := "DELETE FROM sessions WHERE id = ? AND csrf_hash IS NOT NULL", []any{id}
		if account != "" {
			query += " AND account_id = ?"
			values = append(values, account)
		}
		result, err := tx.ExecContext(ctx, query, values...)
		return requireRow(result, err)
	})
}

// ListSessions returns an account's unexpired browser sessions.
func (s *Store) ListSessions(ctx context.Context, account, after string, limit int, now time.Time) ([]access.Session, error) {
	if err := checkLimit(limit); err != nil {
		return nil, err
	}
	sessions := []access.Session{}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT id, account_id, created, expires FROM sessions"+
				" WHERE account_id = ? AND csrf_hash IS NOT NULL AND id > ? AND expires > ? ORDER BY id LIMIT ?",
			account, after, db.Moment(now), limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		sessions = sessions[:0]
		for rows.Next() {
			var session access.Session
			var created, expires string
			if err := rows.Scan(&session.ID, &session.Account, &created, &expires); err != nil {
				return err
			}
			if session.Created, err = db.ReadMoment(created); err != nil {
				return err
			}
			if session.Expires, err = db.ReadMoment(expires); err != nil {
				return err
			}
			sessions = append(sessions, session)
		}
		return rows.Err()
	})
	return sessions, err
}

// newLogin creates a credential and, for a browser, the CSRF token derived
// from it.
func newLogin(account string, browser bool, now time.Time, lifetime time.Duration) access.Login {
	token := secret()
	login := access.Login{
		Session: access.Session{ID: secret(), Account: account, Created: now.UTC(), Expires: now.Add(lifetime).UTC()},
		Token:   token,
	}
	if browser {
		login.CSRF = access.SessionCSRF(token)
	}
	return login
}

// saveLogin stores a credential's hashes, never the credential. Expired rows
// are removed here so an unused installation does not accumulate them.
func saveLogin(ctx context.Context, tx *sql.Tx, login access.Login, keyID string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires <= ?", db.Moment(login.Session.Created)); err != nil {
		return err
	}
	var csrf []byte
	if login.CSRF != "" {
		csrf = digest(login.CSRF)
	}
	var key any
	if keyID != "" {
		key = keyID
	}
	_, err := tx.ExecContext(ctx,
		"INSERT INTO sessions (id, account_id, key_id, token_hash, csrf_hash, created, expires) VALUES (?, ?, ?, ?, ?, ?, ?)",
		login.Session.ID, login.Session.Account, key, digest(login.Token), csrf,
		db.Moment(login.Session.Created), db.Moment(login.Session.Expires))
	if err != nil {
		return fmt.Errorf("saving the credential of %s: %w", login.Session.Account, err)
	}
	return nil
}

// revokeAccountSessions removes every credential an account holds.
func revokeAccountSessions(ctx context.Context, tx *sql.Tx, account string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE account_id = ?", account)
	return err
}
