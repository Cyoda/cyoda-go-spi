package spitest

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	spi "github.com/cyoda/cyoda-go-spi"
	"github.com/cyoda/cyoda-go-spi/predicate"
)

// pushdown_corpus.go is the data of the pushdown suite (pushdown.go): the
// stored values, the operands, the named cases and the filters built from
// them. Numbers are raw JSON literals throughout, because how a number is
// written is part of what is tested and a Go number would lose it.

// longLiteral is 2.5 written with 100,000 zeros and an exponent that cancels
// them. A reader that caps the exponent reads it as 0.
var longLiteral = "0." + strings.Repeat("0", 100_000) + "25e100001"

// longOperand is next to 1, written with 100,000 digits behind the point: a
// coefficient of 100,001 digits and an exponent of -100,000, each of them
// beyond binary64 on its own. A reader that caps the exponent reads it as
// infinite. It is an operand only, for PostgreSQL's numeric has no room for its
// scale.
var longOperand = "1." + strings.Repeat("0", 99_999) + "1"

// longNumbers are the stored numbers that take many digits to write out, and so
// cost every filter over them milliseconds. They have documents and filters of
// their own (longNumberDocs).
var longNumbers = []string{longLiteral, "-" + longLiteral, "1e20000", "-1e20000"}

// storedNumbers are the other stored numbers. Each is also an operand.
var storedNumbers = []string{
	"0", "-0", "5", "5.0", "5.000000000000000000", "42", "42.0", "4.2e1", "100", "-50", "2.5", "0.1",
	// Around 2^53 and 2^54, where binary64 stops holding every whole number.
	"9007199254740991", "9007199254740993", "9007199254740993.0", "18014398509481987", "1000000000000010000",
	// The bounds of INTEGER, LONG and BIG_INTEGER, and one either side of each.
	"2147483646", "2147483647", "2147483648", "-2147483647", "-2147483648", "-2147483649",
	"9223372036854775806", "9223372036854775807", "9223372036854775808",
	"-9223372036854775807", "-9223372036854775808", "-9223372036854775809",
	"170141183460469231731687303715884105726", "170141183460469231731687303715884105727", "170141183460469231731687303715884105728",
	"-170141183460469231731687303715884105727", "-170141183460469231731687303715884105728", "-170141183460469231731687303715884105729",
	// The bounds of DOUBLE in magnitude, digits and scale, and beyond each.
	"9.99999999999998e292", "9.99999999999999e292", "1e293",
	"-9.99999999999998e292", "-9.99999999999999e292", "-1e293",
	"1e-292", "1e-293", "0.123456789012345", "0.1234567890123456", "123456789.012345", "123456789.0123456",
	// The bounds of BIG_DECIMAL, which are not symmetric, and one unit either side.
	"170141183460469231731.687303715884105726", "170141183460469231731.687303715884105727",
	"170141183460469231731.687303715884105728",
	"-170141183460469231731.687303715884105727", "-170141183460469231731.687303715884105728",
	"-170141183460469231731.687303715884105729",
	// The edges of binary64, and beyond them.
	"1e308", "1.7976931348623157e308", "1e309", "1e400", "-1e400", "1e-320", "1e-400", "-1e-400", "10e6144",
	// 20 to 40 digits at or beside the midpoint of two binary64 values, in
	// several spellings: a reader that drops digits lands on the wrong one.
	"167296.634425856245799", "1.67296634425856245799e5", "167296634425856245799e-15",
	"18446744073709553663", "18446744073709553664", "18446744073709553665", "1.8446744073709553665e19",
	"1267650600228229542234191560704", "1267650600228229542234191560705", "1.267650600228229542234191560705e30",
	"1234567.891000000177882611751556396484375", "1234567.891000000177882611751556396484376",
	"0.10000000000000001249000902703301107977", "123456789012345678901234567890123456789",
}

// operandNumbers are operands only. The first line is beyond what a store
// holds: cyoda-go refuses to store it, but a search may name it.
var operandNumbers = []string{
	"1e-20000", "-1e-20000", "1e2000000000", "1e-2000000000", "-5e-16384", "0e2000000000",
	"1e20000", "9", "101", "12.5", "18014398509481986.5", "1e6145",
}

// PushdownStoredNumbers returns the stored numbers of the corpus as raw JSON
// literals, for a plugin's own test of how its query language reads a number.
func PushdownStoredNumbers() []string {
	return slices.Concat(storedNumbers, longNumbers)
}

// storedSortNumbers are the stored numbers at the edges of the numeric sort
// value ([spi.NumberSortValue]): beyond float64 and below its smallest
// subnormal, at the thresholds where the value becomes ±Inf and 0 and the
// literals just inside them, two literals either side of the midpoint of 1 and
// the next float64, more digits than float64 holds, and an exponent that only
// a long coefficient brings back into range.
var storedSortNumbers = func() []string {
	pow2 := func(n uint) *big.Int { return new(big.Int).Lsh(big.NewInt(1), n) }
	overflow := new(big.Int).Sub(pow2(1024), pow2(970)) // the midpoint of the largest float64 and 2^1024
	belowOverflow := new(big.Int).Sub(overflow, big.NewInt(1))
	// 2^-1075, half the smallest subnormal, is 5^1075 / 10^1075.
	fives := new(big.Int).Exp(big.NewInt(5), big.NewInt(1075), nil).String()
	halfSubnormal := "0." + strings.Repeat("0", 1075-len(fives)) + fives
	return []string{
		"1e400", "-1e400", "1e-400", "-1e-400", "-0", "0", "5", "5.0", "-1", "42", "1e-320",
		overflow.String(), "-" + overflow.String(), belowOverflow.String(), "-" + belowOverflow.String(),
		halfSubnormal, halfSubnormal + "1", "-" + halfSubnormal + "1",
		"1.00000000000000011102230246251565404236316680908203124", "1.00000000000000011102230246251565404236316680908203126",
		"167296.634425856245799", "1.67296634425856245799e5", "123456789012345678901234567890123456789",
		longLiteral, "-" + longLiteral,
	}
}()

// SortNumbers returns the stored numbers of the sort corpus as raw JSON
// literals, for a plugin's own test of its numeric sort key against
// [spi.NumberSortValue].
func SortNumbers() []string {
	return slices.Clone(storedSortNumbers)
}

const (
	corpusUUID     = "550e8400-e29b-41d4-a716-446655440000"
	otherUUID      = "550e8400-e29b-41d4-a716-446655440001"
	corpusTimeUUID = "c232ab00-9414-11ec-b3c8-9f6bdeced846"
	otherTimeUUID  = "c232ab01-9414-11ec-b3c8-9f6bdeced846"
)

// storedTexts are the stored strings. Each is also an operand, except that a
// UUID operand has one spelling only.
var storedTexts = []string{
	"", "a", "b", "A", "ab", "abc", "ABC", "abcabc", "bc", "z", "{", " ", " abc", "abc ",
	// Characters with a meaning in a pattern, a quote and a line break.
	"a%c", "a_c", `a\c`, "a'c", `a"c`, "a\nc",
	// Text that reads as another kind of value.
	"42", "42.0", "5", "9", "101", "1e400", "true", "false", "null",
	// Prefixes whose last byte is 0xBF, so the byte after it is not UTF-8, and
	// the code points that follow them.
	"п", "пa", "р", "привет", "¿", "¿x", "À", "\u007f", "\u007fx", "\u0080",
	// Around the surrogate gap and at the last code point.
	"퟿", "퟿x", "", "￿", "\U00010000", "\U0010FFFF", "\U0010FFFF\U0010FFFF", "a\U0010FFFF", "a\U0010FFFFb",
	"😀", "😀a", "😁", "é", "é",
	// Text that looks like a date or a time and is none: an invalid day, 29
	// February of a common year, hour 24, minute or second 60, an offset
	// without its colon, a lower-case t or z.
	"2024-13", "2024-02-30", "24:00", "999", "2023-02-29", "1900-02-29", "2024-04-31", "00:60", "10:00:60",
	"2023-02-29T10:00Z", "2024-01-01T24:00:00", "2024-01-01T24:00:00Z", "2024-01-01T00:60:00Z", "2024-01-01T00:00:60Z",
	"2024-01-01T00:00:00+0100", "2024-01-01t00:00:00Z", "2024-01-01T00:00:00z",
	// One UUID in both cases and in three forms that are no UUID to the
	// kernel (braces, a urn, bare digits), and others, three of them
	// time-based.
	corpusUUID, "550E8400-E29B-41D4-A716-446655440000", "{550e8400-e29b-41d4-a716-446655440000}",
	"urn:uuid:550e8400-e29b-41d4-a716-446655440000", "550e8400e29b41d4a716446655440000", otherUUID,
	corpusTimeUUID, "C232AB00-9414-11EC-B3C8-9F6BDECED846", otherTimeUUID,
}

