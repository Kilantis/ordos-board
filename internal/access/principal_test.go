package access_test

import (
	"errors"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

func TestParsePrincipalRoundTripsEachKind(t *testing.T) {
	for _, raw := range []string{
		"ana",
		"sa:ordos",
		"fed:github-actions:target:org/name",
		"fed:github-actions:target:org/name:refs/heads/main",
		"fed:github-actions:subject:org/name@host%2F",
	} {
		principal, err := access.ParsePrincipal(raw)
		if err != nil {
			t.Fatalf("parsing %q: %v", raw, err)
		}
		if principal.String() != raw {
			t.Errorf("parsing %q round-tripped to %q", raw, principal.String())
		}
	}
}

// The value is the literal remainder after the third colon: it needs no
// escaping and is never reordered or normalized.
func TestFederationPrincipalKeepsTheValueLiteral(t *testing.T) {
	principal, err := access.ParsePrincipal("fed:gh:path:a/b:c%d@e")
	if err != nil {
		t.Fatal(err)
	}
	if principal.ID != "gh" || principal.Attribute != "path" || principal.Value != "a/b:c%d@e" {
		t.Errorf("parsed %+v", principal)
	}
}

// Binding the rendered identity targets one exact caller; "subject" is
// reserved only against being declared as a mapped attribute.
func TestSubjectIsBindableAsAnExactIdentity(t *testing.T) {
	principal, err := access.ParsePrincipal("fed:github-actions:subject:org/name:refs/heads/main")
	if err != nil {
		t.Fatalf("an identity principal was refused: %v", err)
	}
	if principal.Kind != access.PrincipalFederation || principal.Attribute != access.SubjectAttribute {
		t.Errorf("parsed %+v", principal)
	}
}

func TestMalformedPrincipalsAreRejected(t *testing.T) {
	for _, raw := range []string{
		"",
		"fed:github-actions",
		"fed:github-actions:target",
		"fed:github-actions:target:",
		"fed:GitHub:target:value",
		"fed:github.actions:target:value",
		"fed:github-actions:tar@get:value",
		"fed:github-actions:target:with\nnewline",
	} {
		if _, err := access.ParsePrincipal(raw); !errors.Is(err, access.ErrInvalidPrincipal) {
			t.Errorf("parsing %q = %v, want ErrInvalidPrincipal", raw, err)
		}
	}
}
