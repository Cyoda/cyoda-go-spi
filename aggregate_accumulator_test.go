package spi_test

import (
	"math"
	"math/big"
	"math/rand"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
)

// trueAggregate is op over xs computed in 512-bit binary floating point and
// rounded to float64 once: ±Inf when the result is beyond float64, the
// nearest float64 otherwise.
func trueAggregate(op spi.AggregateOp, xs []float64) float64 {
	const prec = 512
	nf := func(x float64) *big.Float { return new(big.Float).SetPrec(prec).SetFloat64(x) }
	sum := nf(0)
	for _, x := range xs {
		sum.Add(sum, nf(x))
	}
	mean := new(big.Float).SetPrec(prec).Quo(sum, nf(float64(len(xs))))
	var out *big.Float
	switch op {
	case spi.AggSum:
		out = sum
	case spi.AggAvg:
		out = mean
	case spi.AggMin, spi.AggMax:
		m := xs[0]
		for _, x := range xs[1:] {
			if (op == spi.AggMin && x < m) || (op == spi.AggMax && x > m) {
				m = x
			}
		}
		return m
	case spi.AggStdev:
		ss := nf(0)
		for _, x := range xs {
			d := new(big.Float).SetPrec(prec).Sub(nf(x), mean)
			ss.Add(ss, d.Mul(d, d))
		}
		ss.Quo(ss, nf(float64(len(xs)-1)))
		out = ss.Sqrt(ss)
	}
	f, _ := out.Float64()
	return f
}

// observeAll feeds xs to an accumulator for op and returns its result.
func observeAll(op spi.AggregateOp, xs []float64) (float64, bool) {
	a := spi.NewAggregateAccumulator(op)
	for _, x := range xs {
		a.Observe(x)
	}
	return a.Result()
}

func TestAggregateAccumulator_WelfordStdev(t *testing.T) {
	got, ok := observeAll(spi.AggStdev, []float64{50.0, 50.5, 49.5, 50.2, 49.8})
	if !ok {
		t.Fatalf("expected ok result")
	}
	// Hand-computation: mean = 50.0; squared deviations 0, 0.25, 0.25, 0.04,
	// 0.04 sum to 0.58; sample variance = 0.58/(5-1) = 0.145; sample stdev =
	// sqrt(0.145) = 0.380788655293...
	want := 0.38078865529319543
	if math.Abs(got-want)/want > 1e-9 {
		t.Fatalf("stdev got %.12f, want ~%.12f", got, want)
	}
}

// Every op over no samples, and stdev over one, has no result.
func TestAggregateAccumulator_NoResultWithoutSamples(t *testing.T) {
	for _, op := range []spi.AggregateOp{spi.AggSum, spi.AggAvg, spi.AggMin, spi.AggMax, spi.AggStdev} {
		if _, ok := observeAll(op, nil); ok {
			t.Errorf("%s of no samples has a result", op)
		}
	}
	if _, ok := observeAll(spi.AggStdev, []float64{42}); ok {
		t.Error("stdev of one sample has a result")
	}
	if got, ok := observeAll(spi.AggSum, []float64{42}); !ok || got != 42 {
		t.Errorf("sum of 42 = %v, %v; want 42", got, ok)
	}
}

// A sample that is not a finite number is not observed.
func TestAggregateAccumulator_SkipsNonFiniteSamples(t *testing.T) {
	got, ok := observeAll(spi.AggAvg, []float64{2, math.Inf(1), math.NaN(), 4, math.Inf(-1)})
	if !ok || got != 3 {
		t.Errorf("avg = %v, %v; want 3 over the finite samples", got, ok)
	}
	if _, ok := observeAll(spi.AggSum, []float64{math.NaN()}); ok {
		t.Error("sum of NaN alone has a result")
	}
}

// The Welford recurrence stays stable at production-scale sample counts:
// 1M draws from N(50, 4) converge to stdev 2.0 within statistical noise.
// 5e-3 relative error is about 5σ of the sample-stdev estimator at this N.
// The seed is fixed, so the test is deterministic.
func TestAggregateAccumulator_WelfordStability_OneMillionSamples(t *testing.T) {
	if testing.Short() {
		t.Skip("scale test; -short skips")
	}
	a := spi.NewAggregateAccumulator(spi.AggStdev)
	rng := rand.New(rand.NewSource(20260614))
	for i := 0; i < 1_000_000; i++ {
		a.Observe(rng.NormFloat64()*2 + 50)
	}
	got, ok := a.Result()
	if !ok {
		t.Fatalf("expected ok result")
	}
	if relErr := math.Abs(got-2) / 2; relErr > 0.005 {
		t.Fatalf("stdev=%.6f want 2 (rel err %.4e > 5e-3)", got, relErr)
	}
}

