//go:build ui

package pages

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

func Files() fs.FS {
	files, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	} // The embedded directory is checked at compilation.
	return files
}
