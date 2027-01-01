//go:build integration

package storage_test

import (
	"slices"
	"testing"

	"code.kilantis.com/ordos-board/internal/storage/storetest"
)

// A key and the keys below it are independent objects. Insert out of order to
// test sorting, then remove the middle and parent keys separately.
func TestFiles_NestedKeysAreIndependent(t *testing.T) {
	files := storetest.Open(t).Files()
	const above, between, beneath = "element/tea", "element/tea/leaves", "element/tea/leaves/two"
	const beside = "element/teapot"
	written := map[string]string{
		above: "the first", between: "the second", beneath: "the third", beside: "the fourth",
	}
	for _, key := range []string{beneath, beside, above, between} {
		writeObject(t, files, key, written[key])
	}
	found, err := files.List(t.Context(), above)
	if err != nil {
		t.Fatal(err)
	}
	if wants := []string{above, between, beneath}; !slices.Equal(found, wants) {
		t.Errorf("List(%s) = %v, want %v", above, found, wants)
	}

	kept := []string{above, between, beneath, beside}
	for _, removed := range []string{between, above} {
		if err := files.Delete(t.Context(), removed); err != nil {
			t.Fatalf("deleting %s: %v", removed, err)
		}
		if content, exists := readObject(t, files, removed); exists {
			t.Errorf("deleted key %s remains readable as %q", removed, content)
		}
		kept = slices.DeleteFunc(kept, func(key string) bool { return key == removed })
		for _, key := range kept {
			if content, exists := readObject(t, files, key); !exists || content != written[key] {
				t.Errorf("%s after deleting %s: content = %q, exists = %v; want %q", key, removed, content, exists, written[key])
			}
		}
	}
}
