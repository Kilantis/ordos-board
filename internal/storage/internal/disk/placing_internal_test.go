//go:build integration

package disk

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Delete must wait until publication and index update complete; interleaving
// them can remove the file before Put adds its index entry. Hold the real mutex
// to exercise this narrow window reliably, since disk commits make a race-only
// test unlikely to hit it. Concurrent backend tests cover the complementary
// write/delete workload without controlling this window.
func TestPlaceFile_DeleteWaitsForPublication(t *testing.T) {
	folder := t.TempDir()
	store, err := Open(folder, 0)
	if err != nil {
		t.Fatalf("opening the store in %s: %v", folder, err)
	}
	defer store.Close()
	const key = "element/tea/report"
	if err := store.Put(context.Background(), key, strings.NewReader("one"), 3); err != nil {
		t.Fatalf("writing %s: %v", key, err)
	}

	store.commitMu.Lock()
	deleteResult := make(chan error, 1)
	go func() { deleteResult <- store.Delete(context.Background(), key) }()
	// Allow an unblocked delete time to complete its unlink, directory sync,
	// and index commit. A correctly blocked delete cannot complete in this window.
	const observationWindow = time.Second
	deleteCompleted := false
	select {
	case err := <-deleteResult:
		deleteCompleted = true
		t.Errorf("Delete returned %v while publication held the lock", err)
	case <-time.After(observationWindow):
	}
	if err := store.putKey(key); err != nil {
		t.Fatalf("indexing %s: %v", key, err)
	}
	store.commitMu.Unlock()
	if !deleteCompleted {
		if err := <-deleteResult; err != nil {
			t.Fatalf("deleting %s after publication unlocked: %v", key, err)
		}
	}

	indexed, err := store.hasKey(key)
	if err != nil {
		t.Fatalf("checking index for %s: %v", key, err)
	}
	_, err = os.Stat(store.pathOf(key))
	fileExists := err == nil
	switch {
	case indexed && !fileExists:
		t.Errorf("stale index entry for %s after concurrent publication and deletion", key)
	case indexed || fileExists:
		t.Errorf("%s after deletion: indexed = %v, file exists = %v; want neither", key, indexed, fileExists)
	}
}
