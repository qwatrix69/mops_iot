package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/domain"
)

// Publisher is owned by a single relay. Only one delivery is in flight.
type Publisher struct {
	URL       string
	conn      *amqp.Connection
	channel   *amqp.Channel
	returned  <-chan amqp.Return
	confirmed <-chan amqp.Confirmation
}

func (p *Publisher) Close() {
	if p.conn != nil {
		_ = p.conn.CloseDeadline(time.Now().Add(2 * time.Second))
		p.conn = nil
		p.channel = nil
	}
}

func (p *Publisher) connect() error {
	conn, err := amqp.Dial(p.URL)
	if err != nil {
		return err
	}
	p.conn = conn
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if err = ch.ExchangeDeclare("telemetry", "direct", true, false, false, false, nil); err != nil {
		return err
	}
	if err = ch.Confirm(false); err != nil {
		return err
	}
	p.channel = ch
	p.returned = ch.NotifyReturn(make(chan amqp.Return, 1))
	p.confirmed = ch.NotifyPublish(make(chan amqp.Confirmation, 1))
	return nil
}

func (p *Publisher) Publish(ctx context.Context, event domain.AcceptedPacket) (err error) {
	body, err := json.Marshal(map[string]any{
		"type": "TelemetryAccepted.v1", "sequence": event.Sequence, "acceptedAt": event.AcceptedAt.UTC(),
		"packet": map[string]any{"packetId": event.ID, "deviceId": event.Device, "measuredAt": event.MeasuredAt, "measurements": event.Measurements},
	})
	if err != nil {
		return err
	}
	// Never reuse a channel after a timeout: a late confirmation belongs to the old delivery.
	defer func() {
		if err != nil {
			slog.Warn("publish failed", "action", "outbox.failed", "packetId", event.ID, "deviceId", event.Device, "sequence", event.Sequence, "error", err)
			p.Close()
		} else {
			slog.Info("broker confirmed delivery", "action", "outbox.published", "packetId", event.ID, "deviceId", event.Device, "sequence", event.Sequence)
		}
	}()
	if p.channel == nil {
		if err = p.connect(); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	msg := amqp.Publishing{DeliveryMode: amqp.Persistent, ContentType: "application/json", Body: body}
	// AMQP shortstr is limited to 255 bytes. The JSON packet ID is authoritative.
	if len(event.ID) <= 255 {
		msg.MessageId = event.ID
	}
	if err = p.channel.PublishWithContext(ctx, "telemetry", "telemetry.accepted.v1", true, false, msg); err != nil {
		return err
	}
	return waitForConfirm(ctx, p.confirmed, p.returned)
}

func waitForConfirm(ctx context.Context, confirmed <-chan amqp.Confirmation, returned <-chan amqp.Return) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ack, ok := <-confirmed:
		if !ok || !ack.Ack {
			return errors.New("broker did not confirm delivery")
		}
	}
	// RabbitMQ sends basic.return before basic.ack on an unroutable mandatory publish.
	select {
	case ret, ok := <-returned:
		if !ok {
			return errors.New("return stream closed")
		}
		return fmt.Errorf("unroutable event: %s", ret.ReplyText)
	default:
		return nil
	}
}
