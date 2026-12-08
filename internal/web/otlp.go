package web

import (
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"oteloscope/internal/ingest"
)

// maxBody caps the size of an export request (after decompression).
const maxBody = 16 << 20

// receive handles POST /v1/{traces,metrics,logs}: OTLP/HTTP with JSON or protobuf bodies, optionally gzip.
func (a *Server) receive(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if kind != ingest.Traces && kind != ingest.Metrics && kind != ingest.Logs {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	var rd io.Reader = r.Body
	if r.Header.Get("Content-Encoding") == "gzip" {
		g, err := gzip.NewReader(rd)
		if err != nil {
			http.Error(w, "bad gzip", http.StatusBadRequest)
			return
		}
		defer g.Close()
		rd = g
	}
	body, err := io.ReadAll(io.LimitReader(rd, maxBody+1))
	if err != nil || len(body) > maxBody {
		http.Error(w, "payload too large or invalid", http.StatusRequestEntityTooLarge)
		return
	}
	protobuf := !strings.Contains(r.Header.Get("Content-Type"), "json")
	batch, err := ingest.Decode(kind, body, protobuf)
	if err != nil {
		slog.Debug("rejected OTLP payload", "kind", kind, "protobuf", protobuf, "err", err)
		http.Error(w, "invalid OTLP payload", http.StatusBadRequest)
		return
	}
	if err := a.store.Insert(r.Context(), batch); err != nil {
		slog.Error("storing OTLP batch failed", "kind", kind, "err", err)
		if strings.Contains(err.Error(), "SQLITE_BUSY") || strings.Contains(err.Error(), "locked") {
			// overloaded, not broken: OTLP clients retry 503 with backoff
			w.Header().Set("Retry-After", "1")
			http.Error(w, "storage busy", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "storage error", http.StatusInternalServerError)
		return
	}
	if protobuf {
		w.Header().Set("Content-Type", "application/x-protobuf")
	} else {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("{}"))
	}
}
