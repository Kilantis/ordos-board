package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

// A GrantInfo is one federation grant row, as stored: one attribute
// criterion under one federation, and the roles it grants a caller whose
// resolved attribute matches it.
type GrantInfo struct {
	ID           string
	FederationID string
	Attribute    string
	Value        string
	Roles        []access.Role
	Created      time.Time
	CreatedBy    string
}

// checkGrantTx validates a grant's attribute against the federation's
// current mapping and its roles against the role catalog, inside the writing
// transaction so both reflect configuration as of this write.
func checkGrantTx(ctx context.Context, tx *sql.Tx, federationID, attribute string, roles []access.Role) error {
	mapping, err := federationMappingTx(ctx, tx, federationID)
	if err != nil {
		return err
	}
	if err := mapping.CheckGrantAttribute(attribute); err != nil {
		return err
	}
	return validateRoles(ctx, tx, roles)
}

// SaveGrant creates or replaces (upserts) the grant for one exact criterion
// under one federation: PUT semantics addressed by the binding id derived
// from the principal. The attribute must be declared by the federation's
// mapping.
func (s *Store) SaveGrant(ctx context.Context, federationID, attribute, value string, roles []access.Role, createdBy string, now time.Time) (GrantInfo, error) {
	rolesJSON, err := json.Marshal(roles)
	if err != nil {
		return GrantInfo{}, err
	}
	var info GrantInfo
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		if err := checkGrantTx(ctx, tx, federationID, attribute, roles); err != nil {
			return err
		}
		var id string
		err = tx.QueryRowContext(ctx,
			"SELECT id FROM auth_federation_grants WHERE federation_id = ? AND attribute = ? AND value = ?",
			federationID, attribute, value).Scan(&id)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			id = newGrantID()
			_, err = tx.ExecContext(ctx,
				"INSERT INTO auth_federation_grants (id, federation_id, attribute, value, roles, created, created_by) VALUES (?, ?, ?, ?, ?, ?, ?)",
				id, federationID, attribute, value, string(rolesJSON), db.Moment(now), createdBy)
			if err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			_, err = tx.ExecContext(ctx, "UPDATE auth_federation_grants SET roles = ? WHERE id = ?", string(rolesJSON), id)
			if err != nil {
				return err
			}
		}
		info = GrantInfo{ID: id, FederationID: federationID, Attribute: attribute, Value: value, Roles: roles, Created: now.UTC(), CreatedBy: createdBy}
		return nil
	})
	return info, err
}

// CreateGrant adds a new grant, refusing (access.ErrBindingExists) if a
// grant for this exact criterion already exists under the federation: POST
// semantics for a binding that must not already exist.
func (s *Store) CreateGrant(ctx context.Context, federationID, attribute, value string, roles []access.Role, createdBy string, now time.Time) (GrantInfo, error) {
	rolesJSON, err := json.Marshal(roles)
	if err != nil {
		return GrantInfo{}, err
	}
	id := newGrantID()
	var info GrantInfo
	err = s.database.Write(ctx, func(tx *sql.Tx) error {
		if err := checkGrantTx(ctx, tx, federationID, attribute, roles); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			"INSERT INTO auth_federation_grants (id, federation_id, attribute, value, roles, created, created_by) VALUES (?, ?, ?, ?, ?, ?, ?)",
			id, federationID, attribute, value, string(rolesJSON), db.Moment(now), createdBy)
		if isUniqueViolation(err) {
			return access.ErrBindingExists
		}
		if err != nil {
			return err
		}
		info = GrantInfo{ID: id, FederationID: federationID, Attribute: attribute, Value: value, Roles: roles, Created: now.UTC(), CreatedBy: createdBy}
		return nil
	})
	return info, err
}

// GetGrant finds the grant, if any, for one exact criterion under a
// federation. It returns access.ErrNoBinding when none exists.
func (s *Store) GetGrant(ctx context.Context, federationID, attribute, value string) (GrantInfo, error) {
	var info GrantInfo
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var rolesJSON, created string
		err := tx.QueryRowContext(ctx,
			"SELECT id, roles, created, created_by FROM auth_federation_grants WHERE federation_id = ? AND attribute = ? AND value = ?",
			federationID, attribute, value).Scan(&info.ID, &rolesJSON, &created, &info.CreatedBy)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrNoBinding
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(rolesJSON), &info.Roles); err != nil {
			return err
		}
		info.FederationID, info.Attribute, info.Value = federationID, attribute, value
		info.Created, err = db.ReadMoment(created)
		return err
	})
	return info, err
}

// DeleteGrant removes the grant for one exact criterion.
func (s *Store) DeleteGrant(ctx context.Context, federationID, attribute, value string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx,
			"DELETE FROM auth_federation_grants WHERE federation_id = ? AND attribute = ? AND value = ?", federationID, attribute, value)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return access.ErrNoBinding
		}
		return nil
	})
}

