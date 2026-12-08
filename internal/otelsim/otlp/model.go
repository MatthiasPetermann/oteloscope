// Package otlp contains a minimal OTLP/JSON data model and an HTTP exporter.
// It depends on the standard library only.
package otlp

import (
	"strconv"
	"time"
)

// AnyValue is the OTLP attribute value union (only the scalar cases are needed).
type AnyValue struct {
	String *string  `json:"stringValue,omitempty"`
	Int    *string  `json:"intValue,omitempty"`
	Double *float64 `json:"doubleValue,omitempty"`
	Bool   *bool    `json:"boolValue,omitempty"`
}

// KeyValue is a single attribute.
type KeyValue struct {
	Key   string   `json:"key"`
	Value AnyValue `json:"value"`
}

// Attrs is an attribute list.
type Attrs []KeyValue

func Str(k, v string) KeyValue { return KeyValue{k, AnyValue{String: &v}} }
func Int(k string, v int64) KeyValue {
	s := strconv.FormatInt(v, 10)
	return KeyValue{k, AnyValue{Int: &s}}
}
func Float(k string, v float64) KeyValue { return KeyValue{k, AnyValue{Double: &v}} }
func Bool(k string, v bool) KeyValue     { return KeyValue{k, AnyValue{Bool: &v}} }

// Body returns a string AnyValue, used for log bodies.
func Body(s string) AnyValue { return AnyValue{String: &s} }

// Nanos formats a time as the decimal string OTLP/JSON expects for fixed64 fields.
func Nanos(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

// Resource identifies the producer of telemetry.
type Resource struct {
	Attributes Attrs `json:"attributes"`
}

// Scope is the instrumentation scope.
type Scope struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Span kinds and status codes.
const (
	KindInternal = 1
	KindServer   = 2
	KindClient   = 3
	KindProducer = 4
	KindConsumer = 5

	StatusUnset = 0
	StatusOK    = 1
	StatusError = 2
)

type Status struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

type Event struct {
	TimeUnixNano string `json:"timeUnixNano"`
	Name         string `json:"name"`
	Attributes   Attrs  `json:"attributes,omitempty"`
}

type Link struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
}

type Span struct {
	TraceID      string  `json:"traceId"`
	SpanID       string  `json:"spanId"`
	ParentSpanID string  `json:"parentSpanId,omitempty"`
	Name         string  `json:"name"`
	Kind         int     `json:"kind"`
	Start        string  `json:"startTimeUnixNano"`
	End          string  `json:"endTimeUnixNano"`
	Attributes   Attrs   `json:"attributes,omitempty"`
	Events       []Event `json:"events,omitempty"`
	Links        []Link  `json:"links,omitempty"`
	Status       Status  `json:"status"`
}

type LogRecord struct {
	Time           string   `json:"timeUnixNano"`
	Observed       string   `json:"observedTimeUnixNano"`
	SeverityNumber int      `json:"severityNumber"`
	SeverityText   string   `json:"severityText"`
	Body           AnyValue `json:"body"`
	Attributes     Attrs    `json:"attributes,omitempty"`
	TraceID        string   `json:"traceId,omitempty"`
	SpanID         string   `json:"spanId,omitempty"`
}

// Metric data. Exactly one of the data fields is set.
type Metric struct {
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Unit        string     `json:"unit,omitempty"`
	Gauge       *Gauge     `json:"gauge,omitempty"`
	Sum         *Sum       `json:"sum,omitempty"`
	Histogram   *Histogram `json:"histogram,omitempty"`
	ExpHist     *ExpHist   `json:"exponentialHistogram,omitempty"`
	Summary     *Summary   `json:"summary,omitempty"`
}

const (
	Delta      = 1
	Cumulative = 2
)

type Gauge struct {
	DataPoints []NumberPoint `json:"dataPoints"`
}

type Sum struct {
	DataPoints  []NumberPoint `json:"dataPoints"`
	Temporality int           `json:"aggregationTemporality"`
	Monotonic   bool          `json:"isMonotonic"`
}

