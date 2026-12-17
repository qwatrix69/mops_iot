package main

import (
	"context"

	"github.com/qwatrix69/mops_iot/internal/metrics"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

type observedStore struct {
	application.RuleEvaluationStore
	metrics *metrics.Registry
}

// Only count committed alerts, including those from pending packet recovery.
func (s observedStore) Commit(ctx context.Context, expected uint64, next domain.RuleEvaluation, a *application.Alert) error {
	err := s.RuleEvaluationStore.Commit(ctx, expected, next, a)
	if err == nil && a != nil {
		kind := "streak"
		if next.Rule().IsInstant() {
			kind = "instant"
		}
		s.metrics.Add("alert", kind, 1)
	}
	return err
}
