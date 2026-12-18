package application

import (
	"context"
	"errors"
	"testing"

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
