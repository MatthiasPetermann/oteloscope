package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oteloscope/internal/buildinfo"
	"oteloscope/internal/model"
	"oteloscope/internal/store"
)

var ctx = context.Background()

func msg(n byte, b []byte) []byte {
	return append(append([]byte{n<<3 | 2}, binary.AppendUvarint(nil, uint64(len(b)))...), b...)
}

func newApp(t *testing.T, path string) *Server {
	t.Helper()
	st, err := store.Open(path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(st)
}

func newAppRetain(t *testing.T, path string, retain int) *Server {
	t.Helper()
	st, err := store.Open(path, retain)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(st)
}

func post(t *testing.T, h http.Handler, kind, body string) {
	t.Helper()
	r := httptest.NewRequest("POST", "/v1/"+kind, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(kind, w.Code, w.Body)
	}
}

func get(t *testing.T, h http.Handler, url string, panel bool) string {
	t.Helper()
	r := httptest.NewRequest("GET", url, nil)
	if panel {
		r.Header.Set("HX-Request", "true")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(url, w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "ZgotmplZ") {
		t.Fatal("unsafe template output", url)
	}
	return w.Body.String()
}

func metricPayload(svc, attr string, v int) string {
	return fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":%q}}]},"scopeMetrics":[{"metrics":[{"name":"http.requests","unit":"1","sum":{"dataPoints":[{"timeUnixNano":"%d","asInt":"%d","attributes":[{"key":"route","value":{"stringValue":%q}}]}]}}]}]}]}`, svc, 1_700_000_000_000_000_000+int64(v)*1_000_000_000, v, attr)
}

func TestReceiverAndPages(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	post(t, h, "traces", `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"shop-api"}}]},"scopeSpans":[{"spans":[
		{"traceId":"aaaa","spanId":"01","name":"checkout","startTimeUnixNano":"1000000","endTimeUnixNano":"9000000","attributes":[{"key":"http.method","value":{"stringValue":"POST"}}]},
		{"traceId":"aaaa","spanId":"02","parentSpanId":"01","name":"db.query","startTimeUnixNano":"2000000","endTimeUnixNano":"4000000","status":{"code":2,"message":"boom"}}]}]}]}`)
	post(t, h, "logs", `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"shop-api"}}]},"scopeLogs":[{"logRecords":[{"severityNumber":17,"severityText":"ERROR","traceId":"aaaa","body":{"stringValue":"payment declined"}},{"severityText":"INFO","body":{"stringValue":"hello"}}]}]}]}`)
	post(t, h, "metrics", metricPayload("shop-api", "/cart", 5))

	for _, c := range []struct{ url, want string }{
		{"/", "shop-api"},
		{"/traces", "checkout"},
		{"/traces?q=db.que", "checkout"},
		{"/traces?q=POST", "checkout"},
		{"/traces?errors=1", "checkout"},
		{"/traces/aaaa", "boom"},
		{"/logs?sev=ERROR", "payment declined"},
		{"/logs?trace=aaaa", "payment declined"},
		{"/metrics", "http.requests"},
		{"/search?q=pay", "payment declined"},
		{"/search?q=check", "checkout"},
		{"/search?q=route", "http.requests"},
		{"/metrics/1", "/cart"},
	} {
		for _, panel := range []bool{false, true} {
			body := get(t, h, c.url, panel)
			if !strings.Contains(body, c.want) {
				t.Fatalf("%s panel=%v missing %q:\n%s", c.url, panel, c.want, body)
			}
			if strings.Contains(body, "</html>") == panel {
				t.Fatalf("%s panel=%v wrong document shape", c.url, panel)
			}
		}
	}
	if b := get(t, h, "/logs?sev=ERROR", false); strings.Contains(b, "hello") {
		t.Fatal("severity filter leaked INFO")
	}
	if b := get(t, h, "/traces?q=nomatch", false); strings.Contains(b, "checkout") {
		t.Fatal("search did not filter")
	}
	if b := get(t, h, `/search?q=%22%28broken`, false); !strings.Contains(b, "</html>") {
		t.Fatal("hostile query must not break the page")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/traces/missing", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}

func TestMetricsConsolidatedPerKeyAndPersistent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	app := newApp(t, path)
	h := app.Handler()
	for _, v := range []int{3, 9, 6} {
		post(t, h, "metrics", metricPayload("a", "/x", v))
	}
	post(t, h, "metrics", metricPayload("a", "/y", 1))
	post(t, h, "metrics", metricPayload("b", "/x", 1))

	var api struct {
		Total  int
		Series []map[string]any
	}
	check := func(h http.Handler) {
		t.Helper()
		api.Series = nil
		if err := json.Unmarshal([]byte(get(t, h, "/api/metrics?service=a&sort=name", false)), &api); err != nil {
			t.Fatal(err)
		}
		if api.Total != 2 {
			t.Fatalf("want 2 series for service a (one per key), got %d", api.Total)
		}
		var x map[string]any
		for _, s := range api.Series {
			if s["attributes"].(map[string]any)["route"] == "/x" {
				x = s
			}
		}
		if x == nil || x["samples"].(float64) != 3 || x["min"].(float64) != 3 || x["max"].(float64) != 9 || x["avg"].(float64) != 6 || x["last"].(float64) != 9 {
			t.Fatalf("bad consolidation: %v", x)
		}
	}
	check(h)

	app.store.Close()
	reopened, err := store.Open(path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	check(New(reopened).Handler())
	if st, _ := reopened.Stats(ctx); st.Series != 3 || st.Received["metrics"] != 5 {
		t.Fatalf("stats after reopen: %+v", st)
	}
}

func TestRetentionAndClear(t *testing.T) {
	app := newAppRetain(t, filepath.Join(t.TempDir(), "r.db"), 3)
	h := app.Handler()
	for i := 0; i < 5; i++ {
		post(t, h, "logs", fmt.Sprintf(`{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"msg%d"}}]}]}]}`, i))
	}
	if st, _ := app.store.Stats(ctx); st.Logs != 3 || st.Received["logs"] != 5 {
		t.Fatalf("%+v", st)
	}
	if b := get(t, h, "/logs?q=msg0", false); strings.Contains(b, "msg0</span>") {
		t.Fatal("pruned row still in FTS results")
	}
	if b := get(t, h, "/logs?q=msg4", false); !strings.Contains(b, "msg4</span>") {
		t.Fatal("recent row missing")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/clear", nil))
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	if st, _ := app.store.Stats(ctx); st.Logs != 0 {
		t.Fatalf("%+v", st)
	}
}

func TestPagination(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	var recs []string
	for i := 0; i < 120; i++ {
		recs = append(recs, fmt.Sprintf(`{"body":{"stringValue":"row-%03d"}}`, i))
	}
	post(t, h, "logs", `{"resourceLogs":[{"scopeLogs":[{"logRecords":[`+strings.Join(recs, ",")+`]}]}]}`)
	p1 := get(t, h, "/logs", false)
	p3 := get(t, h, "/logs?page=3", false)
	if !strings.Contains(p1, "1–50 of 120") || !strings.Contains(p1, "page=2") || !strings.Contains(p3, "101–120 of 120") || strings.Contains(p3, "Next →") {
		t.Fatal("pager wrong")
	}
}

func TestProtobufGzip(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	b := msg(1, msg(2, msg(2, msg(5, []byte("binary-span")))))
	var buf bytes.Buffer
	g := gzip.NewWriter(&buf)
	g.Write(b)
	g.Close()
	r := httptest.NewRequest("POST", "/v1/traces", &buf)
	r.Header.Set("Content-Type", "application/x-protobuf")
	r.Header.Set("Content-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if !strings.Contains(get(t, h, "/traces?q=binary-span", true), "binary-span") {
		t.Fatal("span missing")
	}
	r = httptest.NewRequest("POST", "/v1/nope", strings.NewReader("{}"))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}

func TestHelpers(t *testing.T) {
	wf := buildWaterfall([]model.Span{{SpanID: "1", Start: 100, End: 200}, {SpanID: "2", ParentID: "1", Start: 125, End: 175}, {SpanID: "3", ParentID: "3", Start: 100, End: 110}})
	if len(wf.Rows) != 3 || wf.Rows[1].Left != "25.0000%" || wf.Rows[1].Width != "50.0000%" || wf.Rows[1].Indent != 14 {
		t.Fatalf("%+v", wf.Rows)
	}
}

func histPayload(temp string, ts int64, count int, sum float64, buckets string) string {
	return fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"lims"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.request.duration","unit":"s","histogram":{"aggregationTemporality":%q,"dataPoints":[{"timeUnixNano":"%d","count":"%d","sum":%v,"max":0.5,"bucketCounts":%s,"explicitBounds":[0.01,0.1,1],"attributes":[{"key":"http.route","value":{"stringValue":"/a"}}]}]}}]}]}]}`, temp, ts, count, sum, buckets)
}

func TestHistogramCumulativeAndDelta(t *testing.T) {
	app := newApp(t, filepath.Join(t.TempDir(), "t.db"))
	h := app.Handler()
	base := int64(1_700_000_000_000_000_000)
	post(t, h, "metrics", histPayload("AGGREGATION_TEMPORALITY_CUMULATIVE", base, 3, 0.06, "[0,3,0,0]"))
	post(t, h, "metrics", histPayload("AGGREGATION_TEMPORALITY_CUMULATIVE", base+1e9, 3, 0.06, "[0,3,0,0]")) // no new observations
	post(t, h, "metrics", histPayload("AGGREGATION_TEMPORALITY_CUMULATIVE", base+2e9, 5, 0.46, "[0,3,2,0]")) // 2 new, mean 0.2
	ss, n, err := app.store.ListSeries(ctx, store.Query{Limit: 10})
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	s := ss[0]
	if s.HCount != 5 || s.HSum != 0.46 || !s.HasMM || s.Temp != 2 {
		t.Fatalf("%+v", s)
	}
	if l, v := s.Headline(); l != "MEAN" || v != "0.092" {
		t.Fatal(l, v)
	}
	pts, _ := app.store.Points(ctx, s.ID, 10, 0, 0)
	if len(pts) != 2 || pts[1].V < 0.1999 || pts[1].V > 0.2001 {
		t.Fatalf("interval means: %+v", pts)
	}
	if q := s.Q(0.5); q != "0.085" {
		t.Fatal(q)
	}
	heat, err := app.heat(ctx, s, 0, 0, 10)
	if err != nil || !heat.Has || heat.Total != 5 || len(heat.Labels) != 4 || heat.Labels[0] != "> 1" || heat.Labels[3] != "≤ 0.01" || heat.P95 == "" {
		t.Fatalf("heat: %+v %v", heat, err)
	}
	if !strings.Contains(get(t, h, "/metrics/1", false), "latency distribution") {
		t.Fatal("heatmap section missing")
	}
	if !strings.Contains(get(t, h, "/metrics", false), "P95") || !strings.Contains(get(t, h, "/metrics/1", false), "Interval means") {
		t.Fatal("hist pages")
	}

	app2 := newApp(t, filepath.Join(t.TempDir(), "d.db"))
	post(t, app2.Handler(), "metrics", histPayload("AGGREGATION_TEMPORALITY_DELTA", base, 2, 0.2, "[0,2,0,0]"))
	post(t, app2.Handler(), "metrics", histPayload("AGGREGATION_TEMPORALITY_DELTA", base+1e9, 2, 0.4, "[0,0,2,0]"))
	ss, _, _ = app2.store.ListSeries(ctx, store.Query{Limit: 10})
	if ss[0].HCount != 4 || ss[0].Buckets != "[0,2,2,0]" {
		t.Fatalf("%+v", ss[0])
	}
	if hd, _ := app2.heat(ctx, ss[0], 0, 0, 5); hd.Total != 4 || len(hd.Cells) != 2 {
		t.Fatalf("delta heat: %+v", hd)
	}
}

func TestTimeWindowActivitySuggest(t *testing.T) {
	app := newApp(t, filepath.Join(t.TempDir(), "t.db"))
	h := app.Handler()
	base := int64(1_700_000_000_000_000_000)
	var recs []string
	for i := 0; i < 100; i++ {
		sev := "INFO"
		if i%10 == 0 {
			sev = "ERROR"
		}
		recs = append(recs, fmt.Sprintf(`{"timeUnixNano":"%d","severityText":%q,"body":{"stringValue":"tick-%03d"}}`, base+int64(i)*1e9, sev, i))
	}
	post(t, h, "logs", `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"clock"}}]},"scopeLogs":[{"logRecords":[`+strings.Join(recs, ",")+`]}]}]}`)

	b := get(t, h, fmt.Sprintf("/logs?from=%d&to=%d", base+40e9, base+49e9), true) // panel only: the live feed lists errors regardless of the filter
	if !strings.Contains(b, "1–10 of 10") || !strings.Contains(b, "tick-045") || strings.Contains(b, "tick-039") || strings.Contains(b, "tick-050") {
		t.Fatalf("window filter wrong: %s", b)
	}
	if !strings.Contains(b, "data-clear") || !strings.Contains(b, `class="screen tl brush"`) {
		t.Fatal("timeline / clear button missing")
	}
	act, err := app.buildActivity(ctx, store.Logs, Filter{Range: "all"}, 10, 0, 0)
	if err != nil || act.Total != 100 || act.Errors != 10 || len(act.Bins) != 10 {
		t.Fatalf("%+v %v", act, err)
	}
	sum := 0
	for _, bin := range act.Bins {
		sum += bin.N
	}
	if sum != 100 {
		t.Fatalf("bins lose rows: %d", sum)
	}
	act, _ = app.buildActivity(ctx, store.Logs, Filter{Range: "all", From: base + 40e9, To: base + 49e9}, 10, 0, 0)
	if !act.HasSel || act.SelL <= 0 || act.SelW <= 0 || act.SelL+act.SelW > 100.0001 {
		t.Fatalf("selection: %+v", act)
	}
	var sg []Suggest
	if err := json.Unmarshal([]byte(get(t, h, "/api/suggest?q=clo", false)), &sg); err != nil || len(sg) < 2 || sg[0].Kind != "service" || sg[len(sg)-1].Kind != "search" {
		t.Fatalf("%v %+v", err, sg)
	}
	if b := get(t, h, "/api/suggest?q=", false); strings.TrimSpace(b) != "[]" {
		t.Fatal(b)
	}
}

func TestMetricZoomAndSelfTime(t *testing.T) {
	app := newApp(t, filepath.Join(t.TempDir(), "t.db"))
	h := app.Handler()
	for _, v := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
		post(t, h, "metrics", metricPayload("a", "/x", v))
	}
	b := get(t, h, "/metrics/1", false)
	if !strings.Contains(b, `data-pts="[[`) {
		t.Fatal("chart data missing")
	}
	from := int64(1_700_000_000_000_000_000) + 3e9
	z := get(t, h, fmt.Sprintf("/metrics/1?from=%d&to=%d", from, from+2e9), false)
	if !strings.Contains(z, "<i>PTS</i><b>3</b>") || !strings.Contains(z, "CLR ZOOM") {
		t.Fatalf("zoom: %s", z)
	}
	wf := buildWaterfall([]model.Span{{SpanID: "1", Start: 0, End: 1000}, {SpanID: "2", ParentID: "1", Start: 100, End: 500}})
	if wf.Rows[0].Self != 600 || wf.Rows[1].Self != 400 || !wf.Rows[0].Hot {
		t.Fatalf("%+v", wf.Rows)
	}
}

func TestPaletteCodes(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range paletteBase {
		if len(c.Code) != 3 || strings.ToUpper(c.Code) != c.Code || seen[c.Code] {
			t.Fatalf("palette code %q must be unique and three upper-case letters", c.Code)
		}
		seen[c.Code] = true
	}
	app := newApp(t, filepath.Join(t.TempDir(), "t.db"))
	h := app.Handler()
	post(t, h, "logs", `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"trcsvc"}}]},"scopeLogs":[{"logRecords":[{"body":{"stringValue":"hello"}}]}]}]}`)
	all := get(t, h, "/palette", false)
	for code := range seen {
		if !strings.Contains(all, ">"+code+"</span>") {
			t.Fatalf("code %s missing in empty palette", code)
		}
	}
	// typing a code ranks that command first, even if a service matches the same letters
	b := get(t, h, "/palette?q=trc", false)
	if i, j := strings.Index(b, ">TRC</span>"), strings.Index(b, ">SVC</span>"); i < 0 || j < 0 || i > j || !strings.Contains(b[:i], "<li>") {
		t.Fatalf("TRC not first:\n%s", b)
	}
	if !strings.Contains(get(t, h, "/palette?q=zzzz", false), "FND") {
		t.Fatal("search fallback missing")
	}
	if !strings.Contains(get(t, h, "/palette?q=run", false), `data-act="run"`) {
		t.Fatal("RUN action missing")
	}
}

func TestAbout(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	old := buildinfo.Version
	buildinfo.Version = "v1.2.3-4-gabcdef0"
	defer func() { buildinfo.Version = old }()
	b := get(t, h, "/about", true)
	for _, want := range []string{"Matthias Petermann", "© 2026", "v1.2.3-4-gabcdef0", "modernc", "4.0.2", "MIT License", "/static/NOTICE.txt"} {
		if !strings.Contains(b, want) {
			t.Fatalf("about popup missing %q:\n%s", want, b)
		}
	}
	if !strings.Contains(get(t, h, "/", false), `hx-get="/about"`) || !strings.Contains(get(t, h, "/", false), "v1.2.3-4-gabcdef0") {
		t.Fatal("logo button / version plate missing in layout")
	}
	if strings.Contains(b, "<html") {
		t.Fatal("about must be a fragment")
	}
}

func TestLicenseNotices(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	b := get(t, h, "/static/NOTICE.txt", false)
	for _, want := range []string{"MIT License", "Copyright (c) 2026 Matthias Petermann", "htmx 4.0.2", "modernc.org/sqlite", "modernc.org/libc", "go-humanize", "musl"} {
		if !strings.Contains(b, want) {
			t.Fatalf("NOTICE.txt missing %q", want)
		}
	}
}

func TestSevenSegment(t *testing.T) {
	s := string(seg("0.5"))
	for _, want := range []string{`href="#sg30"`, `href="#sgdot"`, `href="#sg35"`, `aria-label="0.5"`, "<svg"} {
		if !strings.Contains(s, want) {
			t.Fatalf("seg(0.5) missing %q: %s", want, s)
		}
	}
	if !strings.Contains(string(seg("—")), `href="#sg2d"`) {
		t.Fatal("em dash should render as the minus glyph")
	}
	if strings.Count(string(seg("12 3")), "<use") != 4 {
		t.Fatal("a space is an unlit cell (ghost segments only) and must still occupy width")
	}
	if strings.Count(string(seg("1>3")), "<use") != 2 {
		t.Fatal("unknown characters must not emit a glyph")
	}
	sprite := string(segSprite())
	for _, r := range "0123456789-" {
		if !strings.Contains(sprite, fmt.Sprintf(`id="sg%x"`, r)) {
			t.Fatalf("sprite lacks glyph %q", r)
		}
	}
	if !strings.Contains(sprite, `id="sgdot"`) || !strings.Contains(sprite, `id="sgcol"`) {
		t.Fatal("sprite lacks dot or colon")
	}
	// '8' lights all seven segments, '1' lights two
	sym := func(id string) string {
		i := strings.Index(sprite, `id="`+id+`"`)
		return sprite[i : i+strings.Index(sprite[i:], "</symbol>")]
	}
	if strings.Count(sym("sg38"), `class="sg-on"`) != 7 || strings.Count(sym("sg31"), `class="sg-on"`) != 2 {
		t.Fatal("segment maps wrong")
	}
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	b := get(t, h, "/", false)
	if !strings.Contains(b, `id="sg30"`) || !strings.Contains(b, `class="seg"`) || !strings.Contains(b, `id="clk"`) {
		t.Fatal("layout lacks sprite, readouts or clock")
	}
}

func TestLamps(t *testing.T) {
	app := newApp(t, filepath.Join(t.TempDir(), "t.db"))
	h := app.Handler()
	lamp := func(body, label string) string {
		i := strings.Index(body, "<b>"+label+"</b>")
		if i < 0 {
			t.Fatalf("lamp %s missing in %s", label, body)
		}
		j := strings.LastIndex(body[:i], `<i class="led `)
		return body[j:i]
	}
	idle := get(t, h, "/leds", false)
	for _, l := range []string{"TRC", "MTR", "LOG", "FLT"} {
		if c := lamp(idle, l); strings.Contains(c, " on") || strings.Contains(c, " hot") {
			t.Fatalf("%s lit with no data: %s", l, c)
		}
	}
	now := time.Now().UnixNano()
	post(t, h, "logs", fmt.Sprintf(`{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"timeUnixNano":"%d","severityText":"ERROR","body":{"stringValue":"boom"}}]}]}]}`, now))
	live := get(t, h, "/leds", false)
	if !strings.Contains(lamp(live, "LOG"), "g hot") {
		t.Fatalf("LOG should be hot right after ingest: %s", lamp(live, "LOG"))
	}
	if !strings.Contains(lamp(live, "FLT"), "r on") {
		t.Fatalf("FLT should be lit by a recent error log: %s", lamp(live, "FLT"))
	}
	if strings.Contains(lamp(live, "TRC"), " hot") || strings.Contains(lamp(live, "MTR"), " hot") {
		t.Fatal("untouched signals must stay dark")
	}
	// age rules
	ls, err := app.lamps(ctx, time.Now().Add(20*time.Second))
	if err != nil || ls[2].State != "on" {
		t.Fatalf("after 20s the lamp should be steady on: %+v %v", ls, err)
	}
	ls, _ = app.lamps(ctx, time.Now().Add(2*time.Minute))
	if ls[2].State != "off" {
		t.Fatalf("after 2min the lamp should be off: %+v", ls)
	}
	if !strings.Contains(get(t, h, "/", false), `hx-get="/leds"`) {
		t.Fatal("layout must poll /leds")
	}
}

func TestControlPanel(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	b := get(t, h, "/traces?range=1h&sort=slow&errors=1", false)
	for _, want := range []string{
		`<input type="radio" name="range" value="1h" checked>`,
		`<input type="radio" name="sort" value="slow" checked>`,
		`<input type="checkbox" name="errors" value="1" checked>`,
		`class="knob"`, `class="bank"`, `class="latch"`, `data-auto`, "Horizontal", "Vertical", "Trigger",
	} {
		if !strings.Contains(b, want) {
			t.Fatalf("control panel missing %q", want)
		}
	}
	if strings.Count(b, `name="range" value=`) != 5 {
		t.Fatal("TIME knob must have five detents")
	}
	l := get(t, h, "/logs?sev=WARN", false)
	if strings.Count(l, `name="sev" value=`) != 7 || !strings.Contains(l, `<input type="radio" name="sev" value="WARN" checked>`) {
		t.Fatal("LEVEL knob must have seven detents with WARN selected")
	}
	m := get(t, h, "/metrics?type=histogram", false)
	if !strings.Contains(m, `<input type="radio" name="type" value="histogram" checked>`) {
		t.Fatal("type bank lost its state")
	}
	if !strings.Contains(get(t, h, "/", false), `name="ph" value="green"`) {
		t.Fatal("phosphor switch missing")
	}
}

func TestStaticCachingAndHeaders(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/static/style.css", nil))
	etag := w.Header().Get("ETag")
	if w.Code != 200 || etag == "" || w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("static asset needs ETag and no-cache: %d %q", w.Code, etag)
	}
	r := httptest.NewRequest("GET", "/static/style.css", nil)
	r.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Fatalf("matching ETag must give an empty 304, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer"} {
		if w.Header().Get(k) != v {
			t.Fatalf("header %s = %q, want %q", k, w.Header().Get(k), v)
		}
	}
}

func TestBrandAndConfirmDialog(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	b := get(t, h, "/", false)
	if !strings.Contains(b, `<b>otel</b>oscope`) {
		t.Fatal("brand must read otel (accent) + oscope")
	}
	if !strings.Contains(get(t, h, "/about", true), `<b>otel</b>oscope`) {
		t.Fatal("about popup brand wrong")
	}
	for _, want := range []string{`id="confirm"`, `role="alertdialog"`, `data-cf="no"`, `data-cf="yes"`, `data-confirm-danger`, `data-confirm-title="Clear memory"`, `hx-confirm="Delete ALL`} {
		if !strings.Contains(b, want) {
			t.Fatalf("confirm dialog markup missing %q", want)
		}
	}
	js := string(mustRead(t, h, "/static/oteloscope.js"))
	if !strings.Contains(js, "htmx:confirm") || !strings.Contains(js, "issueRequest") || !strings.Contains(js, "dropRequest") {
		t.Fatal("htmx:confirm must be intercepted")
	}
	for _, line := range strings.Split(js, "\n") {
		code := strings.TrimSpace(line)
		if strings.HasPrefix(code, "//") || strings.HasPrefix(code, "/*") {
			continue
		}
		code = strings.NewReplacer("openConfirm(", "", "closeConfirm(", "").Replace(code)
		if strings.Contains(code, "confirm(") || strings.Contains(code, "alert(") {
			t.Fatalf("native dialog call left in JS: %s", line)
		}
	}
}

func mustRead(t *testing.T, h http.Handler, url string) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", url, nil))
	if w.Code != 200 {
		t.Fatal(url, w.Code)
	}
	return w.Body.Bytes()
}

func TestOtherSeriesUsesFullWidth(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	post(t, h, "metrics", metricPayload("a", "/x", 1))
	post(t, h, "metrics", metricPayload("a", "/y", 2))
	b := get(t, h, "/metrics/1", false)
	i, j := strings.Index(b, "Latest points"), strings.Index(b, "Other series of this metric")
	if i < 0 || j < 0 || j < i {
		t.Fatalf("section order wrong (points %d, other %d)", i, j)
	}
	if !strings.Contains(b[i:j], "</table></div></div>") {
		t.Fatal("the two-column block must be closed before the full-width section")
	}
	if strings.Contains(b[:i], "Other series of this metric") {
		t.Fatal("other series must no longer sit in the left column")
	}
}

func spanJSON(svc, trace, id, parent, name string, start, end int64, errCode int) string {
	st := ""
	if errCode > 0 {
		st = fmt.Sprintf(`,"status":{"code":%d}`, errCode)
	}
	return fmt.Sprintf(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":%q}}]},"scopeSpans":[{"spans":[{"traceId":%q,"spanId":%q,"parentSpanId":%q,"name":%q,"startTimeUnixNano":"%d","endTimeUnixNano":"%d"%s}]}]}]}`, svc, trace, id, parent, name, start, end, st)
}

func patchFixture(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	app := newApp(t, filepath.Join(t.TempDir(), "t.db"))
	h := app.Handler()
	base := int64(1_700_000_000_000_000_000)
	for i := 0; i < 5; i++ {
		tr := fmt.Sprintf("trace%02d", i)
		b := base + int64(i)*1e9
		post(t, h, "traces", spanJSON("gateway", tr, "g1", "", "GET /x", b, b+9e6, 0))
		post(t, h, "traces", spanJSON("lims", tr, "l1", "g1", "handle", b+1e6, b+8e6, 0))
		code := 0
		if i < 2 {
			code = 2
		}
		post(t, h, "traces", spanJSON("db-proxy", tr, "d1", "l1", "query", b+2e6, b+6e6, code))
		post(t, h, "traces", spanJSON("lims", tr, "l2", "l1", "inner", b+3e6, b+4e6, 0)) // same service: no cable
	}
	post(t, h, "logs", `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"logonly"}}]},"scopeLogs":[{"logRecords":[{"body":{"stringValue":"hi"}}]}]}]}`)
	return app, h
}

func TestPatchbayEdges(t *testing.T) {
	app, _ := patchFixture(t)
	edges, err := app.edgesFor(ctx, Filter{Range: "all"})
	if err != nil || len(edges) != 2 {
		t.Fatalf("want exactly the two cross-service paths, got %+v %v", edges, err)
	}
	var gl, ld store.Edge
	for _, e := range edges {
		switch e.From + ">" + e.To {
		case "gateway>lims":
			gl = e
		case "lims>db-proxy":
			ld = e
		}
	}
	if gl.Calls != 5 || gl.Errors != 0 || ld.Calls != 5 || ld.Errors != 2 || ld.AvgNS != 4e6 || !strings.HasPrefix(ld.LastTrace, "trace") {
		t.Fatalf("edge stats wrong: %+v %+v", gl, ld)
	}
	base := int64(1_700_000_000_000_000_000)
	win, _ := app.edgesFor(ctx, Filter{Range: "all", From: base + 3e9, To: base + 4e9 + 5e6})
	if len(win) != 2 || win[0].Calls != 2 {
		t.Fatalf("time window not applied: %+v", win)
	}
	none, _ := app.edgesFor(ctx, Filter{Range: "all", From: base + 100e9})
	if len(none) != 0 {
		t.Fatalf("window after the data must be empty: %+v", none)
	}
}

func TestPatchbayPage(t *testing.T) {
	_, h := patchFixture(t)
	b := get(t, h, "/patch", false)
	for _, want := range []string{
		`class="cable t-trc"`, `class="cable err t-trc"`, `data-from="gateway"`, `data-to="lims"`, `data-from="lims"`, `data-to="db-proxy"`,
		`data-href="/traces/trace`, `data-calls="5"`, `data-err="2"`, `>5 · 2 err<`,
		`class="node" href="/traces?service=gateway" data-svc="gateway"`, `class="node err" href="/traces?service=db-proxy" data-svc="db-proxy"`, `ENTRY`, `TIER 1`, `LEAVES`,
		`id="route"`, `data-kind="trc"`, `data-kind="mtr"`, `data-kind="log"`, `data-kind="any"`, `data-path="/scope"`, `data-path="/metrics"`, `data-path="/search"`,
		`href="/logs?service=logonly"`, `Service map`, `Routing`,
	} {
		if !strings.Contains(b, want) {
			t.Fatalf("patch page missing %q", want)
		}
	}
	// a service that only sent logs has dead TRC and MTR jacks but a live LOG jack
	for _, dead := range []string{`class="rj out dead" href="/traces?service=logonly"`, `class="rj out dead" href="/metrics?service=logonly"`} {
		if !strings.Contains(b, dead) {
			t.Fatalf("expected dead jack %q", dead)
		}
	}
	if strings.Contains(b, `class="rj out dead" href="/logs?service=logonly"`) {
		t.Fatal("LOG jack of a log-sending service must be live")
	}
	if !strings.Contains(get(t, h, "/", false), `data-page="patch"`) || !strings.Contains(get(t, h, "/", false), "open patchbay") {
		t.Fatal("navigation / overview link to the patchbay missing")
	}
	if !strings.Contains(get(t, h, "/palette?q=pch", false), ">PCH</span>") {
		t.Fatal("palette lacks the PCH command")
	}
	if !strings.Contains(get(t, h, "/patch?range=5m", false), "No cross-service calls") {
		t.Fatal("time window without calls must show the empty state")
	}
	if !strings.Contains(get(t, h, "/patch", true), `data-page="patch"`) {
		t.Fatal("htmx partial render failed")
	}
}

func TestPatchGeometry(t *testing.T) {
	m := buildPatchMap([]store.Edge{{From: "a", To: "b", Calls: 100, Errors: 1, LastTrace: "t1"}, {From: "a", To: "c", Calls: 10, LastTrace: "t2"}, {From: "b", To: "d-service", Calls: 50, LastTrace: "t3"}})
	if len(m.Nodes) != 4 || len(m.Cables) != 3 || len(m.Tiers) != 3 || m.H <= 0 || m.W <= 0 {
		t.Fatalf("%+v", m)
	}
	if m.TierOf["a"] != 0 || m.TierOf["b"] != 1 || m.TierOf["c"] != 2 || m.TierOf["d-service"] != 2 {
		t.Fatalf("tiers wrong: %v", m.TierOf)
	}
	var d PNode
	for _, n := range m.Nodes {
		if n.Name == "d-service" {
			d = n
		}
	}
	if d.Label != "d" || d.In != 50 || d.Out != 0 {
		t.Fatalf("node stats/label wrong: %+v", d)
	}
	c := m.Cables[0]
	if c.Width <= m.Cables[1].Width || !c.Err || m.Cables[1].Err || c.WS <= c.WB || c.WB <= c.Width || c.Back {
		t.Fatalf("cable widths / error flag wrong: %+v %+v", c, m.Cables[1])
	}
	for _, n := range m.Nodes {
		if n.X < 0 || n.X+m.NodeW > m.W || n.Y < 0 || n.Y+m.NodeH > m.H {
			t.Fatalf("node outside the canvas: %+v (%v x %v)", n, m.W, m.H)
		}
	}
	// a cable leaves the right jack of its caller and enters the left jack of its callee
	pos := map[string]PNode{}
	for _, n := range m.Nodes {
		pos[n.Name] = n
	}
	if c.X1 != pos["a"].OutX+pmPlug || c.X2 != pos["b"].InX-pmPlug || c.Y1 != pos["a"].JY || c.Y2 != pos["b"].JY {
		t.Fatalf("cable endpoints not on jacks: %+v", c)
	}

	r := buildRouting([]store.ServiceRow{{Name: "z", Spans: 1}, {Name: "a", Logs: 3}, {Name: "m", Spans: 2}}, map[string]int{"z": 0, "m": 1})
	if r.Rows[0].Name != "z" || r.Rows[1].Name != "m" || r.Rows[2].Name != "a" || len(r.Rows[2].Jacks) != 3 || len(r.Sinks) != 5 || r.H < 330 {
		t.Fatalf("routing rows must follow the call graph: %+v", r)
	}
	if r.Rows[2].Jacks[2].Count != 3 || r.Rows[2].Jacks[2].Href != "/logs?service=a" {
		t.Fatalf("jack wiring wrong: %+v", r.Rows[2].Jacks)
	}
}

func TestPatchGraphCycleAndLayers(t *testing.T) {
	// broker <-> worker is a cycle; the layout must stay finite, with the weaker direction as a back edge
	m := buildPatchMap([]store.Edge{
		{From: "web", To: "order", Calls: 100}, {From: "order", To: "broker", Calls: 90},
		{From: "broker", To: "worker", Calls: 80}, {From: "worker", To: "broker", Calls: 20}, {From: "order", To: "db", Calls: 70},
	})
	if m.TierOf["web"] != 0 || m.TierOf["order"] != 1 || m.TierOf["broker"] != 2 || m.TierOf["worker"] != 3 || m.TierOf["db"] != 3 {
		t.Fatalf("tiers: %v", m.TierOf)
	}
	backs := 0
	for _, c := range m.Cables {
		if c.Back {
			backs++
			if c.From != "worker" || c.To != "broker" {
				t.Fatalf("wrong back edge: %+v", c)
			}
		}
	}
	if backs != 1 {
		t.Fatalf("want exactly one back edge, got %d", backs)
	}
}

func TestPatchGraphMinorEdgeAndLeaves(t *testing.T) {
	// inv -> cat is a rare cron call: it must not push cat behind inv, and is drawn as a back edge
	m := buildPatchMap([]store.Edge{
		{From: "web", To: "cat", Calls: 100}, {From: "web", To: "order", Calls: 100}, {From: "order", To: "inv", Calls: 90},
		{From: "inv", To: "cat", Calls: 3}, {From: "cat", To: "db", Calls: 100}, {From: "inv", To: "db", Calls: 80},
	})
	if m.TierOf["cat"] != 1 || m.TierOf["inv"] != 2 || m.TierOf["db"] != 3 {
		t.Fatalf("tiers: %v", m.TierOf)
	}
	var backs []string
	for _, c := range m.Cables {
		if c.Back {
			backs = append(backs, c.From+">"+c.To)
		}
	}
	if len(backs) != 1 || backs[0] != "inv>cat" {
		t.Fatalf("back edges: %v", backs)
	}
	if last := m.Tiers[len(m.Tiers)-1].Label; last != "LEAVES" {
		t.Fatalf("last tier label %q", last)
	}
}

func TestPatchCableSignalColours(t *testing.T) {
	_, h := patchFixture(t)
	css := string(mustRead(t, h, "/static/style.css"))
	for _, want := range []string{"--sig-trc:#ffd23c", "--sig-mtr:#4da6ff", "--sig-log:#5fe07a", "--sig-err:#ff564d", ".cable.t-mtr", ".cable.t-log", ".cable.err"} {
		if !strings.Contains(css, want) {
			t.Fatalf("stylesheet lacks %q", want)
		}
	}
	// the colours are fixed values, not derived from the phosphor theme
	for _, v := range []string{"--sig-trc", "--sig-mtr", "--sig-log", "--sig-err"} {
		i := strings.Index(css, v+":")
		if i < 0 || strings.Contains(css[i:i+30], "var(--ph") {
			t.Fatalf("%s must be a fixed colour", v)
		}
	}
	js := string(mustRead(t, h, "/static/oteloscope.js"))
	if !strings.Contains(js, "'saved t-' + p.kind") || !strings.Contains(js, "'tmp t-' + kind") {
		t.Fatal("saved and dragged cables must carry the signal class")
	}
	b := get(t, h, "/patch", false)
	for _, want := range []string{`class="sw t-trc"`, `class="sw t-mtr"`, `class="sw t-log"`, `class="sw t-err"`, `class="cable err t-trc"`} {
		if !strings.Contains(b, want) {
			t.Fatalf("patch page lacks %q", want)
		}
	}
}

func TestEdgesAreCachedAndClearDropsTheCache(t *testing.T) {
	app, _ := patchFixture(t)
	a, _ := app.edgesFor(ctx, Filter{Range: "all"})
	b, _ := app.edgesFor(ctx, Filter{Range: "all"})
	if len(a) == 0 || len(a) != len(b) || &a[0] != &b[0] {
		t.Fatal("second call within the TTL must come from the cache")
	}
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/clear", nil))
	if c, _ := app.edgesFor(ctx, Filter{Range: "all"}); len(c) != 0 {
		t.Fatal("Clear must drop the edge cache")
	}
}

func TestParseChannels(t *testing.T) {
	got := parseChannels(url.Values{"ch": {"trc:a", "trc:a", "xx:b", "log:c:d", "mtr:", "nocolon"}, "add": {"mtr:e"}})
	want := [][2]string{{"trc", "a"}, {"log", "c:d"}, {"mtr", "e"}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	var many []string
	for i := 0; i < 12; i++ {
		many = append(many, fmt.Sprintf("trc:s%d", i))
	}
	if n := len(parseChannels(url.Values{"ch": many})); n != maxChannels {
		t.Fatalf("channel cap: %d", n)
	}
	if got := parseChannels(url.Values{}); got == nil {
		t.Fatal("an empty list must not be nil (it is serialised as JSON)")
	}
}

func TestScopePage(t *testing.T) {
	_, h := patchFixture(t)
	b := get(t, h, "/scope?ch=trc:lims&ch=log:lims&ch=mtr:lims&ch=trc:nobody", false)
	for _, want := range []string{
		`class="screen scopech t-trc" data-ch="trc:lims"`, `class="screen scopech t-log" data-ch="log:lims"`, `class="screen scopech t-mtr" data-ch="mtr:lims"`,
		`CH1`, `CH4`, `no TRC data from nobody`, `class="unplug-x"`, `id="scopesync"`, `data-ch="[[&#34;trc&#34;,&#34;lims&#34;]`,
		`<optgroup label="TRC">`, `open TRC`, `name="ch" value="trc:lims"`,
	} {
		if !strings.Contains(b, want) {
			t.Fatalf("scope page missing %q", want)
		}
	}
	// unplugging CH1 leaves the other channels in the link
	if !strings.Contains(b, `href="/scope?ch=log%3Alims&amp;ch=mtr%3Alims&amp;ch=trc%3Anobody"`) {
		t.Fatalf("remove link wrong:\n%s", b[strings.Index(b, "unplug-x")-200:strings.Index(b, "unplug-x")+60])
	}
	// the last channel's remove link is an explicit empty list so saved patches are not restored
	if one := get(t, h, "/scope?ch=trc:lims", false); !strings.Contains(one, `href="/scope?clear=1"`) {
		t.Fatal("removing the last channel must produce ?clear=1")
	}
	empty := get(t, h, "/scope", false)
	if !strings.Contains(empty, "No channels patched") || !strings.Contains(empty, `data-ch="[]"`) {
		t.Fatal("empty state / sync marker wrong")
	}
	if !strings.Contains(get(t, h, "/", false), `data-page="scope"`) || !strings.Contains(get(t, h, "/palette?q=scp", false), ">SCP</span>") {
		t.Fatal("navigation / palette entry for the scope missing")
	}
	// the patchbay offers SCOPE as a screen that accepts every signal
	if p := get(t, h, "/patch", false); !strings.Contains(p, `data-kind="any" data-path="/scope"`) {
		t.Fatal("SCOPE sink missing on the patchbay")
	}
}

func TestNameplate(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	b := get(t, h, "/about", true)
	for _, want := range []string{`class="np"`, "OTL-3000", "Serial no.", "Firmware", "Mfg. date", "Manufacturer", `class="np-code"`, `<rect x="`, "Third-party notices", `data-close`, "<b>otel</b>oscope"} {
		if !strings.Contains(b, want) {
			t.Fatalf("nameplate missing %q", want)
		}
	}
	// the barcode is deterministic and its bars never overlap or leave the canvas
	bars, w := barcode("OTL-3000A1B2C3D")
	again, _ := barcode("OTL-3000A1B2C3D")
	if len(bars) < 20 || fmt.Sprint(bars) != fmt.Sprint(again) {
		t.Fatalf("barcode not deterministic / too small: %d bars", len(bars))
	}
	end := 0
	for _, bar := range bars {
		if bar.X < end || bar.W < 1 || bar.X+bar.W > w {
			t.Fatalf("bad bar %+v (prev end %d, width %d)", bar, end, w)
		}
		end = bar.X + bar.W + 1
	}
}

func TestLiveRail(t *testing.T) {
	_, h := patchFixture(t)
	b := get(t, h, "/rail", false)
	if !strings.Contains(b, `id="rail"`) || !strings.Contains(b, `class="ev err"`) || !strings.Contains(b, `href="/traces/trace`) {
		t.Fatalf("live feed lacks the failed spans:\n%s", b)
	}
	if !strings.Contains(get(t, h, "/", false), `hx-get="/rail"`) {
		t.Fatal("layout must embed the live feed")
	}
	if !strings.Contains(get(t, newApp(t, filepath.Join(t.TempDir(), "e.db")).Handler(), "/rail", false), "All quiet") {
		t.Fatal("empty feed needs its placeholder")
	}
}

func TestLogPatterns(t *testing.T) {
	for in, want := range map[string]string{
		"order 4711 failed in 35.2ms":                         "order <n> failed in <n>ms",
		"user 3f2a9c1e-1111-2222-3333-444455556666 logged in": "user <uuid> logged in",
		"trace 0123456789abcdef0123 dropped":                  "trace <hex> dropped",
		"  spaced   out ":                                     "spaced out",
	} {
		if got := logPattern(in); got != want {
			t.Fatalf("%q -> %q, want %q", in, got, want)
		}
	}
	a := newApp(t, filepath.Join(t.TempDir(), "p.db"))
	h := a.Handler()
	var recs []string
	for i := 0; i < 30; i++ {
		recs = append(recs, fmt.Sprintf(`{"timeUnixNano":"%d","severityText":"ERROR","body":{"stringValue":"card declined for order %d"}}`, 1e18+int64(i)*1e9, 1000+i))
	}
	recs = append(recs, `{"timeUnixNano":"1000000000000000100","severityText":"INFO","body":{"stringValue":"started"}}`)
	post(t, h, "logs", `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"pay"}}]},"scopeLogs":[{"logRecords":[`+strings.Join(recs, ",")+`]}]}]}`)
	b := get(t, h, "/logs?view=patterns", false)
	for _, want := range []string{`class="patrow ERROR"`, "<b>30</b>", "card declined for order &lt;n&gt;", "31 records matched", "2 patterns", `href="/logs?q=card&#43;declined&#43;for&#43;order`} {
		if !strings.Contains(b, want) {
			t.Fatalf("pattern view missing %q:\n%s", want, b)
		}
	}
	if strings.Index(b, "card declined") > strings.Index(b, "started") {
		t.Fatal("largest group must come first")
	}
}

func TestExemplars(t *testing.T) {
	a := newApp(t, filepath.Join(t.TempDir(), "x.db"))
	h := a.Handler()
	var pts []string
	for i := 0; i < 5; i++ {
		ts := 1e18 + int64(i)*1e10
		pts = append(pts, fmt.Sprintf(`{"timeUnixNano":"%d","count":"4","sum":%d,"bucketCounts":["1","3"],"explicitBounds":[1],"exemplars":[{"timeUnixNano":"%d","asDouble":%d.5,"traceId":"%032x","spanId":"%016x"},{"asDouble":1}]}`, ts, 4+i, ts, i, i+1, i+1))
	}
	post(t, h, "metrics", `{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeMetrics":[{"metrics":[{"name":"req.duration","unit":"s","histogram":{"aggregationTemporality":1,"dataPoints":[`+strings.Join(pts, ",")+`]}}]}]}]}`)
	list, _, _ := a.store.ListSeries(ctx, store.Query{Limit: 5})
	if len(list) != 1 {
		t.Fatalf("series: %d", len(list))
	}
	b := get(t, h, fmt.Sprintf("/metrics/%d", list[0].ID), false)
	if n := strings.Count(b, `class="exm"`); n != 5 {
		t.Fatalf("want 5 exemplar marks (the one without a trace id is dropped), got %d", n)
	}
	for _, want := range []string{`href="/traces/00000000000000000000000000000003"`, "Exemplars <span>5</span>", "open trace"} {
		if !strings.Contains(b, want) {
			t.Fatalf("metric page missing %q", want)
		}
	}
	for i := 0; i < store.MaxExemplarsPerSeries+5; i++ {
		post(t, h, "metrics", fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeMetrics":[{"metrics":[{"name":"req.duration","unit":"s","histogram":{"aggregationTemporality":1,"dataPoints":[{"timeUnixNano":"%d","count":"1","sum":1,"bucketCounts":["1","0"],"explicitBounds":[1],"exemplars":[{"asDouble":0.5,"traceId":"%032x"}]}]}}]}]}]}`, int64(1e18)+int64(100+i)*1e9, 99+i))
	}
	ex, _ := a.store.SeriesExemplars(ctx, list[0].ID, 0, 0)
	if len(ex) != store.MaxExemplarsPerSeries {
		t.Fatalf("exemplars must be capped at %d, have %d", store.MaxExemplarsPerSeries, len(ex))
	}
}

func TestSetupKeysAndTVMode(t *testing.T) {
	h := newApp(t, filepath.Join(t.TempDir(), "t.db")).Handler()
	b := get(t, h, "/", false)
	for _, want := range []string{`data-slot="1"`, `data-slot="4"`, `id="sk-store"`} {
		if !strings.Contains(b, want) {
			t.Fatalf("layout missing %q", want)
		}
	}
	if !strings.Contains(get(t, h, "/palette?q=tvm", false), `data-act="tv"`) {
		t.Fatal("TV mode palette action missing")
	}
}

func TestMapTimeline(t *testing.T) {
	app, h := patchFixture(t)
	var got struct {
		Lo, Hi int64
		N      int
		Edges  map[string][][2]int
	}
	if err := json.Unmarshal([]byte(get(t, h, "/patch/timeline", false)), &got); err != nil {
		t.Fatal(err)
	}
	if got.N != timelineBuckets || got.Hi <= got.Lo || len(got.Edges) == 0 {
		t.Fatalf("timeline empty: %+v", got)
	}
	total := 0
	for k, v := range got.Edges {
		if len(v) != got.N {
			t.Fatalf("edge %s has %d buckets", k, len(v))
		}
		for _, b := range v {
			total += b[0]
		}
	}
	var calls int
	edges, _ := app.edgesFor(ctx, Filter{})
	for _, e := range edges {
		calls += e.Calls
	}
	if total != calls {
		t.Fatalf("timeline holds %d calls, the map %d", total, calls)
	}
	if !strings.Contains(get(t, h, "/patch", false), `id="tl"`) {
		t.Fatal("transport missing")
	}
}

func TestTVPage(t *testing.T) {
	a := newApp(t, filepath.Join(t.TempDir(), "tv.db"))
	h := a.Handler()
	if !strings.Contains(get(t, h, "/tv", false), "No services yet") {
		t.Fatal("empty wall display needs its placeholder")
	}
	now := time.Now().UnixNano()
	span := func(id string, ago time.Duration, status int) string {
		return fmt.Sprintf(`{"traceId":"%032s","spanId":"%016s","name":"op","kind":2,"startTimeUnixNano":"%d","endTimeUnixNano":"%d","status":{"code":%d}}`, id, id, now-int64(ago), now-int64(ago)+1e6, status)
	}
	post(t, h, "traces", `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeSpans":[{"spans":[`+
		span("1", time.Minute, 1)+","+span("2", 30*time.Second, 2)+","+span("3", time.Hour, 2)+`]}]}]}`)
	b := get(t, h, "/tv", false)
	for _, want := range []string{`class="tvtile bad"`, "1 ERR", "Spans / s", `<small>Error rate %</small>`, "1 service failing"} {
		if !strings.Contains(b, want) {
			t.Fatalf("tv page missing %q:\n%s", want, b)
		}
	}
	if strings.Contains(b, "<strong>3</strong>") {
		t.Fatal("spans older than the window must not count")
	}
}

func TestMetricsOrderIsStable(t *testing.T) {
	a := newApp(t, filepath.Join(t.TempDir(), "o.db"))
	h := a.Handler()
	send := func(name string, ts int) {
		post(t, h, "metrics", fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"s"}}]},"scopeMetrics":[{"metrics":[{"name":%q,"gauge":{"dataPoints":[{"timeUnixNano":"%d","asDouble":1}]}}]}]}]}`, name, int64(1e18)+int64(ts)*1e9))
	}
	send("b.metric", 1)
	send("a.metric", 2)
	send("c.metric", 3)
	order := func() string {
		b := get(t, h, "/metrics", true)
		return fmt.Sprint(strings.Index(b, "a.metric") < strings.Index(b, "b.metric"), strings.Index(b, "b.metric") < strings.Index(b, "c.metric"))
	}
	first := order()
	send("a.metric", 10) // newest sample now belongs to a: a "newest first" order would reshuffle
	send("b.metric", 11)
	if first != "true true" || order() != first {
		t.Fatalf("metric cards must keep their position (%s then %s)", first, order())
	}
}

func TestSetupKeysAreMomentary(t *testing.T) {
	js, err := staticFS.ReadFile("static/oteloscope.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "d.url === location.pathname + location.search") || !strings.Contains(string(js), "classList.toggle('full'") {
		t.Fatal("the key of the active setup must stay down")
	}
}
