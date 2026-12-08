package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

var (
	ErrBindingChanged   = errors.New("the bindings changed; read them again before replacing them")
	ErrBindingCondition = errors.New("supply If-Match, or If-None-Match: * when creating a binding")
)

// BindingScope identifies the complete assignment view addressed by a route.
type BindingScope struct {
	FilterRole access.Role
	Principal  string
	Role       access.Role
}

type BindingPage struct {
	Entries []access.BindingEntry
	ETag    string
	Next    string
}

const bindingRows = `SELECT CASE kind WHEN 'service' THEN 'sa:' || id ELSE id END AS principal, roles
 FROM identities WHERE json_array_length(roles) > 0
 UNION ALL SELECT 'fed:' || federation_id || ':' || attribute || ':' || value, roles
 FROM auth_federation_grants WHERE json_array_length(roles) > 0`

func bindingQuery(scope BindingScope) (string, []any) {
	query := "SELECT principal, roles FROM (" + bindingRows + ") WHERE 1 = 1"
	var args []any
	if scope.Principal != "" {
		query += " AND principal = ?"
		args = append(args, scope.Principal)
	}
	if scope.Role != "" {
		query += " AND EXISTS (SELECT 1 FROM json_each(roles) WHERE value = ?)"
		args = append(args, scope.Role)
	}
	if scope.FilterRole != "" {
		query += " AND EXISTS (SELECT 1 FROM json_each(roles) WHERE value = ?)"
		args = append(args, scope.FilterRole)
	}
	return query, args
}

func checkBindingScope(ctx context.Context, tx *sql.Tx, scope BindingScope) error {
	if scope.Role != "" {
		if !scope.Role.Valid() {
			var exists bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM auth_custom_roles WHERE name = ?)", scope.Role).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return access.ErrNoRole
			}
		}
	}
	if scope.Principal != "" {
		principal, err := access.ParsePrincipal(scope.Principal)
		if err != nil {
			return err
		}
		if principal.Kind == access.PrincipalFederation {
			return checkGrantTx(ctx, tx, principal.ID, principal.Attribute, nil)
		}
		kind := access.OfUser
		if principal.Kind == access.PrincipalService {
			kind = access.OfService
		}
		var found bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM identities WHERE id = ? AND kind = ?)", principal.ID, kind).Scan(&found); err != nil {
			return err
		}
		if !found {
			return access.ErrNoIdentity
		}
	}
	return nil
}

// bindingETag hashes the whole view in a stable order, independently of pagination.
func bindingETag(ctx context.Context, tx *sql.Tx, scope BindingScope) (string, error) {
	scope.FilterRole = ""
	query, args := bindingQuery(scope)
	rows, err := tx.QueryContext(ctx, query+" ORDER BY principal", args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	hash := sha256.New()
	encoder := json.NewEncoder(hash)
	for rows.Next() {
		var principal, encoded string
		if err := rows.Scan(&principal, &encoded); err != nil {
			return "", err
		}
		roles, err := decodeRoles(encoded)
		if err != nil {
			return "", err
		}
		slices.Sort(roles)
		if err := encoder.Encode([]any{principal, roles}); err != nil {
			return "", err
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return fmt.Sprintf(`"%x"`, hash.Sum(nil)), nil
}

// ReadBindings filters and paginates in SQL; the ETag covers the complete route view.
func (s *Store) ReadBindings(ctx context.Context, scope BindingScope, prefix, after string, limit int) (BindingPage, error) {
	result := BindingPage{Entries: []access.BindingEntry{}}
	if err := checkLimit(limit); err != nil {
		return result, err
	}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		if err := checkBindingScope(ctx, tx, scope); err != nil {
			return err
		}
		var err error
		result.ETag, err = bindingETag(ctx, tx, scope)
		if err != nil {
			return err
		}
		query, args := bindingQuery(scope)
		query += " AND principal > ? AND principal LIKE ? ESCAPE '\\' ORDER BY principal LIMIT ?"
		args = append(args, after, likeEscape(prefix)+"%", limit+1)
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw, encoded string
			if err := rows.Scan(&raw, &encoded); err != nil {
				return err
			}
			principal, err := access.ParsePrincipal(raw)
			if err != nil {
				return err
			}
			roles, err := decodeRoles(encoded)
			if err != nil {
				return err
			}
			result.Entries = append(result.Entries, access.BindingEntry{Principal: principal, Roles: roles})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(result.Entries) > limit {
			result.Entries = result.Entries[:limit]
			result.Next = result.Entries[limit-1].Principal.String()
		}
		return nil
	})
	return result, err
}

// BindingChange replaces a view or applies additions/removals to its current assignments.
type BindingChange struct {
	Scope                BindingScope
	Replace              bool
	Delete               bool
	Entries              []access.BindingEntry
	Add, Remove          []access.BindingEntry
	IfMatch, IfNoneMatch string
	AllowMissing         bool
	Actor                access.Caller
}

// ChangeBindings validates and applies the entire operation in one transaction.
func (s *Store) ChangeBindings(ctx context.Context, change BindingChange, now time.Time) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		if err := checkBindingScope(ctx, tx, change.Scope); err != nil {
			return err
		}
		query, args := bindingChangeQuery(change)
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return err
		}
		entries := map[string]access.BindingEntry{}
		for rows.Next() {
			var raw, encoded string
			if err := rows.Scan(&raw, &encoded); err != nil {
				rows.Close()
				return err
			}
			principal, err := access.ParsePrincipal(raw)
			if err != nil {
				rows.Close()
				return err
			}
			roles, err := decodeRoles(encoded)
			if err != nil {
				rows.Close()
				return err
			}
			entries[raw] = access.BindingEntry{Principal: principal, Roles: roles}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		before := make(map[string]access.BindingEntry, len(entries))
		for key, entry := range entries {
			entry.Roles = slices.Clone(entry.Roles)
			before[key] = entry
		}
		_, exists := entries[change.Scope.Principal]
		if change.Scope.Principal != "" && !exists && !change.AllowMissing && !change.Delete {
			return access.ErrNoBinding
		}
		if change.Replace {
			if change.IfNoneMatch == "*" && change.AllowMissing && change.Scope.Principal != "" {
				if change.IfMatch != "" {
					return ErrBindingCondition
				}
				if exists {
					return ErrBindingChanged
				}
			} else {
				if change.IfMatch == "" || change.IfNoneMatch != "" {
					return ErrBindingCondition
				}
				etag, err := bindingETag(ctx, tx, change.Scope)
				if err != nil {
					return err
				}
				if change.IfMatch != etag {
					return ErrBindingChanged
				}
			}
		}
		grants := change.Add
		if change.Replace {
			grants = change.Entries
		}
		for _, entry := range append(slices.Clone(grants), change.Remove...) {
			if err := checkBindingScope(ctx, tx, BindingScope{Principal: entry.Principal.String()}); err != nil {
				return err
			}
			if err := validateRoles(ctx, tx, entry.Roles); err != nil {
				return err
			}
		}
		for _, entry := range grants {
			permissions, err := resolvePermissionsTx(ctx, tx, entry.Roles)
			if err != nil {
				return err
			}
			if err := access.CheckCeiling(change.Actor.Permissions, permissions); err != nil {
				return err
			}
		}
		if change.Replace || change.Delete {
			switch {
			case change.Scope.Principal != "":
				delete(entries, change.Scope.Principal)
			case change.Scope.Role != "":
				for key, entry := range entries {
					entry.Roles = slices.DeleteFunc(entry.Roles, func(r access.Role) bool { return r == change.Scope.Role })
					entries[key] = entry
				}
			default:
				clear(entries)
			}
		}
		for _, entry := range grants {
			key := entry.Principal.String()
			current := entries[key]
			current.Principal = entry.Principal
			for _, role := range entry.Roles {
				if !slices.Contains(current.Roles, role) {
					current.Roles = append(current.Roles, role)
				}
			}
			entries[key] = current
		}
		for _, entry := range change.Remove {
			key := entry.Principal.String()
			current := entries[key]
			current.Roles = slices.DeleteFunc(current.Roles, func(r access.Role) bool { return slices.Contains(entry.Roles, r) })
			if current.Principal.ID != "" {
				entries[key] = current
			}
		}
		for key, entry := range before {
			if _, exists := entries[key]; !exists {
				entry.Roles = nil
				entries[key] = entry
			}
		}
		for key, entry := range entries {
			if sameRoleSet(before[key].Roles, entry.Roles) {
				continue
			}
			if err := writeBinding(ctx, tx, entry, change.Actor.ID, now); err != nil {
				return err
			}
		}
		remains, err := hasAdministratorTx(ctx, tx)
		if err != nil {
			return err
		}
		if !remains {
			return access.ErrLastAdministrator
		}
		return nil
	})
}

