package spi

import "strconv"

// JSONNumberFloat64 is the float64 a JSON number literal stands for: the
// nearest float64 to its value (ties to even), infinite beyond float64's
// range, and zero, with the literal's sign, when the value is nearer to 0
// than to the smallest subnormal.
//
// It is the reading of a stored number that the engine's grouped-statistics
// tally uses, and every aggregate a storage plugin computes natively must
// agree with it: a number it reads as infinite is left out of an aggregate,
// and a native result that differs from the tally's for the same stored
// numbers is a defect. A plugin that converts an operand to float64 for its
// own query reads it the same way.
//
// literal is a JSON number as RFC 8259 writes it; any other string gives an
// unspecified value.
//
// strconv.ParseFloat reads every digit of the coefficient but at most five of
// a written exponent, so on its own it misreads a literal whose exponent is
// 100,000 or more in magnitude and whose long coefficient moves the value back
// towards float64's range: 0.<100,000 zeros>1e100005 reads as 0.1, not 1e4.
// Moving a value back by n decimal places takes a coefficient of about n
// characters, so a literal of up to directReadLength characters is beyond
// float64 whichever way its exponent is read, and is read as it is. A longer
// literal is rewritten with one digit before the point, where the exponent is
// the magnitude of the value and short enough to be read in full.
func JSONNumberFloat64(literal string) float64 {
	if len(literal) <= directReadLength {
		x, _ := strconv.ParseFloat(literal, 64)
		return x
	}
	d, err := ParseDecimal(literal)
	if err != nil || d.IsZero() {
		// An exponent beyond what a Decimal's scale holds is beyond what any
		// coefficient can move back; ParseFloat gives its infinity or zero.
		x, _ := strconv.ParseFloat(literal, 64)
		return x
	}
	sign, digits := "", d.Unscaled().String()
	if digits[0] == '-' {
		sign, digits = "-", digits[1:]
	}
	exponent := int64(len(digits)) - 1 - int64(d.Scale())
	// The only error is a value out of range, which comes with its infinity.
	x, _ := strconv.ParseFloat(sign+digits[:1]+"."+digits[1:]+"e"+strconv.FormatInt(exponent, 10), 64)
	return x
}

// directReadLength is the length up to which strconv.ParseFloat reads a JSON
// number literal as JSONNumberFloat64 defines it.
const directReadLength = 1000
