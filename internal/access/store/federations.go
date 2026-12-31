package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/db"
)

var (
	// ErrFederationChanged reports an If-Match that no longer names the stored
	// federation.
	ErrFederationChanged = errors.New("the federation changed; read it again before saving it")
	// ErrFederationCondition reports a federation update without If-Match.
	ErrFederationCondition = errors.New("supply If-Match with the ETag of the federation being replaced")
)

// A FederationInfo is one trusted external token issuer, as stored.
type FederationInfo struct {
	ID           string
	Name         string
	Issuer       string
	DiscoveryURL string
	Audiences    []string
	CABundle     string
	Attributes   access.AttributeMapping
	Enabled      bool
	Created      time.Time
	Updated      time.Time
	// ETag identifies the stored version; an update must name it.
	ETag string
}

// checkFederation validates a federation's shape, independent of storage.
func checkFederation(f FederationInfo) error {
	if err := access.CheckSlug("federation id", f.ID); err != nil {
		return err
	}
	validURL := func(raw string) bool {
		u, err := url.Parse(raw)
		return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "# \t")
	}
	if !validURL(f.Issuer) || strings.Contains(f.Issuer, "?") {
		return fmt.Errorf("%w: issuer must be an https URL", access.ErrInvalidIdentity)
	}
	if f.DiscoveryURL != "" && !validURL(f.DiscoveryURL) {
		return fmt.Errorf("%w: discovery url must be an https URL", access.ErrInvalidIdentity)
	}
	if len(f.Audiences) == 0 {
		return fmt.Errorf("%w: at least one audience is required", access.ErrInvalidIdentity)
	}
	for _, audience := range f.Audiences {
		if strings.TrimSpace(audience) == "" {
			return fmt.Errorf("%w: an audience cannot be blank", access.ErrInvalidIdentity)
		}
	}
	return f.Attributes.Check()
}

// CreateFederation adds a new trusted issuer.
func (s *Store) CreateFederation(ctx context.Context, f FederationInfo, now time.Time) error {
	if err := checkFederation(f); err != nil {
		return err
	}
	audiences, err := json.Marshal(f.Audiences)
	if err != nil {
		return err
	}
	mapping, err := json.Marshal(f.Attributes)
	if err != nil {
		return err
	}
	moment := db.Moment(now)
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			"INSERT INTO auth_federations (id, name, issuer, discovery_url, audiences, ca_bundle, attribute_mapping, enabled, created, updated)"+
				" VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			f.ID, f.Name, f.Issuer, nullable(f.DiscoveryURL), string(audiences), nullable(f.CABundle), string(mapping), f.Enabled, moment, moment)
		if isUniqueViolation(err) {
			return access.ErrFederationExists
		}
		return err
	})
}

// GetFederation reads one federation by id.
func (s *Store) GetFederation(ctx context.Context, id string) (FederationInfo, error) {
	var info FederationInfo
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT id, name, issuer, discovery_url, audiences, ca_bundle, attribute_mapping, enabled, created, updated"+
				" FROM auth_federations WHERE id = ?", id)
		return scanFederation(row, &info)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return FederationInfo{}, access.ErrNoFederation
	}
	return info, err
}

// GetFederationByIssuer resolves a federation by a token's unverified iss for
// routing. The UNIQUE index on issuer makes this unambiguous.
func (s *Store) GetFederationByIssuer(ctx context.Context, issuer string) (FederationInfo, error) {
	var info FederationInfo
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx,
			"SELECT id, name, issuer, discovery_url, audiences, ca_bundle, attribute_mapping, enabled, created, updated"+
				" FROM auth_federations WHERE issuer = ?", issuer)
		return scanFederation(row, &info)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return FederationInfo{}, access.ErrNoFederation
	}
	return info, err
}

// ListFederations returns a page of federations, ordered by id.
func (s *Store) ListFederations(ctx context.Context, name, after string, limit int) ([]FederationInfo, error) {
	if err := checkLimit(limit); err != nil {
		return nil, err
	}
	result := []FederationInfo{}
	err := s.database.Read(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			"SELECT id, name, issuer, discovery_url, audiences, ca_bundle, attribute_mapping, enabled, created, updated"+
				" FROM auth_federations WHERE id > ? AND (? = '' OR instr(lower(id), lower(?)) > 0 OR instr(lower(name), lower(?)) > 0) ORDER BY id LIMIT ?", after, name, name, name, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var info FederationInfo
			if err := scanFederation(rows, &info); err != nil {
				return err
			}
			result = append(result, info)
		}
		return rows.Err()
	})
	return result, err
}

