// Package store persists accounts, keys and credentials. Account changes revoke
// credentials; transactions enforce single-use assertions and keep an administrator.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

//go:embed schema
var files embed.FS

// Schema returns the migration name and files for this repository. The name and
// the applied files are immutable; a change is a new migration.
func Schema() (string, fs.FS, error) {
	schema, err := fs.Sub(files, "schema")
	if err != nil {
		return "", nil, fmt.Errorf("reading the identity schema: %w", err)
	}
	return "access", schema, nil
}

// SessionLifetime is how long a person stays signed in without renewing.
const SessionLifetime = 12 * time.Hour

// TokenLifetime is the lifetime of a service account’s access token.
const TokenLifetime = 5 * time.Minute

// maxPage bounds one page of accounts, keys or sessions.
const maxPage = 200

// A Store keeps accounts and credentials in a database whose identity schema
// has already been migrated.
type Store struct {
	database     *db.Database
	logins       loginLimit
	passwordCost int
	absentHash   []byte
}

// New uses a database whose access schema has been applied.
func New(database *db.Database) *Store {
	return &Store{database: database, passwordCost: bcrypt.DefaultCost, absentHash: absentAccountHash}
}

// NewWithPasswordCost selects the bcrypt work factor for an isolated store.
// Tests use MinCost; the server uses New and bcrypt.DefaultCost.
func NewWithPasswordCost(database *db.Database, cost int) (*Store, error) {
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		return nil, fmt.Errorf("invalid bcrypt cost: %d", cost)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("absent-account-password"), cost)
	if err != nil {
		return nil, err
	}
	return &Store{database: database, passwordCost: cost, absentHash: hash}, nil
}

// CreateIdentity adds an account. A person needs a password; a service account
// must not have one, because it authenticates with a key it signs with.
func (s *Store) CreateIdentity(ctx context.Context, identity access.Identity, password string, now time.Time) error {
	hash, err := s.checkIdentity(identity, password, true)
	if err != nil {
		return err
	}
	roles, err := encodeRoles(identity.Roles)
	if err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		if err := validateRoles(ctx, tx, identity.Roles); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			"INSERT INTO identities (id, kind, name, enabled, password, created, roles) VALUES (?, ?, ?, ?, ?, ?, ?)",
			identity.ID, string(identity.Kind), identity.Name, identity.Enabled, hash, db.Moment(now), roles)
		if isUniqueViolation(err) {
			return access.ErrIdentityExists
		}
		return err
	})
}

// UpdateIdentity changes an account and revokes its credentials in one transaction.
// It rejects changes that would remove the last enabled administrator.
func (s *Store) UpdateIdentity(ctx context.Context, identity access.Identity, password string, now time.Time) error {
	hash, err := s.checkIdentity(identity, password, false)
	if err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var kind string
		err := tx.QueryRowContext(ctx, "SELECT kind FROM identities WHERE id = ?", identity.ID).Scan(&kind)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrNoIdentity
		}
		if err != nil {
			return err
		}
		if access.Kind(kind) != identity.Kind {
			return fmt.Errorf("%w: an account's kind cannot change", access.ErrInvalidIdentity)
		}
		if err := validateRoles(ctx, tx, identity.Roles); err != nil {
			return err
		}
		if identity.Kind == access.OfUser {
			manages, err := canManageIdentitiesTx(ctx, tx, identity.Roles)
			if err != nil {
				return err
			}
			if !(identity.Enabled && manages) {
				if err := keepAdministrator(ctx, tx, identity.ID); err != nil {
					return err
				}
			}
		}
		roles, err := encodeRoles(identity.Roles)
		if err != nil {
			return err
		}
		changed := db.Moment(now)
		if hash == nil {
			changed = ""
		}
		_, err = tx.ExecContext(ctx,
			"UPDATE identities SET roles = ?, name = ?, enabled = ?,"+
				" password = COALESCE(?, password),"+
				" password_changed = CASE WHEN ? = '' THEN password_changed ELSE ? END"+
				" WHERE id = ?",
			roles, identity.Name, identity.Enabled, hash, changed, changed, identity.ID)
		if err != nil {
			return err
		}
		return revokeAccountSessions(ctx, tx, identity.ID)
	})
}

