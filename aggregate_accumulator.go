package spi

import "math"

// AggregateAccumulator computes one AggregateOp over a stream of float64
// samples: sum, average, minimum, maximum, or the sample standard deviation
// (n-1 denominator) through Welford's recurrence. A storage plugin that
// aggregates in process and the engine's streaming tally use it alike, so the
// two answer the same value for the same samples.
//
// The running sum, mean and sum of squared deviations are kept in units of
// 2^exp, where 2^exp is above the magnitude of every sample seen, and scaled
// back by the result. A sum on the way to an average, or a square inside the
// standard deviation, that would leave float64 above or below therefore does
// not decide the answer: a result is infinite only when the result itself is
// beyond float64, and the standard deviation of very small samples is not
// lost to underflow.
//
// Scaling by a power of two is exact while the scaled value is a normal
// number, which holds for every non-zero sample within a factor of 2^1021 of
// the largest magnitude; while it holds and no plain intermediate leaves the
// normal range, the result is the one plain float64 arithmetic gives. A
// sample further below loses its digits, as it does beside the largest one in
// any float64 sum.
//
// The zero value is not usable; construct one with NewAggregateAccumulator.
type AggregateAccumulator struct {
	op   AggregateOp
	n    int64
	minV float64
	maxV float64

	scaled bool // true once a non-zero sample has set exp
	exp    int
	sum    float64 // sum of the samples / 2^exp
	mean   float64 // mean of the samples / 2^exp
	m2     float64 // sum of squared deviations from the mean / 2^(2·exp)
}

// NewAggregateAccumulator returns an accumulator for op with no samples.
func NewAggregateAccumulator(op AggregateOp) *AggregateAccumulator {
	return &AggregateAccumulator{op: op}
}

// Observe adds sample x. A sample that is not a finite number is not
// observed.
func (a *AggregateAccumulator) Observe(x float64) {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return
	}
	a.n++
	if a.n == 1 || x < a.minV {
		a.minV = x
	}
	if a.n == 1 || x > a.maxV {
		a.maxV = x
	}
	if x != 0 {
		if _, e := math.Frexp(x); !a.scaled || e > a.exp {
			// Re-express the running values in units of 2^e. Before the first
			// non-zero sample they are all zero.
			a.sum = math.Ldexp(a.sum, a.exp-e)
			a.mean = math.Ldexp(a.mean, a.exp-e)
			a.m2 = math.Ldexp(a.m2, 2*(a.exp-e))
			a.exp, a.scaled = e, true
		}
	}
	xs := math.Ldexp(x, -a.exp)
	a.sum += xs
	delta := xs - a.mean
	a.mean += delta / float64(a.n)
	a.m2 += delta * (xs - a.mean)
}

// Result returns the aggregate of the samples observed. ok is false when it
// has none: no samples, or fewer than two for the standard deviation, or an
// op this type does not know. The value is ±Inf only when the aggregate is
// beyond float64.
func (a *AggregateAccumulator) Result() (value float64, ok bool) {
	switch {
	case a.n == 0:
		return 0, false
	case a.op == AggSum:
		return math.Ldexp(a.sum, a.exp), true
	case a.op == AggAvg:
		return math.Ldexp(a.sum/float64(a.n), a.exp), true
	case a.op == AggMin:
		return a.minV, true
	case a.op == AggMax:
		return a.maxV, true
	case a.op == AggStdev && a.n >= 2:
		return math.Ldexp(math.Sqrt(a.m2/float64(a.n-1)), a.exp), true
	}
	return 0, false
}
