package httpkit

import (
	"net/http"
	"os"
	"path/filepath"
)

// ServeSPA returns an http.Handler that serves static files from dir,
// falling back to index.html for paths that don't match an existing file.
// This supports client-side routing in single-page applications.
func ServeSPA(dir string) http.Handler {
	fs := http.Dir(dir)
	fileServer := http.FileServer(fs)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check if the file exists
		path := filepath.Join(dir, filepath.Clean(r.URL.Path))
		if _, err := os.Stat(path); os.IsNotExist(err) {
			// Serve index.html for missing paths (SPA fallback)
			r.URL.Path = "/"
		}
		fileServer.ServeHTTP(w, r)
	})
}
