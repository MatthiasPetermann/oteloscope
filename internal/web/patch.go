package web

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"sync"
	"time"

	"oteloscope/internal/store"
)

// edgeTTL is how long a computed call graph is reused: the page polls every few seconds and the query joins
// the span table with itself.
const edgeTTL = 5 * time.Second

type edgeKey struct {
	rng      string
	from, to int64
}

type edgeEntry struct {
	at    time.Time
	edges []store.Edge
}

// edgeCache memoises call graphs per time-window setting. The key uses the range name rather than the
// absolute start time, which moves with every request.
type edgeCache struct {
	mu sync.Mutex
	m  map[edgeKey]edgeEntry
}

func (c *edgeCache) get(k edgeKey) ([]store.Edge, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	return e.edges, ok && time.Since(e.at) < edgeTTL
}

func (c *edgeCache) put(k edgeKey, edges []store.Edge) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[edgeKey]edgeEntry{}
	}
	for old, e := range c.m {
		if time.Since(e.at) >= edgeTTL {
			delete(c.m, old)
		}
	}
	c.m[k] = edgeEntry{time.Now(), edges}
}

// clear drops all cached graphs (after the data was deleted).
func (c *edgeCache) clear() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}

func (a *Server) edgesFor(ctx context.Context, f Filter) ([]store.Edge, error) {
	k := edgeKey{f.Range, f.From, f.To}
	if edges, ok := a.edges.get(k); ok {
		return edges, nil
	}
	edges, err := a.store.Edges(ctx, f.since(), f.until())
	if err != nil {
		return nil, err
	}
	a.edges.put(k, edges)
	return edges, nil
}

// ---- service map: a layered call graph (entry points on the left, data stores on the right) ----

// PNode is one service module with an input jack on its left and an output jack on its right edge.
type PNode struct {
	Name, Label, Href string
	Tier              int
	X, Y              float64
	TX, NameY, SubY   float64
	InX, OutX, JY     float64
	TagX, TagY, TagW  float64
	In, Out, Errors   int
	Sub, Tag          string
}

type PTier struct {
	X     float64
	Label string
}

type PCable struct {
	D                string
	Width, WS, WB    float64
	PW, PX           float64
	Err, Back        bool
	LX, LY           float64
	Pill             string
	From, To         string
	Calls, Errors    int
	Avg, Href, Title string
	X1, Y1, X2, Y2   float64
}

type PatchMap struct {
	W, H         float64
	NodeW, NodeH float64
	Tiers        []PTier
	Nodes        []PNode
	Cables       []PCable
	TierOf       map[string]int
}

const (
	pmNodeW, pmNodeH, pmGapX = 132.0, 44.0, 72.0
	pmPad, pmTop, pmRowY     = 36.0, 52.0, 60.0
	pmPlug                   = 20.0
)

func svcHref(name string) string { return "/traces?service=" + url.QueryEscape(name) }

// shortName drops the redundant "-service" suffix so module labels stay compact.
func shortName(n string) string {
	if len(n) > 8 && n[len(n)-8:] == "-service" {
		return n[:len(n)-8]
	}
	return n
}

