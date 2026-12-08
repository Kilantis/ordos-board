// Package process defines and validates workflow states.
// Intents reference stable state keys; names are display labels.
package process

import (
	"fmt"
	"time"

	"code.kilantis.com/ordos-board/internal/validate"
)

// A State is one configured state of the process.
type State struct {
	// Key identifies the state for as long as it exists. Intents reference it,
	// so renaming a state changes what people read and nothing else.
	Key string `json:"key"`
	// Name is what the installation calls this state.
	Name string `json:"name"`
	// Note explains the state where the process is displayed.
	Note string `json:"note,omitempty"`
	// Outside marks a state that is not part of the ordinary sequence, such as
	// one work is parked in. Screens list those separately.
	Outside bool `json:"outside"`
}

// A Definition contains the ordered states and those outside the sequence.
type Definition struct {
	// States are in the order the process declares. Those marked Outside are
	// not part of the sequence and keep their position only for stable display.
	States []State `json:"states"`
	// UpdatedAt is when the process was last changed.
	UpdatedAt time.Time `json:"updatedAt"`
}

// State returns the configured state with this key.
func (d Definition) State(key string) (State, bool) {
	for _, state := range d.States {
		if state.Key == key {
			return state, true
		}
	}
	return State{}, false
}

// Initial returns the state a new intent starts in: the first of the sequence.
func (d Definition) Initial() (State, bool) {
	for _, state := range d.States {
		if !state.Outside {
			return state, true
		}
	}
	return State{}, false
}

// maxKeyBytes and maxTextBytes bound what an installation can configure, so a
// state key stays usable in a URL and a note stays readable on the screen that
// shows the process.
const (
	maxKeyBytes  = 64
	maxNameBytes = 120
	maxNoteBytes = 500
)

// Check reports everything wrong with a definition. A process with no sequence
// is refused: intents would have nowhere to start.
func (d Definition) Check() error {
	var faults validate.Errors
	keys, names, sequence := map[string]bool{}, map[string]bool{}, 0
	for i, state := range d.States {
		where := validate.Index("states", i)
		if !isKey(state.Key) {
			faults.Add(validate.At(where, "key"),
				fmt.Sprintf("1 to %d lowercase letters, digits or dashes", maxKeyBytes), validate.Quote(state.Key))
		}
		if keys[state.Key] {
			faults.Add(validate.At(where, "key"), "a key used once", validate.Quote(state.Key))
		}
		keys[state.Key] = true
		if state.Name == "" || len(state.Name) > maxNameBytes {
			faults.Add(validate.At(where, "name"),
				fmt.Sprintf("a name of 1 to %d bytes", maxNameBytes), validate.Quote(state.Name))
		}
		if names[state.Name] {
			faults.Add(validate.At(where, "name"), "a name used once", validate.Quote(state.Name))
		}
		names[state.Name] = true

		if len(state.Note) > maxNoteBytes {
			faults.Addf(validate.At(where, "note"),
				fmt.Sprintf("at most %d bytes", maxNoteBytes), "%d bytes", len(state.Note))
		}
		if !state.Outside {
			sequence++
		}
	}
	if sequence == 0 {
		faults.Add("states", "at least one state in the sequence", "none")
	}
	return faults.Err()
}

// isKey accepts the identifiers a state key may use: lowercase letters, digits
// and dashes. They appear in URLs and in stored references.
func isKey(key string) bool {
	if key == "" || len(key) > maxKeyBytes || key[0] == '-' || key[len(key)-1] == '-' {
		return false
	}
	for i := range len(key) {
		letter := key[i]
		switch {
		case letter >= 'a' && letter <= 'z', letter >= '0' && letter <= '9', letter == '-':
		default:
			return false
		}
	}
	return true
}
