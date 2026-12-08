package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The encryption key is installation material, stored separately from database backups.
func encryptionKey(directory string, create bool) ([]byte, error) {
	path := filepath.Join(directory, ".encryption-key")
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if !create {
			return nil, errors.New(".encryption-key is missing but the database contains encrypted signing keys; restore the matching .encryption-key backup")
		}
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		temporary, err := os.CreateTemp(directory, ".encryption-key-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(temporary.Name())
		if _, err := temporary.Write(key); err != nil {
			temporary.Close()
			return nil, err
		}
		if err := temporary.Sync(); err != nil {
			temporary.Close()
			return nil, err
		}
		if err := temporary.Close(); err != nil {
			return nil, err
		}
		// Linking publishes a complete file without overwriting another process's key.
		if err := os.Link(temporary.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		parent, err := os.Open(directory)
		if err != nil {
			return nil, err
		}
		syncErr := parent.Sync()
		closeErr := parent.Close()
		if err := errors.Join(syncErr, closeErr); err != nil {
			return nil, err
		}
		return encryptionKey(directory, false)
	}
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf(".encryption-key must be readable only by its owner")
	}
	if len(key) != 32 {
		return nil, fmt.Errorf(".encryption-key must contain 32 bytes")
	}
	return key, nil
}
