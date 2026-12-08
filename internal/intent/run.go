package intent

import (
	"fmt"
	"time"

	"code.kilantis.com/ordos-board/internal/validate"
)

// A run is what ordos tells the board about a run of its own. The board stores it,
// draws it and links out to ordos. It schedules nothing, and this is not ordos's
// record: it is the summary ordos chose to report.

// StepStatus is how far a reported step got. It is a simplification for
// display, not ordos's execution state.
type StepStatus string

const (
	StepDone       StepStatus = "done"
	StepNow        StepStatus = "now"
	StepNotReached StepStatus = "not reached"
)

// Valid reports whether the status is one the interface can draw.
func (s StepStatus) Valid() bool {
	return s == StepDone || s == StepNow || s == StepNotReached
}

// A Step is one step of a reported run.
type Step struct {
	// Name is the step as ordos names it.
	Name string `json:"name"`
	// Status is how far it got.
	Status StepStatus `json:"status"`
	// Jobs is how many jobs the step ran, omitted for a single job.
	Jobs int `json:"jobs,omitempty"`
	// Elapsed is how long it took, in seconds.
	Elapsed int `json:"elapsed,omitempty"`
}

// Progress is the last thing reported about a run: which step it is on, out of
// how many, and a closing summary once there is one.
type Progress struct {
	Step      string `json:"step"`
	StepIndex int    `json:"stepIndex"`
	StepCount int    `json:"stepCount"`
	Summary   string `json:"summary,omitempty"`
}

// A Run is one reported execution of an intent's work.
type Run struct {
	// ID is ordos's identifier for the run.
	ID string `json:"id"`
	// Intent is the work the run is about.
	Intent string `json:"intent"`
	// Workflow is what ordos ran.
	Workflow string `json:"workflow,omitempty"`
	// URL addresses the run in ordos, for a person who wants the execution itself.
	// The board links to it and reads nothing from it.
	URL string `json:"url,omitempty"`
	// Branch and Request are what the work produced in the forge: a working
	// branch and a merge request as the forge names it, such as "!142 draft".
	Branch  string `json:"branch,omitempty"`
	Request string `json:"request,omitempty"`
	// Progress and Steps are the reported execution summary.
	Progress *Progress `json:"progress,omitempty"`
	Steps    []Step    `json:"steps,omitempty"`
	// Reported is when ordos last told the board about this run.
	Reported time.Time `json:"reported"`
}

// MaxSteps bounds a reported run so one report cannot fill a row with a
// workflow's entire history.
const MaxSteps = 500

// Check reports everything wrong with a reported run.
func (r Run) Check() error {
	var faults validate.Errors
	if !isIdentifier(r.ID) {
		faults.Add("id", fmt.Sprintf("1 to %d letters, digits, dashes or dots", MaxIDBytes), validate.Quote(r.ID))
	}
	if !isIdentifier(r.Intent) {
		faults.Add("intent", "the identifier of an intent", validate.Quote(r.Intent))
	}
	checkText(&faults, "workflow", r.Workflow, MaxTitleBytes)
	checkText(&faults, "branch", r.Branch, MaxTitleBytes)
	checkText(&faults, "request", r.Request, MaxTitleBytes)
	if r.URL != "" {
		if err := checkAddress(r.URL); err != nil {
			faults.Add("url", "an http or https address of the run in ordos", validate.Quote(r.URL))
		}
	}
	if r.Progress != nil {
		checkText(&faults, "progress.step", r.Progress.Step, MaxTitleBytes)
		checkText(&faults, "progress.summary", r.Progress.Summary, MaxTextBytes)
		// Step numbers are what the interface draws a progress bar from, so an
		// index outside its count would draw something untrue.
		if r.Progress.StepCount < 0 || r.Progress.StepIndex < 0 ||
			(r.Progress.StepCount > 0 && r.Progress.StepIndex > r.Progress.StepCount) {
			faults.Addf("progress.stepIndex", "a step counted from one, within the step count",
				"%d of %d", r.Progress.StepIndex, r.Progress.StepCount)
		}
	}
	if len(r.Steps) > MaxSteps {
		faults.Addf("steps", fmt.Sprintf("at most %d steps", MaxSteps), "%d", len(r.Steps))
	}
	for at, step := range r.Steps {
		where := validate.Index("steps", at)
		if step.Name == "" || len(step.Name) > MaxTitleBytes {
			faults.Add(validate.At(where, "name"), fmt.Sprintf("a name of 1 to %d bytes", MaxTitleBytes), validate.Quote(step.Name))
		}
		if !step.Status.Valid() {
			faults.Add(validate.At(where, "status"), "done, now or not reached", validate.Quote(string(step.Status)))
		}
		if step.Jobs < 0 || step.Elapsed < 0 {
			faults.Addf(where, "a nonnegative job count and elapsed time", "%d jobs, %d seconds", step.Jobs, step.Elapsed)
		}
	}
	return faults.Err()
}
