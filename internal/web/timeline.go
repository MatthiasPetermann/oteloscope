package web

import (
	"encoding/json"
	"net/http"
)

// timelineBuckets is the number of time slices the service map can be played back in.
const timelineBuckets = 48

// patchTimeline serves the call graph over time as JSON for the map's transport bar.
func (a *Server) patchTimeline(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 1)
	t, err := a.store.EdgeTimeline(r.Context(), f.since(), f.until(), timelineBuckets)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"lo": t.Lo, "hi": t.Hi, "n": t.N, "edges": t.Edges})
}
