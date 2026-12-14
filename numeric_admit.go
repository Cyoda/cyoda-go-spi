package spi

// AdmitsNumeric reports whether a field declaring t can hold the value v.
//
// This is the single definition of numeric admission. Ingestion asks it to
// decide whether a write changes the model; the search kernel asks it to
// decide whether a stored value belongs to the declared type. Two copies
// would be two things that can disagree, which is the defect this predicate
// exists to remove.
//
// It is deliberately NOT "is v inside t's range". Admission must agree with
// what search can find, and for DOUBLE the operand bucket drops the EQUALS
// branch entirely for a value that exceeds 15 significant digits or a scale
// of 292 (see produceDecimalInRange / isDoubleBucketPrecise) — so a value
// admitted on range alone would be stored where EQUALS could never find it
// and NOT_EQUAL would wrongly match it. The integer family needs wholeness on
// top of its bounds for the same reason: foldToInt drops the whole family for
// a fractional operand, and UNBOUND_INTEGER has no bound to hide behind.
//
// The precision bound is also the mantissa argument stated as a value test
// rather than a label test: a decimal of at most 15 significant digits
// round-trips uniquely through a binary64 double, which is exactly what the
// DOUBLE bucket's findability and the lossless float8 pushdown need.
// 2147483648 (10 digits) is inside that bound; 9007199254740993 (16) is
// not — without condemning the 10-digit value by association with its LONG
// label. This is not "precision <= 15 excludes exactly the values above
// 2^53": the predicate works on stripped precision, so a value like 1e16
// strips to precision 1 and is admitted despite being past 2^53 — the bound
// is on significant digits, not on magnitude.
//
// The rule itself is data, [NumericAdmissionOf], so that a storage plugin can
// render the same rule in its query language.
//
// A non-numeric t is never admitted; callers route by JSON kind first.
func AdmitsNumeric(t DataType, v Decimal) bool {
	a, ok := NumericAdmissionOf(t)
	return ok && a.Admits(v)
}

// NumericAdmission is the admission rule of one numeric type as data: a value
// is admitted when it passes every test the fields state. "After stripping"
// means after removing the trailing zeros of the coefficient, so the answer
// depends on the value and not on how it is written.
type NumericAdmission struct {
	Whole     bool // no fractional part
	Bounded   bool
	Min, Max  Decimal // inclusive, meaningful when Bounded; not always symmetric
	MaxDigits int     // significant digits after stripping; 0: no limit
	MaxScale  int     // scale after stripping; meaningful when MaxDigits > 0
}

// numericAdmissions holds the rule of every numeric type.
var numericAdmissions = map[DataType]NumericAdmission{
	Integer:    {Whole: true, Bounded: true, Min: intBoundInteger32Min, Max: intBoundInteger32Max},
	Long:       {Whole: true, Bounded: true, Min: intBoundLong64Min, Max: intBoundLong64Max},
	BigInteger: {Whole: true, Bounded: true, Min: intBound128Min, Max: intBound128Max},
	// No bound, but foldToInt still drops a fractional value.
	UnboundInteger: {Whole: true},
	// Range and the bucket's precision test; both are load-bearing, see
	// AdmitsNumeric.
	Double: {
		Bounded: true, Min: doubleBucketMax.neg(), Max: doubleBucketMax,
		MaxDigits: doubleMaxPrecision, MaxScale: doubleMaxAbsScale,
	},
	// Magnitude only. produceDecimalInRange documents the scale <= 18
	// restriction as a Trino storage constraint irrelevant to a search
	// condition, and emits a high-scale in-magnitude value verbatim.
	BigDecimal: {Bounded: true, Min: bd128Min, Max: bd128Max},
	// The lattice sink: no bound, no precision limit, emitted verbatim by
	// expandDecimalFamily.
	UnboundDecimal: {},
}

// NumericAdmissionOf returns the admission rule of t, or false when t is not a
// numeric type. Check the second result: the zero NumericAdmission admits
// every number.
func NumericAdmissionOf(t DataType) (NumericAdmission, bool) {
	a, ok := numericAdmissions[t]
	return a, ok
}

// Admits reports whether v passes every test of a.
func (a NumericAdmission) Admits(v Decimal) bool {
	stripped := v.StripTrailingZeros()
	if a.Whole && stripped.Scale() > 0 {
		return false
	}
	if a.Bounded && toRange(stripped, a.Min, a.Max) != inRangePos {
		return false
	}
	return a.MaxDigits == 0 ||
		(stripped.Precision() <= a.MaxDigits && int(stripped.Scale()) <= a.MaxScale)
}
