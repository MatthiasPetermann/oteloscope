// Package model holds the plain data types shared by the OTLP decoder, the store and the web UI.
package model

type Span struct {
	ID                                             int64
	TraceID, SpanID, ParentID, Service, Name, Kind string
	Start, End                                     int64
	Error                                          bool
	StatusMsg, Attrs, Raw                          string
}

type LogRec struct {
	ID                                       int64
	TS                                       int64
	Service, Severity, Body, TraceID, SpanID string
	Sev                                      int
	Attrs, Raw                               string
}

type Hist struct {
	Count, Sum, Min, Max float64
	HasMM                bool
	Bounds, Buckets      []float64
}

// Exemplar is a sampled measurement that points at the trace which produced it.
type Exemplar struct {
	TS              int64
	V               float64
	TraceID, SpanID string
}

type MetricPoint struct {
	Series Series
	TS     int64
	V      float64
	Has    bool
	Hist   *Hist
	Delta  []float64 // per-bucket observations of this export interval
	Ex     []Exemplar
}

type Batch struct {
	Spans  []Span
	Logs   []LogRec
	Points []MetricPoint
}

// Point is one charted sample of a metric series.
type Point struct {
	TS int64
	V  float64
}
