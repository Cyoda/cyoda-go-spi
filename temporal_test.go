package spi

import (
	"testing"
	"time"
)

func TestParseZonedInstant(t *testing.T) {
	utc := func(sec, nsec int) time.Time {
		return time.Date(2021, time.January, 1, 0, 0, sec, nsec, time.UTC)
	}
	cases := []struct {
		in   string
		want time.Time
		ok   bool
	}{
		{"2021-01-01T00:00:00Z", utc(0, 0), true},
		{"2021-01-01T00:00:00.000Z", utc(0, 0), true},         // same instant as above
		{"2021-01-01T01:00:00+01:00", utc(0, 0), true},        // = 00:00Z
		{"2021-01-01T00:00:00.5Z", utc(0, 500_000_000), true}, // sub-second kept
		{"2021-01-01T00:00:00.0009Z", utc(0, 900_000), true},  // sub-millisecond kept
		{"2021-01-01T00:00:00.000000001Z", utc(0, 1), true},   // to the nanosecond
		{"2021-01-01T00:00:00", time.Time{}, false},           // offset-less rejected
		{"2021-01-01", time.Time{}, false},                    // date-only rejected
		{"not-a-date", time.Time{}, false},
	}
	for _, c := range cases {
		got, ok := ParseZonedInstant(c.in)
		if ok != c.ok || !got.Equal(c.want) || (ok && got.Location() != time.UTC) {
			t.Errorf("ParseZonedInstant(%q) = (%v,%v), want (%v,%v) in UTC", c.in, got, ok, c.want, c.ok)
		}
	}
}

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
