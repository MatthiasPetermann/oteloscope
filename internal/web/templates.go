package web

import (
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"oteloscope/internal/buildinfo"
	"oteloscope/internal/model"
	"time"
)

// M is the data handed to a page template.
type M = map[string]any

var tmpl = template.Must(template.New("ui").Funcs(template.FuncMap{
	"ts": fmtTS, "dur": fmtDur, "ago": fmtAgo, "bytes": fmtBytes, "href": href, "spark": spark, "attrs": sortedKV, "short": short, "seq": func(n int) []int {
		s := make([]int, n)
		for i := range s {
			s[i] = i + 1
		}
		return s
	}, "chips": chips,
	"f":     func(v float64) string { return fmt.Sprintf("%.5g", v) },
	"sub":   func(a, b int64) int64 { return a - b },
	"tdiv":  func(hi, lo, n int64) int64 { return (hi - lo) / n },
	"vdiv":  func(hi, lo float64, n float64) float64 { return (hi - lo) / n },
	"sub1":  func(a int) int { return a - 1 },
	"sub1f": func(a, b float64) float64 { return a - b },
	"nav": func(page, want string) string {
		if page == want {
			return "active"
		}
		return ""
	},
	"seg": seg, "sprite": segSprite, "dict": dict, "opts": opts,
	"rangeOpts": func() []Opt {
		return []Opt{{"5m", "5M"}, {"1h", "1H"}, {"24h", "24H"}, {"7d", "7D"}, {"all", "ALL"}}
	},
	"sevOpts": func() []Opt {
		return []Opt{{"", "ALL"}, {"TRACE", "TRC"}, {"DEBUG", "DBG"}, {"INFO", "INF"}, {"WARN", "WRN"}, {"ERROR", "ERR"}, {"FATAL", "FTL"}}
	},
	"levels": func() []string { return model.Levels[1:] },
	"ranges": func() []string { return rangeOrder },
	"types":  func() []string { return []string{"gauge", "sum", "histogram", "exponentialHistogram", "summary"} },
}).ParseFS(templateFS, "templates/*.html"))

func (a *Server) render(w http.ResponseWriter, r *http.Request, page, title string, f Filter, data M) {
	ctx := r.Context()
	services, err := a.store.Services(ctx)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	data["Page"], data["Title"], data["F"], data["Services"] = page, title, f, services
	data["Self"] = r.URL.RequestURI()
	data["Clock"] = time.Now().Format("15:04:05")
	data["Version"] = buildinfo.Version
	data["Live"] = page != "search"
	name := "layout"
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true" {
		name = "partial"
	}
	if name == "layout" {
		lamps, err := a.lamps(ctx, time.Now())
		if err != nil {
			slog.Warn("computing lamps failed", "err", err)
		}
		data["Leds"] = lamps
		data["Rail"], _ = a.feed(ctx, 16)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "HX-Request")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("rendering template failed", "template", name, "page", page, "err", err)
	}
}

// fail logs err and answers with a generic 500; details stay in the log.
func (a *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("request failed", "method", r.Method, "path", r.URL.RequestURI(), "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
