// Package discussion defines comments, brainstorming topics and attachments.
// Comments on a proof belong to its intent’s conversation and retain the proof ID.
package discussion

import (
	"fmt"
	"time"
	"unicode/utf8"

	"code.kilantis.com/ordos-board/internal/access"
	"code.kilantis.com/ordos-board/internal/validate"
)

// Thread identifies the intent or topic a conversation belongs to.
type Thread struct {
	// About is the kind of thing being discussed.
	About ThreadKind `json:"about"`
	// ID is the intent or topic the conversation belongs to.
	ID string `json:"id"`
}

// ThreadKind separates the two things a conversation can be about.
type ThreadKind string

const (
	// OfIntent is the conversation about one unit of work. A comment written
	// from a recorded proof joins it.
	OfIntent ThreadKind = "intent"

	// OfTopic is a brainstorm: a conversation that belongs to no intent.
	OfTopic ThreadKind = "topic"
)

// Valid reports whether the kind is one a conversation can hang on.
func (k ThreadKind) Valid() bool { return k == OfIntent || k == OfTopic }

// Author records the account ID, kind and display name at the time of writing.
type Author struct {
	Account string      `json:"account"`
	Name    string      `json:"name"`
	Kind    access.Kind `json:"kind"`
}

// A Comment is one message in a conversation.
type Comment struct {
	ID     string `json:"id"`
	Thread Thread `json:"thread"`
	Author Author `json:"author"`
	Text   string `json:"text"`
	// Context names the proof a comment was written from, when it was written
	// from one. The conversation is the intent's either way.
	Context string `json:"context,omitempty"`
	// Step is the workflow step that produced an automated comment.
	Step string `json:"step,omitempty"`
	// Note is a short delivery or execution summary shown with the comment.
	Note string `json:"note,omitempty"`
	// Files are the attachments, as metadata. The bytes are in the file store.
	Files []File    `json:"files,omitempty"`
	At    time.Time `json:"at"`
	// Edited is when the text was last changed, absent when it never was.
	Edited *time.Time `json:"edited,omitempty"`
}

// A Topic is a brainstorm: a conversation that is not about one intent. It is
// created by its first message, which is also what names it.
type Topic struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Archived bool      `json:"archived"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
	// Comments is how many messages the topic holds.
	Comments int `json:"comments"`
}

// A File is an attachment's metadata. The bytes live in the object store, under
// a key the board chose: a caller's filename never becomes a storage address.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Size is the stored size in bytes.
	Size int64 `json:"bytes"`
	// Type is the media type the board serves the file with.
	Type    string    `json:"type,omitempty"`
	Owner   string    `json:"owner,omitempty"`
	Created time.Time `json:"created,omitempty"`
}

// The limits below bound one message, one topic title and one attachment name.
const (
	MaxTextBytes       = 20000
	MaxTitleBytes      = 200
	MaxContextBytes    = 200
	MaxFilesPerComment = 20
	MaxFileNameBytes   = 255
)

// CheckText validates a nonempty comment and its size.
func CheckText(text string) error {
	if text == "" || len(text) > MaxTextBytes {
		return &validate.Errors{Fields: []validate.FieldError{{
			Field: "text",
			Want:  fmt.Sprintf("a message of 1 to %d bytes", MaxTextBytes),
			Got:   validate.Quote(text),
		}}}
	}
	return nil
}

// CheckTitle reports whether a topic's title can be stored.
func CheckTitle(title string) error {
	if title == "" || len(title) > MaxTitleBytes {
		return &validate.Errors{Fields: []validate.FieldError{{
			Field: "title",
			Want:  fmt.Sprintf("a title of 1 to %d bytes", MaxTitleBytes),
			Got:   validate.Quote(title),
		}}}
	}
	return nil
}

// TitleOf derives a topic title from its first message.
func TitleOf(message string) string {
	const most = 64
	title := make([]rune, 0, most)
	space := false
	bytes := 0
	for _, letter := range message {
		if letter == ' ' || letter == '\t' || letter == '\n' || letter == '\r' {
			space = len(title) > 0
			continue
		}
		runes, size := 1, utf8.RuneLen(letter)
		if space {
			runes, size = runes+1, size+1
		}
		if len(title)+runes > most || bytes+size > MaxTitleBytes {
			break
		}
		if space {
			title = append(title, ' ')
			space = false
		}
		title = append(title, letter)
		bytes += size
	}
	if len(title) == 0 {
		return "New conversation"
	}
	return string(title)
}