// An aggregate is finite whenever its true value is: an intermediate value
// beyond float64 — a sum on the way to an average, a square in the standard
// deviation — or below its smallest normal number does not decide the answer.
// Only a result beyond float64 is infinite.
func TestAggregateAccumulator_ResultsAtFloat64Limits(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   spi.AggregateOp
		xs   []float64
	}{
		{"stdev of large values", spi.AggStdev, []float64{1e300, 2e300}},
		{"stdev of small values", spi.AggStdev, []float64{1e-300, 2e-300}},
		{"stdev of values of both signs at the limit", spi.AggStdev, []float64{-1e308, 1e308}},
		{"stdev of subnormal values", spi.AggStdev, []float64{5e-324, 1e-323, 1.5e-323}},
		{"avg of large values", spi.AggAvg, []float64{1e308, 1e308}},
		{"avg of values of both signs at the limit", spi.AggAvg, []float64{-1e308, -1e308, 1e308}},
		{"sum that comes back within range", spi.AggSum, []float64{1e308, 1e308, -1e308}},
		{"stdev after a cancelling sum", spi.AggStdev, []float64{1e308, 1e308, -1e308}},
		{"ordinary stdev", spi.AggStdev, []float64{50.0, 50.5, 49.5, 50.2, 49.8}},
		{"large value after small ones", spi.AggStdev, []float64{1e-300, 2e-300, 1e300}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := trueAggregate(tc.op, tc.xs)
			got, ok := observeAll(tc.op, tc.xs)
			if !ok {
				t.Fatalf("no result")
			}
			if math.IsInf(got, 0) || math.IsNaN(got) || math.Abs(got-want) > 1e-12*math.Abs(want) {
				t.Errorf("%s of %v = %v, want %v", tc.op, tc.xs, got, want)
			}
		})
	}
}

// A sample more than a factor of 2^1021 below the largest magnitude loses its
// digits, as it does beside the largest one in any float64 sum: the sum of
// 1e300, -1e300, 1e-300 and 2e-300 is 0, though plain float64 addition in this
// order gives 3e-300. Both are within the rounding of the largest sample.
func TestAggregateAccumulator_SampleFarBelowLargestLosesDigits(t *testing.T) {
	xs := []float64{1e300, -1e300, 1e-300, 2e-300}
	got, _ := observeAll(spi.AggSum, xs)
	if got != 0 {
		t.Errorf("sum of %v = %v, want 0", xs, got)
	}
	if math.Abs(got-trueAggregate(spi.AggSum, xs)) > 0x1p-52*1e300 {
		t.Errorf("sum of %v = %v, not within the rounding of 1e300", xs, got)
	}
}

// A result beyond float64 is infinite.
func TestAggregateAccumulator_ResultBeyondFloat64IsInfinite(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   spi.AggregateOp
		xs   []float64
	}{
		{"sum", spi.AggSum, []float64{1e308, 1e308}},
		{"stdev", spi.AggStdev, []float64{-1.7e308, 1.7e308}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if want := trueAggregate(tc.op, tc.xs); !math.IsInf(want, 1) {
				t.Fatalf("oracle: %v is not beyond float64", want)
			}
			if got, _ := observeAll(tc.op, tc.xs); !math.IsInf(got, 1) {
				t.Errorf("%s of %v = %v, want +Inf", tc.op, tc.xs, got)
			}
		})
	}
}

// FuzzAggregateAccumulator_FiniteWhenTrueResultIs: for any finite samples,
// every aggregate is finite when its true value is, and within 4e-13 of the
// largest sample's magnitude of it (about 1800 units in that sample's last
// place).
func FuzzAggregateAccumulator_FiniteWhenTrueResultIs(f *testing.F) {
	f.Add(1e300, 2e300, 3e300)
	f.Add(1e-300, 2e-300, -1e-300)
	f.Add(1e308, 1e308, -1e308)
	f.Add(-1.7e308, 0.0, 1.7e308)
	f.Add(5e-324, 0.0, 1e300)
	f.Fuzz(func(t *testing.T, x, y, z float64) {
		xs := []float64{x, y, z}
		maxAbs := 0.0
		for _, v := range xs {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Skip()
			}
			maxAbs = math.Max(maxAbs, math.Abs(v))
		}
		for _, op := range []spi.AggregateOp{spi.AggSum, spi.AggAvg, spi.AggMin, spi.AggMax, spi.AggStdev} {
			want := trueAggregate(op, xs)
			got, _ := observeAll(op, xs)
			if math.IsInf(want, 0) {
				continue
			}
			if math.IsInf(got, 0) || math.IsNaN(got) {
				// Within a rounding of the largest float64 the computed value
				// may overflow.
				if math.Abs(want) > math.MaxFloat64*(1-1e-12) {
					continue
				}
				t.Fatalf("%s of %v = %v, want %v", op, xs, got, want)
			}
			if math.Abs(got-want) > 4e-13*maxAbs {
				t.Fatalf("%s of %v = %v, want %v (max |x| %v)", op, xs, got, want, maxAbs)
			}
		}
	})
}
