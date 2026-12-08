package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"oteloscope/internal/model"
)

var ctx = context.Background()

func open(t *testing.T, retain int) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"), retain)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestFTSQuery(t *testing.T) {
	if got := FTSQuery(`a "b`); got != `"a"* "b"*` {
		t.Fatalf("got %s", got)
	}
	if FTSQuery("   ") != "" {
		t.Fatal("blank text is no filter")
	}
}

// Many exporters writing at once must neither fail nor starve (regression: SQLITE_BUSY under load).
func TestConcurrentWritersDoNotLock(t *testing.T) {
	st := open(t, 200)
	const writers, batches, per = 6, 10, 15
	errc := make(chan error, writers)
	for w := 0; w < writers; w++ {
		go func(w int) {
			for i := 0; i < batches; i++ {
				var b model.Batch
				for k := 0; k < per; k++ {
					b.Spans = append(b.Spans, model.Span{TraceID: fmt.Sprintf("t%d-%d", w, i), SpanID: fmt.Sprintf("s%d", k), Service: "svc", Name: "n", Start: 1, End: 2})
					b.Logs = append(b.Logs, model.LogRec{TS: 1, Service: "svc", Severity: "INFO", Sev: 2, Body: "x"})
				}
				b.Points = append(b.Points, model.MetricPoint{Series: model.Series{Key: fmt.Sprintf("k%d", w), Service: "svc", Name: "m", Type: "gauge"}, TS: int64(i), V: 1, Has: true})
				if err := st.Insert(ctx, b); err != nil {
					errc <- err
					return
				}
			}
			errc <- nil
		}(w)
	}
	for w := 0; w < writers; w++ {
		if err := <-errc; err != nil {
			t.Fatalf("concurrent insert failed: %v", err)
		}
	}
	stats, err := st.Stats(ctx)
	if err != nil || stats.Spans != 200 {
		t.Fatalf("retention keeps the newest 200 spans, got %+v (%v)", stats, err)
	}
}

// The service map joins the span table with itself; it must stay index-only, never touch the wide rows.
func TestEdgeQueryUsesCoveringIndexes(t *testing.T) {
	st := open(t, 1000)
	rows, err := st.db.Query(`EXPLAIN QUERY PLAN SELECT c.service FROM spans c CROSS JOIN spans p ON p.trace_id = c.trace_id AND p.span_id = c.parent_id WHERE c.parent_id <> '' AND p.service <> c.service`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var a, b, c int
		var d string
		rows.Scan(&a, &b, &c, &d)
		plan.WriteString(d + "\n")
	}
	if !strings.Contains(plan.String(), "SCAN c USING COVERING INDEX spans_edge") || !strings.Contains(plan.String(), "SEARCH p USING COVERING INDEX spans_link") {
		t.Fatalf("edge join must be index-only:\n%s", plan.String())
	}
}

func TestListQueriesPickTheirIndexes(t *testing.T) {
	st := open(t, 1000)
	plan := func(query string, args ...any) string {
		t.Helper()
		rows, err := st.db.Query("EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out strings.Builder
		for rows.Next() {
			var a, b, c int
			var d string
			rows.Scan(&a, &b, &c, &d)
			out.WriteString(d + "\n")
		}
		return out.String()
	}
	if p := plan(`SELECT COUNT(*) FROM logs WHERE ts >= 0 AND ts <= 9 AND sev >= 0`); !strings.Contains(p, "COVERING INDEX logs_ts_sev") {
		t.Fatalf("unfiltered log counts must be index-only:\n%s", p)
	}
	if p := plan(`SELECT COUNT(*) FROM logs WHERE service = 'a' AND ts >= 0 AND ts <= 9 AND sev >= 0`); !strings.Contains(p, "COVERING INDEX logs_service_ts") {
		t.Fatalf("per-service log counts must use the service index:\n%s", p)
	}
}

func TestInsertAndRead(t *testing.T) {
	st := open(t, 1000)
	err := st.Insert(ctx, model.Batch{
		Spans: []model.Span{
			{TraceID: "t1", SpanID: "1", Service: "api", Name: "root", Start: 10, End: 50},
			{TraceID: "t1", SpanID: "2", ParentID: "1", Service: "db", Name: "query", Start: 20, End: 30, Error: true},
		},
		Logs: []model.LogRec{{TS: 15, Service: "api", Severity: "ERROR", Sev: 5, Body: "boom", TraceID: "t1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	traces, total, err := st.ListTraces(ctx, Query{Limit: 10})
	if err != nil || total != 1 || len(traces) != 1 || traces[0].Spans != 2 || traces[0].Errors != 1 || traces[0].Root != "root" || traces[0].Services != 2 {
		t.Fatalf("traces: %+v total %d err %v", traces, total, err)
	}
	if got, _, _ := st.ListTraces(ctx, Query{Limit: 10, Service: "nobody"}); len(got) != 0 {
		t.Fatalf("service filter: %+v", got)
	}
	logs, n, err := st.ListLogs(ctx, Query{Trace: "t1", Limit: 10})
	if err != nil || n != 1 || logs[0].Body != "boom" {
		t.Fatalf("logs by trace: %+v %d %v", logs, n, err)
	}
	edges, err := st.Edges(ctx, 0, 0)
	if err != nil || len(edges) != 1 || edges[0].From != "api" || edges[0].To != "db" || edges[0].Errors != 1 {
		t.Fatalf("edges: %+v %v", edges, err)
	}
	spans, err := st.TraceSpans(ctx, "t1")
	if err != nil || len(spans) != 2 || !spans[1].Error {
		t.Fatalf("trace spans: %+v %v", spans, err)
	}
}
