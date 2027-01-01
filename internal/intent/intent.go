// Package intent defines work items, their documents, priorities, dependencies
// and reported runs. An intent may exist before its document; Written reports
// whether one has been supplied.
package intent

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"

	"code.kilantis.com/ordos-board/internal/validate"
)

// criteriaSection identifies acceptance criteria within the document.
const criteriaSection = "criteria"

// Section contains prose, list items or structured data. Type identifies its
// purpose independently of the displayed title.
type Section struct {
	Type  string         `json:"type,omitempty"`
	Data  map[string]any `json:"data,omitempty"`
	Title string         `json:"title"`
	Body  string         `json:"body,omitempty"`
	Items []string       `json:"items,omitempty"`
	// Open marks a section holding a question nobody has answered yet.
	Open bool `json:"open,omitempty"`
}

// UnmarshalJSON keeps arbitrary numbers in section data exact across reads and edits.
func (s *Section) UnmarshalJSON(data []byte) error {
	type section Section
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode((*section)(s))
}

// A Point is a titled paragraph of the summary shown above the document.
type Point struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// A Fact is a labelled value about the work, such as the branch it is on or
// the intent it comes after. The set varies by workflow, so it is a list of
// labelled values rather than named columns.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// An Intent is one unit of work.
type Intent struct {
	Closed   bool  `json:"closed"`
	Position int64 `json:"position"`
	// ID is the product identifier people read and type, such as ORD-42.
	ID string `json:"id"`
	// Title is the one line the roadmap shows.
	Title string `json:"title"`
	// Want is the short description under the title: what somebody wants.
	Want string `json:"want"`
	// State is the key of a configured process state.
	State string `json:"state"`
	// Short introduces the document.
	Short string `json:"short,omitempty"`
	// Points, Document and Facts are the written intent. They are empty until
	// somebody or ordos writes it.
	Points   []Point   `json:"points,omitempty"`
	Document []Section `json:"document,omitempty"`
	Facts    []Fact    `json:"facts,omitempty"`
	// WrittenBy names whoever wrote the document, and Published is when.
	WrittenBy string     `json:"writtenBy,omitempty"`
	Published *time.Time `json:"published,omitempty"`
	// Created, Updated and Moved are when the intent appeared, when anything
	// about it last changed, and when it last changed state. The roadmap shows
	// Moved; a browser refresh compares Updated.
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Moved   time.Time `json:"moved"`
}

// ETag identifies the document fields. The state, the priority and the
// dependencies do not change it.
func (i Intent) ETag() string {
	data, err := json.Marshal([]any{i.ID, i.Title, i.Want, i.Short, i.Points, i.Document, i.Facts, i.WrittenBy})
	if err != nil {
		return ""
	}
	return fmt.Sprintf(`"%x"`, sha256.Sum256(data))
}

// Written reports whether the intent has a document. An intent with none is an
// idea on the roadmap waiting to be written.
func (i Intent) Written() bool { return len(i.Document) > 0 }

// Criteria returns the acceptance criteria: the items of the document's
// criteria section, and nothing when the document has none.
func (i Intent) Criteria() []string {
	for _, section := range i.Document {
		if section.Type == criteriaSection {
			return section.Items
		}
	}
	return nil
}

// Question returns the intent's unresolved question: the body of the first
// section marked open. It is empty when nothing is open.
func (i Intent) Question() string {
	for _, section := range i.Document {
		if section.Open && section.Body != "" {
			return section.Body
		}
	}
	return ""
}

// Size limits for intent fields and encoded documents.
const (
	MaxIDBytes       = 64
	MaxTitleBytes    = 200
	MaxTextBytes     = 4000
	MaxSections      = 100
	MaxItemsPerList  = 200
	MaxFacts         = 100
	MaxDocumentBytes = 200 * 1024
)

// Check reports everything wrong with an intent, apart from its state: whether
// a state exists is the process's rule, not this package's.
func (i Intent) Check() error {
	var faults validate.Errors
	if !isIdentifier(i.ID) {
		faults.Add("id", fmt.Sprintf("1 to %d letters, digits, underscores, dashes or dots", MaxIDBytes), validate.Quote(i.ID))
	}
	if i.Title == "" || len(i.Title) > MaxTitleBytes {
		faults.Add("title", fmt.Sprintf("a title of 1 to %d bytes", MaxTitleBytes), validate.Quote(i.Title))
	}
	checkText(&faults, "want", i.Want, MaxTextBytes)
	checkText(&faults, "short", i.Short, MaxTextBytes)
	checkText(&faults, "writtenBy", i.WrittenBy, MaxTitleBytes)
	if len(i.Document) > MaxSections {
		faults.Addf("document", fmt.Sprintf("at most %d sections", MaxSections), "%d", len(i.Document))
	}
	for at, section := range i.Document {
		where := validate.Index("document", at)
		if section.Title == "" || len(section.Title) > MaxTitleBytes {
			faults.Add(validate.At(where, "title"), fmt.Sprintf("a title of 1 to %d bytes", MaxTitleBytes), validate.Quote(section.Title))
		}
		checkText(&faults, validate.At(where, "body"), section.Body, MaxTextBytes)
		if len(section.Items) > MaxItemsPerList {
			faults.Addf(validate.At(where, "items"), fmt.Sprintf("at most %d items", MaxItemsPerList), "%d", len(section.Items))
		}
		for item, text := range section.Items {
			checkText(&faults, validate.Index(validate.At(where, "items"), item), text, MaxTextBytes)
		}
	}
	if len(i.Points) > MaxSections {
		faults.Addf("points", fmt.Sprintf("at most %d points", MaxSections), "%d", len(i.Points))
	}
	for at, point := range i.Points {
		where := validate.Index("points", at)
		if point.Title == "" || len(point.Title) > MaxTitleBytes {
			faults.Add(validate.At(where, "title"), fmt.Sprintf("a title of 1 to %d bytes", MaxTitleBytes), validate.Quote(point.Title))
		}
		checkText(&faults, validate.At(where, "body"), point.Body, MaxTextBytes)
	}
	if len(i.Facts) > MaxFacts {
		faults.Addf("facts", fmt.Sprintf("at most %d facts", MaxFacts), "%d", len(i.Facts))
	}
	for at, fact := range i.Facts {
		where := validate.Index("facts", at)
		if fact.Label == "" || len(fact.Label) > MaxTitleBytes {
			faults.Add(validate.At(where, "label"), fmt.Sprintf("a label of 1 to %d bytes", MaxTitleBytes), validate.Quote(fact.Label))
		}
		checkText(&faults, validate.At(where, "value"), fact.Value, MaxTextBytes)
	}
	return faults.Err()
}

// checkText bounds one piece of prose.
func checkText(faults *validate.Errors, field, text string, most int) {
	if len(text) > most {
		faults.Addf(field, fmt.Sprintf("at most %d bytes", most), "%d bytes", len(text))
	}
}

// isIdentifier accepts the product identifiers people write, such as ORD-42 or
// ordos-board.7. The identifier travels in a URL, so it stays to unreserved characters.
func isIdentifier(id string) bool {
	if id == "" || len(id) > MaxIDBytes {
		return false
	}
	for i := range len(id) {
		letter := id[i]
		switch {
		case letter >= 'a' && letter <= 'z', letter >= 'A' && letter <= 'Z',
			letter >= '0' && letter <= '9', letter == '-', letter == '_', letter == '.':
		default:
			return false
		}
	}
	return true
}
