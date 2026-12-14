package spi

import (
	"math"
	"math/big"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func bigInt(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("bad test int: " + s)
	}
	return v
}

func TestParseDecimal_ValidInputs(t *testing.T) {
	cases := []struct {
		in       string
		unscaled *big.Int
		scale    int32
	}{
		{"0", bigInt("0"), 0},
		{"0.0", bigInt("0"), 1},
		{"-0", bigInt("0"), 0},
		{"-0.0", bigInt("0"), 1},
		{"0.1", bigInt("1"), 1},
		{"123.456", bigInt("123456"), 3},
		{"1.5e2", bigInt("15"), -1},
		{"1.5E-2", bigInt("15"), 3},
		{"-.5", bigInt("-5"), 1},
		{".5", bigInt("5"), 1},
		{"1e0", bigInt("1"), 0},
		{"1.0", bigInt("10"), 1},
		{"1.00", bigInt("100"), 2},
		{"+42", bigInt("42"), 0},
		{"-42", bigInt("-42"), 0},
		{"1e+2", bigInt("1"), -2},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			d, err := ParseDecimal(c.in)
			if err != nil {
				t.Fatalf("ParseDecimal(%q): unexpected error: %v", c.in, err)
			}
			if d.unscaled.Cmp(c.unscaled) != 0 {
				t.Errorf("unscaled: got %s, want %s", d.unscaled.String(), c.unscaled.String())
			}
			if d.scale != c.scale {
				t.Errorf("scale: got %d, want %d", d.scale, c.scale)
			}
		})
	}
}

func TestParseDecimal_Invalid(t *testing.T) {
	invalid := []string{
		"", " ", "abc", "1.2.3", "1e", "1..2",
		"NaN", "Infinity", "+Infinity", "-Infinity",
		"1.5.5", "1e1e1", "--1", "++1",
		"1e99999999999999999999",  // exponent overflows int64 — must error
		"1e-99999999999999999999", // symmetric
	}
	for _, s := range invalid {
		t.Run(s, func(t *testing.T) {
			if _, err := ParseDecimal(s); err == nil {
				t.Errorf("ParseDecimal(%q): expected error, got nil", s)
			}
		})
	}
}

func TestDecimal_IsZero_Sign(t *testing.T) {
	cases := []struct {
		in     string
		isZero bool
		sign   int
	}{
		{"0", true, 0},
		{"0.0", true, 0},
		{"-0", true, 0},
		{"1", false, 1},
		{"-1", false, -1},
		{"0.5", false, 1},
		{"-0.5", false, -1},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			d, err := ParseDecimal(c.in)
			if err != nil {
				t.Fatalf("ParseDecimal: %v", err)
			}
			if d.IsZero() != c.isZero {
				t.Errorf("IsZero: got %v, want %v", d.IsZero(), c.isZero)
			}
			if d.Sign() != c.sign {
				t.Errorf("Sign: got %d, want %d", d.Sign(), c.sign)
			}
		})
	}
}

func TestDecimal_Unscaled_DefensiveCopy(t *testing.T) {
	d, err := ParseDecimal("42")
	if err != nil {
		t.Fatalf("ParseDecimal: %v", err)
	}
	u := d.Unscaled()
	u.SetInt64(999)
	if d.unscaled.Int64() != 42 {
		t.Errorf("Unscaled() did not return a defensive copy; internal state mutated to %d", d.unscaled.Int64())
	}
}

func TestDecimal_Scale(t *testing.T) {
	d, _ := ParseDecimal("1.23")
	if d.Scale() != 2 {
		t.Errorf("Scale: got %d, want 2", d.Scale())
	}
	d, _ = ParseDecimal("1e2")
	if d.Scale() != -2 {
		t.Errorf("Scale: got %d, want -2", d.Scale())
	}
}

