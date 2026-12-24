package spi_test

import (
	"math"
	"math/big"
	"slices"
	"strings"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
)

// Under a numeric sort a value that is no number sorts after every number, by
// its text, and null and absent values sort last, in both directions. The
// order is the same from every starting arrangement, so the comparison is a
// consistent one: "NaN" is text, not a number that equals every other.
func TestLessByOrder_NonNumberAfterNumbers(t *testing.T) {
	entities := []*spi.Entity{
		ent("a", `{"n":5}`), ent("b", `{"n":"NaN"}`), ent("c", `{"n":"abc"}`),
		ent("d", `{"n":1}`), ent("e", `{"n":null}`), ent("f", `{}`),
	}
	for _, tc := range []struct {
		desc bool
		want []string
	}{
		{false, []string{"d", "a", "b", "c", "e", "f"}}, // 1, 5, "NaN", "abc", null, absent
		{true, []string{"a", "d", "c", "b", "e", "f"}},  // 5, 1, "abc", "NaN", null, absent
	} {
		specs := []spi.OrderSpec{{Path: "n", Source: spi.SourceData, Kind: spi.OrderNumeric, Desc: tc.desc}}
		for perm := range permutations(entities) {
			slices.SortFunc(perm, func(x, y *spi.Entity) int {
				switch {
				case spi.LessByOrder(x, y, specs):
					return -1
				case spi.LessByOrder(y, x, specs):
					return 1
				}
				return 0
			})
			got := make([]string, len(perm))
			for i, e := range perm {
				got[i] = e.Meta.ID
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("descending %v: order %v, want %v", tc.desc, got, tc.want)
			}
		}
	}
}

// permutations yields every arrangement of s, each in a slice of its own.
func permutations(s []*spi.Entity) func(yield func([]*spi.Entity) bool) {
	return func(yield func([]*spi.Entity) bool) {
		var walk func(prefix, rest []*spi.Entity) bool
		walk = func(prefix, rest []*spi.Entity) bool {
			if len(rest) == 0 {
				return yield(slices.Clone(prefix))
			}
			for i := range rest {
				next := slices.Concat(rest[:i], rest[i+1:])
				if !walk(append(prefix, rest[i]), next) {
					return false
				}
			}
			return true
		}
		walk(nil, s)
	}
}

// NumberSortValue is the float64 a JSON number stands for: ±Inf from the
// midpoint between the largest float64 and 2^1024 on, 0 up to half the
// smallest subnormal, and otherwise the nearest float64. A value that is no
// JSON number has none.
func TestNumberSortValue_Thresholds(t *testing.T) {
	pow2 := func(n uint) *big.Int { return new(big.Int).Lsh(big.NewInt(1), n) }
	overflow := new(big.Int).Sub(pow2(1024), pow2(970)) // the midpoint of MaxFloat64 and 2^1024
	belowOverflow := new(big.Int).Sub(overflow, big.NewInt(1))
	// 2^-1075 = 5^1075 / 10^1075, written out: half the smallest subnormal.
	fives := new(big.Int).Exp(big.NewInt(5), big.NewInt(1075), nil).String()
	halfSubnormal := "0." + strings.Repeat("0", 1075-len(fives)) + fives

	for _, tc := range []struct {
		raw  string
		want float64
		ok   bool
	}{
		{overflow.String(), math.Inf(1), true},
		{"-" + overflow.String(), math.Inf(-1), true},
		{belowOverflow.String(), math.MaxFloat64, true},
		{"-" + belowOverflow.String(), -math.MaxFloat64, true},
		{halfSubnormal, 0, true},
		{halfSubnormal + "1", 5e-324, true},
		{"1e400", math.Inf(1), true},
		{"-1e400", math.Inf(-1), true},
		{"1e-400", 0, true},
		{"-0", 0, true},
		{"1e-320", 1e-320, true},
		{"167296.634425856245799", 167296.634425856245799, true},
		// 1 + 2^-53 is the midpoint of 1 and the next float64.
		{"1.00000000000000011102230246251565404236316680908203124", 1, true},
		{"1.00000000000000011102230246251565404236316680908203126", 1 + 0x1p-52, true},
		// 2.5 with 100,000 zeros and an exponent that cancels them.
		{"0." + strings.Repeat("0", 100_000) + "25e100001", 2.5, true},
		{`"5"`, 0, false},
		{`"NaN"`, 0, false},
		{"NaN", 0, false},
		{"Infinity", 0, false},
		{"true", 0, false},
		{"null", 0, false},
		{`{"a":1}`, 0, false},
		{"[1]", 0, false},
		{"", 0, false},
	} {
		got, ok := spi.NumberSortValue(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NumberSortValue(%.60s) = %v, %v; want %v, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

// A number that sorts by its text, as every value that is no date does under a
// date sort, has the text of the value it stands for: 2.5 written with 100,000
// zeros and an exponent that cancels them is "2.5", after "1" and before "3".
func TestLessByOrder_NumberTextIsItsValue(t *testing.T) {
	long := ent("a", `{"n":0.`+strings.Repeat("0", 100_000)+`25e100001}`)
	one, three := ent("b", `{"n":"1"}`), ent("c", `{"n":"3"}`)
	for _, kind := range []spi.OrderKind{spi.OrderText, spi.OrderTemporal} {
		specs := []spi.OrderSpec{{Path: "n", Source: spi.SourceData, Kind: kind, Type: spi.LocalDate}}
		if !spi.LessByOrder(one, long, specs) || !spi.LessByOrder(long, three, specs) {
			t.Errorf("kind %v: the long literal does not sort between \"1\" and \"3\" by the text \"2.5\"", kind)
		}
	}
}