// layerGraph assigns every service to a tier (longest call chain from an entry point).
// Cycle edges (found by depth-first search) and minor incoming edges (under 10% of the callee's
// incoming calls) do not decide the depth; they are drawn as back edges when they would run
// leftwards. Services without further calls are collected in the last tier.
func layerGraph(edges []store.Edge) (tier map[string]int, back map[int]bool, names []string, leaves bool) {
	outIdx, inIdx := map[string][]int{}, map[string][]int{}
	total, inTotal, inMax := map[string]int{}, map[string]int{}, map[string]int{}
	seen := map[string]bool{}
	for i, e := range edges {
		outIdx[e.From] = append(outIdx[e.From], i)
		inIdx[e.To] = append(inIdx[e.To], i)
		total[e.From] += e.Calls
		total[e.To] += e.Calls
		inTotal[e.To] += e.Calls
		inMax[e.To] = max(inMax[e.To], e.Calls)
		for _, n := range []string{e.From, e.To} {
			if !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if total[names[i]] != total[names[j]] {
			return total[names[i]] > total[names[j]]
		}
		return names[i] < names[j]
	})
	excl, state := map[int]bool{}, map[string]int{}
	var dfs func(string)
	dfs = func(n string) {
		state[n] = 1
		for _, i := range outIdx[n] {
			switch t := edges[i].To; state[t] {
			case 0:
				dfs(t)
			case 1:
				excl[i] = true
			}
		}
		state[n] = 2
	}
	for _, n := range names {
		if len(inIdx[n]) == 0 && state[n] == 0 {
			dfs(n)
		}
	}
	for _, n := range names {
		if state[n] == 0 {
			dfs(n)
		}
	}
	// weak edges are candidates to be ignored for the depth; they only stay ignored if keeping
	// them would push the callee deeper than its strong callers already place it
	cyc, cand := map[int]bool{}, map[int]bool{}
	for i := range excl {
		cyc[i] = true
	}
	for i, e := range edges {
		if !cyc[i] && float64(e.Calls) < 0.1*float64(inTotal[e.To]) && e.Calls < inMax[e.To] {
			cand[i] = true
			excl[i] = true
		}
	}
	tier = map[string]int{}
	var depth func(string) int
	depth = func(n string) int {
		if t, ok := tier[n]; ok {
			return t
		}
		d := 0
		for _, i := range inIdx[n] {
			if !excl[i] {
				d = max(d, depth(edges[i].From)+1)
			}
		}
		tier[n] = d
		return d
	}
	for _, n := range names {
		depth(n)
	}
	for i := range cand {
		if tier[edges[i].From]+1 <= tier[edges[i].To] {
			delete(excl, i)
		}
	}
	hasOut := map[string]bool{}
	deepest := 0
	for i, e := range edges {
		if !excl[i] {
			hasOut[e.From] = true
		}
	}
	for _, n := range names {
		if hasOut[n] {
			deepest = max(deepest, tier[n])
		}
	}
	if len(hasOut) > 0 && len(hasOut) < len(names) {
		for _, n := range names {
			if !hasOut[n] {
				tier[n] = deepest + 1
			}
		}
		leaves = true
	}
	back = map[int]bool{}
	for i, e := range edges {
		if excl[i] && tier[e.From] >= tier[e.To] {
			back[i] = true
		}
	}
	return
}

