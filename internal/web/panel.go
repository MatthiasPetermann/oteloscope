package web

import (
	"log/slog"
	"net/http"
	"time"
)

// leds renders the front-panel indicator lamps; polled by htmx so they follow live ingest.
func (a *Server) leds(w http.ResponseWriter, r *http.Request) {
	lamps, err := a.lamps(r.Context(), time.Now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.fragment(w, "leds", lamps)
}

// rail renders the live feed shown beside the page on very wide screens.
func (a *Server) rail(w http.ResponseWriter, r *http.Request) {
	ev, err := a.feed(r.Context(), 16)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.fragment(w, "rail", ev)
}

// about renders the info popup behind the logo.
func (a *Server) about(w http.ResponseWriter, r *http.Request) {
	sv, err := a.store.SQLiteVersion(r.Context())
	if err != nil {
		sv = "—"
	}
	a.fragment(w, "about", buildAbout(sv))
}

// clear deletes all stored telemetry.
func (a *Server) clear(w http.ResponseWriter, r *http.Request) {
	if err := a.store.Clear(r.Context()); err != nil {
		a.fail(w, r, err)
		return
	}
	a.edges.clear()
	slog.Info("all telemetry deleted")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// fragment renders a named template without the page layout.
func (a *Server) fragment(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("rendering template failed", "template", name, "err", err)
	}
}
