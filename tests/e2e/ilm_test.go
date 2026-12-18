//go:build integration

package e2e

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestLogRetention(t *testing.T) {
	compose := isolatedCompose(t)
	stack := func(args ...string) string {
		return compose(append([]string{"--profile", "logs"}, args...)...)
	}
	stack("up", "-d", "--wait", "elasticsearch")
	es := func(path, body string) string {
		args := []string{"exec", "-T", "elasticsearch", "curl", "-fsS", "localhost:9200/" + path}
		if body != "" {
			args = append(args, "-X", "PUT", "-H", "Content-Type: application/json", "-d", body)
		}
		return stack(args...)
	}
	const legacy = "mops-logs-2025.01.01"
	const recent = "mops-logs-2025.01.02"
	const expired = "mops-logs-2025.01.03"
	const custom = "mops-logs-2025.01.04"
	es(legacy, "{}")
	es("_ilm/policy/custom", `{"policy":{"phases":{"delete":{"min_age":"90d","actions":{"delete":{}}}}}}`)
	es(custom, `{"settings":{"index.lifecycle.name":"custom"}}`)
	initLogs := func() { stack("run", "--rm", "--no-deps", "-T", "elasticsearch-init") }
	initLogs()
	aged := func(days int) string {
		return fmt.Sprintf(`{"settings":{"index.lifecycle.origination_date":%d}}`, time.Now().AddDate(0, 0, -days).UnixMilli())
	}
	es(recent, aged(29))
	check := func(index, policy string) {
		t.Helper()
		data := es(index+"/_ilm/explain", "")
		var info struct {
			Indices map[string]struct {
				Managed bool
				Policy  string
			}
		}
		if err := json.Unmarshal([]byte(data), &info); err != nil || !info.Indices[index].Managed || info.Indices[index].Policy != policy {
			t.Fatalf("unexpected ILM status: %s", data)
		}
	}
	check(recent, "mops-logs")
	initLogs()
	check(legacy, "mops-logs")
	check(custom, "custom")
	// Only the disposable cluster uses an accelerated polling interval.
	es("_cluster/settings", `{"transient":{"indices.lifecycle.poll_interval":"1s"}}`)
	es(expired, aged(31))
	deadline := time.Now().Add(60 * time.Second)
	for es("_cat/indices/"+expired+"*?h=index", "") != "" {
		if time.Now().After(deadline) {
			t.Fatal("expired index remains", es(expired+"/_ilm/explain", ""))
		}
		time.Sleep(time.Second)
	}
	check(recent, "mops-logs")
	check(legacy, "mops-logs")
}