func buildPatchMap(edges []store.Edge) PatchMap {
	m := PatchMap{NodeW: pmNodeW, NodeH: pmNodeH, TierOf: map[string]int{}}
	if len(edges) == 0 {
		return m
	}
	tier, back, names, leaves := layerGraph(edges)
	m.TierOf = tier
	nTiers := 0
	for _, t := range tier {
		nTiers = max(nTiers, t+1)
	}
	layers := make([][]string, nTiers)
	for _, n := range names {
		layers[tier[n]] = append(layers[tier[n]], n)
	}
	// order inside each tier: barycentre sweeps reduce cable crossings
	rel := map[string]float64{}
	place := func(l []string) {
		for i, n := range l {
			rel[n] = (float64(i) - float64(len(l)-1)/2) * pmRowY
		}
	}
	for _, l := range layers {
		place(l)
	}
	pred, succ := map[string][]string{}, map[string][]string{}
	for i, e := range edges {
		if !back[i] {
			pred[e.To] = append(pred[e.To], e.From)
			succ[e.From] = append(succ[e.From], e.To)
		}
	}
	sweep := func(l []string, nb map[string][]string) {
		bary := map[string]float64{}
		for _, n := range l {
			bary[n] = rel[n]
			if len(nb[n]) > 0 {
				var sum float64
				for _, o := range nb[n] {
					sum += rel[o]
				}
				bary[n] = sum / float64(len(nb[n]))
			}
		}
		sort.SliceStable(l, func(i, j int) bool { return bary[l[i]] < bary[l[j]] })
		place(l)
	}
	for it := 0; it < 6; it++ {
		for t := 1; t < nTiers; t++ {
			sweep(layers[t], pred)
		}
		for t := nTiers - 2; t >= 0; t-- {
			sweep(layers[t], succ)
		}
	}
	rows, nBack := 1, 0
	for _, l := range layers {
		rows = max(rows, len(l))
	}
	for range back {
		nBack++
	}
	m.W = 2*pmPad + float64(nTiers)*pmNodeW + float64(nTiers-1)*pmGapX
	if nBack > 0 {
		m.W += 34
	}
	m.H = pmTop + float64(rows-1)*pmRowY + pmNodeH + 26 + float64(min(nBack, 6))*10
	mid := pmTop + (float64(rows-1)*pmRowY+pmNodeH)/2

	in, out, errs := map[string]int{}, map[string]int{}, map[string]int{}
	for _, e := range edges {
		out[e.From] += e.Calls
		in[e.To] += e.Calls
		errs[e.To] += e.Errors
	}
	pos := map[string]*PNode{}
	for t, l := range layers {
		x := pmPad + float64(t)*(pmNodeW+pmGapX)
		lab := fmt.Sprintf("TIER %d", t)
		if t == 0 {
			lab = "ENTRY"
		} else if leaves && t == nTiers-1 {
			lab = "LEAVES"
		}
		m.Tiers = append(m.Tiers, PTier{X: x + pmNodeW/2, Label: lab})
		for _, n := range l {
			y := mid + rel[n] - pmNodeH/2
			nd := PNode{Name: n, Label: shortName(n), Href: svcHref(n), Tier: t, X: x, Y: y, TX: x + 12, NameY: y + 18, SubY: y + 34,
				InX: x, OutX: x + pmNodeW, JY: y + pmNodeH/2, In: in[n], Out: out[n], Errors: errs[n]}
			nd.Sub = fmt.Sprintf("%d in · %d out", in[n], out[n])
			if errs[n] > 0 {
				nd.Tag = fmt.Sprintf("%d err", errs[n])
				nd.TagW = float64(len(nd.Tag))*6.2 + 12
				nd.TagX, nd.TagY = x+pmNodeW-nd.TagW-8, y-9
			}
			m.Nodes = append(m.Nodes, nd)
		}
	}
	for i := range m.Nodes {
		pos[m.Nodes[i].Name] = &m.Nodes[i]
	}
	k := 0
	for i, e := range edges {
		f, t := pos[e.From], pos[e.To]
		x1, y1 := f.OutX+pmPlug, f.JY
		x2, y2 := t.InX-pmPlug, t.JY
		var d string
		var tt float64 = 0.5
		if back[i] {
			yb := m.H - 14 - float64(k%6)*10
			d = fmt.Sprintf("M%.1f %.1f C%.1f %.1f %.1f %.1f %.1f %.1f", x1, y1, x1+70, yb, x2-70, yb, x2, y2)
			k++
		} else {
			dx := (x2 - x1) * 0.5
			d = fmt.Sprintf("M%.1f %.1f C%.1f %.1f %.1f %.1f %.1f %.1f", x1, y1, x1+dx, y1+10, x2-dx, y2+10, x2, y2)
			tt = 0.4 + 0.2*math.Mod(float64(i)*0.618034, 1)
		}
		pill := fmt.Sprintf("%d", e.Calls)
		if e.Errors > 0 {
			pill += fmt.Sprintf(" · %d err", e.Errors)
		}
		width := 1.8 + math.Min(3.4, math.Log10(float64(e.Calls)+1)*1.3)
		var lx, ly float64
		if back[i] {
			yb := m.H - 14 - float64((k-1)%6)*10
			c1x, c2x := x1+70, x2-70
			u := 1 - tt
			lx = u*u*u*x1 + 3*u*u*tt*c1x + 3*u*tt*tt*c2x + tt*tt*tt*x2
			ly = u*u*u*y1 + 3*u*u*tt*yb + 3*u*tt*tt*yb + tt*tt*tt*y2
		} else {
			dx := (x2 - x1) * 0.5
			c1x, c1y, c2x, c2y := x1+dx, y1+10, x2-dx, y2+10
			u := 1 - tt
			lx = u*u*u*x1 + 3*u*u*tt*c1x + 3*u*tt*tt*c2x + tt*tt*tt*x2
			ly = u*u*u*y1 + 3*u*u*tt*c1y + 3*u*tt*tt*c2y + tt*tt*tt*y2
		}
		m.Cables = append(m.Cables, PCable{
			D: d, Width: width, WS: width + 4, WB: width + 2, PW: 18 + 6.4*float64(len(pill)), PX: -(18 + 6.4*float64(len(pill))) / 2,
			Err: e.Errors > 0, Back: back[i], Pill: pill, From: e.From, To: e.To, Calls: e.Calls, Errors: e.Errors, LX: lx, LY: ly,
			Avg: fmtDur(e.AvgNS), Href: "/traces/" + url.PathEscape(e.LastTrace), Title: e.From + " → " + e.To,
			X1: x1, Y1: y1, X2: x2, Y2: y2,
		})
	}
	return m
}