// storedTemporals are the stored strings of each temporal type, several of
// them one value in two spellings. Each is also an operand. Besides ordinary
// values each type has the years 0000 and 9999, a value before 1970, and the
// spellings the kernel reads as one value: a one-digit hour, "," for ".", a
// fraction of 1 to 9 digits, with trailing zeros, and of 10 digits, which is
// cut to 9; "Z", "+00:00" and "-00:00"; an offset of 24 hours or of minute 60;
// a zoned date-time without seconds. Two instants leave the years 0000 to 9999
// in UTC. 29 February is a date of a leap year only, 2000 among them.
var storedTemporals = []struct {
	typ   spi.DataType
	texts []string
}{
	{spi.Year, []string{"1969", "2023", "2024", "2025", "0000", "9999"}},
	{spi.YearMonth, []string{"2023-12", "2024-01", "2024-09", "2024-10", "0000-01", "9999-12", "1969-12"}},
	{spi.LocalDate, []string{
		"1969-12-31", "2023-12-31", "2024-01-01", "2024-09-01", "2024-09-09", "2024-09-10",
		"0000-01-01", "9999-12-31", "2024-02-29", "2000-02-29",
	}},
	{spi.LocalDateTime, []string{
		"2024-01-01T00:00", "2024-01-01T00:00:00", "2024-01-01T00:00:00.000",
		"2024-09-09T10:11", "2024-09-09T10:11:12.3456", "1970-01-01T10:11:00",
		"2024-01-01T5:00:00", "2024-01-01T05:00:00", "2024-01-01T00:00:00,5", "2024-01-01T00:00:00.500000000",
		"2024-01-01T00:00:00.123456789", "2024-01-01T00:00:00.1234567891", "0000-01-01T00:00:00",
		"9999-12-31T23:59:59.999999999", "1969-12-31T23:59:59.9", "2024-02-29T00:00",
	}},
	{spi.LocalTime, []string{
		"00:00", "00:00:00", "10:11", "10:11:00.000", "10:11:12.3456", "23:59:59.999999999",
		"10:00", "10:00:00", "5:00", "05:00", "10:00:00,5", "10:00:00.5", "00:00:00.000000001", "23:59:59.9999999999",
	}},
	{spi.ZonedDateTime, []string{
		"2024-01-01T00:00Z", "2024-01-01T00:00:00Z", "2024-01-01T01:00:00+01:00", "2023-12-31T19:00-05:00",
		"2024-01-01T00:00:00.0005Z", "2024-01-01T00:00:00.001Z", "2024-09-09T10:11:12.3456+02:00",
		"2024-01-01T00:00:00+00:00", "2024-01-01T00:00:00-00:00", "2024-01-01T5:00:00Z", "2024-01-01T05:00:00Z",
		"2024-01-01T00:00:00,5Z", "2024-01-01T00:00:00.500000000Z", "2024-01-01T00:00:00.123456789Z",
		"2024-01-01T00:00:00.1234567891Z", "0000-01-01T00:00:00Z", "9999-12-31T23:59:59.999999999Z",
		"0000-01-01T00:00:00+01:00", "9999-12-31T23:59:59-05:00", "1969-12-31T23:59:59.9Z", "2024-02-29T10:00Z",
		"2024-01-01T00:00:00+24:00", "2024-01-01T00:00:00+00:60", "2024-01-01T00:00:00+24:60",
	}},
}

// PushdownStoredStrings returns every string the corpus stores, the dates and
// times of each type among them, for a plugin's own test of how its query
// language reads a stored string.
func PushdownStoredStrings() []string {
	out := slices.Clone(storedTexts)
	for _, t := range storedTemporals {
		out = append(out, t.texts...)
	}
	for _, c := range namedPushdownCases {
		for _, raw := range c.stored {
			var s string
			if json.Unmarshal([]byte(raw), &s) == nil {
				out = append(out, s)
			}
		}
	}
	return out
}

// storedOthers are stored values that are neither a number nor a string.
var storedOthers = []string{"true", "false", "null", "[]", "[5]", `["abc"]`, "{}", `{"x":5}`}

// copiedValues are stored under nestedPaths as well as under "v".
var copiedValues = []string{"5", "1e400", `"42"`, "true", `"пa"`}

var nestedPaths = []string{"a.b", "tags[0]", "obj.0"}

// oddDocuments have one of nestedPaths in another shape, or no field of the
// corpus at all.
var oddDocuments = []string{
	`{"other":1}`, `{"a":5}`, `{"a":null}`, `{"a":{"b":null}}`,
	`{"tags":[]}`, `{"tags":{"0":5}}`, `{"tags":["5","abc",5]}`, `{"tags":5}`, `{"tags":"abc"}`, `{"tags":true}`,
	`{"obj":[5]}`, `{"obj":{"1":5}}`,
	`{"v[0]":5,"a.b":5,"obj.0":5}`,
}

var corpusStates = []string{"", "available", "Available", "shipped", "доставлено", "\U0010FFFF"}

// pushdownDoc is one document of the corpus.
type pushdownDoc struct {
	path  string // filter path of the stored value; "" when raw is the whole document
	raw   string // raw JSON
	state string
	// transition is the entity's TransitionForLatestSave.
	transition string
	// outsideTx saves the entity outside a transaction, so that it has no
	// transaction id.
	outsideTx bool
}

func (d pushdownDoc) data() []byte {
	if d.path == "" {
		return []byte(d.raw)
	}
	hops, err := spi.ParseFilterPath(d.path)
	if err != nil {
		panic(fmt.Sprintf("spitest: corpus path %q: %v", d.path, err))
	}
	raw := d.raw
	for _, hop := range slices.Backward(hops) {
		for range hop.Subs { // the corpus stores under subscript 0 only
			raw = "[" + raw + "]"
		}
		raw = `{"` + hop.Name + `":` + raw + `}`
	}
	return []byte(raw)
}

func (d pushdownDoc) String() string {
	if d.path == "" {
		return abbreviate(d.raw)
	}
	return d.path + " = " + abbreviate(d.raw)
}

// abbreviate cuts a long text for a message, between characters.
func abbreviate(s string) string {
	const keep = 48
	if len(s) <= 2*keep {
		return s
	}
	cut := keep
	for !utf8.RuneStart(s[cut]) {
		cut--
	}
	return fmt.Sprintf("%s... (%d bytes)", s[:cut], len(s))
}

