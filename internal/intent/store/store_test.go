//go:build integration

package store_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent"
	"code.kilantis.com/ordos-board/internal/intent/store"
	"code.kilantis.com/ordos-board/internal/validate"
)

// open returns an intent store on a real database. The intent schema
// references the configured process states, so both schemas are applied, in
// the order a server applies them.
func open(t *testing.T) *store.Store {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	for _, schema := range []func() (string, fs.FS, error){configurationStore.Schema, store.Schema} {
		name, files, err := schema()
		if err != nil {
			t.Fatalf("reading a schema: %v", err)
		}
		if err := database.Migrate(t.Context(), name, files); err != nil {
			t.Fatalf("migrating %s: %v", name, err)
		}
	}
	return store.New(database)
}

// edit writes the document fields of one.
func edit(t *testing.T, s *store.Store, one intent.Intent, now time.Time) (intent.Intent, error) {
	t.Helper()
	return s.Edit(t.Context(), one.ID, "", func(stored *intent.Intent) { *stored = one }, nil, now)
}

// written is an intent as ordos publishes it, with the document sections the
// roadmap reads criteria and open questions from.
func written(id, title string) intent.Intent {
	return intent.Intent{
		ID: id, Title: title, Want: "what somebody wants", State: "written",
		Short: "an introduction",
		Document: []intent.Section{
			{Type: "criteria", Title: "Acceptance criteria", Items: []string{"it works", "it is tested"}},
			{Title: "questions", Body: "Which forge does the project use?", Open: true},
		},
		Points:    []intent.Point{{Title: "why", Body: "because"}},
		Facts:     []intent.Fact{{Label: "branch", Value: "work/backend"}},
		WrittenBy: "ordos",
	}
}

func create(t *testing.T, s *store.Store, one intent.Intent) intent.Intent {
	t.Helper()
	stored, err := s.Create(t.Context(), one, time.Now())
	if err != nil {
		t.Fatalf("creating the intent %s: %v", one.ID, err)
	}
	return stored
}

func TestIntentIsStoredAsItWasWritten(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "Carry the storage over"))

	read, err := s.Get(t.Context(), "ORD-42")
	if err != nil {
		t.Fatalf("reading the intent: %v", err)
	}
	if read.Title != "Carry the storage over" || read.State != "written" {
		t.Errorf("got %+v, want the intent as it was written", read)
	}
	if !read.Written() {
		t.Error("an intent with a document reports itself unwritten")
	}
	if got := read.Criteria(); len(got) != 2 || got[0] != "it works" {
		t.Errorf("criteria are %v, want the items of the criteria section", got)
	}
	if got := read.Question(); got != "Which forge does the project use?" {
		t.Errorf("open question is %q", got)
	}
	if read.Created.IsZero() || read.Updated.IsZero() || read.Moved.IsZero() {
		t.Error("an intent was stored without its timestamps")
	}
}

// An intent exists before it is written: somebody adds a title and what they
// want, and the document arrives later.
func TestIntentWithoutADocumentIsAnIdea(t *testing.T) {
	s := open(t)
	idea := intent.Intent{ID: "ORD-51", Title: "Something to do", Want: "an idea", State: "written"}
	stored := create(t, s, idea)
	if stored.Written() {
		t.Error("an intent with no document reports itself written")
	}
	if len(stored.Criteria()) != 0 || stored.Question() != "" {
		t.Error("an unwritten intent reported criteria or a question")
	}
}

func TestIntentIdentifiersAreTakenOnce(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "First"))
	if _, err := s.Create(t.Context(), written("ORD-42", "Second"), time.Now()); !errors.Is(err, store.ErrIntentExists) {
		t.Errorf("got %v, want a conflict on the identifier", err)
	}
}

// The process is what says which states exist. An intent referencing one it
// does not configure is refused by the database, not by a check that could
// drift from the configuration.
func TestIntentCannotBeInAnUnconfiguredState(t *testing.T) {
	s := open(t)
	elsewhere := written("ORD-42", "First")
	elsewhere.State = "reviewing"
	if _, err := s.Create(t.Context(), elsewhere, time.Now()); !errors.Is(err, store.ErrUnknownState) {
		t.Errorf("got %v, want the state to be refused", err)
	}
}

func TestInvalidIntentIsRefusedBeforeItIsStored(t *testing.T) {
	s := open(t)
	for name, one := range map[string]intent.Intent{
		"no title":            {ID: "ORD-1", State: "written"},
		"identifier with a /": {ID: "ORD/1", Title: "One", State: "written"},
		"empty identifier":    {Title: "One", State: "written"},
	} {
		if _, err := s.Create(t.Context(), one, time.Now()); err == nil {
			t.Errorf("%s was stored", name)
		}
	}
}

