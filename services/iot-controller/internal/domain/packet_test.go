package domain

import (
	"math"
	"testing"
	"time"
)

func TestPacketIdentity(t *testing.T) {
	p := Packet{"p", "42", "2026-12-14T09:00:10Z", map[string]float64{"A": 1, "B": 2}}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	other := p
	other.Measurements = map[string]float64{"B": 2, "A": 1}
	if !p.Equal(other) {
		t.Fatal("order affected identity")
	}
	other.Device = "7"
	if p.Equal(other) {
		t.Fatal("different device")
	}
	for _, last := range []int64{-1, math.MaxInt64} {
		if _, err := (DeviceStream{"42", last}).Accept(p, time.Now()); err == nil {
			t.Fatal(last)
		}
	}
	p.Measurements["A"] = math.Inf(1)
	if p.Validate() == nil {
		t.Fatal("nonfinite value")
	}
}
