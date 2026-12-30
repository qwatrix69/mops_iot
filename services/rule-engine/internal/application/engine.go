package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

type Result string

const (
	Completed Result = "completed"
	Deferred  Result = "deferred"
)

type Engine struct {
	catalog RuleCatalog
	store   RuleEvaluationStore
	pending PendingPackets
}

func NewEngine(catalog RuleCatalog, store RuleEvaluationStore, pending PendingPackets) *Engine {
	return &Engine{catalog: catalog, store: store, pending: pending}
}

// EvaluatePacket accepts a validated reading. A non-nil error requires redelivery.
func (e *Engine) EvaluatePacket(ctx context.Context, p domain.Reading) (Result, error) {
	rules, err := e.catalog.ForDevice(ctx, p.Device)
	if err != nil {
		return "", err
	}
	if len(rules) == 0 {
		return Completed, nil
	}
	result, err := e.apply(ctx, rules, p)
	if err != nil {
		return "", err
	}
	if result == Deferred {
		if err := e.pending.Put(ctx, p); err != nil {
			return "", err
		}
	}
	// Recheck even after Put: another worker may have filled the gap while we waited.
	blocked, err := e.drain(ctx, p.Device, rules, result == Deferred)
	if err != nil {
		return "", err
	}
	if result == Deferred && blocked != 0 && blocked <= p.Sequence {
		return Deferred, nil
	}
	return Completed, nil
}

func (e *Engine) apply(ctx context.Context, rules []domain.Rule, p domain.Reading) (Result, error) {
	result := Completed
	for _, rule := range rules {
		err := e.advance(ctx, rule, p)
		if errors.Is(err, domain.ErrGap) {
			result = Deferred
			continue
		}
		if err != nil {
			return "", fmt.Errorf("rule %s, packet %s: %w", rule.ID(), p.PacketID, err)
		}
	}
	return result, nil
}

func (e *Engine) advance(ctx context.Context, r domain.Rule, p domain.Reading) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		state, err := e.store.Load(ctx, r)
		if err != nil {
			return err
		}
		next, event, err := state.Apply(p)
		if err != nil {
			return err
		}
		if next.LastSequence() == state.LastSequence() {
			return nil
		}
		var alert *Alert
		if event != nil {
			alert = &Alert{RuleTriggered: *event, TriggeredAt: time.Now().UTC()}
		}
		err = e.store.Commit(ctx, state.LastSequence(), next, alert)
		if !errors.Is(err, ErrConcurrentChange) {
			return err
		}
	}
}

const pendingBatch = 64

// A deferred packet usually means the gap persists. Probe only the head in
// that case. Once it advances, consume bounded pages until the next gap.
func (e *Engine) drain(ctx context.Context, device domain.DeviceID, rules []domain.Rule, probe bool) (uint64, error) {
	limit := pendingBatch
	if probe {
		limit = 1
	}
	for {
		packets, err := e.pending.First(ctx, device, limit)
		if err != nil {
			return 0, err
		}
		for _, p := range packets {
			result, err := e.apply(ctx, rules, p)
			if err != nil {
				return 0, err
			}
			if result == Deferred {
				return p.Sequence, nil
			}
			if err := e.pending.Remove(ctx, device, p.Sequence); err != nil {
				return 0, err
			}
		}
		if len(packets) < limit {
			return 0, nil
		}
		limit = pendingBatch
	}
}

// ResumePending retries buffered work without waiting for a new delivery.
func (e *Engine) ResumePending(ctx context.Context) error {
	devices, err := e.pending.Devices(ctx)
	if err != nil {
		return err
	}
	for _, device := range devices {
		rules, err := e.catalog.ForDevice(ctx, device)
		if err != nil {
			return err
		}
		if len(rules) == 0 {
			// No rule can confirm that this work is complete.
			slog.Warn("retaining pending packets without matching rules", "action", "pending.no_rules", "deviceId", device)
			continue
		}
		if _, err = e.drain(ctx, device, rules, true); err != nil {
			return err
		}
	}
	return nil
}
