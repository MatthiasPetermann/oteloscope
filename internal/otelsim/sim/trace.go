package sim

import (
	"fmt"
	"math/rand/v2"
	"time"

	"oteloscope/internal/otelsim/otlp"
)

// Trace builds a distributed trace in virtual time. Offsets are relative to the trace origin;
// Emit anchors the finished trace so that it ends at the wall-clock moment of emission.
type Trace struct {
	ID    string
	rng   *rand.Rand
	spans []*Span
}

type logRec struct {
	at    time.Duration
	sev   string
	body  string
	attrs otlp.Attrs
}

type event struct {
	at    time.Duration
	name  string
	attrs otlp.Attrs
}

// Span is a span under construction. Its cursor advances with Work and with sequential children.
type Span struct {
	tr         *Trace
	parent     *Span
	In         *Instance
	Name       string
	Kind       int
	ID         string
	start, cur time.Duration
	end        time.Duration
	ended      bool
	attrs      otlp.Attrs
	events     []event
	links      []*Span
	logs       []logRec
	status     int
	msg        string
}

func NewTrace(r *rand.Rand) *Trace { return &Trace{ID: hexID(r, 16), rng: r} }

func hexID(r *rand.Rand, n int) string {
	if n == 16 {
		return fmt.Sprintf("%016x%016x", r.Uint64()|1, r.Uint64())
	}
	return fmt.Sprintf("%016x", r.Uint64()|1)
}

func (t *Trace) newSpan(parent *Span, in *Instance, name string, kind int, start time.Duration) *Span {
	s := &Span{tr: t, parent: parent, In: in, Name: name, Kind: kind, ID: hexID(t.rng, 8), start: start, cur: start}
	t.spans = append(t.spans, s)
	return s
}

// Root starts the first span at offset 0.
func (t *Trace) Root(in *Instance, name string, kind int) *Span {
	return t.newSpan(nil, in, name, kind, 0)
}

func (s *Span) hop(to *Instance) time.Duration {
	if s.In.Service == to.Service {
		return 0
	}
	return Dur(s.tr.rng, 350*time.Microsecond, 0.5)
}

// Child starts a span at the parent's cursor (plus network latency across services).
func (s *Span) Child(in *Instance, name string, kind int) *Span {
	return s.tr.newSpan(s, in, name, kind, s.cur+s.hop(in))
}

// ChildAt starts a child at an absolute trace offset (asynchronous continuations).
func (s *Span) ChildAt(in *Instance, name string, kind int, at time.Duration) *Span {
	return s.tr.newSpan(s, in, name, kind, at)
}

// Work advances the cursor.
func (s *Span) Work(d time.Duration) *Span {
	if d > 0 {
		s.cur += d
	}
	return s
}

// Cursor is the current offset of the span.
func (s *Span) Cursor() time.Duration { return s.cur }

// Set adds attributes.
func (s *Span) Set(kv ...otlp.KeyValue) *Span { s.attrs = append(s.attrs, kv...); return s }

// Link references another span.
func (s *Span) Link(o *Span) *Span { s.links = append(s.links, o); return s }

// End finishes the span at its cursor and moves the parent's cursor behind it.
func (s *Span) End() *Span {
	s.Detach()
	if s.parent != nil {
		s.parent.cur = max(s.parent.cur, s.end+s.parent.hop(s.In))
	}
	return s
}

// Detach finishes the span without moving the parent (parallel or asynchronous work).
func (s *Span) Detach() *Span {
	if !s.ended {
		s.end, s.ended = max(s.cur, s.start+time.Microsecond), true
	}
	return s
}

// Join moves the cursor behind all given (detached) spans.
func (s *Span) Join(others ...*Span) *Span {
	for _, o := range others {
		o.Detach()
		s.cur = max(s.cur, o.end)
	}
	return s
}

// Fail marks the span as failed and records an exception event.
func (s *Span) Fail(errType, msg string) *Span {
	s.status, s.msg = otlp.StatusError, msg
	s.attrs = append(s.attrs, otlp.Str("error.type", errType))
	s.events = append(s.events, event{s.cur, "exception", otlp.Attrs{
		otlp.Str("exception.type", errType), otlp.Str("exception.message", msg),
		otlp.Str("exception.stacktrace", "goroutine 1 [running]:\n"+s.Name+"()\n\t/app/"+s.In.Service.Name+"/handler.go:142 +0x1d4"),
	}})
	return s
}

