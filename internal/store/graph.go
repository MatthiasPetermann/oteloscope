package store

import (
	"context"
	"time"

	"oteloscope/internal/store/sqlcgen"
)

// Edge is one caller to callee relation of the service call graph.
type Edge struct {
	From, To  string
	Calls     int
	Errors    int
	AvgNS     int64
	LastTrace string // a recent trace that contains this call
}

// Edges derives the service call graph from parent/child span pairs that cross a service boundary.
func (s *Store) Edges(ctx context.Context, since, until int64) ([]Edge, error) {
	if until == 0 {
		until = 1<<63 - 1
	}
	rows, err := s.q.ListEdges(ctx, sqlcgen.ListEdgesParams{Since: since, Until: until})
	if err != nil {
		return nil, err
	}
	out := make([]Edge, len(rows))
	for i, r := range rows {
		out[i] = Edge{From: r.Caller, To: r.Callee, Calls: int(r.Calls), Errors: int(r.Errors), AvgNS: r.AvgNs, LastTrace: r.LastTrace}
	}
	return out, nil
}

// EdgeTimeline holds the call graph over time: per edge, calls and errors in each of N equal slices of [Lo, Hi].
type EdgeTimeline struct {
	Lo, Hi int64
	N      int
	Edges  map[string][][2]int // "from>to" -> per slice {calls, errors}
}

// EdgeTimeline buckets the cross-service calls of the window. A zero bound defaults to the extent of all spans.
func (s *Store) EdgeTimeline(ctx context.Context, since, until int64, n int) (EdgeTimeline, error) {
	t := EdgeTimeline{N: n, Edges: map[string][][2]int{}, Lo: since, Hi: until}
	if t.Lo == 0 || t.Hi == 0 {
		ext, err := s.q.GetSpanExtent(ctx)
		if err != nil {
			return t, err
		}
		if t.Lo == 0 {
			t.Lo = ext.Lo
		}
		if t.Hi == 0 {
			t.Hi = ext.Hi
		}
	}
	if t.Hi <= t.Lo {
		t.Hi = t.Lo + 1
	}
	rows, err := s.q.ListEdgeTimeline(ctx, sqlcgen.ListEdgeTimelineParams{Lo: t.Lo, Buckets: int64(n), Span: t.Hi - t.Lo + 1, Hi: t.Hi})
	if err != nil {
		return t, err
	}
	for _, r := range rows {
		k := r.Caller + ">" + r.Callee
		if t.Edges[k] == nil {
			t.Edges[k] = make([][2]int, n)
		}
		if r.Bucket >= 0 && int(r.Bucket) < n {
			t.Edges[k][r.Bucket] = [2]int{int(r.Calls), int(r.Errors)}
		}
	}
	return t, nil
}

// Traffic is the recent load per service: spans and failures per time bin, and the number of logs.
type Traffic struct {
	Spans, Errors []int // per bin
	Logs          int
}

// RecentTraffic summarises what each service sent in the window [now-window, now], with spans split into bins.
func (s *Store) RecentTraffic(ctx context.Context, now time.Time, window time.Duration, bins int) (map[string]*Traffic, error) {
	hi := now.UnixNano()
	lo := hi - window.Nanoseconds()
	step := window.Nanoseconds() / int64(bins)
	out := map[string]*Traffic{}
	get := func(n string) *Traffic {
		if out[n] == nil {
			out[n] = &Traffic{Spans: make([]int, bins), Errors: make([]int, bins)}
		}
		return out[n]
	}
	spans, err := s.q.ListSpanTraffic(ctx, sqlcgen.ListSpanTrafficParams{Lo: lo, Step: step, Hi: hi})
	if err != nil {
		return nil, err
	}
	for _, r := range spans {
		t := get(r.Service)
		b := min(max(int(r.Bin), 0), bins-1)
		t.Spans[b] += int(r.N)
		t.Errors[b] += int(r.Errors)
	}
	logs, err := s.q.ListLogTraffic(ctx, sqlcgen.ListLogTrafficParams{Lo: lo, Hi: hi})
	if err != nil {
		return nil, err
	}
	for _, r := range logs {
		get(r.Service).Logs = int(r.N)
	}
	return out, nil
}
