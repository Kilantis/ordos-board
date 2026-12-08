package process_test

import (
	"errors"
	"testing"

	"code.kilantis.com/ordos-board/internal/process"
	"code.kilantis.com/ordos-board/internal/validate"
)

// definition is a small process with one state of each kind that matters here:
// entered by a person, by ordos, by the board, and one outside the sequence.
func definition() process.Definition {
	return process.Definition{

		States: []process.State{
			{Key: "written", Name: "written"},
			{Key: "coding", Name: "being coded"},
			{Key: "review", Name: "waiting for review"},
			{Key: "released", Name: "released"},
			{Key: "parked", Name: "parked", Outside: true},
		},
	}
}

func TestValidProcessIsAccepted(t *testing.T) {
	if err := definition().Check(); err != nil {
		t.Fatalf("a valid process was refused: %v", err)
	}
}

func TestProcessNeedsASequenceToStartWorkIn(t *testing.T) {
	only := definition()
	for i := range only.States {
		only.States[i].Outside = true
	}
	if err := only.Check(); err == nil {
		t.Error("a process with no sequence was accepted")
	}
	if _, ok := only.Initial(); ok {
		t.Error("a process with no sequence reported a state to start in")
	}
	if start, ok := definition().Initial(); !ok || start.Key != "written" {
		t.Errorf("new work starts in %+v, want the first state of the sequence", start)
	}
}

func TestProcessRefusesEveryFaultAtOnce(t *testing.T) {
	broken := definition()
	broken.States[0].Key = "Written State"
	broken.States[4].Name = broken.States[0].Name

	var refusal *validate.Errors
	if err := broken.Check(); !errors.As(err, &refusal) {
		t.Fatalf("got %v, want a refusal listing the faults", err)
	}
	fields := map[string]bool{}
	for _, fault := range refusal.Fields {
		fields[fault.Field] = true
	}
	for _, want := range []string{
		"states[0].key",
		"states[4].name",
	} {
		if !fields[want] {
			t.Errorf("no fault reported for %s; got %v", want, refusal.Fields)
		}
	}
}

// Keys and names identify a state to the tracker and to a person respectively.
// Two states sharing either would make one of them unreachable.
func TestStatesAreDistinct(t *testing.T) {
	repeated := definition()
	repeated.States = append(repeated.States, repeated.States[0])
	if err := repeated.Check(); err == nil {
		t.Error("a process with the same state twice was accepted")
	}
}
