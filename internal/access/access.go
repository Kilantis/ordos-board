// Package access defines authentication credentials, roles and permissions.
// Persistence is handled by access/store; HTTP errors by api.
package access

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// PermissionError identifies a required permission missing from the caller's
// resolved permissions.
type PermissionError struct {
	// Want is the permission the route declared, or that a role grant would
	// have exceeded.
	Want Permission
	// Roles are the caller's roles, empty when the caller holds none.
	Roles []Role
}

// Error describes the missing permission and the caller's roles.
func (r *PermissionError) Error() string {
	roles := "no role"
	if len(r.Roles) > 0 {
		names := make([]string, len(r.Roles))
		for i, role := range r.Roles {
			names[i] = string(role)
		}
		roles = strings.Join(names, ",")
	}
	return fmt.Sprintf("permission %s required; caller roles: %s", r.Want, roles)
}

// Callers distinguish these failures with errors.Is.
var (
	// ErrForeignOrigin rejects a session mutation arriving from another origin,
	// which is how a foreign page would use the browser's own credentials.
	ErrForeignOrigin = errors.New("session mutations require the configured interface origin")

	// ErrCredentials covers an unknown account, a wrong password, and an
	// invalid, expired, replayed or revoked credential. One error keeps those
	// cases indistinguishable to the caller.
	ErrCredentials = errors.New("invalid or expired credentials")

	// ErrLoginBusy reports that password verification is saturated. The caller
	// retries; the account is not locked.
	ErrLoginBusy = errors.New("too many sign-in attempts in progress")

	// ErrDisabled reports a credential belonging to a disabled account.
	ErrDisabled = errors.New("account is disabled")

	ErrNoIdentity      = errors.New("account does not exist")
	ErrIdentityExists  = errors.New("account already exists")
	ErrInvalidIdentity = errors.New("invalid account")

	// ErrLastAdministrator refuses the change that would leave an installation
	// with nobody able to administer identities.
	ErrLastAdministrator = errors.New("the last administrator cannot be removed, disabled or demoted")

	// ErrBuiltinRole refuses writing or deleting a role whose name is builtin.
	ErrBuiltinRole = errors.New("a builtin role cannot be created, replaced or deleted")

	// ErrNoRole reports an unknown role name, builtin or custom.
	ErrNoRole = errors.New("no such role")

	// ErrRoleInUse refuses deleting a role an identity or an IAM binding still references.
	ErrRoleInUse = errors.New("the role is still referenced by an account or a binding")

	// ErrNoBinding reports a principal with no binding, or one deleted underneath a read.
	ErrNoBinding = errors.New("no such binding")

	// ErrBindingExists refuses creating a binding for a principal that already
	// has a nonempty one; PUT replaces the existing binding instead.
	ErrBindingExists = errors.New("a binding already exists for this principal; update it instead")

	// ErrNoFederation reports an unknown federation.
	ErrNoFederation = errors.New("no such federation")

	// ErrFederationExists refuses creating a federation whose id or issuer
	// already exists.
	ErrFederationExists = errors.New("a federation with this id or issuer already exists")

	// ErrAttributeInUse refuses removing a mapped attribute an existing
	// grant still requires.
	ErrAttributeInUse = errors.New("the attribute is still referenced by an existing grant")

	// ErrInvalidPrincipal reports a principal that does not parse under the
	// binding grammar, or one whose federation or attribute is unknown.
	ErrInvalidPrincipal = errors.New("invalid principal")
)

// AttributeInUseError reports that removing a mapped attribute would orphan
// one or more existing grants.
type AttributeInUseError struct {
	Attribute string
	GrantIDs  []string
}

func (e *AttributeInUseError) Error() string {
	return fmt.Sprintf("attribute %q is still referenced by grants %v", e.Attribute, e.GrantIDs)
}

func (e *AttributeInUseError) Unwrap() error { return ErrAttributeInUse }

// maxDiagnosticBytes limits untrusted text included in diagnostics.
const maxDiagnosticBytes = 64

// truncateDiagnostic shortens untrusted text for an error message without splitting
// a UTF-8 character.
func truncateDiagnostic(value string) string {
	if len(value) <= maxDiagnosticBytes {
		return value
	}
	end := maxDiagnosticBytes
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + "…"
}
