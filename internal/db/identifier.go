package db

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"strings"
	"time"
)

// NewID combines a resource prefix, a hexadecimal timestamp and a random suffix.
// The suffix distinguishes records created at the same time, not their arrival order.
func NewID(prefix string, at time.Time) string {
	unique := make([]byte, 5)
	_, _ = rand.Read(unique)
	return fmt.Sprintf("%s%016x%s", prefix, at.UTC().UnixNano(),
		strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(unique)))
}