func TestDecimal_StripTrailingZeros(t *testing.T) {
	cases := []struct {
		in       string
		unscaled *big.Int
		scale    int32
	}{
		// Java BigDecimal("1.200").stripTrailingZeros() → unscaled=12, scale=1.
		{"1.200", bigInt("12"), 1},
		// "100" → unscaled=1, scale=-2.
		{"100", bigInt("1"), -2},
		// "0" and "0.0" → unscaled=0, scale=0 (Java treats zero's stripped scale as 0).
		{"0", bigInt("0"), 0},
		{"0.0", bigInt("0"), 0},
		// Unchanged when no trailing zeros.
		{"1.5", bigInt("15"), 1},
		{"1", bigInt("1"), 0},
		// Negative values.
		{"-1.200", bigInt("-12"), 1},
		// Multiple trailing zeros on integer.
		{"12000", bigInt("12"), -3},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			d, _ := ParseDecimal(c.in)
			stripped := d.StripTrailingZeros()
			if stripped.unscaled.Cmp(c.unscaled) != 0 {
				t.Errorf("unscaled: got %s, want %s", stripped.unscaled.String(), c.unscaled.String())
			}
			if stripped.scale != c.scale {
				t.Errorf("scale: got %d, want %d", stripped.scale, c.scale)
			}
		})
	}
}

func TestDecimal_Precision(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		// Java BigDecimal.precision() returns 1 for zero.
		{"0", 1},
		{"0.0", 1},
		{"1", 1},
		{"10", 2},
		{"12345", 5},
		{"-12345", 5},
		{"0.1", 1},
		{"1.5", 2},
		{"123.456", 6},
		{"1e10", 1},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			d, _ := ParseDecimal(c.in)
			got := d.Precision()
			if got != c.want {
				t.Errorf("Precision(%q): got %d, want %d", c.in, got, c.want)
			}
		})
	}
}

func TestDecimal_SetScale(t *testing.T) {
	t.Run("no_op_equal", func(t *testing.T) {
		d, _ := ParseDecimal("1.5")
		got, err := d.SetScale(1)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.unscaled.Cmp(bigInt("15")) != 0 || got.scale != 1 {
			t.Errorf("got unscaled=%s scale=%d", got.unscaled, got.scale)
		}
	})
	t.Run("upward_scale_adds_zeros", func(t *testing.T) {
		d, _ := ParseDecimal("1.5") // unscaled=15, scale=1
		got, err := d.SetScale(3)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.unscaled.Cmp(bigInt("1500")) != 0 || got.scale != 3 {
			t.Errorf("got unscaled=%s scale=%d, want unscaled=1500 scale=3", got.unscaled, got.scale)
		}
	})
	t.Run("downward_scale_divisible", func(t *testing.T) {
		// ParseDecimal("1500") gives unscaled=1500, scale=0.
		d, _ := ParseDecimal("1500")
		got, err := d.SetScale(-2)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.unscaled.Cmp(bigInt("15")) != 0 || got.scale != -2 {
			t.Errorf("got unscaled=%s scale=%d", got.unscaled, got.scale)
		}
	})
	t.Run("downward_scale_lossy_errors", func(t *testing.T) {
		d, _ := ParseDecimal("1.5")
		_, err := d.SetScale(0)
		if err == nil {
			t.Fatal("expected error for lossy downward scale")
		}
	})
	t.Run("negative_scale_lossy_errors", func(t *testing.T) {
		d, _ := ParseDecimal("100")
		_, err := d.SetScale(-3)
		if err == nil {
			t.Fatal("expected error for lossy negative scale")
		}
	})
	t.Run("negative_scale_exact", func(t *testing.T) {
		d, _ := ParseDecimal("1000") // unscaled=1000, scale=0
		got, err := d.SetScale(-3)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.unscaled.Cmp(bigInt("1")) != 0 || got.scale != -3 {
			t.Errorf("got unscaled=%s scale=%d, want unscaled=1 scale=-3", got.unscaled, got.scale)
		}
	})
}

func TestDecimal_Cmp(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.5", "1.50", 0},
		{"1.5", "1.6", -1},
		{"1.6", "1.5", 1},
		{"0", "-0", 0},
		{"0.0", "-0.0", 0},
		{"1e10", "9e9", 1},
		{"1.5000000001", "1.5", 1},
		{"1.5", "1.5000000001", -1},
		{"-1", "1", -1},
		{"1000", "1e3", 0},
	}
	for _, c := range cases {
		t.Run(c.a+"_vs_"+c.b, func(t *testing.T) {
			a, _ := ParseDecimal(c.a)
			b, _ := ParseDecimal(c.b)
			got := a.Cmp(b)
			if got != c.want {
				t.Errorf("Cmp(%q, %q): got %d, want %d", c.a, c.b, got, c.want)
			}
		})
	}
}

