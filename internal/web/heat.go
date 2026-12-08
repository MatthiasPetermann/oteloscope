package web

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"oteloscope/internal/model"
	"strings"
)

type HeatCell struct {
	X, Y, W, H float64
	Class      string
	N          float64
	Label      string
	T0, T1     int64
}

// Heat is a latency heatmap: time on x, histogram bucket on y, colour = observations.
type Heat struct {
	Has      bool
	W, H     float64
	Labels   []string // top (slowest bucket) to bottom
	Cells    []HeatCell
	P50, P95 string
	Lo, Hi   int64
	Total    float64
}

// heat builds the latency heat map of a histogram series from its stored per-export bucket distributions.
func (a *Server) heat(ctx context.Context, sr model.Series, from, to int64, cols int) (Heat, error) {
	h := Heat{W: 900, H: 240}
	var bounds []float64
	json.Unmarshal([]byte(sr.Bounds), &bounds)
	if len(bounds) == 0 {
		return h, nil
	}
	if to == 0 {
		to = 1<<63 - 1
	}
	rows, err := a.store.Buckets(ctx, sr.ID, from, to)
	if err != nil {
		return h, err
	}
	type exp struct {
		ts int64
		c  []float64
	}
	var all []exp
	nr := len(bounds) + 1
	for _, row := range rows {
		var c []float64
		if json.Unmarshal([]byte(row.Counts), &c) == nil && len(c) == nr {
			all = append(all, exp{row.TS, c})
		}
	}
	if len(all) == 0 {
		return h, nil
	}
	lo, hi := all[0].ts, all[len(all)-1].ts
	if from > 0 {
		lo = from
	}
	if to < 1<<63-1 {
		hi = to
	}
	if hi <= lo {
		hi = lo + 1e9
	}
	width := (hi-lo)/int64(cols) + 1
	grid := make([][]float64, cols)
	for i := range grid {
		grid[i] = make([]float64, nr)
	}
	for _, e := range all {
		ci := int((e.ts - lo) / width)
		if ci < 0 || ci >= cols {
			continue
		}
		for b, n := range e.c {
			grid[ci][b] += n
		}
	}
	mx := 0.0
	for _, col := range grid {
		for _, n := range col {
			mx = max(mx, n)
			h.Total += n
		}
	}
	if mx == 0 {
		return h, nil
	}
	label := func(b int) string {
		switch {
		case b == 0:
			return "≤ " + fnum3(bounds[0])
		case b == nr-1:
			return "> " + fnum3(bounds[nr-2])
		}
		return fnum3(bounds[b-1]) + " – " + fnum3(bounds[b])
	}
	for b := nr - 1; b >= 0; b-- {
		h.Labels = append(h.Labels, label(b))
	}
	cw, ch := h.W/float64(cols), h.H/float64(nr)
	var p50, p95 []string
	for ci, col := range grid {
		total := 0.0
		for b, n := range col {
			total += n
			if n == 0 {
				continue
			}
			h.Cells = append(h.Cells, HeatCell{X: float64(ci) * cw, Y: h.H - float64(b+1)*ch, W: cw + 0.4, H: ch + 0.4, Class: fmt.Sprintf("c%d", min(9, int(math.Sqrt(n/mx)*10))), N: n, Label: label(b),
				T0: lo + int64(ci)*width, T1: lo + int64(ci+1)*width})
		}
		if total == 0 {
			continue
		}
		x := (float64(ci) + 0.5) * cw
		for _, q := range []struct {
			q   float64
			out *[]string
		}{{0.5, &p50}, {0.95, &p95}} {
			rank, cum := q.q*total, 0.0
			for b, n := range col {
				if n > 0 && cum+n >= rank {
					*q.out = append(*q.out, fmt.Sprintf("%.1f,%.1f", x, h.H-(float64(b)+(rank-cum)/n)*ch))
					break
				}
				cum += n
			}
		}
	}
	h.P50, h.P95 = strings.Join(p50, " "), strings.Join(p95, " ")
	h.Lo, h.Hi, h.Has = lo, hi, true
	return h, nil
}
