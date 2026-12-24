package spi

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func lookupLeaf(op FilterOp, path string, value any, declared ...DataType) Filter {
	return Filter{Op: op, Source: SourceData, Path: path, Value: value, Declared: declared}
}

func lookupKey(id string, fields ...string) UniqueKey {
	k := UniqueKey{ID: id, Fields: fields}
	for range fields {
		k.DateTypes = append(k.DateTypes, NewDateTypeSet())
	}
	return k
}

func mustClaimToken(t *testing.T, v any, dates DateTypeSet) string {
	t.Helper()
	tok, err := ClaimToken(v, dates)
	if err != nil {
		t.Fatalf("ClaimToken(%v): %v", v, err)
	}
	return tok
}

func TestPlanKeyLookup(t *testing.T) {
	zoned := UniqueKey{ID: "d", Fields: []string{"$.d"}, DateTypes: []DateTypeSet{NewDateTypeSet(ZonedDateTime)}}
	sixtyFiveDigits := "1" + strings.Repeat("0", 63) + "1"

	cases := []struct {
		name   string
		filter Filter
		keys   []UniqueKey
		want   *KeyLookup // nil: not usable
	}{
		{
			name:   "one EQUALS leaf covers a one-field key",
			filter: lookupLeaf(FilterEq, "code", "A", String),
			keys:   []UniqueKey{lookupKey("k", "$.code")},
			want:   &KeyLookup{KeyID: "k", Signatures: []string{"s1:A"}},
		},
		{
			name: "the EQUALS leaves of an AND cover a two-field key; other leaves do not count",
			filter: Filter{Op: FilterAnd, Children: []Filter{
				lookupLeaf(FilterEq, "a", json.Number("1"), Integer),
				lookupLeaf(FilterEq, "b", true, Boolean),
				lookupLeaf(FilterGt, "c", json.Number("5"), Integer),
			}},
			keys: []UniqueKey{lookupKey("k", "$.a", "$.b")},
			want: &KeyLookup{KeyID: "k", Signatures: []string{"n:1\x1fb:true"}},
		},
		{
			name: "the signature follows the key's field order, not the filter's",
			filter: Filter{Op: FilterAnd, Children: []Filter{
				lookupLeaf(FilterEq, "a", json.Number("1"), Integer),
				lookupLeaf(FilterEq, "b", true, Boolean),
			}},
			keys: []UniqueKey{lookupKey("k", "$.b", "$.a")},
			want: &KeyLookup{KeyID: "k", Signatures: []string{"b:true\x1fn:1"}},
		},
		{
			name: "a key with a field no EQUALS leaf covers is not used",
			filter: Filter{Op: FilterAnd, Children: []Filter{
				lookupLeaf(FilterEq, "a", json.Number("1"), Integer),
				lookupLeaf(FilterGt, "b", json.Number("1"), Integer),
			}},
			keys: []UniqueKey{lookupKey("k", "$.a", "$.b")},
		},
		{
			name: "an OR at the top is not used",
			filter: Filter{Op: FilterOr, Children: []Filter{
				lookupLeaf(FilterEq, "code", "A", String),
				lookupLeaf(FilterEq, "other", "B", String),
			}},
			keys: []UniqueKey{lookupKey("k", "$.code")},
		},
		{
			name:   "a NOT at the top is not used",
			filter: Filter{Op: FilterNot, Children: []Filter{lookupLeaf(FilterEq, "code", "A", String)}},
			keys:   []UniqueKey{lookupKey("k", "$.code")},
		},
		{
			name:   "an EQUALS leaf nested in an OR under the AND does not cover",
			filter: Filter{Op: FilterAnd, Children: []Filter{{Op: FilterOr, Children: []Filter{lookupLeaf(FilterEq, "code", "A", String)}}}},
			keys:   []UniqueKey{lookupKey("k", "$.code")},
		},
		{
			name:   "another spelling of a zoned instant gives the instant's token",
			filter: lookupLeaf(FilterEq, "d", "2024-01-01T01:00:00+01:00", ZonedDateTime),
			keys:   []UniqueKey{zoned},
			want: &KeyLookup{KeyID: "d", Signatures: []string{
				mustClaimToken(t, "2024-01-01T00:00:00Z", NewDateTypeSet(ZonedDateTime)),
			}},
		},
		{
			name:   "a date operand of a type the key does not record is not used",
			filter: lookupLeaf(FilterEq, "d", "2024-01-01T01:00:00+01:00", ZonedDateTime),
			keys:   []UniqueKey{lookupKey("d", "$.d")},
		},
		{
			name:   "spellings of one number have one token",
			filter: lookupLeaf(FilterEq, "n", json.Number("4.2e1"), Integer),
			keys:   []UniqueKey{lookupKey("k", "$.n")},
			want:   &KeyLookup{KeyID: "k", Signatures: []string{"n:42"}},
		},
		{
			name:   "a number whose stripped exponent is beyond the claim bound still has a token",
			filter: lookupLeaf(FilterEq, "n", json.Number("1e6145"), UnboundInteger),
			keys:   []UniqueKey{lookupKey("k", "$.n")},
			want:   &KeyLookup{KeyID: "k", Signatures: []string{"n:1" + strings.Repeat("0", 6145)}},
		},
		{
			name:   "a number of 65 significant digits is not used",
			filter: lookupLeaf(FilterEq, "n", json.Number(sixtyFiveDigits), UnboundInteger),
			keys:   []UniqueKey{lookupKey("k", "$.n")},
		},
		{
			name:   "a number with an exponent far beyond every claim is not used",
			filter: lookupLeaf(FilterEq, "n", json.Number("1e2000000000"), UnboundInteger),
			keys:   []UniqueKey{lookupKey("k", "$.n")},
		},
		{
			name:   "a number the field's type cannot hold has no token and is not used",
			filter: lookupLeaf(FilterEq, "n", json.Number("7.5"), Integer),
			keys:   []UniqueKey{lookupKey("k", "$.n")},
		},
		{
			name:   "an operand holding U+0000 is not used",
			filter: lookupLeaf(FilterEq, "s", "a\x00b", String),
			keys:   []UniqueKey{lookupKey("k", "$.s")},
		},
		{
			name:   "a UUID operand is not used",
			filter: lookupLeaf(FilterEq, "u", "123e4567-e89b-12d3-a456-426614174000", UUIDType),
			keys:   []UniqueKey{lookupKey("k", "$.u")},
		},
		{
			name:   "a path with a [*] subscript does not cover a key field",
			filter: lookupLeaf(FilterEq, "items[*].code", "A", String),
			keys:   []UniqueKey{lookupKey("k", "$.items.code")},
		},
		{
			name:   "a nested path covers the key field of the same hops",
			filter: lookupLeaf(FilterEq, "in.v", "A", String),
			keys:   []UniqueKey{lookupKey("k", "$.in.v")},
			want:   &KeyLookup{KeyID: "k", Signatures: []string{"s1:A"}},
		},
		{
			name:   "a built-in field does not cover a key field of that name",
			filter: Filter{Op: FilterEq, Source: SourceMeta, Path: "state", Value: "A"},
			keys:   []UniqueKey{lookupKey("k", "$.state")},
		},
		{
			name: "two EQUALS leaves of one value on one field",
			filter: Filter{Op: FilterAnd, Children: []Filter{
				lookupLeaf(FilterEq, "code", "A", String),
				lookupLeaf(FilterEq, "code", "A", String),
			}},
			keys: []UniqueKey{lookupKey("k", "$.code")},
			want: &KeyLookup{KeyID: "k", Signatures: []string{"s1:A"}},
		},
		{
			name: "two EQUALS leaves of different values on one field match nothing and are not used",
			filter: Filter{Op: FilterAnd, Children: []Filter{
				lookupLeaf(FilterEq, "code", "A", String),
				lookupLeaf(FilterEq, "code", "B", String),
			}},
			keys: []UniqueKey{lookupKey("k", "$.code")},
		},
		{
			name:   "the first covered key wins",
			filter: lookupLeaf(FilterEq, "code", "A", String),
			keys:   []UniqueKey{lookupKey("other", "$.x"), lookupKey("first", "$.code"), lookupKey("second", "$.code")},
			want:   &KeyLookup{KeyID: "first", Signatures: []string{"s1:A"}},
		},
		{
			name:   "a key without a date-type record per field is not used",
			filter: lookupLeaf(FilterEq, "code", "A", String),
			keys:   []UniqueKey{{ID: "k", Fields: []string{"$.code"}}},
		},
		{
			name:   "a filter the kernel refuses is not used",
			filter: lookupLeaf(FilterEq, "code", true, String),
			keys:   []UniqueKey{lookupKey("k", "$.code")},
		},
		{
			name:   "no keys",
			filter: lookupLeaf(FilterEq, "code", "A", String),
		},
		{
			name:   "the match-all filter",
			filter: Filter{},
			keys:   []UniqueKey{lookupKey("k", "$.code")},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := PlanKeyLookup(c.filter, c.keys)
			if c.want == nil {
				if ok {
					t.Fatalf("got %+v, want not usable", got)
				}
				return
			}
			if !ok {
				t.Fatalf("not usable, want %+v", *c.want)
			}
			if !reflect.DeepEqual(got, *c.want) {
				t.Fatalf("got %+v, want %+v", got, *c.want)
			}
		})
	}
}
