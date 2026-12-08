package sim

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"oteloscope/internal/otelsim/otlp"
)

// Kind selects how a Def aggregates observations.
type Kind int

const (
	Counter Kind = iota // monotonic sum: Observe adds
	UpDown              // non-monotonic sum: Observe adds (may be negative)
	Gauge               // Observe sets the last value
	Hist                // explicit-bucket histogram
	ExpHist             // exponential histogram (scale 3)
	Summary             // count, sum and quantiles of the last interval
)

// Def describes a metric instrument.
type Def struct {
	Name, Unit, Desc, Scope string
	Kind                    Kind
	Delta                   bool // delta temporality (sums and histograms)
	Int                     bool // integer data points
	Bounds                  []float64
}

type series struct {
	in      *Instance
	def     *Def
	attrs   otlp.Attrs
	v       float64
	count   float64
	sum     float64
	min     float64
	max     float64
	buckets []float64
	exp     map[int]float64
	zero    float64
	samples []float64
	ex      []exemplar
	touched bool
}

// Meter aggregates observations per replica and exports them on Collect.
type Meter struct {
	mu     sync.Mutex
	series map[string]*series
	start  time.Time
	last   time.Time
}

func NewMeter(now time.Time) *Meter {
	return &Meter{series: map[string]*series{}, start: now, last: now}
}

func attrKey(kv otlp.Attrs) string {
	var b strings.Builder
	for _, a := range kv {
		b.WriteString(a.Key)
		b.WriteByte('=')
		switch {
		case a.Value.String != nil:
			b.WriteString(*a.Value.String)
		case a.Value.Int != nil:
			b.WriteString(*a.Value.Int)
		case a.Value.Bool != nil:
			b.WriteString(strconv.FormatBool(*a.Value.Bool))
		}
		b.WriteByte(';')
	}
	return b.String()
}

type exemplar struct {
	v             float64
	trace, spanID string
}

// maxExemplars is the size of the per-interval reservoir; it keeps the slowest observations.
const maxExemplars = 3

// Observe records v on the series (def, in, attrs).
func (m *Meter) Observe(in *Instance, d *Def, v float64, attrs ...otlp.KeyValue) {
	m.ObserveTraced(in, d, v, "", "", attrs...)
}

// ObserveTraced records v and, for histograms, offers the span as an exemplar.
func (m *Meter) ObserveTraced(in *Instance, d *Def, v float64, traceID, spanID string, attrs ...otlp.KeyValue) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := in.ID + "|" + d.Name + "|" + attrKey(attrs)
	s := m.series[k]
	if s == nil {
		s = &series{in: in, def: d, attrs: attrs, min: math.Inf(1), max: math.Inf(-1)}
		if d.Kind == Hist {
			s.buckets = make([]float64, len(d.Bounds)+1)
		}
		if d.Kind == ExpHist {
			s.exp = map[int]float64{}
		}
		m.series[k] = s
	}
	s.touched = true
	if traceID != "" && d.Kind == Hist {
		e := exemplar{v, traceID, spanID}
		if len(s.ex) < maxExemplars {
			s.ex = append(s.ex, e)
		} else {
			lo := 0
			for i := range s.ex {
				if s.ex[i].v < s.ex[lo].v {
					lo = i
				}
			}
			if s.ex[lo].v < v {
				s.ex[lo] = e
			}
		}
	}
	switch d.Kind {
	case Counter, UpDown:
		s.v += v
	case Gauge:
		s.v = v
	default:
		s.count++
		s.sum += v
		s.min, s.max = math.Min(s.min, v), math.Max(s.max, v)
		switch d.Kind {
		case Hist:
			s.buckets[sortSearch(d.Bounds, v)]++
		case ExpHist:
			if v <= 0 {
				s.zero++
			} else {
				s.exp[int(math.Ceil(math.Log2(v)*8))-1]++
			}
		case Summary:
			if len(s.samples) < 2000 {
				s.samples = append(s.samples, v)
			}
		}
	}
}

func sortSearch(bounds []float64, v float64) int {
	i, _ := slices.BinarySearch(bounds, v)
	return i
}

func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[min(len(sorted)-1, int(q*float64(len(sorted))))]
}

func fptr(f float64) *float64 { return &f }