// quoteJSON is s as a JSON string, its characters as they are.
func quoteJSON(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		panic(fmt.Sprintf("spitest: corpus text %q: %v", s, err))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// pushdownDocs are the documents the generated filters run over. The states
// and transitions rotate at different rates, so that they do not go together.
// The values of the named cases are among them, for the named filters.
func pushdownDocs() []pushdownDoc {
	var docs []pushdownDoc
	for _, n := range storedNumbers {
		docs = append(docs, pushdownDoc{path: "v", raw: n})
	}
	for _, s := range storedTexts {
		docs = append(docs, pushdownDoc{path: "v", raw: quoteJSON(s)})
	}
	for _, t := range storedTemporals {
		for _, s := range t.texts {
			docs = append(docs, pushdownDoc{path: "v", raw: quoteJSON(s)})
		}
	}
	for _, o := range storedOthers {
		docs = append(docs, pushdownDoc{path: "v", raw: o})
	}
	for _, c := range namedPushdownCases {
		for _, raw := range c.stored {
			d := pushdownDoc{path: "v", raw: raw, outsideTx: slices.Contains(c.outsideTx, raw)}
			if raw != longLiteral && !slices.Contains(docs, d) {
				docs = append(docs, d)
			}
		}
	}
	for _, p := range nestedPaths {
		for _, raw := range copiedValues {
			docs = append(docs, pushdownDoc{path: p, raw: raw})
		}
	}
	for _, o := range oddDocuments {
		docs = append(docs, pushdownDoc{raw: o})
	}
	for i := range docs {
		docs[i].state = corpusStates[i%len(corpusStates)]
		docs[i].transition = corpusStates[(i/len(corpusStates))%len(corpusStates)]
	}
	return docs
}

// longNumberDocs store longNumbers beside values around them.
func longNumberDocs() []pushdownDoc {
	var docs []pushdownDoc
	for _, raw := range slices.Concat(longNumbers, []string{"2", "3", "0", "1e400", `"2.5"`}) {
		docs = append(docs, pushdownDoc{path: "v", raw: raw})
	}
	return docs
}

// longNumberFilters compare the values of longNumberDocs under every numeric
// type with a number near each, and with the long literals themselves.
func longNumberFilters() []spi.Filter {
	var out []spi.Filter
	for _, declared := range numericDeclared {
		for _, n := range []string{"2.5", "-2.5", "0", "1e20000", "-1e19999", longLiteral, longOperand} {
			for _, op := range compareOps {
				out = append(out, compareLeaf(op, "v", json.Number(n), declared...))
			}
		}
		for _, op := range rangeOps {
			out = append(out,
				rangeLeaf(op, "v", json.Number("2"), json.Number("3"), declared...),
				rangeLeaf(op, "v", json.Number("-2.5"), json.Number(longLiteral), declared...),
				rangeLeaf(op, "v", json.Number(longOperand), json.Number("3"), declared...),
				rangeLeaf(op, "v", json.Number("1e400"), json.Number("1e20000"), declared...))
		}
	}
	return out
}

// --- Leaves ----------------------------------------------------------------

// operatorNames are the request's names of the ops the suite uses.
var operatorNames = map[spi.FilterOp]string{
	spi.FilterEq: "EQUALS", spi.FilterNe: "NOT_EQUAL",
	spi.FilterGt: "GREATER_THAN", spi.FilterGte: "GREATER_OR_EQUAL", spi.FilterLt: "LESS_THAN", spi.FilterLte: "LESS_OR_EQUAL",
	spi.FilterBetween: "BETWEEN", spi.FilterBetweenInclusive: "BETWEEN_INCLUSIVE",
	spi.FilterContains: "CONTAINS", spi.FilterStartsWith: "STARTS_WITH", spi.FilterEndsWith: "ENDS_WITH",
	spi.FilterNotContains: "NOT_CONTAINS", spi.FilterIContains: "ICONTAINS",
	spi.FilterIsNull: "IS_NULL", spi.FilterNotNull: "NOT_NULL",
}

// leafOf translates cond as a search request is translated, so that a leaf of
// the suite is stamped like one a backend is handed in production.
func leafOf(op spi.FilterOp, cond predicate.Condition, fields map[string]spi.FieldDescriptor) spi.Filter {
	f, err := spi.ConditionToFilter(cond, fields)
	if err != nil || f.Op != op {
		panic(fmt.Sprintf("spitest: the condition of a %s leaf translates to %s: %v", op, describeFilter(f), err))
	}
	return f
}

// dataLeaf is a leaf on a document field whose declared types are given.
func dataLeaf(op spi.FilterOp, path string, value any, declared []spi.DataType) spi.Filter {
	// The model records the type of an array's elements once, under [*].
	key := "$." + strings.ReplaceAll(path, "[0]", "[*]")
	f := leafOf(op, &predicate.SimpleCondition{JsonPath: "$." + path, OperatorType: operatorNames[op], Value: value},
		map[string]spi.FieldDescriptor{key: {Path: key, Types: declared}})
	if !slices.Equal(f.Declared, declared) {
		panic(fmt.Sprintf("spitest: the leaf on %s has the declared types %v, want %v", path, f.Declared, declared))
	}
	return f
}

func compareLeaf(op spi.FilterOp, path string, operand any, declared ...spi.DataType) spi.Filter {
	return dataLeaf(op, path, operand, declared)
}

func rangeLeaf(op spi.FilterOp, path string, lo, hi any, declared ...spi.DataType) spi.Filter {
	return dataLeaf(op, path, []any{lo, hi}, declared)
}

func presenceLeaf(op spi.FilterOp, path string, declared ...spi.DataType) spi.Filter {
	return dataLeaf(op, path, nil, declared)
}

// metaLeaf is a leaf on a metadata field. operand is nil for a presence test.
func metaLeaf(op spi.FilterOp, field string, operand any) spi.Filter {
	return leafOf(op, &predicate.LifecycleCondition{Field: field, OperatorType: operatorNames[op], Value: operand}, nil)
}

func metaRangeLeaf(op spi.FilterOp, field string, lo, hi any) spi.Filter {
	return metaLeaf(op, field, []any{lo, hi})
}

func groupOf(op spi.FilterOp, children ...spi.Filter) spi.Filter {
	return spi.Filter{Op: op, Children: children}
}

// describeFilter writes f for a message: the declared types, the field, the op
// and the operand, a string operand in quotes and a JSON number without.
func describeFilter(f spi.Filter) string {
	switch f.Op {
	case spi.FilterAnd, spi.FilterOr, spi.FilterNot:
		parts := make([]string, len(f.Children))
		for i, c := range f.Children {
			parts[i] = describeFilter(c)
		}
		return strings.ToUpper(string(f.Op)) + "(" + strings.Join(parts, ", ") + ")"
	}
	field := f.Path
	if f.Source == spi.SourceMeta {
		field = "meta " + field
	}
	out := fmt.Sprintf("%s %s %s", describeDeclared(f.Declared), field, f.Op)
	switch {
	case len(f.Values) > 0:
		for _, v := range f.Values {
			out += " " + describeOperand(v)
		}
	case f.Value != nil:
		out += " " + describeOperand(f.Value)
	}
	return out
}

func describeDeclared(types []spi.DataType) string {
	names := make([]string, len(types))
	for i, t := range types {
		names[i] = t.String()
	}
	return "[" + strings.Join(names, ", ") + "]"
}

func describeOperand(v any) string {
	if s, ok := v.(string); ok {
		return fmt.Sprintf("%q", abbreviate(s))
	}
	return abbreviate(spi.OperandString(v))
}

// --- Named cases -----------------------------------------------------------

// pushdownCase is one way a pushed predicate can lose a row. Each stored value
// is in a document of its own, in a field with the case's name, so every case
// runs over one model and a document of one case is absent in all others.
type pushdownCase struct {
	name   string
	stored []string // raw JSON values
	// states are the entity states of the stored values, in their order;
	// every state is "available" when states is nil.
	states []string
	// outsideTx are the stored values saved outside a transaction, which have
	// no transaction id.
	outsideTx []string
	checks    []pushdownCheck
}

// pushdownCheck is one filter and the stored values it selects, written by
// hand. A check that selects nothing proves nothing, so want is never empty.
type pushdownCheck struct {
	filter spi.Filter
	want   []string
}

var namedPushdownCases = []pushdownCase{
	{
		name:   "OperandAboveFloat64",
		stored: []string{"5", "1e308"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterLt, "OperandAboveFloat64", json.Number("1e400"), spi.UnboundDecimal), []string{"5", "1e308"}},
		},
	},
	{
		name:   "StoredAboveFloat64",
		stored: []string{"1e400", "5"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterGt, "StoredAboveFloat64", json.Number("100"), spi.UnboundDecimal), []string{"1e400"}},
		},
	},
	{
		// The operand as binary64 is 18014398509481988, above the stored value.
		name:   "FractionalOperandBesideLargeInteger",
		stored: []string{"18014398509481987"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterGt, "FractionalOperandBesideLargeInteger", json.Number("18014398509481986.5"), spi.Long), []string{"18014398509481987"}},
		},
	},
	{
		name:   "LargeIntegerWrittenWithFraction",
		stored: []string{"9007199254740993.0"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "LargeIntegerWrittenWithFraction", json.Number("9007199254740993"), spi.Long), []string{"9007199254740993.0"}},
		},
	},
	{
		name:   "TwentyDigitDecimal",
		stored: []string{"167296.634425856245799"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "TwentyDigitDecimal", json.Number("167296.634425856245799"), spi.UnboundDecimal), []string{"167296.634425856245799"}},
		},
	},
	{
		name:   "LongLiteralHugeExponent",
		stored: []string{longLiteral},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "LongLiteralHugeExponent", json.Number("2.5"), spi.Double), []string{longLiteral}},
		},
	},
	{
		// The operand is a little above 1.
		name:   "LongOperandLiteral",
		stored: []string{"5", "1"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterGt, "LongOperandLiteral", json.Number(longOperand), spi.UnboundDecimal), []string{"5"}},
			{rangeLeaf(spi.FilterBetween, "LongOperandLiteral", json.Number(longOperand), json.Number("10"), spi.Integer), []string{"5"}},
		},
	},
	{
		// On a field of numbers and text, a number operand compares with the
		// stored numbers only and a string operand with the stored text only,
		// "42" < "5" byte by byte.
		name:   "NumberAndTextOnMixedField",
		stored: []string{"42", "42.0", `"42"`, "100", `"5"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "NumberAndTextOnMixedField", json.Number("42"), spi.Integer, spi.String), []string{"42", "42.0"}},
			{compareLeaf(spi.FilterEq, "NumberAndTextOnMixedField", "42", spi.Integer, spi.String), []string{`"42"`}},
			{compareLeaf(spi.FilterGt, "NumberAndTextOnMixedField", json.Number("42"), spi.Integer, spi.String), []string{"100"}},
			{compareLeaf(spi.FilterGt, "NumberAndTextOnMixedField", "42", spi.Integer, spi.String), []string{`"5"`}},
			{compareLeaf(spi.FilterLt, "NumberAndTextOnMixedField", json.Number("50"), spi.Integer, spi.String), []string{"42", "42.0"}},
			{rangeLeaf(spi.FilterBetween, "NumberAndTextOnMixedField", json.Number("1"), json.Number("50"), spi.Integer, spi.String), []string{"42", "42.0"}},
			{rangeLeaf(spi.FilterBetween, "NumberAndTextOnMixedField", "1", "50", spi.Integer, spi.String), []string{`"42"`, `"5"`}},
		},
	},
	{
		// A boolean operand compares with the stored booleans only, and a
		// string operand with the stored text only.
		name:   "BooleanAndTextOnMixedField",
		stored: []string{"true", "false", `"true"`, "1"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "BooleanAndTextOnMixedField", true, spi.Boolean), []string{"true"}},
			{compareLeaf(spi.FilterEq, "BooleanAndTextOnMixedField", false, spi.Boolean, spi.String), []string{"false"}},
			{compareLeaf(spi.FilterEq, "BooleanAndTextOnMixedField", "true", spi.Boolean, spi.String), []string{`"true"`}},
		},
	},
	{
		// Every text ends with "", and a number is not text.
		name:   "EndsWithEmpty",
		stored: []string{`"abc"`, `""`, "5"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEndsWith, "EndsWithEmpty", "", spi.String), []string{`"abc"`, `""`}},
		},
	},
	{
		// On a field of years and dates, a year operand compares with the
		// stored years only and a date operand with the stored dates only.
		name:   "YearAndDateField",
		stored: []string{`"2023"`, `"2024"`, `"2025"`, `"2024-09-09"`, `"2024-09-10"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterGte, "YearAndDateField", "2024-09-09", spi.Year, spi.LocalDate), []string{`"2024-09-09"`, `"2024-09-10"`}},
			{compareLeaf(spi.FilterLt, "YearAndDateField", "2024-09-10", spi.Year, spi.LocalDate), []string{`"2024-09-09"`}},
			{compareLeaf(spi.FilterGte, "YearAndDateField", "2024", spi.Year, spi.LocalDate), []string{`"2024"`, `"2025"`}},
			{compareLeaf(spi.FilterEq, "YearAndDateField", "2024", spi.Year, spi.LocalDate), []string{`"2024"`}},
			{rangeLeaf(spi.FilterBetweenInclusive, "YearAndDateField", "2023", "2025", spi.Year, spi.LocalDate), []string{`"2023"`, `"2024"`, `"2025"`}},
			{compareLeaf(spi.FilterEq, "YearAndDateField", "2024-09-09", spi.LocalDate), []string{`"2024-09-09"`}},
		},
	},
	{
		// On a field of instants and text, an instant operand compares with
		// the stored instants only, and other text with the stored text that
		// is no instant: "2024-01" is a year and month, which the field does
		// not declare, so it is text there. 01:00+01:00 is 00:00Z.
		name:   "DateOperandOnMixedField",
		stored: []string{`"2024-01"`, `"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`, `"2024-01-02T00:00:00Z"`, `"abc"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "DateOperandOnMixedField", "2024-01", spi.ZonedDateTime, spi.String), []string{`"2024-01"`}},
			{compareLeaf(spi.FilterEq, "DateOperandOnMixedField", "2024-01-01T00:00:00Z", spi.ZonedDateTime, spi.String), []string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`}},
			{compareLeaf(spi.FilterLt, "DateOperandOnMixedField", "2024-01-01T00:30:00Z", spi.ZonedDateTime, spi.String), []string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`}},
			{compareLeaf(spi.FilterLt, "DateOperandOnMixedField", "abc", spi.ZonedDateTime, spi.String), []string{`"2024-01"`}},
		},
	},
	{
		// Dates and times compare at full precision. The stored instants are
		// 100ns apart, and 01:00:00.0000002+01:00 is 00:00:00.0000002Z: a
		// comparison cut to the millisecond or the microsecond finds them
		// all equal.
		name: "SubMillisecondDates",
		stored: []string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T00:00:00.0000001Z"`, `"2024-01-01T00:00:00.0000002Z"`,
			`"2024-01-01T01:00:00.0000002+01:00"`, `"2024-01-01T00:00:00.0000003Z"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "SubMillisecondDates", "2024-01-01T00:00:00Z", spi.ZonedDateTime), []string{`"2024-01-01T00:00:00Z"`}},
			{compareLeaf(spi.FilterEq, "SubMillisecondDates", "2024-01-01T00:00:00.0000002Z", spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00.0000002Z"`, `"2024-01-01T01:00:00.0000002+01:00"`}},
			{compareLeaf(spi.FilterNe, "SubMillisecondDates", "2024-01-01T00:00:00.0000002Z", spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T00:00:00.0000001Z"`, `"2024-01-01T00:00:00.0000003Z"`}},
			{compareLeaf(spi.FilterGt, "SubMillisecondDates", "2024-01-01T00:00:00.0000001Z", spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00.0000002Z"`, `"2024-01-01T01:00:00.0000002+01:00"`, `"2024-01-01T00:00:00.0000003Z"`}},
			{compareLeaf(spi.FilterGte, "SubMillisecondDates", "2024-01-01T00:00:00.0000003Z", spi.ZonedDateTime), []string{`"2024-01-01T00:00:00.0000003Z"`}},
			{compareLeaf(spi.FilterLt, "SubMillisecondDates", "2024-01-01T00:00:00.0000002Z", spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T00:00:00.0000001Z"`}},
			{compareLeaf(spi.FilterLte, "SubMillisecondDates", "2024-01-01T00:00:00.0000001Z", spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T00:00:00.0000001Z"`}},
			{rangeLeaf(spi.FilterBetween, "SubMillisecondDates", "2024-01-01T00:00:00.0000001Z", "2024-01-01T00:00:00.0000003Z", spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00.0000002Z"`, `"2024-01-01T01:00:00.0000002+01:00"`}},
			{rangeLeaf(spi.FilterBetweenInclusive, "SubMillisecondDates", "2024-01-01T00:00:00.0000002Z", "2024-01-01T00:00:00.0000003Z", spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00.0000002Z"`, `"2024-01-01T01:00:00.0000002+01:00"`, `"2024-01-01T00:00:00.0000003Z"`}},
		},
	},
	{
		// A string operator tests the stored text the field types as String,
		// never a stored date.
		name:   "StringOpOnDateAndTextField",
		stored: []string{`"2024-09-09"`, `"2024-x"`, `"x-09-0"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterStartsWith, "StringOpOnDateAndTextField", "2024-", spi.LocalDate, spi.String), []string{`"2024-x"`}},
			{compareLeaf(spi.FilterContains, "StringOpOnDateAndTextField", "-09-0", spi.LocalDate, spi.String), []string{`"x-09-0"`}},
		},
	},
	{
		// On a field of instants and text, text is compared with the stored
		// text only. A test of the plain stored text also finds the instant
		// under CONTAINS and GREATER_THAN, and loses it under NOT_CONTAINS: an
		// instant is not text, so it matches although its text holds "2024".
		name:   "MixedTextAndDates",
		stored: []string{`"2024-01-01T00:00:00Z"`, `"2024x"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "MixedTextAndDates", "2024x", spi.ZonedDateTime, spi.String), []string{`"2024x"`}},
			{compareLeaf(spi.FilterContains, "MixedTextAndDates", "2024", spi.ZonedDateTime, spi.String), []string{`"2024x"`}},
			{compareLeaf(spi.FilterGt, "MixedTextAndDates", "2", spi.ZonedDateTime, spi.String), []string{`"2024x"`}},
			{compareLeaf(spi.FilterNotContains, "MixedTextAndDates", "2024", spi.ZonedDateTime, spi.String), []string{`"2024-01-01T00:00:00Z"`}},
		},
	},
	{
		// A write outside a transaction has no transaction id: the field is
		// absent there, not an empty text, so a negative operator does not
		// match it either.
		name:      "EmptyTransactionId",
		stored:    []string{`"inside"`, `"outside"`},
		outsideTx: []string{`"outside"`},
		checks: []pushdownCheck{
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyTransactionId"), metaLeaf(spi.FilterIsNull, "transactionId", nil)), []string{`"outside"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyTransactionId"), metaLeaf(spi.FilterNotNull, "transactionId", nil)), []string{`"inside"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyTransactionId"), metaLeaf(spi.FilterNe, "transactionId", otherUUID)), []string{`"inside"`}},
		},
	},
	{
		// An empty state is absent too. As a text it would sort before every
		// other and start with the empty operand.
		name:   "EmptyState",
		stored: []string{`"none"`, `"some"`},
		states: []string{"", "available"},
		checks: []pushdownCheck{
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyState"), metaLeaf(spi.FilterIsNull, "state", nil)), []string{`"none"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyState"), metaLeaf(spi.FilterNotNull, "state", nil)), []string{`"some"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyState"), metaLeaf(spi.FilterLt, "state", "b")), []string{`"some"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyState"), metaLeaf(spi.FilterStartsWith, "state", "")), []string{`"some"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "EmptyState"), metaLeaf(spi.FilterNe, "state", "b")), []string{`"some"`}},
		},
	},
	{
		name:   "UUIDSpelling",
		stored: []string{`"550E8400-E29B-41D4-A716-446655440000"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "UUIDSpelling", corpusUUID, spi.UUIDType), []string{`"550E8400-E29B-41D4-A716-446655440000"`}},
		},
	},
	{
		// One unit below the negated maximum, so abs(v) <= max refuses it.
		name:   "BigDecimalMinimum",
		stored: []string{"-170141183460469231731.687303715884105728"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "BigDecimalMinimum", json.Number("-170141183460469231731.687303715884105728"), spi.BigDecimal), []string{"-170141183460469231731.687303715884105728"}},
			{compareLeaf(spi.FilterLt, "BigDecimalMinimum", json.Number("1e400"), spi.BigDecimal), []string{"-170141183460469231731.687303715884105728"}},
		},
	},
	{
		// PostgreSQL's numeric refuses to read these operands.
		name:   "OperandBeyondDecimalColumn",
		stored: []string{"0", "5"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterGt, "OperandBeyondDecimalColumn", json.Number("-5e-16384"), spi.UnboundDecimal), []string{"0", "5"}},
			{compareLeaf(spi.FilterLt, "OperandBeyondDecimalColumn", json.Number("1e2000000000"), spi.UnboundDecimal), []string{"0", "5"}},
			{rangeLeaf(spi.FilterBetween, "OperandBeyondDecimalColumn", json.Number("0e2000000000"), json.Number("10"), spi.UnboundDecimal), []string{"5"}},
		},
	},
	{
		// A "[0]" subscript addresses the first element of an array and
		// nothing of a scalar, of an object (a key "0" included) or of a
		// missing value. The value is under "a", so that it can be missing
		// while the case's own field keeps the other cases' documents out.
		name: "PositionOfANonArray",
		stored: []string{
			`{"a":[5]}`, `{"a":["x"]}`, `{"a":5}`, `{"a":"x"}`, `{"a":{"0":5}}`, `{}`,
		},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "PositionOfANonArray.a[0]", json.Number("5"), spi.Integer), []string{`{"a":[5]}`}},
			{compareLeaf(spi.FilterEq, "PositionOfANonArray.a[0]", "x", spi.String), []string{`{"a":["x"]}`}},
			{compareLeaf(spi.FilterGt, "PositionOfANonArray.a[0]", json.Number("4"), spi.Integer), []string{`{"a":[5]}`}},
			{presenceLeaf(spi.FilterNotNull, "PositionOfANonArray.a[0]"), []string{`{"a":[5]}`, `{"a":["x"]}`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "PositionOfANonArray"),
				presenceLeaf(spi.FilterIsNull, "PositionOfANonArray.a[0]")), []string{`{"a":5}`, `{"a":"x"}`, `{"a":{"0":5}}`, `{}`}},
		},
	},
	{
		// A text operand may hold U+0000, which no stored text holds. Text
		// compares byte by byte, so "b" < "b\x00" < "ba", and no stored text
		// equals, contains, starts with or ends with an operand that holds
		// U+0000. A backend that cuts the operand at U+0000 compares with
		// "b", "a" or "": the checks then lose a row or gain one. The state
		// of each value is a text of its own, for the same tests on a
		// metadata field: "a", "ab", "b", "ba" and "be".
		//
		// A NOT is never pushed, so a leaf under one is always re-checked.
		// Each operator is therefore also tested in an OR with an EQUALS
		// "c", which is pushed whole: the U+0000 leaf selects nothing, and
		// cut at U+0000 it selects other rows of the case. On state the OR
		// sits under the case's own field, which keeps the other cases'
		// documents out.
		name:   "TextOperandHoldingNUL",
		stored: []string{`"a"`, `"ab"`, `"b"`, `"ba"`, `"c"`},
		states: []string{"a", "ab", "b", "ba", "be"},
		checks: []pushdownCheck{
			{groupOf(spi.FilterAnd, compareLeaf(spi.FilterStartsWith, "TextOperandHoldingNUL", "b", spi.String),
				groupOf(spi.FilterNot, compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "b\x00", spi.String))), []string{`"b"`, `"ba"`}},
			{groupOf(spi.FilterOr, compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "b\x00", spi.String),
				compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String)), []string{`"c"`}},
			{compareLeaf(spi.FilterLt, "TextOperandHoldingNUL", "b\x00", spi.String), []string{`"a"`, `"ab"`, `"b"`}},
			{compareLeaf(spi.FilterLte, "TextOperandHoldingNUL", "b\x00", spi.String), []string{`"a"`, `"ab"`, `"b"`}},
			{compareLeaf(spi.FilterGt, "TextOperandHoldingNUL", "b\x00", spi.String), []string{`"ba"`, `"c"`}},
			{compareLeaf(spi.FilterGte, "TextOperandHoldingNUL", "b\x00", spi.String), []string{`"ba"`, `"c"`}},
			{groupOf(spi.FilterAnd, compareLeaf(spi.FilterContains, "TextOperandHoldingNUL", "b", spi.String),
				groupOf(spi.FilterNot, compareLeaf(spi.FilterContains, "TextOperandHoldingNUL", "b\x00", spi.String))), []string{`"ab"`, `"b"`, `"ba"`}},
			{groupOf(spi.FilterAnd, compareLeaf(spi.FilterStartsWith, "TextOperandHoldingNUL", "a", spi.String),
				groupOf(spi.FilterNot, compareLeaf(spi.FilterStartsWith, "TextOperandHoldingNUL", "a\x00", spi.String))), []string{`"a"`, `"ab"`}},
			{groupOf(spi.FilterAnd, compareLeaf(spi.FilterEndsWith, "TextOperandHoldingNUL", "b", spi.String),
				groupOf(spi.FilterNot, compareLeaf(spi.FilterEndsWith, "TextOperandHoldingNUL", "\x00b", spi.String))), []string{`"ab"`, `"b"`}},
			{rangeLeaf(spi.FilterBetween, "TextOperandHoldingNUL", "a\x00", "b\x00", spi.String), []string{`"ab"`, `"b"`}},
			{rangeLeaf(spi.FilterBetweenInclusive, "TextOperandHoldingNUL", "a\x00", "b\x00", spi.String), []string{`"ab"`, `"b"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterGt, "state", "ab"),
				groupOf(spi.FilterNot, metaLeaf(spi.FilterEq, "state", "b\x00"))), []string{`"b"`, `"ba"`, `"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterLt, "state", "b\x00")), []string{`"a"`, `"ab"`, `"b"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterLte, "state", "b\x00")), []string{`"a"`, `"ab"`, `"b"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterGt, "state", "b\x00")), []string{`"ba"`, `"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterGte, "state", "b\x00")), []string{`"ba"`, `"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterContains, "state", "b"),
				groupOf(spi.FilterNot, metaLeaf(spi.FilterContains, "state", "b\x00"))), []string{`"ab"`, `"b"`, `"ba"`, `"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterStartsWith, "state", "a"),
				groupOf(spi.FilterNot, metaLeaf(spi.FilterStartsWith, "state", "a\x00"))), []string{`"a"`, `"ab"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaLeaf(spi.FilterEndsWith, "state", "e"),
				groupOf(spi.FilterNot, metaLeaf(spi.FilterEndsWith, "state", "\x00e"))), []string{`"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				metaRangeLeaf(spi.FilterBetween, "state", "a\x00", "b\x00")), []string{`"ab"`, `"b"`}},
			{groupOf(spi.FilterOr, compareLeaf(spi.FilterContains, "TextOperandHoldingNUL", "b\x00", spi.String),
				compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String)), []string{`"c"`}},
			{groupOf(spi.FilterOr, compareLeaf(spi.FilterStartsWith, "TextOperandHoldingNUL", "a\x00", spi.String),
				compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String)), []string{`"c"`}},
			{groupOf(spi.FilterOr, compareLeaf(spi.FilterEndsWith, "TextOperandHoldingNUL", "b\x00", spi.String),
				compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String)), []string{`"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				groupOf(spi.FilterOr, metaLeaf(spi.FilterEq, "state", "b\x00"),
					compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String))), []string{`"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				groupOf(spi.FilterOr, metaLeaf(spi.FilterContains, "state", "b\x00"),
					compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String))), []string{`"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				groupOf(spi.FilterOr, metaLeaf(spi.FilterStartsWith, "state", "a\x00"),
					compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String))), []string{`"c"`}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "TextOperandHoldingNUL"),
				groupOf(spi.FilterOr, metaLeaf(spi.FilterEndsWith, "state", "b\x00"),
					compareLeaf(spi.FilterEq, "TextOperandHoldingNUL", "c", spi.String))), []string{`"c"`}},
		},
	},
	{
		// On a field of dates and text, a date condition compares the stored
		// dates by value, and a string that is no date (29 February of a
		// common year, a one-digit month) is text there, which the date
		// condition does not select and a text condition does.
		name:   "DateKeyMixedField",
		stored: []string{`"2024-01-01"`, `"2024-01-02"`, `"2024-02-29"`, `"2023-02-29"`, `"2024-1-01"`, `"abc"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "DateKeyMixedField", "2024-01-01", spi.LocalDate, spi.String), []string{`"2024-01-01"`}},
			{compareLeaf(spi.FilterGt, "DateKeyMixedField", "2024-01-01", spi.LocalDate, spi.String), []string{`"2024-01-02"`, `"2024-02-29"`}},
			{compareLeaf(spi.FilterLt, "DateKeyMixedField", "2024-02-01", spi.LocalDate, spi.String), []string{`"2024-01-01"`, `"2024-01-02"`}},
			{rangeLeaf(spi.FilterBetweenInclusive, "DateKeyMixedField", "2023-01-01", "2024-02-29", spi.LocalDate, spi.String),
				[]string{`"2024-01-01"`, `"2024-01-02"`, `"2024-02-29"`}},
			{compareLeaf(spi.FilterEq, "DateKeyMixedField", "2023-02-29", spi.LocalDate, spi.String), []string{`"2023-02-29"`}},
			{compareLeaf(spi.FilterGt, "DateKeyMixedField", "2024", spi.LocalDate, spi.String), []string{`"2024-1-01"`, `"abc"`}},
		},
	},
	{
		// On a field of dates and instants, a condition of one type compares
		// the stored values of that type only: the date 2024-01-01 and the
		// instant 2024-01-01T00:00:00Z have one key value, of two types. A
		// local date-time is of neither type.
		name: "DateKeyTwoDateTypes",
		stored: []string{`"2024-01-01"`, `"2024-01-02"`, `"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`,
			`"2024-01-02T00:00:00Z"`, `"2024-01-01T00:00:00"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "DateKeyTwoDateTypes", "2024-01-01", spi.LocalDate, spi.ZonedDateTime), []string{`"2024-01-01"`}},
			{compareLeaf(spi.FilterGte, "DateKeyTwoDateTypes", "2024-01-01", spi.LocalDate, spi.ZonedDateTime), []string{`"2024-01-01"`, `"2024-01-02"`}},
			{compareLeaf(spi.FilterEq, "DateKeyTwoDateTypes", "2024-01-01T00:00:00Z", spi.LocalDate, spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`}},
			{compareLeaf(spi.FilterLt, "DateKeyTwoDateTypes", "2024-01-01T12:00:00Z", spi.LocalDate, spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`}},
			{rangeLeaf(spi.FilterBetweenInclusive, "DateKeyTwoDateTypes", "2023-12-31T00:00:00Z", "2024-01-02T00:00:00Z", spi.LocalDate, spi.ZonedDateTime),
				[]string{`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`, `"2024-01-02T00:00:00Z"`}},
		},
	},
	{
		// A number, a boolean and null at a path of dates are no date of any
		// type, though 2024 and 20240101 read like one.
		name:   "DateKeyNonStrings",
		stored: []string{"2024", "20240101", "true", "false", "null", `"2024"`, `"2024-01-01"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "DateKeyNonStrings", "2024", spi.Year), []string{`"2024"`}},
			{compareLeaf(spi.FilterGte, "DateKeyNonStrings", "0000", spi.Year), []string{`"2024"`}},
			{compareLeaf(spi.FilterGte, "DateKeyNonStrings", "0000-01-01", spi.LocalDate), []string{`"2024-01-01"`}},
			{rangeLeaf(spi.FilterBetweenInclusive, "DateKeyNonStrings", "0000-01-01", "9999-12-31", spi.LocalDate), []string{`"2024-01-01"`}},
		},
	},
}