// ---- routing field: service outputs (TRC/MTR/LOG) patched to screen inputs ----

type RJack struct {
	X, Y              float64
	Kind, Label, Href string
	Count             int
}

type RRow struct {
	Name  string
	Y     float64
	Jacks []RJack
}

type RSink struct {
	X, Y        float64
	Kind, Label string
	Path        string
}

type Routing struct {
	W, H  float64
	Rows  []RRow
	Sinks []RSink
	SinkX float64
}

func buildRouting(svcs []store.ServiceRow, tiers map[string]int) Routing {
	r := Routing{W: 960, SinkX: 830}
	sorted := append([]store.ServiceRow(nil), svcs...)
	// rows follow the call graph (entry points first); services outside any call path come last, by name
	rank := func(n string) int {
		if t, ok := tiers[n]; ok {
			return t
		}
		return 1 << 20
	}
	sort.Slice(sorted, func(i, j int) bool {
		if ri, rj := rank(sorted[i].Name), rank(sorted[j].Name); ri != rj {
			return ri < rj
		}
		return sorted[i].Name < sorted[j].Name
	})
	const top, row = 70.0, 52.0
	kinds := []struct{ kind, label, page string }{{"trc", "TRC", "/traces"}, {"mtr", "MTR", "/metrics"}, {"log", "LOG", "/logs"}}
	for i, s := range sorted {
		y := top + float64(i)*row
		rr := RRow{Name: s.Name, Y: y}
		counts := []int{s.Spans, s.Series, s.Logs}
		for k, kd := range kinds {
			rr.Jacks = append(rr.Jacks, RJack{X: 380 + float64(k)*74, Y: y, Kind: kd.kind, Label: kd.label, Count: counts[k], Href: kd.page + "?service=" + url.QueryEscape(s.Name)})
		}
		r.Rows = append(r.Rows, rr)
	}
	h := top + float64(max(len(sorted), 4)-1)*row + 56
	r.H = max(h, 330)
	step := (r.H - top - 40) / 4
	for i, sk := range []struct{ kind, label, path string }{{"any", "SCOPE", "/scope"}, {"trc", "TRACES", "/traces"}, {"mtr", "METRICS", "/metrics"}, {"log", "LOGS", "/logs"}, {"any", "SEARCH", "/search"}} {
		r.Sinks = append(r.Sinks, RSink{X: r.SinkX, Y: top + float64(i)*step, Kind: sk.kind, Label: sk.label, Path: sk.path})
	}
	return r
}

func (a *Server) patch(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 1)
	edges, err := a.edgesFor(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	svcs, err := a.store.Services(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	var calls, errs int
	for _, e := range edges {
		calls += e.Calls
		errs += e.Errors
	}
	mp := buildPatchMap(edges)
	a.render(w, r, "patch", "Patchbay", f, M{"Map": mp, "Route": buildRouting(svcs, mp.TierOf), "TLQuery": f.Values().Encode(), "Calls": calls, "CallErrors": errs, "EdgeN": len(edges)})
}
