//go:build integration

package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/intent"
	"code.kilantis.com/ordos-board/internal/intent/store"
)

func TestListingPagesInPriorityOrder(t *testing.T) {
	s := open(t)
	for _, id := range []string{"ORD-1", "ORD-2", "ORD-3", "ORD-4", "ORD-5"} {
		create(t, s, written(id, "Intent "+id))
	}
	seen := []string{}
	after := ""
	for range 3 {
		page, next, err := s.List(t.Context(), store.Page{Limit: 2, After: after})
		if err != nil {
			t.Fatalf("listing the intents: %v", err)
		}
		for _, one := range page {
			seen = append(seen, one.ID)
		}
		if after = next; next == "" {
			break
		}
	}
	if len(seen) != 5 || seen[0] != "ORD-1" || seen[4] != "ORD-5" {
		t.Errorf("paging returned %v, want every intent once in order", seen)
	}
}

// Moving the last intent before the cursor excludes it from the next page and
// skips nothing after the cursor. The move shifts the intents before it, so one
// of them can be listed again.
func TestPagingAfterMovingLastIntentBeforeCursor(t *testing.T) {
	s := open(t)
	for _, id := range []string{"ORD-1", "ORD-2", "ORD-3", "ORD-4"} {
		create(t, s, written(id, "Intent "+id))
	}
	first, next, err := s.List(t.Context(), store.Page{Limit: 2})
	if err != nil || len(first) != 2 {
		t.Fatalf("first page: %v, %v", first, err)
	}
	if _, _, err := s.Move(t.Context(), "ORD-4", 0, time.Now()); err != nil {
		t.Fatalf("reordering: %v", err)
	}
	second, _, err := s.List(t.Context(), store.Page{Limit: 2, After: next})
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	var ids []string
	for _, one := range second {
		ids = append(ids, one.ID)
	}
	if slices.Contains(ids, "ORD-4") || !slices.Contains(ids, "ORD-3") {
		t.Errorf("second page = %v, want ORD-3 and not the moved ORD-4", ids)
	}
}

func TestListingFiltersByStateAndSearch(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-1", "Carry the storage over"))
	create(t, s, written("ORD-2", "Write the API"))
	create(t, s, written("ORD-3", "Release the board"))
	if _, err := s.Transition(t.Context(), "ORD-2", "written", "released", time.Now()); err != nil {
		t.Fatalf("moving an intent: %v", err)
	}

	released, _, err := s.List(t.Context(), store.Page{States: []string{"released"}, Limit: 50})
	if err != nil {
		t.Fatalf("listing by state: %v", err)
	}
	if len(released) != 1 || released[0].ID != "ORD-2" {
		t.Errorf("filtering by state returned %v", released)
	}
	found, _, err := s.List(t.Context(), store.Page{Search: "storage", Limit: 50})
	if err != nil {
		t.Fatalf("searching: %v", err)
	}
	if len(found) != 1 || found[0].ID != "ORD-1" {
		t.Errorf("searching returned %v, want the intent whose title matches", found)
	}
	// The search looks for the text, not for a pattern.
	if pattern, _, err := s.List(t.Context(), store.Page{Search: "%", Limit: 50}); err != nil || len(pattern) != 0 {
		t.Errorf("a wildcard search returned %v (%v)", pattern, err)
	}
	total, err := s.Count(t.Context(), store.Page{States: []string{"written"}})
	if err != nil || total != 2 {
		t.Errorf("counting the written intents returned %d (%v)", total, err)
	}
}

func TestListingRefusesAPageSizeItCannotServe(t *testing.T) {
	s := open(t)
	for _, limit := range []int{0, -1, store.MaxPage + 1} {
		if _, _, err := s.List(t.Context(), store.Page{Limit: limit}); err == nil {
			t.Errorf("a page size of %d was accepted", limit)
		}
	}
	if _, _, err := s.List(t.Context(), store.Page{Limit: 10, Order: "position"}); err == nil {
		t.Error("an unknown order was accepted")
	}
}

