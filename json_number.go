package spi

import (
	"math"
	"strconv"
	"strings"
)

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
// literal is rewritten with its first significant digit before the point,
// where the exponent is the magnitude of the value; the rewriting scans the
// literal once, so the reading takes time linear in its length.
func JSONNumberFloat64(literal string) float64 {
	if len(literal) <= directReadLength {
		x, _ := strconv.ParseFloat(literal, 64)
		return x
	}
	return readLongNumber(literal)
}

// directReadLength is the length up to which strconv.ParseFloat reads a JSON
// number literal as JSONNumberFloat64 defines it.
const directReadLength = 1000

// magnitudeBound bounds the decimal exponent handed to strconv.ParseFloat. A
// value whose first significant digit is 10^400 is beyond float64, and one
// whose first significant digit is 10^-400 is nearer to 0 than to the smallest
// subnormal, so every exponent beyond the bound reads as the bound does.
const magnitudeBound = 400

// exponentCap is where reading a written exponent stops growing it: it is far
// beyond magnitudeBound plus the length of any literal, so a larger exponent
// reads as this one does.
const exponentCap = 1 << 53

// readLongNumber reads a JSON number literal of any length as
// JSONNumberFloat64 defines it, in time linear in its length.
func readLongNumber(literal string) float64 {
	s, sign := literal, ""
	if s != "" && (s[0] == '-' || s[0] == '+') {
		if s[0] == '-' {
			sign = "-"
		}
		s = s[1:]
	}
	intEnd := digitRun(s, 0)
	integer, rest := s[:intEnd], s[intEnd:]
	fraction := ""
	if rest != "" && rest[0] == '.' {
		end := digitRun(rest, 1)
		fraction, rest = rest[1:end], rest[end:]
	}
	var exponent int64
	if rest != "" && (rest[0] == 'e' || rest[0] == 'E') {
		rest = rest[1:]
		negative := rest != "" && rest[0] == '-'
		if rest != "" && (rest[0] == '-' || rest[0] == '+') {
			rest = rest[1:]
		}
		end := digitRun(rest, 0)
		for _, c := range rest[:end] {
			if exponent < exponentCap {
				exponent = exponent*10 + int64(c-'0')
			}
		}
		if negative {
			exponent = -exponent
		}
		rest = rest[end:]
	}
	if rest != "" || integer == "" && fraction == "" {
		// Not a JSON number: the value is unspecified.
		x, _ := strconv.ParseFloat(literal, 64)
		return x
	}

	// The first significant digit, and the power of ten it stands for.
	var lead byte
	var tail1, tail2 string
	var magnitude int64
	if k := strings.IndexFunc(integer, isNonZeroDigit); k >= 0 {
		lead, tail1, tail2 = integer[k], integer[k+1:], fraction
		magnitude = int64(len(integer)-1-k) + exponent
	} else if k := strings.IndexFunc(fraction, isNonZeroDigit); k >= 0 {
		lead, tail1 = fraction[k], fraction[k+1:]
		magnitude = -int64(k+1) + exponent
	} else {
		return math.Copysign(0, signOf(sign))
	}
	magnitude = max(-magnitudeBound, min(magnitudeBound, magnitude))

	var b strings.Builder
	b.Grow(len(sign) + 2 + len(tail1) + len(tail2) + 5)
	b.WriteString(sign)
	b.WriteByte(lead)
	b.WriteByte('.')
	b.WriteString(tail1)
	b.WriteString(tail2)
	b.WriteByte('e')
	b.WriteString(strconv.FormatInt(magnitude, 10))
	// The only error is a value out of range, which comes with its infinity.
	x, _ := strconv.ParseFloat(b.String(), 64)
	return x
}

// digitRun is the end of the run of ASCII digits in s from start.
func digitRun(s string, start int) int {
	i := start
	for i < len(s) && '0' <= s[i] && s[i] <= '9' {
		i++
	}
	return i
}

func isNonZeroDigit(r rune) bool { return '1' <= r && r <= '9' }

func signOf(sign string) float64 {
	if sign == "-" {
		return -1
	}
	return 1
}
