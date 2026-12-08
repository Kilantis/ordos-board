//go:build integration

package store_test

import (
	"errors"
	"io/fs"
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/calls"
	"code.kilantis.com/ordos-board/internal/configuration"
	"code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	"code.kilantis.com/ordos-board/internal/process"
)

// open returns a configuration store, and the intent store whose rows are what
// makes removing a state in use impossible.
func open(t *testing.T) (*store.Store, *intentStore.Store) {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	for _, schema := range []func() (string, fs.FS, error){store.Schema, intentStore.Schema} {
		name, files, err := schema()
		if err != nil {
			t.Fatalf("reading a schema: %v", err)
		}
		if err := database.Migrate(t.Context(), name, files); err != nil {
			t.Fatalf("migrating %s: %v", name, err)
		}
	}
	return store.New(database), intentStore.New(database)
}

// A new installation can write its first intent before anybody opens the
// settings screen.
func TestNewInstallationHasAProcess(t *testing.T) {
	configured, intents := open(t)
	current, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if err := current.Check(); err != nil {
		t.Fatalf("the starting configuration is not valid: %v", err)
	}
	start, ok := current.Process.Initial()
	if !ok {
		t.Fatal("the starting process has no state to start work in")
	}
	if _, err := intents.Create(t.Context(), intent.Intent{
		ID: "ORD-1", Title: "The first intent", State: start.Key,
	}, time.Now()); err != nil {
		t.Errorf("writing the first intent: %v", err)
	}
	if current.Version != 0 {
		t.Errorf("a new installation is at version %d, want 0", current.Version)
	}
}

func TestSavingKeepsTheWholeDocumentTogether(t *testing.T) {
	configured, _ := open(t)
	current, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	current.Connections.OrdosAddress = "https://ordos.example.net"
	current.Calls = append(current.Calls, calls.Call{
		ID: "start-coding", Name: "Ask ordos to code", Trigger: "coding", Method: "POST",
		Endpoint: "https://ordos.example.net/api/v1/runs", Authentication: calls.AsService,
		Audience: "https://ordos.example.net", Body: `{"element": "intent/{{intent.id}}"}`, Enabled: true,
	})
	current.Process.States = append(current.Process.States, process.State{
		Key: "blocked", Name: "blocked",
		Outside: true,
	})

	saved, err := configured.Save(t.Context(), current, current.Version, nil, time.Now())
	if err != nil {
		t.Fatalf("saving the configuration: %v", err)
	}
	if saved.Version != current.Version+1 {
		t.Errorf("the configuration is at version %d, want %d", saved.Version, current.Version+1)
	}
	if len(saved.Calls) != 1 || saved.Calls[0].ID != "start-coding" {
		t.Errorf("the saved calls are %v", saved.Calls)
	}
	if _, found := saved.Process.State("blocked"); !found {
		t.Error("the added state was not saved")
	}
	if saved.Connections.OrdosAddress != "https://ordos.example.net" {
		t.Errorf("the saved address is %q", saved.Connections.OrdosAddress)
	}
}

// Somebody else saving in between must not have their change silently
// overwritten by a screen that was opened before it.
func TestStaleSaveIsRefused(t *testing.T) {
	configured, _ := open(t)
	current, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if _, err := configured.Save(t.Context(), current, current.Version, nil, time.Now()); err != nil {
		t.Fatalf("the first save: %v", err)
	}
	if _, err := configured.Save(t.Context(), current, current.Version, nil, time.Now()); !errors.Is(err, configuration.ErrStale) {
		t.Errorf("a stale save: got %v, want a refusal", err)
	}
}

// Renaming a state changes what people read. The intents in it are referenced
// by key, so nothing else moves.
func TestRenamingAStateKeepsTheWorkInIt(t *testing.T) {
	configured, intents := open(t)
	current, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if _, err := intents.Create(t.Context(), intent.Intent{
		ID: "ORD-1", Title: "First", State: "coding",
	}, time.Now()); err != nil {
		t.Fatalf("creating the intent: %v", err)
	}
	for at := range current.Process.States {
		if current.Process.States[at].Key == "coding" {
			current.Process.States[at].Name = "under construction"
		}
	}
	if _, err := configured.Save(t.Context(), current, current.Version, nil, time.Now()); err != nil {
		t.Fatalf("renaming the state: %v", err)
	}
	one, err := intents.Get(t.Context(), "ORD-1")
	if err != nil {
		t.Fatalf("reading the intent: %v", err)
	}
	if one.State != "coding" {
		t.Errorf("the intent is in %s, want the state it was in", one.State)
	}
	saved, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	state, _ := saved.Process.State("coding")
	if state.Name != "under construction" {
		t.Errorf("the state is called %q", state.Name)
	}
}