func TestActivityReadsTheMostRecentlyChangedFirst(t *testing.T) {
	s := open(t)
	start := time.Now()
	for at, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		one, err := s.Create(t.Context(), written(id, "Intent "+id), start.Add(time.Duration(at)*time.Minute))
		if err != nil {
			t.Fatalf("creating %s: %v", one.ID, err)
		}
	}
	page, _, err := s.List(t.Context(), store.Page{Order: store.ByUpdated, Limit: 2})
	if err != nil {
		t.Fatalf("listing by activity: %v", err)
	}
	if len(page) != 2 || page[0].ID != "ORD-3" || page[1].ID != "ORD-2" {
		t.Errorf("activity returned %v, want the most recent first", page)
	}
}

// A person and ordos can both be moving the same intent. A change that starts from
// a state the intent has left must not be applied to whatever it is in now.
func TestStateChangeStartsFromTheStateTheCallerSaw(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "Carry the storage over"))

	moved, err := s.Transition(t.Context(), "ORD-42", "written", "coding", time.Now())
	if err != nil {
		t.Fatalf("moving the intent: %v", err)
	}
	if moved.State != "coding" {
		t.Fatalf("the intent is in %s, want coding", moved.State)
	}
	if _, err := s.Transition(t.Context(), "ORD-42", "written", "released", time.Now()); !errors.Is(err, store.ErrStateChanged) {
		t.Errorf("a change from a stale state: got %v, want a refusal", err)
	}
	// Reporting the state it is already in is not a failure.
	if _, err := s.Transition(t.Context(), "ORD-42", "coding", "coding", time.Now()); err != nil {
		t.Errorf("repeating a state change: %v", err)
	}
	if _, err := s.Transition(t.Context(), "ORD-42", "coding", "reviewing", time.Now()); !errors.Is(err, store.ErrUnknownState) {
		t.Errorf("moving to an unconfigured state: got %v, want a refusal", err)
	}
	if _, err := s.Transition(t.Context(), "ORD-99", "written", "coding", time.Now()); !errors.Is(err, store.ErrNoIntent) {
		t.Errorf("moving an absent intent: got %v, want not found", err)
	}
}

func TestMovedIsWhenTheStateChangedAndNotWhenTheDocumentDid(t *testing.T) {
	s := open(t)
	start := time.Now()
	one, err := s.Create(t.Context(), written("ORD-42", "First"), start)
	if err != nil {
		t.Fatalf("creating the intent: %v", err)
	}
	later := start.Add(time.Hour)
	edited, err := s.Update(t.Context(), one, later)
	if err != nil {
		t.Fatalf("updating the intent: %v", err)
	}
	if !edited.Moved.Equal(one.Moved) {
		t.Errorf("editing the document changed when the intent moved: %s", edited.Moved)
	}
	if !edited.Updated.After(one.Updated) {
		t.Error("editing the document did not change when the intent was updated")
	}
	afterMove, err := s.Transition(t.Context(), "ORD-42", "written", "coding", later.Add(time.Hour))
	if err != nil {
		t.Fatalf("moving the intent: %v", err)
	}
	if !afterMove.Moved.After(edited.Moved) {
		t.Error("moving the intent did not change when it moved")
	}
}

func TestPriorityOrderIsRearrangedByHand(t *testing.T) {
	s := open(t)
	for _, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		create(t, s, written(id, "Intent "+id))
	}
	order, updated, err := s.Order(t.Context())
	if err != nil {
		t.Fatalf("reading the order: %v", err)
	}
	if len(order) != 3 || order[0] != "ORD-1" {
		t.Fatalf("a new roadmap is ordered %v, want the order intents were added in", order)
	}
	moved, changed, err := s.Move(t.Context(), "ORD-3", 0, time.Now())
	if err != nil {
		t.Fatalf("moving an intent: %v", err)
	}
	if len(moved) != 3 || moved[0] != "ORD-3" || moved[1] != "ORD-1" || moved[2] != "ORD-2" {
		t.Errorf("the order is %v, want ORD-3 first", moved)
	}
	if !changed.After(updated) {
		t.Error("moving an intent did not record when the order changed")
	}
	// A position past the end puts the intent last, which is what dragging to
	// the bottom of a filtered list asks for.
	last, _, err := s.Move(t.Context(), "ORD-3", 99, time.Now())
	if err != nil {
		t.Fatalf("moving an intent to the end: %v", err)
	}
	if last[2] != "ORD-3" {
		t.Errorf("the order is %v, want ORD-3 last", last)
	}
	if _, _, err := s.Move(t.Context(), "ORD-3", -1, time.Now()); err == nil {
		t.Error("a negative position was accepted")
	}
	if _, _, err := s.Move(t.Context(), "ORD-99", 0, time.Now()); !errors.Is(err, store.ErrNoIntent) {
		t.Error("an absent intent was ordered")
	}
}

