package access_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"code.kilantis.com/ordos-board/internal/access"
)

// expand resolves every placeholder to its own path, which is enough to
// exercise the walk itself; claim lookup is covered in internal/federation.
func expand(t *testing.T, template string) (string, error) {
	t.Helper()
	return access.ExpandTemplate("subject", template, func(path string) (string, error) { return "<" + path + ">", nil })
}

func TestExpandTemplateKeepsLiteralTextAroundPlaceholders(t *testing.T) {
	cases := map[string]string{
		"{{sub}}":                "<sub>",
		"{{repository}}:{{ref}}": "<repository>:<ref>",
		"gh_{{owner}}/{{repo}}":  "gh_<owner>/<repo>",
		"{{actor/login}}":        "<actor/login>",
		"{{groups/0}}":           "<groups/0>",
	}
	for template, want := range cases {
		got, err := expand(t, template)
		if err != nil || got != want {
			t.Errorf("ExpandTemplate(%q) = %q, %v, want %q", template, got, err, want)
		}
	}
}

func TestCheckTemplateRefusals(t *testing.T) {
	for _, template := range []string{"", "constant", "{{sub", "{{}}", "{{a//b}}", "{{a{{b}}", strings.Repeat("{{sub}}", 200)} {
		if err := access.CheckTemplate("subject", template); !errors.Is(err, access.ErrInvalidIdentity) {
			t.Errorf("CheckTemplate(%q) = %v, want ErrInvalidIdentity", template, err)
		}
	}
}

// A hostile claim cannot make one template render an unbounded value: the
// expansion is refused as it grows, not after it is built.
func TestExpandTemplateBoundsWhatItRenders(t *testing.T) {
	huge := strings.Repeat("x", 600)
	_, err := access.ExpandTemplate("subject", "{{a}}{{b}}", func(string) (string, error) { return huge, nil })
	if err == nil {
		t.Fatal("an unbounded expansion was accepted")
	}
	if !strings.Contains(fmt.Sprint(err), "renders more than") {
		t.Errorf("error = %v, want a rendered-length refusal", err)
	}
}
