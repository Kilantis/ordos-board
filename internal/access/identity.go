package access

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kind separates the two identity systems that share the permission model.
type Kind string

const (
	// OfUser is a person who signs in with a password and holds a session.
	OfUser Kind = "user"

	// OfService is a program that presents a signed assertion and holds an
	// access token. ordos is one of these.
	OfService Kind = "service"
)

// Valid reports whether the kind is supported.
func (k Kind) Valid() bool { return k == OfUser || k == OfService }

// Identity is an account: who it is, what it may do, and whether it may
// authenticate at all. It never carries a password or a key.
type Identity struct {
	// ID is the account's login for a person, or its name for a program. It is
	// the identifier used in paths and in the audit an operator reads.
	ID string `json:"id"`
	// Kind separates people from programs.
	Kind Kind `json:"kind"`
	// Roles is the set of named permission bundles the account holds. Zero
	// roles is allowed: an account with none can still exist and be granted
	// roles later through an IAM binding.
	Roles []Role `json:"roles"`
	// Name is the display name shown beside the account's comments. It falls
	// back to ID when nobody has written one.
	Name string `json:"name,omitempty"`
	// Enabled reports whether the account may authenticate. Disabling keeps the
	// account and its history while refusing its credentials.
	Enabled bool `json:"enabled"`
}

// DisplayName returns the name to show for the account.
func (i Identity) DisplayName() string {
	if i.Name != "" {
		return i.Name
	}
	return i.ID
}

// maxIdentityBytes bounds an account identifier so it stays usable in a path,
// a log line and a column. It is an application limit, not a storage one.
const maxIdentityBytes = 200

// CheckIdentityID validates an account identifier. Surrounding whitespace and
// control characters are refused because they make two accounts look alike.
// IDs are URL path segments: separators and dot segments are not account names.
func CheckIdentityID(id string) error {
	if id == "" || strings.TrimSpace(id) != id || len(id) > maxIdentityBytes ||
		!utf8.ValidString(id) || strings.ContainsFunc(id, unicode.IsControl) {
		return fmt.Errorf("%w: id must contain 1 to %d UTF-8 bytes without control characters or surrounding whitespace",
			ErrInvalidIdentity, maxIdentityBytes)
	}
	if strings.HasPrefix(id, ServicePrefix) || strings.HasPrefix(id, FederationPrefix) {
		return fmt.Errorf("%w: sa: and fed: are reserved identity prefixes", ErrInvalidIdentity)
	}
	if strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return fmt.Errorf("%w: id must be a single path segment without / or backslash, and cannot be . or ..", ErrInvalidIdentity)
	}
	return nil
}

// Passwords must meet the minimum length; bcrypt accepts at most 72 bytes.
const (
	MinPasswordBytes = 12
	MaxPasswordBytes = 72
)

// CheckPassword validates a new password’s length in bytes.
func CheckPassword(password string) error {
	if len(password) < MinPasswordBytes || len(password) > MaxPasswordBytes {
		return fmt.Errorf("%w: password must contain %d to %d bytes",
			ErrInvalidIdentity, MinPasswordBytes, MaxPasswordBytes)
	}
	return nil
}

// Session records an issued credential’s account and lifetime, without its secret.
type Session struct {
	ID      string    `json:"id"`
	Account string    `json:"account"`
	Created time.Time `json:"created"`
	Expires time.Time `json:"expires"`
}

// Login is a newly issued credential. Token is the secret handed to the caller
// once, in a cookie for a browser or a token response for a service account; it
// is deliberately not serialized with the rest.
type Login struct {
	Session Session `json:"session"`
	Token   string  `json:"-"`
	// CSRF is issued for browser sessions only. A service account presents its
	// token explicitly, so it needs no protection against the browser
	// attaching credentials on its own.
	CSRF string `json:"csrf,omitempty"`
}

// SessionCSRF derives the CSRF token from the session secret so a page reload
// can recover it from an HttpOnly cookie the browser's scripts cannot read.
func SessionCSRF(token string) string {
	sum := sha256.Sum256([]byte("ordos-board-session-csrf:" + token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
