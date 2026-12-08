package main

import "testing"

func TestContractCommandIsRemoved(t *testing.T) {
	if err := run([]string{"contract"}); err == nil || err.Error() != usage {
		t.Fatalf("removed command: got %v, want usage error", err)
	}
}
