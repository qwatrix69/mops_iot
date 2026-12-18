// Package metrics exposes bounded service-level series without device or packet IDs.
package metrics

import (
	"context"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Registry struct {
	events *prometheus.CounterVec
	state  *prometheus.GaugeVec
}

func Attach(mux *http.ServeMux, service string) *Registry {
	reg := prometheus.NewRegistry()
	labels := prometheus.Labels{"service": service}
	events := prometheus.NewCounterVec(prometheus.CounterOpts{Name: "mops_events_total", Help: "Service events since process start.", ConstLabels: labels}, []string{"operation", "result"})
	state := prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "mops_state", Help: "Current values of service indicators.", ConstLabels: labels}, []string{"item"})
	reg.MustRegister(events, state)
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	m := &Registry{events, state}
	m.Set("started_seconds", float64(time.Now().Unix()))
	return m
}

func (m *Registry) Add(operation, result string, value float64) {
	m.events.WithLabelValues(operation, result).Add(value)
}

func (m *Registry) Init(operation string, results ...string) {
	for _, r := range results {
		m.Add(operation, r, 0)
	}
}

func (m *Registry) Set(item string, value float64) {
	m.state.WithLabelValues(item).Set(value)
}

// Poll reads storage independently of the HTTP request and processing paths.
// Omit unavailable values instead of reporting a false zero during an outage.
func (m *Registry) Poll(ctx context.Context, item string, read func(context.Context) (float64, error)) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		bounded, cancel := context.WithTimeout(ctx, time.Second)
		value, err := read(bounded)
		cancel()
		if err != nil {
			m.state.DeleteLabelValues(item)
			m.Add("sampling", "error", 1)
		} else {
			m.Set(item, value)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
