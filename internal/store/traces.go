package store

import (
	"context"

	"oteloscope/internal/model"
	"oteloscope/internal/store/sqlcgen"
)

// TraceRow summarises one trace in a list.
type TraceRow struct {
	TraceID     string
	Start, End  int64
	Spans       int
	Errors      int
	Services    int
	Root        string // name of the root span
	RootService string
}

// Dur is the wall-clock duration of the trace in nanoseconds.
func (t TraceRow) Dur() int64 { return t.End - t.Start }

// ListTraces returns one page of traces and the total number of matches. Sort is one of
// "" (newest first), "slow", "spans" or "errors".
func (s *Store) ListTraces(ctx context.Context, f Query) ([]TraceRow, int, error) {
	scoped := boolInt(f.fts() != "" || f.Service != "")
	count, err := s.q.CountTraces(ctx, sqlcgen.CountTracesParams{
		Scoped: scoped, Q: f.fts(), Svc: f.Service, ErrorsOnly: boolInt(f.ErrorsOnly), Since: f.Since, Until: f.until()})
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListTraces(ctx, sqlcgen.ListTracesParams{
		Sort: f.Sort, Scoped: scoped, Q: f.fts(), Svc: f.Service, ErrorsOnly: boolInt(f.ErrorsOnly),
		Since: f.Since, Until: f.until(), Off: int64(f.Offset), Lim: int64(f.Limit)})
	if err != nil {
		return nil, 0, err
	}
	out := make([]TraceRow, len(rows))
	for i, r := range rows {
		out[i] = TraceRow{TraceID: r.TraceID, Start: r.StartNs, End: r.EndNs, Spans: int(r.Spans), Errors: int(r.Errors),
			Services: int(r.Services), Root: r.Root, RootService: r.RootService}
	}
	return out, int(count), nil
}

// TraceSpans returns all spans of a trace in start order.
func (s *Store) TraceSpans(ctx context.Context, traceID string) ([]model.Span, error) {
	rows, err := s.q.GetTraceSpans(ctx, traceID)
	if err != nil {
		return nil, err
	}
	out := make([]model.Span, len(rows))
	for i, r := range rows {
		out[i] = model.Span{ID: r.ID, TraceID: r.TraceID, SpanID: r.SpanID, ParentID: r.ParentID, Service: r.Service, Name: r.Name, Kind: r.Kind,
			Start: r.StartNs, End: r.EndNs, Error: r.Error != 0, StatusMsg: r.StatusMsg, Attrs: r.Attrs, Raw: r.Raw}
	}
	return out, nil
}
