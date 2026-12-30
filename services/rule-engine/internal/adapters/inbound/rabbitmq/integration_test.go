//go:build integration

package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/adapters/outbound/config"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/adapters/outbound/mongodb"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

func management(t *testing.T, method, path, body string) {
	t.Helper()
	req, err := http.NewRequest(method, "http://127.0.0.1:15672/api/"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("mops", "mops-local")
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		t.Fatalf("%s %s: %s", method, path, res.Status)
	}
}

func waitFor(t *testing.T, what string, ready func() bool) {
	t.Helper()
	limit := time.Now().Add(20 * time.Second)
	for time.Now().Before(limit) {
		if ready() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestDelivery(t *testing.T) {
	ctx := t.Context()
	id := "mops_test_" + bson.NewObjectID().Hex()
	management(t, "PUT", "vhosts/"+id, "{}")
	defer management(t, "DELETE", "vhosts/"+id, "")
	management(t, "PUT", "permissions/"+id+"/mops", `{"configure":".*","write":".*","read":".*"}`)
	url := "amqp://mops:mops-local@127.0.0.1:5672/" + id
	conn, err := amqp.Dial(url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	if err = topology(ch); err != nil {
		t.Fatal(err)
	}
	client, err := mongo.Connect(options.Client().ApplyURI("mongodb://127.0.0.1:27017/?replicaSet=rs0&directConnection=true").SetTimeout(5 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database(id)
	defer func() {
		if err := db.Drop(ctx); err != nil {
			t.Error(err)
		}
	}()
	rules, err := os.Open("../../../../../../deploy/rules.toml")
	if err != nil {
		t.Fatal(err)
	}
	defer rules.Close()
	catalog, err := config.Read(rules)
	if err != nil {
		t.Fatal(err)
	}
	start := func() func() {
		store, err := mongodb.New(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.BindCatalog(ctx, catalog.All(), false); err != nil {
			t.Fatal(err)
		}
		engine := application.NewEngine(catalog, store, store)
		if err = engine.ResumePending(ctx); err != nil {
			t.Fatal(err)
		}
		c, err := New(engine)
		if err != nil {
			t.Fatal(err)
		}
		run, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); c.Run(run, url) }()
		waitFor(t, "consumer ready", c.Connected)
		return func() {
			cancel()
			<-done
			if c.Connected() {
				t.Error("disconnected consumer reports ready")
			}
		}
	}
	publish := func(n int) {
		body := strings.Replace(sample, `"sequence":1`, fmt.Sprintf(`"sequence":%d`, n), 1)
		body = strings.Replace(body, `"p1"`, fmt.Sprintf(`"p%d"`, n), 1)
		if n == 12 {
			body = strings.Replace(body, `"A":6`, `"A":5`, 1)
		}
		if err := ch.PublishWithContext(ctx, "telemetry", "telemetry.accepted.v1", true, false, amqp.Publishing{DeliveryMode: amqp.Persistent, Body: []byte(body)}); err != nil {
			t.Fatal(err)
		}
	}
	count := func(name string, filter bson.M) int64 {
		n, err := db.Collection(name).CountDocuments(ctx, filter)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	stop := start()
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	publish(2)
	publish(2)
	// With prefetch=1 this marker reaches the rejected queue only after both ACKs.
	publish(0)
	waitRejected := func(n int) {
		waitFor(t, "rejected invalid event", func() bool {
			q, err := ch.QueueInspect(Rejected)
			return err == nil && q.Messages == n
		})
	}
	waitRejected(1)
	waitFor(t, "buffered sequence 2", func() bool { return count("pending_packets", bson.M{"sequence": 2}) == 1 })
	stop()
	stop = nil
	storeCheck, err := mongodb.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	changed := catalog.All()
	changed[0], err = domain.NewRule(changed[0].ID(), "42", "A", 8, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeCheck.BindCatalog(ctx, changed, true); !errors.Is(err, mongodb.ErrCatalogMismatch) {
		t.Fatalf("changed catalog: %v", err)
	}
	if _, err := db.Collection("rule_catalog").DeleteOne(ctx, bson.M{"_id": "active"}); err != nil {
		t.Fatal(err)
	}
	if err := storeCheck.BindCatalog(ctx, catalog.All(), false); err == nil {
		t.Fatal("silently accepted unversioned pending work")
	}
	if err := storeCheck.BindCatalog(ctx, catalog.All(), true); err != nil {
		t.Fatal(err)
	}
	stop = start()
	for n := 1; n <= 22; n++ {
		if n == 2 {
			continue // Only the MongoDB buffer can provide sequence 2 after restart.
		}
		publish(n)
		publish(n)
	}
	publish(0)
	waitRejected(2)
	if count("pending_packets", bson.M{}) != 0 ||
		count("rule_evaluations", bson.M{"lastSequence": 22}) != 2 ||
		count("alerts", bson.M{}) != 23 ||
		count("alerts", bson.M{"ruleId": "instant-a"}) != 21 ||
		count("alerts", bson.M{"ruleId": "streak-a", "sequence": bson.M{"$in": bson.A{10, 22}}}) != 2 {
		t.Fatal("unexpected persisted results")
	}
	// A duplicate alert key must roll back the progress update in the same transaction.
	store, err := mongodb.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	rs, err := catalog.ForDevice(ctx, domain.DeviceID("42"))
	if err != nil {
		t.Fatal(err)
	}
	state, err := store.Load(ctx, rs[0])
	if err != nil {
		t.Fatal(err)
	}
	next, event, err := state.Apply(domain.Reading{Device: "42", PacketID: "p1", Sequence: 23, Measurements: map[string]float64{"A": 6}})
	if err != nil || event == nil {
		t.Fatal("missing test event")
	}
	if err = store.Commit(ctx, 22, next, &application.Alert{RuleTriggered: *event, TriggeredAt: time.Now()}); !mongo.IsDuplicateKeyError(err) {
		t.Fatalf("expected duplicate key, got %v", err)
	}
	if count("rule_evaluations", bson.M{"lastSequence": 22}) != 2 {
		t.Fatal("failed commit advanced state")
	}
}
