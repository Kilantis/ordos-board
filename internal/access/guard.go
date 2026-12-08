package access

import (
	"fmt"
	"slices"
	"time"
)

// AuthMethod records how a caller was authenticated. A browser attaches its session
// automatically, so session mutations are checked against the served origin; a
// service account presents its token deliberately and is not.
type AuthMethod string

const (
	// BySession is a person's browser session, opened through the interface.
	BySession AuthMethod = "session"

	// ByAccessToken is a service account's token, obtained by exchanging a
	// signed assertion.
	ByAccessToken AuthMethod = "access-token"

	// ByFederation is an external caller authenticated by a verified token
	// from a trusted federation, matched to one or more IAM grants. Like an
	// access token, it is presented deliberately and is exempt from the
	// origin/CSRF check.
	ByFederation AuthMethod = "federation"
)

// Valid reports whether the authentication method is supported. The zero value
// is invalid, so a caller assembled without authentication grants nothing.
func (p AuthMethod) Valid() bool { return p == BySession || p == ByAccessToken || p == ByFederation }

// Caller is the authenticated account behind one request.
type Caller struct {
	// ID is the account, empty only for a caller that failed to authenticate.
	// For a federated caller this is the canonical fed: principal, not a
	// stored identity.
	ID string `json:"id,omitempty"`
	// Name is the display name shown for what this caller writes.
	Name string `json:"name,omitempty"`
	// Session identifies the credential in use, so it can be renewed or revoked.
	Session string `json:"session,omitempty"`
	// Expires is when that credential stops working. The interface renews
	// before then rather than dropping somebody in the middle of writing.
	Expires time.Time `json:"expires,omitzero"`
	// Kind separates a person from a program, which the tracker shows beside a
	// comment. Webhook consumers decide which authors to process. A federated
	// caller is treated as a program.
	Kind Kind `json:"kind"`
	// Roles is what the account holds, builtin and/or custom by name. For a
	// federated caller these are the union of every matched grant's roles.
	Roles []Role `json:"roles"`
	// Permissions is this caller's resolved permission set: the union of what
	// its roles grant, builtin and custom, resolved fresh on this request. It
	// is what Guard.Check and CheckCeiling actually decide against.
	Permissions []Permission `json:"permissions,omitempty"`
	// AuthMethod is how the caller authenticated.
	AuthMethod AuthMethod `json:"proof"`
	// Origin is the browser's Origin header, absent for other callers. An
	// absent origin does not exempt a session mutation from the check.
	Origin string `json:"-"`
	// CSRF is the token the interface must send back with a mutation.
	CSRF string `json:"csrf,omitempty"`
}

// Holds reports whether the caller's resolved permissions grant the
// permission. Use Guard for a complete decision: this ignores the origin check.
func (c Caller) Holds(want Permission) bool { return slices.Contains(c.Permissions, want) }

// Guard decides requests against the origin the interface is served from and
// the caller's role. It is immutable after construction and safe for concurrent
// use.
type Guard struct {
	served string
}

// NewGuard refuses an empty origin. Callers supply the browser's Origin format
// — scheme, host and optional port — which Check compares exactly.
func NewGuard(served string) (*Guard, error) {
	guard := &Guard{served: served}
	if err := guard.usable(); err != nil {
		return nil, err
	}
	return guard, nil
}

// usable also covers a Guard built without NewGuard: otherwise its zero value
// would accept a request with no origin, because both would be empty.
func (g *Guard) usable() error {
	if g.served == "" {
		return fmt.Errorf("the interface origin is required")
	}
	return nil
}

// Origin returns the origin the interface is served from.
func (g *Guard) Origin() string { return g.served }

// CheckOrigin protects the sign-in route as well as session mutations.
func (g *Guard) CheckOrigin(origin string) error {
	if err := g.usable(); err != nil {
		return err
	}
	if origin != g.served {
		return fmt.Errorf("%w: got %q", ErrForeignOrigin, truncateDiagnostic(origin))
	}
	return nil
}

// Check returns nil when the caller may perform the operation. A session
// mutation must come from the served origin before the role is considered.
// Access tokens and federated bearer tokens are exempt, and an unknown
// authentication method is refused, so a new one cannot inherit the exemption.
//
// A missing permission returns *PermissionError, which names what the route wanted. A
// permission the server does not know is a wiring mistake rather than something
// an administrator could grant, so it returns an ordinary error.
func (g *Guard) Check(who Caller, want Permission) error {
	if err := g.usable(); err != nil {
		return fmt.Errorf("checking permission %s: %w", truncateDiagnostic(string(want)), err)
	}
	if !want.Valid() {
		return fmt.Errorf("unknown permission %q", truncateDiagnostic(string(want)))
	}
	if !who.AuthMethod.Valid() {
		return fmt.Errorf("unsupported authentication method %q", truncateDiagnostic(string(who.AuthMethod)))
	}
	// A bearer credential presented deliberately (a service account's token or
	// a verified federated token) needs no origin check; only a browser
	// session, attached by the browser itself, does.
	if who.AuthMethod != ByAccessToken && who.AuthMethod != ByFederation && want.Changes() {
		if err := g.CheckOrigin(who.Origin); err != nil {
			return fmt.Errorf("permission %s requires origin %s: %w", want, g.served, err)
		}
	}
	if slices.Contains(who.Permissions, want) {
		return nil
	}
	return &PermissionError{Want: want, Roles: who.Roles}
}
