package rabbitmq

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/qwatrix69/mops_iot/internal/metrics"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/application"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
)

const Queue = "rules.telemetry.v1"
const Rejected = Queue + ".rejected"

type Evaluator interface {
	EvaluatePacket(context.Context, domain.Reading) (application.Result, error)
}

type Consumer struct {
	connected atomic.Bool
	metrics   *metrics.Registry
	engine    Evaluator
	schema    *jsonschema.Schema
}

func New(engine Evaluator) (*Consumer, error) {
	s, err := schema()
	if err != nil {
		return nil, err
	}
	return &Consumer{engine: engine, schema: s}, nil
}

func (c *Consumer) Connected() bool { return c.connected.Load() }

func (c *Consumer) Observe(m *metrics.Registry) { c.metrics = m }
func (c *Consumer) record(result string) {
	if c.metrics != nil {
		c.metrics.Add("delivery", result, 1)
	}
}

func topology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare("telemetry", "direct", true, false, false, false, nil); err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(Rejected, true, false, false, false, nil); err != nil {
		return err
	}
	args := amqp.Table{"x-dead-letter-exchange": "", "x-dead-letter-routing-key": Rejected}
	if _, err := ch.QueueDeclare(Queue, true, false, false, false, args); err != nil {
		return err
	}
	return ch.QueueBind(Queue, "telemetry.accepted.v1", "telemetry", false, nil)
}

// Run recreates the connection and bindings after a broker or storage failure.
func (c *Consumer) Run(ctx context.Context, url string) {
	for ctx.Err() == nil {
		err := c.consume(ctx, url)
		if ctx.Err() != nil {
			return
		}
		slog.Warn("consumer interrupted, reconnecting", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (c *Consumer) consume(ctx context.Context, url string) error {
	conn, err := amqp.Dial(url)
	if err != nil {
		return err
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	defer ch.Close()
	if err = topology(ch); err != nil {
		return err
	}
	if err = ch.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.ConsumeWithContext(ctx, Queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	c.connected.Store(true)
	defer c.connected.Store(false)
	slog.Info("consumer ready", "queue", Queue)
	if c.metrics != nil {
		c.metrics.Set("connected", 1)
		defer c.metrics.Set("connected", 0)
	}
	for delivery := range deliveries {
		p, err := decode(c.schema, delivery.Body)
		if err != nil {
			slog.Warn("rejecting invalid telemetry", "action", "delivery.invalid", "queue", Queue)
			c.record("invalid")
			if err = delivery.Reject(false); err != nil {
				return err
			}
			continue
		}
		result, err := c.engine.EvaluatePacket(ctx, p)
		if err != nil {
			// Closing the channel requeues the outstanding delivery after a failed commit.
			c.record("error")
			slog.Error("evaluation failed", "action", "delivery.failed", "packetId", p.PacketID, "deviceId", p.Device, "sequence", p.Sequence, "error", err)
			return err
		}
		if result != application.Completed && result != application.Deferred {
			return errors.New("unknown processing result")
		}
		if err = delivery.Ack(false); err != nil {
			return err
		}
		c.record(string(result))
		slog.Info("processed telemetry", "action", "delivery.processed", "packetId", p.PacketID, "deviceId", p.Device, "sequence", p.Sequence, "result", result)
	}
	return errors.New("delivery stream closed")
}
