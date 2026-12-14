package spitest

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	spi "github.com/cyoda/cyoda-go-spi"
)

// pushdown_corpus.go is the data of the pushdown suite (pushdown.go): the
// stored values, the operands, the named cases and the filters built from
// them. Numbers are raw JSON literals throughout, because how a number is
// written is part of what is tested and a Go number would lose it.

// longLiteral is 2.5 written with 100,000 zeros and an exponent that cancels
// them. A reader that caps the exponent reads it as 0.
var longLiteral = "0." + strings.Repeat("0", 100_000) + "25e100001"

// longNumbers are the stored numbers that take many digits to write out, and so
// cost every filter over them milliseconds. They have documents and filters of
// their own (longNumberDocs).
var longNumbers = []string{longLiteral, "-" + longLiteral, "1e20000", "-1e20000"}

// storedNumbers are the other stored numbers. Each is also an operand.
var storedNumbers = []string{
	"0", "-0", "5", "5.0", "5.000000000000000000", "42", "42.0", "4.2e1", "100", "-50", "2.5", "0.1",
	// Around 2^53 and 2^54, where binary64 stops holding every whole number.
	"9007199254740991", "9007199254740993", "9007199254740993.0", "18014398509481987", "1000000000000010000",
	// The bounds of INTEGER, LONG and BIG_INTEGER, and one beyond each.
	"2147483647", "2147483648", "-2147483648", "-2147483649",
	"9223372036854775807", "9223372036854775808", "-9223372036854775808", "-9223372036854775809",
	"170141183460469231731687303715884105727", "170141183460469231731687303715884105728",
	"-170141183460469231731687303715884105728", "-170141183460469231731687303715884105729",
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

const (
	corpusUUID     = "550e8400-e29b-41d4-a716-446655440000"
	otherUUID      = "550e8400-e29b-41d4-a716-446655440001"
	corpusTimeUUID = "c232ab00-9414-11ec-b3c8-9f6bdeced846"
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
	// Dates and instants, two of them the same instant.
	"2023", "2024-01", "2024-01-01", "2024-01-01T00:00:00Z", "2024-01-01T01:00:00+01:00", "2024-01-01T00:00:00.0005Z", "2024-01-01T00:00:00",
	// One UUID in every spelling the kernel reads, and two other UUIDs.
	corpusUUID, "550E8400-E29B-41D4-A716-446655440000", "{550e8400-e29b-41d4-a716-446655440000}",
	"urn:uuid:550e8400-e29b-41d4-a716-446655440000", "550e8400e29b41d4a716446655440000", otherUUID, corpusTimeUUID,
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
	`{"tags":[]}`, `{"tags":{"0":5}}`, `{"tags":["5","abc",5]}`, `{"obj":[5]}`, `{"obj":{"1":5}}`,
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
func pushdownDocs() []pushdownDoc {
	var docs []pushdownDoc
	for _, n := range storedNumbers {
		docs = append(docs, pushdownDoc{path: "v", raw: n})
	}
	for _, s := range storedTexts {
		docs = append(docs, pushdownDoc{path: "v", raw: quoteJSON(s)})
	}
	for _, o := range storedOthers {
		docs = append(docs, pushdownDoc{path: "v", raw: o})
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
// type with a number near each, and with the long literal itself.
func longNumberFilters() []spi.Filter {
	var out []spi.Filter
	for _, declared := range numericDeclared {
		for _, n := range []string{"2.5", "-2.5", "0", "1e20000", "-1e19999", longLiteral} {
			for _, op := range compareOps {
				out = append(out, compareLeaf(op, "v", json.Number(n), declared...))
			}
			out = append(out, compareLeaf(spi.FilterEq, "v", n, declared...))
		}
		for _, op := range rangeOps {
			out = append(out,
				rangeLeaf(op, "v", json.Number("2"), json.Number("3"), declared...),
				rangeLeaf(op, "v", "-2.5", longLiteral, declared...),
				rangeLeaf(op, "v", "1e400", "1e20000", declared...))
		}
	}
	return out
}

// --- Leaves ----------------------------------------------------------------

func compareLeaf(op spi.FilterOp, path string, operand any, declared ...spi.DataType) spi.Filter {
	return spi.Filter{Op: op, Source: spi.SourceData, Path: path, Value: operand, Declared: declared}
}

func rangeLeaf(op spi.FilterOp, path string, lo, hi any, declared ...spi.DataType) spi.Filter {
	return spi.Filter{Op: op, Source: spi.SourceData, Path: path, Values: []any{lo, hi}, Declared: declared}
}

func presenceLeaf(op spi.FilterOp, path string) spi.Filter {
	return spi.Filter{Op: op, Source: spi.SourceData, Path: path}
}

// metaLeaf is a comparison on a metadata field, stamped with the type
// [spi.ConditionToFilter] gives it.
func metaLeaf(op spi.FilterOp, field string, operand any) spi.Filter {
	f := spi.Filter{Op: op, Source: spi.SourceMeta, Path: field, Value: operand, Declared: []spi.DataType{spi.String}}
	if spi.IsTemporalMetaField(field) {
		f.Coercion, f.Declared = spi.CoerceTemporal, []spi.DataType{spi.ZonedDateTime}
	}
	return f
}

func metaRangeLeaf(op spi.FilterOp, field string, lo, hi any) spi.Filter {
	f := metaLeaf(op, field, nil)
	f.Values = []any{lo, hi}
	return f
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
	checks []pushdownCheck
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
		name:   "QuotedNumberEquals",
		stored: []string{"42", "42.0", "100"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "QuotedNumberEquals", "42", spi.Integer), []string{"42", "42.0"}},
			{compareLeaf(spi.FilterEq, "QuotedNumberEquals", "42.0", spi.Integer), []string{"42", "42.0"}},
		},
	},
	{
		// As text, "100" is below both "42" and "9".
		name:   "QuotedNumberOrders",
		stored: []string{"42", "100"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterGt, "QuotedNumberOrders", "42", spi.Integer), []string{"100"}},
			{rangeLeaf(spi.FilterBetween, "QuotedNumberOrders", "9", "101", spi.Integer), []string{"42", "100"}},
		},
	},
	{
		name:   "QuotedBoolean",
		stored: []string{"true", "false"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "QuotedBoolean", "true", spi.Boolean), []string{"true"}},
		},
	},
	{
		// The operand is a number for the stored numbers and text for the
		// stored text.
		name:   "QuotedNumberOnMixedField",
		stored: []string{"42", "42.0", `"42"`, "100"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterEq, "QuotedNumberOnMixedField", "42", spi.Integer, spi.String), []string{"42", "42.0", `"42"`}},
			{compareLeaf(spi.FilterEq, "QuotedNumberOnMixedField", "42.0", spi.Integer, spi.String), []string{"42", "42.0"}},
			{compareLeaf(spi.FilterGt, "QuotedNumberOnMixedField", "42", spi.Integer, spi.String), []string{"100"}},
		},
	},
	{
		// creationDate holds in every document, so the case's own field keeps
		// the other cases' documents out.
		name:   "CoarseTemporalMeta",
		stored: []string{"1"},
		checks: []pushdownCheck{
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "CoarseTemporalMeta"),
				metaLeaf(spi.FilterLt, "creationDate", "2099-01-01")), []string{"1"}},
			{groupOf(spi.FilterAnd, presenceLeaf(spi.FilterNotNull, "CoarseTemporalMeta"),
				metaRangeLeaf(spi.FilterBetween, "creationDate", "2001", "2099")), []string{"1"}},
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
		// To a string operator a boolean operand is the text "true".
		name:   "BooleanOperandOfStringOp",
		stored: []string{`"true"`, `"untrue"`, `"trueish"`, `"abc"`},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterContains, "BooleanOperandOfStringOp", true, spi.String), []string{`"true"`, `"untrue"`, `"trueish"`}},
			{compareLeaf(spi.FilterStartsWith, "BooleanOperandOfStringOp", true, spi.String), []string{`"true"`, `"trueish"`}},
			{compareLeaf(spi.FilterEndsWith, "BooleanOperandOfStringOp", true, spi.String), []string{`"true"`, `"untrue"`}},
		},
	},
	{
		// A stored text compares with the operand's text, byte by byte:
		// "-1" < "0" < "1" < "10" < "3" < "5" < "50" < "a". On a field that
		// also holds numbers, a stored number compares with it as a number.
		name:   "NumberOperandOnTextField",
		stored: []string{`"a"`, `"-1"`, `"10"`, `"3"`, "42"},
		checks: []pushdownCheck{
			{compareLeaf(spi.FilterGt, "NumberOperandOnTextField", json.Number("0"), spi.String), []string{`"a"`, `"10"`, `"3"`}},
			{compareLeaf(spi.FilterLt, "NumberOperandOnTextField", json.Number("5"), spi.String), []string{`"-1"`, `"10"`, `"3"`}},
			{rangeLeaf(spi.FilterBetween, "NumberOperandOnTextField", json.Number("1"), json.Number("5"), spi.String), []string{`"10"`, `"3"`}},
			{compareLeaf(spi.FilterGt, "NumberOperandOnTextField", json.Number("5"), spi.Integer, spi.String), []string{"42", `"a"`}},
			{rangeLeaf(spi.FilterBetween, "NumberOperandOnTextField", json.Number("1"), json.Number("50"), spi.Integer, spi.String), []string{"42", `"10"`, `"3"`}},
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
}

// namedPushdownDocs are the documents of every named case.
func namedPushdownDocs() []pushdownDoc {
	var docs []pushdownDoc
	for _, c := range namedPushdownCases {
		for _, raw := range c.stored {
			docs = append(docs, pushdownDoc{path: c.name, raw: raw, state: "available"})
		}
	}
	return docs
}

// --- Generated filters -----------------------------------------------------

// pushdownSeed seeds every random choice of the suite.
const pushdownSeed = 442_20261214

// pushdownOperand is an operand and the kinds of value it reads as. The kinds
// are stated here and not taken from the kernel: they decide which filters
// have to be valid.
type pushdownOperand struct {
	value                             any
	number, boolean, uuid, isTemporal bool
}

// readsAs reports whether the operand is a value of type t.
func (o pushdownOperand) readsAs(t spi.DataType) bool {
	switch {
	case spi.IsNumeric(t):
		return o.number
	case t == spi.String:
		return true
	case t == spi.Character:
		return utf8.RuneCountInString(spi.OperandString(o.value)) == 1
	case t == spi.Boolean:
		return o.boolean
	case t == spi.UUIDType:
		return o.uuid
	case t == spi.ZonedDateTime:
		return o.isTemporal
	}
	return false
}

func (o pushdownOperand) readsAsAny(types []spi.DataType) bool {
	return slices.ContainsFunc(types, o.readsAs)
}

// numberOperand is n as a JSON number or as a quoted string: on a numeric
// field both mean the number.
func numberOperand(rng *rand.Rand, n string) pushdownOperand {
	if rng.IntN(2) == 0 {
		return pushdownOperand{value: json.Number(n), number: true}
	}
	return pushdownOperand{value: n, number: true}
}

func textOperands() []pushdownOperand {
	out := []pushdownOperand{{value: true, boolean: true}, {value: false, boolean: true}}
	for _, s := range storedTexts {
		_, err := spi.ParseDecimal(s)
		out = append(out, pushdownOperand{
			value:      s,
			number:     err == nil,
			boolean:    s == "true" || s == "false",
			uuid:       s == corpusUUID || s == otherUUID || s == corpusTimeUUID,
			isTemporal: strings.HasPrefix(s, "20"),
		})
	}
	return out
}

var numericDeclared = [][]spi.DataType{
	{spi.Integer}, {spi.Long}, {spi.BigInteger}, {spi.UnboundInteger},
	{spi.Double}, {spi.BigDecimal}, {spi.UnboundDecimal},
	{spi.Integer, spi.String}, {spi.Long, spi.Double},
}

var textDeclared = [][]spi.DataType{
	{spi.String}, {spi.Character}, {spi.Boolean}, {spi.UUIDType},
	{spi.Integer, spi.String}, {spi.ZonedDateTime, spi.String},
}

var (
	// compareOps has equality first.
	compareOps = []spi.FilterOp{spi.FilterEq, spi.FilterNe, spi.FilterGt, spi.FilterGte, spi.FilterLt, spi.FilterLte}
	rangeOps   = []spi.FilterOp{spi.FilterBetween, spi.FilterBetweenInclusive}
	// stringOps are the pushed string operators, then some the kernel decides.
	stringOps = []spi.FilterOp{spi.FilterContains, spi.FilterStartsWith, spi.FilterEndsWith, spi.FilterNotContains, spi.FilterIContains}
)

// pushdownFilters builds the generated filters: every operand under every
// declared set that reads it and every comparison op, then ranges, string
// operators, nested paths, metadata fields, and groups of all these. A number
// is compared for equality both as a JSON number and quoted, and for the other
// ops in one of the two forms. anchor is the metadata of one stored entity,
// whose values the metadata operands are built around.
func pushdownFilters(rng *rand.Rand, anchor spi.EntityMeta) []spi.Filter {
	numbers, texts := slices.Concat(storedNumbers, operandNumbers), textOperands()
	numberOperands := func() []pushdownOperand {
		out := make([]pushdownOperand, len(numbers))
		for i, n := range numbers {
			out[i] = numberOperand(rng, n)
		}
		return out
	}

	var out []spi.Filter
	add := func(f ...spi.Filter) { out = append(out, f...) }

	for _, declared := range numericDeclared {
		for _, n := range numbers {
			add(compareLeaf(spi.FilterEq, "v", json.Number(n), declared...), compareLeaf(spi.FilterEq, "v", n, declared...))
			for _, op := range compareOps[1:] {
				add(compareLeaf(op, "v", numberOperand(rng, n).value, declared...))
			}
		}
		add(rangeLeaves(rng, "v", numberOperands(), declared)...)
	}
	for _, declared := range textDeclared {
		readable := operandsFor(texts, declared)
		for _, o := range readable {
			for _, op := range compareOps {
				add(compareLeaf(op, "v", o.value, declared...))
			}
		}
		// A range over text, or over two dates; the other types have none.
		if slices.Contains(declared, spi.String) {
			add(rangeLeaves(rng, "v", readable, declared)...)
		}
	}
	// A number as the operand of a text field is its text.
	for _, declared := range [][]spi.DataType{{spi.String}, {spi.ZonedDateTime, spi.String}} {
		for _, o := range numberOperands() {
			add(compareLeaf(pick(rng, compareOps), "v", o.value, declared...))
		}
	}
	for _, o := range texts {
		for _, op := range stringOps {
			add(compareLeaf(op, "v", o.value, spi.String))
		}
		// The declared type has no part in a string operator.
		add(compareLeaf(pick(rng, stringOps), "v", o.value, spi.Long))
	}
	for _, path := range append([]string{"v", "absent", "tags[*]"}, nestedPaths...) {
		add(presenceLeaf(spi.FilterIsNull, path), presenceLeaf(spi.FilterNotNull, path))
	}
	for _, path := range append([]string{"tags[*]"}, nestedPaths...) {
		add(nestedLeaves(path)...)
	}
	add(metaLeaves(anchor)...)
	add(groupFilters(rng, out, 1000)...)
	return out
}

func pick[T any](rng *rand.Rand, from []T) T { return from[rng.IntN(len(from))] }

// operandsFor are the operands that read as at least one of the declared types.
func operandsFor(from []pushdownOperand, declared []spi.DataType) []pushdownOperand {
	var out []pushdownOperand
	for _, o := range from {
		if o.readsAsAny(declared) {
			out = append(out, o)
		}
	}
	return out
}

// rangeLeaves pairs every operand with a random one, the lower first except in
// one pair of eight, and with itself.
func rangeLeaves(rng *rand.Rand, path string, operands []pushdownOperand, declared []spi.DataType) []spi.Filter {
	var out []spi.Filter
	for _, o := range operands {
		lo, hi := o.value, pick(rng, operands).value
		if operandLess(hi, lo) != (rng.IntN(8) == 0) {
			lo, hi = hi, lo
		}
		out = append(out,
			rangeLeaf(pick(rng, rangeOps), path, lo, hi, declared...),
			rangeLeaf(spi.FilterBetweenInclusive, path, o.value, o.value, declared...))
	}
	return out
}

// operandLess orders two operands as numbers when both are, else as text.
func operandLess(a, b any) bool {
	as, bs := spi.OperandString(a), spi.OperandString(b)
	an, aErr := spi.ParseDecimal(as)
	bn, bErr := spi.ParseDecimal(bs)
	if aErr == nil && bErr == nil {
		return an.Cmp(bn) < 0
	}
	return as < bs
}

// nestedLeaves are the operands of copiedValues, and a value near each, on one
// of the paths that hold them.
func nestedLeaves(path string) []spi.Filter {
	var out []spi.Filter
	for _, op := range compareOps {
		for _, n := range []string{"5", "5.0", "42", "1e400", "1e309"} {
			out = append(out,
				compareLeaf(op, path, json.Number(n), spi.UnboundDecimal),
				compareLeaf(op, path, n, spi.Double),
				compareLeaf(op, path, n, spi.Integer, spi.String))
		}
		for _, s := range []string{"42", "пa", "п", "abc"} {
			out = append(out, compareLeaf(op, path, s, spi.String))
		}
		out = append(out, compareLeaf(op, path, true, spi.Boolean), compareLeaf(op, path, "true", spi.Boolean))
	}
	for _, op := range rangeOps {
		out = append(out,
			rangeLeaf(op, path, json.Number("5"), json.Number("1e400"), spi.UnboundDecimal),
			rangeLeaf(op, path, "4", "1e500", spi.UnboundDecimal),
			rangeLeaf(op, path, "42", "пa", spi.String))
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
		"id":                      aroundID(anchor.ID),
		"transactionId":           aroundID(anchor.TransactionID),
		"state":                   slices.Concat(corpusStates, []string{"avail", "able", "AVAILABLE", "дост", "z"}),
		"transitionForLatestSave": slices.Concat(corpusStates, []string{"ship", "ped", "n"}),
	}
	for _, field := range spi.MetaFieldNames() {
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
	instants := map[string]time.Time{"creationDate": anchor.CreationDate, "lastUpdateTime": anchor.LastModifiedDate}
	for _, field := range slices.Sorted(maps.Keys(instants)) {
		at := instants[field]
		instant := func(d time.Duration) string { return at.Add(d).UTC().Format(time.RFC3339Nano) }
		operands := []string{
			instant(-time.Millisecond), instant(0), instant(time.Millisecond),
			at.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano),
			"2023", "2024-01-01", "2099-01-01",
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
		out = append(out, metaRangeLeaf(spi.FilterBetween, field, "2001", "2099"),
			spi.Filter{Op: spi.FilterIsNull, Source: spi.SourceMeta, Path: field},
			spi.Filter{Op: spi.FilterNotNull, Source: spi.SourceMeta, Path: field})
	}
	return out
}

// aroundID are operands around one id: itself, its ends and a part of it, the
// same id in upper case, and text before and after every id.
func aroundID(id string) []string {
	return []string{id, id[:len(id)/2], id[len(id)/2:], id[:1], strings.ToUpper(id), "", "~"}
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

// --- Fuzz inputs -----------------------------------------------------------

// pushdownFuzzInput is one fuzz input. op, declared and field choose from the
// tables below, modulo their length.
type pushdownFuzzInput struct {
	op, declared, field uint8
	a, b                string // the operand; b is the upper bound of a range
	quoted              bool   // send a JSON number or boolean as a string
}

var (
	fuzzOps = []spi.FilterOp{
		spi.FilterEq, spi.FilterGt, spi.FilterGte, spi.FilterLt, spi.FilterLte, spi.FilterNe,
		spi.FilterBetween, spi.FilterBetweenInclusive,
		spi.FilterContains, spi.FilterStartsWith, spi.FilterEndsWith,
	}
	fuzzDeclared = slices.Concat(numericDeclared, textDeclared)
	fuzzFields   = []string{"v", "a.b", "tags[0]", "obj.0", "state", "id", "creationDate", "lastUpdateTime"}
)

// pushdownFuzzSeeds has one input per op and declared set, so a run without
// the fuzzing engine covers those too.
var pushdownFuzzSeeds = []pushdownFuzzInput{
	{op: 0, declared: 0, a: "42", quoted: true},
	{op: 1, declared: 1, a: "18014398509481986.5"},
	{op: 2, declared: 2, a: "9007199254740993"},
	{op: 3, declared: 3, a: "1e2000000000"},
	{op: 4, declared: 4, a: "0.12345678901234567"},
	{op: 0, declared: 5, a: "-170141183460469231731.687303715884105728"},
	{op: 3, declared: 6, a: "1e400"},
	{op: 1, declared: 6, a: "-5e-16384"},
	{op: 6, declared: 6, a: "0e2000000000", b: "10"},
	{op: 7, declared: 7, a: "9", b: "101", quoted: true},
	{op: 0, declared: 8, a: "4.2e1"},
	{op: 5, declared: 9, a: "abc"},
	{op: 2, declared: 10, a: "п"},
	{op: 0, declared: 11, a: "true", quoted: true},
	{op: 0, declared: 12, a: corpusUUID},
	{op: 1, declared: 13, a: "42", quoted: true},
	{op: 4, declared: 14, a: "2024-01-01T00:00:00Z"},
	{op: 8, declared: 9, a: "a%"},
	{op: 9, declared: 9, a: "\U0010FFFF"},
	{op: 10, declared: 9, a: ""},
	{op: 3, field: 1, declared: 6, a: "1e400"},
	{op: 0, field: 2, declared: 4, a: "5"},
	{op: 9, field: 3, declared: 9, a: "п"},
	{op: 9, field: 4, a: "avail"},
	{op: 1, field: 5, a: "8"},
	{op: 3, field: 6, a: "2099-01-01"},
	{op: 6, field: 7, a: "2001", b: "2099"},
}

// fuzzPushdownFilter builds the filter of one input, or reports false for an
// operand no request can carry: text that is not UTF-8 or holds U+0000.
func fuzzPushdownFilter(in pushdownFuzzInput) (spi.Filter, bool) {
	for _, s := range []string{in.a, in.b} {
		if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return spi.Filter{}, false
		}
	}
	op := fuzzOps[int(in.op)%len(fuzzOps)]
	field := fuzzFields[int(in.field)%len(fuzzFields)]
	isRange := slices.Contains(rangeOps, op)

	if slices.Contains(spi.MetaFieldNames(), field) {
		// A string operator is not a supported predicate on an instant.
		if spi.IsTemporalMetaField(field) && slices.Contains(stringOps, op) {
			return spi.Filter{}, false
		}
		if isRange {
			return metaRangeLeaf(op, field, in.a, in.b), true
		}
		return metaLeaf(op, field, in.a), true
	}

	declared := fuzzDeclared[int(in.declared)%len(fuzzDeclared)]
	if isRange {
		return rangeLeaf(op, field, fuzzOperand(in.a, in.quoted), fuzzOperand(in.b, in.quoted), declared...), true
	}
	return compareLeaf(op, field, fuzzOperand(in.a, in.quoted), declared...), true
}

// fuzzOperand is s as the JSON scalar it spells, or as a string.
func fuzzOperand(s string, quoted bool) any {
	if quoted {
		return s
	}
	switch s {
	case "true":
		return true
	case "false":
		return false
	}
	if s != "" && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) && json.Valid([]byte(s)) && strings.TrimSpace(s) == s {
		return json.Number(s)
	}
	return s
}
