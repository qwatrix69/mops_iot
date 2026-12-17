// Package domain describes the simulation schedule and device readings.
package domain

import (
	"errors"
	"math"
	"math/rand/v2"
	"time"
)

type Plan struct {
	Devices int
	Hz      float64
	Samples int // per device, zero means continuous
	Mode    string
}

func (p Plan) Period() time.Duration { return time.Duration(math.Round(float64(time.Second) / p.Hz)) }

func (p Plan) Validate() error {
	if p.Devices < 1 || p.Samples < 0 || p.Hz <= 0 || math.IsNaN(p.Hz) || math.IsInf(p.Hz, 0) || p.Period() <= 0 {
		return errors.New("devices and rate must be positive, samples must be nonnegative")
	}
	if p.Mode != "demo" && p.Mode != "random" {
		return errors.New("mode must be demo or random")
	}
	return nil
}

type Packet struct {
	ID, Device string
	MeasuredAt time.Time
	A          int
}

func (p Plan) Value(sequence int) int {
	if p.Mode == "random" {
		return rand.IntN(11)
	}
	// Repeat the 22 readings from docs/scenarios.md, without resetting rule state.
	switch (sequence-1)%22 + 1 {
	case 11:
		return 7
	case 12:
		return 5
	default:
		return 6
	}
}
