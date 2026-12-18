package domain

import (
	"errors"
	"maps"
	"math"
	"strings"
	"time"
)

var ErrInvalid = errors.New("invalid telemetry")
var ErrConflict = errors.New("packet ID already used")

type Packet struct {
	ID, Device, MeasuredAt string
	Measurements           map[string]float64
}

func (p Packet) Validate() error {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Device) == "" || len(p.Measurements) == 0 {
		return ErrInvalid
	}
	if _, err := time.Parse(time.RFC3339Nano, p.MeasuredAt); err != nil || !strings.HasSuffix(p.MeasuredAt, "Z") {
		return ErrInvalid
	}
	for k, v := range p.Measurements {
		if strings.TrimSpace(k) == "" || strings.ContainsRune(k, 0) || math.IsNaN(v) || math.IsInf(v, 0) {
			return ErrInvalid
		}
	}
	return nil
}

func (p Packet) Equal(other Packet) bool {
	return p.ID == other.ID && p.Device == other.Device && p.MeasuredAt == other.MeasuredAt && maps.Equal(p.Measurements, other.Measurements)
}

type AcceptedPacket struct {
	Packet
	Sequence   int64
	AcceptedAt time.Time
}

type DeviceStream struct {
	Device string
	Last   int64
}

func (s DeviceStream) Accept(p Packet, now time.Time) (AcceptedPacket, error) {
	if p.Device != s.Device || s.Last < 0 || s.Last == math.MaxInt64 {
		return AcceptedPacket{}, errors.New("invalid device stream")
	}
	return AcceptedPacket{Packet: p, Sequence: s.Last + 1, AcceptedAt: now.UTC()}, nil
}
