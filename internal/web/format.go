package web

import (
	"encoding/json"
	"fmt"
	"io"
	"oteloscope/internal/model"
	"sort"
	"strings"
	"time"
)

func fmtTS(ns int64) string {
	t := time.Unix(0, ns).Local()
	if d := time.Since(t); d < 20*time.Hour && d > -time.Hour {
		return t.Format("15:04:05.000")
	}
	return t.Format("2006-01-02 15:04:05")
}

func fmtDur(ns int64) string {
	switch {
	case ns < 1000:
		return fmt.Sprintf("%d ns", ns)
	case ns < 1e6:
		return fmt.Sprintf("%.1f µs", float64(ns)/1e3)
	case ns < 1e9:
		return fmt.Sprintf("%.2f ms", float64(ns)/1e6)
	case ns < 60e9:
		return fmt.Sprintf("%.2f s", float64(ns)/1e9)
	case ns < 3600e9:
		return fmt.Sprintf("%.1f min", float64(ns)/60e9)
	}
	return fmt.Sprintf("%.1f h", float64(ns)/3600e9)
}

func fmtAgo(ns int64) string {
	d := time.Since(time.Unix(0, ns))
	switch {
	case d < 0:
		return "now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func fmtBytes(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
}

type ChipSet struct {
	Shown [][2]string
	More  int
	All   string
}

var chipPriority = []string{"http.route", "url.path", "http.request.method", "http.method", "http.response.status_code", "http.status_code", "rpc.method", "db.operation.name", "db.system"}

// chips picks the most telling attributes to label a series; the rest go into a tooltip.
func chips(js string, limit int) ChipSet {
	kv := sortedKV(js)
	rank := func(k string) int {
		for i, p := range chipPriority {
			if p == k {
				return i
			}
		}
		return len(chipPriority)
	}
	sorted := append([][2]string(nil), kv...)
	sort.SliceStable(sorted, func(i, j int) bool { return rank(sorted[i][0]) < rank(sorted[j][0]) })
	c := ChipSet{}
	parts := []string{}
	for _, p := range kv {
		parts = append(parts, p[0]+"="+p[1])
	}
	c.All = strings.Join(parts, "\n")
	if len(sorted) > limit {
		c.Shown, c.More = sorted[:limit], len(sorted)-limit
	} else {
		c.Shown = sorted
	}
	return c
}

func short(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func jsonEnc(w io.Writer, v any) {
	e := json.NewEncoder(w)
	e.SetIndent("", "  ")
	e.Encode(v)
}

// fnum and fnum3 format numbers with five and three significant digits.
func fnum(v float64) string  { return model.FormatValue(v) }
func fnum3(v float64) string { return model.FormatShort(v) }

// sortedKV decodes a JSON object of string attributes into key/value pairs sorted by key.
func sortedKV(js string) [][2]string {
	m := map[string]string{}
	json.Unmarshal([]byte(js), &m)
	out := make([][2]string, 0, len(m))
	for k, v := range m {
		out = append(out, [2]string{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}
