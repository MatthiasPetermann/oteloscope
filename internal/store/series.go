package store

import (
	"context"
	"database/sql"

	"oteloscope/internal/model"
	"oteloscope/internal/store/sqlcgen"
)

// MaxExemplarsPerSeries bounds the exemplars kept per metric series.
const MaxExemplarsPerSeries = 60

func seriesFrom(id int64, key, service, scope, name, desc, unit, typ, attrs string, first, last, samples, valued int64, sum, mn, mx, lastV float64,
	lastRaw string, temp int64, hcount, hsum float64, hmin, hmax sql.NullFloat64, bounds, buckets string) model.Series {
	return model.Series{ID: id, Key: key, Service: service, Scope: scope, Name: name, Desc: desc, Unit: unit, Type: typ, Attrs: attrs,
		First: first, Last: last, Samples: samples, Valued: valued, Sum: sum, Min: mn, Max: mx, LastV: lastV, LastRaw: lastRaw,
		Temp: int(temp), HCount: hcount, HSum: hsum, HMin: hmin.Float64, HMax: hmax.Float64, HasMM: hmax.Valid, Bounds: bounds, Buckets: buckets}
}

// ListSeries returns one page of metric series and the total number of matches. Sort is "name",
// "samples" or "" / "new" (most recently updated first).
func (s *Store) ListSeries(ctx context.Context, f Query) ([]model.Series, int, error) {
	total, err := s.q.CountSeries(ctx, sqlcgen.CountSeriesParams{Q: f.fts(), Svc: f.Service, Type: f.Type, Since: f.Since, Until: f.until()})
	if err != nil {
		return nil, 0, err
	}
	var out []model.Series
	add := func(r sqlcgen.ListSeriesRow) {
		out = append(out, seriesFrom(r.ID, r.Key, r.Service, r.Scope, r.Name, r.Description, r.Unit, r.Type, r.Attrs, r.FirstNs, r.LastNs, r.Samples, r.Valued,
			r.Sum, r.MinVal, r.MaxVal, r.LastVal, r.LastRaw, r.Temp, r.Hcount, r.Hsum, r.Hmin, r.Hmax, r.Bounds, r.Buckets))
	}
	switch f.Sort {
	case "name":
		rows, err := s.q.ListSeriesByName(ctx, sqlcgen.ListSeriesByNameParams{Q: f.fts(), Svc: f.Service, Type: f.Type, Since: f.Since, Until: f.until(), Off: int64(f.Offset), Lim: int64(f.Limit)})
		if err != nil {
			return nil, 0, err
		}
		for _, r := range rows {
			add(sqlcgen.ListSeriesRow(r))
		}
	case "samples":
		rows, err := s.q.ListSeriesBySamples(ctx, sqlcgen.ListSeriesBySamplesParams{Q: f.fts(), Svc: f.Service, Type: f.Type, Since: f.Since, Until: f.until(), Off: int64(f.Offset), Lim: int64(f.Limit)})
		if err != nil {
			return nil, 0, err
		}
		for _, r := range rows {
			add(sqlcgen.ListSeriesRow(r))
		}
	default:
		rows, err := s.q.ListSeries(ctx, sqlcgen.ListSeriesParams{Q: f.fts(), Svc: f.Service, Type: f.Type, Since: f.Since, Until: f.until(), Off: int64(f.Offset), Lim: int64(f.Limit)})
		if err != nil {
			return nil, 0, err
		}
		for _, r := range rows {
			add(r)
		}
	}
	return out, int(total), nil
}

// Series returns one series by id (sql.ErrNoRows if it does not exist).
func (s *Store) Series(ctx context.Context, id int64) (model.Series, error) {
	r, err := s.q.GetSeries(ctx, id)
	if err != nil {
		return model.Series{}, err
	}
	return seriesFrom(r.ID, r.Key, r.Service, r.Scope, r.Name, r.Description, r.Unit, r.Type, r.Attrs, r.FirstNs, r.LastNs, r.Samples, r.Valued,
		r.Sum, r.MinVal, r.MaxVal, r.LastVal, r.LastRaw, r.Temp, r.Hcount, r.Hsum, r.Hmin, r.Hmax, r.Bounds, r.Buckets), nil
}

// Points returns the newest n points of a series inside the window (0 = open), oldest first.
func (s *Store) Points(ctx context.Context, id int64, n int, since, until int64) ([]model.Point, error) {
	if until == 0 {
		until = 1<<63 - 1
	}
	rows, err := s.q.ListSeriesPoints(ctx, sqlcgen.ListSeriesPointsParams{SeriesID: id, Since: since, Until: until, Lim: int64(n)})
	if err != nil {
		return nil, err
	}
	out := make([]model.Point, len(rows))
	for i, r := range rows {
		out[i] = model.Point{TS: r.Ts, V: r.Value}
	}
	return out, nil
}

// BucketRow is the bucket distribution of one histogram export.
type BucketRow struct {
	TS     int64
	Counts string // JSON array of per-bucket counts
}

// Buckets returns the stored per-export bucket distributions of a series inside the window, oldest first.
func (s *Store) Buckets(ctx context.Context, id int64, since, until int64) ([]BucketRow, error) {
	if until == 0 {
		until = 1<<63 - 1
	}
	rows, err := s.q.ListSeriesBuckets(ctx, sqlcgen.ListSeriesBucketsParams{SeriesID: id, Since: since, Until: until})
	if err != nil {
		return nil, err
	}
	out := make([]BucketRow, len(rows))
	for i, r := range rows {
		out[i] = BucketRow{TS: r.Ts, Counts: r.Counts}
	}
	return out, nil
}

// SeriesExemplars returns the exemplars of a series inside the window, oldest first.
func (s *Store) SeriesExemplars(ctx context.Context, id, since, until int64) ([]model.Exemplar, error) {
	if until == 0 {
		until = 1<<63 - 1
	}
	rows, err := s.q.ListSeriesExemplars(ctx, sqlcgen.ListSeriesExemplarsParams{SeriesID: id, Since: since, Until: until})
	if err != nil {
		return nil, err
	}
	out := make([]model.Exemplar, len(rows))
	for i, r := range rows {
		out[i] = model.Exemplar{TS: r.Ts, V: r.Value, TraceID: r.TraceID, SpanID: r.SpanID}
	}
	return out, nil
}