// Editing a document must not move work through the process or reorder the
// roadmap: those are separate operations with their own permissions.
func TestUpdateChangesTheDocumentAndNothingElse(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-42", "Carry the storage over"))
	create(t, s, written("ORD-43", "Then the database"))
	if _, _, err := s.Move(t.Context(), "ORD-43", 0, time.Now()); err != nil {
		t.Fatalf("ordering the roadmap: %v", err)
	}

	changed := written("ORD-42", "Carry the storage over, with its tests")
	changed.State = "released"
	changed.Short = "a better introduction"
	updated, err := edit(t, s, changed, time.Now())
	if err != nil {
		t.Fatalf("updating the intent: %v", err)
	}
	if updated.Title != "Carry the storage over, with its tests" || updated.Short != "a better introduction" {
		t.Errorf("the document was not updated: %+v", updated)
	}
	if updated.State != "written" {
		t.Errorf("updating the document moved the intent to %s", updated.State)
	}
	order, _, err := s.Order(t.Context())
	if err != nil {
		t.Fatalf("reading the order: %v", err)
	}
	if len(order) != 2 || order[0] != "ORD-43" {
		t.Errorf("updating a document changed the order to %v", order)
	}
	if _, err := edit(t, s, written("ORD-99", "Absent"), time.Now()); !errors.Is(err, store.ErrNoIntent) {
		t.Errorf("updating an absent intent: got %v, want not found", err)
	}
}

func TestClosedIntentRequiresExplicitReopening(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	one := create(t, s, written("ordos-closed", "Original"))
	create(t, s, written("ordos-other", "Other"))
	if err := s.AddDependency(ctx, one.ID, "ordos-other", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Close(ctx, one.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	// A writer that read before closure must not overwrite the closed document.
	one.Title = "Stale edit"
	if _, err := edit(t, s, one, time.Now()); !errors.Is(err, store.ErrClosed) {
		t.Fatalf("stale write: %v", err)
	}
	if err := s.DeleteDependency(ctx, one.ID, "ordos-other"); !errors.Is(err, store.ErrClosed) {
		t.Fatalf("unlink: %v", err)
	}
	if err := s.AddDependency(ctx, one.ID, "ordos-other", time.Now()); !errors.Is(err, store.ErrClosed) {
		t.Fatalf("link: %v", err)
	}
	if _, err := s.Transition(ctx, one.ID, "released", "coding", time.Now()); !errors.Is(err, store.ErrClosed) {
		t.Fatalf("ordinary move: %v", err)
	}
	reopened, err := s.Open(ctx, one.ID, time.Now())
	if err != nil || reopened.Title != "Original" || reopened.Closed || reopened.State != "written" {
		t.Fatalf("reopen: %+v %v", reopened, err)
	}
	if _, err := edit(t, s, one, time.Now()); err != nil {
		t.Fatalf("edit reopened: %v", err)
	}
	if reopened, err := s.Open(ctx, one.ID, time.Now()); err != nil || reopened.Closed {
		t.Fatalf("repeat reopen: %+v %v", reopened, err)
	}
}

func TestTransitionDoesNotCloseIntent(t *testing.T) {
	s := open(t)
	one := create(t, s, written("ORD-1", "First"))
	moved, err := s.Transition(t.Context(), one.ID, "written", "released", time.Now())
	if err != nil || moved.Closed || moved.State != "released" {
		t.Fatalf("transition: %+v %v", moved, err)
	}
}

func TestAssignedIDsSkipExistingIntents(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-1", "Imported"))
	created, err := s.CreateNext(t.Context(), intent.Intent{Title: "New", State: "written"}, "ORD", time.Now())
	if err != nil || created.ID != "ORD-2" || created.Position != 1 {
		t.Fatalf("assigned intent: %+v %v", created, err)
	}
	if _, err := s.CreateNext(t.Context(), intent.Intent{State: "written"}, "ORD", time.Now()); err == nil {
		t.Fatal("invalid intent accepted")
	}
	created, err = s.CreateNext(t.Context(), intent.Intent{Title: "Next", State: "written"}, "ORD", time.Now())
	if err != nil || created.ID != "ORD-3" {
		t.Fatalf("failed creation consumed ID: %+v %v", created, err)
	}
}

// The stored document keeps characters such as < as they were written, so text
// within every field limit is not refused for growing when encoded.
func TestDocumentSizeCountsTheTextAsWritten(t *testing.T) {
	s := open(t)
	one := written("ORD-1", "Markup")
	one.Document = nil
	for range 40 {
		one.Document = append(one.Document, intent.Section{Title: "markup", Body: strings.Repeat("<", 3900)})
	}
	stored, err := s.Create(t.Context(), one, time.Now())
	if err != nil {
		t.Fatalf("a document within the limits was refused: %v", err)
	}
	if stored.Document[0].Body != one.Document[0].Body {
		t.Fatal("the document changed when stored")
	}
	for range 20 {
		one.Document = append(one.Document, intent.Section{Title: "more", Body: strings.Repeat("x", 3900)})
	}
	_, err = edit(t, s, one, time.Now())
	var refusal *validate.Errors
	if !errors.As(err, &refusal) || refusal.Fields[0].Field != "document" {
		t.Fatalf("an oversized document gave %v, want a refusal of the document field", err)
	}
}
