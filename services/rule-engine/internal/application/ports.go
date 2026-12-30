// Package application coordinates rule evaluation across independent repositories.
package application

import (
	"context"
	"errors"
	"time"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

type RuleCatalog interface {
	ForDevice(context.Context, domain.DeviceID) ([]domain.Rule, error)
}

type Alert struct {
	domain.RuleTriggered
	TriggeredAt time.Time
}

// ErrConcurrentChange means another worker already advanced this rule.
var ErrConcurrentChange = errors.New("rule evaluation advanced concurrently")

type RuleEvaluationStore interface {
	// Load returns rule.Start() for a previously unseen rule and device.
	Load(context.Context, domain.Rule) (domain.RuleEvaluation, error)
	// Commit atomically saves the next state and optional alert or returns ErrConcurrentChange.
	Commit(ctx context.Context, expectedSequence uint64, next domain.RuleEvaluation, alert *Alert) error
}

type PendingPackets interface {
	Put(context.Context, domain.Reading) error
	Devices(context.Context) ([]domain.DeviceID, error)
	// First returns at most limit packets in ascending sequence order.
	First(ctx context.Context, device domain.DeviceID, limit int) ([]domain.Reading, error)
	Remove(context.Context, domain.DeviceID, uint64) error
}
