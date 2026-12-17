package spi_test

import (
	"testing"
	"time"

	spi "github.com/cyoda/cyoda-go-spi"
)

// A column holds whole units. StoredInstantCondition's comparison with an
// operand selects exactly the stored instants that the operand's own
// comparison selects, whatever the unit, on both sides of 1970 and in the
// first and last year a date can have.
func TestStoredInstantCondition(t *testing.T) {
	ops := map[spi.FilterOp]func(stored, at time.Time) bool{
		spi.FilterEq:  func(s, at time.Time) bool { return s.Equal(at) },
		spi.FilterLt:  func(s, at time.Time) bool { return s.Before(at) },
		spi.FilterLte: func(s, at time.Time) bool { return !s.After(at) },
		spi.FilterGt:  func(s, at time.Time) bool { return s.After(at) },
		spi.FilterGte: func(s, at time.Time) bool { return !s.Before(at) },
	}
	for _, unit := range []time.Duration{time.Nanosecond, time.Microsecond, time.Millisecond, time.Second} {
		for _, base := range []time.Time{
			time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
			time.Date(1969, 12, 31, 23, 59, 59, 0, time.UTC),
			time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC).Add(-24 * time.Hour),
			time.Date(9999, 12, 31, 23, 59, 58, 0, time.UTC).Add(24 * time.Hour),
			time.Date(2024, 1, 1, 5, 30, 0, 0, time.FixedZone("", 19800)),
		} {
			for _, off := range []time.Duration{0, 1, unit / 2, unit - 1, unit, unit + 1} {
				at := base.Add(off)
				for op, holds := range ops {
					gotOp, gotAt, ok := spi.StoredInstantCondition(op, at, unit)
					if ok && !gotAt.Equal(gotAt.Truncate(unit)) {
						t.Errorf("%s %s in %s: the bound %s is no whole unit", op, at, unit, gotAt)
					}
					for n := time.Duration(-2); n <= 3; n++ {
						stored := base.Add(n * unit)
						got := ok && ops[gotOp](stored, gotAt)
						if want := holds(stored, at); got != want {
							t.Errorf("stored %s, %s %s in %s = %v (as %s %s, %v), want %v", stored, op, at, unit, got, gotOp, gotAt, ok, want)
						}
					}
				}
			}
		}
	}
}

// The bound is in UTC, and the condition stays as it is where the column can
// hold the operand.
func TestStoredInstantCondition_Bound(t *testing.T) {
	ten := time.Date(2024, 1, 15, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		op   spi.FilterOp
		at   time.Time
		unit time.Duration
		want spi.FilterOp
		ok   bool
	}{
		{spi.FilterLt, ten, time.Microsecond, spi.FilterLt, true},
		{spi.FilterGte, ten.In(time.FixedZone("", 3600)), time.Millisecond, spi.FilterGte, true},
		{spi.FilterLt, ten.Add(1), time.Microsecond, spi.FilterLte, true},
		{spi.FilterLte, ten.Add(1), time.Microsecond, spi.FilterLte, true},
		{spi.FilterGte, ten.Add(1), time.Microsecond, spi.FilterGt, true},
		{spi.FilterGt, ten.Add(time.Microsecond), time.Millisecond, spi.FilterGt, true},
		{spi.FilterEq, ten.Add(time.Microsecond), time.Millisecond, spi.FilterEq, false},
	} {
		op, at, ok := spi.StoredInstantCondition(tc.op, tc.at, tc.unit)
		if op != tc.want || ok != tc.ok || at != ten {
			t.Errorf("%s %s in %s = %s %s, %v; want %s %s, %v", tc.op, tc.at, tc.unit, op, at, ok, tc.want, ten, tc.ok)
		}
	}
}
