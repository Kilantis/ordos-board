// Package proof validates and summarizes immutable reports recorded by ordos.
// The original document is stored and returned unchanged.
package proof

import (
	"encoding/json"
	"fmt"
	"time"

	"code.kilantis.com/ordos-board/internal/validate"
)

// Verdict summarizes the scenario results reported by the producer.
type Verdict string

const (
	Passed      Verdict = "passed"
	Failed      Verdict = "failed"
	Interrupted Verdict = "interrupted"
	Incomplete  Verdict = "incomplete"
)

// Scenarios counts results and distinct entry channels.
type Scenarios struct {
	Passed      int `json:"passed"`
	Failed      int `json:"failed"`
	Skipped     int `json:"skipped"`
	Interrupted int `json:"interrupted"`
	Surfaces    int `json:"surfaces"`
}

// Proof describes an intent's current report. ID identifies the filing;
// Intent identifies the work. A new filing replaces the report.
type Proof struct {
	ID        string    `json:"id"`
	Intent    string    `json:"intent"`
	Title     string    `json:"title"`
	Verdict   Verdict   `json:"verdict"`
	Run       int       `json:"run,omitempty"`
	Scenarios Scenarios `json:"scenarios"`
	Recorded  time.Time `json:"recorded"`
	Size      int64     `json:"-"`
}

// MaxDocumentBytes bounds the JSON document read in memory. Media is stored separately.
const MaxDocumentBytes = 4 * 1024 * 1024

// Recording contains the fields needed to validate and summarize a proof.
// The original document, including extension data, is stored unchanged.
type Recording struct {
	Intent   string    `json:"id"`
	Title    string    `json:"title"`
	Summary  string    `json:"summary,omitempty"`
	Sections []Section `json:"sections"`
	// Run is optional execution context, independent of the document format.
	Run int `json:"run,omitempty"`
}

type Section struct {
	Body      string          `json:"body,omitempty"`
	Type      string          `json:"type"`
	Title     string          `json:"title"`
	Surface   string          `json:"surface,omitempty"`
	Scenarios []Scenario      `json:"scenarios,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

type Scenario struct {
	Test     string   `json:"test,omitempty"`
	Criteria []string `json:"criteria,omitempty"`
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Status   string   `json:"status"`
	Steps    []Step   `json:"steps"`
}

type Step struct {
	Type   string                     `json:"type"`
	Title  string                     `json:"title"`
	Status string                     `json:"status,omitempty"`
	Data   map[string]json.RawMessage `json:"data"`
}

func Read(document []byte) (Recording, error) {
	var recording Recording
	if len(document) == 0 || len(document) > MaxDocumentBytes {
		return recording, &validate.Errors{Fields: []validate.FieldError{{Field: "document", Want: fmt.Sprintf("1 to %d bytes", MaxDocumentBytes), Got: "empty or oversized"}}}
	}
	if err := json.Unmarshal(document, &recording); err != nil {
		return recording, &validate.Errors{Fields: []validate.FieldError{{Field: "document", Want: "a proof JSON object", Got: "malformed or incompatible JSON"}}}
	}
	return recording, recording.Check()
}

func validStatus(status string) bool {
	switch status {
	case "passed", "failed", "interrupted", "skipped":
		return true
	}
	return false
}

func (r Recording) Check() error {
	var faults validate.Errors
	if r.Intent == "" {
		faults.Add("document.id", "an intent identifier", "empty")
	}
	if r.Title == "" || len(r.Title) > 500 {
		faults.Add("document.title", "1 to 500 bytes", validate.Quote(r.Title))
	}
	if r.Sections == nil {
		faults.Add("document.sections", "a section list", "missing")
	}
	seen := map[string]bool{}
	for i, section := range r.Sections {
		at := fmt.Sprintf("document.sections[%d]", i)
		if section.Type == "" || section.Title == "" {
			faults.Add(at, "a type and title", "missing")
		}
		if section.Type != "scenarios" && len(section.Scenarios) > 0 {
			faults.Add(at, "scenarios in a scenarios section", section.Type)
		}
		if section.Type == "scenarios" && section.Scenarios == nil {
			faults.Add(at+".scenarios", "a scenario list", "missing")
		}
		checkChanges(&faults, at, section)
		if section.Type == "scenarios" && section.Surface == "" {
			faults.Add(at+".surface", "the entry channel", "empty")
		}
		for j, scenario := range section.Scenarios {
			where := fmt.Sprintf("%s.scenarios[%d]", at, j)
			if scenario.ID == "" || seen[scenario.ID] {
				faults.Add(where+".id", "a unique scenario identifier", scenario.ID)
			}
			seen[scenario.ID] = true
			if scenario.Title == "" {
				faults.Add(where+".title", "a title", "empty")
			}
			if !validStatus(scenario.Status) {
				faults.Add(where+".status", "passed, failed, interrupted or skipped", scenario.Status)
			}
			if scenario.Steps == nil {
				faults.Add(where+".steps", "a step list", "missing")
			}
			if scenario.Status == "passed" && len(scenario.Steps) == 0 {
				faults.Add(where+".steps", "recorded steps for a passed scenario", "empty")
			}
			for k, step := range scenario.Steps {
				field := fmt.Sprintf("%s.steps[%d]", where, k)
				if step.Type == "" || step.Title == "" || step.Data == nil {
					faults.Add(field, "a type, title and data object", "missing")
				}
				checkStepData(&faults, field, step)
				if step.Status != "" && !validStatus(step.Status) {
					faults.Add(field+".status", "a result status", step.Status)
				}
				if scenario.Status == "passed" && step.Status != "" && step.Status != "passed" {
					faults.Add(field+".status", "passed within a passed scenario", step.Status)
				}
			}
		}
	}
	return faults.Err()
}

// Summarize uses recorded results, never a sentence or an HTTP status code.
func (r Recording) Summarize() (Scenarios, Verdict) {
	var counted Scenarios
	kinds := map[string]bool{}
	for _, section := range r.Sections {
		for _, scenario := range section.Scenarios {
			kinds[section.Surface] = true
			switch scenario.Status {
			case "passed":
				counted.Passed++
			case "failed":
				counted.Failed++
			case "interrupted":
				counted.Interrupted++
			case "skipped":
				counted.Skipped++
			}
		}
	}
	counted.Surfaces = len(kinds)
	switch {
	case counted.Failed > 0:
		return counted, Failed
	case counted.Interrupted > 0:
		return counted, Interrupted
	case counted.Skipped > 0 || counted.Passed == 0:
		return counted, Incomplete
	default:
		return counted, Passed
	}
}
