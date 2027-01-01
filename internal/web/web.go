// Package web holds the dashboard: a small client-side app of plain HTML,
// CSS and JavaScript, embedded in the server binary. It needs no build step
// and loads nothing from any other host. It is installable as a PWA: a web
// manifest, raster icons, and a service worker that keeps the shell for
// offline and never touches the API.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed static
var files embed.FS

// Handler serves the dashboard. A path that is not a file gets index.html,
// so that a link into the app survives a reload.
func Handler() http.Handler {
	static, err := fs.Sub(files, "static")
	if err != nil {
		panic(err) // the directory is embedded at build time
	}
	server := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if name == "manifest.webmanifest" {
			// Go's type table does not know the extension.
			h.Set("Content-Type", "application/manifest+json")
		}
		if f, err := static.Open(name); err != nil {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		} else {
			f.Close()
		}
		server.ServeHTTP(w, r)
	})
}
