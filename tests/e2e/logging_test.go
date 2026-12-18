//go:build integration

package e2e

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestCentralLogging correlates a real packet with both committed alerts.
func TestCentralLogging(t *testing.T) {
	compose := isolatedCompose(t)
	stack := func(args ...string) string {
		return compose(append([]string{"--profile", "logs"}, args...)...)
	}
	stack("up", "-d", "--build")
	stack("wait", "kibana-init")
	stack("build", "data-simulator")
	stack("run", "--rm", "--no-deps", "-T", "data-simulator", "-devices", "42", "-hz", "5", "-samples", "10", "-mode", "demo")
	kibana := "http://" + stack("port", "kibana", "5601")
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(kibana + "/api/data_views/data_view/mops-logs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var view struct {
		Data struct{ Title, TimeFieldName string } `json:"data_view"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil || view.Data.Title != "mops-logs-*" || view.Data.TimeFieldName != "@timestamp" {
		t.Fatalf("Kibana data view: %v %v", err, view)
	}
	checkDashboards(t, &client, kibana)
	stack("run", "--rm", "--no-deps", "-T", "kibana-init")
	checkDashboards(t, &client, kibana)
	id := stack("exec", "-T", "mongo", "mongosh", "mops", "--quiet", "--eval", `print(db.packets.findOne({deviceId:"42",sequence:10}).packetId)`)
	query := "http://localhost:9200/mops-logs-*/_search?q=" + url.QueryEscape("packetId:"+id)
	expected := map[string]string{
		"telemetry.sent": "data-simulator", "telemetry.accepted": "iot-controller", "outbox.published": "iot-controller",
		"delivery.processed": "rule-engine", "rule.triggered/instant-a": "rule-engine", "rule.triggered/streak-a": "rule-engine",
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for {
			data := stack("exec", "-T", "elasticsearch", "curl", "-sS", query)
			var result struct {
				Hits struct {
					Hits []struct {
						Source struct {
							Service, Action, PacketID, DeviceID, RuleID string
							Timestamp                                   string `json:"@timestamp"`
						} `json:"_source"`
					}
				}
			}
			if err := json.Unmarshal([]byte(data), &result); err != nil {
				t.Fatal(err)
			}
			hits := result.Hits.Hits
			if len(hits) >= len(expected) {
				seen := map[string]bool{}
				for _, hit := range hits {
					row := hit.Source
					key := row.Action
					if row.RuleID != "" {
						key += "/" + row.RuleID
					}
					if seen[key] || expected[key] != row.Service || row.Service == "" || row.DeviceID != "42" || row.PacketID != id || row.Timestamp == "" {
						t.Fatalf("duplicate or unexpected log: %+v", row)
					}
					seen[key] = true
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("incomplete trace for %s: %s", id, strings.TrimSpace(data))
			}
			time.Sleep(time.Second)
		}
	}
	wait()
	stack("restart", "logstash")
	stack("up", "-d", "--no-deps", "--wait", "logstash")
	time.Sleep(5 * time.Second)
	wait()
	t.Log("verified six events for", id, "before and after Logstash restart")
}

// Verify saved object links on a clean installation and after provisioning again.
func checkDashboards(t *testing.T, client *http.Client, kibana string) {
	t.Helper()
	body := `{"type":["dashboard","lens","search"],"includeReferencesDeep":true}`
	req, err := http.NewRequest(http.MethodPost, kibana+"/api/saved_objects/_export", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("kbn-xsrf", "mops")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.Status)
	}
	type ref struct{ Type, ID string }
	type object struct {
		Type, ID        string
		References      []ref
		Attributes      struct{ PanelsJSON string }
		MissingRefCount int
	}
	objects := map[ref]object{}
	dec := json.NewDecoder(resp.Body)
	for dec.More() {
		var o object
		if err := dec.Decode(&o); err != nil {
			t.Fatal(err)
		}
		if o.MissingRefCount != 0 {
			t.Fatal("broken references", o.MissingRefCount)
		}
		if o.ID != "" {
			objects[ref{o.Type, o.ID}] = o
		}
	}
	if len(objects) != 16 {
		t.Fatalf("expected 3 dashboards, 9 charts, 3 searches and one data view, got %d objects", len(objects))
	}
	for _, id := range []string{"mops-flow", "mops-errors", "mops-rules"} {
		d := objects[ref{"dashboard", id}]
		var panels []struct{ Type string }
		if err := json.Unmarshal([]byte(d.Attributes.PanelsJSON), &panels); err != nil || len(panels) != 4 || len(d.References) != 4 {
			t.Fatalf("invalid panels on %s: %v", id, err)
		}
		counts := map[string]int{}
		for _, r := range d.References {
			counts[r.Type]++
			links := objects[r].References
			if len(links) != 1 || links[0] != (ref{"index-pattern", "mops-logs"}) {
				t.Fatalf("%v has wrong data view: %v", r, links)
			}
		}
		if counts["lens"] != 3 || counts["search"] != 1 {
			t.Fatalf("%s: %v", id, counts)
		}
	}
}
