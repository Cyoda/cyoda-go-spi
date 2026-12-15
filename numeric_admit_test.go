package spi

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

func TestAdmitsNumeric(t *testing.T) {
	cases := []struct {
		name  string
		typ   DataType
		value string
		want  bool
	}{
		// INTEGER: whole and in bounds.
		{"integer at ceiling", Integer, "2147483647", true},
		{"integer past ceiling", Integer, "2147483648", false},
		{"integer at floor", Integer, "-2147483648", true},
		{"integer fractional", Integer, "13.111", false},
		{"integer whole with trailing zeros", Integer, "5.0", true},
		{"integer whole via exponent", Integer, "1e3", true},

		// LONG / BIG_INTEGER: same rule, wider bounds.
		{"long holds past 2^31", Long, "2147483648", true},
		{"long past ceiling", Long, "9223372036854775808", false},
		{"big integer holds past 2^63", BigInteger, "9223372036854775808", true},

		// UNBOUND_INTEGER: whole, no bound.
		{"unbound integer holds a huge whole", UnboundInteger, "1e40", true},
		{"unbound integer refuses a fraction", UnboundInteger, "1.5", false},

		// DOUBLE: range AND precision AND scale. This is the heart of §5.
		{"double holds a whole past 2^31", Double, "2147483648", true},
		{"double holds 1000", Double, "1000", true},
		{"double at the ceiling", Double, "9.99999999999999e292", true},
		{"double above the ceiling", Double, "9.99999999999999e300", false},
		{"double refuses 16 significant digits", Double, "9007199254740993", false},
		{"double refuses 16 significant digits, fractional", Double, "1.234567890123456", false},
		{"double holds 15 significant digits", Double, "1.23456789012345", true},
		{"double refuses scale past 292", Double, "1e-400", false},
		{"double holds scale at 292", Double, "1e-292", true},

		// BIG_DECIMAL: magnitude only — high scale is admitted.
		{"big decimal holds a high-scale value", BigDecimal, "1.23456789012345678901234567890", true},
		{"big decimal above magnitude", BigDecimal, "1e40", false},

		// UNBOUND_DECIMAL: the sink.
		{"unbound decimal holds anything", UnboundDecimal, "9.99999999999999e300", true},
		{"unbound decimal holds a fraction", UnboundDecimal, "1.5", true},

		// Non-numeric declared types are never asked, and answer false.
		{"string is not numeric", String, "5", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, err := ParseDecimal(tc.value)
			if err != nil {
				t.Fatalf("ParseDecimal(%q): %v", tc.value, err)
			}
			if got := AdmitsNumeric(tc.typ, v); got != tc.want {
				t.Errorf("AdmitsNumeric(%s, %s) = %v, want %v", tc.typ, tc.value, got, tc.want)
			}
		})
	}
}

