package web

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"oteloscope/internal/store"
)

// patternScan bounds how many of the newest matching records are grouped.
const patternScan = 20000

var (
	reUUID = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reHex  = regexp.MustCompile(`(?i)\b(?:0x[0-9a-f]+|[0-9a-f]{12,})\b`)
	reNum  = regexp.MustCompile(`\d+(?:[.,:]\d+)*`)
)

// logPattern reduces a message to its template: ids and numbers become placeholders.
func logPattern(body string) string {
	b := strings.Join(strings.Fields(body), " ")
	b = reUUID.ReplaceAllString(b, "<uuid>")
	b = reHex.ReplaceAllString(b, "<hex>")
	return reNum.ReplaceAllString(b, "<n>")
}

// LogPattern is a group of log records that share a service, severity and message template.
type LogPattern struct {
	Service, Severity, Pattern, Example, Href string
	Count, Sev                                int
	First, Last                               int64
}

// logPatterns groups the newest records matching f; the largest groups come first.
func (a *Server) buildLogPatterns(ctx context.Context, f Filter) (out []LogPattern, scanned, total int, err error) {
	msgs, total, err := a.store.LogMessages(ctx, f.query(), patternScan)
	if err != nil {
		return nil, 0, 0, err
	}
	scanned = len(msgs)
	idx := map[string]int{}
	for _, m := range msgs {
		p := logPattern(m.Body)
		key := m.Service + "\x00" + m.Severity + "\x00" + p
		i, ok := idx[key]
		if !ok {
			i = len(out)
			idx[key] = i
			out = append(out, LogPattern{Service: m.Service, Severity: m.Severity, Sev: m.Sev, Pattern: p, Example: m.Body, Last: m.TS, First: m.TS})
		}
		g := &out[i]
		g.Count++
		g.First = min(g.First, m.TS)
		g.Last = max(g.Last, m.TS)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Last > out[j].Last
	})
	if len(out) > 100 {
		out = out[:100]
	}
	for i := range out {
		g := Filter{Service: out[i].Service, Sev: f.Sev, Range: f.Range, From: f.From, To: f.To}
		var words []string
		for _, wd := range strings.Fields(out[i].Pattern) {
			if !strings.ContainsAny(wd, "<>") && len(words) < 5 {
				words = append(words, wd)
			}
		}
		g.Q = strings.Join(words, " ")
		out[i].Href = "/logs?" + g.Values().Encode()
	}
	return out, scanned, total, nil
}

type PatternView struct {
	Rows           []LogPattern
	Scanned, Total int
}

func (a *Server) logPatterns(w http.ResponseWriter, r *http.Request, f Filter) {
	rows, scanned, total, err := a.buildLogPatterns(r.Context(), f)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.render(w, r, "logs", "Logs", f, M{"A": a.activity(r.Context(), store.Logs, f), "Patterns": PatternView{rows, scanned, total}})
}
