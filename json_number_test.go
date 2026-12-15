package spi_test

import (
	"math"
	"strings"
	"testing"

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
