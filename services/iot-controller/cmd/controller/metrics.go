package main

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/qwatrix69/mops_iot/internal/metrics"
)

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int)        { w.code = code; w.ResponseWriter.WriteHeader(code) }
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func observeHTTP(m *metrics.Registry, next http.Handler) http.Handler {
	m.Init("ingest", "created", "duplicate", "rejected", "unavailable")
	m.Init("latency", "microseconds")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		result := "duplicate"
		recorder := &statusWriter{w, http.StatusOK}
		next.ServeHTTP(recorder, r)
		code := recorder.code
		if code >= 400 && code != 409 && code != 503 {
			slog.Warn("invalid telemetry request", "action", "telemetry.invalid", "status", code)
		}
		switch {
		case code == 201:
			result = "created"
		case code >= 500:
			result = "unavailable"
		case code >= 400:
			result = "rejected"
		}
		m.Add("ingest", result, 1)
		m.Add("latency", "microseconds", float64(time.Since(start).Microseconds()))
	})
}