func TestDecimal_Canonical_RoundTrip(t *testing.T) {
	inputs := []string{
		"0", "1", "-1", "123.456", "-123.456", "0.1", "1.5", "1000",
		"0.00000001", "123456789012345",
	}
	for _, in := range inputs {
		t.Run(in, func(t *testing.T) {
			d1, err := ParseDecimal(in)
			if err != nil {
				t.Fatalf("ParseDecimal: %v", err)
			}
			s := d1.Canonical()
			if strings.ContainsAny(s, "eE") {
				t.Errorf("Canonical contains scientific notation: %q", s)
			}
			d2, err := ParseDecimal(s)
			if err != nil {
				t.Fatalf("ParseDecimal(Canonical): %v", err)
			}
			if d1.Cmp(d2) != 0 {
				t.Errorf("round-trip value mismatch: %q → %q", in, s)
			}
		})
	}
}

func TestDecimalExponentString(t *testing.T) {
	for in, want := range map[string]string{
		"120":           "12e1",
		"12":            "12",
		"12.0":          "12",
		"-0.5":          "-5e-1",
		"0":             "0",
		"-0.00":         "0",
		"0e5":           "0",
		"1.0e-16383":    "1e-16383",
		"1e2000000000":  "1e2000000000",
		"1e-2000000000": "1e-2000000000",
	} {
		d := mustDecimal(t, in)
		got := d.ExponentString()
		if got != want {
			t.Errorf("ExponentString(%s) = %q, want %q", in, got, want)
		}
		if back := mustDecimal(t, got); back.Cmp(d) != 0 {
			t.Errorf("ExponentString(%s) = %q, which parses to another value", in, got)
		}
	}
	if got := (Decimal{}).ExponentString(); got != "0" {
		t.Errorf("ExponentString of the zero Decimal = %q, want 0", got)
	}
}

func TestDecimal_JSON_RoundTrip(t *testing.T) {
	d, err := ParseDecimal("3.14159265358979323846")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	raw, err := d.MarshalJSON()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var d2 Decimal
	if err := d2.UnmarshalJSON(raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if d.Cmp(d2) != 0 {
		t.Errorf("JSON round-trip value mismatch: %s -> %s", d.Canonical(), d2.Canonical())
	}
}

func TestDecimal_IsInt128(t *testing.T) {
	cases := []struct {
		label    string
		unscaled *big.Int
		want     bool
	}{
		{"2^127-1", new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 127), big.NewInt(1)), true},
		{"2^127", new(big.Int).Lsh(big.NewInt(1), 127), false},
		{"-2^127", new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 127)), true},
		{"-2^127-1", new(big.Int).Sub(new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 127)), big.NewInt(1)), false},
		{"0", big.NewInt(0), true},
		{"1", big.NewInt(1), true},
		{"-1", big.NewInt(-1), true},
	}
	for _, c := range cases {
		t.Run(c.label, func(t *testing.T) {
			d := Decimal{unscaled: c.unscaled, scale: 0}
			got := d.IsInt128()
			if got != c.want {
				t.Errorf("IsInt128(%s): got %v, want %v", c.label, got, c.want)
			}
		})
	}
}

// mustDecimal parses s or fails the test.
func mustDecimal(t *testing.T, s string) Decimal {
	t.Helper()
	d, err := ParseDecimal(s)
	if err != nil {
		t.Fatalf("ParseDecimal(%q): %v", s, err)
	}
	return d
}

