package access

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Templates combine literal text and {{claim/path}} placeholders.
const maxTemplateBytes = 512

// CheckTemplate requires a valid template referencing at least one claim.
func CheckTemplate(what, template string) error {
	if len(template) > maxTemplateBytes {
		return fmt.Errorf("%w: %s must contain at most %d bytes", ErrInvalidIdentity, what, maxTemplateBytes)
	}
	if !utf8.ValidString(template) || strings.ContainsFunc(template, unicode.IsControl) {
		return fmt.Errorf("%w: %s must be text without control characters", ErrInvalidIdentity, what)
	}
	_, err := ExpandTemplate(what, template, func(string) (string, error) { return "", nil })
	return err
}

// ExpandTemplate walks a template once, replacing each placeholder with what
// resolve returns for its claim path. Validation and verification share this
// walk, so both accept exactly the same templates.
func ExpandTemplate(what, template string, resolve func(path string) (string, error)) (string, error) {
	var out strings.Builder
	placeholders := 0
	checkLength := func() error {
		if out.Len() > maxCriterionValueBytes {
			return fmt.Errorf("%w: %s renders more than %d bytes", ErrInvalidIdentity, what, maxCriterionValueBytes)
		}
		return nil
	}
	for rest := template; ; {
		before, after, found := strings.Cut(rest, "{{")
		out.WriteString(before)
		if err := checkLength(); err != nil {
			return "", err
		}
		if !found {
			break
		}
		path, remainder, closed := strings.Cut(after, "}}")
		if !closed {
			return "", fmt.Errorf("%w: %s has an unterminated {{ placeholder", ErrInvalidIdentity, what)
		}
		if err := checkClaimPath(what, path); err != nil {
			return "", err
		}
		value, err := resolve(path)
		if err != nil {
			return "", err
		}
		out.WriteString(value)
		if err := checkLength(); err != nil {
			return "", err
		}
		placeholders++
		rest = remainder
	}
	if placeholders == 0 {
		return "", fmt.Errorf("%w: %s must reference at least one claim, as in {{sub}}", ErrInvalidIdentity, what)
	}
	return out.String(), nil
}

func checkClaimPath(what, path string) error {
	if path == "" {
		return fmt.Errorf("%w: %s has a placeholder naming no claim", ErrInvalidIdentity, what)
	}
	if strings.ContainsAny(path, "{}") {
		return fmt.Errorf("%w: %s has a placeholder with a stray brace", ErrInvalidIdentity, what)
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" {
			return fmt.Errorf("%w: %s has a claim path with an empty segment: {{%s}}", ErrInvalidIdentity, what, path)
		}
	}
	return nil
}
