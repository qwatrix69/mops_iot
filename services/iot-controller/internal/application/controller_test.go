package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/domain"
)

type stub struct {
	sent []string
	fail string
}

func (s *stub) Pending(context.Context, int) ([]domain.AcceptedPacket, error) {
	return []domain.AcceptedPacket{{Packet: domain.Packet{ID: "first"}}, {Packet: domain.Packet{ID: "second"}}}, nil
}
func (s *stub) MarkSent(_ context.Context, id string) error {
	if s.fail == "mark" && id == "second" {
		return errors.New("db down")
	}
	s.sent = append(s.sent, id)
	return nil
}
func (s *stub) Publish(_ context.Context, p domain.AcceptedPacket) error {
	if s.fail == "publish" && p.ID == "second" {
		return errors.New("no route")
	}
	return nil
}
func TestPartialBatch(t *testing.T) {
	for _, fail := range []string{"publish", "mark"} {
		s := &stub{fail: fail}
		n, err := (Relay{s, s}).PublishPending(t.Context(), 2)
		if err == nil || n != 1 || len(s.sent) != 1 || s.sent[0] != "first" {
			t.Fatalf("%s: %d %v %v", fail, n, s.sent, err)
		}
	}
}

type acceptanceSpy struct {
	calls int
	saved domain.Packet
	at    time.Time
	err   error
}

func (s *acceptanceSpy) Accept(_ context.Context, p domain.Packet, now time.Time) (Receipt, error) {
	s.calls++
	s.saved, s.at = p, now
	if s.err != nil {
		return Receipt{}, s.err
	}
	return Receipt{Sequence: 7, Duplicate: true}, nil
}

func TestAcceptTelemetryBoundary(t *testing.T) {
	store := &acceptanceSpy{}
	c := Controller{Store: store}
	p := domain.Packet{ID: "p", Device: "42", MeasuredAt: "2026-12-14T09:00:10Z"}
	if _, err := c.AcceptTelemetry(t.Context(), p); !errors.Is(err, domain.ErrInvalid) || store.calls != 0 {
		t.Fatalf("invalid packet reached store or returned wrong error: %d %v", store.calls, err)
	}
	p.Measurements = map[string]float64{"A": 6}
	got, err := c.AcceptTelemetry(t.Context(), p)
	if err != nil || !got.Duplicate || got.Sequence != 7 || store.calls != 1 || !store.saved.Equal(p) || store.at.IsZero() || store.at.Location() != time.UTC {
		t.Fatalf("unexpected receipt or store call: %+v %+v %v", got, store, err)
	}
	store.err = domain.ErrConflict
	if _, err = c.AcceptTelemetry(t.Context(), p); !errors.Is(err, domain.ErrConflict) || store.calls != 2 {
		t.Fatalf("conflict not propagated: %d %v", store.calls, err)
	}
}
