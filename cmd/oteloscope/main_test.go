package main

import (
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseConfigDefaults(t *testing.T) {
	t.Setenv("OTEL_LISTEN", "")
	t.Setenv("OTEL_DB", "")
	t.Setenv("OTEL_RETAIN", "")
	t.Setenv("OTEL_LOG_LEVEL", "")
	t.Setenv("XDG_DATA_HOME", "/xdg")
	t.Setenv("HOME", "/home/u")
	cfg, version, err := parseConfig(nil)
	if err != nil || version {
		t.Fatal(cfg, version, err)
	}
	if cfg.listen != "127.0.0.1:4318" || cfg.retain != 100000 || cfg.level != slog.LevelInfo {
		t.Fatalf("%+v", cfg)
	}
	if !strings.HasSuffix(filepath.ToSlash(cfg.db), "/oteloscope/oteloscope.db") {
		t.Fatalf("the database belongs in the per-user data directory, got %s", cfg.db)
	}
}

func TestParseConfigEnvAndFlags(t *testing.T) {
	t.Setenv("OTEL_LISTEN", "0.0.0.0:1")
	t.Setenv("OTEL_DB", "/tmp/a.db")
	t.Setenv("OTEL_RETAIN", "5")
	cfg, _, err := parseConfig([]string{"-db", "/tmp/b.db", "-log-level", "debug"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listen != "0.0.0.0:1" || cfg.db != "/tmp/b.db" || cfg.retain != 5 || cfg.level != slog.LevelDebug {
		t.Fatalf("env gives defaults, flags override: %+v", cfg)
	}
	if _, _, err := parseConfig([]string{"-log-level", "loud"}); err == nil {
		t.Fatal("an unknown log level must be rejected")
	}
	if _, v, _ := parseConfig([]string{"-version"}); !v {
		t.Fatal("-version")
	}
}
