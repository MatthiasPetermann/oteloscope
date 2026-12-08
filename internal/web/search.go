package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"oteloscope/internal/store"
	"strings"
)

func (a *Server) search(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 8)
	data := M{}
	if f.Q != "" {
		ctx, q := r.Context(), f.query()
		tr, tn, err1 := a.store.ListTraces(ctx, q)
		lg, ln, err2 := a.store.ListLogs(ctx, q)
		me, mn, err3 := a.store.ListSeries(ctx, q)
		for _, err := range []error{err1, err2, err3} {
			if err != nil {
				a.fail(w, r, err)
				return
			}
		}
		data = M{"Traces": tr, "TraceN": tn, "Logs": lg, "LogN": ln, "Series": me, "SeriesN": mn, "Searched": true}
	}
	a.render(w, r, "search", "Search", f, data)
}

func (a *Server) suggest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	jsonEnc(w, a.suggestions(r.Context(), strings.TrimSpace(r.URL.Query().Get("q"))))
}

// Suggest is one entry of the command palette.
type Suggest struct{ Kind, Code, Title, Sub, Href string }

// suggestions finds services, metric series, spans and logs matching the text, plus a full-text search entry.
func (a *Server) suggestions(ctx context.Context, q string) []Suggest {
	out := []Suggest{}
	if store.FTSQuery(q) == "" {
		return out
	}
	lq := strings.ToLower(q)
	if svcs, err := a.store.Services(ctx); err == nil {
		for _, sv := range svcs {
			if strings.Contains(strings.ToLower(sv.Name), lq) {
				out = append(out, Suggest{"service", "SVC", sv.Name, fmt.Sprintf("%d spans · %d logs · %d series", sv.Spans, sv.Logs, sv.Series), "/traces?service=" + url.QueryEscape(sv.Name)})
			}
		}
	}
	hits := a.store.Search(ctx, q)
	for _, h := range hits.Series {
		out = append(out, Suggest{"metric", "SER", h.Name, h.Type + " · " + h.Service, fmt.Sprintf("/metrics/%d", h.ID)})
	}
	for _, h := range hits.Spans {
		out = append(out, Suggest{"trace", "SPN", h.Name, h.Service + " · latest " + short(h.TraceID, 8), "/traces/" + url.PathEscape(h.TraceID)})
	}
	for _, h := range hits.Logs {
		out = append(out, Suggest{"log", "MSG", short(h.Body, 90), h.Severity + " · " + h.Service, "/logs?q=" + url.QueryEscape(q)})
	}
	return append(out, Suggest{"search", "FND", "Search everything for “" + q + "”", "traces · logs · metrics", "/search?q=" + url.QueryEscape(q)})
}

// paletteBase are the palette commands. Every command has a unique three-letter code that can be typed.
// Links with href "#" are handled client-side via data-act.
var paletteBase = []Suggest{
	{"go", "OVW", "Overview", "Dashboard and services", "/"},
	{"go", "TRC", "Traces", "All traces", "/traces"},
	{"go", "MTR", "Metrics", "Consolidated series", "/metrics"},
	{"go", "LOG", "Logs", "Log stream", "/logs"},
	{"go", "PCH", "Patchbay", "Service call map and routing", "/patch"},
	{"go", "SCP", "Scope", "Multi-channel live scope fed by the patchbay", "/scope"},
	{"go", "SCH", "Search", "Full-text search page", "/search"},
	{"do", "FLD", "Failed traces", "Traces with errors", "/traces?errors=1"},
	{"do", "SLW", "Slowest traces", "Sorted by duration", "/traces?sort=slow"},
	{"do", "ERL", "Error logs", "ERROR and above", "/logs?sev=ERROR"},
	{"do", "WRN", "Warnings and worse", "WARN and above", "/logs?sev=WARN"},
	{"do", "L5M", "Logs, last 5 minutes", "Short window", "/logs?range=5m"},
	{"do", "T1H", "Traces, last hour", "Recent traces", "/traces?range=1h"},
	{"do", "HST", "Histograms", "Latency distributions", "/metrics?type=histogram"},
	{"do", "GAU", "Gauges", "Point-in-time values", "/metrics?type=gauge"},
	{"do", "CTR", "Counters", "Monotonic sums", "/metrics?type=sum"},
	{"act", "RUN", "Run / stop", "Toggle live refresh", "#run"},
	{"act", "TVM", "TV mode", "Wall display: fullscreen with live feed (key v)", "#tv"},
	{"act", "CLR", "Clear time window", "Remove from/to filter", "#clear"},
}

// palette renders the command-palette result list as an HTML fragment for htmx.
// Typing a command's three-letter code ranks it first.
func (a *Server) palette(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	lq := strings.ToLower(q)
	var exact, prefix, rest []Suggest
	for _, it := range paletteBase {
		code := strings.ToLower(it.Code)
		switch {
		case q == "":
			rest = append(rest, it)
		case code == lq:
			exact = append(exact, it)
		case strings.HasPrefix(code, lq):
			prefix = append(prefix, it)
		case strings.Contains(strings.ToLower(it.Title+" "+it.Sub), lq):
			rest = append(rest, it)
		}
	}
	items := append(append(exact, prefix...), rest...)
	items = append(items, a.suggestions(r.Context(), q)...)
	a.fragment(w, "palette", items)
}
