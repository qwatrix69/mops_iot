package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/qwatrix69/mops_iot/docs/contracts"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/application"
	"github.com/qwatrix69/mops_iot/services/iot-controller/internal/domain"
)

type Acceptor interface {
	AcceptTelemetry(context.Context, domain.Packet) (application.Receipt, error)
}

type handler struct {
	acceptor Acceptor
	schema   *jsonschema.Schema
}

func New(a Acceptor) (http.Handler, error) {
	schema, err := contracts.Compile("TelemetryPacket")
	if err != nil {
		return nil, err
	}
	return handler{a, schema}, nil
}

type request struct {
	PacketID     string             `json:"packetId"`
	DeviceID     string             `json:"deviceId"`
	MeasuredAt   string             `json:"measuredAt"`
	Measurements map[string]float64 `json:"measurements"`
}

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		http.Error(w, "expected application/json", 415)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "packet too large", 413)
		return
	}
	if err != nil || !jsontext.Value(data).IsValid() {
		http.Error(w, "invalid JSON", 400)
		return
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	var req request
	if err != nil || h.schema.Validate(doc) != nil || json.Unmarshal(data, &req) != nil {
		http.Error(w, "invalid telemetry", 422)
		return
	}
	receipt, err := h.acceptor.AcceptTelemetry(r.Context(), domain.Packet{ID: req.PacketID, Device: req.DeviceID, MeasuredAt: req.MeasuredAt, Measurements: req.Measurements})
	switch {
	case errors.Is(err, domain.ErrConflict):
		slog.Warn("packet ID conflict", "action", "telemetry.conflict", "packetId", req.PacketID, "deviceId", req.DeviceID)
		http.Error(w, "packet ID conflict", 409)
		return
	case errors.Is(err, domain.ErrInvalid):
		http.Error(w, "invalid telemetry", 422)
		return
	case err != nil:
		slog.Error("accept failed", "packetId", req.PacketID, "error", err)
		http.Error(w, "storage unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	action := "telemetry.accepted"
	if receipt.Duplicate {
		action = "telemetry.duplicate"
	}
	slog.Info("telemetry receipt", "action", action, "packetId", req.PacketID, "deviceId", req.DeviceID, "sequence", receipt.Sequence)
	if !receipt.Duplicate {
		w.WriteHeader(http.StatusCreated)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"packetId": req.PacketID, "sequence": receipt.Sequence})
}
