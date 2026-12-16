package main

import (
	"math"
	"slices"

	"github.com/aclements/go-moremath/stats"
)

// Summary describes a sample of measurements.
type Summary struct {
	N                 int
	Mean, Median, SD  float64
	Min, Max, P95     float64
	CILow, CIHigh     float64 // 95% confidence interval of the mean
	RelativeSDPercent float64 // SD as a percentage of the mean
}

func summarize(xs []float64) Summary {
	s := Summary{N: len(xs)}
	if len(xs) == 0 {
		return s
	}
	sorted := slices.Clone(xs)
	slices.Sort(sorted)
	s.Min, s.Max = sorted[0], sorted[len(sorted)-1]
	s.Median = quantile(sorted, 0.5)
	s.P95 = quantile(sorted, 0.95)
	s.Mean = stats.Mean(xs)
	if len(xs) > 1 {
		s.SD = stats.StdDev(xs)
		// t quantile for a two-sided 95% interval with n-1 degrees of freedom.
		t := tQuantile(0.975, float64(len(xs)-1))
		half := t * s.SD / math.Sqrt(float64(len(xs)))
		s.CILow, s.CIHigh = s.Mean-half, s.Mean+half
	} else {
		s.CILow, s.CIHigh = s.Mean, s.Mean
	}
	if s.Mean != 0 {
		s.RelativeSDPercent = 100 * s.SD / s.Mean
	}
	return s
}

// tQuantile inverts Student's t CDF with v degrees of freedom by bisection.
func tQuantile(p, v float64) float64 {
	dist := stats.TDist{V: v}
	lo, hi := -1e3, 1e3
	for range 200 {
		mid := (lo + hi) / 2
		if dist.CDF(mid) < p {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

// quantile interpolates linearly between the closest ranks of sorted.
func quantile(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo] + (sorted[hi]-sorted[lo])*(pos-float64(lo))
}

// Comparison is head against base for one measurement.
type Comparison struct {
	Base, Head Summary
	// Delta is head's median minus base's; Percent is relative to base.
	Delta, Percent float64
	// P is Welch's two-sided t-test p-value, or -1 when either side has
	// fewer than two values.
	P float64
}

func compareSamples(base, head []float64) Comparison {
	c := Comparison{Base: summarize(base), Head: summarize(head), P: -1}
	c.Delta = c.Head.Median - c.Base.Median
	if c.Base.Median != 0 {
		c.Percent = 100 * c.Delta / c.Base.Median
	}
	if len(base) > 1 && len(head) > 1 {
		r, err := stats.TwoSampleWelchTTest(stats.Sample{Xs: base}, stats.Sample{Xs: head}, stats.LocationDiffers)
		if err == nil && !math.IsNaN(r.P) {
			c.P = r.P
		} else if c.Base.SD == 0 && c.Head.SD == 0 {
			// Two constant samples: equal means are no difference at all,
			// different ones are as certain as it gets.
			c.P = 1
			if c.Base.Mean != c.Head.Mean {
				c.P = 0
			}
		}
	}
	return c
}

// Significant reports whether the difference is unlikely to be noise.
func (c Comparison) Significant() bool { return c.P >= 0 && c.P < 0.05 }
