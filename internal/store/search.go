package store

import (
	"context"
	"database/sql"
)

// SuggestSeries, SuggestSpans and SuggestLogs are the raw hits behind the command palette.
type (
	SeriesHit struct {
		ID                  int64
		Name, Service, Type string
	}
	SpanHit struct{ TraceID, Name, Service string }
	LogHit  struct{ Body, Service, Severity string }
)

// Hits are the best matches of a free-text query in each signal.
type Hits struct {
	Series []SeriesHit
	Spans  []SpanHit
	Logs   []LogHit
}

// Search returns the best few matches of the text in metric series, spans and logs. Failures of one
// signal do not hide the hits of the others.
func (s *Store) Search(ctx context.Context, text string) Hits {
	var h Hits
	fq := FTSQuery(text)
	if fq == "" {
		return h
	}
	if rows, err := s.q.SuggestSeries(ctx, fq); err == nil {
		for _, r := range rows {
			h.Series = append(h.Series, SeriesHit{ID: r.ID, Name: r.Name, Service: r.Service, Type: r.Type})
		}
	}
	if rows, err := s.q.SuggestSpans(ctx, fq); err == nil {
		for _, r := range rows {
			h.Spans = append(h.Spans, SpanHit{TraceID: r.TraceID, Name: r.Name, Service: r.Service})
		}
	}
	if rows, err := s.q.SuggestLogs(ctx, fq); err == nil {
		for _, r := range rows {
			h.Logs = append(h.Logs, LogHit{Body: r.Body, Service: r.Service, Severity: r.Severity})
		}
	}
	return h
}

// IsNotFound reports whether err means that a requested row does not exist.
func IsNotFound(err error) bool { return err == sql.ErrNoRows }
