package spi_test

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	spi "github.com/cyoda/cyoda-go-spi"
)

func TestJSONNumberFloat64(t *testing.T) {
	zeros := strings.Repeat("0", 10000)
	manyZeros := strings.Repeat("0", 100000)
	for _, tc := range []struct {
		name, literal string
		want          float64
	}{
		{"integer", "42", 42},
		{"negative fraction", "-0.5", -0.5},
		{"exponent", "12e1", 120},
		{"capital exponent with sign", "1.5E+2", 150},
		{"negative zero", "-0", math.Copysign(0, -1)},
		{"nearest of a long fraction", "0.1000000000000000055511151231257827", 0.1},
		{"largest finite", "1.7976931348623157e308", math.MaxFloat64},
		{"next to the limit, below", "1.79769313486231580793e308", math.MaxFloat64},
		{"next to the limit, above", "1.79769313486231580794e308", math.Inf(1)},
		{"beyond float64, negative", "-1e400", math.Inf(-1)},
		{"subnormal", "1e-320", 1e-320},
		{"nearer to the smallest subnormal than to 0", "3e-324", 5e-324},
		{"nearer to 0 than to the smallest subnormal", "2.4e-324", 0},
		{"below the smallest subnormal", "1e-400", 0},
		{"below the smallest subnormal, negative", "-1e-400", math.Copysign(0, -1)},
		// strconv.ParseFloat reads at most five digits of a written exponent.
		{"exponent cancelled by a long coefficient", "0." + zeros + "1e10005", 1e4},
		{"six-digit exponent cancelled by a long coefficient", "0." + manyZeros + "1e100005", 1e4},
		{"six-digit negative exponent cancelled by a long coefficient", "1" + manyZeros + "e-100003", 0.001},
		{"long fraction, small exponent", "1." + zeros + "1e-100", 1e-100},
		{"long integer, large negative exponent", "1" + zeros + "e-10003", 0.001},
		{"long coefficient, exponent beyond float64", "0." + zeros + "1e100000", math.Inf(1)},
		{"long coefficient, exponent below float64", "1" + zeros + "e-100000", 0},
		{"long coefficient, negative, beyond float64", "-0." + zeros + "1e100000", math.Inf(-1)},
		{"long zero", "0." + zeros + "e100000", 0},
		{"exponent beyond a decimal's scale", "1." + zeros + "1e99999999999", math.Inf(1)},
		{"exponent below a decimal's scale", "1." + zeros + "1e-99999999999", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := spi.JSONNumberFloat64(tc.literal)
			if got != tc.want || math.Signbit(got) != math.Signbit(tc.want) {
				t.Errorf("JSONNumberFloat64 = %v (sign bit %v), want %v (sign bit %v)",
					got, math.Signbit(got), tc.want, math.Signbit(tc.want))
			}
		})
	}
}

// fastest is the shortest of n runs of f.
func fastest(n int, f func()) time.Duration {
	best := time.Duration(math.MaxInt64)
	for range n {
		start := time.Now() // realtime: a measured duration
		f()
		best = min(best, time.Since(start))
	}
	return best
}

// A stored literal is read in time linear in its length, as strconv.ParseFloat
// reads it: the grouped-statistics tally reads every stored number of every
// entity it visits. 147,000 digits is about the longest coefficient a stored
// document can hold.
func TestJSONNumberFloat64_LongLiteralCostsAsMuchAsParseFloat(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	for _, digits := range []int{147_000, 1_000_000} {
		var b strings.Builder
		b.WriteString("0.")
		for range digits {
			b.WriteByte(byte('0' + rng.IntN(10)))
		}
		b.WriteString("e5")
		lit := b.String()
		parse := fastest(3, func() { _, _ = strconv.ParseFloat(lit, 64) })
		read := fastest(3, func() { _ = spi.JSONNumberFloat64(lit) })
		// The bound leaves room for a copy of the literal and for a slow run;
		// a reading that grows with the square of the length is far above it.
		if read > 10*parse+time.Millisecond {
			t.Errorf("%d digits: JSONNumberFloat64 took %v, strconv.ParseFloat %v", digits, read, parse)
		}
		t.Logf("%d digits: JSONNumberFloat64 %v, strconv.ParseFloat %v", digits, read, parse)
	}
}

