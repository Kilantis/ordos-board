//go:build integration

package store_test

import "testing"

func TestFoldedFindsIntentsByLowercaseIdentifier(t *testing.T) {
	s := open(t)
	create(t, s, written("ORD-1", "First"))
	create(t, s, written("ORD.2", "Second"))
	create(t, s, written("ord-2", "Same folded key"))

	found, err := s.Folded(t.Context(), []string{"ord-1", "ord-2", "ord-3"})
	if err != nil {
		t.Fatalf("reading by folded identifier: %v", err)
	}
	if one := found["ord-1"]; len(one) != 1 || one[0].ID != "ORD-1" || one[0].Title != "First" {
		t.Errorf("ord-1 found %+v", one)
	}
	if two := found["ord-2"]; len(two) != 2 {
		t.Errorf("ord-2 found %+v, want both intents folding to it", two)
	}
	if three, present := found["ord-3"]; present {
		t.Errorf("ord-3 found %+v, want nothing", three)
	}

	none, err := s.Folded(t.Context(), nil)
	if err != nil || len(none) != 0 {
		t.Errorf("no keys found %v, %v", none, err)
	}
}
