package web

import (
	"encoding/json"
	"net/http"
	"oteloscope/internal/model"
	"oteloscope/internal/store"
	"strconv"
)

func (a *Server) metrics(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 24)
	if f.Sort == "" {
		f.Sort = "name" // a fixed order: cards must not trade places on every refresh
	}
	rows, total, err := a.store.ListSeries(r.Context(), f.query())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	type card struct {
		model.Series
		Spark SparkData
		Chips ChipSet
		HL    [2]string
		Trend string
		Dir   string
	}
	type group struct {
		Name, Type, Unit, Service string
		Cards                     []card
	}
	var groups []*group
	for _, s := range rows {
		pts, err := a.store.Points(r.Context(), s.ID, 60, f.From, f.To)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		l, v := s.Headline()
		c := card{s, spark(pts, 300, 60), chips(s.Attrs, 3), [2]string{l, v}, "", ""}
		c.Trend, c.Dir = trend(s, pts)
		if n := len(groups); n > 0 && groups[n-1].Name == s.Name && groups[n-1].Service == s.Service && groups[n-1].Type == s.Type {
			groups[n-1].Cards = append(groups[n-1].Cards, c)
		} else {
			groups = append(groups, &group{Name: s.Name, Type: s.Type, Unit: s.Unit, Service: s.Service, Cards: []card{c}})
		}
	}
	a.render(w, r, "metrics", "Metrics", f, M{"A": a.activity(r.Context(), store.Metrics, f), "Groups": groups, "Count": len(rows), "Pager": pager("/metrics", f, total)})
}

func (a *Server) metric(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	s, err := a.store.Series(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f := parseFilter(r, 1)
	pts, err := a.store.Points(r.Context(), id, 500, f.From, f.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	recent := make([]model.Point, 0, 40)
	for i := len(pts) - 1; i >= 0 && len(recent) < 40; i-- {
		recent = append(recent, pts[i])
	}
	sib, _, _ := a.store.ListSeries(r.Context(), store.Query{Text: s.Name, Service: s.Service, Limit: 50})
	var others []model.Series
	for _, o := range sib {
		if o.ID != s.ID && o.Name == s.Name {
			others = append(others, o)
		}
	}
	hl, hv := s.Headline()
	chart := spark(pts, 900, 220)
	raw := make([][2]float64, len(pts))
	for i, p := range pts {
		raw[i] = [2]float64{float64(p.TS / 1e6), p.V}
	}
	pj, _ := json.Marshal(raw)
	zoomed := f.From > 0 || f.To > 0
	heat, err := a.heat(r.Context(), s, f.From, f.To, 60)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	exs, err := a.store.SeriesExemplars(r.Context(), id, f.From, f.To)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	marks := exemplarMarks(exs, chart)
	a.render(w, r, "metric", s.Name, Filter{Range: "all", From: f.From, To: f.To}, M{"Marks": marks, "Exemplars": exs, "S": s, "HL": hl, "HV": hv, "Chart": chart, "PtsJSON": string(pj), "Heat": heat, "Zoomed": zoomed, "Path": r.URL.Path, "N": len(pts), "Recent": recent, "Others": others})
}

func (a *Server) apiMetrics(w http.ResponseWriter, r *http.Request) {
	f := parseFilter(r, 100)
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		f.Limit = min(n, 1000)
	}
	rows, total, err := a.store.ListSeries(r.Context(), f.query())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := []M{}
	for _, s := range rows {
		attrs := map[string]string{}
		for _, kv := range sortedKV(s.Attrs) {
			attrs[kv[0]] = kv[1]
		}
		o := M{"id": s.ID, "key": s.Key, "service": s.Service, "name": s.Name, "unit": s.Unit, "type": s.Type, "attributes": attrs,
			"samples": s.Samples, "firstUnixNano": s.First, "lastUnixNano": s.Last}
		if s.Valued > 0 {
			o["last"], o["min"], o["max"], o["avg"], o["sum"] = s.LastV, s.Min, s.Max, s.Avg(), s.Sum
		}
		out = append(out, o)
	}
	w.Header().Set("Content-Type", "application/json")
	jsonEnc(w, M{"total": total, "series": out})
}
