package spi

// NumericLimits is the range of numbers a storage backend's numeric type can
// hold: the most digits before and after the decimal point.
type NumericLimits struct {
	IntegerDigits, FractionDigits int
}

// NumericOutcome is how a numeric condition is decided within a
// [NumericLimits].
type NumericOutcome int

const (
	NumericCompare NumericOutcome = iota // compare with Op and Value
	NumericAlways                        // true for every admitted present number
	NumericNever                         // false for every number
)

// LimitedCondition is a numeric condition whose operand is within a
// [NumericLimits]. Op and Value are meaningful for NumericCompare only.
type LimitedCondition struct {
	Outcome NumericOutcome
	Op      FilterOp
	Value   Decimal
}

// LimitNumericCondition rewrites the condition "x op v" so that its operand
// fits lim, with the same answer for every number x within lim. A backend
// whose numeric type has limits refuses to read an operand beyond them, yet
// such an operand is valid and has an answer. It serves one
// [NumericSubCondition], or one side of a [NumericRange] (FilterGt or FilterGte
// with Lo, FilterLt or FilterLte with Hi).
//
// op is one of the six comparison ops, or FilterNotNull as a
// [NumericSubCondition] with NotNull set carries it: that condition has no
// operand, so the outcome is NumericAlways and v is ignored. The rewrite relies
// on every stored number being within lim; the caller guarantees that.
//
//   - An operand with more fractional digits than lim equals no stored number.
//     For an ordering op it is replaced by its neighbour at lim's scale: the
//     floor for > and <=, the ceiling for < and >=. No stored number lies
//     between the two, and the replacement itself falls on the side the operand
//     puts it.
//   - An operand with more digits before the point than lim, also after that
//     replacement, is beyond every stored number, so its sign decides.
//
// Value has its trailing zeros stripped, so [Decimal.ExponentString] writes it
// with a scale within lim.
func LimitNumericCondition(op FilterOp, v Decimal, lim NumericLimits) LimitedCondition {
	if op == FilterNotNull {
		return decidedCondition(true)
	}
	v = v.StripTrailingZeros()
	if int64(v.Scale()) > int64(lim.FractionDigits) {
		if !isComparingOp(op) {
			return decidedCondition(cmpResult(-1, op)) // unequal, on either side
		}
		v = v.roundToScale(int32(lim.FractionDigits), roundingModeFor(op)).StripTrailingZeros()
	}
	// Precision minus scale is the number of digits before the point, so the
	// value is never written out, however large its exponent.
	if !v.IsZero() && int64(v.Precision())-int64(v.Scale()) > int64(lim.IntegerDigits) {
		return decidedCondition(cmpResult(-v.Sign(), op)) // x is below a positive v, above a negative one
	}
	return LimitedCondition{Outcome: NumericCompare, Op: op, Value: v}
}

func decidedCondition(answer bool) LimitedCondition {
	if answer {
		return LimitedCondition{Outcome: NumericAlways}
	}
	return LimitedCondition{Outcome: NumericNever}
}
