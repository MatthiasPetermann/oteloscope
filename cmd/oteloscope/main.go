// Command oteloscope is a local OpenTelemetry receiver with a web UI: OTLP/HTTP in, SQLite storage,
// an oscilloscope-style GUI out.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"oteloscope/internal/appdirs"
	"oteloscope/internal/buildinfo"
	"oteloscope/internal/store"
	"oteloscope/internal/web"
)

const appName = "oteloscope"

// config is the run-time configuration. Defaults come from the environment, flags override them.
type config struct {
	listen string
	db     string
	retain int
	level  slog.Level
}

func main() {
	if err := run(); err != nil {
		slog.Error(appName+" failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, showVersion, err := parseConfig(os.Args[1:])
	if err != nil {
		return err
	}
	if showVersion {
		fmt.Println(appName, buildinfo.Version)
		return nil
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.level})))

	if err := os.MkdirAll(filepath.Dir(cfg.db), 0o700); err != nil {
		return fmt.Errorf("creating the data directory: %w", err)
	}
	st, err := store.Open(cfg.db, cfg.retain)
	if err != nil {
		return fmt.Errorf("opening the database: %w", err)
	}
	defer st.Close()

	srv := &http.Server{
		Addr:              cfg.listen,
		Handler:           web.New(st).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		slog.Info("shutting down")
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()

	slog.Info(appName+" started", "version", buildinfo.Version, "url", "http://"+cfg.listen, "db", cfg.db, "retain", cfg.retain)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// parseConfig reads flags (with environment variables as defaults).
func parseConfig(args []string) (cfg config, showVersion bool, err error) {
	defaultDB, err := defaultDBPath()
	if err != nil {
		return cfg, false, err
	}
	retain, _ := strconv.Atoi(os.Getenv("OTEL_RETAIN"))
	if retain <= 0 {
		retain = 100000
	}
	fs := flag.NewFlagSet(appName, flag.ContinueOnError)
	fs.StringVar(&cfg.listen, "listen", envOr("OTEL_LISTEN", "127.0.0.1:4318"), "address for the GUI and the OTLP/HTTP receiver (env OTEL_LISTEN)")
	fs.StringVar(&cfg.db, "db", envOr("OTEL_DB", defaultDB), "SQLite database file (env OTEL_DB)")
	fs.IntVar(&cfg.retain, "retain", retain, "maximum number of spans and of logs to keep (env OTEL_RETAIN)")
	level := fs.String("log-level", envOr("OTEL_LOG_LEVEL", "info"), "log level: debug, info, warn or error (env OTEL_LOG_LEVEL)")
	fs.BoolVar(&showVersion, "version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return cfg, false, err
	}
	if err := cfg.level.UnmarshalText([]byte(*level)); err != nil {
		return cfg, false, fmt.Errorf("invalid -log-level %q", *level)
	}
	return cfg, showVersion, nil
}

// defaultDBPath is oteloscope.db in the platform's per-user data directory (XDG on Linux).
func defaultDBPath() (string, error) {
	dir, err := appdirs.DataDir(appName)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, appName+".db"), nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
