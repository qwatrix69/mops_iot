package application

import (
	"context"
	"time"

	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/domain"
)

type Receipt struct {
	Sequence  int64
	Duplicate bool
}

type AcceptanceStore interface {
	Accept(context.Context, domain.Packet, time.Time) (Receipt, error)
}

type Controller struct{ Store AcceptanceStore }

func (c Controller) AcceptTelemetry(ctx context.Context, p domain.Packet) (Receipt, error) {
	if err := p.Validate(); err != nil {
		return Receipt{}, err
	}
	return c.Store.Accept(ctx, p, time.Now().UTC())
}

type Outbox interface {
	Pending(context.Context, int) ([]domain.AcceptedPacket, error)
	MarkSent(context.Context, string) error
}

type EventPublisher interface {
	Publish(context.Context, domain.AcceptedPacket) error
}

type Relay struct {
	Outbox    Outbox
	Publisher EventPublisher
}

// PublishPending leaves unconfirmed deliveries in the outbox for the next run.
func (r Relay) PublishPending(ctx context.Context, limit int) (int, error) {
	batch, err := r.Outbox.Pending(ctx, limit)
	if err != nil {
		return 0, err
	}
	for n, event := range batch {
		if err := r.Publisher.Publish(ctx, event); err != nil {
			return n, err
		}
		if err := r.Outbox.MarkSent(ctx, event.ID); err != nil {
			return n, err
		}
	}
	return len(batch), nil
}
