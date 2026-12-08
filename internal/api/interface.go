package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Client-side routes fall back to index.html. Unknown API routes keep their 404.

// serveInterface mounts the built interface under everything the API does not
// serve.
func (s *Server) serveInterface() {
	files := http.FileServerFS(s.options.Interface)
	s.router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, routes+"/") || r.URL.Path == routes {
			writeFailure(w, failureOf(http.StatusNotFound,
				"no route serves "+r.Method+" "+truncateDiagnostic(r.URL.Path)))
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeFailure(w, failureOf(http.StatusMethodNotAllowed,
				"the interface is only read: "+r.Method+" "+truncateDiagnostic(r.URL.Path)))
			return
		}
		if assetExists(s.options.Interface, r.URL.Path) {
			files.ServeHTTP(w, r)
			return
		}
		// A page of the interface: it works out what to draw from the address.
		entry, err := fs.ReadFile(s.options.Interface, "index.html")
		if err != nil {
			writeFailure(w, failureOf(http.StatusNotFound, "the interface is not built"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// The entry page names the built assets, which are addressed by their
		// content; the page itself must not be kept.
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(entry)
	})
}

// assetExists reports whether the built interface has a file at this path.
func assetExists(files fs.FS, request string) bool {
	name := path.Clean(strings.TrimPrefix(request, "/"))
	if name == "." || name == "/" || strings.HasPrefix(name, "..") {
		return false
	}
	info, err := fs.Stat(files, name)
	return err == nil && !info.IsDir()
}