// PatchIdentity updates the supplied name and enabled fields. Disabling an
// account revokes its sessions. The last enabled administrator is protected.
func (s *Store) PatchIdentity(ctx context.Context, id string, kind access.Kind, name *string, enabled *bool, now time.Time) (access.Identity, error) {
	if name != nil && len(*name) > maxIdentityNameBytes {
		return access.Identity{}, fmt.Errorf("%w: name must contain at most %d bytes", access.ErrInvalidIdentity, maxIdentityNameBytes)
	}
	var identity access.Identity
	err := s.database.Write(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT id, kind, roles, name, enabled FROM identities WHERE id = ? AND kind = ?", id, string(kind))
		if err := scanIdentity(row, &identity); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return access.ErrNoIdentity
			}
			return err
		}
		disabling := false
		if name != nil {
			identity.Name = *name
		}
		if enabled != nil {
			disabling = identity.Enabled && !*enabled
			identity.Enabled = *enabled
		}
		if identity.Kind == access.OfUser {
			manages, err := canManageIdentitiesTx(ctx, tx, identity.Roles)
			if err != nil {
				return err
			}
			if !(identity.Enabled && manages) {
				if err := keepAdministrator(ctx, tx, identity.ID); err != nil {
					return err
				}
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE identities SET name = ?, enabled = ? WHERE id = ? AND kind = ?",
			identity.Name, identity.Enabled, identity.ID, string(identity.Kind)); err != nil {
			return err
		}
		if disabling {
			return revokeAccountSessions(ctx, tx, identity.ID)
		}
		return nil
	})
	return identity, err
}

// ResetPassword replaces a user's password and revokes its credentials.
func (s *Store) ResetPassword(ctx context.Context, id string, password string, now time.Time) error {
	if err := access.CheckPassword(password); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.passwordCost)
	if err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			"UPDATE identities SET password = ?, password_changed = ? WHERE id = ? AND kind = ?",
			hash, db.Moment(now), id, string(access.OfUser))
		if err := requireRow(result, err); err != nil {
			return err
		}
		return revokeAccountSessions(ctx, tx, id)
	})
}

// GetIdentity returns one account of the given kind.
func (s *Store) GetIdentity(ctx context.Context, id string, kind access.Kind) (access.Identity, error) {
	var identity access.Identity
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT id, kind, roles, name, enabled FROM identities WHERE id = ? AND kind = ?", id, string(kind))
		return scanIdentity(row, &identity)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return access.Identity{}, access.ErrNoIdentity
	}
	return identity, err
}

// ListIdentities returns a page of accounts of one kind, ordered by
// identifier. After is the last identifier of the previous page. Name, when
// given, keeps only accounts whose id or display name contains it, matched
// literally and case-insensitively, before the page is cut.
func (s *Store) ListIdentities(ctx context.Context, kind access.Kind, name, after string, limit int) ([]access.Identity, error) {
	if err := checkLimit(limit); err != nil {
		return nil, err
	}
	pattern := "%" + likeEscape(strings.ToLower(name)) + "%"
	accounts := []access.Identity{}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT id, kind, roles, name, enabled FROM identities"+
				" WHERE kind = ? AND id > ? AND (LOWER(id) LIKE ? ESCAPE '\\' OR LOWER(name) LIKE ? ESCAPE '\\')"+
				" ORDER BY id LIMIT ?",
			string(kind), after, pattern, pattern, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		accounts = accounts[:0]
		for rows.Next() {
			var identity access.Identity
			if err := scanIdentity(rows, &identity); err != nil {
				return err
			}
			accounts = append(accounts, identity)
		}
		return rows.Err()
	})
	return accounts, err
}

// DeleteIdentity removes an account, its keys and its credentials. Removing the
// last administrator is refused.
func (s *Store) DeleteIdentity(ctx context.Context, id string, kind access.Kind) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		if kind == access.OfUser {
			if err := keepAdministrator(ctx, tx, id); err != nil {
				return err
			}
		}
		result, err := tx.ExecContext(ctx, "DELETE FROM identities WHERE id = ? AND kind = ?", id, string(kind))
		return requireRow(result, err)
	})
}

// checkIdentity validates an account and hashes its password when one is given.
// It returns nil for an unchanged password on update.
func (s *Store) checkIdentity(identity access.Identity, password string, creating bool) ([]byte, error) {
	if err := access.CheckIdentityID(identity.ID); err != nil {
		return nil, err
	}
	if !identity.Kind.Valid() {
		return nil, fmt.Errorf("%w: kind must be %s or %s", access.ErrInvalidIdentity, access.OfUser, access.OfService)
	}
	// Role existence (builtin or custom) needs the database and is checked as
	// validateRoles inside the writing transaction; zero roles is allowed.
	if len(identity.Name) > maxIdentityNameBytes {
		return nil, fmt.Errorf("%w: name must contain at most %d bytes", access.ErrInvalidIdentity, maxIdentityNameBytes)
	}
	if identity.Kind == access.OfService {
		if password != "" {
			return nil, fmt.Errorf("%w: a service account authenticates with a key, not a password", access.ErrInvalidIdentity)
		}
		return nil, nil
	}
	if password == "" && !creating {
		return nil, nil
	}
	if err := access.CheckPassword(password); err != nil {
		return nil, err
	}
	return bcrypt.GenerateFromPassword([]byte(password), s.passwordCost)
}

