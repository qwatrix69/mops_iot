// Package memory implements the Rule Engine ports for tests and local use.
// State lasts only for the lifetime of the Store.
package memory

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

type evaluationKey struct {
	rule   domain.RuleID
	device domain.DeviceID
}
type alertKey struct {
	rule   domain.RuleID
	packet string
}

// Store has an immutable catalog. The mutex also protects concurrent snapshots.
type Store struct {
	catalog map[domain.DeviceID][]domain.Rule
	mu      sync.Mutex
	states  map[evaluationKey]domain.RuleEvaluation
	alerts  map[alertKey]application.Alert
	pending map[domain.DeviceID]map[uint64]domain.Reading
}

func New(rules ...domain.Rule) (*Store, error) {
	s := &Store{
		catalog: make(map[domain.DeviceID][]domain.Rule),
		states:  make(map[evaluationKey]domain.RuleEvaluation),
		alerts:  make(map[alertKey]application.Alert),
		pending: make(map[domain.DeviceID]map[uint64]domain.Reading),
	}
	seen := make(map[domain.RuleID]bool)
	for _, r := range rules {
		if r.ID() == "" || seen[r.ID()] {
			return nil, fmt.Errorf("empty or duplicate rule ID %q", r.ID())
		}
		seen[r.ID()] = true
		s.catalog[r.Device()] = append(s.catalog[r.Device()], r)
	}
	return s, nil
}

func (s *Store) ForDevice(ctx context.Context, id domain.DeviceID) ([]domain.Rule, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return slices.Clone(s.catalog[id]), nil
}

func (s *Store) Load(ctx context.Context, r domain.Rule) (domain.RuleEvaluation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.RuleEvaluation{}, err
	}
	state, ok := s.states[evaluationKey{r.ID(), r.Device()}]
	if !ok {
		return r.Start(), nil
	}
	if state.Rule() != r {
		return domain.RuleEvaluation{}, errors.New("rule definition changed")
	}
	return state, nil
}

func (s *Store) Commit(ctx context.Context, expected uint64, next domain.RuleEvaluation, alert *application.Alert) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	r := next.Rule()
	key := evaluationKey{r.ID(), r.Device()}
	if s.states[key].LastSequence() != expected {
		return application.ErrConcurrentChange
	}
	if r.ID() == "" || next.LastSequence() != expected+1 {
		return errors.New("invalid evaluation transition")
	}
	if alert != nil {
		if alert.RuleID != r.ID() || alert.Device != r.Device() || alert.Sequence != next.LastSequence() {
			return errors.New("alert does not match transition")
		}
		k := alertKey{alert.RuleID, alert.PacketID}
		if _, exists := s.alerts[k]; exists {
			return errors.New("packet ID already used by this rule")
		}
		s.alerts[k] = *alert
	}
	s.states[key] = next
	return nil
}

// Alerts returns a snapshot in unspecified order.
func (s *Store) Alerts() []application.Alert {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Values(s.alerts))
}

func (s *Store) Put(ctx context.Context, p domain.Reading) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	packets := s.pending[p.Device]
	if packets == nil {
		packets = make(map[uint64]domain.Reading)
		s.pending[p.Device] = packets
	}
	if prev, ok := packets[p.Sequence]; ok {
		if prev.PacketID != p.PacketID || !maps.Equal(prev.Measurements, p.Measurements) {
			return errors.New("conflicting buffered packet")
		}
		return nil
	}
	p.Measurements = maps.Clone(p.Measurements)
	packets[p.Sequence] = p
	return nil
}

func (s *Store) Devices(ctx context.Context) ([]domain.DeviceID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(s.pending)), nil
}

func (s *Store) First(ctx context.Context, id domain.DeviceID, limit int) ([]domain.Reading, error) {
	if limit < 1 {
		return nil, errors.New("invalid pending batch size")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	packets := s.pending[id]
	out := make([]domain.Reading, 0, min(limit, len(packets)))
	for _, seq := range slices.Sorted(maps.Keys(packets)) {
		if len(out) == limit {
			break
		}
		p := packets[seq]
		p.Measurements = maps.Clone(p.Measurements)
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) Remove(ctx context.Context, id domain.DeviceID, seq uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	delete(s.pending[id], seq)
	if len(s.pending[id]) == 0 {
		delete(s.pending, id)
	}
	return nil
}
