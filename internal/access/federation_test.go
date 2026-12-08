package access_test

import (
	"errors"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

func mappingOf(attributes []access.Attribute, subject string) access.AttributeMapping {
	return access.AttributeMapping{Attributes: attributes, Subject: access.Subject{Value: subject}}
}

func TestAttributeMappingCheck(t *testing.T) {
	cases := []struct {
		name    string
		mapping access.AttributeMapping
		valid   bool
	}{
		{"attribute and identity templates", mappingOf([]access.Attribute{{Name: "target", Value: "{{repository}}:{{ref}}"}}, "{{sub}}"), true},
		{"nested claim path", mappingOf([]access.Attribute{{Name: "login", Value: "{{actor/login}}"}}, "{{sub}}"), true},
		{"reserved subject name", mappingOf([]access.Attribute{{Name: "subject", Value: "{{sub}}"}}, "{{sub}}"), false},
		{"uppercase attribute name", mappingOf([]access.Attribute{{Name: "Target", Value: "{{sub}}"}}, "{{sub}}"), false},
		{"duplicate attribute name", mappingOf([]access.Attribute{{Name: "team", Value: "{{team}}"}, {Name: "team", Value: "{{other}}"}}, "{{sub}}"), false},
		{"missing identity template", mappingOf(nil, ""), false},
		{"constant identity template", mappingOf(nil, "everyone"), false},
		{"unterminated placeholder", mappingOf(nil, "{{sub"), false},
		{"empty claim path", mappingOf(nil, "{{}}"), false},
	}
	for _, c := range cases {
		err := c.mapping.Check()
		if c.valid != (err == nil) {
			t.Errorf("%s: Check = %v, want valid=%v", c.name, err, c.valid)
		}
		if !c.valid && err != nil && !errors.Is(err, access.ErrInvalidIdentity) {
			t.Errorf("%s: Check = %v, want ErrInvalidIdentity", c.name, err)
		}
	}
}

func TestCheckGrantAttributeAllowsTheReservedSubject(t *testing.T) {
	mapping := mappingOf([]access.Attribute{{Name: "team", Value: "{{team}}"}}, "{{sub}}")
	if err := mapping.CheckGrantAttribute(access.SubjectAttribute); err != nil {
		t.Errorf("an identity grant was refused even though every federation renders one: %v", err)
	}
	if err := mapping.CheckGrantAttribute("team"); err != nil {
		t.Errorf("a declared attribute was refused: %v", err)
	}
}

func TestCheckGrantAttributeRejectsAnUndeclaredAttribute(t *testing.T) {
	mapping := mappingOf([]access.Attribute{{Name: "team", Value: "{{team}}"}}, "{{sub}}")
	if err := mapping.CheckGrantAttribute("env"); !errors.Is(err, access.ErrInvalidPrincipal) {
		t.Errorf("an undeclared attribute was accepted in a grant: %v", err)
	}
}
