package spi_test

import (
	"math"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
)

// Every class orders its own values first, by the class's key, then the
// values of another kind grouped by kind (numbers by their sort value, strings
// by bytes, booleans false before true, objects and arrays tied), then null and
// absent values. The groups keep their order in both directions; the direction
// applies inside each group. Two own values equal on the key tie, and the
// entity id decides. Each order is the same from every starting arrangement,
// so the comparison is a consistent one.
func TestLessByOrder_NonNumberAfterNumbers(t *testing.T) {
	entities := []*spi.Entity{
		ent("a", `{"n":5}`), ent("b", `{"n":"NaN"}`), ent("c", `{"n":"abc"}`), ent("d", `{"n":1}`),
		ent("e", `{"n":null}`), ent("f", `{}`), ent("g", `{"n":5.0}`), ent("h", `{"n":true}`),
		ent("i", `{"n":false}`), ent("j", `{"n":{"x":1}}`), ent("k", `{"n":[1]}`),
	}
	// 1, 5 = 5.0, "NaN", "abc", false, true, {"x":1} = [1], null, absent
	assertEveryArrangement(t, spi.OrderSpec{Kind: spi.OrderNumeric}, entities,
		[]string{"d", "a", "g", "b", "c", "i", "h", "j", "k", "e", "f"},
		[]string{"a", "g", "d", "c", "b", "h", "i", "j", "k", "e", "f"})
}

func TestLessByOrder_TextStrays(t *testing.T) {
	entities := []*spi.Entity{
		ent("a", `{"n":"b"}`), ent("b", `{"n":"a"}`), ent("c", `{"n":5}`), ent("d", `{"n":1e400}`),
		ent("e", `{"n":true}`), ent("f", `{"n":{"x":1}}`), ent("g", `{"n":null}`), ent("h", `{}`),
	}
	// "a", "b", 5, 1e400, true, {"x":1}, null, absent
	assertEveryArrangement(t, spi.OrderSpec{Kind: spi.OrderText}, entities,
		[]string{"b", "a", "c", "d", "e", "f", "g", "h"},
		[]string{"a", "b", "d", "c", "e", "f", "g", "h"})
}

func TestLessByOrder_BooleanStrays(t *testing.T) {
	entities := []*spi.Entity{
		ent("a", `{"n":true}`), ent("b", `{"n":false}`), ent("c", `{"n":"x"}`), ent("d", `{"n":"true"}`),
		ent("e", `{"n":3}`), ent("f", `{"n":-1}`), ent("g", `{}`),
	}
	// false, true, -1, 3, "true", "x", absent: the string "true" is no boolean
	assertEveryArrangement(t, spi.OrderSpec{Kind: spi.OrderBool}, entities,
		[]string{"b", "a", "f", "e", "d", "c", "g"},
		[]string{"a", "b", "e", "f", "c", "d", "g"})
}

func TestLessByOrder_DateStrays(t *testing.T) {
	entities := []*spi.Entity{
		ent("a", `{"n":"2024-01-02"}`), ent("b", `{"n":"2024-01-01"}`), ent("c", `{"n":7}`),
		ent("d", `{"n":"2024-13-01"}`), ent("e", `{"n":"abc"}`), ent("f", `{"n":false}`),
		ent("g", `{"n":[1]}`), ent("h", `{}`),
	}
	// 2024-01-01, 2024-01-02, 7, "2024-13-01", "abc", false, [1], absent
	assertEveryArrangement(t, spi.OrderSpec{Kind: spi.OrderTemporal, Type: spi.LocalDate}, entities,
		[]string{"b", "a", "c", "d", "e", "f", "g", "h"},
		[]string{"a", "b", "c", "e", "d", "f", "g", "h"})
}

// assertEveryArrangement sorts entities by spec on the path "n", ascending and
// descending, from every starting arrangement (or, for more than seven, from
// several thousand of them chosen with a fixed seed), and requires the ids in
// the order asc and desc.
func assertEveryArrangement(t *testing.T, spec spi.OrderSpec, entities []*spi.Entity, asc, desc []string) {
	t.Helper()
	spec.Path, spec.Source = "n", spi.SourceData
	for _, d := range []bool{false, true} {
		spec.Desc = d
		want := asc
		if d {
			want = desc
		}
		specs := []spi.OrderSpec{spec}
		for perm := range arrangements(entities) {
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
			if !slices.Equal(got, want) {
				t.Fatalf("descending %v: order %v, want %v", d, got, want)
			}
		}
	}
}

// arrangements yields every arrangement of s when it has at most seven
// elements, and otherwise 3,000 shuffles from a fixed seed, each in a slice of
// its own.
func arrangements(s []*spi.Entity) func(yield func([]*spi.Entity) bool) {
	if len(s) > 7 {
		return func(yield func([]*spi.Entity) bool) {
			rng := rand.New(rand.NewPCG(7, 11))
			for range 3000 {
				perm := slices.Clone(s)
				rng.Shuffle(len(perm), func(i, j int) { perm[i], perm[j] = perm[j], perm[i] })
				if !yield(perm) {
					return
				}
			}
		}
	}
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
// JSON number has none. Zero is +0 whatever the literal's sign, as in a SQL
// numeric, which has no negative zero: a sort key stored as bytes or text has
// one zero.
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
		{"-1e-400", 0, true},
		{"-" + halfSubnormal, 0, true},
		{"-0", 0, true},
		{"-0.0e5", 0, true},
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
		if ok != tc.ok || got != tc.want || math.Signbit(got) != math.Signbit(tc.want) {
			t.Errorf("NumberSortValue(%.60s) = %v, %v; want %v, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}
