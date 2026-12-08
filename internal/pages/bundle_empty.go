//go:build !ui

package pages

import "io/fs"

// Files is nil in development builds, where Vite serves the interface.
func Files() fs.FS { return nil }
