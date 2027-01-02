// Package web serves the browser UI built into the binary. dist is not in git:
// a binary built without `make web-build` carries no UI.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// frame-ancestors keeps another site from framing the approve buttons; the rest
// keeps model-written content from reaching the network.
const contentSecurityPolicy = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

//go:embed all:dist
var embedded embed.FS

// Built reports whether the UI was built before this binary was compiled.
func Built() bool {
	_, err := fs.Stat(embedded, "dist/index.html")
	return err == nil
}

// files serves the built files, and index.html for any other path so that
// client-side routes survive a reload.
func files() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // unreachable: "dist" is a valid path
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean(r.URL.Path)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		if !Built() {
			http.Error(w, "web UI not built: run `make web-build`, then rebuild infaiw", http.StatusServiceUnavailable)
			return
		}

		name := strings.TrimPrefix(clean, "/")
		if info, err := fs.Stat(dist, name); err != nil || info.IsDir() {
			name = "index.html"
		}
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(name, "assets/") {
			// Vite names these by content hash.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if name == "index.html" {
			// ServeFileFS would redirect a literal /index.html.
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		http.ServeFileFS(w, r, dist, name)
	})
}
