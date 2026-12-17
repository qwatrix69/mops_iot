//go:build integration

package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestSimulatorLoad exercises the full pipeline in an isolated Compose project.
func TestSimulatorLoad(t *testing.T) {
	compose := isolatedCompose(t)
	compose("up", "-d", "--build", "--wait", "iot-controller", "rule-engine")
	compose("build", "data-simulator")
	deadline := time.Now().Add(45 * time.Second)
	for !strings.Contains(compose("logs", "rule-engine"), "consumer ready") ||
		!strings.Contains(compose("logs", "iot-controller"), "HTTP server listening") {
		if time.Now().After(deadline) {
			t.Fatal("services not ready")
		}
		time.Sleep(time.Second)
	}
	mongo := func(js string) string {
		return compose("exec", "-T", "mongo", "mongosh", "mops", "--quiet", "--eval", js)
	}
	output := compose("run", "--rm", "--no-deps", "-T", "data-simulator", "-devices", "100", "-hz", "1", "-samples", "60", "-mode", "demo")
	t.Log("simulator", output)
	var stats struct {
		Sent, Accepted, Failed int
		Seconds                float64
	}
	if err := json.Unmarshal([]byte(output), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Sent != 6000 || stats.Accepted != 6000 || stats.Failed != 0 {
		t.Fatal("incomplete delivery")
	}
	start := time.Now()
	for {
		counts := mongo(`print(db.outbox.countDocuments(),db.pending_packets.countDocuments(),db.rule_evaluations.countDocuments({lastSequence:60}))`)
		if counts == "0 0 2" {
			break
		}
		if time.Since(start) > 90*time.Second {
			t.Fatalf("pipeline did not drain: %s", counts)
		}
		time.Sleep(time.Second)
	}
	// End with an empty broker, including deliveries still awaiting ACK.
	for {
		queues := compose("exec", "-T", "rabbitmq", "rabbitmqctl", "-q", "list_queues", "name", "messages", "--formatter", "json")
		var q []struct {
			Name     string
			Messages int
		}
		if err := json.Unmarshal([]byte(queues), &q); err != nil {
			t.Fatalf("%v: %s", err, queues)
		}
		if len(q) == 2 && q[0].Messages == 0 && q[1].Messages == 0 {
			t.Log("broker", queues)
			break
		}
		if time.Since(start) > 90*time.Second {
			t.Fatalf("broker backlog: %s", queues)
		}
		time.Sleep(time.Second)
	}
	t.Logf("drain confirmed within %.2fs after simulator command", time.Since(start).Seconds())
	data := mongo(`
 const streams=db.packets.aggregate([
 {$group:{_id:"$deviceId",n:{$sum:1},lo:{$min:"$sequence"},hi:{$max:"$sequence"},first:{$min:{$toDate:"$measuredAt"}},last:{$max:{$toDate:"$measuredAt"}}}}
 ]).toArray()
 const rates=streams.map(s=>59000/(s.last-s.first))
 const alertSeq=db.alerts.find({ruleId:"streak-a"}).sort({sequence:1}).toArray().map(a=>Number(a.sequence))
 print(JSON.stringify({
 packets:db.packets.countDocuments(),devices:streams.length,
 complete:streams.filter(s=>Number(s.n)===60&&Number(s.lo)===1&&Number(s.hi)===60).length,
 minHz:Math.min(...rates),maxHz:Math.max(...rates),
 alerts:db.alerts.countDocuments(),instant:db.alerts.countDocuments({ruleId:"instant-a"}),streak:alertSeq
 }))
 `)
	t.Log("MongoDB", data)
	var result struct {
		Packets, Devices, Complete, Alerts, Instant int
		MinHz, MaxHz                                float64
		Streak                                      []int
	}
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		t.Fatal(err)
	}
	if result.Packets != 6000 || result.Devices != 100 || result.Complete != 100 ||
		result.Alerts != 60 || result.Instant != 57 || len(result.Streak) != 3 ||
		result.Streak[0] != 10 || result.Streak[1] != 22 || result.Streak[2] != 44 {
		t.Fatal("unexpected persisted results")
	}
	if stats.Seconds < 59 || stats.Seconds > 61 || result.MinHz < 0.98 || result.MaxHz > 1.02 {
		t.Fatal("rate outside test tolerance")
	}
}