// refusedOperandCases are leaves whose operand has no type on the field that
// the operator applies to. [spi.Prepare] refuses each with
// [spi.ErrOperandTypeMismatch]: no value is converted from one JSON type to
// another, and a date or time operand is written in the declared type's own
// format.
var refusedOperandCases = []struct {
	name   string
	filter spi.Filter
}{
	{"QuotedNumberEquals", compareLeaf(spi.FilterEq, "v", "42", spi.Integer)},
	{"QuotedNumberWithFraction", compareLeaf(spi.FilterEq, "v", "42.0", spi.Integer)},
	{"QuotedNumberOrders", compareLeaf(spi.FilterGt, "v", "42", spi.Integer)},
	{"QuotedNumberRange", rangeLeaf(spi.FilterBetween, "v", "9", "101", spi.Integer)},
	{"QuotedBoolean", compareLeaf(spi.FilterEq, "v", "true", spi.Boolean)},
	{"NumberOnBoolean", compareLeaf(spi.FilterEq, "v", json.Number("1"), spi.Boolean)},
	{"BooleanOrders", compareLeaf(spi.FilterGt, "v", false, spi.Boolean)},
	{"UUIDOrders", compareLeaf(spi.FilterLt, "v", corpusUUID, spi.UUIDType)},
	{"BooleanOperandOfContains", compareLeaf(spi.FilterContains, "v", true, spi.String)},
	{"BooleanOperandOfStartsWith", compareLeaf(spi.FilterStartsWith, "v", true, spi.String)},
	{"BooleanOperandOfEndsWith", compareLeaf(spi.FilterEndsWith, "v", true, spi.String)},
	{"NumberOperandOnTextField", compareLeaf(spi.FilterGt, "v", json.Number("0"), spi.String)},
	{"NumberRangeOnTextField", rangeLeaf(spi.FilterBetween, "v", json.Number("1"), json.Number("5"), spi.String)},
	{"RangeOfTwoKinds", rangeLeaf(spi.FilterBetween, "v", json.Number("1"), "5", spi.Integer, spi.String)},
	{"RangeOfTwoTypes", rangeLeaf(spi.FilterBetween, "v", "2024-01-01", "zzz", spi.LocalDate, spi.String)},
	{"DateOperandOnYearField", compareLeaf(spi.FilterGte, "v", "2024-09-09", spi.Year)},
	{"FirstDayOnYearField", compareLeaf(spi.FilterEq, "v", "2024-01-01", spi.Year)},
	{"DateRangeOnYearField", rangeLeaf(spi.FilterBetweenInclusive, "v", "2023-06-01", "2024-06-01", spi.Year)},
	{"OffsetOnLocalDateTimeField", compareLeaf(spi.FilterEq, "v", "2024-01-01T10:00:00+02:00", spi.LocalDateTime)},
	{"StartsWithOnDateField", compareLeaf(spi.FilterStartsWith, "v", "2024-", spi.LocalDate)},
	{"ContainsOnDateField", compareLeaf(spi.FilterContains, "v", "-09-0", spi.LocalDate)},
	{"EndsWithOnDateField", compareLeaf(spi.FilterEndsWith, "v", "-10", spi.LocalDate)},
	{"ContainsOnNumberField", compareLeaf(spi.FilterContains, "v", "5", spi.Integer)},
	{"CoarseDateOnCreationDate", metaLeaf(spi.FilterLt, "creationDate", "2099-01-01")},
	{"CoarseRangeOnLastUpdateTime", metaRangeLeaf(spi.FilterBetween, "lastUpdateTime", "2001", "2099")},
	{"ContainsOnCreationDate", metaLeaf(spi.FilterContains, "creationDate", "2024")},
	{"NumberOnState", metaLeaf(spi.FilterEq, "state", json.Number("5"))},
	{"TextOnId", metaLeaf(spi.FilterEq, "id", "abc")},
	{"StartsWithOnId", metaLeaf(spi.FilterStartsWith, "id", "ab")},
	{"OrderingOnId", metaLeaf(spi.FilterGt, "id", corpusUUID)},
	{"RangeOnTransactionId", metaRangeLeaf(spi.FilterBetween, "transactionId", corpusUUID, otherUUID)},
	{"NoDeclaredType", compareLeaf(spi.FilterEq, "v", "a")},
}

