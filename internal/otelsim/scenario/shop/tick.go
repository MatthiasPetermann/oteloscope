package shop

import (
	"context"
	"fmt"
	"math"
	"time"

	"oteloscope/internal/otelsim/otlp"
	"oteloscope/internal/otelsim/sim"
)

func (w *World) noise(scale float64) float64 { return w.rng.NormFloat64() * scale }

// Tick refreshes all gauges, drains Pulsar backlogs, emits background logs and exports the metrics.
func (w *World) Tick(now time.Time, dt time.Duration) {
	w.now = now
	secs := dt.Seconds()
	w.runtimeMetrics(now)
	w.postgresMetrics()
	w.pulsarMetrics(secs)
	w.redisMetrics()
	for _, c := range categories {
		w.stock[c] = math.Max(500, w.stock[c]+w.noise(30)-4)
		if w.stock[c] < 3000 {
			w.stock[c] += 20000
		}
		w.meter.Observe(w.S.Inventory.Instances[0], mStock, w.stock[c], otlp.Str("product.category", c))
	}
	w.backgroundLogs()
	w.meter.Collect(now, w.em.Sink)
}

func (w *World) runtimeMetrics(now time.Time) {
	el := now.Sub(w.start).Seconds()
	load := w.load()
	if w.Active(incGoroutineLek) {
		w.leak += 55
	} else if w.leak > 0 {
		w.leak = 0
		for _, in := range w.S.Shipping.Instances {
			w.em.LogNow(in, now, "INFO", "service started", otlp.Str("service.version", in.Service.Version), otlp.Str("listen", ":8080"))
		}
	}
	for _, s := range w.S.all() {
		for i, in := range s.Instances {
			ph := float64(i)*1.7 + float64(len(s.Name))
			saw := 0.5 + 0.5*math.Sin(ph+el/41)
			cpu := math.Max(0.01, 0.12*load*(0.7+0.6*float64(len(s.Name)%5)/4)+w.noise(0.01))
			rss := (180 + 60*float64(len(s.Name)%7)) * 1e6
			switch s.Language {
			case "go":
				g := 90 + 40*load + w.noise(4) + float64(i)*6
				if s == w.S.Shipping {
					g += w.leak
				}
				heap := (30 + 55*saw + 0.02*g) * 1e6
				w.meter.Observe(in, mGoroutines, g)
				w.meter.Observe(in, mGoHeap, heap)
				w.meter.Observe(in, mGoGCGoal, heap*1.9)
				pause := 0.00012 * (1 + 3*saw) * (1 + g/900)
				for k := 0; k < 3; k++ {
					w.meter.Observe(in, mGoGCPause, math.Abs(pause*(1+w.noise(0.3))))
				}
				rss += heap
			case "java":
				heapUsed := (380 + 260*saw) * 1e6
				w.meter.Observe(in, mJVMMem, heapUsed, otlp.Str("jvm.memory.type", "heap"), otlp.Str("jvm.memory.pool.name", "G1 Old Gen"))
				w.meter.Observe(in, mJVMMem, 96e6+w.noise(2e6), otlp.Str("jvm.memory.type", "non_heap"), otlp.Str("jvm.memory.pool.name", "Metaspace"))
				w.meter.Observe(in, mJVMThreads, 64+22*load+w.noise(2))
				w.meter.Observe(in, mJVMGC, math.Abs(0.012*(1+w.noise(0.4))), otlp.Str("jvm.gc.name", "G1 Young Generation"), otlp.Str("jvm.gc.action", "end of minor GC"))
				if sim.Chance(w.rng, 0.15) {
					w.meter.Observe(in, mJVMGC, 0.18+w.noise(0.03), otlp.Str("jvm.gc.name", "G1 Old Generation"), otlp.Str("jvm.gc.action", "end of major GC"))
				}
				rss += heapUsed
			case "python":
				w.meter.Observe(in, mPyGC, float64(8+w.rng.IntN(20)), otlp.Int("generation", 0))
				w.meter.Observe(in, mPyGC, float64(w.rng.IntN(3)), otlp.Int("generation", 1))
				w.meter.Observe(in, mPyCPU, cpu*0.8*5, otlp.Str("type", "user"))
				w.meter.Observe(in, mPyCPU, cpu*0.2*5, otlp.Str("type", "system"))
			case "nodejs":
				lag := 0.004 + 0.01*load*saw + math.Abs(w.noise(0.0015))
				if w.Active(incCacheMiss) {
					lag *= 2.5
				}
				w.meter.Observe(in, mNodeLoop, lag)
				w.meter.Observe(in, mNodeHeap, (45+40*saw)*1e6)
			}
			w.meter.Observe(in, mCPU, math.Min(cpu, 0.98))
			w.meter.Observe(in, mRSS, rss)
		}
	}
}

