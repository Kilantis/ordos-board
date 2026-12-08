package access

import (
	"fmt"
	"slices"
)

// An Attribute names one value an IAM binding can require, and the template
// that renders it from a verified token's claims.
type Attribute struct {
	// Name is how a binding's principal refers to this attribute. It is a
	// slug, and never "subject", which identifies the caller itself.
	Name string `json:"name"`
	// Value is a claim template, such as {{repository}}:{{ref}}.
	Value string `json:"value"`
}

// Subject renders the identity of a federated caller: the value that tells
// two callers of the same federation apart.
type Subject struct {
	Value string `json:"value"`
}

// AttributeMapping is a federation's whole claim-to-value configuration.
type AttributeMapping struct {
	Attributes []Attribute `json:"attributes"`
	Subject    Subject     `json:"subject"`
}

// maxFederationAttributes bounds how many attributes one federation maps.
const maxFederationAttributes = 50

// Check validates the identity template and every named attribute.
func (m AttributeMapping) Check() error {
	if len(m.Attributes) > maxFederationAttributes {
		return fmt.Errorf("%w: at most %d mapped attributes", ErrInvalidIdentity, maxFederationAttributes)
	}
	seen := make(map[string]bool, len(m.Attributes))
	for _, attribute := range m.Attributes {
		if err := CheckSlug("attribute name", attribute.Name); err != nil {
			return fmt.Errorf("%w: %s", ErrInvalidIdentity, err)
		}
		if attribute.Name == SubjectAttribute {
			return fmt.Errorf("%w: attribute name %q is reserved for the caller's identity", ErrInvalidIdentity, SubjectAttribute)
		}
		if seen[attribute.Name] {
			return fmt.Errorf("%w: attribute %q is repeated", ErrInvalidIdentity, attribute.Name)
		}
		seen[attribute.Name] = true
		if err := CheckTemplate("attribute "+attribute.Name, attribute.Value); err != nil {
			return err
		}
	}
	return CheckTemplate("subject", m.Subject.Value)
}

// AttributeNames returns the mapping's declared attribute names, for
// validating a binding against it.
func (m AttributeMapping) AttributeNames() []string {
	names := make([]string, len(m.Attributes))
	for i, attribute := range m.Attributes {
		names[i] = attribute.Name
	}
	return names
}

// CheckGrantAttribute validates that a grant requires an attribute this
// federation actually declares, or "subject", which every federation
// renders.
func (m AttributeMapping) CheckGrantAttribute(attribute string) error {
	if attribute == SubjectAttribute {
		return nil
	}
	if !slices.Contains(m.AttributeNames(), attribute) {
		return fmt.Errorf("%w: attribute %q is not declared by this federation", ErrInvalidPrincipal, attribute)
	}
	return nil
}
