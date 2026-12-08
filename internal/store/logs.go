package store

import (
	"context"
	"time"

	"oteloscope/internal/model"
	"oteloscope/internal/store/sqlcgen"
)

func toLog(l sqlcgen.Log) model.LogRec {
	return model.LogRec{ID: l.ID, TS: l.Ts, Service: l.Service, Severity: l.Severity, Sev: int(l.Sev), Body: l.Body,
		TraceID: l.TraceID, SpanID: l.SpanID, Attrs: l.Attrs, Raw: l.Raw}
}

func mapLogs(rows []sqlcgen.Log) []model.LogRec {
	out := make([]model.LogRec, len(rows))
	for i, r := range rows {
		out[i] = toLog(r)
	}
	return out
}

// ListLogs returns one page of logs and the total number of matches. Sort "old" lists oldest first.
func (s *Store) ListLogs(ctx context.Context, f Query) ([]model.LogRec, int, error) {
	oldest := f.Sort == "old"
	var (
		rows  []sqlcgen.Log
		total int64
		err   error
	)
	switch {
	case f.Trace != "":
		p := sqlcgen.ListLogsByTraceParams{Trace: f.Trace, Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until(), Off: int64(f.Offset), Lim: int64(f.Limit)}
		if oldest {
			rows, err = s.q.ListLogsByTraceOldestFirst(ctx, sqlcgen.ListLogsByTraceOldestFirstParams(p))
		} else {
			rows, err = s.q.ListLogsByTrace(ctx, p)
		}
		if err != nil {
			return nil, 0, err
		}
		total, err = s.q.CountLogsByTrace(ctx, sqlcgen.CountLogsByTraceParams{Trace: f.Trace, Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until()})
	case f.Service != "":
		p := sqlcgen.ListLogsByServiceParams{Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until(), Off: int64(f.Offset), Lim: int64(f.Limit)}
		if oldest {
			rows, err = s.q.ListLogsByServiceOldestFirst(ctx, sqlcgen.ListLogsByServiceOldestFirstParams(p))
		} else {
			rows, err = s.q.ListLogsByService(ctx, p)
		}
		if err != nil {
			return nil, 0, err
		}
		total, err = s.q.CountLogsByService(ctx, sqlcgen.CountLogsByServiceParams{Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until()})
	default:
		p := sqlcgen.ListLogsParams{Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until(), Off: int64(f.Offset), Lim: int64(f.Limit)}
		if oldest {
			rows, err = s.q.ListLogsOldestFirst(ctx, sqlcgen.ListLogsOldestFirstParams(p))
		} else {
			rows, err = s.q.ListLogs(ctx, p)
		}
		if err != nil {
			return nil, 0, err
		}
		total, err = s.q.CountLogs(ctx, sqlcgen.CountLogsParams{Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until()})
	}
	if err != nil {
		return nil, 0, err
	}
	return mapLogs(rows), int(total), nil
}

// LogMessage is the part of a log record needed to group messages into patterns.
type LogMessage struct {
	TS                      int64
	Service, Severity, Body string
	Sev                     int
}

// LogMessages returns the newest matching log messages (at most limit) and the total number of matches.
func (s *Store) LogMessages(ctx context.Context, f Query, limit int) ([]LogMessage, int, error) {
	var total int64
	var err error
	var out []LogMessage
	switch {
	case f.Trace != "":
		var rows []sqlcgen.LogMessagesByTraceRow
		if rows, err = s.q.LogMessagesByTrace(ctx, sqlcgen.LogMessagesByTraceParams{Trace: f.Trace, Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until(), Lim: int64(limit)}); err != nil {
			return nil, 0, err
		}
		for _, r := range rows {
			out = append(out, LogMessage{r.Ts, r.Service, r.Severity, r.Body, int(r.Sev)})
		}
		total, err = s.q.CountLogsByTrace(ctx, sqlcgen.CountLogsByTraceParams{Trace: f.Trace, Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until()})
	case f.Service != "":
		var rows []sqlcgen.LogMessagesByServiceRow
		if rows, err = s.q.LogMessagesByService(ctx, sqlcgen.LogMessagesByServiceParams{Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until(), Lim: int64(limit)}); err != nil {
			return nil, 0, err
		}
		for _, r := range rows {
			out = append(out, LogMessage{r.Ts, r.Service, r.Severity, r.Body, int(r.Sev)})
		}
		total, err = s.q.CountLogsByService(ctx, sqlcgen.CountLogsByServiceParams{Svc: f.Service, Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until()})
	default:
		var rows []sqlcgen.LogMessagesRow
		if rows, err = s.q.LogMessages(ctx, sqlcgen.LogMessagesParams{Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until(), Lim: int64(limit)}); err != nil {
			return nil, 0, err
		}
		for _, r := range rows {
			out = append(out, LogMessage{r.Ts, r.Service, r.Severity, r.Body, int(r.Sev)})
		}
		total, err = s.q.CountLogs(ctx, sqlcgen.CountLogsParams{Q: f.fts(), MinSev: int64(f.MinSev), Since: f.Since, Until: f.until()})
	}
	if err != nil {
		return nil, 0, err
	}
	return out, int(total), nil
}

// Event is one entry of the live feed: a failed span or a warning/error log record.
type Event struct {
	TS                     int64
	Sev                    string // "err" or "warn"
	Service, Text, TraceID string
	Kind                   string // "SPAN" or "LOG"
}

// Recent returns the newest failed spans and warning/error logs, newest first.
func (s *Store) Recent(ctx context.Context, n int) ([]Event, error) {
	var out []Event
	spans, err := s.q.ListRecentFailedSpans(ctx, int64(n))
	if err != nil {
		return nil, err
	}
	for _, sp := range spans {
		out = append(out, Event{TS: sp.StartNs, Sev: "err", Service: sp.Service, Text: sp.Name, Kind: "SPAN", TraceID: sp.TraceID})
	}
	logs, err := s.q.ListRecentWarnLogs(ctx, int64(n))
	if err != nil {
		return nil, err
	}
	for _, l := range logs {
		sev := "warn"
		if l.Sev >= 5 {
			sev = "err"
		}
		out = append(out, Event{TS: l.Ts, Sev: sev, Service: l.Service, Text: l.Body, Kind: "LOG"})
	}
	sortEvents(out)
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

func sortEvents(ev []Event) {
	for i := 1; i < len(ev); i++ {
		for j := i; j > 0 && ev[j].TS > ev[j-1].TS; j-- {
			ev[j], ev[j-1] = ev[j-1], ev[j]
		}
	}
}

// RecentErrors counts error logs and failed spans since the given time.
func (s *Store) RecentErrors(ctx context.Context, since time.Time) (errorLogs, failedSpans int, err error) {
	r, err := s.q.CountRecentErrors(ctx, since.UnixNano())
	return int(r.ErrorLogs), int(r.FailedSpans), err
}
