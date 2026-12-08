package web

import (
	"fmt"
	"math"
	"net/url"
	"oteloscope/internal/model"
	"strings"
)

type SparkData struct {
	Line, Area string
	Lo, Hi     float64
	From, To   int64
}

func spark(pts []model.Point, w, h float64) SparkData {
	d := SparkData{}
	if len(pts) == 0 {
		return d
	}
	d.Lo, d.Hi = pts[0].V, pts[0].V
	d.From, d.To = pts[0].TS, pts[len(pts)-1].TS
	for _, p := range pts {
		d.Lo, d.Hi = min(d.Lo, p.V), max(d.Hi, p.V)
	}
	pad := h * 0.08
	var sb strings.Builder
	for i, p := range pts {
		x := w * float64(i) / max(1, float64(len(pts)-1))
		if d.To > d.From {
			x = w * float64(p.TS-d.From) / float64(d.To-d.From)
		}
		y := h / 2
		if d.Hi > d.Lo {
			y = h - pad - (h-2*pad)*(p.V-d.Lo)/(d.Hi-d.Lo)
		}
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%.2f,%.2f", x, y)
	}
	d.Line = sb.String()
	if len(pts) == 1 {
		d.Line = fmt.Sprintf("0,%.2f %.2f,%.2f", h/2, w, h/2)
	}
	d.Area = fmt.Sprintf("0,%.2f %s %.2f,%.2f", h, d.Line, w, h)
	return d
}

// trend compares the mean of the last third of the kept points with the first third.
func trend(s model.Series, pts []model.Point) (string, string) {
	if len(pts) < 6 || s.Type == "sum" {
		return "", ""
	}
	n := len(pts) / 3
	avg := func(p []model.Point) float64 {
		t := 0.0
		for _, x := range p {
			t += x.V
		}
		return t / float64(len(p))
	}
	a, b := avg(pts[:n]), avg(pts[len(pts)-n:])
	if a == 0 {
		return "", ""
	}
	d := 100 * (b - a) / math.Abs(a)
	switch {
	case d > 5:
		return fmt.Sprintf("▲ %.0f%%", d), "up"
	case d < -5:
		return fmt.Sprintf("▼ %.0f%%", -d), "down"
	}
	return "● steady", "flat"
}

// ExMark places an exemplar on the chart in percent of the plot area.
type ExMark struct {
	X, Y  float64
	Href  string
	Title string
}

// exemplarMarks maps exemplars onto the chart's time and value axes (the same scaling spark uses).
func exemplarMarks(exs []model.Exemplar, c SparkData) []ExMark {
	var out []ExMark
	for _, e := range exs {
		if c.To <= c.From || e.TS < c.From || e.TS > c.To {
			continue
		}
		x := 100 * float64(e.TS-c.From) / float64(c.To-c.From)
		y := 50.0
		if c.Hi > c.Lo {
			y = 100 * (1 - (0.08 + 0.84*min(1, max(0, (e.V-c.Lo)/(c.Hi-c.Lo)))))
		}
		out = append(out, ExMark{X: x, Y: y, Href: "/traces/" + url.PathEscape(e.TraceID), Title: "exemplar " + fnum(e.V) + " · open trace"})
	}
	return out
}
