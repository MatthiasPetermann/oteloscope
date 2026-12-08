package web

import (
	"net/http"

	"oteloscope/internal/store"
)

func (a *Server) traces(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 20)
	rows, total, err := a.store.ListTraces(r.Context(), f.query())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.render(w, r, "traces", "Traces", f, M{"A": a.activity(r.Context(), store.Traces, f), "Rows": rows, "Pager": pager("/traces", f, total)})
}

func (a *Server) trace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	spans, err := a.store.TraceSpans(r.Context(), id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	if len(spans) == 0 {
		http.NotFound(w, r)
		return
	}
	logs, _, err := a.store.ListLogs(r.Context(), store.Query{Trace: id, Limit: 200, Sort: "old"})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.render(w, r, "trace", "Trace "+short(id, 8), Filter{Range: "all"}, M{"ID": id, "WF": buildWaterfall(spans), "Logs": logs})
}
