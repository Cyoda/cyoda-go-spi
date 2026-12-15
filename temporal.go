package spi

import "time"

// ParseZonedInstant parses an RFC3339 timestamp with a mandatory offset (Z or
// ±hh:mm) to its instant, in UTC, at full precision: every fractional digit
// written, to the nanosecond, is kept. Returns ok=false for any input that is
// not full RFC3339 with an explicit offset. The mandatory offset makes the
// value an absolute instant.
func ParseZonedInstant(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// CompareTemporal is the single per-operator date and time decision for the
// single-sided comparison ops: it reports whether stored op cmp holds, at full
// precision. stored and cmp are two values of one type ([TemporalValue.At]).
// Range ops (BETWEEN / BETWEEN_INCLUSIVE) do not route through this helper —
// eval_leaf.go's range path handles them.
func CompareTemporal(op FilterOp, stored, cmp time.Time) bool {
	return cmpResult(stored.Compare(cmp), op)
}
