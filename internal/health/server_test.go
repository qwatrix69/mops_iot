package health

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	h := Routes("controller")
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/healthz", 200}, {"POST", "/healthz", 405}, {"POST", "/unknown", 404},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.code {
			t.Fatalf("%s %s: got %d", tc.method, tc.path, w.Code)
		}
		if tc.code == 200 {
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body["service"] != "controller" || body["status"] != "ok" {
				t.Fatalf("invalid response: %s", w.Body)
			}
		}
	}
}

func TestReadinessCanChangeWithoutLiveness(t *testing.T) {
	mux := Routes("test")
	ready := false
	Readiness(mux, func(ctx context.Context) bool {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded dependency check")
		}
		return ready
	})
	for _, code := range []int{503, 200, 503} {
		ready = code == 200
		for path, want := range map[string]int{"/healthz": 200, "/readyz": code} {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != want {
				t.Fatalf("%s got %d want %d", path, w.Code, want)
			}
		}
	}
}
