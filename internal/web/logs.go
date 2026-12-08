package web

import (
	"net/http"

	"oteloscope/internal/store"
)

func (a *Server) logs(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 50)
	if f.View == "patterns" {
		a.logPatterns(w, r, f)
		return
	}
	rows, total, err := a.store.ListLogs(r.Context(), f.query())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.render(w, r, "logs", "Logs", f, M{"A": a.activity(r.Context(), store.Logs, f), "Rows": rows, "Pager": pager("/logs", f, total)})
}
