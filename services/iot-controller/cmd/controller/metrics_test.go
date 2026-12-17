package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qwatrix69/mops_iot/internal/metrics"
)

func TestRequestOutcomes(t *testing.T) {
	mux := http.NewServeMux()
	m := metrics.Attach(mux, "iot-controller")
	for _, code := range []int{200, 201, 409, 422, 503} {
		h := observeHTTP(m, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if code != 200 {
				w.WriteHeader(code)
			}
			_, _ = w.Write([]byte("ok"))
		}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/telemetry", nil))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	for result, n := range map[string]int{"created": 1, "duplicate": 1, "rejected": 2, "unavailable": 1} {
		line := fmt.Sprintf(`mops_events_total{operation="ingest",result="%s",service="iot-controller"} %d`, result, n)
		if !strings.Contains(w.Body.String(), line) {
			t.Error(line)
		}
	}
}
