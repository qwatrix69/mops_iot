package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"

	"github.com/qwatrix69/mops_iot/internal/env"
	"github.com/qwatrix69/mops_iot/internal/health"
	"github.com/qwatrix69/mops_iot/internal/logging"
	"github.com/qwatrix69/mops_iot/internal/metrics"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/adapters/inbound/httpapi"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/adapters/outbound/mongodb"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/adapters/outbound/rabbitmq"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/application"
)

func main() {
	closeLog := logging.Configure("iot-controller")
	if err := run(); err != nil {
		slog.Error("iot-controller stopped", "error", err)
		closeLog()
		os.Exit(1)
	}
	closeLog()
}

func run() error {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	uri := env.Or("MONGO_URI", "mongodb://127.0.0.1:27017/?replicaSet=rs0&directConnection=true")
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetTimeout(8 * time.Second))
	if err != nil {
		return err
	}
	defer client.Disconnect(context.Background())
	store, err := mongodb.New(ctx, client.Database(env.Or("MONGO_DATABASE", "mops")))
	if err != nil {
		return err
	}
	api, err := httpapi.New(application.Controller{Store: store})
	if err != nil {
		return err
	}
	mux := health.Routes("iot-controller")
	health.Readiness(mux, func(ctx context.Context) bool {
		return client.Ping(ctx, readpref.Primary()) == nil
	})
	m := metrics.Attach(mux, "iot-controller")
	m.Init("relay", "published", "error")
	mux.Handle("POST /v1/telemetry", observeHTTP(m, api))
	go m.Poll(ctx, "outbox", store.Backlog)
	publisher := &rabbitmq.Publisher{URL: env.Or("AMQP_URL", "amqp://mops:mops-local@127.0.0.1:5672/")}
	defer publisher.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		relay(ctx, application.Relay{Outbox: store, Publisher: publisher}, m)
	}()
	err = health.ServeHTTP(ctx, "iot-controller", *addr, mux)
	stop()
	<-done
	return err
}

func relay(ctx context.Context, worker application.Relay, m *metrics.Registry) {
	const limit = 64
	for ctx.Err() == nil {
		n, err := worker.PublishPending(ctx, limit)
		m.Add("relay", "published", float64(n))
		delay := 200 * time.Millisecond
		if err != nil {
			if ctx.Err() == nil {
				m.Add("relay", "error", 1)
			}
			slog.Warn("outbox delivery postponed", "error", err)
			delay = 2 * time.Second
		} else if n == limit {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
