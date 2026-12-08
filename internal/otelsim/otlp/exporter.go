package otlp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Sink receives finished telemetry. *Exporter implements it; tests use a recorder.
type Sink interface {
	Spans(r *Resource, s Scope, spans []Span)
	Logs(r *Resource, s Scope, logs []LogRecord)
	Metrics(r *Resource, s Scope, m []Metric)
}

type group[T any] struct {
	res   *Resource
	scope Scope
	items []T
}

type queue[T any] struct {
	mu     sync.Mutex
	groups map[string]*group[T]
	n      int
}

func (q *queue[T]) add(r *Resource, s Scope, items []T, limit int) (dropped int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.groups == nil {
		q.groups = map[string]*group[T]{}
	}
	if q.n+len(items) > limit {
		return len(items)
	}
	k := fmt.Sprintf("%p|%s|%s", r, s.Name, s.Version)
	g := q.groups[k]
	if g == nil {
		g = &group[T]{res: r, scope: s}
		q.groups[k] = g
	}
	g.items = append(g.items, items...)
	q.n += len(items)
	return 0
}

func (q *queue[T]) take() []*group[T] {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]*group[T], 0, len(q.groups))
	for _, g := range q.groups {
		out = append(out, g)
	}
	q.groups, q.n = nil, 0
	return out
}

// Stats are cumulative export counters.
type Stats struct {
	Sent, Failed, Dropped map[string]int64
}

// Exporter batches telemetry in memory and posts it to an OTLP/HTTP endpoint as JSON.
type Exporter struct {
	base   string
	client *http.Client
	limit  int
	batch  int
	spans  queue[Span]
	logs   queue[LogRecord]
	mets   queue[Metric]

	sent, failed, dropped [3]atomic.Int64
	lastErr               atomic.Value
}

var kinds = [3]string{"traces", "logs", "metrics"}

// NewExporter returns an exporter for endpoint (e.g. http://127.0.0.1:4318).
func NewExporter(endpoint string) *Exporter {
	return &Exporter{
		base:   strings.TrimRight(endpoint, "/"),
		client: &http.Client{Timeout: 10 * time.Second},
		limit:  200_000,
		batch:  1000,
	}
}

func (e *Exporter) Spans(r *Resource, s Scope, v []Span) {
	e.dropped[0].Add(int64(e.spans.add(r, s, v, e.limit)))
}
func (e *Exporter) Logs(r *Resource, s Scope, v []LogRecord) {
	e.dropped[1].Add(int64(e.logs.add(r, s, v, e.limit)))
}
func (e *Exporter) Metrics(r *Resource, s Scope, v []Metric) {
	e.dropped[2].Add(int64(e.mets.add(r, s, v, e.limit)))
}

// Run flushes every interval until ctx ends, then flushes one last time.
func (e *Exporter) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			fctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			e.Flush(fctx)
			cancel()
			return
		case <-t.C:
			// not cancelled with ctx: an in-flight batch must finish rather than be lost on shutdown
			e.Flush(context.WithoutCancel(ctx))
		}
	}
}

// Flush sends everything queued right now.
func (e *Exporter) Flush(ctx context.Context) {
	for _, g := range e.spans.take() {
		for len(g.items) > 0 {
			n := min(e.batch, len(g.items))
			e.post(ctx, 0, TracesRequest{[]ResourceSpans{{*g.res, []ScopeSpans{{g.scope, g.items[:n]}}}}}, n)
			g.items = g.items[n:]
		}
	}
	for _, g := range e.logs.take() {
		for len(g.items) > 0 {
			n := min(e.batch, len(g.items))
			e.post(ctx, 1, LogsRequest{[]ResourceLogs{{*g.res, []ScopeLogs{{g.scope, g.items[:n]}}}}}, n)
			g.items = g.items[n:]
		}
	}
	for _, g := range e.mets.take() {
		for len(g.items) > 0 {
			n := min(e.batch, len(g.items))
			e.post(ctx, 2, MetricsRequest{[]ResourceMetrics{{*g.res, []ScopeMetrics{{g.scope, g.items[:n]}}}}}, n)
			g.items = g.items[n:]
		}
	}
}

func (e *Exporter) post(ctx context.Context, kind int, body any, n int) {
	b, err := json.Marshal(body)
	if err != nil {
		e.failed[kind].Add(int64(n))
		e.lastErr.Store(err.Error())
		return
	}
	for attempt := 0; ; attempt++ {
		err = e.try(ctx, kinds[kind], b)
		if err == nil {
			e.sent[kind].Add(int64(n))
			return
		}
		e.lastErr.Store(err.Error())
		if attempt == 2 || ctx.Err() != nil {
			e.failed[kind].Add(int64(n))
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(200<<attempt) * time.Millisecond):
		}
	}
}

func (e *Exporter) try(ctx context.Context, kind string, b []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.base+"/v1/"+kind, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	io.Copy(io.Discard, res.Body)
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("POST /v1/%s: %s", kind, res.Status)
	}
	return nil
}

// Stats returns a snapshot of the cumulative counters.
func (e *Exporter) Stats() Stats {
	s := Stats{map[string]int64{}, map[string]int64{}, map[string]int64{}}
	for i, k := range kinds {
		s.Sent[k], s.Failed[k], s.Dropped[k] = e.sent[i].Load(), e.failed[i].Load(), e.dropped[i].Load()
	}
	return s
}

// LastError returns the most recent export error, or "".
func (e *Exporter) LastError() string {
	s, _ := e.lastErr.Load().(string)
	return s
}