// Collect exports all series to sink and resets delta state.
func (m *Meter) Collect(now time.Time, sink otlp.Sink) {
	m.mu.Lock()
	type gk struct {
		in    *Instance
		scope string
	}
	out := map[gk]map[string]*otlp.Metric{}
	for _, s := range m.series {
		d := s.def
		if d.Delta && !s.touched && d.Kind != Gauge {
			continue
		}
		g := gk{s.in, d.Scope}
		if out[g] == nil {
			out[g] = map[string]*otlp.Metric{}
		}
		mt := out[g][d.Name]
		if mt == nil {
			mt = &otlp.Metric{Name: d.Name, Description: d.Desc, Unit: d.Unit}
			out[g][d.Name] = mt
		}
		start, temp := otlp.Nanos(m.start), otlp.Cumulative
		if d.Delta {
			start, temp = otlp.Nanos(m.last), otlp.Delta
		}
		ts := otlp.Nanos(now)
		num := func(v float64) otlp.NumberPoint {
			p := otlp.NumberPoint{Attributes: s.attrs, Time: ts}
			if d.Int {
				x := strconv.FormatInt(int64(math.Round(v)), 10)
				p.AsInt = &x
			} else {
				p.AsDouble = &v
			}
			return p
		}
		switch d.Kind {
		case Gauge:
			if mt.Gauge == nil {
				mt.Gauge = &otlp.Gauge{}
			}
			mt.Gauge.DataPoints = append(mt.Gauge.DataPoints, num(s.v))
		case Counter, UpDown:
			if mt.Sum == nil {
				mt.Sum = &otlp.Sum{Temporality: temp, Monotonic: d.Kind == Counter}
			}
			p := num(s.v)
			p.Start = start
			mt.Sum.DataPoints = append(mt.Sum.DataPoints, p)
			if d.Delta {
				s.v = 0
			}
		case Hist:
			if mt.Histogram == nil {
				mt.Histogram = &otlp.Histogram{Temporality: temp}
			}
			p := otlp.HistPoint{Attributes: s.attrs, Start: start, Time: ts, Count: strconv.FormatInt(int64(s.count), 10), Sum: s.sum,
				Bounds: d.Bounds, Min: fptr(s.min), Max: fptr(s.max)}
			for _, c := range s.buckets {
				p.Buckets = append(p.Buckets, strconv.FormatInt(int64(c), 10))
			}
			for _, e := range s.ex {
				p.Exemplars = append(p.Exemplars, otlp.Exemplar{Time: ts, AsDouble: e.v, TraceID: e.trace, SpanID: e.spanID})
			}
			s.ex = s.ex[:0]
			mt.Histogram.DataPoints = append(mt.Histogram.DataPoints, p)
		case ExpHist:
			if mt.ExpHist == nil {
				mt.ExpHist = &otlp.ExpHist{Temporality: temp}
			}
			p := otlp.ExpPoint{Attributes: s.attrs, Start: start, Time: ts, Count: strconv.FormatInt(int64(s.count), 10), Sum: s.sum, Scale: 3,
				ZeroCount: strconv.FormatInt(int64(s.zero), 10), Min: fptr(s.min), Max: fptr(s.max)}
			if len(s.exp) > 0 {
				lo, hi := math.MaxInt, math.MinInt
				for i := range s.exp {
					lo, hi = min(lo, i), max(hi, i)
				}
				p.Positive.Offset = lo
				for i := lo; i <= hi; i++ {
					p.Positive.Counts = append(p.Positive.Counts, strconv.FormatInt(int64(s.exp[i]), 10))
				}
			}
			mt.ExpHist.DataPoints = append(mt.ExpHist.DataPoints, p)
		case Summary:
			if mt.Summary == nil {
				mt.Summary = &otlp.Summary{}
			}
			sm := slices.Clone(s.samples)
			slices.Sort(sm)
			mt.Summary.DataPoints = append(mt.Summary.DataPoints, otlp.SummaryPoint{Attributes: s.attrs, Start: otlp.Nanos(m.start), Time: ts,
				Count: strconv.FormatInt(int64(s.count), 10), Sum: s.sum,
				Quantiles: qs(sm)})
			s.samples = s.samples[:0]
		}
		if d.Delta {
			switch d.Kind {
			case Hist:
				clear(s.buckets)
				s.count, s.sum, s.min, s.max = 0, 0, math.Inf(1), math.Inf(-1)
			case ExpHist:
				clear(s.exp)
				s.count, s.sum, s.zero, s.min, s.max = 0, 0, 0, math.Inf(1), math.Inf(-1)
			}
		}
		s.touched = false
	}
	m.last = now
	m.mu.Unlock()
	for g, ms := range out {
		list := make([]otlp.Metric, 0, len(ms))
		for _, mt := range ms {
			list = append(list, *mt)
		}
		sink.Metrics(g.in.Res, otlp.Scope{Name: g.scope, Version: g.in.Service.Version}, list)
	}
}

func qs(sorted []float64) []otlp.Quantile {
	out := make([]otlp.Quantile, 0, 5)
	for _, q := range []float64{0, .5, .9, .99, 1} {
		out = append(out, otlp.Quantile{Quantile: q, Value: quantile(sorted, q)})
	}
	return out
}
