package otlp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestExporterGroupsAndPosts(t *testing.T) {
	var mu sync.Mutex
	got := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[r.URL.Path] = b
		mu.Unlock()
		w.Write([]byte("{}"))
	}))
	defer srv.Close()

	e := NewExporter(srv.URL)
	res := &Resource{Attributes: Attrs{Str("service.name", "svc")}}
	now := time.Now()
	e.Spans(res, Scope{Name: "t"}, []Span{{TraceID: "a", SpanID: "b", Name: "x", Kind: KindServer, Start: Nanos(now), End: Nanos(now)}})
	e.Logs(res, Scope{Name: "t"}, []LogRecord{{Time: Nanos(now), SeverityText: "INFO", SeverityNumber: 9, Body: Body("hi")}})
	v := 1.5
	e.Metrics(res, Scope{Name: "t"}, []Metric{{Name: "m", Gauge: &Gauge{[]NumberPoint{{Time: Nanos(now), AsDouble: &v}}}}})
	e.Flush(context.Background())

	for _, p := range []string{"/v1/traces", "/v1/logs", "/v1/metrics"} {
		if !json.Valid(got[p]) {
			t.Fatalf("%s: not valid JSON: %q", p, got[p])
		}
	}
	if s := e.Stats(); s.Sent["traces"] != 1 || s.Sent["logs"] != 1 || s.Sent["metrics"] != 1 || s.Failed["traces"] != 0 {
		t.Fatalf("stats %+v", s)
	}
}

func TestExporterRetriesThenFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusServiceUnavailable) }))
	defer srv.Close()
	e := NewExporter(srv.URL)
	e.Spans(&Resource{}, Scope{}, []Span{{Name: "x"}})
	e.Flush(context.Background())
	if s := e.Stats(); s.Failed["traces"] != 1 || e.LastError() == "" {
		t.Fatalf("stats %+v err %q", s, e.LastError())
	}
}