func TestRoundToScale(t *testing.T) {
	cases := []struct {
		in       string
		scale    int32
		mode     roundingMode
		want     string
		wantMode string // label for message
	}{
		// Sign-aware CEILING/FLOOR to integer (scale 0).
		{"12.78", 0, roundCeiling, "13", "ceil"},
		{"12.78", 0, roundFloor, "12", "floor"},
		{"-12.78", 0, roundCeiling, "-12", "ceil"},
		{"-12.78", 0, roundFloor, "-13", "floor"},
		// Exact values never adjust in either direction.
		{"13.0", 0, roundCeiling, "13", "ceil"},
		{"13.0", 0, roundFloor, "13", "floor"},
		{"-13.0", 0, roundCeiling, "-13", "ceil"},
		{"-13.0", 0, roundFloor, "-13", "floor"},
		// Reduce to a positive scale.
		{"12.78", 1, roundCeiling, "12.8", "ceil"},
		{"12.78", 1, roundFloor, "12.7", "floor"},
		{"-12.78", 1, roundCeiling, "-12.7", "ceil"},
		{"-12.78", 1, roundFloor, "-12.8", "floor"},
		// Upward rescale is exact — mode irrelevant (trailing zeros grow the scale).
		{"12.78", 4, roundCeiling, "12.7800", "ceil"},
		{"12.78", 2, roundFloor, "12.78", "floor"},
		// Whole with negative source scale, rescaled up.
		{"1.2e3", 0, roundFloor, "1200", "floor"},
	}
	for _, c := range cases {
		in := mustDecimal(t, c.in)
		got := in.roundToScale(c.scale, c.mode)
		if got.Canonical() != c.want {
			t.Errorf("roundToScale(%s, %d, %s): got %s, want %s",
				c.in, c.scale, c.wantMode, got.Canonical(), c.want)
		}
	}
}

func TestRoundToPrecision(t *testing.T) {
	cases := []struct {
		in   string
		prec int
		mode roundingMode
		want string
	}{
		// 17 significant digits reduced to 15; 16th digit is 6.
		{"1.2345678901234567", 15, roundCeiling, "1.23456789012346"},
		{"1.2345678901234567", 15, roundFloor, "1.23456789012345"},
		// Already within precision — no change.
		{"1.5", 15, roundCeiling, "1.5"},
		{"123", 15, roundFloor, "123"},
	}
	for _, c := range cases {
		in := mustDecimal(t, c.in)
		got := in.roundToPrecision(c.prec, c.mode)
		if got.Canonical() != c.want {
			t.Errorf("roundToPrecision(%s, %d): got %s, want %s",
				c.in, c.prec, got.Canonical(), c.want)
		}
	}
}

// TestRoundToPrecision_CarryRenormalizes covers the boundary where rounding
// carries a digit past maxPrec (e.g. 9.999999999999999 → 10 at 15 significant
// digits): the underlying roundToScale step produces a precision-16 result
// (999999999999999 + 1 = 1000000000000000), which must be renormalized back
// to precision maxPrec — mirroring Java BigDecimal.round(MathContext)'s
// renormalization. The two representations are numerically equal, so we
// assert via Cmp rather than Canonical() string equality.
func TestRoundToPrecision_CarryRenormalizes(t *testing.T) {
	ten := mustDecimal(t, "10")
	negTen := mustDecimal(t, "-10")
	cases := []struct {
		name string
		in   string
		prec int
		mode roundingMode
		want Decimal
	}{
		// CEILING on a positive value: rounding toward +∞ carries the
		// trailing 9s into a leading 1, growing precision to maxPrec+1.
		{"ceiling carry", "9.999999999999999", 15, roundCeiling, ten},
		// FLOOR on a negative value: rounding toward -∞ increases the
		// magnitude, carrying the same way as the CEILING case above.
		{"floor carry", "-9.999999999999999", 15, roundFloor, negTen},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := mustDecimal(t, c.in)
			got := in.roundToPrecision(c.prec, c.mode)
			if got.Cmp(c.want) != 0 {
				t.Errorf("roundToPrecision(%s, %d): got %s, want numerically equal to %s",
					c.in, c.prec, got.Canonical(), c.want.Canonical())
			}
			if got.Precision() > c.prec {
				t.Errorf("roundToPrecision(%s, %d): got precision %d, want <= %d",
					c.in, c.prec, got.Precision(), c.prec)
			}
		})
	}
}

