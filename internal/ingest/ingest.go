// Package ingest decodes OTLP export requests (JSON or protobuf) into model batches.
package ingest

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"oteloscope/internal/model"
)

type M = map[string]any

func obj(v any) M     { m, _ := v.(map[string]any); return m }
func arr(v any) []any { a, _ := v.([]any); return a }
func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func num(v any) float64 { n, _ := strconv.ParseFloat(str(v), 64); return n }
func nanos(v any) int64 { n, _ := strconv.ParseInt(str(v), 10, 64); return n }
func raw(v any) string  { b, _ := json.MarshalIndent(v, "", "  "); return string(b) }
func compact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func anyStr(v any) string {
	m := obj(v)
	if m == nil {
		return str(v)
	}
	for _, k := range []string{"stringValue", "intValue", "doubleValue", "boolValue", "bytesValue"} {
		if x, ok := m[k]; ok {
			return str(x)
		}
	}
	if a, ok := m["arrayValue"]; ok {
		parts := []string{}
		for _, x := range arr(obj(a)["values"]) {
			parts = append(parts, anyStr(x))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	if a, ok := m["kvlistValue"]; ok {
		return compact(flat(arr(obj(a)["values"])))
	}
	return ""
}

func flat(list []any) map[string]string {
	out := map[string]string{}
	for _, a := range list {
		m := obj(a)
		if k := str(m["key"]); k != "" {
			out[k] = anyStr(m["value"])
		}
	}
	return out
}

func service(r M) string {
	if s := flat(arr(obj(r["resource"])["attributes"]))["service.name"]; s != "" {
		return s
	}
	return "unknown"
}

func metricValue(v any) (float64, bool) {
	n, e := strconv.ParseFloat(str(v), 64)
	return n, e == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func severity(t string, n float64) string {
	switch {
	case n >= 21:
		return "FATAL"
	case n >= 17:
		return "ERROR"
	case n >= 13:
		return "WARN"
	case n >= 9:
		return "INFO"
	case n >= 5:
		return "DEBUG"
	case n >= 1:
		return "TRACE"
	}
	t = strings.ToUpper(t)
	for _, v := range []string{"FATAL", "ERROR", "WARN", "INFO", "DEBUG", "TRACE"} {
		if strings.Contains(t, v) {
			return v
		}
	}
	return "LOG"
}

var spanKinds = []string{"UNSPECIFIED", "INTERNAL", "SERVER", "CLIENT", "PRODUCER", "CONSUMER"}

func spanKind(v any) string {
	s := strings.TrimPrefix(str(v), "SPAN_KIND_")
	if n, err := strconv.Atoi(s); err == nil && n >= 0 && n < len(spanKinds) {
		return spanKinds[n]
	}
	return s
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func exemplars(v any, def int64) []model.Exemplar {
	var out []model.Exemplar
	for _, e := range arr(v) {
		x := obj(e)
		tid := str(x["traceId"])
		if tid == "" || len(out) >= 8 {
			continue
		}
		ex := model.Exemplar{TS: nanos(x["timeUnixNano"]), TraceID: tid, SpanID: str(x["spanId"])}
		if ex.TS == 0 {
			ex.TS = def
		}
		for _, k := range []string{"asDouble", "asInt"} {
			if x[k] != nil {
				ex.V, _ = metricValue(x[k])
			}
		}
		out = append(out, ex)
	}
	return out
}

func floats(v any) []float64 {
	var out []float64
	for _, x := range arr(v) {
		out = append(out, num(x))
	}
	return out
}

func temporality(v any, typ string) int {
	s := strings.ToUpper(str(v))
	switch {
	case s == "1" || strings.Contains(s, "DELTA"):
		return 1
	case s == "2" || strings.Contains(s, "CUMULATIVE"):
		return 2
	}
	if typ == "gauge" {
		return 0
	}
	return 2
}

// Kinds are the three OTLP signals; they match the /v1/{kind} endpoints.
const (
	Traces  = "traces"
	Metrics = "metrics"
	Logs    = "logs"
)

// Decode parses an OTLP/HTTP export request body of the given signal kind. Protobuf bodies are
// decoded by a hand-written decoder that covers the common fields; JSON bodies follow the OTLP/JSON mapping.
func Decode(kind string, body []byte, protobuf bool) (model.Batch, error) {
	var root M
	if protobuf {
		var err error
		if root, err = decodeOTLP(kind, body); err != nil {
			return model.Batch{}, err
		}
	} else {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&root); err != nil {
			return model.Batch{}, err
		}
	}
	if root == nil {
		return model.Batch{}, fmt.Errorf("empty payload")
	}
	return build(kind, root), nil
}

func build(kind string, root M) model.Batch {
	keys := map[string][3]string{
		"traces":  {"resourceSpans", "scopeSpans", "spans"},
		"logs":    {"resourceLogs", "scopeLogs", "logRecords"},
		"metrics": {"resourceMetrics", "scopeMetrics", "metrics"},
	}[kind]
	var b model.Batch
	now := time.Now().UnixNano()
	for _, r := range arr(root[keys[0]]) {
		res := obj(r)
		svc := service(res)
		resAttrs := flat(arr(obj(res["resource"])["attributes"]))
		for _, s := range arr(res[keys[1]]) {
			scope := obj(s)
			scopeName := str(obj(scope["scope"])["name"])
			for _, v := range arr(scope[keys[2]]) {
				m := obj(v)
				full := func(extra M) string {
					e := M{"resource": res["resource"], "scope": scope["scope"]}
					for k, x := range extra {
						e[k] = x
					}
					return raw(e)
				}
				switch kind {
				case "traces":
					sp := model.Span{TraceID: str(m["traceId"]), SpanID: str(m["spanId"]), ParentID: str(m["parentSpanId"]), Service: svc, Name: str(m["name"]), Kind: spanKind(m["kind"]),
						Start: nanos(m["startTimeUnixNano"]), End: nanos(m["endTimeUnixNano"]), Attrs: compact(flat(arr(m["attributes"]))), Raw: full(M{"record": m})}
					if sp.TraceID == "" {
						sp.TraceID = randHex(16)
					}
					if sp.Start == 0 {
						sp.Start = now
					}
					if sp.End < sp.Start {
						sp.End = sp.Start
					}
					st := obj(m["status"])
					code := str(st["code"])
					sp.Error = code == "2" || code == "STATUS_CODE_ERROR"
					sp.StatusMsg = str(st["message"])
					b.Spans = append(b.Spans, sp)
				case "logs":
					ts := nanos(m["timeUnixNano"])
					if ts == 0 {
						ts = nanos(m["observedTimeUnixNano"])
					}
					if ts == 0 {
						ts = now
					}
					name := str(m["severityText"])
					if name == "" {
						name = "LOG"
					}
					lvl := severity(name, num(m["severityNumber"]))
					b.Logs = append(b.Logs, model.LogRec{TS: ts, Service: svc, Severity: lvl, Sev: model.SevRank(lvl), Body: anyStr(m["body"]), TraceID: str(m["traceId"]), SpanID: str(m["spanId"]),
						Attrs: compact(flat(arr(m["attributes"]))), Raw: full(M{"record": m})})
				case "metrics":
					for _, typ := range []string{"gauge", "sum", "histogram", "exponentialHistogram", "summary"} {
						body := obj(m[typ])
						for _, p := range arr(body["dataPoints"]) {
							x := obj(p)
							attrs := compact(flat(arr(x["attributes"])))
							ts := nanos(x["timeUnixNano"])
							if ts == 0 {
								ts = now
							}
							se := model.Series{Service: svc, Scope: scopeName, Name: str(m["name"]), Desc: str(m["description"]), Unit: str(m["unit"]), Type: typ, Attrs: attrs}
							sum := sha256.Sum256([]byte(strings.Join([]string{svc, scopeName, se.Name, se.Unit, typ, str(body["aggregationTemporality"]), compact(resAttrs), attrs}, "\x00")))
							se.Key = hex.EncodeToString(sum[:])
							se.LastRaw = full(M{"metric": m["name"], "type": typ, "temporality": body["aggregationTemporality"], "point": x})
							se.Temp = temporality(body["aggregationTemporality"], typ)
							mp := model.MetricPoint{Series: se, TS: ts, Ex: exemplars(x["exemplars"], ts)}
							if se.IsHist() {
								h := &model.Hist{Count: num(x["count"]), Sum: num(x["sum"]), Bounds: floats(x["explicitBounds"]), Buckets: floats(x["bucketCounts"])}
								h.HasMM = x["max"] != nil
								h.Min, h.Max = num(x["min"]), num(x["max"])
								mp.Hist = h
								b.Points = append(b.Points, mp)
								continue
							}
							for _, k := range []string{"asDouble", "asInt", "sum", "count"} {
								if x[k] != nil {
									mp.V, mp.Has = metricValue(x[k])
									break
								}
							}
							b.Points = append(b.Points, mp)
						}
					}
				}
			}
		}
	}
	return b
}