// NumberPoint holds either AsInt or AsDouble.
// Exemplar links one measurement of a metric point to the span that produced it.
type Exemplar struct {
	Time     string  `json:"timeUnixNano"`
	AsDouble float64 `json:"asDouble"`
	TraceID  string  `json:"traceId"`
	SpanID   string  `json:"spanId"`
}

type NumberPoint struct {
	Attributes Attrs    `json:"attributes,omitempty"`
	Start      string   `json:"startTimeUnixNano,omitempty"`
	Time       string   `json:"timeUnixNano"`
	AsInt      *string  `json:"asInt,omitempty"`
	AsDouble   *float64 `json:"asDouble,omitempty"`
}

type Histogram struct {
	DataPoints  []HistPoint `json:"dataPoints"`
	Temporality int         `json:"aggregationTemporality"`
}

type HistPoint struct {
	Attributes Attrs      `json:"attributes,omitempty"`
	Start      string     `json:"startTimeUnixNano,omitempty"`
	Time       string     `json:"timeUnixNano"`
	Count      string     `json:"count"`
	Sum        float64    `json:"sum"`
	Buckets    []string   `json:"bucketCounts"`
	Bounds     []float64  `json:"explicitBounds"`
	Min        *float64   `json:"min,omitempty"`
	Max        *float64   `json:"max,omitempty"`
	Exemplars  []Exemplar `json:"exemplars,omitempty"`
}

type ExpHist struct {
	DataPoints  []ExpPoint `json:"dataPoints"`
	Temporality int        `json:"aggregationTemporality"`
}

type ExpBuckets struct {
	Offset int      `json:"offset"`
	Counts []string `json:"bucketCounts"`
}

type ExpPoint struct {
	Attributes Attrs      `json:"attributes,omitempty"`
	Start      string     `json:"startTimeUnixNano,omitempty"`
	Time       string     `json:"timeUnixNano"`
	Count      string     `json:"count"`
	Sum        float64    `json:"sum"`
	Scale      int        `json:"scale"`
	ZeroCount  string     `json:"zeroCount"`
	Positive   ExpBuckets `json:"positive"`
	Min        *float64   `json:"min,omitempty"`
	Max        *float64   `json:"max,omitempty"`
}

type Summary struct {
	DataPoints []SummaryPoint `json:"dataPoints"`
}

type Quantile struct {
	Quantile float64 `json:"quantile"`
	Value    float64 `json:"value"`
}

type SummaryPoint struct {
	Attributes Attrs      `json:"attributes,omitempty"`
	Start      string     `json:"startTimeUnixNano,omitempty"`
	Time       string     `json:"timeUnixNano"`
	Count      string     `json:"count"`
	Sum        float64    `json:"sum"`
	Quantiles  []Quantile `json:"quantileValues"`
}

// Envelope types of the three export requests.
type ScopeSpans struct {
	Scope Scope  `json:"scope"`
	Spans []Span `json:"spans"`
}
type ResourceSpans struct {
	Resource   Resource     `json:"resource"`
	ScopeSpans []ScopeSpans `json:"scopeSpans"`
}
type TracesRequest struct {
	ResourceSpans []ResourceSpans `json:"resourceSpans"`
}

type ScopeLogs struct {
	Scope      Scope       `json:"scope"`
	LogRecords []LogRecord `json:"logRecords"`
}
type ResourceLogs struct {
	Resource  Resource    `json:"resource"`
	ScopeLogs []ScopeLogs `json:"scopeLogs"`
}
type LogsRequest struct {
	ResourceLogs []ResourceLogs `json:"resourceLogs"`
}

type ScopeMetrics struct {
	Scope   Scope    `json:"scope"`
	Metrics []Metric `json:"metrics"`
}
type ResourceMetrics struct {
	Resource     Resource       `json:"resource"`
	ScopeMetrics []ScopeMetrics `json:"scopeMetrics"`
}
type MetricsRequest struct {
	ResourceMetrics []ResourceMetrics `json:"resourceMetrics"`
}