// A state cannot stop existing while work references it, and the refusal has to
// say which one.
func TestRemovingAStateInUseIsRefused(t *testing.T) {
	configured, intents := open(t)
	current, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if _, err := intents.Create(t.Context(), intent.Intent{
		ID: "ORD-1", Title: "First", State: "coding",
	}, time.Now()); err != nil {
		t.Fatalf("creating the intent: %v", err)
	}
	without := current
	without.Process.States = nil
	for _, state := range current.Process.States {
		if state.Key != "coding" {
			without.Process.States = append(without.Process.States, state)
		}
	}
	_, err = configured.Save(t.Context(), without, current.Version, nil, time.Now())
	if !errors.Is(err, configuration.ErrStateInUse) {
		t.Fatalf("removing a state in use: got %v, want a refusal", err)
	}
	// The refused save changed nothing at all, including the parts that were
	// valid: the whole document is one change.
	after, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if after.Version != current.Version {
		t.Errorf("a refused save moved the version to %d", after.Version)
	}
	if _, found := after.Process.State("coding"); !found {
		t.Error("a refused save removed the state anyway")
	}
	// Once nothing is in it, the same removal is allowed.
	if _, err := intents.Transition(t.Context(), "ORD-1", "coding", "written", time.Now()); err != nil {
		t.Fatalf("moving the intent: %v", err)
	}
	if _, err := configured.Save(t.Context(), without, current.Version, nil, time.Now()); err != nil {
		t.Errorf("removing an unused state: %v", err)
	}
}

func TestReassignMovesIntentsWhenRemovingAState(t *testing.T) {
	configured, intents := open(t)
	current, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	for _, id := range []string{"ORD-1", "ORD-2"} {
		if _, err := intents.Create(t.Context(), intent.Intent{
			ID: id, Title: id, State: "coding",
		}, time.Now()); err != nil {
			t.Fatalf("creating %s: %v", id, err)
		}
	}
	// A third intent stays in a state that is not being removed, and must not move.
	if _, err := intents.Create(t.Context(), intent.Intent{
		ID: "ORD-3", Title: "ORD-3", State: "written",
	}, time.Now()); err != nil {
		t.Fatalf("creating ORD-3: %v", err)
	}

	without := current
	without.Process.States = nil
	for _, state := range current.Process.States {
		if state.Key != "coding" {
			without.Process.States = append(without.Process.States, state)
		}
	}
	if _, err := configured.Save(t.Context(), without, current.Version,
		map[string]string{"coding": "written"}, time.Now()); err != nil {
		t.Fatalf("removing an occupied state with reassign: %v", err)
	}

	saved, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if _, found := saved.Process.State("coding"); found {
		t.Error("the removed state is still configured")
	}
	for _, id := range []string{"ORD-1", "ORD-2", "ORD-3"} {
		one, err := intents.Get(t.Context(), id)
		if err != nil {
			t.Fatalf("reading %s: %v", id, err)
		}
		if one.State != "written" {
			t.Errorf("%s is in %q, want written", id, one.State)
		}
	}

	// Reject empty state keys and reassignment to the same state.
	current = saved
	stillWithout := current
	stillWithout.Process.States = nil
	for _, state := range current.Process.States {
		if state.Key != "written" {
			stillWithout.Process.States = append(stillWithout.Process.States, state)
		}
	}
	if _, err := configured.Save(t.Context(), stillWithout, current.Version,
		map[string]string{"written": "written"}, time.Now()); !errors.Is(err, configuration.ErrInvalidReassign) {
		t.Errorf("reassigning a state to itself: got %v, want ErrInvalidReassign", err)
	}
}

func TestInvalidConfigurationIsRefusedWhole(t *testing.T) {
	configured, _ := open(t)
	current, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	broken := current
	broken.Calls = []calls.Call{{
		ID: "start", Name: "Ask ordos", Trigger: "nowhere", Method: "POST",
		Endpoint: "https://ordos.example.net/runs", Authentication: calls.Unauthenticated, Enabled: true,
	}}
	if _, err := configured.Save(t.Context(), broken, current.Version, nil, time.Now()); err == nil {
		t.Error("a call triggering on a state that does not exist was saved")
	}
	after, err := configured.Read(t.Context())
	if err != nil {
		t.Fatalf("reading the configuration: %v", err)
	}
	if len(after.Calls) != 0 || after.Version != current.Version {
		t.Errorf("a refused save left %v at version %d", after.Calls, after.Version)
	}
}
