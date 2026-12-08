package federation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"code.kilantis.com/ordos-board/internal/access"
)

// maxClaimBytes and maxClaimDepth bound the work an external, untrusted claim
// body can ask this server to do.
const (
	maxClaimBytes = 16 * 1024
	maxClaimDepth = 16
)

// decodeClaims preserves numeric identities and rejects duplicate or deeply nested claims.
func decodeClaims(payload []byte) (map[string]any, error) {
	if len(payload) > maxClaimBytes {
		return nil, fmt.Errorf("claim body exceeds %d bytes", maxClaimBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var claims map[string]any
	if err := decoder.Decode(&claims); err != nil {
		return nil, fmt.Errorf("invalid claim body: %w", err)
	}
	if claims == nil {
		return nil, fmt.Errorf("claim body must be a JSON object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("trailing data after claim body")
	}
	if err := rejectDuplicateKeys(json.NewDecoder(bytes.NewReader(payload)), 0); err != nil {
		return nil, err
	}
	return claims, nil
}

// rejectDuplicateKeys walks the same bytes token by token, refusing a JSON
// object that names one field twice and a document nested beyond the bound.
func rejectDuplicateKeys(decoder *json.Decoder, depth int) error {
	if depth > maxClaimDepth {
		return fmt.Errorf("claim body nesting exceeds %d levels", maxClaimDepth)
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	opening, nested := token.(json.Delim)
	if !nested {
		return nil
	}
	seen := map[string]bool{}
	for decoder.More() {
		if opening == '{' {
			nameToken, err := decoder.Token()
			if err != nil {
				return err
			}
			name, ok := nameToken.(string)
			if !ok {
				return fmt.Errorf("invalid claim body")
			}
			if seen[name] {
				return fmt.Errorf("duplicate claim %q", name)
			}
			seen[name] = true
		}
		if err := rejectDuplicateKeys(decoder, depth+1); err != nil {
			return err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	return nil
}

// resolvePointer evaluates an RFC 6901 JSON Pointer against a decoded claim
// tree. An empty pointer addresses the whole document.
func resolvePointer(root any, pointer string) (any, bool) {
	if pointer == "" {
		return root, true
	}
	if pointer[0] != '/' {
		return nil, false
	}
	current := root
	for _, token := range strings.Split(pointer[1:], "/") {
		token = strings.NewReplacer("~1", "/", "~0", "~").Replace(token)
		switch value := current.(type) {
		case map[string]any:
			next, exists := value[token]
			if !exists {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || index >= len(value) || strconv.Itoa(index) != token {
				return nil, false
			}
			current = value[index]
		default:
			return nil, false
		}
	}
	return current, true
}

// claimString converts a resolved claim value to the string form an
// attribute or the subject aggregate uses. Only string, number and bool
// resolve; anything else (an object, an array, null) fails closed.
func claimString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case bool:
		return strconv.FormatBool(v), true
	case json.Number:
		return v.String(), true
	default:
		return "", false
	}
}

// renderTemplate resolves one configured template against the verified
// claims. A missing or non-scalar claim fails the whole token closed: an
// external identity is never partially resolved, and never falls back to an
// empty value.
func renderTemplate(what, template string, claims map[string]any) (string, error) {
	rendered, err := access.ExpandTemplate(what, template, func(path string) (string, error) {
		value, ok := resolvePointer(claims, "/"+path)
		if !ok {
			return "", fmt.Errorf("%s: claim {{%s}} is missing", what, path)
		}
		text, ok := claimString(value)
		if !ok {
			return "", fmt.Errorf("%s: claim {{%s}} is not a string, number or bool", what, path)
		}
		return text, nil
	})
	if err != nil {
		return "", err
	}
	if err := access.CheckCriterionValue(rendered); err != nil {
		return "", fmt.Errorf("%s: %w", what, err)
	}
	return rendered, nil
}

// resolveIdentity renders the federation's identity and every declared
// attribute. The identity is also exposed as the reserved "subject"
// attribute, which a binding may require to target one exact caller; no
// mapped attribute can be named "subject", so it cannot be shadowed.
func resolveIdentity(claims map[string]any, mapping access.AttributeMapping) (map[string]string, string, error) {
	resolved := make(map[string]string, len(mapping.Attributes)+1)
	for _, attribute := range mapping.Attributes {
		value, err := renderTemplate("attribute "+attribute.Name, attribute.Value, claims)
		if err != nil {
			return nil, "", err
		}
		resolved[attribute.Name] = value
	}
	subject, err := renderTemplate("subject", mapping.Subject.Value, claims)
	if err != nil {
		return nil, "", err
	}
	resolved[access.SubjectAttribute] = subject
	return resolved, subject, nil
}
