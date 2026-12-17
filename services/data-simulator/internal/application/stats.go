package application

import (
	"maps"
	"slices"
	"time"
)

type Summary struct {
	Sent, Accepted, Failed, Retries int
	Seconds, AcceptedPerSecond      float64
	P50ms, P95ms, P99ms             int64
	MaxMs                           float64
}

type counters struct {
	Summary
	// Millisecond upper bounds for successful sends, including retries and slot wait.
	buckets map[int64]int
}

func (c *counters) record(o outcome) {
	c.Sent++
	c.Retries += max(0, o.attempts-1)
	if o.err != nil {
		c.Failed++
		return
	}
	c.Accepted++
	c.MaxMs = max(c.MaxMs, float64(o.elapsed)/float64(time.Millisecond))
	if c.buckets == nil {
		c.buckets = make(map[int64]int)
	}
	c.buckets[(o.elapsed+time.Millisecond-1).Milliseconds()]++
}

func (c *counters) summary(elapsed time.Duration) Summary {
	c.Seconds = elapsed.Seconds()
	if elapsed > 0 {
		c.AcceptedPerSecond = float64(c.Accepted) / c.Seconds
	}
	c.P50ms = c.percentile(50)
	c.P95ms = c.percentile(95)
	c.P99ms = c.percentile(99)
	return c.Summary
}

func (c *counters) percentile(p int) int64 {
	rank := (c.Accepted*p + 99) / 100
	if rank == 0 {
		return 0
	}
	for _, ms := range slices.Sorted(maps.Keys(c.buckets)) {
		rank -= c.buckets[ms]
		if rank <= 0 {
			return ms
		}
	}
	return 0
}