// maxIdentityNameBytes bounds the display name shown beside comments.
const maxIdentityNameBytes = 200

// keepAdministrator requires an enabled local user with IAMUsersUpdate and
// IAMUsersDelete. Call it inside the write transaction.
func keepAdministrator(ctx context.Context, tx *sql.Tx, excluded string) error {
	rows, err := tx.QueryContext(ctx, "SELECT id, roles FROM identities WHERE kind = 'user' AND enabled = 1")
	if err != nil {
		return err
	}
	type candidate struct {
		id    string
		roles []access.Role
	}
	var candidates []candidate
	for rows.Next() {
		var id, rolesJSON string
		if err := rows.Scan(&id, &rolesJSON); err != nil {
			rows.Close()
			return err
		}
		roles, err := decodeRoles(rolesJSON)
		if err != nil {
			rows.Close()
			return err
		}
		candidates = append(candidates, candidate{id: id, roles: roles})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	removing, remaining := false, false
	for _, one := range candidates {
		manages, err := canManageIdentitiesTx(ctx, tx, one.roles)
		if err != nil {
			return err
		}
		if !manages {
			continue
		}
		if one.id == excluded {
			removing = true
		} else {
			remaining = true
		}
	}
	if removing && !remaining {
		return access.ErrLastAdministrator
	}
	return nil
}

// scanIdentity reads one account row: id, kind, roles, name, enabled, in
// that order.
func scanIdentity(row interface{ Scan(...any) error }, into *access.Identity) error {
	var kind, rolesJSON string
	if err := row.Scan(&into.ID, &kind, &rolesJSON, &into.Name, &into.Enabled); err != nil {
		return err
	}
	roles, err := decodeRoles(rolesJSON)
	if err != nil {
		return err
	}
	into.Kind, into.Roles = access.Kind(kind), roles
	return nil
}

// encodeRoles writes an identity's roles as a JSON array for storage.
func encodeRoles(roles []access.Role) (string, error) {
	if roles == nil {
		roles = []access.Role{}
	}
	encoded, err := json.Marshal(roles)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// decodeRoles reads the roles column's JSON array.
func decodeRoles(rolesJSON string) ([]access.Role, error) {
	var names []string
	if err := json.Unmarshal([]byte(rolesJSON), &names); err != nil {
		return nil, fmt.Errorf("reading stored roles: %w", err)
	}
	roles := make([]access.Role, len(names))
	for i, name := range names {
		roles[i] = access.Role(name)
	}
	return roles, nil
}

// likeEscape escapes a LIKE pattern's own wildcards so a caller-supplied
// substring is matched literally.
func likeEscape(value string) string {
	replacer := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)
	return replacer.Replace(value)
}

// validateRoles checks each role's shape and that it exists: a builtin role,
// or a name currently in auth_custom_roles. A repeated role is refused so a
// stored list has one entry per role. Call inside the writing transaction so
// a role deleted concurrently cannot be granted.
func validateRoles(ctx context.Context, tx *sql.Tx, roles []access.Role) error {
	seen := make(map[access.Role]bool, len(roles))
	var custom []string
	for _, role := range roles {
		if err := access.CheckRoleName(string(role)); err != nil {
			return err
		}
		if seen[role] {
			return fmt.Errorf("%w: role %q is repeated", access.ErrInvalidIdentity, role)
		}
		seen[role] = true
		if !role.Valid() {
			custom = append(custom, string(role))
		}
	}
	for _, name := range custom {
		var exists bool
		if err := tx.QueryRowContext(ctx,
			"SELECT EXISTS (SELECT 1 FROM auth_custom_roles WHERE name = ?)", name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: unknown role %q", access.ErrInvalidIdentity, name)
		}
	}
	return nil
}

// checkLimit bounds a page.
func checkLimit(limit int) error {
	if limit < 1 || limit > maxPage {
		return fmt.Errorf("field limit: page size must be between 1 and %d, got %d", maxPage, limit)
	}
	return nil
}

// requireRow reports an absent account when a statement changed nothing.
func requireRow(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return access.ErrNoIdentity
	}
	return nil
}

// isUniqueViolation reports whether a write failed on a uniqueness constraint.
// The driver reports it in the message rather than as a distinct error value.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// digest hashes a credential for storage and comparison.
func digest(value string) []byte {
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

// secret returns a 256-bit random token suitable for cookies and headers.
func secret() string {
	value := make([]byte, 32)
	rand.Read(value)
	return base64.RawURLEncoding.EncodeToString(value)
}