func (w *World) postgresMetrics() {
	load := w.load()
	locks := w.Active(incPGLocks)
	w.dbBytes += 2.5e6 + math.Abs(w.noise(8e5))
	for i, in := range w.S.PG.Instances {
		be := 34 + 28*load + w.noise(2)
		if locks && i == 0 {
			be += 70
		}
		w.meter.Observe(in, mPGBackends, be, otlp.Str("db.namespace", "shop"))
		w.meter.Observe(in, mPGMaxConn, 200)
		w.meter.Observe(in, mPGSize, w.dbBytes*(1-0.02*float64(i)), otlp.Str("db.namespace", "shop"))
		hit := 0.9962 + w.noise(0.0008)
		if w.Active(incCacheMiss) {
			hit = 0.93 + w.noise(0.01)
		}
		w.meter.Observe(in, mPGHit, math.Min(hit, 1), otlp.Str("db.namespace", "shop"))
		for mode, base := range map[string]float64{"AccessShareLock": 18, "RowExclusiveLock": 6, "ShareLock": 1} {
			v := base*load + w.noise(1)
			if locks && i == 0 && mode != "AccessShareLock" {
				v = v*9 + 12
			}
			w.meter.Observe(in, mPGLocks, math.Max(0, v), otlp.Str("mode", mode))
		}
	}
	lag := 1.5e5 + math.Abs(w.noise(6e4))
	if locks {
		lag *= 12
	}
	w.meter.Observe(w.S.PG.Instances[1], mPGLag, lag, otlp.Str("replica", "pg-replica-1"))
}

func (w *World) pulsarMetrics(secs float64) {
	slow := w.Active(incPulsarLag)
	for ti, tp := range topics {
		owner := w.S.Pulsar.Instances[ti%len(w.S.Pulsar.Instances)]
		w.meter.Observe(owner, mPulsarRateIn, w.msgs[tp.name]/secs, otlp.Str("messaging.destination.name", tp.name))
		w.meter.Observe(owner, mPulsarStore, 2.4e9+float64(w.orderSeq)*1800, otlp.Str("messaging.destination.name", tp.name))
		for _, sub := range tp.subs {
			k := tp.name + "|" + sub
			drain := w.msgs[tp.name] * 1.05
			if slow {
				drain = w.msgs[tp.name] * 0.15
			}
			w.backlog[k] = math.Max(0, w.backlog[k]-drain-w.noise(1)*0.2)
			w.meter.Observe(owner, mPulsarBacklog, w.backlog[k], otlp.Str("messaging.destination.name", tp.name), otlp.Str("pulsar.subscription", sub))
			w.meter.Observe(owner, mPulsarConsum, 2, otlp.Str("messaging.destination.name", tp.name), otlp.Str("pulsar.subscription", sub))
		}
		w.msgs[tp.name] = 0
	}
}

func (w *World) redisMetrics() {
	for i, in := range w.S.Redis.Instances {
		mem := 1.1e9 + 3e8*math.Sin(float64(w.orderSeq)/900+float64(i))
		if w.Active(incCacheMiss) {
			mem = 1.98e9
		}
		w.meter.Observe(in, mRedisMem, mem)
		w.meter.Observe(in, mRedisClient, 120+60*w.load()+w.noise(4))
		w.meter.Observe(in, mRedisKeys, 410_000+w.noise(900))
	}
}

var chatter = map[string][]string{
	"go":     {"config reloaded", "connection pool stats", "tls certificate still valid for 41 days"},
	"java":   {"HikariPool-1 - Pool stats (total=20, active=%d, idle=%d, waiting=0)", "Scheduled task completed in %d ms", "Cache cleanup removed %d entries"},
	"python": {"worker heartbeat ok", "model cache refreshed", "gunicorn worker booted"},
	"nodejs": {"event loop lag within bounds", "keep-alive sockets recycled", "config reloaded"},
	"infra":  {"checkpoint complete: wrote %d buffers", "background saving started by pid %d", "autovacuum launcher started"},
}

func (w *World) backgroundLogs() {
	if !sim.Chance(w.rng, 0.6) {
		return
	}
	all := w.S.all()
	s := all[w.rng.IntN(len(all))]
	in := s.Pick(w.rng)
	msgs := chatter[s.Language]
	m := msgs[w.rng.IntN(len(msgs))]
	if n := countVerbs(m); n > 0 {
		args := make([]any, n)
		for i := range args {
			args[i] = 1 + w.rng.IntN(900)
		}
		m = fmt.Sprintf(m, args...)
	}
	w.em.LogNow(in, w.now, sim.Pick(w.rng, []string{"INFO", "INFO", "INFO", "DEBUG"}), m)
}

func countVerbs(s string) int {
	n := 0
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '%' && s[i+1] == 'd' {
			n++
		}
	}
	return n
}

// Run drives the simulation in real time until ctx ends.
func Run(ctx context.Context, cfg Config, sink otlp.Sink) {
	start := time.Now()
	w := NewWorld(cfg, sink, start)
	for _, s := range w.S.all() {
		for _, in := range s.Instances {
			w.em.LogNow(in, start, "INFO", "service started", otlp.Str("service.version", s.Version), otlp.Str("pod", in.ID))
		}
	}
	gen := time.NewTicker(100 * time.Millisecond)
	met := time.NewTicker(cfg.MetricInterval)
	cron := time.NewTicker(7 * time.Second)
	defer gen.Stop()
	defer met.Stop()
	defer cron.Stop()
	nextInc := start.Add(cfg.IncidentEvery / 2)
	last := start
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-gen.C:
			w.now = now
			for n := sim.Poisson(w.rng, w.Rate()*now.Sub(last).Seconds()); n > 0; n-- {
				w.Trace(now)
			}
			last = now
			if cfg.Incidents && now.After(nextInc) {
				w.Trigger(sim.Pick(w.rng, incidentNames), time.Duration(60+w.rng.IntN(50))*time.Second)
				nextInc = now.Add(cfg.IncidentEvery/2 + time.Duration(w.rng.Int64N(int64(cfg.IncidentEvery))))
			}
		case now := <-met.C:
			w.Tick(now, cfg.MetricInterval)
		case now := <-cron.C:
			w.Cron(now)
		}
	}
}
