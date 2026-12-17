package spi

import "time"

// StoredInstantCondition restates the comparison of a stored instant with at
// for a column that holds the stored instant in whole units, such as
// time.Microsecond or time.Millisecond. The column compares with lower, a
// whole number of units, by lowerOp; that selects exactly the stored instants
// for which op at holds, so the leaf can be [LeafExact]. ok is false where no
// stored instant satisfies it: EQ with an operand between two units.
//
// An operand between two units equals neither, is after the lower one and
// before the upper one. So lower is at rounded down, before 1970 too, and
// lowerOp includes or excludes it as at does: GTE becomes GT, and LT becomes
// LTE.
//
// The column has to hold the instant [EntityMeta] returns, not a copy of it cut
// down to the unit: an instant finer than the column can be after at where its
// copy is not after lower.
//
// op is EQ, GT, GTE, LT or LTE, and unit divides a second. lower is in UTC.
func StoredInstantCondition(op FilterOp, at time.Time, unit time.Duration) (lowerOp FilterOp, lower time.Time, ok bool) {
	lower = at.Truncate(unit).UTC()
	if lower.Equal(at) {
		return op, lower, true
	}
	switch op {
	case FilterEq:
		return op, lower, false
	case FilterGte:
		op = FilterGt
	case FilterLt:
		op = FilterLte
	}
	return op, lower, true
}
