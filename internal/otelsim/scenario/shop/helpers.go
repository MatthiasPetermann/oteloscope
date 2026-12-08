package shop

import (
	"fmt"
	"strconv"
	"time"

	"oteloscope/internal/otelsim/otlp"
	"oteloscope/internal/otelsim/sim"
)

// hop is one HTTP call: a CLIENT span in the caller and a SERVER span in the callee.
type hop struct {
	w              *World
	client, server *sim.Span
	code           int
}

func (w *World) rpc(p *sim.Span, callee *sim.Service, method, route string) *hop {
	host := callee.Name + ".shop.svc"
	name := method + " " + route
	c := p.Child(p.In, name, otlp.KindClient).Set(
		otlp.Str("http.request.method", method), otlp.Str("url.full", "http://"+host+route),
		otlp.Str("server.address", host), otlp.Int("server.port", 8080), otlp.Str("peer.service", callee.Name))
	s := c.Child(callee.Pick(w.rng), name, otlp.KindServer).Set(
		otlp.Str("http.request.method", method), otlp.Str("http.route", route), otlp.Str("url.path", route),
		otlp.Str("url.scheme", "http"), otlp.Str("network.protocol.version", "1.1"))
	return &hop{w, c, s, 200}
}

// external is an outbound call to a third party that has no instrumented server side.
func (w *World) external(p *sim.Span, peer, host, method, route string, d time.Duration, code int) *sim.Span {
	c := p.Child(p.In, method+" "+route, otlp.KindClient).Set(
		otlp.Str("http.request.method", method), otlp.Str("url.full", "https://"+host+route),
		otlp.Str("server.address", host), otlp.Int("server.port", 443), otlp.Str("peer.service", peer),
		otlp.Int("http.response.status_code", int64(code)))
	c.Work(d)
	if code >= 400 {
		c.Fail(strconv.Itoa(code), "HTTP "+strconv.Itoa(code))
	}
	return c.End()
}

func (h *hop) finish(detached bool) {
	w, code := h.w, strconv.Itoa(h.code)
	h.server.Set(otlp.Int("http.response.status_code", int64(h.code)))
	h.client.Set(otlp.Int("http.response.status_code", int64(h.code)))
	if h.code >= 500 {
		h.server.Fail(code, "HTTP "+code)
	}
	if h.code >= 400 {
		h.client.Fail(code, "HTTP "+code)
	}
	if w.rng.Float64() < 0.3 || h.code >= 400 || h.server.Cursor() > ms(400) {
		sev := "INFO"
		switch {
		case h.code >= 500:
			sev = "ERROR"
		case h.code >= 400:
			sev = "WARN"
		}
		h.server.Log(sev, fmt.Sprintf("%s %s %d", h.server.Attr("http.request.method"), h.server.Attr("http.route"), h.code),
			otlp.Int("http.response.status_code", int64(h.code)))
	}
	h.server.Detach()
	h.client.Join(h.server).Work(sim.Dur(w.rng, 200*time.Microsecond, 0.4))
	if detached {
		h.client.Detach()
	} else {
		h.client.End()
	}
}

func (h *hop) done()   { h.finish(false) }
func (h *hop) detach() { h.finish(true) }

