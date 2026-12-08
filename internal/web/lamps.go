package web

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"oteloscope/internal/store"
)

// Lamp is one front-panel indicator: State is "hot" (data just arrived), "on" (recent) or "off".
type Lamp struct{ Label, Color, State, Title string }

// lamps derives the signal-activity and fault indicators from ingest times and recent errors.
func (a *Server) lamps(ctx context.Context, now time.Time) ([]Lamp, error) {
	_, last, err := a.store.Counters(ctx)
	if err != nil {
		return nil, err
	}
	state := func(kind string) (string, string) {
		l := last[kind]
		if l == 0 {
			return "off", "no data received yet"
		}
		switch age := now.Sub(time.Unix(0, l)); {
		case age < 4*time.Second:
			return "hot", "receiving"
		case age < 45*time.Second:
			return "on", "active, last data " + age.Round(time.Second).String() + " ago"
		default:
			return "off", "idle for " + age.Round(time.Second).String()
		}
	}
	var out []Lamp
	for _, k := range []struct {
		sig   store.Signal
		label string
	}{{store.Traces, "TRC"}, {store.Metrics, "MTR"}, {store.Logs, "LOG"}} {
		st, title := state(string(k.sig))
		out = append(out, Lamp{k.label, "g", st, string(k.sig) + ": " + title})
	}
	errLogs, failed, err := a.store.RecentErrors(ctx, now.Add(-5*time.Minute))
	if err != nil {
		return nil, err
	}
	flt, title := "off", "no errors in the last 5 minutes"
	if errLogs+failed > 0 {
		flt, title = "on", fmt.Sprintf("%d error logs and %d failed spans in the last 5 minutes", errLogs, failed)
	}
	return append(out, Lamp{"FLT", "r", flt, title}), nil
}

// FeedEvent is one line of the live feed.
type FeedEvent struct {
	TS                  int64
	Sev                 string // "err" or "warn"
	Service, Text, Kind string
	Href                string
}

// feed returns the newest failures and warnings as links into the UI.
func (a *Server) feed(ctx context.Context, n int) ([]FeedEvent, error) {
	ev, err := a.store.Recent(ctx, n)
	if err != nil {
		return nil, err
	}
	out := make([]FeedEvent, len(ev))
	for i, e := range ev {
		text := e.Text
		if len(text) > 120 {
			text = text[:120] + "…"
		}
		h := "/logs?service=" + url.QueryEscape(e.Service)
		if e.Kind == "SPAN" {
			h = "/traces/" + url.PathEscape(e.TraceID)
		}
		out[i] = FeedEvent{TS: e.TS, Sev: e.Sev, Service: e.Service, Text: text, Kind: e.Kind, Href: h}
	}
	return out, nil
}
