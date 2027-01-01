package main

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// spa serves the built interface. Any address that is not a file gets index.html, where the browser takes over.
func spa(assets fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		info, err := fs.Stat(assets, name)
		isFile := err == nil && !info.IsDir()

		switch {
		case isFile && strings.HasPrefix(name, "assets/"):
			// Built files have a hash in their name, so a new build never reuses one.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case isFile:
			w.Header().Set("Cache-Control", "no-cache")
		case strings.HasPrefix(name, "assets/"):
			http.NotFound(w, r)
			return
		default:
			w.Header().Set("Cache-Control", "no-cache")
			name = "index.html"
		}
		http.ServeFileFS(w, r, assets, name)
	}
}
