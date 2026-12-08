package store

import (
	"context"
	"sort"
)

// ServiceRow counts what one service has sent.
type ServiceRow struct {
	Name                               string
	Spans, SpanErrors, Logs, LogErrors int
	Series                             int
}

// Services lists every service seen in any signal, with its record counts.
func (s *Store) Services(ctx context.Context) ([]ServiceRow, error) {
	m := map[string]*ServiceRow{}
	get := func(n string) *ServiceRow {
		if m[n] == nil {
			m[n] = &ServiceRow{Name: n}
		}
		return m[n]
	}
	spans, err := s.q.CountSpansByService(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range spans {
		x := get(r.Service)
		x.Spans, x.SpanErrors = int(r.N), int(r.Errors)
	}
	logs, err := s.q.CountLogsByServiceTotals(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range logs {
		x := get(r.Service)
		x.Logs, x.LogErrors = int(r.N), int(r.Errors)
	}
	series, err := s.q.CountSeriesByService(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range series {
		get(r.Service).Series = int(r.N)
	}
	out := make([]ServiceRow, 0, len(m))
	for _, r := range m {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Stats summarises the contents of the database.
type Stats struct {
	Last                        map[string]int64 // last receive time per signal, unix nanoseconds
	Received                    map[string]int   // records received per signal since the database was created
	Spans, Traces, Logs, Series int
	Points                      int
	DBBytes                     int64
}

// Counters returns, per signal, how many records were received and when the last batch arrived.
func (s *Store) Counters(ctx context.Context) (received map[string]int, last map[string]int64, err error) {
	rows, err := s.q.ListCounters(ctx)
	if err != nil {
		return nil, nil, err
	}
	received, last = map[string]int{}, map[string]int64{}
	for _, r := range rows {
		received[r.Kind], last[r.Kind] = int(r.N), r.LastNs
	}
	return received, last, nil
}

// Stats returns the totals shown on the overview page.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	var err error
	if st.Received, st.Last, err = s.Counters(ctx); err != nil {
		return st, err
	}
	t, err := s.q.GetTotals(ctx)
	if err != nil {
		return st, err
	}
	st.Spans, st.Traces, st.Logs, st.Series, st.Points = int(t.Spans), int(t.Traces), int(t.Logs), int(t.Series), int(t.Points)
	st.DBBytes, err = s.q.GetDatabaseSize(ctx)
	return st, err
}
