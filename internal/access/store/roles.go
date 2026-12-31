package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

// maxCustomRoles bounds how many custom roles an installation can define, so
// a merged /roles listing stays a single small page.
const maxCustomRoles = 500

// A RoleInfo is one role, builtin or custom, as the catalog presents it.
type RoleInfo struct {
	Name        access.Role
	Builtin     bool
	Permissions []access.Permission
}

// GetRole returns one role's detail, builtin or custom.
func (s *Store) GetRole(ctx context.Context, name access.Role) (RoleInfo, error) {
	if name.Valid() {
		return RoleInfo{Name: name, Builtin: true, Permissions: name.Permissions()}, nil
	}
	var info RoleInfo
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var encoded string
		err := tx.QueryRowContext(ctx, "SELECT permissions FROM auth_custom_roles WHERE name = ?", string(name)).Scan(&encoded)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrNoRole
		}
		if err != nil {
			return err
		}
		permissions, err := decodePermissions(encoded)
		if err != nil {
			return err
		}
		info = RoleInfo{Name: name, Builtin: false, Permissions: permissions}
		return nil
	})
	return info, err
}

// ListRoles returns every builtin role, then every custom role in name order.
func (s *Store) ListRoles(ctx context.Context) ([]RoleInfo, error) {
	result := make([]RoleInfo, 0, len(access.Roles())+maxCustomRoles)
	for _, role := range access.Roles() {
		result = append(result, RoleInfo{Name: role, Builtin: true, Permissions: role.Permissions()})
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT name, permissions FROM auth_custom_roles ORDER BY name LIMIT ?", maxCustomRoles)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name, encoded string
			if err := rows.Scan(&name, &encoded); err != nil {
				return err
			}
			permissions, err := decodePermissions(encoded)
			if err != nil {
				return err
			}
			result = append(result, RoleInfo{Name: access.Role(name), Permissions: permissions})
		}
		return rows.Err()
	})
	return result, err
}

var ErrRoleChanged = errors.New("role already exists or has changed; reload the role before saving")

func (info RoleInfo) ETag() string {
	encoded, _ := json.Marshal(info)
	return fmt.Sprintf(`"%x"`, sha256.Sum256(encoded))
}

type RoleCondition struct {
	AllowMissing         bool
	IfMatch, IfNoneMatch string
}

// SaveRole checks the version in the same transaction that changes permissions.
// The caller checks that the actor holds every permission being granted.
func (s *Store) SaveRole(ctx context.Context, name access.Role, permissions []access.Permission, now time.Time, condition RoleCondition) error {
	if err := access.CheckRoleName(string(name)); err != nil {
		return err
	}
	if name.Valid() {
		return access.ErrBuiltinRole
	}
	seen := make(map[access.Permission]bool, len(permissions))
	for _, permission := range permissions {
		if !permission.Valid() {
			return fmt.Errorf("%w: unknown permission %q", access.ErrInvalidIdentity, permission)
		}
		if seen[permission] {
			return fmt.Errorf("%w: permission %q is repeated", access.ErrInvalidIdentity, permission)
		}
		seen[permission] = true
	}
	encoded, err := json.Marshal(permissions)
	if err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var stored string
		err := tx.QueryRowContext(ctx, "SELECT permissions FROM auth_custom_roles WHERE name = ?", name).Scan(&stored)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		exists := err == nil
		if condition.IfNoneMatch != "" && (condition.IfNoneMatch != "*" || condition.IfMatch != "" || exists) {
			return ErrRoleChanged
		}
		if condition.IfMatch != "" {
			if !exists {
				return ErrRoleChanged
			}
			previous, err := decodePermissions(stored)
			if err != nil {
				return err
			}
			current := RoleInfo{Name: name, Permissions: previous}
			if condition.IfMatch != current.ETag() {
				return ErrRoleChanged
			}
		}
		if !exists && !condition.AllowMissing {
			return access.ErrNoRole
		}
		hadAdministrator, err := hasAdministratorTx(ctx, tx)
		if err != nil {
			return err
		}
		var count int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_custom_roles WHERE name != ?", string(name)).Scan(&count); err != nil {
			return err
		}
		if count >= maxCustomRoles {
			return fmt.Errorf("%w: an installation may define at most %d custom roles", access.ErrInvalidIdentity, maxCustomRoles)
		}
		moment := db.Moment(now)
		_, err = tx.ExecContext(ctx,
			"INSERT INTO auth_custom_roles (name, permissions, created, updated) VALUES (?, ?, ?, ?)"+
				" ON CONFLICT (name) DO UPDATE SET permissions = excluded.permissions, updated = excluded.updated",
			string(name), string(encoded), moment, moment)
		if err != nil {
			return err
		}
		if hadAdministrator {
			remains, err := hasAdministratorTx(ctx, tx)
			if err != nil {
				return err
			}
			if !remains {
				return access.ErrLastAdministrator
			}
		}
		return nil
	})
}

// DeleteRole removes a custom role. It refuses to delete a builtin role, and
// refuses (access.ErrRoleInUse) a custom role still referenced by an
// identity's roles or a federation grant's roles.
func (s *Store) DeleteRole(ctx context.Context, name access.Role, expected string) error {
	if name.Valid() {
		return access.ErrBuiltinRole
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var encoded string
		err := tx.QueryRowContext(ctx, "SELECT permissions FROM auth_custom_roles WHERE name = ?", name).Scan(&encoded)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrNoRole
		}
		if err != nil {
			return err
		}
		permissions, err := decodePermissions(encoded)
		if err != nil {
			return err
		}
		current := RoleInfo{Name: name, Permissions: permissions}
		if expected != "" && current.ETag() != expected {
			return ErrRoleChanged
		}
		var referenced bool
		err = tx.QueryRowContext(ctx,
			"SELECT EXISTS ("+
				"SELECT 1 FROM identities, json_each(identities.roles) WHERE json_each.value = ?"+
				" UNION "+
				"SELECT 1 FROM auth_federation_grants, json_each(auth_federation_grants.roles) WHERE json_each.value = ?"+
				")", string(name), string(name)).Scan(&referenced)
		if err != nil {
			return err
		}
		if referenced {
			return access.ErrRoleInUse
		}
		result, err := tx.ExecContext(ctx, "DELETE FROM auth_custom_roles WHERE name = ?", string(name))
		return requireRole(result, err)
	})
}

func requireRole(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return access.ErrNoRole
	}
	return nil
}
