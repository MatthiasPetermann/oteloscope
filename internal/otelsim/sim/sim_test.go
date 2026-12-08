package sim

import (
	"testing"
	"time"

	"oteloscope/internal/otelsim/otlp"
)

type rec struct {
	spans   []otlp.Span
	logs    []otlp.LogRecord
	metrics []otlp.Metric
}

func (r *rec) Spans(_ *otlp.Resource, _ otlp.Scope, s []otlp.Span) { r.spans = append(r.spans, s...) }
func (r *rec) Logs(_ *otlp.Resource, _ otlp.Scope, l []otlp.LogRecord) {
	r.logs = append(r.logs, l...)
}
func (r *rec) Metrics(_ *otlp.Resource, _ otlp.Scope, m []otlp.Metric) {
	r.metrics = append(r.metrics, m...)
}

func TestTraceTimingAndCorrelation(t *testing.T) {
	r := NewRand(1)
	a, b := NewService("a", "1", "go", "a", 1), NewService("b", "1", "go", "b", 1)
	tr := NewTrace(r)
	root := tr.Root(a.Instances[0], "root", otlp.KindServer)
	root.Work(time.Millisecond)
	c := root.Child(b.Instances[0], "child", otlp.KindServer)
	c.Work(5*time.Millisecond).Log("INFO", "hello")
	c.End()
	root.Fail("boom", "failed")
	root.End()

	out := &rec{}
	now := time.Unix(1_800_000_000, 0)
	(&Emitter{Sink: out}).Emit(tr, now)
	if len(out.spans) != 2 || len(out.logs) != 1 {
		t.Fatalf("spans=%d logs=%d", len(out.spans), len(out.logs))
	}
	var child, parent otlp.Span
	for _, s := range out.spans {
		if s.Name == "child" {
			child = s
		} else {
			parent = s
		}
	}
	if child.ParentSpanID != parent.SpanID || parent.Status.Code != otlp.StatusError {
		t.Fatalf("parent link or status wrong: %+v", child)
	}
	if parent.End != otlp.Nanos(now) {
		t.Fatalf("trace must end at emission time: %s vs %s", parent.End, otlp.Nanos(now))
	}
	if out.logs[0].SpanID != child.SpanID || out.logs[0].TraceID != child.TraceID {
		t.Fatal("log not correlated")
	}
}

func TestMeterKinds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	m := NewMeter(now)
	in := NewService("svc", "1", "go", "s", 1).Instances[0]
	defs := map[Kind]*Def{Counter: {Name: "c", Kind: Counter, Int: true}, Gauge: {Name: "g", Kind: Gauge},
		Hist: {Name: "h", Kind: Hist, Bounds: []float64{1, 10}}, ExpHist: {Name: "e", Kind: ExpHist}, Summary: {Name: "s", Kind: Summary}}
	for _, d := range defs {
		for _, v := range []float64{0.5, 3, 30} {
			m.Observe(in, d, v)
		}
	}
	out := &rec{}
	m.Collect(now.Add(5*time.Second), out)
	if len(out.metrics) != 5 {
		t.Fatalf("got %d metrics", len(out.metrics))
	}
	for _, mt := range out.metrics {
		switch mt.Name {
		case "h":
			if got := mt.Histogram.DataPoints[0].Buckets; got[0] != "1" || got[1] != "1" || got[2] != "1" {
				t.Fatalf("buckets %v", got)
			}
		case "c":
			if *mt.Sum.DataPoints[0].AsInt != "34" { // 0.5 + 3 + 30 rounds to 34 (33.5)
				t.Fatalf("counter %v", *mt.Sum.DataPoints[0].AsInt)
			}
		case "e":
			if p := mt.ExpHist.DataPoints[0]; p.Count != "3" || len(p.Positive.Counts) == 0 {
				t.Fatalf("exp hist %+v", p)
			}
		case "s":
			if q := mt.Summary.DataPoints[0].Quantiles; len(q) != 5 || q[4].Value != 30 {
				t.Fatalf("summary %+v", q)
			}
		}
	}
}
