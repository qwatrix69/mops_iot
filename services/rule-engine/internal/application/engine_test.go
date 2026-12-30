package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/adapters/outbound/memory"
	app "github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

func setup(t *testing.T) (*memory.Store, *app.Engine) {
	t.Helper()
	instant, err := domain.NewRule("instant-a", "42", "A", 5, 1)
	if err != nil {
		t.Fatal(err)
	}
	streak, err := domain.NewRule("streak-a", "42", "A", 5, 10)
	if err != nil {
		t.Fatal(err)
	}
	s, err := memory.New(instant, streak)
	if err != nil {
		t.Fatal(err)
	}
	return s, app.NewEngine(s, s, s)
}
func packet(n uint64) domain.Reading {
	return domain.Reading{Device: "42", PacketID: fmt.Sprintf("p-%d", n), Sequence: n, Measurements: map[string]float64{"A": 6}}
}
func check(t *testing.T, e *app.Engine, p domain.Reading, want app.Result) {
	t.Helper()
	got, err := e.EvaluatePacket(t.Context(), p)
	if err != nil || got != want {
		t.Fatalf("packet %d: got %q, %v, want %q", p.Sequence, got, err, want)
	}
}

func TestDemo(t *testing.T) {
	s, e := setup(t)
	for n := uint64(1); n <= 22; n++ {
		p := packet(n)
		if n == 11 {
			p.Measurements["A"] = 7
		}
		if n == 12 {
			p.Measurements["A"] = 5
		}
		check(t, e, p, app.Completed)
		check(t, e, p, app.Completed)
	}
	alerts := s.Alerts()
	if len(alerts) != 23 {
		t.Fatalf("got %d alerts", len(alerts))
	}
	for _, a := range alerts {
		if a.TriggeredAt.IsZero() || a.Sequence == 12 || a.Device != "42" || a.RuleID == "streak-a" && (a.Sequence != 10 && a.Sequence != 22) {
			t.Fatalf("invalid alert %+v", a)
		}
	}
}

func TestGapResetAndIsolation(t *testing.T) {
	s, e := setup(t)
	for n := uint64(1); n <= 9; n++ {
		check(t, e, packet(n), app.Completed)
	}
	other := packet(10)
	other.Device = "7"
	check(t, e, other, app.Completed)
	p := packet(11)
	check(t, e, p, app.Deferred)
	check(t, e, p, app.Deferred)
	p.Measurements["A"] = 0
	buffered, err := s.First(t.Context(), "42", 2)
	if err != nil || len(buffered) != 1 || buffered[0].Measurements["A"] != 6 {
		t.Fatalf("buffer %v: %v", buffered, err)
	}
	reset := packet(10)
	reset.Measurements["A"] = 5
	check(t, e, reset, app.Completed)
	rules, _ := s.ForDevice(t.Context(), "42")
	state, err := s.Load(t.Context(), rules[1])
	if err != nil || state.LastSequence() != 11 || state.Streak() != 1 || len(s.Alerts()) != 10 {
		t.Fatalf("state %+v: %v", state, err)
	}
	if ids, err := s.Devices(t.Context()); err != nil || len(ids) != 0 {
		t.Fatalf("buffer not empty: %v %v", ids, err)
	}
}

var failure = errors.New("commit failed")

type failSecond struct {
	*memory.Store
	seq uint64
}

func (f failSecond) Commit(ctx context.Context, n uint64, next domain.RuleEvaluation, a *app.Alert) error {
	if next.LastSequence() == f.seq && next.Rule().ID() == "streak-a" {
		return failure
	}
	return f.Store.Commit(ctx, n, next, a)
}
func TestPartialCommitAndRedelivery(t *testing.T) {
	s, e := setup(t)
	for n := uint64(1); n <= 9; n++ {
		check(t, e, packet(n), app.Completed)
	}
	broken := app.NewEngine(s, failSecond{s, 10}, s)
	if _, err := broken.EvaluatePacket(t.Context(), packet(10)); !errors.Is(err, failure) || len(s.Alerts()) != 10 {
		t.Fatalf("partial commit: %v", err)
	}
	check(t, e, packet(10), app.Completed)
	if len(s.Alerts()) != 11 {
		t.Fatalf("got %d alerts", len(s.Alerts()))
	}
}

