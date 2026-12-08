package ingest

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
)

type field struct {
	n, w int
	b    []byte
	v    uint64
}

func fields(b []byte) ([]field, error) {
	a := []field{}
	for len(b) > 0 {
		k, n := binary.Uvarint(b)
		if n <= 0 || k>>3 == 0 {
			return nil, fmt.Errorf("invalid tag")
		}
		b = b[n:]
		f := field{n: int(k >> 3), w: int(k & 7)}
		switch f.w {
		case 0:
			v, n := binary.Uvarint(b)
			if n <= 0 {
				return nil, fmt.Errorf("varint")
			}
			f.v = v
			b = b[n:]
		case 1:
			if len(b) < 8 {
				return nil, fmt.Errorf("fixed64")
			}
			f.v = binary.LittleEndian.Uint64(b)
			b = b[8:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return nil, fmt.Errorf("length")
			}
			b = b[n:]
			f.b = b[:int(l)]
			b = b[int(l):]
		case 5:
			if len(b) < 4 {
				return nil, fmt.Errorf("fixed32")
			}
			f.v = uint64(binary.LittleEndian.Uint32(b))
			b = b[4:]
		default:
			return nil, fmt.Errorf("wire type")
		}
		a = append(a, f)
	}
	return a, nil
}

type spec struct {
	k, t string
	rep  bool
}

func s(k, t string) spec { return spec{k, t, false} }
func a(k, t string) spec { return spec{k, t, true} }

var schemas = map[string]map[int]spec{
	"traces": {1: a("resourceSpans", "rs")}, "logs": {1: a("resourceLogs", "rl")}, "metrics": {1: a("resourceMetrics", "rm")},
	"rs": {1: s("resource", "resource"), 2: a("scopeSpans", "ss")}, "rl": {1: s("resource", "resource"), 2: a("scopeLogs", "sl")}, "rm": {1: s("resource", "resource"), 2: a("scopeMetrics", "sm")},
	"ss": {1: s("scope", "scope"), 2: a("spans", "span")}, "sl": {1: s("scope", "scope"), 2: a("logRecords", "log")}, "sm": {1: s("scope", "scope"), 2: a("metrics", "metric")},
	"resource": {1: a("attributes", "kv")}, "scope": {1: s("name", "str"), 2: s("version", "str"), 3: a("attributes", "kv")}, "kv": {1: s("key", "str"), 2: s("value", "any")}, "any": {1: s("stringValue", "str"), 2: s("boolValue", "bool"), 3: s("intValue", "int"), 4: s("doubleValue", "double"), 5: s("arrayValue", "array"), 6: s("kvlistValue", "kvlist"), 7: s("bytesValue", "hex")}, "array": {1: a("values", "any")}, "kvlist": {1: a("values", "kv")},
	"span": {1: s("traceId", "hex"), 2: s("spanId", "hex"), 3: s("traceState", "str"), 4: s("parentSpanId", "hex"), 5: s("name", "str"), 6: s("kind", "int"), 7: s("startTimeUnixNano", "uint"), 8: s("endTimeUnixNano", "uint"), 9: a("attributes", "kv"), 11: a("events", "event"), 13: a("links", "link"), 15: s("status", "status")}, "event": {1: s("timeUnixNano", "uint"), 2: s("name", "str"), 3: a("attributes", "kv")}, "link": {1: s("traceId", "hex"), 2: s("spanId", "hex"), 3: s("traceState", "str"), 4: a("attributes", "kv")}, "status": {2: s("message", "str"), 3: s("code", "int")},
	"log":    {1: s("timeUnixNano", "uint"), 2: s("severityNumber", "int"), 3: s("severityText", "str"), 5: s("body", "any"), 6: a("attributes", "kv"), 9: s("traceId", "hex"), 10: s("spanId", "hex"), 11: s("observedTimeUnixNano", "uint")},
	"metric": {1: s("name", "str"), 2: s("description", "str"), 3: s("unit", "str"), 5: s("gauge", "number"), 7: s("sum", "number"), 9: s("histogram", "hist"), 10: s("exponentialHistogram", "exp"), 11: s("summary", "summary")}, "number": {1: a("dataPoints", "point"), 2: s("aggregationTemporality", "int"), 3: s("isMonotonic", "bool")}, "hist": {1: a("dataPoints", "hp")}, "exp": {1: a("dataPoints", "ep")}, "summary": {1: a("dataPoints", "sp")},
	"ex": {2: s("timeUnixNano", "uint"), 3: s("asDouble", "double"), 4: s("spanId", "hex"), 5: s("traceId", "hex"), 6: s("asInt", "int")}, "point": {5: a("exemplars", "ex"), 7: a("attributes", "kv"), 2: s("startTimeUnixNano", "uint"), 3: s("timeUnixNano", "uint"), 4: s("asDouble", "double"), 6: s("asInt", "int")}, "hp": {8: a("exemplars", "ex"), 9: a("attributes", "kv"), 2: s("startTimeUnixNano", "uint"), 3: s("timeUnixNano", "uint"), 4: s("count", "uint"), 5: s("sum", "double"), 6: a("bucketCounts", "packeduint"), 7: a("explicitBounds", "packeddouble"), 11: s("min", "double"), 12: s("max", "double")}, "ep": {1: a("attributes", "kv"), 2: s("startTimeUnixNano", "uint"), 3: s("timeUnixNano", "uint"), 4: s("count", "uint"), 5: s("sum", "double"), 6: s("scale", "int"), 7: s("zeroCount", "uint"), 8: s("positive", "buckets"), 9: s("negative", "buckets")}, "buckets": {1: s("offset", "int"), 2: a("bucketCounts", "packeduint")}, "sp": {7: a("attributes", "kv"), 2: s("startTimeUnixNano", "uint"), 3: s("timeUnixNano", "uint"), 4: s("count", "uint"), 5: s("sum", "double"), 6: a("quantileValues", "quantile")}, "quantile": {1: s("quantile", "double"), 2: s("value", "double")}}

func decodeOTLP(kind string, b []byte) (M, error) { return decode(kind, b, 0) }
func decode(kind string, b []byte, depth int) (M, error) {
	if depth > 32 {
		return nil, fmt.Errorf("depth")
	}
	fs, err := fields(b)
	if err != nil {
		return nil, err
	}
	m := M{}
	for _, f := range fs {
		p, ok := schemas[kind][f.n]
		if !ok {
			continue
		}
		var v any
		switch p.t {
		case "str":
			v = string(f.b)
		case "hex":
			v = hex.EncodeToString(f.b)
		case "uint":
			v = strconv.FormatUint(f.v, 10)
		case "int":
			v = strconv.FormatInt(int64(f.v), 10)
		case "bool":
			v = f.v != 0
		case "double":
			v = strconv.FormatFloat(math.Float64frombits(f.v), 'g', -1, 64)
		case "packeduint", "packeddouble":
			if f.w == 2 {
				for b := f.b; len(b) >= 8; b = b[8:] {
					u := binary.LittleEndian.Uint64(b)
					var x any = strconv.FormatUint(u, 10)
					if p.t == "packeddouble" {
						x = strconv.FormatFloat(math.Float64frombits(u), 'g', -1, 64)
					}
					m[p.k] = append(arr(m[p.k]), x)
				}
				continue
			}
			v = strconv.FormatUint(f.v, 10)
		default:
			v, err = decode(p.t, f.b, depth+1)
			if err != nil {
				return nil, err
			}
		}
		if p.rep {
			m[p.k] = append(arr(m[p.k]), v)
		} else {
			m[p.k] = v
		}
	}
	return m, nil
}
