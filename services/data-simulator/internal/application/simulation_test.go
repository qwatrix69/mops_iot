package application

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/domain"
)

type sender func(context.Context, domain.Packet) error

func (s sender) Send(ctx context.Context, p domain.Packet) error { return s(ctx, p) }

func TestRetryIdentity(t *testing.T) {
	var packets []domain.Packet
	sink := sender(func(ctx context.Context, p domain.Packet) error {
		packets = append(packets, p)
		if len(packets) == 1 {
			return errors.New("unavailable")
		}
		return nil
	})
	s := Simulator{sink, 1, 2}
	stats, err := s.Run(t.Context(), domain.Plan{Devices: 1, Hz: 1, Samples: 1, Mode: "demo"})
	if err != nil || stats.Accepted != 1 || stats.Retries != 1 || len(packets) != 2 || packets[0] != packets[1] {
		t.Fatal(stats, err, packets)
	}
}

func TestRejected(t *testing.T) {
	s := Simulator{sender(func(context.Context, domain.Packet) error { return ErrRejected }), 1, 3}
	stats, err := s.Run(t.Context(), domain.Plan{Devices: 1, Hz: 1, Samples: 1, Mode: "random"})
	if err == nil || stats.Failed != 1 || stats.Retries != 0 {
		t.Fatal(stats, err)
	}
}

func TestConcurrencyAndIDs(t *testing.T) {
	var active atomic.Int32
	var mu sync.Mutex
	ids := map[string]bool{}
	counts := map[string]int{}
	sink := sender(func(ctx context.Context, p domain.Packet) error {
		if active.Add(1) > 3 {
			t.Error("exceeded parallel limit")
		}
		defer active.Add(-1)
		time.Sleep(time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		if ids[p.ID] {
			t.Errorf("duplicate %s", p.ID)
		}
		ids[p.ID] = true
		counts[p.Device]++
		return nil
	})
	s := Simulator{sink, 3, 0}
	for range 2 {
		stats, err := s.Run(t.Context(), domain.Plan{Devices: 10, Hz: 1000, Samples: 3, Mode: "demo"})
		if err != nil || stats.Accepted != 30 {
			t.Fatal(err, stats)
		}
	}
	if len(counts) != 10 {
		t.Fatal(counts)
	}
	for _, count := range counts {
		if count != 6 {
			t.Fatal(counts)
		}
	}
}

func TestStopContinuous(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := Simulator{sender(func(context.Context, domain.Packet) error { cancel(); return nil }), 1, 0}
	stats, err := s.Run(ctx, domain.Plan{Devices: 1, Hz: 1, Samples: 0, Mode: "demo"})
	if !errors.Is(err, context.Canceled) || stats.Accepted != 1 {
		t.Fatal(stats, err)
	}
}

func TestSummary(t *testing.T) {
	var c counters
	for n := 1; n <= 100; n++ {
		c.record(outcome{attempts: 1, elapsed: time.Duration(n) * time.Millisecond})
	}
	stats := c.summary(time.Second)
	if stats.P50ms != 50 || stats.P95ms != 95 || stats.P99ms != 99 || stats.AcceptedPerSecond != 100 {
		t.Fatal(stats)
	}
}
