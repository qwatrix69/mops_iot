package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/qwatrix69/mops_iot/internal/env"
	"github.com/qwatrix69/mops_iot/internal/health"
	"github.com/qwatrix69/mops_iot/internal/logging"
	"github.com/qwatrix69/mops_iot/internal/metrics"
	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/adapters/outbound/httpclient"
	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/application"
	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/domain"
)

func main() {
	closeLog := logging.Configure("data-simulator")
	if err := run(); err != nil {
		slog.Error("data simulator stopped", "error", err)
		closeLog()
		os.Exit(1)
	}
	closeLog()
}

func run() error {
	var plan domain.Plan
	flag.IntVar(&plan.Devices, "devices", 100, "number of devices")
	flag.Float64Var(&plan.Hz, "hz", 1, "packets per second per device")
	flag.IntVar(&plan.Samples, "samples", 60, "packets per device, 0 to run continuously")
	flag.StringVar(&plan.Mode, "mode", "random", "demo or random")
	endpoint := env.Or("TELEMETRY_URL", "http://127.0.0.1:8080/v1/telemetry")
	flag.StringVar(&endpoint, "url", endpoint, "telemetry POST endpoint")
	addr := flag.String("listen", "127.0.0.1:8081", "health listen address")
	parallel := flag.Int("parallel", 32, "maximum concurrent requests")
	retries := flag.Int("retries", 4, "additional attempts for temporary errors")
	timeout := flag.Duration("timeout", 12*time.Second, "timeout per HTTP attempt")
	grace := flag.Duration("metrics-grace", 0, "retain final metrics after a finite run")
	flag.Parse()
	if err := plan.Validate(); err != nil {
		return err
	}
	sink, err := httpclient.New(endpoint, *timeout, *parallel)
	if err != nil {
		return err
	}
	defer sink.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	done := make(chan error, 1)
	mux := health.Routes("data-simulator")
	m := metrics.Attach(mux, "data-simulator")
	m.Init("send", "accepted", "rejected", "temporary_error")
	m.Set("target_per_second", float64(plan.Devices)*plan.Hz)
	m.Set("devices", float64(plan.Devices))
	go func() {
		done <- health.ServeHTTP(ctx, "data-simulator", *addr, mux)
		cancel()
	}()
	sim := application.Simulator{Sink: observedSink{sink, m}, Parallel: *parallel, Retries: *retries}
	stats, err := sim.Run(ctx, plan)
	slog.Info("simulation finished", "action", "simulation.finished", "sent", stats.Sent, "accepted", stats.Accepted, "failed", stats.Failed, "retries", stats.Retries)
	if *grace > 0 {
		select {
		case <-ctx.Done():
		case <-time.After(*grace):
		}
	}
	cancel()
	if serverErr := <-done; serverErr != nil {
		return serverErr
	}
	if writeErr := json.NewEncoder(os.Stdout).Encode(stats); writeErr != nil {
		return writeErr
	}
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
