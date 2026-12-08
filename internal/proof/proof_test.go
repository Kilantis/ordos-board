package proof

import (
	"encoding/json"
	"testing"
)

func document(status string) Recording {
	step := Step{Type: "api", Title: "Refuse invalid input", Status: status, Data: map[string]json.RawMessage{
		"request":  json.RawMessage(`{"method":"POST","url":"/items"}`),
		"response": json.RawMessage(`{"status":422}`),
	}}
	scenario := Scenario{ID: "create", Title: "Create", Status: status, Steps: []Step{step}}
	return Recording{Intent: "ITEM-1", Title: "Create item", Sections: []Section{{Type: "scenarios", Title: "API", Surface: "api", Scenarios: []Scenario{scenario}}}}
}

func TestSummaryUsesResultsNotHTTPStatus(t *testing.T) {
	for _, status := range []string{"passed", "failed", "interrupted", "skipped"} {
		t.Run(status, func(t *testing.T) {
			doc := document(status)
			if err := doc.Check(); err != nil {
				t.Fatal(err)
			}
			counted, verdict := doc.Summarize()
			want := map[string]Verdict{"passed": Passed, "failed": Failed, "interrupted": Interrupted, "skipped": Incomplete}[status]
			if verdict != want || counted.Surfaces != 1 {
				t.Fatalf("got %s %+v, want %s", verdict, counted, want)
			}
		})
	}
}

func TestRejectsContradictoryOrMalformedResults(t *testing.T) {
	for _, change := range []func(*Recording){
		func(r *Recording) { r.Sections[0].Scenarios[0].Status = "probably fine" },
		func(r *Recording) { r.Sections[0].Scenarios[0].Steps[0].Status = "failed" },
		func(r *Recording) {
			r.Sections[0].Scenarios[0].Steps[0].Data["response"] = json.RawMessage(`{"status":999}`)
		},
		func(r *Recording) { r.Sections[0].Scenarios[0].Steps = nil },
		func(r *Recording) {
			r.Sections[0].Scenarios = append(r.Sections[0].Scenarios, r.Sections[0].Scenarios[0])
		},
	} {
		doc := document("passed")
		change(&doc)
		if doc.Check() == nil {
			t.Fatal("accepted an invalid recording")
		}
	}
}

func TestEmptyEvidenceDoesNotClaimSuccess(t *testing.T) {
	r := Recording{Intent: "ITEM-1", Title: "Design note", Sections: []Section{}}
	if err := r.Check(); err != nil {
		t.Fatal(err)
	}
	if _, verdict := r.Summarize(); verdict != Incomplete {
		t.Fatal(verdict)
	}
}

func TestInterruptedCallCanLackAResponse(t *testing.T) {
	r := document("interrupted")
	delete(r.Sections[0].Scenarios[0].Steps[0].Data, "response")
	if err := r.Check(); err != nil {
		t.Fatal(err)
	}
	r.Sections[0].Scenarios[0].Status = "passed"
	r.Sections[0].Scenarios[0].Steps[0].Status = "passed"
	if r.Check() == nil {
		t.Fatal("an absent response cannot establish success")
	}
}

func TestKnownStepsRequireTheirRecordedAction(t *testing.T) {
	for _, test := range []struct {
		kind, data string
	}{
		{"sql", `{"query":"","columns":[],"rows":[]}`},
		{"sql", `{"query":"SELECT 1","columns":[""],"rows":[[1]]}`},
		{"ui", `{"url":"","action":"Click Save"}`},
		{"ui", `{"url":"/items","action":""}`},
		{"file", `{"path":"","content":"text"}`},
	} {
		t.Run(test.kind+test.data, func(t *testing.T) {
			r := document("passed")
			step := &r.Sections[0].Scenarios[0].Steps[0]
			step.Type = test.kind
			step.Data = nil
			if err := json.Unmarshal([]byte(test.data), &step.Data); err != nil {
				t.Fatal(err)
			}
			if err := r.Check(); err == nil {
				t.Fatal("accepted missing action details required by the proof schema")
			}
		})
	}
}
