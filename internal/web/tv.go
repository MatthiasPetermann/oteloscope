package web

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

	"oteloscope/internal/store"
)

const (
	tvWindow = 5 * time.Minute
	tvBins   = 30
)

// TVTile is one service on the wall display: its traffic over the last minutes as bars.
type TVTile struct {
	Name          string
	Spans, Errs   int
	Logs          int
	Rate          string
	Bars          []TVBar
	Idle, Failing bool
}

type TVBar struct{ X, Y, H, EY, EH float64 }

type TVData struct {
	Tiles                     []TVTile
	SpanRate, LogRate, ErrPct string
	Active, Failing           int
	Window                    string
}

// buildTV summarises the last tvWindow of traffic for the wall display.
func (a *Server) buildTV(ctx context.Context, now time.Time) (TVData, error) {
	var d TVData
	traffic, err := a.store.RecentTraffic(ctx, now, tvWindow, tvBins)
	if err != nil {
		return d, err
	}
	svcs, err := a.store.Services(ctx)
	if err != nil {
		return d, err
	}
	for _, sv := range svcs {
		if traffic[sv.Name] == nil {
			traffic[sv.Name] = &store.Traffic{Spans: make([]int, tvBins), Errors: make([]int, tvBins)}
		}
	}
	var spans, errs, logs int
	for n, tr := range traffic {
		t := TVTile{Name: n, Logs: tr.Logs}
		mx := 1
		for i := range tr.Spans {
			t.Spans += tr.Spans[i]
			t.Errs += tr.Errors[i]
			mx = max(mx, tr.Spans[i])
		}
		spans, errs, logs = spans+t.Spans, errs+t.Errs, logs+t.Logs
		for i, c := range tr.Spans {
			if c == 0 {
				continue
			}
			h := 1 + 11*float64(c)/float64(mx)
			b := TVBar{X: float64(i), Y: 12 - h, H: h}
			if e := tr.Errors[i]; e > 0 {
				b.EH = max(1, h*float64(e)/float64(c))
				b.EY = 12 - b.EH
			}
			t.Bars = append(t.Bars, b)
		}
		t.Rate = fmt.Sprintf("%.1f/s", float64(t.Spans)/tvWindow.Seconds())
		t.Idle, t.Failing = t.Spans == 0 && t.Logs == 0, t.Errs > 0
		if !t.Idle {
			d.Active++
		}
		if t.Failing {
			d.Failing++
		}
		d.Tiles = append(d.Tiles, t)
	}
	secs := tvWindow.Seconds()
	d.SpanRate, d.LogRate = fmt.Sprintf("%.1f", float64(spans)/secs), fmt.Sprintf("%.1f", float64(logs)/secs)
	d.ErrPct = "0.0"
	if spans > 0 {
		d.ErrPct = fmt.Sprintf("%.1f", 100*float64(errs)/float64(spans))
	}
	d.Window = "last 5 min"
	sort.Slice(d.Tiles, func(i, j int) bool {
		a, b := d.Tiles[i], d.Tiles[j]
		if a.Failing != b.Failing {
			return a.Failing
		}
		if a.Spans != b.Spans {
			return a.Spans > b.Spans
		}
		return a.Name < b.Name
	})
	return d, nil
}

func (a *Server) tv(w http.ResponseWriter, r *http.Request) {
	d, err := a.buildTV(r.Context(), time.Now())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.render(w, r, "tv", "TV", Filter{Range: "all"}, M{"TV": d})
}
