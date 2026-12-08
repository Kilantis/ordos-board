//go:build integration

package main

import (
	"os"
	"testing"
)

func TestPipedPasswordPreservesSpaces(t *testing.T) {
	for name, ending := range map[string]string{"LF": "\n", "CRLF": "\r\n", "EOF": ""} {
		t.Run(name, func(t *testing.T) {
			input, err := os.CreateTemp(t.TempDir(), "stdin")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			const password = "  a long password with spaces  "
			if _, err := input.WriteString("operator\n" + password + ending); err != nil {
				t.Fatal(err)
			}
			if _, err := input.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			previous := os.Stdin
			os.Stdin = input
			defer func() { os.Stdin = previous }()
			if account, err := readLine(); err != nil || account != "operator" {
				t.Fatalf("account = %q, %v", account, err)
			}
			if got, err := readPassword(); err != nil || got != password {
				t.Fatalf("password = %q, %v", got, err)
			}
		})
	}
}
