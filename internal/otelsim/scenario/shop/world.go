// Package shop simulates "Nimbus Shop", an imagined e-commerce platform: a Go order service,
// Java/Python/Node.js services, PostgreSQL, Redis and Apache Pulsar, with periodic incidents.
package shop

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"oteloscope/internal/otelsim/otlp"
	"oteloscope/internal/otelsim/sim"
)

// Config controls the simulation.
type Config struct {
	Rate           float64       // user requests (traces) per second at average load
	Seed           uint64        // random seed
	MetricInterval time.Duration // metric export interval
	Incidents      bool          // inject periodic incidents
	IncidentEvery  time.Duration // average gap between incidents
	Logf           func(format string, args ...any)
}

type services struct {
	Storefront, Gateway, Auth, Catalog, Reco, Cart, Order, Inventory, Payment, Fraud *sim.Service
	Shipping, Notify, ETL, PSP, Pulsar, PG, Redis                                    *sim.Service
}

func (s *services) all() []*sim.Service {
	return []*sim.Service{s.Storefront, s.Gateway, s.Auth, s.Catalog, s.Reco, s.Cart, s.Order, s.Inventory, s.Payment, s.Fraud,
		s.Shipping, s.Notify, s.ETL, s.PSP, s.Pulsar, s.PG, s.Redis}
}

// World holds the simulated platform. It is not safe for concurrent use; Run drives it from one goroutine.
type World struct {
	cfg   Config
	rng   *rand.Rand
	em    *sim.Emitter
	meter *sim.Meter
	start time.Time
	now   time.Time
	S     services

	incidents map[string]time.Time
	backlog   map[string]float64
	msgs      map[string]float64
	stock     map[string]float64
	leak      float64
	dbBytes   float64
	orderSeq  int
}

// NewWorld builds the platform; start is the simulated process start time.
func NewWorld(cfg Config, sink otlp.Sink, start time.Time) *World {
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	w := &World{cfg: cfg, rng: sim.NewRand(cfg.Seed), start: start, now: start,
		incidents: map[string]time.Time{}, backlog: map[string]float64{}, msgs: map[string]float64{},
		stock: map[string]float64{"apparel": 41_000, "electronics": 12_500, "home": 27_800, "toys": 19_300}, dbBytes: 48e9, orderSeq: 100_000}
	mk := sim.NewService
	w.S = services{
		Storefront: mk("storefront-web", "4.12.0", "nodejs", "storefront.ssr", 3),
		Gateway:    mk("edge-gateway", "2.8.1", "go", "edge.http", 3),
		Auth:       mk("auth-service", "1.19.4", "java", "auth.spring", 2),
		Catalog:    mk("catalog-service", "3.4.0", "python", "catalog.fastapi", 3),
		Reco:       mk("recommendation-service", "0.9.7", "python", "reco.ranker", 2),
		Cart:       mk("cart-service", "2.2.3", "nodejs", "cart.express", 2),
		Order:      mk("order-service", "5.1.0", "go", "order.http", 3),
		Inventory:  mk("inventory-service", "1.31.2", "java", "inventory.spring", 2),
		Payment:    mk("payment-service", "2.7.5", "java", "payment.spring", 2),
		Fraud:      mk("fraud-detector", "1.4.0", "python", "fraud.scorer", 2),
		Shipping:   mk("shipping-service", "1.12.0", "go", "shipping.worker", 2),
		Notify:     mk("notification-service", "3.0.2", "nodejs", "notify.worker", 2),
		ETL:        mk("analytics-etl", "0.22.1", "python", "etl.pulsar", 1),
		PSP:        mk("psp-gateway", "2024.10", "infra", "psp.sim", 1),
		Pulsar:     mk("pulsar-broker", "3.3.2", "java", "pulsar.broker", 3),
		PG:         mk("postgresql", "16.4", "infra", "postgresql", 2, otlp.Str("db.system.name", "postgresql")),
		Redis:      mk("redis-cache", "7.4.1", "infra", "redis", 2, otlp.Str("db.system.name", "redis")),
	}
	w.meter = sim.NewMeter(start)
	w.em = &sim.Emitter{Sink: sink, Observe: w.observe}
	for _, k := range topics {
		for _, sub := range k.subs {
			w.backlog[k.name+"|"+sub] = float64(w.rng.IntN(40))
		}
	}
	return w
}

// Services lists the simulated services (for startup output).
func (w *World) Services() []*sim.Service { return w.S.all() }

// Incident names.
const (
	incPGLocks      = "postgres-lock-contention"
	incPSPOutage    = "psp-outage"
	incPulsarLag    = "pulsar-consumer-lag"
	incCacheMiss    = "cache-stampede"
	incGoroutineLek = "goroutine-leak"
)

var incidentNames = []string{incPGLocks, incPSPOutage, incPulsarLag, incCacheMiss, incGoroutineLek}

// Active reports whether an incident is ongoing at the world's current time.
func (w *World) Active(name string) bool { return w.now.Before(w.incidents[name]) }

// Trigger starts an incident for d.
func (w *World) Trigger(name string, d time.Duration) {
	w.incidents[name] = w.now.Add(d)
	w.cfg.Logf("incident started: %s (%s)", name, d.Round(time.Second))
	w.incidentLogs(name)
}

func (w *World) incidentLogs(name string) {
	pick := func(s *sim.Service) *sim.Instance { return s.Pick(w.rng) }
	switch name {
	case incPGLocks:
		w.em.LogNow(pick(w.S.PG), w.now, "WARN", "process 4127 still waiting for ShareLock on transaction 88213094 after 1000.112 ms", otlp.Str("db.namespace", "shop"))
		w.em.LogNow(pick(w.S.Order), w.now, "WARN", "db pool saturation: 48/50 connections in use", otlp.Int("pool.pending", 17))
	case incPSPOutage:
		w.em.LogNow(pick(w.S.Payment), w.now, "ERROR", "psp-gateway upstream returned 503; circuit breaker opening", otlp.Str("circuit.state", "open"))
	case incPulsarLag:
		w.em.LogNow(pick(w.S.Pulsar), w.now, "WARN", "bookie ledger write latency above threshold: 412ms (p99)", otlp.Str("managed.ledger", "shop/orders"))
	case incCacheMiss:
		w.em.LogNow(pick(w.S.Redis), w.now, "WARN", "evicted_keys rising: maxmemory policy allkeys-lru is dropping hot keys", otlp.Int("evicted", 183_204))
	case incGoroutineLek:
		w.em.LogNow(pick(w.S.Shipping), w.now, "WARN", "carrier webhook handler: goroutines not returning", otlp.Int("goroutines", 4096))
	}
}

// load is a slow, smooth traffic factor (period 10 minutes) around 1.
func (w *World) load() float64 {
	return 1 + 0.35*math.Sin(2*math.Pi*w.now.Sub(w.start).Seconds()/600)
}

// Rate is the current target number of traces per second.
func (w *World) Rate() float64 { return w.cfg.Rate * w.load() }

func ms(f float64) time.Duration { return time.Duration(f * float64(time.Millisecond)) }

func (w *World) userID() string {
	return fmt.Sprintf("u-%05d", int(math.Pow(w.rng.Float64(), 2.2)*48_000))
}
