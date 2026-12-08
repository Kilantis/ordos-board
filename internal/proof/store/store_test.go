//go:build integration

package store_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"sync"
	"testing"
	"time"

	configurationStore "code.kilantis.com/ordos-board/internal/configuration/store"
	"code.kilantis.com/ordos-board/internal/db"
	"code.kilantis.com/ordos-board/internal/intent"
	intentStore "code.kilantis.com/ordos-board/internal/intent/store"
	"code.kilantis.com/ordos-board/internal/proof"
	"code.kilantis.com/ordos-board/internal/proof/store"
	"code.kilantis.com/ordos-board/internal/storage"
)

// open returns a proof store on a real database and a real disk object store:
// filing a proof writes a document and a row, and only both together make a
// proof somebody can read.
func open(t *testing.T) (*store.Store, *intentStore.Store, *storage.Files) {
	t.Helper()
	database, err := db.Memory(t.Context())
	if err != nil {
		t.Fatalf("opening the database: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	for _, schema := range []func() (string, fs.FS, error){
		configurationStore.Schema, intentStore.Schema, store.Schema,
	} {
		name, files, err := schema()
		if err != nil {
			t.Fatalf("reading a schema: %v", err)
		}
		if err := database.Migrate(t.Context(), name, files); err != nil {
			t.Fatalf("migrating %s: %v", name, err)
		}
	}
	objects, err := storage.OnDisk(storage.Disk{Path: t.TempDir()})
	if err != nil {
		t.Fatalf("opening the object store: %v", err)
	}
	t.Cleanup(func() { objects.Close() })
	intents := intentStore.New(database)
	if _, err := intents.Create(t.Context(), intent.Intent{
		ID: "ORD-42", Title: "Carry the storage over", State: "written",
	}, time.Now()); err != nil {
		t.Fatalf("creating the intent: %v", err)
	}
	return store.New(database, objects.Files()), intents, objects.Files()
}

// recording is a document shaped like the file ordos writes, with one stopped
// scenario when asked for.
func recording(intent string, run int, tip string, stopped bool) []byte {
	status := "passed"
	if stopped {
		status = "interrupted"
	}
	scenario := func(id, status string) map[string]any {
		return map[string]any{"id": id, "title": id, "status": status, "steps": []map[string]any{{"type": "custom", "title": "check", "data": map[string]any{"value": true}}}}
	}
	document := map[string]any{
		"id": intent, "title": "A job runs in a container of its own", "run": run,
		"sections": []map[string]any{
			{"type": "scenarios", "title": "CLI", "surface": "cli", "scenarios": []map[string]any{scenario("report", status), scenario("refusal", "passed")}},
			{"type": "scenarios", "title": "API", "surface": "api", "scenarios": []map[string]any{scenario("route", "passed")}},
		},
		"invented": map[string]any{"kept": true}, "context": tip,
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		panic(err)
	}
	return encoded
}

func TestFileStoresProofSummary(t *testing.T) {
	proofs, _, _ := open(t)
	filed, err := proofs.File(t.Context(), "ORD-42", recording("ORD-42", 4, "9f2c1a", false), "", time.Now())
	if err != nil {
		t.Fatalf("filing the proof: %v", err)
	}
	if filed.Intent != "ORD-42" || filed.Run != 4 {
		t.Errorf("the proof was filed as %+v", filed)
	}
	if filed.Verdict != proof.Passed {
		t.Errorf("verdict is %s, want passed", filed.Verdict)
	}
	if filed.Scenarios.Passed != 3 || filed.Scenarios.Interrupted != 0 || filed.Scenarios.Surfaces != 2 {
		t.Errorf("scenarios counted %+v, want three cases across two kinds", filed.Scenarios)
	}
	if filed.ID == "" || filed.ID == filed.Intent {
		t.Errorf("the proof was filed under %q, want the board's own identifier", filed.ID)
	}
}

// A recording that stopped is not a failed check: nobody knows how that case
// would have come out, and the list has to say so.
func TestStoppedRecordingIsItsOwnVerdict(t *testing.T) {
	proofs, _, _ := open(t)
	filed, err := proofs.File(t.Context(), "ORD-42", recording("ORD-42", 5, "aa11bb", true), "", time.Now())
	if err != nil {
		t.Fatalf("filing the proof: %v", err)
	}
	if filed.Verdict != proof.Interrupted {
		t.Errorf("verdict is %s, want interrupted", filed.Verdict)
	}
	if filed.Scenarios.Interrupted != 1 || filed.Scenarios.Passed != 2 {
		t.Errorf("scenarios counted %+v", filed.Scenarios)
	}
}

// The document is answered as it was recorded: a board that rewrote it could
// not show a scenario of a kind it has never seen.
func TestDocumentIsReturnedAsItWasRecorded(t *testing.T) {
	proofs, _, _ := open(t)
	written := recording("ORD-42", 4, "9f2c1a", false)
	filed, err := proofs.File(t.Context(), "ORD-42", written, "", time.Now())
	if err != nil {
		t.Fatalf("filing the proof: %v", err)
	}
	summary, document, err := proofs.Document(t.Context(), "ORD-42")
	if err != nil {
		t.Fatalf("reading the document: %v", err)
	}
	if summary.ID != filed.ID {
		t.Errorf("the document belongs to %s, want %s", summary.ID, filed.ID)
	}
	if !bytes.Equal(document, written) {
		t.Error("the stored proof differs from the original document")
	}
	var kept map[string]any
	if err := json.Unmarshal(document, &kept); err != nil {
		t.Fatalf("the stored document is not the JSON that was filed: %v", err)
	}
	if invented, ok := kept["invented"].(map[string]any); !ok || invented["kept"] != true {
		t.Errorf("a field the board does not understand was lost: %v", kept["invented"])
	}
}

func TestProofIntentMismatch(t *testing.T) {
	proofs, _, objects := open(t)
	if _, err := proofs.File(t.Context(), "ORD-42", recording("ORD-99", 1, "cc33dd", false), "", time.Now()); !errors.Is(err, store.ErrIntentMismatch) {
		t.Errorf("filing about a different intent than the path: got %v, want a mismatch", err)
	}
	if _, err := proofs.File(t.Context(), "ORD-99", recording("ORD-99", 1, "cc33dd", false), "", time.Now()); !errors.Is(err, store.ErrNoIntent) {
		t.Errorf("filing a proof about absent work: got %v, want not found", err)
	}
	// The document was written before the row was refused, and must not be
	// left behind: nothing references it now.
	keys, err := objects.List(t.Context(), "proofs")
	if err != nil {
		t.Fatalf("listing the stored documents: %v", err)
	}
	if len(keys) != 0 {
		t.Errorf("a refused proof left %v behind", keys)
	}
}

func TestUnreadableRecordingIsRefused(t *testing.T) {
	proofs, _, _ := open(t)
	for name, document := range map[string][]byte{
		"nothing":     nil,
		"not JSON":    []byte("proof: yes"),
		"no sections": []byte(`{"id":"ORD-42","title":"A recording"}`),
		"no intent":   []byte(`{"title":"A recording","run":1,"sections":[]}`),
		"no title":    []byte(`{"id":"ORD-42","run":1,"sections":[]}`),
	} {
		if _, err := proofs.File(t.Context(), "ORD-42", document, "", time.Now()); err == nil {
			t.Errorf("a recording with %s was filed", name)
		}
	}
}

func TestProofReplacement(t *testing.T) {
	proofs, _, _ := open(t)
	first, err := proofs.File(t.Context(), "ORD-42", recording("ORD-42", 4, "9f2c1a", false), "", time.Now())
	if err != nil {
		t.Fatalf("filing the first proof: %v", err)
	}
	at := time.Now().Add(time.Minute)
	second, err := proofs.File(t.Context(), "ORD-42", recording("ORD-42", 5, "aa22bb", false), "", at)
	if err != nil {
		t.Fatalf("filing the second proof: %v", err)
	}
	if second.ID == first.ID {
		t.Fatal("filing again did not assign a new identifier")
	}
	found, err := proofs.Get(t.Context(), "ORD-42")
	if err != nil || found.ID != second.ID || found.Run != 5 {
		t.Errorf("the intent holds %+v, want only the latest filing", found)
	}
	all, err := proofs.OfIntents(t.Context(), []string{"ORD-42", "missing"})
	if err != nil || len(all) != 1 || all["ORD-42"].ID != second.ID {
		t.Errorf("OfIntents returned %v, want only ORD-42's latest filing", all)
	}
}

func TestProofIdempotencyConflict(t *testing.T) {
	proofs, _, _ := open(t)
	first, err := proofs.File(t.Context(), "ORD-42", recording("ORD-42", 1, "abc", false), "request-1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	again, err := proofs.File(t.Context(), "ORD-42", recording("ORD-42", 1, "abc", false), "request-1", time.Now())
	if err != nil || again.ID != first.ID {
		t.Fatalf("retry: %+v %v", again, err)
	}
	if _, err := proofs.File(t.Context(), "ORD-42", recording("ORD-42", 2, "def", false), "request-1", time.Now()); !errors.Is(err, db.ErrIdempotency) {
		t.Fatalf("reused key: %v", err)
	}
}

func TestConcurrentProofRetries(t *testing.T) {
	proofs, _, _ := open(t)
	document := recording("ORD-42", 1, "tip", false)
	var wg sync.WaitGroup
	ids := make(chan string, 4)
	for range 4 {
		wg.Go(func() {
			one, err := proofs.File(t.Context(), "ORD-42", document, "same-request", time.Now())
			if err != nil {
				t.Error(err)
				return
			}
			ids <- one.ID
		})
	}
	wg.Wait()
	close(ids)
	var expected string
	for id := range ids {
		if expected != "" && expected != id {
			t.Fatalf("retry created %s instead of %s", id, expected)
		}
		expected = id
	}
	one, got, err := proofs.Document(t.Context(), "ORD-42")
	if err != nil || one.ID != expected || !bytes.Equal(got, document) {
		t.Fatalf("stored proof: %+v %v", one, err)
	}
}
