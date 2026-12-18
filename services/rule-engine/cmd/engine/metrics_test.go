package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/qwatrix69/mops_iot/internal/metrics"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/adapters/outbound/memory"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

func TestOnlyCommittedAlerts(t *testing.T) {
	mux := http.NewServeMux()
	m := metrics.Attach(mux, "rule-engine")
	rule, err := domain.NewRule("instant", "42", "A", 5, 1)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := memory.New(rule)
	if err != nil {
		t.Fatal(err)
	}
	s := observedStore{repo, m}
	next, event, err := rule.Start().Apply(domain.Reading{Device: "42", PacketID: "secret-id", Sequence: 1, Measurements: map[string]float64{"A": 6}})
	if err != nil || event == nil {
		t.Fatal("missing event")
	}
	a := &application.Alert{RuleTriggered: *event}
	if err = s.Commit(t.Context(), 0, next, a); err != nil {
		t.Fatal(err)
	}
	if err = s.Commit(t.Context(), 0, next, a); err == nil {
		t.Fatal("expected write conflict")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(w.Body.String(), `mops_events_total{operation="alert",result="instant",service="rule-engine"} 1`) || strings.Contains(w.Body.String(), "secret-id") {
		t.Error(w.Body)
	}
}