func TestDependenciesAreReadInBothDirections(t *testing.T) {
	s := open(t)
	for _, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		create(t, s, written(id, "Intent "+id))
	}
	if err := s.AddDependency(t.Context(), "ORD-2", "ORD-1", time.Now()); err != nil {
		t.Fatalf("recording a dependency: %v", err)
	}
	if err := s.AddDependency(t.Context(), "ORD-3", "ORD-1", time.Now()); err != nil {
		t.Fatalf("recording a dependency: %v", err)
	}
	dependencies, dependents, err := s.RelatedIntents(t.Context(), "ORD-1")
	if err != nil || len(dependencies) != 0 || len(dependents) != 2 {
		t.Fatalf("related intents: %v, %v, %v", dependencies, dependents, err)
	}
	if dependents[0].ID != "ORD-2" || dependents[0].Title != "Intent ORD-2" || dependents[1].ID != "ORD-3" {
		t.Errorf("dependent summaries: %+v", dependents)
	}
	dependencies, dependents, err = s.RelatedIntents(t.Context(), "ORD-2")
	if err != nil || len(dependencies) != 1 || len(dependents) != 0 || dependencies[0].Title != "Intent ORD-1" {
		t.Fatalf("dependency summaries: %v, %v, %v", dependencies, dependents, err)
	}
	of, err := s.DependenciesOf(t.Context(), []string{"ORD-2", "ORD-3"})
	if err != nil {
		t.Fatalf("reading dependencies of several intents: %v", err)
	}
	if len(of["ORD-2"]) != 1 || of["ORD-2"][0] != "ORD-1" {
		t.Errorf("ORD-2 comes after %v", of["ORD-2"])
	}
	if err := s.DeleteDependency(t.Context(), "ORD-2", "ORD-1"); err != nil {
		t.Fatalf("removing a dependency: %v", err)
	}
	if err := s.DeleteDependency(t.Context(), "ORD-2", "ORD-1"); !errors.Is(err, store.ErrNoDependency) {
		t.Errorf("removing it twice: got %v, want not found", err)
	}
}

// Work that waits for itself can never start, so the chain is checked before a
// dependency is recorded rather than drawn as a circle on a screen.
func TestDependenciesCannotFormACircle(t *testing.T) {
	s := open(t)
	for _, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		create(t, s, written(id, "Intent "+id))
	}
	if err := s.AddDependency(t.Context(), "ORD-1", "ORD-1", time.Now()); !errors.Is(err, store.ErrDependencyCycle) {
		t.Errorf("an intent came after itself: %v", err)
	}
	if err := s.AddDependency(t.Context(), "ORD-2", "ORD-1", time.Now()); err != nil {
		t.Fatalf("recording a dependency: %v", err)
	}
	if err := s.AddDependency(t.Context(), "ORD-3", "ORD-2", time.Now()); err != nil {
		t.Fatalf("recording a dependency: %v", err)
	}
	if err := s.AddDependency(t.Context(), "ORD-1", "ORD-3", time.Now()); !errors.Is(err, store.ErrDependencyCycle) {
		t.Errorf("a chain closed into a circle: %v", err)
	}
	if err := s.AddDependency(t.Context(), "ORD-2", "ORD-1", time.Now()); !errors.Is(err, store.ErrDependencyExists) {
		t.Errorf("the same dependency twice: got %v, want a conflict", err)
	}
	if err := s.AddDependency(t.Context(), "ORD-2", "ORD-99", time.Now()); !errors.Is(err, store.ErrNoIntent) {
		t.Errorf("depending on an absent intent: got %v, want not found", err)
	}
}

