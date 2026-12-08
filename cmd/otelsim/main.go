// Command otelsim simulates a complex microservice platform and exports all of its
// OpenTelemetry signals (traces, metrics, logs) via OTLP/HTTP JSON, e.g. to oteloscope.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"oteloscope/internal/otelsim/otlp"
	"oteloscope/internal/otelsim/scenario/shop"
)

var version = "dev"

func main() {
	var (
		endpoint  = flag.String("endpoint", "http://127.0.0.1:4318", "OTLP/HTTP base URL")
		rate      = flag.Float64("rate", 15, "average user requests (traces) per second")
		duration  = flag.Duration("duration", 0, "stop after this long (0 = run until interrupted)")
		seed      = flag.Uint64("seed", uint64(time.Now().UnixNano()), "random seed (fixed value = reproducible shapes)")
		interval  = flag.Duration("metric-interval", 5*time.Second, "metric export interval")
		flush     = flag.Duration("flush", time.Second, "batch flush interval")
		incidents = flag.Bool("incidents", true, "inject periodic incidents (DB locks, PSP outage, Pulsar lag, ...)")
		every     = flag.Duration("incident-every", 3*time.Minute, "average gap between incidents")
		showVer   = flag.Bool("version", false, "print version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: otelsim [flags]\n\nSimulates \"Nimbus Shop\" (Go, Java, Python, Node.js services, PostgreSQL, Redis, Apache Pulsar)\nand exports traces, metrics and logs via OTLP/HTTP JSON.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVer {
		fmt.Println("otelsim", version)
		return
	}
	if *rate <= 0 || *interval <= 0 || *flush <= 0 || *every <= 0 {
		slog.Error("rate, metric-interval, flush and incident-every must be positive")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}

	exp := otlp.NewExporter(*endpoint)
	done := make(chan struct{})
	go func() { exp.Run(ctx, *flush); close(done) }()

	cfg := shop.Config{Rate: *rate, Seed: *seed, MetricInterval: *interval, Incidents: *incidents, IncidentEvery: *every, Logf: func(format string, args ...any) { slog.Info(fmt.Sprintf(format, args...)) }}
	w := shop.NewWorld(cfg, exp, time.Now())
	var names []string
	for _, s := range w.Services() {
		names = append(names, fmt.Sprintf("%s×%d", s.Name, len(s.Instances)))
	}
	slog.Info("otelsim started", "version", version, "endpoint", *endpoint, "rate", *rate, "seed", *seed, "incidents", *incidents)
	slog.Info("simulating services", "services", strings.Join(names, " "))

	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s := exp.Stats()
				attrs := []any{"spans", s.Sent["traces"], "logs", s.Sent["logs"], "metrics", s.Sent["metrics"],
					"failed", fmt.Sprintf("%d/%d/%d", s.Failed["traces"], s.Failed["logs"], s.Failed["metrics"]),
					"dropped", fmt.Sprintf("%d/%d/%d", s.Dropped["traces"], s.Dropped["logs"], s.Dropped["metrics"])}
				if e := exp.LastError(); e != "" {
					attrs = append(attrs, "last_error", e)
				}
				slog.Info("progress", attrs...)
			}
		}
	}()

	shop.Run(ctx, cfg, exp)
	<-done
	s := exp.Stats()
	slog.Info("stopped", "spans", s.Sent["traces"], "logs", s.Sent["logs"], "metrics", s.Sent["metrics"],
		"failed", fmt.Sprintf("%d/%d/%d", s.Failed["traces"], s.Failed["logs"], s.Failed["metrics"]))
}
