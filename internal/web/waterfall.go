package web

import (
	"fmt"
	"oteloscope/internal/model"
	"sort"
)

type SpanRow struct {
	model.Span
	Left, Width string
	Indent      int
	Self        int64
	SelfPct     int
	Hot         bool
}

type Waterfall struct {
	Rows     []SpanRow
	Start    int64
	Duration int64
	Ticks    []int64
	Errors   int
	Services []string
}

func buildWaterfall(spans []model.Span) Waterfall {
	var wf Waterfall
	if len(spans) == 0 {
		return wf
	}
	lo, hi := spans[0].Start, spans[0].End
	byID := map[string]bool{}
	kids := map[string][]int{}
	svcs := map[string]bool{}
	for _, s := range spans {
		lo, hi = min(lo, s.Start), max(hi, s.End)
		if s.SpanID != "" {
			byID[s.SpanID] = true
		}
		svcs[s.Service] = true
		if s.Error {
			wf.Errors++
		}
	}
	for i, s := range spans {
		p := s.ParentID
		if !byID[p] || p == s.SpanID {
			p = ""
		}
		kids[p] = append(kids[p], i)
	}
	den := float64(max(1, hi-lo))
	seen := map[int]bool{}
	var walk func(i, depth int)
	walk = func(i, depth int) {
		if seen[i] {
			return
		}
		seen[i] = true
		s := spans[i]
		wf.Rows = append(wf.Rows, SpanRow{Span: s, Left: fmt.Sprintf("%.4f%%", 100*float64(s.Start-lo)/den), Width: fmt.Sprintf("%.4f%%", 100*float64(s.End-s.Start)/den), Indent: min(depth, 12) * 14})
		if s.SpanID != "" {
			for _, c := range kids[s.SpanID] {
				walk(c, depth+1)
			}
		}
	}
	for _, i := range kids[""] {
		walk(i, 0)
	}
	for i := range spans {
		walk(i, 0)
	}
	wf.Start, wf.Duration = lo, hi-lo
	idx := map[string]int{}
	for i, r := range wf.Rows {
		idx[r.SpanID] = i
	}
	for i := range wf.Rows {
		r := &wf.Rows[i]
		r.Self = r.End - r.Start
	}
	for _, r := range wf.Rows {
		if j, ok := idx[r.ParentID]; ok && r.ParentID != "" && r.ParentID != r.SpanID {
			wf.Rows[j].Self -= r.End - r.Start
		}
	}
	hot, best := -1, int64(0)
	for i := range wf.Rows {
		r := &wf.Rows[i]
		r.Self = max(0, r.Self)
		if d := r.End - r.Start; d > 0 {
			r.SelfPct = int(100 * r.Self / d)
		}
		if r.Self > best {
			hot, best = i, r.Self
		}
	}
	if hot >= 0 && len(wf.Rows) > 1 && best*100/max(1, wf.Duration) >= 20 {
		wf.Rows[hot].Hot = true
	}
	for i := int64(0); i <= 4; i++ {
		wf.Ticks = append(wf.Ticks, wf.Duration*i/4)
	}
	for s := range svcs {
		wf.Services = append(wf.Services, s)
	}
	sort.Strings(wf.Services)
	return wf
}
