package rabbitmq

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/qwatrix69/mops_iot/docs/contracts"
	"github.com/qwatrix69/mops_iot/services/rule-engine/internal/domain"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func schema() (*jsonschema.Schema, error) {
	const url = "https://mops.local/telemetry.v1.schema.json"
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(contracts.TelemetryV1))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	return c.Compile(url + "#/$defs/TelemetryAccepted")
}

func decode(s *jsonschema.Schema, body []byte) (domain.Reading, error) {
	var zero domain.Reading
	if !utf8.Valid(body) || !json.Valid(body) {
		return zero, errors.New("invalid JSON")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		return zero, err
	}
	if err = s.Validate(doc); err != nil {
		return zero, err
	}
	var msg struct {
		Sequence uint64
		Packet   struct {
			DeviceID     domain.DeviceID
			PacketID     string
			Measurements map[string]float64
		}
	}
	if err = json.Unmarshal(body, &msg); err != nil {
		return zero, err
	}
	if msg.Sequence > math.MaxInt64 {
		return zero, errors.New("sequence exceeds BSON int64")
	}
	return domain.Reading{Device: msg.Packet.DeviceID, PacketID: msg.Packet.PacketID, Sequence: msg.Sequence, Measurements: msg.Packet.Measurements}, nil
}
