package domain

import (
	"math"
	"testing"
	"time"
)

func TestPlan(t *testing.T) {
	for _, bad := range []Plan{
		{0, 1, 1, "demo"}, {1, 0, 1, "demo"}, {1, math.NaN(), 1, "demo"}, {1, 2, -1, "demo"}, {1, 1, 1, "unknown"},
	} {
		if bad.Validate() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	p := Plan{1, 2, 0, "demo"}
	if err := p.Validate(); err != nil || p.Period() != 500*time.Millisecond {
		t.Fatal(err)
	}
	for i := 1; i <= 44; i++ {
		want := 6
		if i == 11 || i == 33 {
			want = 7
		}
		if i == 12 || i == 34 {
			want = 5
		}
		if got := p.Value(i); got != want {
			t.Fatalf("step %d: %d", i, got)
		}
	}
	p.Mode = "random"
	for i := range 100 {
		if v := p.Value(i); v < 0 || v > 10 {
			t.Fatal(v)
		}
	}
}