// namedPushdownDocs are the documents of cases.
func namedPushdownDocs(cases []pushdownCase) []pushdownDoc {
	var docs []pushdownDoc
	for _, c := range cases {
		for i, raw := range c.stored {
			state := "available"
			if c.states != nil {
				state = c.states[i]
			}
			docs = append(docs, pushdownDoc{path: c.name, raw: raw, state: state, outsideTx: slices.Contains(c.outsideTx, raw)})
		}
	}
	return docs
}

// namedFiltersOnV are the filters of the named cases over "v", the field of
// the generated filters: a path that starts at the case's field starts at "v".
func namedFiltersOnV() []spi.Filter {
	var out []spi.Filter
	for _, c := range namedPushdownCases {
		var onV func(f spi.Filter) spi.Filter
		onV = func(f spi.Filter) spi.Filter {
			if rest, ok := strings.CutPrefix(f.Path, c.name); ok && (rest == "" || rest[0] == '.' || rest[0] == '[') {
				f.Path = "v" + rest
			}
			f.Children = slices.Clone(f.Children)
			for i := range f.Children {
				f.Children[i] = onV(f.Children[i])
			}
			return f
		}
		for _, check := range c.checks {
			out = append(out, onV(check.filter))
		}
	}
	return out
}

// --- Generated filters -----------------------------------------------------