func bindingChangeQuery(change BindingChange) (string, []any) {
	if change.Scope.Principal != "" {
		return bindingQuery(change.Scope)
	}
	query, args := bindingQuery(BindingScope{})
	if change.Scope.Role == "" {
		return query, args
	}
	conditions := []string{"0"}
	if change.Replace || change.Delete {
		conditions = append(conditions, "EXISTS (SELECT 1 FROM json_each(roles) WHERE value = ?)")
		args = append(args, change.Scope.Role)
	}
	targets := slices.Concat(change.Entries, change.Add, change.Remove)
	if len(targets) > 0 {
		conditions = append(conditions, "principal IN ("+db.Placeholders(len(targets))+")")
		for _, entry := range targets {
			args = append(args, entry.Principal.String())
		}
	}
	return query + " AND (" + strings.Join(conditions, " OR ") + ")", args
}

// DeleteBindings removes only the addressed assignments.
func (s *Store) DeleteBindings(ctx context.Context, scope BindingScope, now time.Time) error {
	return s.ChangeBindings(ctx, BindingChange{Scope: scope, Delete: true}, now)
}

func writeBinding(ctx context.Context, tx *sql.Tx, entry access.BindingEntry, actor string, now time.Time) error {
	principal := entry.Principal
	roles, err := encodeRoles(entry.Roles)
	if err != nil {
		return err
	}
	if principal.Kind == access.PrincipalFederation {
		if len(entry.Roles) == 0 {
			_, err = tx.ExecContext(ctx, "DELETE FROM auth_federation_grants WHERE federation_id = ? AND attribute = ? AND value = ?", principal.ID, principal.Attribute, principal.Value)
			return err
		}
		_, err = tx.ExecContext(ctx,
			"INSERT INTO auth_federation_grants(id, federation_id, attribute, value, roles, created, created_by) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(federation_id, attribute, value) DO UPDATE SET roles = excluded.roles",
			newGrantID(), principal.ID, principal.Attribute, principal.Value, roles, db.Moment(now), actor)
		return err
	}
	kind := access.OfUser
	if principal.Kind == access.PrincipalService {
		kind = access.OfService
	}
	if _, err := tx.ExecContext(ctx, "UPDATE identities SET roles = ? WHERE id = ? AND kind = ?", roles, principal.ID, kind); err != nil {
		return err
	}
	return revokeAccountSessions(ctx, tx, principal.ID)
}

func sameRoleSet(a, b []access.Role) bool {
	if len(a) != len(b) {
		return false
	}
	for _, role := range a {
		if !slices.Contains(b, role) {
			return false
		}
	}
	return true
}