func TestResumeAfterFailure(t *testing.T) {
	s, e := setup(t)
	check(t, e, packet(3), app.Deferred)
	check(t, e, packet(2), app.Deferred)
	broken := app.NewEngine(s, failSecond{s, 2}, s)
	if _, err := broken.EvaluatePacket(t.Context(), packet(1)); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := e.ResumePending(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.Devices(t.Context()); err != nil || len(ids) != 0 || len(s.Alerts()) != 3 {
		t.Fatalf("pending %v, alerts %d, err %v", ids, len(s.Alerts()), err)
	}
}

func TestConcurrentDelivery(t *testing.T) {
	s, e := setup(t)
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Go(func() {
			if _, err := e.EvaluatePacket(t.Context(), packet(uint64(i%10+1))); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if ids, err := s.Devices(t.Context()); err != nil || len(ids) != 0 || len(s.Alerts()) != 11 {
		t.Fatalf("pending %v, alerts %d, err %v", ids, len(s.Alerts()), err)
	}
}
func TestCancellation(t *testing.T) {
	s, e := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := e.EvaluatePacket(ctx, packet(1)); !errors.Is(err, context.Canceled) || len(s.Alerts()) != 0 {
		t.Fatal("cancelled evaluation must not commit")
	}
}

type lostRace struct{ *memory.Store }

func (s lostRace) Commit(ctx context.Context, n uint64, next domain.RuleEvaluation, a *app.Alert) error {
	// A competing request commits the same transition before this caller.
	if err := s.Store.Commit(ctx, n, next, a); err != nil {
		return err
	}
	return s.Store.Commit(ctx, n, next, a)
}
func TestReloadOnConflict(t *testing.T) {
	s, _ := setup(t)
	check(t, app.NewEngine(s, lostRace{s}, s), packet(1), app.Completed)
	if len(s.Alerts()) != 1 {
		t.Fatal("duplicate alert")
	}
}

func TestMissingRulesPreservePending(t *testing.T) {
	s, e := setup(t)
	check(t, e, packet(2), app.Deferred)
	empty, err := memory.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.NewEngine(empty, s, s).ResumePending(t.Context()); err != nil {
		t.Fatal(err)
	}
	pending, err := s.First(t.Context(), "42", 1)
	if err != nil || len(pending) != 1 || pending[0].Sequence != 2 {
		t.Fatalf("lost pending packet: %v %v", pending, err)
	}
	check(t, e, packet(1), app.Completed)
	if len(s.Alerts()) != 2 {
		t.Fatal("failed to resume retained work")
	}
}

type countedPending struct {
	*memory.Store
	reads, largest int
}

func (s *countedPending) First(ctx context.Context, id domain.DeviceID, limit int) ([]domain.Reading, error) {
	batch, err := s.Store.First(ctx, id, limit)
	s.reads += len(batch)
	s.largest = max(s.largest, len(batch))
	return batch, err
}

func TestLargeGapBoundedReads(t *testing.T) {
	s, _ := setup(t)
	pending := &countedPending{Store: s}
	e := app.NewEngine(s, s, pending)
	const size = 256
	for n := uint64(2); n <= size+1; n++ {
		check(t, e, packet(n), app.Deferred)
	}
	if pending.reads != size {
		t.Fatalf("read %d packets while blocked, want %d", pending.reads, size)
	}
	check(t, e, packet(1), app.Completed)
	if pending.largest > 64 || pending.reads != 2*size || len(s.Alerts()) != size+2 {
		t.Fatalf("batch=%d total=%d alerts=%d", pending.largest, pending.reads, len(s.Alerts()))
	}
	if ids, err := s.Devices(t.Context()); err != nil || len(ids) != 0 {
		t.Fatalf("remaining %v: %v", ids, err)
	}
}
