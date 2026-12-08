package access

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PrincipalKind separates the three kinds of principal an IAM binding addresses.
type PrincipalKind string

const (
	PrincipalUser       PrincipalKind = "user"
	PrincipalService    PrincipalKind = "service"
	PrincipalFederation PrincipalKind = "federation"
)

// ServicePrefix and FederationPrefix are reserved: no account id may start
// with either, so a principal's kind is read from its prefix alone.
const (
	ServicePrefix    = "sa:"
	FederationPrefix = "fed:"
)

// SubjectAttribute is the attribute a federation's identity template
// renders, and the slot of a verified caller's own principal,
// fed:<federation>:subject:<identity>. It is reserved only against being
// declared as a mapped attribute, so no mapping can shadow an identity; a
// binding may require it, which targets one exact caller.
const SubjectAttribute = "subject"

// A federation id and an attribute name are slugs; a criterion value is
// arbitrary text, since it is matched against a rendered claim.
const (
	maxSlugBytes           = 64
	maxCriterionValueBytes = 512
)

// Principal is a parsed binding subject: a local user id, a local service
// account id, or an external identity constrained by one federation
// attribute.
type Principal struct {
	Kind PrincipalKind
	// ID is the account id for a user or service principal, or the
	// federation id for a federation principal.
	ID string
	// Attribute and Value are set only for a federation principal: the
	// attribute this binding constrains and the value it must render to.
	Attribute string
	Value     string
}

// String renders the principal in its canonical form: a bare id, "sa:id", or
// "fed:federation:attribute:value".
func (p Principal) String() string {
	switch p.Kind {
	case PrincipalService:
		return ServicePrefix + p.ID
	case PrincipalFederation:
		return FederationPrefix + p.ID + ":" + p.Attribute + ":" + p.Value
	default:
		return p.ID
	}
}

// A BindingEntry is one principal's target role set, used by a bulk
// replacement of every binding at once.
type BindingEntry struct {
	Principal Principal
	Roles     []Role
}

// CheckSlug restricts a federation id or an attribute name to lowercase
// ASCII letters, digits and hyphens. Neither can hold a colon, a dot or an
// '@', so a federated principal is read by cutting its first three colons
// and keeping whatever follows as the value.
func CheckSlug(kind, value string) error {
	if value == "" || len(value) > maxSlugBytes {
		return fmt.Errorf("%w: %s must contain 1 to %d characters", ErrInvalidPrincipal, kind, maxSlugBytes)
	}
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			continue
		}
		return fmt.Errorf("%w: %s must contain only lowercase letters, digits and hyphens", ErrInvalidPrincipal, kind)
	}
	return nil
}

// CheckCriterionValue validates the value half of a federated principal. It
// is matched literally against a rendered attribute, so it may contain a
// slash, a colon, an '@' or a percent sign.
func CheckCriterionValue(value string) error {
	switch {
	case value == "" || len(value) > maxCriterionValueBytes:
		return fmt.Errorf("%w: value must contain 1 to %d bytes", ErrInvalidPrincipal, maxCriterionValueBytes)
	case !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl):
		return fmt.Errorf("%w: value must be text without control characters", ErrInvalidPrincipal)
	}
	return nil
}

// ParsePrincipal reads a principal in its wire form: a bare account id, a
// "sa:" service account id, or a "fed:" federated identity criterion.
func ParsePrincipal(raw string) (Principal, error) {
	switch {
	case raw == "":
		return Principal{}, fmt.Errorf("%w: a principal is required", ErrInvalidPrincipal)
	case strings.HasPrefix(raw, ServicePrefix):
		id := strings.TrimPrefix(raw, ServicePrefix)
		if err := CheckIdentityID(id); err != nil {
			return Principal{}, fmt.Errorf("%w: %s", ErrInvalidPrincipal, err)
		}
		return Principal{Kind: PrincipalService, ID: id}, nil
	case strings.HasPrefix(raw, FederationPrefix):
		return parseFederationPrincipal(raw)
	default:
		if err := CheckIdentityID(raw); err != nil {
			return Principal{}, fmt.Errorf("%w: %s", ErrInvalidPrincipal, err)
		}
		return Principal{Kind: PrincipalUser, ID: raw}, nil
	}
}

// parseFederationPrincipal reads "fed:<federation>:<attribute>:<value>".
// Only the first three colons delimit; the value is the literal remainder.
// The attribute may be "subject", which targets one exact caller identity.
func parseFederationPrincipal(raw string) (Principal, error) {
	parts := strings.SplitN(raw, ":", 4)
	if len(parts) != 4 {
		return Principal{}, fmt.Errorf("%w: a federated principal is fed:<federation>:<attribute>:<value>", ErrInvalidPrincipal)
	}
	principal := Principal{Kind: PrincipalFederation, ID: parts[1], Attribute: parts[2], Value: parts[3]}
	if err := CheckSlug("federation id", principal.ID); err != nil {
		return Principal{}, err
	}
	if err := CheckSlug("attribute name", principal.Attribute); err != nil {
		return Principal{}, err
	}
	if err := CheckCriterionValue(principal.Value); err != nil {
		return Principal{}, err
	}
	return principal, nil
}
