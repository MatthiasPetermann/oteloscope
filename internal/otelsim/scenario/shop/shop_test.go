package shop

import (
	"strconv"
	"testing"
	"time"

	"oteloscope/internal/otelsim/otlp"
)

type recorder struct {
	spans   map[string][]otlp.Span // by service
	logs    int
	metrics map[string]*otlp.Metric
}

func svcName(r *otlp.Resource) string {
	for _, a := range r.Attributes {
		if a.Key == "service.name" {
			return *a.Value.String
		}
	}
	return ""
}

func (r *recorder) Spans(res *otlp.Resource, _ otlp.Scope, s []otlp.Span) {
	r.spans[svcName(res)] = append(r.spans[svcName(res)], s...)
}
func (r *recorder) Logs(_ *otlp.Resource, _ otlp.Scope, l []otlp.LogRecord) { r.logs += len(l) }
func (r *recorder) Metrics(_ *otlp.Resource, _ otlp.Scope, m []otlp.Metric) {
	for i := range m {
		r.metrics[m[i].Name] = &m[i]
	}
}

func TestSimulationProducesAllSignals(t *testing.T) {
	rec := &recorder{spans: map[string][]otlp.Span{}, metrics: map[string]*otlp.Metric{}}
	start := time.Unix(1_800_000_000, 0)
	w := NewWorld(Config{Rate: 20, Seed: 42, MetricInterval: 5 * time.Second}, rec, start)
	now := start
	for i := 0; i < 1500; i++ {
		now = now.Add(100 * time.Millisecond)
		if i == 700 {
			for _, n := range incidentNames {
				w.Trigger(n, 20*time.Second)
			}
		}
		w.Trace(now)
		if i%7 == 0 {
			w.Cron(now)
		}
		if i%50 == 0 {
			w.Tick(now, 5*time.Second)
		}
	}

	// every service delivers spans and the topology spans at least 15 services
	if len(rec.spans) < 15 {
		t.Fatalf("only %d services produced spans", len(rec.spans))
	}
	ids := map[string]otlp.Span{}
	var errs, cross int
	for _, list := range rec.spans {
		for _, s := range list {
			ids[s.SpanID] = s
		}
	}
	for svc, list := range rec.spans {
		for _, s := range list {
			a, _ := strconv.ParseInt(s.Start, 10, 64)
			b, _ := strconv.ParseInt(s.End, 10, 64)
			if b < a {
				t.Fatalf("%s %q ends before it starts", svc, s.Name)
			}
			if len(s.TraceID) != 32 || len(s.SpanID) != 16 {
				t.Fatalf("bad ids on %q", s.Name)
			}
			if s.Status.Code == otlp.StatusError {
				errs++
			}
			if s.ParentSpanID != "" {
				p, ok := ids[s.ParentSpanID]
				if !ok {
					t.Fatalf("%s %q: parent %s missing", svc, s.Name, s.ParentSpanID)
				}
				if p.TraceID != s.TraceID {
					t.Fatalf("%q parent in another trace", s.Name)
				}
				if ps, _ := strconv.ParseInt(p.Start, 10, 64); a < ps {
					t.Fatalf("%s %q starts before its parent", svc, s.Name)
				}
				cross++
			}
			if b > now.UnixNano() {
				t.Fatalf("%s %q ends in the future", svc, s.Name)
			}
		}
	}
	if errs == 0 || cross == 0 {
		t.Fatalf("errors=%d cross=%d", errs, cross)
	}
	if rec.logs < 500 {
		t.Fatalf("only %d logs", rec.logs)
	}
	var gauge, sum, hist, exp, summ bool
	for _, m := range rec.metrics {
		gauge = gauge || m.Gauge != nil
		sum = sum || m.Sum != nil
		hist = hist || m.Histogram != nil
		exp = exp || m.ExpHist != nil
		summ = summ || m.Summary != nil
	}
	if !(gauge && sum && hist && exp && summ) {
		t.Fatalf("metric kinds missing: gauge=%v sum=%v hist=%v exp=%v summary=%v", gauge, sum, hist, exp, summ)
	}
	for _, n := range []string{"http.server.request.duration", "db.client.operation.duration", "postgresql.commits", "pulsar.subscription.backlog", "process.runtime.go.goroutines", "shop.orders.placed"} {
		if rec.metrics[n] == nil {
			t.Errorf("metric %s missing", n)
		}
	}
}

func TestDeterministicForSeed(t *testing.T) {
	count := func() int {
		rec := &recorder{spans: map[string][]otlp.Span{}, metrics: map[string]*otlp.Metric{}}
		w := NewWorld(Config{Rate: 10, Seed: 7}, rec, time.Unix(1_800_000_000, 0))
		for i := 0; i < 200; i++ {
			w.Trace(time.Unix(1_800_000_000, 0).Add(time.Duration(i) * time.Second))
		}
		n := 0
		for _, l := range rec.spans {
			n += len(l)
		}
		return n
	}
	if a, b := count(), count(); a != b {
		t.Fatalf("not deterministic: %d vs %d", a, b)
	}
}
