package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"oteloscope/internal/model"
	"oteloscope/internal/store"
)

// Filter is the view state carried in the query string of list pages: what to show, in which window and order.
type Filter struct {
	Q, Service, Range, Sev, Type, Sort, Trace, View string
	Errors                                          bool
	Page, Limit                                     int
	From, To                                        int64 // explicit time window (unix ns), 0 = open
}

func parseFilter(r *http.Request, limit int) Filter {
	g := r.URL.Query().Get
	f := Filter{Q: strings.TrimSpace(g("q")), Service: g("service"), Range: g("range"), Sev: g("sev"), Type: g("type"), Sort: g("sort"), Trace: g("trace"), View: g("view"),
		Errors: g("errors") == "1", Limit: limit}
	if _, ok := rangeDur[f.Range]; !ok {
		f.Range = "all"
	}
	f.From, _ = strconv.ParseInt(g("from"), 10, 64)
	f.To, _ = strconv.ParseInt(g("to"), 10, 64)
	f.Page, _ = strconv.Atoi(g("page"))
	if f.Page < 1 {
		f.Page = 1
	}
	return f
}

var rangeDur = map[string]time.Duration{"all": 0, "5m": 5 * time.Minute, "1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour}
var rangeOrder = []string{"5m", "1h", "24h", "7d", "all"}

func (f Filter) since() int64 {
	if d := rangeDur[f.Range]; d > 0 {
		return max(f.From, time.Now().Add(-d).UnixNano())
	}
	return f.From
}
func (f Filter) until() int64 { return f.To }
func (f Filter) offset() int  { return (f.Page - 1) * f.Limit }

// query converts the view state into a store query.
func (f Filter) query() store.Query {
	return store.Query{Text: f.Q, Service: f.Service, Trace: f.Trace, MinSev: model.SevRank(f.Sev), Type: f.Type, Sort: f.Sort,
		ErrorsOnly: f.Errors, Since: f.since(), Until: f.until(), Limit: f.Limit, Offset: f.offset()}
}

// Values encodes the filter as URL query parameters (defaults are omitted).
func (f Filter) Values() url.Values {
	v := url.Values{}
	set := func(k, s string) {
		if s != "" {
			v.Set(k, s)
		}
	}
	set("q", f.Q)
	set("service", f.Service)
	set("sev", f.Sev)
	set("type", f.Type)
	set("sort", f.Sort)
	set("trace", f.Trace)
	set("view", f.View)
	if f.Range != "all" {
		set("range", f.Range)
	}
	if f.From > 0 {
		v.Set("from", strconv.FormatInt(f.From, 10))
	}
	if f.To > 0 {
		v.Set("to", strconv.FormatInt(f.To, 10))
	}
	if f.Errors {
		v.Set("errors", "1")
	}
	return v
}

// href builds a link to path with the filter's parameters; kv pairs override (or, when empty, remove) parameters.
func href(path string, f Filter, kv ...string) string {
	v := f.Values()
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			v.Del(kv[i])
		} else {
			v.Set(kv[i], kv[i+1])
		}
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}
