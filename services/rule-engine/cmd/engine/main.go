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
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/adapters/inbound/rabbitmq"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/adapters/outbound/config"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/adapters/outbound/mongodb"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
)

func main() {
	closeLog := logging.Configure("rule-engine")
	if err := run(); err != nil {
		slog.Error("rule engine stopped", "error", err)
		closeLog()
		os.Exit(1)
	}
	closeLog()
}

func run() error {
	adopt := flag.Bool("adopt-legacy-rules", false, "bind verified original rules to existing unversioned state")
	path := flag.String("rules", "deploy/rules.toml", "path to TOML rules")
	addr := flag.String("listen", "127.0.0.1:8082", "HTTP listen address")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	file, err := os.Open(*path)
	if err != nil {
		return err
	}
	catalog, err := config.Read(file)
	file.Close()
	if err != nil {
		return err
	}
	uri := env.Or("MONGO_URI", "mongodb://127.0.0.1:27017/?replicaSet=rs0&directConnection=true")
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetTimeout(10 * time.Second))
	if err != nil {
		return err
	}
	defer client.Disconnect(context.Background())
	store, err := mongodb.New(ctx, client.Database(env.Or("MONGO_DATABASE", "mops")))
	if err != nil {
		return err
	}
	if err := store.BindCatalog(ctx, catalog.All(), *adopt); err != nil {
		return err
	}
	mux := health.Routes("rule-engine")
	m := metrics.Attach(mux, "rule-engine")
	m.Init("alert", "instant", "streak")
	m.Init("delivery", "completed", "deferred", "invalid", "error")
	m.Set("connected", 0)
	go m.Poll(ctx, "pending", store.Backlog)
	go m.Poll(ctx, "oldest_pending_seconds", store.OldestPendingSeconds)
	engine := application.NewEngine(catalog, observedStore{store, m}, store)
	consumer, err := rabbitmq.New(engine)
	if err != nil {
		return err
	}
	consumer.Observe(m)
	health.Readiness(mux, func(ctx context.Context) bool {
		return consumer.Connected() && client.Ping(ctx, readpref.Primary()) == nil
	})
	if err = engine.ResumePending(ctx); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		consumer.Run(ctx, env.Or("AMQP_URL", "amqp://mops:mops-local@127.0.0.1:5672/"))
	}()
	resumeDone := make(chan struct{})
	go func() {
		defer close(resumeDone)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if age, err := store.OldestPendingSeconds(ctx); err == nil && age >= 60 {
					slog.Warn("packet sequence gap persists", "action", "pending.stalled", "ageSeconds", age)
				}
				if err := engine.ResumePending(ctx); err != nil {
					slog.Warn("pending retry failed", "error", err)
				}
			}
		}
	}()
	err = health.ServeHTTP(ctx, "rule-engine", *addr, mux)
	stop()
	<-done
	<-resumeDone
	return err
}