// Cmp must not materialise 10^|scale| to compare values whose magnitudes
// already differ. A 13-byte literal reaches Cmp through toRange before any
// fold, so this is a request-boundary DoS, not a corner case.
//
// The operand is 1e2000000000 (scale -2,000,000,000, not -10,000,000): the
// unconditional-alignment implementation this guards against computes
// 1e10000000 in well under a second on typical hardware — under a
// generous deadline that alone does not discriminate a fixed Cmp from a
// vulnerable one. 1e2000000000 (a two-billion-digit alignment) and a tight
// 50ms budget together make this test fail hard, not narrowly, against the
// pre-fix implementation.
func TestDecimalCmp_HugeScaleDifferenceIsCheap(t *testing.T) {
	huge, _ := ParseDecimal("1e2000000000")
	small, _ := ParseDecimal("5")
	negHuge, _ := ParseDecimal("-1e2000000000")
	tiny, _ := ParseDecimal("1e-2000000000")

	cases := []struct {
		name string
		a, b Decimal
		want int
	}{
		{"huge > small", huge, small, 1},
		{"small < huge", small, huge, -1},
		{"negHuge < small", negHuge, small, -1},
		{"tiny < small", tiny, small, -1},
		{"tiny > 0", tiny, Decimal{unscaled: new(big.Int), scale: 0}, 1},
		{"huge == huge", huge, huge, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			done := make(chan int, 1)
			go func() { done <- tc.a.Cmp(tc.b) }()
			select {
			case got := <-done:
				if got != tc.want {
					t.Errorf("Cmp = %d, want %d", got, tc.want)
				}
			case <-time.After(50 * time.Millisecond):
				t.Fatal("Cmp did not return within 50ms — the scale was materialised")
			}
		})
	}
}

// cmpByAlignment is the previous implementation, kept as the oracle: the
// new Cmp must agree with it on every pair it can afford to compute.
func cmpByAlignment(d, other Decimal) int {
	target := d.scale
	if other.scale > target {
		target = other.scale
	}
	da, _ := d.SetScale(target)
	oa, _ := other.SetScale(target)
	return da.unscaled.Cmp(oa.unscaled)
}

func TestDecimalCmp_AgreesWithAlignmentOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	randCoeff := func(digits int) *big.Int {
		var sb strings.Builder
		if rng.Intn(2) == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(byte('1' + rng.Intn(9)))
		for i := 1; i < digits; i++ {
			sb.WriteByte(byte('0' + rng.Intn(10)))
		}
		u, _ := new(big.Int).SetString(sb.String(), 10)
		return u
	}
	// Coefficient sizes span 1..2000 digits — small values, and values far
	// past the point where a digit count is worth estimating rather than
	// computing — with the small end kept dense because that is where the
	// magnitude bands are narrowest.
	randDigits := func() int {
		if rng.Intn(4) == 0 {
			return rng.Intn(2000) + 1
		}
		return rng.Intn(40) + 1
	}
	randDec := func() Decimal {
		// Scales in [-60, 60]: wide enough to cross every magnitude band
		// and tie on adjusted exponent.
		return Decimal{unscaled: randCoeff(randDigits()), scale: int32(rng.Intn(121) - 60)}
	}
	zero := Decimal{unscaled: new(big.Int), scale: 0}
	for i := 0; i < 20000; i++ {
		a, b := randDec(), randDec()
		if rng.Intn(10) == 0 {
			b = a // exercise equality
		}
		// Cmp decides magnitude from a bit-length bracket on each
		// coefficient's digit count and pays for the exact count only when
		// the two brackets overlap. Two independently random scales land on
		// that boundary too rarely to test it, so construct it: give b a
		// scale that puts its adjusted exponent a chosen small offset from
		// a's — 0 (a genuine tie, brackets certainly overlap), ±1 (they may
		// overlap), ±2 (the first offset the bracket can decide alone).
		if rng.Intn(4) == 0 {
			bu := randCoeff(randDigits())
			aAdj := int64(a.Precision()) - int64(a.scale)
			bScale := int64(len(new(big.Int).Abs(bu).String())) - (aAdj + int64(rng.Intn(5)-2))
			if bScale >= math.MinInt32 && bScale <= math.MaxInt32 {
				b = Decimal{unscaled: bu, scale: int32(bScale)}
			}
		}
		if rng.Intn(20) == 0 {
			b = zero
		}
		// Final review I7 / ruling 24: Cmp's equal-scale fast path
		// (d.scale == other.scale) compares coefficients directly, skipping
		// the adjusted-exponent computation entirely — a distinct code path
		// from the tie-then-align branch below it. Two independently random
		// scales land on the SAME value only 1-in-121 of the time, which
		// exercises the fast path but not with the density a dedicated
		// optimization deserves, so force it explicitly on a slice of
		// iterations: same scale as a, an independently random coefficient
		// (not forced equal to a's, or this would only ever re-exercise the
		// "exercise equality" branch above).
		if rng.Intn(5) == 0 {
			b = Decimal{unscaled: randDec().unscaled, scale: a.scale}
		}
		if got, want := a.Cmp(b), cmpByAlignment(a, b); got != want {
			t.Fatalf("Cmp(%s, %s) = %d, oracle says %d", a.Canonical(), b.Canonical(), got, want)
		}
		if got, want := b.Cmp(a), cmpByAlignment(b, a); got != want {
			t.Fatalf("Cmp(%s, %s) = %d, oracle says %d", b.Canonical(), a.Canonical(), got, want)
		}
	}
}