// sql runs a statement from p against PostgreSQL. It returns the CLIENT span; check Failed().
func (w *World) sql(p *sim.Span, op, table, stmt string, base time.Duration) *sim.Span {
	read := op == "SELECT"
	pg := w.S.PG.Instances[0]
	role, host := "primary", "pg-primary.shop.svc"
	if read && sim.Chance(w.rng, 0.7) {
		pg, role, host = w.S.PG.Instances[1], "replica", "pg-replica.shop.svc"
	}
	heavy := !read && (table == "orders" || table == "order_items" || table == "inventory" || table == "payments" || op == "COMMIT")
	locks := w.Active(incPGLocks) && heavy
	factor := 1.0
	if locks {
		factor = 6 + 10*w.rng.Float64()
	}
	if w.Active(incCacheMiss) {
		factor *= 1.7
	}
	name := op + " shop." + table
	if table == "" {
		name = op
	}
	c := p.Child(p.In, name, otlp.KindClient).Set(
		otlp.Str("db.system.name", "postgresql"), otlp.Str("db.namespace", "shop"), otlp.Str("db.operation.name", op),
		otlp.Str("db.query.text", stmt), otlp.Str("server.address", host), otlp.Int("server.port", 5432))
	if table != "" {
		c.Set(otlp.Str("db.collection.name", table))
	}
	if locks && sim.Chance(w.rng, 0.04) {
		c.Work(ms(2500))
		c.Event("db.client.connection.wait", otlp.Str("pool.name", "pgx"), otlp.Int("pool.max", 50))
		c.Fail("PoolTimeoutError", "timeout waiting for a connection from the pool")
		c.Log("ERROR", "acquire connection: context deadline exceeded (pool 50/50)")
		w.meter.Observe(p.In, mDBClient, 2.5, otlp.Str("db.operation.name", op))
		return c.End()
	}
	dur := time.Duration(float64(sim.Dur(w.rng, base, 0.45)) * factor)
	s := c.Child(pg, "postgres "+name, otlp.KindServer).Set(
		otlp.Str("db.system.name", "postgresql"), otlp.Str("db.postgresql.role", role),
		otlp.Str("db.postgresql.plan", sim.Pick(w.rng, []string{"Index Scan", "Index Only Scan", "Bitmap Heap Scan", "Seq Scan"})),
		otlp.Int("db.postgresql.rows", int64(1+w.rng.IntN(40))))
	s.Work(dur)
	hit := 0.995
	if w.Active(incCacheMiss) {
		hit = 0.93
	}
	blocks := float64(1 + w.rng.IntN(12))
	w.meter.Observe(pg, mPGBlocks, blocks*(1-hit)*20+1, otlp.Str("source", "disk"))
	w.meter.Observe(pg, mPGBlocks, blocks*hit*20, otlp.Str("source", "buffer"))
	switch {
	case locks && w.rng.Float64() < 0.12:
		w.meter.Observe(pg, mPGDead, 1)
		w.meter.Observe(pg, mPGRollback, 1)
		s.Fail("deadlock_detected", "ERROR: deadlock detected")
		s.Log("ERROR", "process 4121 detected deadlock while waiting for ShareLock on transaction 88213094; blocked by process 4140", otlp.Str("sqlstate", "40P01"))
		c.Fail("40P01", "deadlock detected")
	default:
		w.meter.Observe(pg, mPGCommits, 1)
		if dur > 500*time.Millisecond {
			s.Log("WARN", fmt.Sprintf("duration: %.3f ms  statement: %s", float64(dur)/1e6, stmt), otlp.Str("db.namespace", "shop"))
		}
	}
	s.End()
	return c.End()
}

// cache does a Redis lookup and reports whether it hit.
func (w *World) cache(p *sim.Span, op, key string) bool {
	rd := w.S.Redis.Pick(w.rng)
	phit := 0.92
	slow := 1.0
	if w.Active(incCacheMiss) {
		phit, slow = 0.3, 3
	}
	hit := op != "GET" && op != "HGETALL" || sim.Chance(w.rng, phit)
	c := p.Child(p.In, "redis "+op, otlp.KindClient).Set(
		otlp.Str("db.system.name", "redis"), otlp.Str("db.operation.name", op), otlp.Str("db.query.text", op+" "+key),
		otlp.Str("server.address", "redis.shop.svc"), otlp.Int("server.port", 6379), otlp.Bool("cache.hit", hit))
	s := c.Child(rd, "redis "+op, otlp.KindServer).Set(otlp.Str("db.system.name", "redis"))
	s.Work(time.Duration(float64(sim.Dur(w.rng, 350*time.Microsecond, 0.5)) * slow))
	s.End()
	c.End()
	if op == "GET" || op == "HGETALL" {
		if hit {
			w.meter.Observe(rd, mRedisHits, 1)
		} else {
			w.meter.Observe(rd, mRedisMisses, 1)
		}
	}
	return hit
}

type topic struct {
	name string
	subs []string
}

var topics = []topic{
	{"persistent://shop/orders/order-created", []string{"shipping", "analytics", "notify-confirmation", "inventory-commit"}},
	{"persistent://shop/orders/shipment-created", []string{"notify-shipped"}},
}

func topicSubs(name string) []string {
	for _, t := range topics {
		if t.name == name {
			return t.subs
		}
	}
	return nil
}

type msg struct {
	topic        string
	prod, broker *sim.Span
}

