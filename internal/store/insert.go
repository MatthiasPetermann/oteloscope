package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"oteloscope/internal/model"
	"oteloscope/internal/store/sqlcgen"
)

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func nullFloat(ok bool, v float64) sql.NullFloat64 { return sql.NullFloat64{Float64: v, Valid: ok} }

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// applyHist folds a histogram point into the series totals and derives the interval mean
// (the value charted). Cumulative points are diffed against the previous export.
func applyHist(ctx context.Context, q *sqlcgen.Queries, p *model.MetricPoint) (count, sum, hmin, hmax float64, bounds, buckets string, err error) {
	h := p.Hist
	prev, err := q.GetSeriesHistState(ctx, p.Series.Key)
	exists := err == nil
	if err == sql.ErrNoRows {
		err = nil
	}
	if err != nil {
		return
	}
	nb, nbk := jsonText(h.Bounds), jsonText(h.Buckets)
	dc, ds := h.Count, h.Sum
	delta := h.Buckets
	count, sum, bounds, buckets = h.Count, h.Sum, nb, nbk
	hmin, hmax = h.Min, h.Max
	if exists {
		mergeMM := func() {
			if prev.Hmin.Valid && (!h.HasMM || prev.Hmin.Float64 < hmin) {
				hmin = prev.Hmin.Float64
			}
			if prev.Hmax.Valid && (!h.HasMM || prev.Hmax.Float64 > hmax) {
				hmax = prev.Hmax.Float64
			}
		}
		switch {
		case p.Series.Temp == 1:
			count, sum = prev.Hcount+h.Count, prev.Hsum+h.Sum
			var pb []float64
			json.Unmarshal([]byte(prev.Buckets), &pb)
			if prev.Bounds == nb && len(pb) == len(h.Buckets) {
				for i := range pb {
					pb[i] += h.Buckets[i]
				}
				buckets = jsonText(pb)
			}
			mergeMM()
		case p.TS >= prev.LastNs && h.Count >= prev.Hcount:
			dc, ds = h.Count-prev.Hcount, h.Sum-prev.Hsum
			var pb []float64
			json.Unmarshal([]byte(prev.Buckets), &pb)
			if prev.Bounds == nb && len(pb) == len(h.Buckets) {
				delta = make([]float64, len(pb))
				for i := range pb {
					delta[i] = max(0, h.Buckets[i]-pb[i])
				}
			}
		case p.TS >= prev.LastNs: // counter reset: new totals replace old
		default: // out of order cumulative export: keep totals
			dc, count, sum, delta = 0, prev.Hcount, prev.Hsum, nil
			bounds, buckets, hmin, hmax = prev.Bounds, prev.Buckets, prev.Hmin.Float64, prev.Hmax.Float64
		}
	}
	if dc > 0 {
		p.V, p.Has = ds/dc, true
		if len(h.Bounds) > 0 && len(delta) == len(h.Bounds)+1 {
			p.Delta = delta
		}
	}
	return
}

// Insert stores a decoded batch in one transaction and applies the retention limits.
func (s *Store) Insert(ctx context.Context, b model.Batch) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := s.q.WithTx(tx)

	for _, sp := range b.Spans {
		if err := q.InsertSpan(ctx, sqlcgen.InsertSpanParams{
			TraceID: sp.TraceID, SpanID: sp.SpanID, ParentID: sp.ParentID, Service: sp.Service, Name: sp.Name, Kind: sp.Kind,
			StartNs: sp.Start, EndNs: sp.End, Error: boolInt(sp.Error), StatusMsg: sp.StatusMsg, Attrs: sp.Attrs, Raw: sp.Raw,
		}); err != nil {
			return err
		}
	}
	for _, l := range b.Logs {
		if err := q.InsertLog(ctx, sqlcgen.InsertLogParams{
			Ts: l.TS, Service: l.Service, Severity: l.Severity, Sev: int64(l.Sev), Body: l.Body, TraceID: l.TraceID, SpanID: l.SpanID, Attrs: l.Attrs, Raw: l.Raw,
		}); err != nil {
			return err
		}
	}

	touched := map[int64]bool{}
	for _, p := range b.Points {
		var hc, hs, hmn, hmx float64
		var hb, hk string
		if p.Hist != nil {
			if hc, hs, hmn, hmx, hb, hk, err = applyHist(ctx, q, &p); err != nil {
				return err
			}
		}
		se := p.Series
		valued, v := int64(0), 0.0
		if p.Has {
			valued, v = 1, p.V
		}
		id, err := q.UpsertSeries(ctx, sqlcgen.UpsertSeriesParams{
			Key: se.Key, Service: se.Service, Scope: se.Scope, Name: se.Name, Description: se.Desc, Unit: se.Unit, Type: se.Type, Attrs: se.Attrs,
			Ts: p.TS, Valued: valued, Value: v, Observed: nullFloat(p.Has, v), LastRaw: se.LastRaw,
		})
		if err != nil {
			return err
		}
		if p.Hist != nil {
			if err := q.UpdateSeriesHist(ctx, sqlcgen.UpdateSeriesHistParams{
				Temp: int64(se.Temp), Hcount: hc, Hsum: hs, Hmin: nullFloat(p.Hist.HasMM, hmn), Hmax: nullFloat(p.Hist.HasMM, hmx),
				Bounds: sql.NullString{String: hb, Valid: true}, Buckets: sql.NullString{String: hk, Valid: true}, ID: id,
			}); err != nil {
				return err
			}
		} else if err := q.UpdateSeriesTemporality(ctx, sqlcgen.UpdateSeriesTemporalityParams{Temp: int64(se.Temp), ID: id}); err != nil {
			return err
		}
		if p.Delta != nil {
			if err := q.InsertBuckets(ctx, sqlcgen.InsertBucketsParams{SeriesID: id, Ts: p.TS, Counts: jsonText(p.Delta)}); err != nil {
				return err
			}
			if err := q.TrimBuckets(ctx, sqlcgen.TrimBucketsParams{SeriesID: id, Keep: pointsPerSeries}); err != nil {
				return err
			}
		}
		for _, e := range p.Ex {
			if err := q.InsertExemplar(ctx, sqlcgen.InsertExemplarParams{SeriesID: id, Ts: e.TS, Value: e.V, TraceID: e.TraceID, SpanID: e.SpanID}); err != nil {
				return err
			}
		}
		if len(p.Ex) > 0 {
			if err := q.TrimExemplars(ctx, sqlcgen.TrimExemplarsParams{SeriesID: id, Keep: MaxExemplarsPerSeries}); err != nil {
				return err
			}
		}
		if p.Has {
			if err := q.InsertPoint(ctx, sqlcgen.InsertPointParams{SeriesID: id, Ts: p.TS, Value: p.V}); err != nil {
				return err
			}
			touched[id] = true
		}
	}
	for id := range touched {
		if err := q.TrimPoints(ctx, sqlcgen.TrimPointsParams{SeriesID: id, Keep: pointsPerSeries}); err != nil {
			return err
		}
	}

	now := time.Now().UnixNano()
	for _, c := range []struct {
		kind  string
		n     int
		prune func(context.Context, int64) error
	}{{"traces", len(b.Spans), q.PruneSpans}, {"logs", len(b.Logs), q.PruneLogs}, {"metrics", len(b.Points), nil}} {
		if c.n == 0 {
			continue
		}
		if err := q.BumpCounter(ctx, sqlcgen.BumpCounterParams{Kind: c.kind, N: int64(c.n), LastNs: now}); err != nil {
			return err
		}
		if c.prune != nil {
			if err := c.prune(ctx, int64(s.retain)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