// pushdownSeed seeds every random choice of the suite.
const pushdownSeed = 1_000_003

// pushdownOperand is an operand and the kind of value its text spells. The
// kinds are stated here and not taken from the kernel: they decide which
// filters have to be valid.
type pushdownOperand struct {
	value      any
	uuid       bool
	isTemporal bool
	temporal   spi.DataType // the subtype, when isTemporal
}

// typeOn is the type the operand has on a field of the declared types: a JSON
// number has the field's numeric types, a boolean BOOLEAN, and a string its
// own date or time type, else STRING, else UUID when it spells one. No value
// is converted from one JSON type to another.
func (o pushdownOperand) typeOn(declared []spi.DataType) (spi.DataType, bool) {
	switch o.value.(type) {
	case json.Number:
		if i := slices.IndexFunc(declared, spi.IsNumeric); i >= 0 {
			return declared[i], true
		}
		return 0, false
	case bool:
		return spi.Boolean, slices.Contains(declared, spi.Boolean)
	}
	switch {
	case o.isTemporal && slices.Contains(declared, o.temporal):
		return o.temporal, true
	case slices.Contains(declared, spi.String):
		return spi.String, true
	case o.uuid && slices.Contains(declared, spi.UUIDType):
		return spi.UUIDType, true
	}
	return 0, false
}

// sameType reports whether two operands have one type on the field: a
// numeric type stands for them all.
func sameType(a, b spi.DataType) bool {
	return a == b || (spi.IsNumeric(a) && spi.IsNumeric(b))
}

// orders reports whether the ordering operators apply to the type t:
// BOOLEAN and UUID have equality only.
func orders(t spi.DataType) bool {
	return t != spi.Boolean && t != spi.UUIDType
}

// ownTexts are the stored strings of the temporal type t.
func ownTexts(t spi.DataType) []string {
	for _, s := range storedTemporals {
		if s.typ == t {
			return s.texts
		}
	}
	panic(fmt.Sprintf("spitest: the corpus stores no %s", t))
}

func isTemporalType(t spi.DataType) bool {
	return slices.ContainsFunc(temporalDeclared, func(d []spi.DataType) bool { return d[0] == t })
}

func numberOperand(n string) pushdownOperand {
	return pushdownOperand{value: json.Number(n)}
}

func textOperands() []pushdownOperand {
	out := []pushdownOperand{{value: true}, {value: false}}
	for _, s := range storedTexts {
		out = append(out, pushdownOperand{
			value: s,
			uuid:  s == corpusUUID || s == otherUUID || s == corpusTimeUUID || s == otherTimeUUID,
		})
	}
	// No stored text holds U+0000, and an operand may.
	out = append(out, pushdownOperand{value: "b\x00"}, pushdownOperand{value: "\x00"})
	for _, t := range storedTemporals {
		for _, s := range t.texts {
			out = append(out, pushdownOperand{value: s, isTemporal: true, temporal: t.typ})
		}
	}
	return out
}

var numericDeclared = [][]spi.DataType{
	{spi.Integer}, {spi.Long}, {spi.BigInteger}, {spi.UnboundInteger},
	{spi.Double}, {spi.BigDecimal}, {spi.UnboundDecimal},
	{spi.Integer, spi.String}, {spi.Long, spi.Double},
}

var temporalDeclared = [][]spi.DataType{
	{spi.Year}, {spi.YearMonth}, {spi.LocalDate}, {spi.LocalDateTime}, {spi.LocalTime}, {spi.ZonedDateTime},
}

// textDeclared are the fields a string or boolean operand is generated for.
// CHARACTER and TIME_UUID are never declared on a data field, and no operand
// has either type.
var textDeclared = slices.Concat([][]spi.DataType{
	{spi.String}, {spi.Boolean}, {spi.UUIDType},
	{spi.Integer, spi.String}, {spi.ZonedDateTime, spi.String}, {spi.LocalDate, spi.String},
	{spi.LocalDate, spi.ZonedDateTime},
}, temporalDeclared)

var (
	// compareOps has equality first.
	compareOps  = []spi.FilterOp{spi.FilterEq, spi.FilterNe, spi.FilterGt, spi.FilterGte, spi.FilterLt, spi.FilterLte}
	rangeOps    = []spi.FilterOp{spi.FilterBetween, spi.FilterBetweenInclusive}
	presenceOps = []spi.FilterOp{spi.FilterIsNull, spi.FilterNotNull}
	// stringOps are the pushed string operators, then some the kernel decides.
	stringOps = []spi.FilterOp{spi.FilterContains, spi.FilterStartsWith, spi.FilterEndsWith, spi.FilterNotContains, spi.FilterIContains}
)

// pushdownFilters builds the generated filters: every operand under every
// declared set it has a type on and every comparison op that applies to the
// type, then ranges, string operators, nested paths, metadata fields, and
// groups of all these. anchor is the metadata of one stored entity, whose
// values the metadata operands are built around.
func pushdownFilters(rng *rand.Rand, anchor spi.EntityMeta) []spi.Filter {
	texts := textOperands()
	numbers := make([]pushdownOperand, 0, len(storedNumbers)+len(operandNumbers))
	for _, n := range slices.Concat(storedNumbers, operandNumbers) {
		numbers = append(numbers, numberOperand(n))
	}

	var out []spi.Filter
	add := func(f ...spi.Filter) { out = append(out, f...) }

	for _, declared := range numericDeclared {
		for _, o := range numbers {
			for _, op := range compareOps {
				add(compareLeaf(op, "v", o.value, declared...))
			}
		}
		add(rangeLeaves(rng, "v", numbers, declared)...)
	}
	for _, declared := range textDeclared {
		typed := operandsFor(texts, declared)
		for _, o := range typed {
			typ, _ := o.typeOn(declared)
			for _, op := range compareOps {
				if isEquality(op) || orders(typ) {
					add(compareLeaf(op, "v", o.value, declared...))
				}
			}
		}
		add(rangeLeaves(rng, "v", typed, declared)...)
		if isTemporalType(declared[0]) {
			own := ownTexts(declared[0])
			for _, op := range rangeOps {
				add(rangeLeaf(op, "v", slices.Min(own), slices.Max(own), declared...))
			}
		}
	}
	for _, declared := range slices.Concat(numericDeclared, textDeclared) {
		for _, op := range presenceOps {
			add(presenceLeaf(op, "v", declared...))
		}
	}
	for _, o := range texts {
		if _, ok := o.value.(string); !ok {
			continue // a string operator takes text
		}
		for _, op := range stringOps {
			add(compareLeaf(op, "v", o.value, spi.String))
		}
		// On a field that also declares another type, a string operator
		// tests the stored text that the field types as STRING.
		add(compareLeaf(pick(rng, stringOps), "v", o.value, spi.Integer, spi.String))
		add(compareLeaf(pick(rng, stringOps), "v", o.value, spi.ZonedDateTime, spi.String))
	}
	for _, s := range []string{"", "2024", "2024-09", "-09", "T", ":11", "Z", "00"} {
		for _, op := range stringOps {
			add(compareLeaf(op, "v", s, spi.LocalDate, spi.String))
		}
	}
	for _, path := range append([]string{"absent", "tags[*]"}, nestedPaths...) {
		for _, op := range presenceOps {
			add(presenceLeaf(op, path))
		}
	}
	for _, path := range append([]string{"tags[*]"}, nestedPaths...) {
		add(nestedLeaves(path)...)
	}
	add(metaLeaves(anchor)...)
	add(groupFilters(rng, out, 1000)...)
	return out
}

