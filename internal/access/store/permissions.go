package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

// resolvePermissionsTx combines built-in and custom grants in catalog order.
// Read custom roles in this transaction so changes apply on the next request.
// Missing roles grant nothing.
func resolvePermissionsTx(ctx context.Context, tx *sql.Tx, roles []access.Role) ([]access.Permission, error) {
	granted := make(map[access.Permission]bool)
	for _, permission := range access.Grants(roles) {
		granted[permission] = true
	}
	var custom []string
	for _, role := range roles {
		if !role.Valid() {
			custom = append(custom, string(role))
		}
	}
	if len(custom) > 0 {
		args := make([]any, len(custom))
		for i, name := range custom {
			args[i] = name
		}
		rows, err := tx.QueryContext(ctx,
			"SELECT permissions FROM auth_custom_roles WHERE name IN ("+db.Placeholders(len(custom))+")", args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var encoded string
			if err := rows.Scan(&encoded); err != nil {
				return nil, err
			}
			permissions, err := decodePermissions(encoded)
			if err != nil {
				return nil, err
			}
			for _, permission := range permissions {
				granted[permission] = true
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	result := make([]access.Permission, 0, len(granted))
	for _, permission := range access.Permissions() {
		if granted[permission] {
			result = append(result, permission)
		}
	}
	return result, nil
}

// canManageIdentitiesTx checks for both IAMUsersUpdate and IAMUsersDelete.
// The last-administrator check requires an enabled user with both permissions.
func canManageIdentitiesTx(ctx context.Context, tx *sql.Tx, roles []access.Role) (bool, error) {
	permissions, err := resolvePermissionsTx(ctx, tx, roles)
	if err != nil {
		return false, err
	}
	return slices.Contains(permissions, access.IAMUsersUpdate) && slices.Contains(permissions, access.IAMUsersDelete), nil
}

// ResolvePermissions looks up the current permissions for a caller’s roles.
func (s *Store) ResolvePermissions(ctx context.Context, roles []access.Role) ([]access.Permission, error) {
	var result []access.Permission
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		resolved, err := resolvePermissionsTx(ctx, tx, roles)
		result = resolved
		return err
	})
	return result, err
}

func decodePermissions(encoded string) ([]access.Permission, error) {
	var names []string
	if err := json.Unmarshal([]byte(encoded), &names); err != nil {
		return nil, err
	}
	permissions := make([]access.Permission, len(names))
	for i, name := range names {
		permissions[i] = access.Permission(name)
	}
	return permissions, nil
}
