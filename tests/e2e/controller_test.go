//go:build integration

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// All resources, including the volumes removed at cleanup, belong to a fresh project.
func isolatedCompose(t *testing.T) func(...string) string {
	project := fmt.Sprintf("mops-e2e-%d", time.Now().UnixNano())
	compose := func(args ...string) string {
		t.Helper()
		base := []string{"compose", "--progress", "quiet", "-p", project, "-f", "compose.yaml", "-f", "tests/e2e/compose.yaml"}
		cmd := exec.Command("docker", append(base, args...)...)
		cmd.Dir = filepath.Join("..", "..")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("compose %v: %v %s", args, err, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	t.Cleanup(func() {
		compose("--profile", "logs", "--profile", "simulation", "down", "--volumes", "--timeout", "10")
	})
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(compose("logs", "--tail", "20"))
		}
	})
	return compose
}

func TestControllerToRules(t *testing.T) {
	compose := isolatedCompose(t)
	compose("up", "-d", "--wait", "--build", "iot-controller")
	base := "http://" + compose("port", "iot-controller", "8080")
	client := http.Client{Timeout: 12 * time.Second}
	wait := func(name string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(45 * time.Second)
		for time.Now().Before(deadline) {
			if ready() {
				return
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Fatalf("timeout: %s", name)
	}
	wait("controller", func() bool {
		resp, err := client.Get(base + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})
	send := func(device, id string, value int) (int, int64) {
		body := fmt.Sprintf(`{"deviceId":%q,"packetId":%q,"measuredAt":"2026-12-14T09:00:10.000Z","measurements":{"A":%d}}`, device, id, value)
		resp, err := client.Post(base+"/v1/telemetry", "application/json", strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return 0, 0
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		var receipt struct {
			PacketID string
			Sequence int64
		}
		if resp.StatusCode < 300 {
			if err := json.Unmarshal(data, &receipt); err != nil || receipt.PacketID != id {
				t.Errorf("%s: HTTP %d: %s", id, resp.StatusCode, data)
			}
		}
		return resp.StatusCode, receipt.Sequence
	}
	mongo := func(js string) string {
		return compose("exec", "-T", "mongo", "mongosh", "mops", "--quiet", "--eval", js)
	}
	// Force the last write of the transaction to fail in this isolated database.
	mongo(`db.runCommand({collMod:"outbox",validator:{packetId:{$ne:"fail-outbox"}}})`)
	if code, _ := send("42", "fail-outbox", 6); code != 503 {
		t.Fatalf("outbox failure: HTTP %d", code)
	}
	if got := mongo("print(db.packets.countDocuments(),db.device_streams.countDocuments())"); got != "0 0" {
		t.Fatalf("transaction leaked packet or sequence: %q", got)
	}
	for n := 1; n <= 22; n++ {
		v := 6
		if n == 11 {
			v = 7
		}
		if n == 12 {
			v = 5
		}
		id := fmt.Sprintf("p-%d", n)
		if n == 10 {
			// 128 UTF-8 characters exceed the AMQP shortstr limit.
			id = strings.Repeat("я", 128)
		}
		for _, want := range []int{201, 200} {
			if code, seq := send("42", id, v); code != want || seq != int64(n) {
				t.Fatalf("packet %d: %d, sequence %d", n, code, seq)
			}
		}
		if code, _ := send("42", id, 0); code != 409 {
			t.Fatalf("conflict: %d", code)
		}
	}
	// Concurrent duplicates must consume exactly one sequence number.
	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for range 8 {
		wg.Go(func() {
			code, n := send("7", "concurrent", 8)
			if n != 1 {
				t.Errorf("concurrent sequence %d", n)
			}
			codes <- code
		})
	}
	wg.Wait()
	close(codes)
	created := 0
	for code := range codes {
		if code == 201 {
			created++
		} else if code != 200 {
			t.Fatalf("concurrent status %d", code)
		}
	}
	if created != 1 {
		t.Fatalf("created %d", created)
	}
	if code, n := send("7", "second", 9); code != 201 || n != 2 {
		t.Fatalf("other stream: %d, %d", code, n)
	}
	if got := mongo("print(db.packets.countDocuments(),db.outbox.countDocuments())"); got != "24 24" {
		t.Fatalf("before broker: %q", got)
	}
	compose("up", "-d", "--wait", "rabbitmq")
	wait("mandatory return", func() bool { return strings.Contains(compose("logs", "iot-controller"), "unroutable event") })
	if got := mongo("print(db.outbox.countDocuments())"); got != "24" {
		t.Fatalf("unrouted messages lost: %q", got)
	}
	compose("restart", "iot-controller")
	compose("up", "-d", "--build", "--wait", "rule-engine")
	wait("outbox drain and rule results", func() bool {
		return mongo("print(db.outbox.countDocuments(),db.rule_evaluations.countDocuments({lastSequence:22}))") == "0 2"
	})
	got := mongo(`print(db.alerts.countDocuments(),db.alerts.countDocuments({ruleId:"instant-a"}),db.alerts.countDocuments({ruleId:"streak-a",sequence:{$in:[10,22]}}),db.pending_packets.countDocuments())`)
	if got != "23 21 2 0" {
		t.Fatalf("unexpected alerts or pending packets: %q", got)
	}
	if got := mongo(`print(db.alerts.countDocuments({packetId:"я".repeat(128)}))`); got != "2" {
		t.Fatalf("full packet ID not preserved in both alerts: %s", got)
	}
	t.Log("24 unique packets, 21 instant and 2 streak alerts, no pending messages")
}