func isEquality(op spi.FilterOp) bool {
	return op == spi.FilterEq || op == spi.FilterNe
}

func pick[T any](rng *rand.Rand, from []T) T { return from[rng.IntN(len(from))] }

// operandsFor are the operands that have a type on the declared types.
func operandsFor(from []pushdownOperand, declared []spi.DataType) []pushdownOperand {
	var out []pushdownOperand
	for _, o := range from {
		if _, ok := o.typeOn(declared); ok {
			out = append(out, o)
		}
	}
	return out
}

// rangeLeaves pairs every operand of an ordered type with a random one of the
// same type, the lower first except in one pair of eight, and with itself.
func rangeLeaves(rng *rand.Rand, path string, operands []pushdownOperand, declared []spi.DataType) []spi.Filter {
	var out []spi.Filter
	for _, o := range operands {
		typ, ok := o.typeOn(declared)
		if !ok || !orders(typ) {
			continue
		}
		peers := slices.DeleteFunc(slices.Clone(operands), func(p pushdownOperand) bool {
			t, ok := p.typeOn(declared)
			return !ok || !sameType(t, typ)
		})
		lo, hi := o.value, pick(rng, peers).value
		if operandLess(hi, lo) != (rng.IntN(8) == 0) {
			lo, hi = hi, lo
		}
		out = append(out,
			rangeLeaf(pick(rng, rangeOps), path, lo, hi, declared...),
			rangeLeaf(spi.FilterBetweenInclusive, path, o.value, o.value, declared...))
	}
	return out
}

// operandLess orders two operands of one type: JSON numbers as numbers, and
// strings as text.
func operandLess(a, b any) bool {
	an, aNumber := a.(json.Number)
	bn, bNumber := b.(json.Number)
	if aNumber && bNumber {
		ad, aErr := spi.ParseDecimal(string(an))
		bd, bErr := spi.ParseDecimal(string(bn))
		if aErr == nil && bErr == nil {
			return ad.Cmp(bd) < 0
		}
	}
	return spi.OperandString(a) < spi.OperandString(b)
}

// nestedLeaves are the operands of copiedValues, and a value near each, on one
// of the paths that hold them.
func nestedLeaves(path string) []spi.Filter {
	var out []spi.Filter
	for _, op := range compareOps {
		for _, n := range []string{"5", "5.0", "42", "1e400", "1e309"} {
			out = append(out,
				compareLeaf(op, path, json.Number(n), spi.UnboundDecimal),
				compareLeaf(op, path, json.Number(n), spi.Double),
				compareLeaf(op, path, json.Number(n), spi.Integer, spi.String),
				compareLeaf(op, path, n, spi.Integer, spi.String))
		}
		for _, s := range []string{"42", "пa", "п", "abc"} {
			out = append(out, compareLeaf(op, path, s, spi.String))
		}
		out = append(out, compareLeaf(op, path, "true", spi.Boolean, spi.String))
		if isEquality(op) {
			out = append(out, compareLeaf(op, path, true, spi.Boolean), compareLeaf(op, path, true, spi.Boolean, spi.String))
		}
	}
	for _, op := range rangeOps {
		out = append(out,
			rangeLeaf(op, path, json.Number("4.5"), json.Number("1e401"), spi.UnboundDecimal),
			rangeLeaf(op, path, json.Number("4"), json.Number("1e500"), spi.UnboundDecimal),
			rangeLeaf(op, path, "4", "р", spi.String))
	}
	for _, op := range stringOps {
		for _, s := range []string{"", "п", "a", "4", "42"} {
			out = append(out, compareLeaf(op, path, s, spi.String))
		}
	}
	return out
}

// metaLeaves are the filters on metadata, around the values of anchor.
func metaLeaves(anchor spi.EntityMeta) []spi.Filter {
	var out []spi.Filter
	texts := map[string][]string{
		"state":                   slices.Concat(corpusStates, []string{"avail", "able", "AVAILABLE", "дост", "z"}),
		"transitionForLatestSave": slices.Concat(corpusStates, []string{"ship", "ped", "n"}),
	}
	for _, field := range spi.MetaFieldNames() {
		for _, op := range presenceOps {
			out = append(out, metaLeaf(op, field, nil))
		}
		operands := texts[field]
		for i, s := range operands {
			for _, op := range slices.Concat(compareOps, stringOps) {
				out = append(out, metaLeaf(op, field, s))
			}
			for _, op := range rangeOps {
				next := operands[(i+1)%len(operands)]
				out = append(out, metaRangeLeaf(op, field, min(s, next), max(s, next)))
			}
		}
	}
	ids := map[string]string{"id": anchor.ID, "transactionId": anchor.TransactionID}
	for _, field := range slices.Sorted(maps.Keys(ids)) {
		id := ids[field]
		// The anchor's own id in both cases, and one that no entity has.
		for _, s := range []string{id, strings.ToUpper(id), otherUUID} {
			out = append(out, metaLeaf(spi.FilterEq, field, s), metaLeaf(spi.FilterNe, field, s))
		}
	}
	instants := map[string]time.Time{"creationDate": anchor.CreationDate, "lastUpdateTime": anchor.LastModifiedDate}
	for _, field := range slices.Sorted(maps.Keys(instants)) {
		at := instants[field]
		instant := func(d time.Duration) string { return at.Add(d).UTC().Format(time.RFC3339Nano) }
		// The stamp itself, and values just before and after it down to the
		// nanosecond: dates compare at full precision.
		operands := []string{
			instant(-time.Millisecond), instant(-time.Microsecond), instant(-time.Nanosecond), instant(0),
			instant(time.Nanosecond), instant(time.Microsecond), instant(time.Millisecond),
			at.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano),
			"2023-01-01T00:00:00Z", "2024-01-01T00:00:00+02:00", "2099-01-01T00:00:00Z",
		}
		for i, s := range operands {
			for _, op := range compareOps {
				out = append(out, metaLeaf(op, field, s))
			}
			for _, op := range rangeOps {
				for _, hi := range operands[i:] {
					out = append(out, metaRangeLeaf(op, field, s, hi))
				}
			}
		}
		out = append(out, metaRangeLeaf(spi.FilterBetween, field, "2001-01-01T00:00:00Z", "2099-01-01T00:00:00Z"))
	}
	return out
}

// groupFilters builds n groups over random leaves: a pushed leaf beside one the
// kernel decides, an OR that can be pushed only whole, a NOT over a leaf that
// may be a superset, and one level more of each.
func groupFilters(rng *rand.Rand, leaves []spi.Filter, n int) []spi.Filter {
	leaf := func() spi.Filter { return pick(rng, leaves) }
	shapes := []func() spi.Filter{
		func() spi.Filter { return groupOf(spi.FilterAnd, leaf(), leaf()) },
		func() spi.Filter { return groupOf(spi.FilterOr, leaf(), leaf()) },
		func() spi.Filter { return groupOf(spi.FilterNot, leaf()) },
		func() spi.Filter { return groupOf(spi.FilterAnd, leaf(), groupOf(spi.FilterNot, leaf())) },
		func() spi.Filter { return groupOf(spi.FilterOr, leaf(), groupOf(spi.FilterNot, leaf())) },
		func() spi.Filter { return groupOf(spi.FilterAnd, leaf(), groupOf(spi.FilterOr, leaf(), leaf())) },
		func() spi.Filter { return groupOf(spi.FilterOr, groupOf(spi.FilterAnd, leaf(), leaf()), leaf()) },
		func() spi.Filter { return groupOf(spi.FilterNot, groupOf(spi.FilterOr, leaf(), leaf())) },
	}
	out := []spi.Filter{
		{}, // matches everything
		groupOf(spi.FilterAnd),
		groupOf(spi.FilterOr),
		groupOf(spi.FilterAnd, leaf(), groupOf(spi.FilterAnd)),
		groupOf(spi.FilterOr, leaf(), groupOf(spi.FilterAnd)),
	}
	for i := range n {
		out = append(out, shapes[i%len(shapes)]())
	}
	return out
}

// isGroup reports whether f is not a leaf: a tree op, or the zero Filter.
func isGroup(f spi.Filter) bool {
	return f.Op == "" || f.Op == spi.FilterAnd || f.Op == spi.FilterOr || f.Op == spi.FilterNot
}

// hasLeaf reports whether f tests anything.
func hasLeaf(f spi.Filter) bool {
	return !isGroup(f) || slices.ContainsFunc(f.Children, hasLeaf)
}

// sampleFilters chooses n of the generated filters for a state that does not
// run them all. The named filters are always in it; so is every prefix test on
// text, because each prefix has an upper bound of its own; and so is a leaf for
// every op, field and declared set, one that selects a row of v if there is
// one. The others are random.
func sampleFilters(rng *rand.Rand, v *pushdownView, filters []spi.Filter, n int) []spi.Filter {
	out := namedFiltersOnV()
	type kind struct {
		op              spi.FilterOp
		field, declared string
	}
	var kinds []kind
	byKind := map[kind][]spi.Filter{}
	for _, f := range filters {
		if isGroup(f) {
			continue
		}
		if f.Op == spi.FilterStartsWith && f.Source == spi.SourceData && f.Path == "v" && slices.Equal(f.Declared, []spi.DataType{spi.String}) {
			out = append(out, f)
			continue
		}
		k := kind{op: f.Op, field: string(f.Source) + " " + f.Path, declared: describeDeclared(f.Declared)}
		if byKind[k] == nil {
			kinds = append(kinds, k)
		}
		byKind[k] = append(byKind[k], f)
	}
	for _, k := range kinds {
		leaves := byKind[k]
		rng.Shuffle(len(leaves), func(i, j int) { leaves[i], leaves[j] = leaves[j], leaves[i] })
		i := slices.IndexFunc(leaves, func(f spi.Filter) bool {
			ids, err := v.kernel(f)
			return err == nil && len(ids) > 0
		})
		out = append(out, leaves[max(i, 0)])
	}
	for len(out) < n {
		out = append(out, pick(rng, filters))
	}
	return out
}

