package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"oteloscope/internal/store"
	"strings"
	"time"
)

// A scope channel is one patched cable: a service output (trace, metric or log signal) routed to the scope.
const maxChannels = 8

var scopeKinds = map[string]struct{ label, page string }{"trc": {"TRC", "/traces"}, "mtr": {"MTR", "/metrics"}, "log": {"LOG", "/logs"}}

// ScopeLine is one metric waveform of an MTR channel.
type ScopeLine struct {
	Name, Unit, Points, Value string
	Dim                       int // 0 = brightest trace
}

type Chan struct {
	N                int
	Svc, Kind, Label string
	Bins             []Bin
	Total, Errors    int
	Rate, Last       string
	Lines            []ScopeLine
	Href, RemoveHref string
	Lo, Hi           int64
	HasData          bool
}

type ScopeData struct {
	Chans     []Chan
	Hidden    [][2]string // hidden form fields that carry the channels through the knob form
	Options   []ScopeOption
	Full      bool
	ClearHref string
	Sync      string // channel list as JSON, read by the page script to keep the patchbay in sync
}

type ScopeOption struct {
	Group string
	Items [][2]string // value, label
}

// parseChannels reads repeated ch=kind:service parameters (and an optional add=kind:service),
// drops unknown kinds and duplicates and caps the count.
func parseChannels(q url.Values) [][2]string {
	out := [][2]string{} // never nil: it is serialised as JSON for the page script
	seen := map[string]bool{}
	for _, v := range append(append([]string{}, q["ch"]...), q["add"]...) {
		kind, svc, ok := strings.Cut(v, ":")
		if !ok || svc == "" || scopeKinds[kind].label == "" || seen[v] || len(out) >= maxChannels {
			continue
		}
		seen[v] = true
		out = append(out, [2]string{kind, svc})
	}
	return out
}

func scopeURL(chs [][2]string, extra url.Values) string {
	v := url.Values{}
	for k, x := range extra {
		v[k] = x
	}
	for _, c := range chs {
		v.Add("ch", c[0]+":"+c[1])
	}
	if len(chs) == 0 {
		v.Set("clear", "1") // an explicit empty list, so the page does not restore saved patches
	}
	return "/scope?" + v.Encode()
}

// signalOf maps the scope channel kinds to the signals they display.
var signalOf = map[string]store.Signal{"trc": store.Traces, "log": store.Logs}

func (a *Server) buildScope(ctx context.Context, f Filter, chs [][2]string) ([]Chan, error) {
	const bins = 90
	out := make([]Chan, len(chs))
	// channels share one time base: the union of their own extents unless the range knob fixes it
	var lo, hi int64
	if rangeDur[f.Range] == 0 {
		for _, c := range chs {
			if c[0] == "mtr" {
				continue
			}
			g := f
			g.Service = c[1]
			act, err := a.buildActivity(ctx, signalOf[c[0]], g, bins, 0, 0)
			if err != nil {
				return nil, err
			}
			if act.Hi > act.Lo && (lo == 0 || act.Lo < lo) {
				lo = act.Lo
			}
			hi = max(hi, act.Hi)
		}
	} else {
		hi = time.Now().UnixNano()
		lo = hi - rangeDur[f.Range].Nanoseconds()
	}
	for i, c := range chs {
		ch := Chan{N: i + 1, Svc: c[1], Kind: c[0], Label: scopeKinds[c[0]].label, Lo: lo, Hi: hi}
		ch.Href = scopeKinds[c[0]].page + "?service=" + url.QueryEscape(c[1])
		rest := append(append([][2]string{}, chs[:i]...), chs[i+1:]...)
		ch.RemoveHref = scopeURL(rest, f.ScopeQuery())
		g := f
		g.Service = c[1]
		switch c[0] {
		case "trc", "log":
			act, err := a.buildActivity(ctx, signalOf[c[0]], g, bins, lo, hi)
			if err != nil {
				return nil, err
			}
			ch.Bins, ch.Total, ch.Errors, ch.HasData = act.Bins, act.Total, act.Errors, act.Total > 0
			if secs := float64(act.Hi-act.Lo) / 1e9; secs > 0 {
				ch.Rate = fmt.Sprintf("%.1f/s", float64(act.Total)/secs)
			}
		case "mtr":
			h := g
			h.Sort, h.Limit, h.Page = "samples", 24, 1
			series, _, err := a.store.ListSeries(ctx, h.query())
			if err != nil {
				return nil, err
			}
			for _, s := range series {
				if s.IsHist() || s.Valued == 0 || len(ch.Lines) >= 3 {
					continue
				}
				pts, err := a.store.Points(ctx, s.ID, 240, lo, hi)
				if err != nil {
					return nil, err
				}
				if len(pts) == 0 {
					continue
				}
				sp := spark(pts, 300, 100)
				name := s.Name
				if kv := sortedKV(s.Attrs); len(kv) > 0 {
					parts := make([]string, 0, len(kv))
					for _, p := range kv {
						parts = append(parts, p[0]+"="+p[1])
					}
					name += " {" + strings.Join(parts, ", ") + "}"
				}
				ch.Lines = append(ch.Lines, ScopeLine{Name: name, Unit: s.Unit, Points: sp.Line, Value: fnum(s.LastV), Dim: len(ch.Lines)})
				ch.Total += len(pts)
			}
			ch.HasData = len(ch.Lines) > 0
		}
		out[i] = ch
	}
	return out, nil
}

// ScopeQuery carries the time knob through links that rebuild the channel list.
func (f Filter) ScopeQuery() url.Values {
	v := url.Values{}
	if f.Range != "" && f.Range != "all" {
		v.Set("range", f.Range)
	}
	return v
}

func (a *Server) scope(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 1)
	chs := parseChannels(r.URL.Query())
	chans, err := a.buildScope(r.Context(), f, chs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	svcs, err := a.store.Services(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	sync, _ := json.Marshal(chs)
	d := ScopeData{Sync: string(sync), Chans: chans, Full: len(chs) >= maxChannels, ClearHref: scopeURL(nil, f.ScopeQuery())}
	for _, c := range chs {
		d.Hidden = append(d.Hidden, [2]string{"ch", c[0] + ":" + c[1]})
	}
	taken := map[string]bool{}
	for _, c := range chs {
		taken[c[0]+":"+c[1]] = true
	}
	for _, k := range []string{"trc", "mtr", "log"} {
		g := ScopeOption{Group: scopeKinds[k].label}
		for _, s := range svcs {
			if !taken[k+":"+s.Name] {
				g.Items = append(g.Items, [2]string{k + ":" + s.Name, s.Name})
			}
		}
		if len(g.Items) > 0 {
			d.Options = append(d.Options, g)
		}
	}
	a.render(w, r, "scope", "Scope", f, M{"Scope": d})
}
