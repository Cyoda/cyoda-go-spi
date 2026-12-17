package spi

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

// limitWithin calls LimitNumericCondition and fails the test when it takes
// longer than a second: the operand's exponent is bounded only by int32, so a
// version that writes the value out digit by digit would not return.
func limitWithin(t *testing.T, op FilterOp, v Decimal, lim NumericLimits) LimitedCondition {
	t.Helper()
	done := make(chan LimitedCondition, 1)
	go func() { done <- LimitNumericCondition(op, v, lim) }()
	select {
	case got := <-done:
		return got
	case <-time.After(time.Second):
		t.Fatal("LimitNumericCondition did not return within 1s")
		return LimitedCondition{}
	}
}

func TestLimitNumericCondition(t *testing.T) {
	lim := NumericLimits{IntegerDigits: 131072, FractionDigits: 16383}
	nines := func(whole, frac int) string {
		return strings.Repeat("9", whole) + "." + strings.Repeat("9", frac)
	}
	always := func(op FilterOp, operand string) [4]string { return [4]string{string(op), operand, "always", ""} }
	never := func(op FilterOp, operand string) [4]string { return [4]string{string(op), operand, "never", ""} }
	compare := func(op FilterOp, operand, value string) [4]string {
		return [4]string{string(op), operand, "compare", value}
	}

	cases := [][4]string{
		// Above the top, and mirrored below the bottom.
		always(FilterLt, "1e131072"), always(FilterLte, "1e131072"),
		never(FilterGt, "1e131072"), never(FilterGte, "1e131072"), never(FilterEq, "1e131072"),
		always(FilterGt, "-1e131072"), always(FilterGte, "-1e131072"),
		never(FilterLt, "-1e131072"), never(FilterLte, "-1e131072"), never(FilterEq, "-1e131072"),
		// Within the limits: unchanged.
		compare(FilterLt, "9.5e131071", "95e131070"),
		compare(FilterEq, "-9.5e131071", "-95e131070"),
		compare(FilterGte, "12.5", "125e-1"),
		// More fractional digits than the limit.
		never(FilterEq, "1e-16384"), never(FilterEq, "-1e-16384"),
		compare(FilterGt, "-5e-16384", "-1e-16383"),
		compare(FilterLte, "-5e-16384", "-1e-16383"),
		compare(FilterLt, "-5e-16384", "0"),
		compare(FilterGte, "-5e-16384", "0"),
		compare(FilterGt, "5e-16384", "0"),
		compare(FilterLte, "5e-16384", "0"),
		compare(FilterLt, "5e-16384", "1e-16383"),
		compare(FilterGte, "5e-16384", "1e-16383"),
		// The written exponent and trailing zeros do not count, the value does.
		compare(FilterEq, "0e2000000000", "0"),
		compare(FilterEq, "0e-2000000000", "0"),
		compare(FilterEq, "1.0e-16383", "1e-16383"),
		// Rounding that carries past the top.
		always(FilterLt, nines(131072, 16384)),
		never(FilterGte, nines(131072, 16384)),
		always(FilterGt, "-"+nines(131072, 16384)),
		never(FilterLte, "-"+nines(131072, 16384)),
		compare(FilterGt, nines(131072, 16384), nines(131072, 16383)),
		// Exponents far outside.
		always(FilterLt, "1e2000000000"), never(FilterGt, "1e2000000000"),
		compare(FilterGt, "1e-2000000000", "0"),
		compare(FilterLt, "1e-2000000000", "1e-16383"),
		never(FilterEq, "1e-2000000000"),
	}
	for _, tc := range cases {
		op, operand, outcome, value := FilterOp(tc[0]), tc[1], tc[2], tc[3]
		short := operand
		if len(short) > 20 {
			short = short[:10] + "..."
		}
		t.Run(string(op)+" "+short, func(t *testing.T) {
			got := limitWithin(t, op, mustDecimal(t, operand), lim)
			want := map[string]NumericOutcome{"always": NumericAlways, "never": NumericNever, "compare": NumericCompare}[outcome]
			if got.Outcome != want {
				t.Fatalf("outcome = %d, want %s", got.Outcome, outcome)
			}
			if want != NumericCompare {
				return
			}
			if got.Op != op {
				t.Errorf("op = %s, want %s", got.Op, op)
			}
			if got.Value.Cmp(mustDecimal(t, value)) != 0 {
				t.Errorf("value = %s, want %s", got.Value.ExponentString(), value)
			}
			if stripped := got.Value.StripTrailingZeros(); got.Value.Scale() != stripped.Scale() {
				t.Errorf("value has scale %d, want %d: trailing zeros are not stripped", got.Value.Scale(), stripped.Scale())
			}
			if int(got.Value.Scale()) > lim.FractionDigits {
				t.Errorf("value has scale %d, over the limit %d", got.Value.Scale(), lim.FractionDigits)
			}
		})
	}
}

// A presence test among the numeric conditions of a leaf has no operand to
// limit: every admitted present number satisfies it. The conditions come from
// a plan, as a renderer gets them.
func TestLimitNumericCondition_PresenceTestIsAlways(t *testing.T) {
	lim := NumericLimits{IntegerDigits: 131072, FractionDigits: 16383}
	for name, f := range map[string]Filter{
		"below a too-large operand": dataLeaf(FilterLt, json.Number("1e400"), Double),
		"above a too-small operand": dataLeaf(FilterGte, json.Number("-1e400"), Integer),
	} {
		t.Run(name, func(t *testing.T) {
			v := planLeaf(t, f)
			if len(v.Numeric) != 1 || !v.Numeric[0].NotNull {
				t.Fatalf("Numeric = %+v, want one NotNull condition", v.Numeric)
			}
			got := LimitNumericCondition(v.Numeric[0].Op, v.Numeric[0].Value, lim)
			if got.Outcome != NumericAlways {
				t.Errorf("got %+v, want NumericAlways", got)
			}
		})
	}
}

// With small limits every storable value can be listed, so the limited
// condition is checked against the original one for each of them.
func TestLimitNumericCondition_AgreesForEveryStorableValue(t *testing.T) {
	ops := []FilterOp{FilterEq, FilterNe, FilterGt, FilterGte, FilterLt, FilterLte}
	for _, lim := range []NumericLimits{
		{IntegerDigits: 1, FractionDigits: 1}, // -9.9 .. 9.9
		{IntegerDigits: 0, FractionDigits: 2}, // -0.99 .. 0.99: zero needs no digit before the point
	} {
		var stored []Decimal
		for u := int64(-99); u <= 99; u++ {
			stored = append(stored, Decimal{unscaled: big.NewInt(u), scale: int32(lim.FractionDigits)})
		}
		check := func(v Decimal) {
			for _, op := range ops {
				got := LimitNumericCondition(op, v, lim)
				for _, x := range stored {
					want := cmpResult(x.Cmp(v), op)
					answer := got.Outcome == NumericAlways ||
						got.Outcome == NumericCompare && cmpResult(x.Cmp(got.Value), got.Op)
					if answer != want {
						t.Fatalf("%+v: %s %s %s = %v, want %v (limited to %+v)", lim, x.Canonical(), op, v.Canonical(), answer, want, got)
					}
				}
			}
		}
		for u := int64(-1055); u <= 1055; u += 5 {
			check(Decimal{unscaled: big.NewInt(u), scale: 2}) // -10.55 .. 10.55
			check(Decimal{unscaled: big.NewInt(u), scale: 3}) // -1.055 .. 1.055
			check(Decimal{unscaled: big.NewInt(u), scale: 5}) // -0.01055 .. 0.01055
		}
	}
}