// Failed reports whether the span carries an error.
func (s *Span) Failed() bool { return s.status == otlp.StatusError }

// Duration is the span's length (valid after End/Detach).
// TraceID is the id of the trace the span belongs to.
func (s *Span) TraceID() string { return s.tr.ID }

func (s *Span) Duration() time.Duration { return s.end - s.start }

// Attr returns a string attribute (numbers are formatted), or "".
func (s *Span) Attr(key string) string {
	for _, kv := range s.attrs {
		if kv.Key != key {
			continue
		}
		switch {
		case kv.Value.String != nil:
			return *kv.Value.String
		case kv.Value.Int != nil:
			return *kv.Value.Int
		}
	}
	return ""
}

// Event adds a span event at the cursor.
func (s *Span) Event(name string, kv ...otlp.KeyValue) *Span {
	s.events = append(s.events, event{s.cur, name, kv})
	return s
}

// Log attaches a log record (correlated by trace and span id) at the cursor.
func (s *Span) Log(sev, body string, kv ...otlp.KeyValue) *Span {
	s.logs = append(s.logs, logRec{s.cur, sev, body, kv})
	return s
}

// Emitter turns finished traces into OTLP records.
type Emitter struct {
	Sink otlp.Sink
	// Observe is called for each finished span, e.g. to derive RED metrics.
	Observe func(*Span)
}

var sevNum = map[string]int{"TRACE": 1, "DEBUG": 5, "INFO": 9, "WARN": 13, "ERROR": 17, "FATAL": 21}

func logRecord(at time.Time, sev, body string, kv otlp.Attrs, traceID, spanID string) otlp.LogRecord {
	return otlp.LogRecord{Time: otlp.Nanos(at), Observed: otlp.Nanos(at), SeverityNumber: sevNum[sev], SeverityText: sev,
		Body: otlp.Body(body), Attributes: kv, TraceID: traceID, SpanID: spanID}
}

// Emit sends the trace; it ends at now.
func (e *Emitter) Emit(t *Trace, now time.Time) {
	var extent time.Duration
	for _, s := range t.spans {
		s.Detach()
		extent = max(extent, s.end)
	}
	base := now.Add(-extent)
	at := func(d time.Duration) string { return otlp.Nanos(base.Add(d)) }
	type key struct {
		in    *Instance
		scope string
	}
	spans := map[key][]otlp.Span{}
	logs := map[key][]otlp.LogRecord{}
	for _, s := range t.spans {
		sp := otlp.Span{TraceID: t.ID, SpanID: s.ID, Name: s.Name, Kind: s.Kind, Start: at(s.start), End: at(s.end),
			Attributes: s.attrs, Status: otlp.Status{Code: s.status, Message: s.msg}}
		if s.parent != nil {
			sp.ParentSpanID = s.parent.ID
		}
		for _, ev := range s.events {
			sp.Events = append(sp.Events, otlp.Event{TimeUnixNano: at(min(max(ev.at, s.start), s.end)), Name: ev.name, Attributes: ev.attrs})
		}
		for _, l := range s.links {
			sp.Links = append(sp.Links, otlp.Link{TraceID: t.ID, SpanID: l.ID})
		}
		k := key{s.In, s.In.Service.Scope}
		spans[k] = append(spans[k], sp)
		for _, l := range s.logs {
			lt := base.Add(min(max(l.at, s.start), s.end))
			logs[k] = append(logs[k], logRecord(lt, l.sev, l.body, l.attrs, t.ID, s.ID))
		}
		if e.Observe != nil {
			e.Observe(s)
		}
	}
	for k, v := range spans {
		e.Sink.Spans(k.in.Res, otlp.Scope{Name: k.scope, Version: k.in.Service.Version}, v)
	}
	for k, v := range logs {
		e.Sink.Logs(k.in.Res, otlp.Scope{Name: k.scope, Version: k.in.Service.Version}, v)
	}
}

// LogNow sends a log record that is not tied to a trace.
func (e *Emitter) LogNow(in *Instance, now time.Time, sev, body string, kv ...otlp.KeyValue) {
	e.Sink.Logs(in.Res, otlp.Scope{Name: in.Service.Scope, Version: in.Service.Version}, []otlp.LogRecord{logRecord(now, sev, body, kv, "", "")})
}