// ListGrants returns a page of a federation's grants, ordered by id, for the
// federation's binding drawer (GET /iam/bindings?principal=fed:{id}).
func (s *Store) ListGrants(ctx context.Context, federationID, after string, limit int) ([]GrantInfo, error) {
	if err := checkLimit(limit); err != nil {
		return nil, err
	}
	result := []GrantInfo{}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT id, attribute, value, roles, created, created_by FROM auth_federation_grants"+
				" WHERE federation_id = ? AND id > ? ORDER BY id LIMIT ?", federationID, after, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var info GrantInfo
			var rolesJSON, created string
			if err := rows.Scan(&info.ID, &info.Attribute, &info.Value, &rolesJSON, &created, &info.CreatedBy); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(rolesJSON), &info.Roles); err != nil {
				return err
			}
			info.FederationID = federationID
			if info.Created, err = db.ReadMoment(created); err != nil {
				return err
			}
			result = append(result, info)
		}
		return rows.Err()
	})
	return result, err
}

// ListAllGrants returns every grant across every federation, for the
// federation-agnostic /iam/bindings listing. Bounded to a generous cap: an
// installation's federation grants are configuration, not user data.
func (s *Store) ListAllGrants(ctx context.Context) ([]GrantInfo, error) {
	const cap = 10000
	result := []GrantInfo{}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT id, federation_id, attribute, value, roles, created, created_by FROM auth_federation_grants ORDER BY federation_id, id LIMIT ?", cap)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var info GrantInfo
			var rolesJSON, created string
			if err := rows.Scan(&info.ID, &info.FederationID, &info.Attribute, &info.Value, &rolesJSON, &created, &info.CreatedBy); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(rolesJSON), &info.Roles); err != nil {
				return err
			}
			if info.Created, err = db.ReadMoment(created); err != nil {
				return err
			}
			result = append(result, info)
		}
		return rows.Err()
	})
	return result, err
}

// federationMappingTx reads a federation's attribute mapping inside the
// writing transaction, so a grant is validated against the federation's
// current configuration, not a stale read.
func federationMappingTx(ctx context.Context, tx *sql.Tx, federationID string) (access.AttributeMapping, error) {
	var encoded string
	err := tx.QueryRowContext(ctx, "SELECT attribute_mapping FROM auth_federations WHERE id = ?", federationID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return access.AttributeMapping{}, access.ErrNoFederation
	}
	if err != nil {
		return access.AttributeMapping{}, err
	}
	var mapping access.AttributeMapping
	if err := json.Unmarshal([]byte(encoded), &mapping); err != nil {
		return access.AttributeMapping{}, err
	}
	return mapping, nil
}

// newGrantID mints an opaque, unpredictable grant identifier.
func newGrantID() string {
	value := make([]byte, 16)
	rand.Read(value)
	return base64.RawURLEncoding.EncodeToString(value)
}

// ResolveFederation matches grants and resolves roles against one snapshot. A
// configuration change during discovery or signature verification rejects the
// request rather than combining old trust with new assignments. It returns
// access.ErrCredentials when the federation no longer grants this request
// anything; other errors are the store's.
func (s *Store) ResolveFederation(ctx context.Context, verified FederationInfo, attributes map[string]string) ([]access.Role, []access.Permission, error) {
	var roles []access.Role
	var permissions []access.Permission
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		var current FederationInfo
		row := tx.QueryRowContext(ctx, "SELECT id, name, issuer, discovery_url, audiences, ca_bundle, attribute_mapping, enabled, created, updated FROM auth_federations WHERE id = ?", verified.ID)
		if err := scanFederation(row, &current); errors.Is(err, sql.ErrNoRows) {
			return access.ErrCredentials
		} else if err != nil {
			return err
		}
		if !current.Enabled || !reflect.DeepEqual(current, verified) {
			return access.ErrCredentials
		}
		rows, err := tx.QueryContext(ctx, "SELECT attribute, value, roles FROM auth_federation_grants WHERE federation_id = ?", verified.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var attribute, value, encoded string
			if err := rows.Scan(&attribute, &value, &encoded); err != nil {
				return err
			}
			actual, present := attributes[attribute]
			if !present || actual != value {
				continue
			}
			assigned, err := decodeRoles(encoded)
			if err != nil {
				return err
			}
			for _, role := range assigned {
				if !slices.Contains(roles, role) {
					roles = append(roles, role)
				}
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(roles) == 0 {
			return access.ErrCredentials
		}
		permissions, err = resolvePermissionsTx(ctx, tx, roles)
		return err
	})
	return roles, permissions, err
}
