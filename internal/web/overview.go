package web

import (
	"net/http"

	"oteloscope/internal/store"
)

func (a *Server) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	st, err := a.store.Stats(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	base := Filter{Range: "all", Limit: 5, Page: 1}
	bad, slow, errs := base, base, base
	bad.Errors, slow.Sort, errs.Sev = true, "slow", "ERROR"
	badTraces, _, err1 := a.store.ListTraces(ctx, bad.query())
	slowTraces, _, err2 := a.store.ListTraces(ctx, slow.query())
	errLogs, _, err3 := a.store.ListLogs(ctx, errs.query())
	for _, err := range []error{err1, err2, err3} {
		if err != nil {
			a.fail(w, r, err)
			return
		}
	}
	all := Filter{Range: "all"}
	a.render(w, r, "overview", "Overview", base, M{"ATraces": a.activity(ctx, store.Traces, all), "ALogs": a.activity(ctx, store.Logs, all),
		"Stats": st, "BadTraces": badTraces, "SlowTraces": slowTraces, "ErrLogs": errLogs})
}
