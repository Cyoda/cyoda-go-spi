package spi

import (
	"testing"
	"time"
)

func TestCompareTemporal(t *testing.T) {
	// op, stored, cmp -> want. Range ops (BETWEEN) do not route through
	// CompareTemporal — eval_leaf.go's range path handles them.
	base := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	later := base.Add(time.Nanosecond)
	cases := []struct {
		op          FilterOp
		stored, cmp time.Time
		want        bool
	}{
		{FilterEq, base, base, true},
		{FilterEq, base, later, false},
		{FilterNe, base, base, false},
		{FilterNe, base, later, true},
		{FilterGt, later, base, true},
		{FilterGt, base, base, false},
		{FilterGte, base, base, true},
		{FilterGte, base, later, false},
		{FilterLt, base, later, true},
		{FilterLt, base, base, false},
		{FilterLte, base, base, true},
		{FilterLte, later, base, false},
		// One instant in two zones is one value.
		{FilterEq, base, base.In(time.FixedZone("+01:00", 3600)), true},
	}
	for i, tc := range cases {
		if got := CompareTemporal(tc.op, tc.stored, tc.cmp); got != tc.want {
			t.Errorf("case %d: CompareTemporal(%v, %v, %v) = %v want %v", i, tc.op, tc.stored, tc.cmp, got, tc.want)
		}
	}
}