// A focused, non-random complement to the oracle property above: Cmp's
// equal-scale fast path (final review I7 / ruling 24) compares coefficients
// directly rather than computing each side's adjusted exponent — pin it
// against hand-picked equal-scale pairs, including the tie case (equal
// coefficient too, so Cmp must return 0 without ever reaching the alignment
// branch).
func TestDecimalCmp_EqualScaleFastPath(t *testing.T) {
	cases := []struct {
		name  string
		a, b  Decimal
		wantD int // want a.Cmp(b)
	}{
		{"equal scale, a<b, positive", Decimal{unscaled: bigInt("100"), scale: 2}, Decimal{unscaled: bigInt("200"), scale: 2}, -1},
		{"equal scale, a>b, positive", Decimal{unscaled: bigInt("300"), scale: 2}, Decimal{unscaled: bigInt("200"), scale: 2}, 1},
		{"equal scale, equal value", Decimal{unscaled: bigInt("500"), scale: 2}, Decimal{unscaled: bigInt("500"), scale: 2}, 0},
		{"equal scale, both negative, a<b", Decimal{unscaled: bigInt("-300"), scale: 2}, Decimal{unscaled: bigInt("-200"), scale: 2}, -1},
		{"equal scale, both negative, a>b", Decimal{unscaled: bigInt("-100"), scale: 2}, Decimal{unscaled: bigInt("-200"), scale: 2}, 1},
		{"equal negative scale", Decimal{unscaled: bigInt("5"), scale: -3}, Decimal{unscaled: bigInt("4"), scale: -3}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.a.Cmp(tc.b); got != tc.wantD {
				t.Errorf("Cmp(%s, %s) = %d, want %d", tc.a.Canonical(), tc.b.Canonical(), got, tc.wantD)
			}
			if got, want := tc.b.Cmp(tc.a), -tc.wantD; got != want {
				t.Errorf("Cmp(%s, %s) = %d, want %d (antisymmetric)", tc.b.Canonical(), tc.a.Canonical(), got, want)
			}
		})
	}
}

// StripTrailingZeros must not wrap scale past the int32 floor. A value
// already at the minimum representable scale with a trailing zero in its
// coefficient cannot be stripped further; returning it unstripped is exact
// — decrementing past math.MinInt32 would silently wrap to the positive
// range and corrupt the magnitude.
func TestDecimal_StripTrailingZeros_ScaleUnderflowGuard(t *testing.T) {
	d := Decimal{unscaled: bigInt("100"), scale: math.MinInt32}
	stripped := d.StripTrailingZeros()
	if stripped.scale != math.MinInt32 {
		t.Errorf("scale: got %d, want %d (must not wrap past the int32 floor)", stripped.scale, math.MinInt32)
	}
	if stripped.unscaled.Cmp(bigInt("100")) != 0 {
		t.Errorf("unscaled: got %s, want 100 (must not strip past the scale floor)", stripped.unscaled)
	}
}
