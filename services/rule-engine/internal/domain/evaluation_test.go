package domain

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"testing"
)

func reading(n uint64, v float64) Reading {
	return Reading{Device: "42", PacketID: strconv.FormatUint(n, 10), Sequence: n, Measurements: map[string]float64{"A": v}}
}

func TestDemo(t *testing.T) {
	for _, tc := range []struct {
		id       RuleID
		required uint64
		want     []uint64
	}{
		{"instant-a", 1, []uint64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22}},
		{"streak-a", 10, []uint64{10, 22}},
	} {
		t.Run(string(tc.id), func(t *testing.T) {
			rule, err := NewRule(tc.id, "42", "A", 5, tc.required)
			if err != nil {
				t.Fatal(err)
			}
			state := rule.Start()
			var got []uint64
			for n := uint64(1); n <= 22; n++ {
				v := 6.0
				if n == 11 {
					v = 7
				}
				if n == 12 {
					v = 5
				}
				next, event, err := state.Apply(reading(n, v))
				if err != nil || next.LastSequence() != n {
					t.Fatalf("step %d: %v", n, err)
				}
				if event != nil {
					got = append(got, event.Sequence)
				}
				state = next
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSequence(t *testing.T) {
	r, err := NewRule("r", "42", "A", 5, 2)
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := r.Start().Apply(reading(1, 6))
	if err != nil || s.Streak() != 1 {
		t.Fatal("first match")
	}
	other := reading(2, 0)
	if next, event, err := s.Apply(reading(2, math.NaN())); next != s || event != nil || err == nil {
		t.Fatal("invalid value changed state")
	}
	other.Device = "7"
	for _, p := range []Reading{reading(1, 6), other} {
		if next, event, err := s.Apply(p); next != s || event != nil || err != nil {
			t.Fatal("unexpected state change")
		}
	}
	if next, event, err := s.Apply(reading(3, 6)); next != s || event != nil || !errors.Is(err, ErrGap) {
		t.Fatal("gap not detected")
	}
	missing := reading(2, 0)
	missing.Measurements = map[string]float64{"B": 6}
	if next, event, err := s.Apply(missing); err != nil || event != nil || next.Streak() != 0 || next.LastSequence() != 2 {
		t.Fatal("missing field must reset streak")
	}
}