func TestRunsAreWhatOrdosReported(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "Carry the storage over"))
	reported := intent.Run{
		ID: "run-4", Intent: "ORD-42", Workflow: "code", URL: "https://ordos.example.net/runs/4",
		Branch: "work/backend", Request: "!142 draft",
		Progress: &intent.Progress{Step: "coding", StepIndex: 2, StepCount: 5},
		Steps: []intent.Step{
			{Name: "plan", Status: intent.StepDone, Elapsed: 30},
			{Name: "coding", Status: intent.StepNow, Jobs: 3},
		},
	}
	stored, err := s.CreateRun(t.Context(), reported, time.Now())
	if err != nil {
		t.Fatalf("recording the run: %v", err)
	}
	if stored.Reported.IsZero() {
		t.Error("a run was stored without when it was reported")
	}
	read, err := s.GetRun(t.Context(), "run-4")
	if err != nil {
		t.Fatalf("reading the run: %v", err)
	}
	if read.Progress == nil || read.Progress.StepIndex != 2 || len(read.Steps) != 2 {
		t.Errorf("the run was stored as %+v", read)
	}
	if _, err := s.CreateRun(t.Context(), reported, time.Now()); !errors.Is(err, store.ErrRunExists) {
		t.Errorf("recording the same run twice: got %v, want a conflict", err)
	}
	// ordos reports progress as its work advances: the board keeps what ordos last
	// said rather than a history of what it said before.
	reported.Progress = &intent.Progress{Step: "review", StepIndex: 5, StepCount: 5, Summary: "closed by !142"}
	if _, err := s.UpdateRun(t.Context(), reported, time.Now()); err != nil {
		t.Fatalf("updating the run: %v", err)
	}
	latest, err := s.LatestRuns(t.Context(), []string{"ORD-42"})
	if err != nil {
		t.Fatalf("reading the latest runs: %v", err)
	}
	if latest["ORD-42"].Progress.Summary != "closed by !142" {
		t.Errorf("the latest run reports %+v", latest["ORD-42"].Progress)
	}
}

func TestRunsBelongToAnIntent(t *testing.T) {
	s := open(t)
	if _, err := s.CreateRun(t.Context(), intent.Run{ID: "run-1", Intent: "ORD-99"}, time.Now()); !errors.Is(err, store.ErrNoIntent) {
		t.Errorf("a run was recorded for an absent intent: %v", err)
	}
	create(t, s, written("ORD-42", "First"))
	if _, err := s.UpdateRun(t.Context(), intent.Run{ID: "run-1", Intent: "ORD-42"}, time.Now()); !errors.Is(err, store.ErrNoRun) {
		t.Errorf("updating an unreported run: got %v, want not found", err)
	}
	invalid := intent.Run{ID: "run-2", Intent: "ORD-42", Progress: &intent.Progress{Step: "coding", StepIndex: 9, StepCount: 5}}
	if _, err := s.CreateRun(t.Context(), invalid, time.Now()); err == nil {
		t.Error("a run reporting step 9 of 5 was stored")
	}
	badURL := intent.Run{ID: "run-3", Intent: "ORD-42", URL: "javascript:alert(1)"}
	if _, err := s.CreateRun(t.Context(), badURL, time.Now()); err == nil {
		t.Error("a run linking to something that is not an http address was stored")
	}
}

