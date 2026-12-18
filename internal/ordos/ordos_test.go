package ordos_test

import (
	"testing"

	"code.kilantis.com/ordos-board/internal/ordos"
)

func TestRunURLAddressesTheRunInOrdos(t *testing.T) {
	for address, want := range map[string]string{
		"https://ordos.example.net":  "https://ordos.example.net/runs/run%2F1",
		"https://ordos.example.net/": "https://ordos.example.net/runs/run%2F1",
	} {
		if got := ordos.RunURL(address, "run/1"); got != want {
			t.Errorf("RunURL(%q) = %q, want %q", address, got, want)
		}
	}
}
