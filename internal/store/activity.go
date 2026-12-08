package store

import (
	"context"

	"oteloscope/internal/store/sqlcgen"
)

// Signal names one of the three telemetry signals.
type Signal string

// The signals; their string values match the OTLP endpoint names and the counters table.
const (
	Traces  Signal = "traces"
	Metrics Signal = "metrics"
	Logs    Signal = "logs"
)

// Extent is the number of records matching a query and the time span they cover.
type Extent struct {
	N      int
	Lo, Hi int64 // unix nanoseconds; zero when N is 0
}

// Extent reports how many records of a signal match the query (ignoring its time window) and when they occurred.
func (s *Store) Extent(ctx context.Context, sig Signal, f Query) (Extent, error) {
	var n, lo, hi int64
	var err error
	switch sig {
	case Logs:
		switch {
		case f.Trace != "":
			var r sqlcgen.LogExtentByTraceRow
			r, err = s.q.LogExtentByTrace(ctx, sqlcgen.LogExtentByTraceParams{Trace: f.Trace, Svc: f.Service, MinSev: int64(f.MinSev), Q: f.fts()})
			n, lo, hi = r.N, r.Lo, r.Hi
		case f.Service != "":
			var r sqlcgen.LogExtentByServiceRow
			r, err = s.q.LogExtentByService(ctx, sqlcgen.LogExtentByServiceParams{Svc: f.Service, MinSev: int64(f.MinSev), Q: f.fts()})
			n, lo, hi = r.N, r.Lo, r.Hi
		default:
			var r sqlcgen.LogExtentRow
			r, err = s.q.LogExtent(ctx, sqlcgen.LogExtentParams{MinSev: int64(f.MinSev), Q: f.fts()})
			n, lo, hi = r.N, r.Lo, r.Hi
		}
	case Traces:
		if f.Service != "" {
			var r sqlcgen.SpanExtentByServiceRow
			r, err = s.q.SpanExtentByService(ctx, sqlcgen.SpanExtentByServiceParams{Svc: f.Service, Q: f.fts()})
			n, lo, hi = r.N, r.Lo, r.Hi
		} else {
			var r sqlcgen.SpanExtentRow
			r, err = s.q.SpanExtent(ctx, f.fts())
			n, lo, hi = r.N, r.Lo, r.Hi
		}
	default:
		var r sqlcgen.PointExtentRow
		r, err = s.q.PointExtent(ctx, sqlcgen.PointExtentParams{Q: f.fts(), Svc: f.Service, Type: f.Type})
		n, lo, hi = r.N, r.Lo, r.Hi
	}
	return Extent{N: int(n), Lo: lo, Hi: hi}, err
}

// BinCount is the number of records and failures in one time bin.
type BinCount struct{ N, Err int }

// Bins counts the records of a signal in nbins equal bins of width ns between lo and hi (inclusive).
func (s *Store) Bins(ctx context.Context, sig Signal, f Query, lo, hi, width int64, nbins int) ([]BinCount, error) {
	out := make([]BinCount, nbins)
	put := func(bin, n, e int64) {
		if bin >= 0 && int(bin) < nbins {
			out[bin] = BinCount{int(n), int(e)}
		}
	}
	switch sig {
	case Logs:
		switch {
		case f.Trace != "":
			rows, err := s.q.LogActivityByTrace(ctx, sqlcgen.LogActivityByTraceParams{Trace: f.Trace, Svc: f.Service, Lo: lo, Width: width, Hi: hi, MinSev: int64(f.MinSev), Q: f.fts()})
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				put(r.Bin, r.N, r.Errors)
			}
		case f.Service != "":
			rows, err := s.q.LogActivityByService(ctx, sqlcgen.LogActivityByServiceParams{Svc: f.Service, Lo: lo, Width: width, Hi: hi, MinSev: int64(f.MinSev), Q: f.fts()})
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				put(r.Bin, r.N, r.Errors)
			}
		default:
			rows, err := s.q.LogActivity(ctx, sqlcgen.LogActivityParams{Lo: lo, Width: width, Hi: hi, MinSev: int64(f.MinSev), Q: f.fts()})
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				put(r.Bin, r.N, r.Errors)
			}
		}
	case Traces:
		if f.Service != "" {
			rows, err := s.q.SpanActivityByService(ctx, sqlcgen.SpanActivityByServiceParams{Svc: f.Service, Lo: lo, Width: width, Hi: hi, Q: f.fts()})
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				put(r.Bin, r.N, r.Errors)
			}
		} else {
			rows, err := s.q.SpanActivity(ctx, sqlcgen.SpanActivityParams{Lo: lo, Width: width, Hi: hi, Q: f.fts()})
			if err != nil {
				return nil, err
			}
			for _, r := range rows {
				put(r.Bin, r.N, r.Errors)
			}
		}
	default:
		rows, err := s.q.PointActivity(ctx, sqlcgen.PointActivityParams{Lo: lo, Width: width, Hi: hi, Q: f.fts(), Svc: f.Service, Type: f.Type})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			put(r.Bin, r.N, 0)
		}
	}
	return out, nil
}
