//go:build integration

package main

import (
	"bufio"
	"os"
	"testing"
)

func TestPipedLoginPreservesSpaces(t *testing.T) {
	for name, ending := range map[string]string{"LF": "\n", "CRLF": "\r\n", "EOF": ""} {
		t.Run(name, func(t *testing.T) {
			input, err := os.CreateTemp(t.TempDir(), "stdin")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			const password = "  a long password with spaces  "
			if _, err := input.WriteString("project operator\n" + password + ending); err != nil {
				t.Fatal(err)
			}
			if _, err := input.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			previous := os.Stdin
			os.Stdin = input
			defer func() { os.Stdin = previous }()
			reader := bufio.NewReader(os.Stdin)
			if account, err := readLine(reader); err != nil || account != "project operator" {
				t.Fatalf("account = %q, %v", account, err)
			}
			if got, err := readPassword(reader); err != nil || got != password {
				t.Fatalf("password = %q, %v", got, err)
			}
		})
	}
}