// AdmitsNumeric runs on every number in a write body. A 13-byte literal
// with an enormous exponent must be answered, not expanded.
func TestAdmitsNumeric_HugeScaleIsCheap(t *testing.T) {
	for _, raw := range []string{"1e10000000", "-1e10000000", "1e-10000000", "123456e2000000000"} {
		v, err := ParseDecimal(raw)
		if err != nil {
			t.Fatalf("ParseDecimal(%q): %v", raw, err)
		}
		for _, dt := range []DataType{Integer, Long, BigInteger, UnboundInteger, Double, BigDecimal, UnboundDecimal} {
			done := make(chan bool, 1)
			go func() { done <- AdmitsNumeric(dt, v) }()
			select {
			case got := <-done:
				// Only the unbound sinks — plus BIG_DECIMAL, whose rule is
				// magnitude only (see AdmitsNumeric's doc comment: "high
				// scale is admitted") — can admit these; every other bounded
				// type must refuse them, and refuse them quickly. Of the four
				// literals only "1e-10000000" has an in-magnitude value (it
				// is within a whisker of zero); the other three exceed even
				// BIG_DECIMAL's ±INT128/10^18 magnitude bound.
				stripped := v.StripTrailingZeros()
				wantAdmit := dt == UnboundDecimal ||
					(dt == UnboundInteger && stripped.Scale() <= 0) ||
					(dt == BigDecimal && toRange(stripped, bd128Min, bd128Max) == inRangePos)
				if got != wantAdmit {
					t.Errorf("AdmitsNumeric(%s, %s) = %v, want %v", dt, raw, got, wantAdmit)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("AdmitsNumeric(%s, %s) did not return within 2s", dt, raw)
			}
		}
	}
}

// The invariant the predicate exists to secure: a value a type admits is a
// value an EQUALS on that type can find. Ranges alone do not give this, and
// neither does the predicate alone — the kernel's stored-value filter has
// to ask the same question, which is what this task makes it do.
func TestAdmitsNumeric_AdmittedValueIsFindable(t *testing.T) {
	values := []string{
		"1000", "2147483648", "9.99999999999999e292", "9007199254740993",
		"1.234567890123456", "1e-400", "1.23456789012345", "13.111", "1.5",
		"1.23456789012345678901234567890", "5.0", "-0.0",
	}
	types := []DataType{Integer, Long, BigInteger, UnboundInteger, Double, BigDecimal, UnboundDecimal}

	for _, raw := range values {
		v, err := ParseDecimal(raw)
		if err != nil {
			t.Fatalf("ParseDecimal(%q): %v", raw, err)
		}
		for _, dt := range types {
			if !AdmitsNumeric(dt, v) {
				continue
			}
			exp, err := ExpandLeaf(FilterEq, json.Number(raw), nil, []DataType{dt})
			if err != nil {
				t.Errorf("%s admits %s but ExpandLeaf errored: %v", dt, raw, err)
				continue
			}
			if !EvalLeaf(exp, gjson.Parse(raw)) {
				t.Errorf("%s admits %s but EQUALS cannot find it", dt, raw)
			}
		}
	}
}

// The rule as data: what a planner renders into its own query language.
func TestNumericAdmissionOf(t *testing.T) {
	cases := []struct {
		typ                 DataType
		whole               bool
		min, max            string // empty: unbounded
		maxDigits, maxScale int
		admitted            []string
		refused             []string
	}{
		{
			typ: Integer, whole: true, min: "-2147483648", max: "2147483647",
			admitted: []string{"-2147483648", "2147483647", "0", "-0", "5.0", "1e3"},
			refused:  []string{"-2147483649", "2147483648", "0.5", "2147483646.5"},
		},
		{
			typ: Long, whole: true, min: "-9223372036854775808", max: "9223372036854775807",
			admitted: []string{"-9223372036854775808", "9223372036854775807"},
			refused:  []string{"-9223372036854775809", "9223372036854775808", "0.5"},
		},
		{
			typ: BigInteger, whole: true,
			min: "-170141183460469231731687303715884105728", max: "170141183460469231731687303715884105727",
			admitted: []string{"-170141183460469231731687303715884105728", "170141183460469231731687303715884105727"},
			refused:  []string{"-170141183460469231731687303715884105729", "170141183460469231731687303715884105728", "0.5"},
		},
		{
			typ: UnboundInteger, whole: true,
			admitted: []string{"1e2000000000", "-1e40", "5.0"},
			refused:  []string{"0.5", "1e-2000000000"},
		},
		{
			typ: Double, min: "-9.99999999999999e292", max: "9.99999999999999e292", maxDigits: 15, maxScale: 292,
			admitted: []string{
				"-9.99999999999999e292", "9.99999999999999e292",
				"123456789012345", "1.23456789012345", "1234567890123450", "1e-292", "0.1",
			},
			refused: []string{
				"-1e293", "1e293",
				"1234567890123456", "1.234567890123456", "1e-293",
			},
		},
		{
			typ: BigDecimal,
			min: "-170141183460469231731.687303715884105728", max: "170141183460469231731.687303715884105727",
			admitted: []string{
				"-170141183460469231731.687303715884105728", "170141183460469231731.687303715884105727",
				"1.23456789012345678901234567890", "1e-400",
			},
			refused: []string{"-170141183460469231731.687303715884105729", "170141183460469231731.687303715884105728"},
		},
		{
			typ:      UnboundDecimal,
			admitted: []string{"1e2000000000", "-1e-2000000000", "0.1", "1234567890123456.789"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.typ.String(), func(t *testing.T) {
			a, ok := NumericAdmissionOf(tc.typ)
			if !ok {
				t.Fatal("no admission for a numeric type")
			}
			if a.Whole != tc.whole || a.Bounded != (tc.min != "") || a.MaxDigits != tc.maxDigits || a.MaxScale != tc.maxScale {
				t.Errorf("admission = %+v, want whole %v, bounded %v, digits %d, scale %d", a, tc.whole, tc.min != "", tc.maxDigits, tc.maxScale)
			}
			if a.Bounded && (a.Min.Cmp(mustDecimal(t, tc.min)) != 0 || a.Max.Cmp(mustDecimal(t, tc.max)) != 0) {
				t.Errorf("bounds = [%s, %s], want [%s, %s]", a.Min.Canonical(), a.Max.Canonical(), tc.min, tc.max)
			}
			for _, v := range tc.admitted {
				if !a.Admits(mustDecimal(t, v)) {
					t.Errorf("Admits(%s) = false, want true", v)
				}
			}
			for _, v := range tc.refused {
				if a.Admits(mustDecimal(t, v)) {
					t.Errorf("Admits(%s) = true, want false", v)
				}
			}
		})
	}
	for _, typ := range []DataType{String, Boolean, ZonedDateTime, UUIDType, Null} {
		if _, ok := NumericAdmissionOf(typ); ok {
			t.Errorf("NumericAdmissionOf(%s) reports a numeric type", typ)
		}
	}
}

// admitsByValue is admission stated from first principles, on the exact value
// and with every bound a literal. It shares nothing with the package's own
// rule, so the two can be compared.
func admitsByValue(t *testing.T, typ DataType, v *big.Rat) bool {
	t.Helper()
	between := func(lo, hi string) bool {
		l, ok1 := new(big.Rat).SetString(lo)
		h, ok2 := new(big.Rat).SetString(hi)
		if !ok1 || !ok2 {
			t.Fatalf("bad bound literal %q or %q", lo, hi)
		}
		return v.Cmp(l) >= 0 && v.Cmp(h) <= 0
	}
	switch typ {
	case Integer:
		return v.IsInt() && between("-2147483648", "2147483647")
	case Long:
		return v.IsInt() && between("-9223372036854775808", "9223372036854775807")
	case BigInteger:
		return v.IsInt() && between("-170141183460469231731687303715884105728", "170141183460469231731687303715884105727")
	case UnboundInteger:
		return v.IsInt()
	case BigDecimal:
		return between("-170141183460469231731.687303715884105728", "170141183460469231731.687303715884105727")
	case UnboundDecimal:
		return true
	case Double:
		// FloatPrec is the number of decimals the exact value needs, which is
		// its scale after stripping whenever that is positive.
		decimals, exact := v.FloatPrec()
		if !exact {
			t.Fatalf("%s is not a finite decimal", v)
		}
		digits := strings.Trim(strings.ReplaceAll(strings.TrimPrefix(v.FloatString(decimals), "-"), ".", ""), "0")
		return between("-9.99999999999999e292", "9.99999999999999e292") && len(digits) <= 15 && decimals <= 292
	}
	t.Fatalf("no rule for %s", typ)
	return false
}

// FuzzNumericAdmission compares the admission rule with admitsByValue. The
// coefficient has up to 128 bits, which reaches every bound and one unit
// beyond it; the exponent reaches past DOUBLE's on both sides.
func FuzzNumericAdmission(f *testing.F) {
	add := func(coef string, exp int16) {
		c, neg := strings.CutPrefix(coef, "-")
		u, ok := new(big.Int).SetString(c, 10)
		if !ok || u.BitLen() > 128 {
			f.Fatalf("bad seed %q", coef)
		}
		lo := new(big.Int).And(u, new(big.Int).SetUint64(1<<64-1)).Uint64()
		f.Add(new(big.Int).Rsh(u, 64).Uint64(), lo, neg, exp)
	}
	for _, c := range []string{
		"0", "1", "5", "50", "13111", "21474836470",
		"2147483646", "2147483647", "2147483648", "2147483649",
		"9223372036854775806", "9223372036854775807", "9223372036854775808", "9223372036854775809",
		"170141183460469231731687303715884105726", "170141183460469231731687303715884105727",
		"170141183460469231731687303715884105728", "170141183460469231731687303715884105729",
		"99999999999999", "999999999999999", "9999999999999999", "1000000000000000", "1000000000000001", "123456789012345", "1234567890123456",
	} {
		for _, e := range []int16{0, -1, 1, -18, -17, -19, 278, 277, 279, 292, 293, -292, -293, -291, -400, 400} {
			add(c, e)
			add("-"+c, e)
		}
	}
	f.Fuzz(func(t *testing.T, hi, lo uint64, neg bool, exp int16) {
		u := new(big.Int).Or(new(big.Int).Lsh(new(big.Int).SetUint64(hi), 64), new(big.Int).SetUint64(lo))
		if neg {
			u.Neg(u)
		}
		scale := -int32(exp % 401)
		d := Decimal{unscaled: u, scale: scale}

		v := new(big.Rat).SetInt(u)
		ten := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(max(scale, -scale))), nil)
		if scale > 0 {
			v.Quo(v, new(big.Rat).SetInt(ten))
		} else {
			v.Mul(v, new(big.Rat).SetInt(ten))
		}
		for _, typ := range []DataType{Integer, Long, BigInteger, UnboundInteger, Double, BigDecimal, UnboundDecimal} {
			want := admitsByValue(t, typ, v)
			if got := AdmitsNumeric(typ, d); got != want {
				t.Errorf("AdmitsNumeric(%s, %se%d) = %v, want %v", typ, u, -scale, got, want)
			}
			a, ok := NumericAdmissionOf(typ)
			if got := a.Admits(d); !ok || got != want {
				t.Errorf("NumericAdmissionOf(%s).Admits(%se%d) = %v (found %v), want %v", typ, u, -scale, got, ok, want)
			}
		}
	})
}
