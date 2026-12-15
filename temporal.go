package spi

import "time"

// CompareTemporal is the single per-operator date and time decision for the
// single-sided comparison ops: it reports whether stored op cmp holds, at full
// precision. stored and cmp are two values of one type ([TemporalValue.At]).
// Range ops (BETWEEN / BETWEEN_INCLUSIVE) do not route through this helper —
// eval_leaf.go's range path handles them.
func CompareTemporal(op FilterOp, stored, cmp time.Time) bool {
	return cmpResult(stored.Compare(cmp), op)
}