// UpdateFederation replaces a federation's configuration when ifMatch is the
// ETag of the stored version. If the new
// attribute mapping drops an attribute name an existing grant still
// requires, the update is refused with *access.AttributeInUseError rather
// than silently orphaning that grant. The permission ceiling covers current
// grants and role definitions in the same transaction as the trust change.
func (s *Store) UpdateFederation(ctx context.Context, f FederationInfo, ifMatch string, now time.Time, granted []access.Permission) error {
	if err := checkFederation(f); err != nil {
		return err
	}
	audiences, err := json.Marshal(f.Audiences)
	if err != nil {
		return err
	}
	mapping, err := json.Marshal(f.Attributes)
	if err != nil {
		return err
	}
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		var stored FederationInfo
		err := scanFederation(tx.QueryRowContext(ctx,
			"SELECT id, name, issuer, discovery_url, audiences, ca_bundle, attribute_mapping, enabled, created, updated"+
				" FROM auth_federations WHERE id = ?", f.ID), &stored)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrNoFederation
		}
		if err != nil {
			return err
		}
		if ifMatch == "" {
			return ErrFederationCondition
		}
		if ifMatch != stored.ETag {
			return ErrFederationChanged
		}
		rows, err := tx.QueryContext(ctx, "SELECT id, attribute, roles FROM auth_federation_grants WHERE federation_id = ?", f.ID)
		if err != nil {
			return err
		}
		required := map[string][]string{}
		var roles []access.Role
		for rows.Next() {
			var id, attribute, encoded string
			if err := rows.Scan(&id, &attribute, &encoded); err != nil {
				rows.Close()
				return err
			}
			assigned, err := decodeRoles(encoded)
			if err != nil {
				rows.Close()
				return err
			}
			roles = append(roles, assigned...)
			if attribute == access.SubjectAttribute {
				continue // an identity grant never refers to the mapping
			}
			required[attribute] = append(required[attribute], id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		permissions, err := resolvePermissionsTx(ctx, tx, roles)
		if err != nil {
			return err
		}
		if err := access.CheckCeiling(granted, permissions); err != nil {
			return err
		}

		declared := f.Attributes.AttributeNames()
		for attribute, ids := range required {
			if !slices.Contains(declared, attribute) {
				return &access.AttributeInUseError{Attribute: attribute, GrantIDs: ids}
			}
		}

		result, err := tx.ExecContext(ctx,
			"UPDATE auth_federations SET name = ?, issuer = ?, discovery_url = ?, audiences = ?, ca_bundle = ?,"+
				" attribute_mapping = ?, enabled = ?, updated = ? WHERE id = ?",
			f.Name, f.Issuer, nullable(f.DiscoveryURL), string(audiences), nullable(f.CABundle),
			string(mapping), f.Enabled, db.Moment(now), f.ID)
		if isUniqueViolation(err) {
			return access.ErrFederationExists
		}
		return requireFederation(result, err)
	})
}

// DeleteFederation removes a federation. Its grants cascade with it.
func (s *Store) DeleteFederation(ctx context.Context, id string) error {
	return s.database.Write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM auth_federations WHERE id = ?", id)
		return requireFederation(result, err)
	})
}

func requireFederation(result sql.Result, err error) error {
	err = requireRow(result, err)
	if errors.Is(err, access.ErrNoIdentity) {
		return access.ErrNoFederation
	}
	return err
}

func scanFederation(row interface{ Scan(...any) error }, into *FederationInfo) error {
	var name, discoveryURL, caBundle sql.NullString
	var audiencesJSON, mappingJSON, created, updated string
	if err := row.Scan(&into.ID, &name, &into.Issuer, &discoveryURL, &audiencesJSON, &caBundle,
		&mappingJSON, &into.Enabled, &created, &updated); err != nil {
		return err
	}
	into.Name, into.DiscoveryURL, into.CABundle = name.String, discoveryURL.String, caBundle.String
	if err := json.Unmarshal([]byte(audiencesJSON), &into.Audiences); err != nil {
		return fmt.Errorf("reading stored audiences: %w", err)
	}
	if err := json.Unmarshal([]byte(mappingJSON), &into.Attributes); err != nil {
		return fmt.Errorf("reading stored attribute mapping: %w", err)
	}
	var err error
	if into.Created, err = db.ReadMoment(created); err != nil {
		return err
	}
	if into.Updated, err = db.ReadMoment(updated); err != nil {
		return err
	}
	into.ETag = federationETag(into.ID, name, into.Issuer, discoveryURL, audiencesJSON, caBundle, mappingJSON, into.Enabled, created, updated)
	return nil
}

// federationETag hashes the stored columns, so any saved change, including one
// that only updates the timestamp, produces another ETag.
func federationETag(id string, name sql.NullString, issuer string, discoveryURL sql.NullString, audiences string,
	caBundle sql.NullString, mapping string, enabled bool, created, updated string) string {
	encoded, _ := json.Marshal([]any{id, name, issuer, discoveryURL, audiences, caBundle, mapping, enabled, created, updated})
	return fmt.Sprintf(`"%x"`, sha256.Sum256(encoded))
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}
