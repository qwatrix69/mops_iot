package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScrape(t *testing.T) {
	for range 2 {
		mux := http.NewServeMux()
		m := Attach(mux, "test")
		m.Init("ingest", "success", "error")
		m.Add("ingest", "success", 2)
		m.Set("backlog", 3)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
		for _, line := range []string{
			`mops_events_total{operation="ingest",result="success",service="test"} 2`,
			`mops_events_total{operation="ingest",result="error",service="test"} 0`,
			`mops_state{item="backlog",service="test"} 3`,
		} {
			if !strings.Contains(w.Body.String(), line) {
				t.Fatalf("missing %s: %s", line, w.Body)
			}
		}
	}
}
