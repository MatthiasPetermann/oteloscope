// Package web is the HTTP layer: the OTLP/HTTP receiver endpoints and the server-rendered, htmx-driven UI.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"

	"oteloscope/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Server serves the UI and receives OTLP exports.
type Server struct {
	store *store.Store
	edges edgeCache
}

// New returns a Server backed by st.
func New(st *store.Store) *Server { return &Server{store: st} }

// Handler returns the routes of the server wrapped in the security-header middleware.
func (a *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /v1/{kind}", a.receive)
	m.HandleFunc("GET /{$}", a.overview)
	m.HandleFunc("GET /traces", a.traces)
	m.HandleFunc("GET /traces/{id}", a.trace)
	m.HandleFunc("GET /metrics", a.metrics)
	m.HandleFunc("GET /metrics/{id}", a.metric)
	m.HandleFunc("GET /logs", a.logs)
	m.HandleFunc("GET /patch", a.patch)
	m.HandleFunc("GET /patch/timeline", a.patchTimeline)
	m.HandleFunc("GET /scope", a.scope)
	m.HandleFunc("GET /tv", a.tv)
	m.HandleFunc("GET /search", a.search)
	m.HandleFunc("GET /api/metrics", a.apiMetrics)
	m.HandleFunc("GET /api/suggest", a.suggest)
	m.HandleFunc("GET /palette", a.palette)
	m.HandleFunc("GET /leds", a.leds)
	m.HandleFunc("GET /rail", a.rail)
	m.HandleFunc("GET /about", a.about)
	m.HandleFunc("POST /clear", a.clear)
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	m.Handle("GET /static/", staticHandler())
	return secure(m)
}

// secure adds conservative response headers to every response.
func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.ServeHTTP(w, r)
	})
}

// staticHandler serves the embedded assets with content-hash ETags so browsers revalidate cheaply (304).
func staticHandler() http.Handler {
	files := http.FileServerFS(staticFS)
	etags := map[string]string{}
	fs.WalkDir(staticFS, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, err := staticFS.ReadFile(p); err == nil {
				sum := sha256.Sum256(b)
				etags["/"+p] = `"` + hex.EncodeToString(sum[:8]) + `"`
			}
		}
		return nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if e, ok := etags[r.URL.Path]; ok {
			w.Header().Set("ETag", e)
			w.Header().Set("Cache-Control", "no-cache")
			if r.Header.Get("If-None-Match") == e {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}