func TestRunsPageMostRecentFirst(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "First"))
	create(t, s, written("ORD-43", "Second"))
	start := time.Now()
	for at, id := range []string{"run-1", "run-2", "run-3"} {
		of := "ORD-42"
		if id == "run-3" {
			of = "ORD-43"
		}
		if _, err := s.CreateRun(t.Context(), intent.Run{ID: id, Intent: of}, start.Add(time.Duration(at)*time.Minute)); err != nil {
			t.Fatalf("recording %s: %v", id, err)
		}
	}
	latest, err := s.LatestRuns(t.Context(), []string{"ORD-42", "ORD-43", "missing"})
	if err != nil || len(latest) != 2 || latest["ORD-42"].ID != "run-2" || latest["ORD-43"].ID != "run-3" {
		t.Fatalf("latest runs by intent: %v, %v", latest, err)
	}
	page, next, err := s.ListRuns(t.Context(), store.RunQuery{Limit: 2})
	if err != nil {
		t.Fatalf("listing the runs: %v", err)
	}
	if len(page) != 2 || page[0].ID != "run-3" {
		t.Errorf("the first page is %v, want the most recent first", page)
	}
	rest, _, err := s.ListRuns(t.Context(), store.RunQuery{After: next, Limit: 2})
	if err != nil {
		t.Fatalf("listing the next page: %v", err)
	}
	if len(rest) != 1 || rest[0].ID != "run-1" {
		t.Errorf("the second page is %v", rest)
	}
	ofIntent, _, err := s.ListRuns(t.Context(), store.RunQuery{Intent: "ORD-43", Limit: 50})
	if err != nil || len(ofIntent) != 1 || ofIntent[0].ID != "run-3" {
		t.Errorf("listing one intent's runs returned %v (%v)", ofIntent, err)
	}
}

func TestListLatestRunsIsOneRowPerIntent(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "First"))
	create(t, s, written("ORD-43", "Second"))
	create(t, s, written("ORD-44", "Never run"))
	start := time.Now()
	for at, id := range []string{"run-1", "run-2", "run-3"} {
		of := "ORD-42"
		if id == "run-3" {
			of = "ORD-43"
		}
		if _, err := s.CreateRun(t.Context(), intent.Run{ID: id, Intent: of}, start.Add(time.Duration(at)*time.Minute)); err != nil {
			t.Fatalf("recording %s: %v", id, err)
		}
	}
	// ORD-42's run-1 and run-2 collapse to run-2, its latest; ORD-44 never
	// reported and does not appear; ORD-43's single report appears once.
	page, next, err := s.ListRuns(t.Context(), store.RunQuery{Limit: 1, LatestPerIntent: true})
	if err != nil {
		t.Fatalf("listing the latest runs: %v", err)
	}
	if len(page) != 1 || page[0].ID != "run-3" {
		t.Errorf("the first page is %v, want ORD-43's run-3, most recently reported first", page)
	}
	rest, next, err := s.ListRuns(t.Context(), store.RunQuery{After: next, Limit: 1, LatestPerIntent: true})
	if err != nil {
		t.Fatalf("listing the next page: %v", err)
	}
	if len(rest) != 1 || rest[0].ID != "run-2" {
		t.Errorf("the second page is %v, want ORD-42's latest run-2, not run-1", rest)
	}
	if last, _, err := s.ListRuns(t.Context(), store.RunQuery{After: next, Limit: 1, LatestPerIntent: true}); err != nil || len(last) != 0 {
		t.Errorf("a third page is %v (%v), want only two intents with a run", last, err)
	}
	ofIntent, _, err := s.ListRuns(t.Context(), store.RunQuery{Intent: "ORD-42", Limit: 50, LatestPerIntent: true})
	if err != nil || len(ofIntent) != 1 || ofIntent[0].ID != "run-2" {
		t.Errorf("listing one intent's latest run returned %v (%v)", ofIntent, err)
	}
	none, _, err := s.ListRuns(t.Context(), store.RunQuery{Intent: "ORD-44", Limit: 50, LatestPerIntent: true})
	if err != nil || len(none) != 0 {
		t.Errorf("an intent with no reported run returned %v (%v)", none, err)
	}
}

func TestRunSearchBeforePagination(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "Network policy 100%"))
	create(t, s, written("ORD-43", "Unrelated intent"))
	now := time.Now()
	for i, run := range []intent.Run{{ID: "old", Intent: "ORD-42"}, {ID: "new", Intent: "ORD-43"}} {
		if _, err := s.CreateRun(t.Context(), run, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	for _, search := range []string{"Network", "ORD-42", "old", "%"} {
		page, _, err := s.ListRuns(t.Context(), store.RunQuery{Search: search, Limit: 1, LatestPerIntent: true})
		if err != nil || len(page) != 1 || page[0].ID != "old" {
			t.Fatalf("search %q: %v, %v", search, page, err)
		}
	}
}
