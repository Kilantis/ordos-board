// Package validate collects field errors for domain validation and HTTP responses.
package validate

import (
	"fmt"
	"strings"
)

// FieldError describes one invalid field. Field uses a request path such as
// "statuses[2].group".
type FieldError struct {
	Field string
	Want  string
	Got   string
}

func (f FieldError) Error() string {
	return fmt.Sprintf("field %s: want %s, got %s", f.Field, f.Want, f.Got)
}

// Errors collects validation failures so a form can report them in one response.
// Use Err when returning it as an error: an empty collection means success.
type Errors struct {
	Fields []FieldError
}

func (e *Errors) Add(field, want, got string) {
	e.Fields = append(e.Fields, FieldError{Field: field, Want: want, Got: got})
}

func (e *Errors) Addf(field, want, format string, args ...any) {
	e.Add(field, want, fmt.Sprintf(format, args...))
}

func (e *Errors) Err() error {
	if len(e.Fields) == 0 {
		return nil
	}
	return e
}

func (e *Errors) Error() string {
	if len(e.Fields) == 0 {
		return "invalid request"
	}
	messages := make([]string, 0, len(e.Fields))
	for _, field := range e.Fields {
		messages = append(messages, field.Error())
	}
	return strings.Join(messages, "; ")
}

// Quote presents an observed value for a diagnostic, bounding untrusted text
// so an error message cannot repeat an arbitrarily long input.
func Quote(value string) string {
	const most = 64
	if value == "" {
		return "nothing"
	}
	if len(value) > most {
		end := most
		for end > 0 && value[end]&0xC0 == 0x80 {
			end--
		}
		return fmt.Sprintf("%q…", value[:end])
	}
	return fmt.Sprintf("%q", value)
}

// At builds a field path such as "statuses[2].group".
func At(parts ...string) string { return strings.Join(parts, ".") }

// Index builds a field path element such as "states[2]".
func Index(field string, at int) string { return fmt.Sprintf("%s[%d]", field, at) }
