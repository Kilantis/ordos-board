//go:build integration

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallationEncryptionKeyIsReusedAndProtected(t *testing.T) {
	directory := t.TempDir()
	first, err := encryptionKey(directory, true)
	if err != nil {
		t.Fatal(err)
	}
	second, err := encryptionKey(directory, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 32 || !bytes.Equal(first, second) {
		t.Fatal("startup changed the encryption key")
	}
	path := filepath.Join(directory, ".encryption-key")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("key permissions: %v", info.Mode())
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := encryptionKey(directory, true); err == nil {
		t.Fatal("accepted a publicly readable encryption key")
	}
}
