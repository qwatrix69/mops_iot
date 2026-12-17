package main

import (
	"context"
	"errors"
	"log/slog"

	"github.com/qwatrix69/mops_iot/internal/metrics"
	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/application"
	"github.com/qwatrix69/mops_iot/services/data-simulator/internal/domain"
)

type observedSink struct {
	application.TelemetrySink
	metrics *metrics.Registry
}

func (s observedSink) Send(ctx context.Context, p domain.Packet) error {
	err := s.TelemetrySink.Send(ctx, p)
	result := "accepted"
	if errors.Is(err, application.ErrRejected) {
		result = "rejected"
	} else if err != nil {
		result = "temporary_error"
	}
	s.metrics.Add("send", result, 1)
	if err == nil {
		slog.Info("telemetry acknowledged", "action", "telemetry.sent", "packetId", p.ID, "deviceId", p.Device, "measuredAt", p.MeasuredAt)
	} else {
		slog.Warn("telemetry attempt failed", "action", "telemetry.failed", "packetId", p.ID, "deviceId", p.Device, "result", result, "error", err)
	}
	return err
}
