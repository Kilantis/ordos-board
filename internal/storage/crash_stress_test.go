//go:build integration && stress

package storage_test

import "testing"

// Sample interrupted writes without adding timing hooks to production storage.
// Every listed object must remain readable; complete unlisted data is allowed.
func TestDurability_InterruptedWritePreservesListedData(t *testing.T) {
	testCrashDelays(t, "write", verifyListedObjects)
}

// Interrupted deletion may leave a stale listing, but surviving data must remain
// indexed because hashed filenames cannot reconstruct their original keys.
func TestDurability_InterruptedDeleteLeavesNoUnlistedData(t *testing.T) {
	testCrashDelays(t, "delete", verifySurvivingObjectIsListed)
}