// publish sends a message to Pulsar from p. The producer span ends when the broker acks.
func (w *World) publish(p *sim.Span, topicName string) *msg {
	pr := p.Child(p.In, topicName+" publish", otlp.KindProducer).Set(
		otlp.Str("messaging.system", "pulsar"), otlp.Str("messaging.destination.name", topicName),
		otlp.Str("messaging.operation.type", "publish"),
		otlp.Str("messaging.message.id", fmt.Sprintf("%d:%d:-1", 1200+w.rng.IntN(40), w.rng.IntN(90000))))
	br := pr.Child(w.S.Pulsar.Pick(w.rng), "pulsar.broker.publish", otlp.KindServer).Set(
		otlp.Str("messaging.system", "pulsar"), otlp.Str("messaging.destination.name", topicName))
	br.Work(sim.Dur(w.rng, ms(1.2), 0.4))
	bk := br.Child(br.In, "bookkeeper.addEntry", otlp.KindInternal).Set(otlp.Int("ledger.ensemble", 3), otlp.Int("ledger.write_quorum", 2))
	lat := sim.Dur(w.rng, ms(3.5), 0.4)
	if w.Active(incPulsarLag) {
		lat *= 12
		bk.Log("WARN", fmt.Sprintf("slow bookie write: %d ms", lat.Milliseconds()), otlp.Str("bookie", "bookie-2.pulsar.svc:3181"))
	}
	bk.Work(lat)
	w.meter.Observe(br.In, mBookie, lat.Seconds())
	bk.End()
	br.Work(sim.Dur(w.rng, 400*time.Microsecond, 0.3))
	br.End()
	pr.End()
	w.meter.Observe(br.In, mPulsarIn, 1, otlp.Str("messaging.destination.name", topicName))
	w.msgs[topicName]++
	for _, sub := range topicSubs(topicName) {
		w.backlog[topicName+"|"+sub]++
	}
	return &msg{topicName, pr, br}
}

// deliver hands the message to a consumer service. Finish the returned span with Detach.
func (w *World) deliver(m *msg, sub string, to *sim.Service) *sim.Span {
	lag := sim.Dur(w.rng, ms(14), 0.6)
	if w.Active(incPulsarLag) {
		lag = min(sim.Dur(w.rng, 2500*time.Millisecond, 0.5), 7*time.Second)
	}
	dp := m.broker.ChildAt(m.broker.In, "pulsar.dispatch "+sub, otlp.KindInternal, m.broker.Cursor()+lag).Set(otlp.Str("pulsar.subscription", sub))
	dp.Work(sim.Dur(w.rng, 300*time.Microsecond, 0.3))
	c := dp.Child(to.Pick(w.rng), m.topic+" process", otlp.KindConsumer).Set(
		otlp.Str("messaging.system", "pulsar"), otlp.Str("messaging.destination.name", m.topic),
		otlp.Str("messaging.operation.type", "process"), otlp.Str("messaging.destination.subscription.name", sub))
	c.Link(m.prod)
	dp.Detach()
	w.meter.Observe(m.broker.In, mPulsarOut, 1, otlp.Str("messaging.destination.name", m.topic), otlp.Str("pulsar.subscription", sub))
	return c
}

// observe derives RED metrics from finished spans so metrics and traces agree.
func (w *World) observe(s *sim.Span) {
	sec := s.Duration().Seconds()
	switch {
	case s.Kind == otlp.KindServer && s.Attr("http.request.method") != "":
		w.meter.ObserveTraced(s.In, mHTTPServer, sec, s.TraceID(), s.ID, otlp.Str("http.request.method", s.Attr("http.request.method")),
			otlp.Str("http.route", s.Attr("http.route")), otlp.Str("http.response.status_code", s.Attr("http.response.status_code")))
	case s.Kind == otlp.KindClient && s.Attr("http.request.method") != "":
		w.meter.ObserveTraced(s.In, mHTTPClient, sec, s.TraceID(), s.ID, otlp.Str("http.request.method", s.Attr("http.request.method")),
			otlp.Str("server.address", s.Attr("server.address")), otlp.Str("http.response.status_code", s.Attr("http.response.status_code")))
	case s.Kind == otlp.KindClient && s.Attr("db.system.name") != "":
		w.meter.ObserveTraced(s.In, mDBClient, sec, s.TraceID(), s.ID, otlp.Str("db.system.name", s.Attr("db.system.name")),
			otlp.Str("db.operation.name", s.Attr("db.operation.name")), otlp.Str("db.collection.name", s.Attr("db.collection.name")))
	case s.Kind == otlp.KindProducer:
		w.meter.ObserveTraced(s.In, mMsgPublish, sec, s.TraceID(), s.ID, otlp.Str("messaging.system", "pulsar"), otlp.Str("messaging.destination.name", s.Attr("messaging.destination.name")))
	case s.Kind == otlp.KindConsumer:
		w.meter.ObserveTraced(s.In, mMsgProcess, sec, s.TraceID(), s.ID, otlp.Str("messaging.system", "pulsar"), otlp.Str("messaging.destination.name", s.Attr("messaging.destination.name")),
			otlp.Str("messaging.destination.subscription.name", s.Attr("messaging.destination.subscription.name")))
	}
}