// bigNumberReading is the reading through a big-number coefficient that
// JSONNumberFloat64 replaces, kept as the oracle: correct, and quadratic in
// the length of the literal.
func bigNumberReading(literal string) float64 {
	if len(literal) <= 1000 {
		x, _ := strconv.ParseFloat(literal, 64)
		return x
	}
	d, err := spi.ParseDecimal(literal)
	if err != nil || d.IsZero() {
		x, _ := strconv.ParseFloat(literal, 64)
		return x
	}
	sign, digits := "", d.Unscaled().String()
	if digits[0] == '-' {
		sign, digits = "-", digits[1:]
	}
	exponent := int64(len(digits)) - 1 - int64(d.Scale())
	x, _ := strconv.ParseFloat(sign+digits[:1]+"."+digits[1:]+"e"+strconv.FormatInt(exponent, 10), 64)
	return x
}

// numberLiteral writes a JSON number literal from its parts: digits keeps only
// its ASCII digits, an empty integer part is 0, and an exponent of 0 is not
// written.
func numberLiteral(negative bool, leadingZeros int, integer, fraction string, exponent int64) string {
	keep := func(s string) string {
		return strings.Map(func(r rune) rune {
			if '0' <= r && r <= '9' {
				return r
			}
			return -1
		}, s)
	}
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	integer = strings.TrimLeft(keep(integer), "0")
	if integer == "" {
		integer = "0"
	}
	b.WriteString(integer)
	if fraction = keep(fraction); fraction != "" || leadingZeros > 0 {
		b.WriteByte('.')
		b.WriteString(strings.Repeat("0", leadingZeros))
		b.WriteString(fraction)
		if fraction == "" {
			b.WriteByte('0')
		}
	}
	if exponent != 0 {
		b.WriteString("e" + strconv.FormatInt(exponent, 10))
	}
	return b.String()
}

func requireSameReading(t *testing.T, literal string) {
	t.Helper()
	got, want := spi.JSONNumberFloat64(literal), bigNumberReading(literal)
	if got != want || math.Signbit(got) != math.Signbit(want) {
		t.Fatalf("JSONNumberFloat64(%.80s… %d characters) = %v, the big-number reading %v", literal, len(literal), got, want)
	}
}

// randomDigits are n digits, mostly random, sometimes a run of one digit.
func randomDigits(rng *rand.Rand, n int) string {
	b := make([]byte, n)
	run := byte('0' + rng.IntN(10))
	for i := range b {
		if rng.IntN(4) == 0 {
			b[i] = run
		} else {
			b[i] = byte('0' + rng.IntN(10))
		}
	}
	return string(b)
}

// The linear reading agrees with the big-number reading on random literals of
// both lengths: long and short coefficients, leading zeros, long fractions,
// and exponents near float64's limits, near the cancellation of a long
// coefficient and beyond any of them, of either sign.
func TestJSONNumberFloat64_AgreesWithBigNumberReading(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	for range 4000 {
		integer := randomDigits(rng, []int{0, 1, 20, 400, 1500}[rng.IntN(5)])
		fraction := randomDigits(rng, []int{0, 1, 30, 900, 2500}[rng.IntN(5)])
		leadingZeros := []int{0, 0, 5, 320, 1200}[rng.IntN(5)]
		length := int64(len(integer) + len(fraction) + leadingZeros)
		var exponent int64
		switch rng.IntN(6) {
		case 0:
		case 1:
			exponent = rng.Int64N(700) - 350
		case 2: // the value near float64's largest or smallest numbers
			exponent = []int64{308, -308, -324, -323}[rng.IntN(4)] - int64(len(integer)) + rng.Int64N(5) - 2
		case 3: // cancelling the leading zeros or the integer digits
			exponent = length*([]int64{1, -1}[rng.IntN(2)]) + rng.Int64N(700) - 350
		case 4:
			exponent = rng.Int64N(200_000) - 100_000
		default:
			exponent = rng.Int64N(1<<62) - 1<<61
		}
		requireSameReading(t, numberLiteral(rng.IntN(2) == 0, leadingZeros, integer, fraction, exponent))
	}
}

func FuzzJSONNumberFloat64_AgreesWithBigNumberReading(f *testing.F) {
	f.Add(false, uint16(0), "1", "5", int64(2))
	f.Add(true, uint16(1100), "", "17", int64(1105))
	f.Add(false, uint16(0), strings.Repeat("9", 1100), "", int64(-1400))
	f.Add(false, uint16(1200), "", "3", int64(-100))
	f.Add(false, uint16(0), "17976931348623158", strings.Repeat("0", 1000), int64(292))
	f.Add(true, uint16(0), "2", strings.Repeat("4", 1000), int64(-325))
	f.Add(false, uint16(0), "1", strings.Repeat("0", 1000), int64(-99999999999))
	f.Fuzz(func(t *testing.T, negative bool, leadingZeros uint16, integer, fraction string, exponent int64) {
		requireSameReading(t, numberLiteral(negative, int(leadingZeros%3000), integer, fraction, exponent))
	})
}