// --- Fuzz inputs -----------------------------------------------------------

// pushdownFuzzInput is one fuzz input. op, declared, field, shape and other
// choose from the tables below, modulo their length.
type pushdownFuzzInput struct {
	op, declared, field uint8
	shape               uint8 // the group around the leaf
	other               uint8 // the op of the group's second leaf
	// a and b are the operand, b the upper bound of a range. The second leaf
	// has them the other way round.
	a, b string
	// quoted sends a string on a field that also declares a string type,
	// where a and b would otherwise go as the JSON number or boolean they
	// spell.
	quoted bool
}

var (
	fuzzOps = slices.Concat([]spi.FilterOp{
		spi.FilterEq, spi.FilterGt, spi.FilterGte, spi.FilterLt, spi.FilterLte, spi.FilterNe,
		spi.FilterBetween, spi.FilterBetweenInclusive,
		spi.FilterContains, spi.FilterStartsWith, spi.FilterEndsWith,
	}, presenceOps)
	fuzzDeclared = slices.Concat(numericDeclared, textDeclared)
	fuzzFields   = slices.Concat([]string{"v", "a.b", "tags[0]", "obj.0"}, spi.MetaFieldNames())
	// fuzzShapes are the groups around one leaf, or two; the first is none.
	fuzzShapes = []func(a, b spi.Filter) spi.Filter{
		func(a, _ spi.Filter) spi.Filter { return a },
		func(a, _ spi.Filter) spi.Filter { return groupOf(spi.FilterNot, a) },
		func(a, b spi.Filter) spi.Filter { return groupOf(spi.FilterAnd, a, b) },
		func(a, b spi.Filter) spi.Filter { return groupOf(spi.FilterOr, a, b) },
		func(a, b spi.Filter) spi.Filter { return groupOf(spi.FilterAnd, a, groupOf(spi.FilterNot, b)) },
		func(a, b spi.Filter) spi.Filter { return groupOf(spi.FilterOr, a, groupOf(spi.FilterNot, b)) },
		func(a, b spi.Filter) spi.Filter { return groupOf(spi.FilterNot, groupOf(spi.FilterOr, a, b)) },
	}
)

// fuzzIndex is the position of x in one of the tables above.
func fuzzIndex[T any](table []T, is func(T) bool) uint8 {
	i := slices.IndexFunc(table, is)
	if i < 0 {
		panic("spitest: a fuzz seed names an entry that its table does not have")
	}
	return uint8(i)
}

// pushdownFuzzSeeds has inputs for every op, declared set, field and shape, so
// that a run without the fuzzing engine covers those too.
func pushdownFuzzSeeds() []pushdownFuzzInput {
	seed := func(op spi.FilterOp, field, a, b string, quoted bool, declared ...spi.DataType) pushdownFuzzInput {
		in := pushdownFuzzInput{
			op:    fuzzIndex(fuzzOps, func(o spi.FilterOp) bool { return o == op }),
			field: fuzzIndex(fuzzFields, func(f string) bool { return f == field }),
			a:     a, b: b, quoted: quoted,
		}
		if len(declared) > 0 {
			in.declared = fuzzIndex(fuzzDeclared, func(d []spi.DataType) bool { return slices.Equal(d, declared) })
		}
		return in
	}
	seeds := []pushdownFuzzInput{
		seed(spi.FilterEq, "v", "42", "", false, spi.Integer),
		seed(spi.FilterGt, "v", "18014398509481986.5", "", false, spi.Long),
		seed(spi.FilterGte, "v", "9007199254740993", "", false, spi.BigInteger),
		seed(spi.FilterLt, "v", "1e2000000000", "", false, spi.UnboundInteger),
		seed(spi.FilterLte, "v", "0.12345678901234567", "", false, spi.Double),
		seed(spi.FilterEq, "v", "-170141183460469231731.687303715884105728", "", false, spi.BigDecimal),
		seed(spi.FilterLt, "v", "1e400", "", false, spi.UnboundDecimal),
		seed(spi.FilterGt, "v", "-5e-16384", "", false, spi.UnboundDecimal),
		seed(spi.FilterBetween, "v", "0e2000000000", "10", false, spi.UnboundDecimal),
		seed(spi.FilterBetweenInclusive, "v", "9", "101", true, spi.Integer, spi.String),
		seed(spi.FilterEq, "v", "4.2e1", "", false, spi.Long, spi.Double),
		seed(spi.FilterNe, "v", "abc", "", true, spi.String),
		seed(spi.FilterGte, "v", "п", "", true, spi.String),
		seed(spi.FilterEq, "v", "true", "", false, spi.Boolean),
		seed(spi.FilterEq, "v", corpusUUID, "", true, spi.UUIDType),
		seed(spi.FilterLte, "v", "2024-01-01T00:00:00Z", "", true, spi.ZonedDateTime, spi.String),
		seed(spi.FilterStartsWith, "v", "2024-", "", true, spi.LocalDate, spi.String),
		seed(spi.FilterGte, "v", "2024", "", true, spi.Year),
		seed(spi.FilterLt, "v", "2024-09", "", true, spi.YearMonth),
		seed(spi.FilterEq, "v", "2024-09-09", "", true, spi.LocalDate),
		seed(spi.FilterGt, "v", "2024-01-01T00:00:00", "", false, spi.LocalDateTime),
		seed(spi.FilterBetween, "v", "00:00", "23:59", true, spi.LocalTime),
		seed(spi.FilterGte, "v", "2024-01-01T00:00:00.0005Z", "", true, spi.ZonedDateTime),
		seed(spi.FilterLt, "v", "2024-01-01T00:00:00+01:00", "", true, spi.LocalDate, spi.ZonedDateTime),
		seed(spi.FilterContains, "v", "a%", "", true, spi.String),
		seed(spi.FilterStartsWith, "v", "\U0010FFFF", "", true, spi.String),
		seed(spi.FilterLt, "v", "b\x00", "", true, spi.String),
		seed(spi.FilterEndsWith, "v", "", "", true, spi.String),
		seed(spi.FilterIsNull, "v", "", "", true, spi.String),
		seed(spi.FilterNotNull, "a.b", "", "", true, spi.LocalDate),
		seed(spi.FilterLt, "a.b", "1e400", "", false, spi.UnboundDecimal),
		seed(spi.FilterEq, "tags[0]", "5", "", false, spi.Double),
		seed(spi.FilterStartsWith, "obj.0", "п", "", true, spi.String),
		seed(spi.FilterStartsWith, "state", "avail", "", true),
		seed(spi.FilterEq, "transitionForLatestSave", "shipped", "", true),
		seed(spi.FilterNotNull, "transactionId", "", "", true),
		seed(spi.FilterEq, "id", corpusUUID, "", true),
		seed(spi.FilterLt, "creationDate", "2099-01-01T00:00:00Z", "", true),
		seed(spi.FilterBetween, "lastUpdateTime", "2001-01-01T00:00:00Z", "2099-01-01T00:00:00Z", true),
	}
	for shape := range fuzzShapes[1:] {
		s := seed(spi.FilterGt, "v", "42", "100", false, spi.Integer)
		s.shape, s.other = uint8(shape+1), fuzzIndex(fuzzOps, func(o spi.FilterOp) bool { return o == spi.FilterLt })
		seeds = append(seeds, s)
	}
	return seeds
}

// fuzzPushdownFilter builds the filter of one input, or reports false for an
// operand no request can carry: text that is not UTF-8. Text that holds U+0000
// is an operand like any other.
func fuzzPushdownFilter(in pushdownFuzzInput) (spi.Filter, bool) {
	for _, s := range []string{in.a, in.b} {
		if !utf8.ValidString(s) {
			return spi.Filter{}, false
		}
	}
	first, ok := fuzzLeaf(in, in.op, in.a, in.b)
	if !ok {
		return spi.Filter{}, false
	}
	shape := int(in.shape) % len(fuzzShapes)
	if shape == 0 {
		return first, true
	}
	second, ok := fuzzLeaf(in, in.other, in.b, in.a)
	return fuzzShapes[shape](first, second), ok
}

// fuzzLeaf builds one leaf on the field of in.
func fuzzLeaf(in pushdownFuzzInput, opIndex uint8, a, b string) (spi.Filter, bool) {
	op := fuzzOps[int(opIndex)%len(fuzzOps)]
	field := fuzzFields[int(in.field)%len(fuzzFields)]
	meta := slices.Contains(spi.MetaFieldNames(), field)
	// Every operand of a metadata field is a string, whatever its type.
	declared := []spi.DataType{spi.String}
	if !meta {
		declared = fuzzDeclared[int(in.declared)%len(fuzzDeclared)]
	}
	var operand any
	switch {
	case slices.Contains(presenceOps, op):
	case slices.Contains(rangeOps, op):
		operand = []any{fuzzOperand(a, in.quoted, declared), fuzzOperand(b, in.quoted, declared)}
	default:
		operand = fuzzOperand(a, in.quoted, declared)
	}
	if meta {
		return metaLeaf(op, field, operand), true
	}
	return dataLeaf(op, field, operand, declared), true
}

// fuzzOperand is s as the operand a request sends to a field of the declared
// types: the JSON boolean or number s spells where the field declares BOOLEAN
// or a numeric type, and a string otherwise. quoted sends the string where the
// field also declares a type a string has.
func fuzzOperand(s string, quoted bool, declared []spi.DataType) any {
	if quoted && slices.ContainsFunc(declared, func(t spi.DataType) bool { return !spi.IsNumeric(t) && t != spi.Boolean }) {
		return s
	}
	if (s == "true" || s == "false") && slices.Contains(declared, spi.Boolean) {
		return s == "true"
	}
	if s != "" && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) && json.Valid([]byte(s)) && strings.TrimSpace(s) == s &&
		slices.ContainsFunc(declared, spi.IsNumeric) {
		return json.Number(s)
	}
	return s
}
