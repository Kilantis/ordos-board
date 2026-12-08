package discussion_test

import (
	"strings"
	"testing"

	"code.kilantis.com/ordos-board/internal/discussion"
)

func TestTopicIsNamedByItsFirstMessage(t *testing.T) {
	if got := discussion.TitleOf("  I want a place   to explore ideas\nbefore they become work  "); got != "I want a place to explore ideas before they become work" {
		t.Errorf("a topic named by its first message reads %q", got)
	}
	if got := discussion.TitleOf("   "); got != "New conversation" {
		t.Errorf("a topic started with nothing is named %q", got)
	}
	long := discussion.TitleOf("word word word word word word word word word word word word word word")
	if len([]rune(long)) > 64 {
		t.Errorf("a title of %d characters was made from a long message", len([]rune(long)))
	}
}

func TestDerivedTitleIsAValidTitle(t *testing.T) {
	for name, message := range map[string]string{
		"multibyte letters": strings.Repeat("😀", 64),
		"word at the limit": strings.Repeat("a", 63) + " b",
	} {
		t.Run(name, func(t *testing.T) {
			title := discussion.TitleOf(message)
			if err := discussion.CheckTitle(title); err != nil {
				t.Fatalf("derived title %q: %v", title, err)
			}
			if strings.TrimSpace(title) != title {
				t.Fatalf("derived title %q has surrounding space", title)
			}
		})
	}
}
