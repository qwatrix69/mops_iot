package application

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/domain"
)

var ErrRejected = errors.New("packet rejected")

type TelemetrySink interface {
	Send(context.Context, domain.Packet) error
}

type Simulator struct {
	Sink     TelemetrySink
	Parallel int
	Retries  int
}

type outcome struct {
	attempts int
	elapsed  time.Duration
	err      error
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// One caller per device keeps retries in order. Backoff never occupies an HTTP slot.
func (s Simulator) sendReading(ctx context.Context, slots chan struct{}, p domain.Packet) outcome {
	started := time.Now()
	var o outcome
	delay := 100 * time.Millisecond
	for {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			o.err = ctx.Err()
			return o
		}
		o.err = s.Sink.Send(ctx, p)
		<-slots
		o.attempts++
		if o.err == nil || errors.Is(o.err, ErrRejected) || o.attempts > s.Retries || ctx.Err() != nil {
			break
		}
		if err := wait(ctx, delay); err != nil {
			o.err = err
			break
		}
		delay = min(2*delay, 2*time.Second)
	}
	o.elapsed = time.Since(started)
	return o
}

func (s Simulator) Run(ctx context.Context, plan domain.Plan) (Summary, error) {
	if err := plan.Validate(); err != nil {
		return Summary{}, err
	}
	if s.Sink == nil || s.Parallel < 1 || s.Retries < 0 {
		return Summary{}, errors.New("invalid sender configuration")
	}
	runID := rand.Text()
	slots := make(chan struct{}, s.Parallel)
	results := make(chan outcome, s.Parallel)
	var workers sync.WaitGroup
	period := plan.Period()
	start := time.Now()
	for index := range plan.Devices {
		workers.Go(func() {
			device := strconv.Itoa(index + 1)
			// Spread the devices over each period instead of creating a synchronized burst.
			due := start.Add(time.Duration(float64(period) * float64(index) / float64(plan.Devices)))
			for n := 1; plan.Samples == 0 || n <= plan.Samples; n++ {
				if wait(ctx, time.Until(due)) != nil {
					return
				}
				p := domain.Packet{ID: fmt.Sprintf("%s-%s-%d", runID, device, n), Device: device, MeasuredAt: time.Now().UTC(), A: plan.Value(n)}
				result := s.sendReading(ctx, slots, p)
				if result.err != nil && ctx.Err() == nil {
					slog.Warn("delivery failed", "packetId", p.ID, "deviceId", device, "error", result.err)
				}
				results <- result
				due = due.Add(period)
			}
		})
	}
	go func() { workers.Wait(); close(results) }()
	var stats counters
	for result := range results {
		stats.record(result)
	}
	summary := stats.summary(time.Since(start))
	if ctx.Err() != nil {
		return summary, ctx.Err()
	}
	if summary.Failed > 0 {
		return summary, errors.New("some packets could not be delivered")
	}
	return summary, nil
}
