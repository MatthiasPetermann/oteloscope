package web

import (
	"context"
	"log/slog"
	"time"

	"oteloscope/internal/store"
)

// Bin is one bar of an activity timeline, with its geometry in a 38-unit-high viewBox.
type Bin struct {
	X      int
	Y, H   float64
	EY, EH float64
	N, Err int
}

// Activity is a signal's record count over time: the data behind the timeline brush and scope channels.
type Activity struct {
	Kind, Target     string
	Lo, Hi, From, To int64
	SelL, SelW       float64
	HasSel           bool
	Bins             []Bin
	Total, Errors    int
}

const timelineBins = 72

// activity buckets one signal over time for the timeline brush. On failure it logs and returns an empty timeline.
func (a *Server) activity(ctx context.Context, kind store.Signal, f Filter) Activity {
	act, err := a.buildActivity(ctx, kind, f, timelineBins, 0, 0)
	if err != nil {
		slog.Warn("building activity timeline failed", "signal", kind, "err", err)
	}
	act.Target = "/" + string(kind)
	return act
}

// buildActivity buckets one signal into nb bins. A non-zero lo0/hi0 fixes the time window (used to align
// scope channels); otherwise it is the range knob or, for "all", the extent of the matching records.
func (a *Server) buildActivity(ctx context.Context, kind store.Signal, f Filter, nb int, lo0, hi0 int64) (Activity, error) {
	act := Activity{Kind: string(kind)}
	q := f.query()
	var lo, hi int64
	switch d := rangeDur[f.Range]; {
	case lo0 != 0 || hi0 != 0:
		lo, hi = lo0, hi0
	case d > 0:
		hi = time.Now().UnixNano()
		lo = hi - d.Nanoseconds()
	default:
		ext, err := a.store.Extent(ctx, kind, q)
		if err != nil || ext.N == 0 {
			return act, err
		}
		lo, hi = ext.Lo, ext.Hi
	}
	if hi <= lo {
		hi = lo + int64(time.Second)
	}
	width := (hi-lo)/int64(nb) + 1
	act.Lo, act.Hi = lo, hi
	counts, err := a.store.Bins(ctx, kind, q, lo, hi, width, nb)
	if err != nil {
		return act, err
	}
	act.Bins = make([]Bin, nb)
	mx := 0
	for i, c := range counts {
		act.Bins[i] = Bin{X: i, N: c.N, Err: c.Err}
		mx = max(mx, c.N)
		act.Total += c.N
		act.Errors += c.Err
	}
	for i := range act.Bins {
		b := &act.Bins[i]
		if b.N > 0 {
			b.H = max(2, 34*float64(b.N)/float64(mx))
			b.EH = min(b.H, b.H*float64(b.Err)/float64(b.N))
			if b.Err > 0 {
				b.EH = max(2, b.EH)
			}
		}
		b.Y, b.EY = 38-b.H, 38-b.EH
	}
	act.From, act.To = f.From, f.To
	if act.From > 0 || act.To > 0 {
		from, to := act.From, act.To
		if from < lo {
			from = lo
		}
		if to == 0 || to > hi {
			to = hi
		}
		act.HasSel = true
		act.SelL = 100 * float64(from-lo) / float64(hi-lo)
		act.SelW = max(0.5, 100*float64(to-from)/float64(hi-lo))
	}
	return act, nil
}
