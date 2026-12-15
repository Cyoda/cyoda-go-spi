package spi

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// eval_leaf.go is the type-directed leaf-comparison kernel: the single
// authoritative comparator for a search leaf against a stored JSON value. It
// decides which operands a field admits and which stored values a leaf
// compares, assembling the numeric-bucket expansion (numeric_bucket.go), the
// temporal parsing (temporal_subtype.go / temporal.go) and the typing of a
// string (parse_typed.go) into one place.
//
// Two entry points:
//
//   - ExpandLeaf admits the operand once against the field's declared type set
//     and produces an Expansion — the operand's typed sub-conditions — or an
//     error. This is the once-per-query work, and prepared_filter.go is what
//     makes that true: Prepare calls it once per leaf and Match never calls it
//     at all.
//   - EvalLeaf classifies a single stored gjson.Result and decides match/no-match
//     against a pre-built Expansion. This is the per-row work.
//
// There is deliberately no fused expand-and-evaluate entry point. One existed,
// and it is why operand parsing, type bucketing and regex compilation ran once
// per candidate entity instead of once per query.
//
// The rule, in one place:
//
//   - Admission. A JSON number operand has every declared numeric type, a
//     boolean has Boolean, and a string has its [StringTypeOf] type. No value
//     is converted between JSON types. An operand with no type on the field,
//     or one whose operator applies to none of its types, is refused with
//     [ErrOperandTypeMismatch].
//   - Operators. Equality applies to every type; ordering and ranges to
//     numbers, String and each date and time type; the text operators to a
//     string operand on a field that declares String.
//   - Matching. A positive operator compares the operand only with stored
//     values of the operand's type. A present value of any other type, or one
//     the field's declared types do not type, is a non-match for a positive
//     operator and a match for a negative one. A null or absent value matches
//     no binary operator, positive or negative.
//   - BETWEEN is EXCLUSIVE and BETWEEN_INCLUSIVE its inclusive twin: they share
//     every step and differ only in the final bound comparison (rangeMatch).

// expKind discriminates the operator families an Expansion can hold.
type expKind int

const (
	kindUnary    expKind = iota // IS_NULL / NOT_NULL
	kindStringOp                // CONTAINS / STARTS_WITH / …/ LIKE / MATCHES / I*/INOT_*
	kindCompare                 // EQ / NE / GT / GTE / LT / LTE
	kindBetween                 // BETWEEN / BETWEEN_INCLUSIVE
)

// operandFamily is the JSON kind an admitted operand has, and so the one kind
// of stored value its leaf compares with.
type operandFamily int

const (
	familyNone    operandFamily = iota // IS_NULL / NOT_NULL: no operand
	familyNumber                       // compares stored JSON numbers
	familyBoolean                      // compares stored booleans
	familyString                       // compares stored strings of operandType
)

// otherCond is the operand of a String, Boolean or UUID comparison, parsed to
// that type: a string, a bool or a uuid.UUID.
type otherCond struct {
	typ DataType
	val any
}

// tempRange is one temporal BETWEEN: epoch-millis lo/hi for the type the two
// bounds have. A stored value takes part only when its own type on the field
// is that type.
type tempRange struct {
	typ    DataType
	lo, hi int64
}

// Expansion is the once-per-query admission result of a single leaf. It is
// opaque to callers — build it with ExpandLeaf and pass it to EvalLeaf.
//
// It holds the conditions of one family only: the operand's. A kindCompare
// expansion of a number operand can have no numeric sub-condition at all
// (EQUALS against an imprecise value, e.g. 7.5 on INTEGER). EvalLeaf then
// answers every stored number by operator polarity (isNegativeOp) — false for
// a positive operator, true for a negative one — as it answers a present
// value of another type.
type Expansion struct {
	kind expKind
	op   FilterOp

	// family is the operand's JSON kind; operandType its type on the field:
	// the declared numeric type for a number, Boolean, or the string's
	// [StringTypeOf] type. A text operator's operand is String.
	family      operandFamily
	operandType DataType
	// declared types a stored string at Match time, by the rule that typed
	// the operand. A copy: the caller's slice is not retained.
	declared []DataType

	// kindCompare: the conditions of the operand's family.
	numeric  []NumericSubCondition
	temporal []TemporalSubCondition
	others   []otherCond

	// kindBetween precise bounds, of the operand's family.
	numTypes   []DataType
	numLo      Decimal
	numHi      Decimal
	numOK      bool
	tempRanges []tempRange
	strBetween bool
	strLo      string
	strHi      string

	// kindStringOp payload.
	strOperand string
	strMatch   patternMatcher // LIKE glob / MATCHES_PATTERN anchored regex; nil ⇒ never matches
}

// compileRegex is regexp.Compile behind a package var so an internal test can
// count compilations and prove they happen once per query rather than once per
// row. Production code never reassigns it.
var compileRegex = regexp.Compile

// maxEchoedOperandBytes bounds how much of a leaf's operand an error repeats
// back to the caller. Search request bodies are capped far larger than this
// (10 MiB), so echoing the operand verbatim would let a single
// oversized-but-otherwise-ordinary request (an operand that fits no declared
// type — the documented 400 CONDITION_TYPE_MISMATCH case, not a
// boundary/backend inconsistency) blow the error up to request size.
// internal/common's error path then logs that string again as "cause" at
// WARN, so an unbounded echo turns a client-triggerable, entirely ordinary
// rejection into tens of megabytes of log per request. Mirrors
// [ErrInvalidPattern]'s choice (see its doc comment) to drop the operand from
// a client-facing 400 entirely; this error still names it, just bounded.
const maxEchoedOperandBytes = 200

// truncateOperand caps s for inclusion in a client-facing error message. The
// "...(truncated)" marker is explicit so a reader — including one piecing the
// message back together from a log line — can tell truncation happened
// rather than mistaking the cut string for the operand in full.
func truncateOperand(s string) string {
	if len(s) <= maxEchoedOperandBytes {
		return s
	}
	return s[:maxEchoedOperandBytes] + "...(truncated)"
}

// ExpandLeaf admits operand (or, for range ops, the two bounds in values)
// against the field's declared type set and returns the typed Expansion.
//
// The operand is the raw [Filter.Value]: a string, a json.Number, a bool, or
// a Go integer or float, which is a number. Its JSON kind is part of it: the
// string "7" is text and the number 7 is a number.
//
// Input contract:
//   - Unary ops (IS_NULL / NOT_NULL): operand, values and declared are
//     ignored; the leaf is always admitted.
//   - Binary ops (the six comparables, all text operators): operand is the
//     single value; values is ignored.
//   - Range ops (BETWEEN / BETWEEN_INCLUSIVE): values must hold exactly the two
//     bounds; operand is ignored.
//
// Errors:
//   - an operand [ValidateOperand] refuses (a missing operand, an object, an
//     array outside a range, a range that is not two scalars), wrapping
//     [ErrInvalidOperand]; so is a number that is not a finite decimal;
//   - an operand that has no type on the field, or whose operator applies to
//     none of its types, as an *[OperandTypeMismatchError] matching
//     [ErrOperandTypeMismatch]. Its Path is empty: ExpandLeaf does not know
//     the path, and [Prepare] fills it in.
//
// Kernel contract on declared: the caller is expected to pass AT MOST ONE
// numeric DataType in declared — cyoda-go's TypeSet collapses the numeric
// family down to its single narrowest bucket via CollapseNumeric before it
// ever reaches this function, and every production caller goes through
// that collapse. A declared set carrying more than one numeric type is
// outside what this kernel guarantees: a stored value can then satisfy
// several of those buckets rather than the single narrowest one an
// uncollapsed caller might expect, because admission (AdmitsNumeric) judges
// each declared type independently rather than picking one canonical
// bucket for the value.
func ExpandLeaf(op FilterOp, operand any, values []any, declared []DataType) (Expansion, error) {
	kind, ok := leafKindOf(op)
	if !ok {
		return Expansion{}, fmt.Errorf("ExpandLeaf: %w", unsupportedLeafOperatorError(op))
	}
	switch kind {
	case kindUnary:
		return Expansion{kind: kindUnary, op: op}, nil

	case kindBetween:
		if err := ValidateOperand(op, values); err != nil {
			return Expansion{}, fmt.Errorf("ExpandLeaf: %w", err)
		}
		return expandBetween(op, values[0], values[1], declared)
	}
	if err := ValidateOperand(op, operand); err != nil {
		return Expansion{}, fmt.Errorf("ExpandLeaf: %w", err)
	}
	if kind == kindStringOp {
		return expandStringOp(op, operand, declared)
	}
	return expandCompare(op, operand, declared)
}

// leafKindOf is the one definition of the leaf operator set: it reports the
// Expansion family op belongs to, or false for a tree operator (and, or, not),
// the zero FilterOp, or any other value outside the set. [ExpandLeaf]
// dispatches on it and [Prepare] refuses a leaf it rejects before judging the
// leaf's operand.
func leafKindOf(op FilterOp) (expKind, bool) {
	switch op {
	case FilterIsNull, FilterNotNull:
		return kindUnary, true
	case FilterContains, FilterStartsWith, FilterEndsWith, FilterLike, FilterMatchesRegex,
		FilterNotContains, FilterNotStartsWith, FilterNotEndsWith,
		FilterIEq, FilterINe, FilterIContains, FilterINotContains, FilterIStartsWith,
		FilterINotStartsWith, FilterIEndsWith, FilterINotEndsWith:
		return kindStringOp, true
	case FilterBetween, FilterBetweenInclusive:
		return kindBetween, true
	case FilterEq, FilterNe, FilterGt, FilterGte, FilterLt, FilterLte:
		return kindCompare, true
	}
	return 0, false
}

// unsupportedLeafOperatorError reports an op outside the leaf operator set.
func unsupportedLeafOperatorError(op FilterOp) error {
	return fmt.Errorf("unsupported leaf operator %q", op)
}

// operandMismatch is the refusal of an operand that has no type on the field,
// or whose operator applies to none of its types. operand is a range's
// []any{lo, hi} pair for a range operator.
func operandMismatch(op FilterOp, operand any, declared []DataType) error {
	kind := operandKindOf(operand)
	if pair, ok := operand.([]any); ok {
		kind = operandKindOf(pair[0])
		if hi := operandKindOf(pair[1]); hi != kind {
			kind += " and " + hi
		}
	}
	return &OperandTypeMismatchError{
		Op: op, OperandKind: kind, Operand: operandText(operand), Declared: slices.Clone(declared),
	}
}

// numericOf returns the numeric types of declared.
func numericOf(declared []DataType) []DataType {
	var out []DataType
	for _, t := range declared {
		if IsNumeric(t) {
			out = append(out, t)
		}
	}
	return out
}

// isOrderable reports whether the ordering operators and ranges apply to t:
// numbers, String and each date and time type.
func isOrderable(t DataType) bool {
	return IsNumeric(t) || t == String || isTemporalSubtype(t)
}

// isEqualityOp reports whether op is EQUALS or NOT_EQUAL, the comparison
// operators that apply to every type.
func isEqualityOp(op FilterOp) bool {
	return op == FilterEq || op == FilterNe
}

// expandStringOp admits a text operator: its operand is a fragment or a
// pattern, any JSON string, on a field that declares String.
func expandStringOp(op FilterOp, operand any, declared []DataType) (Expansion, error) {
	s, ok := operand.(string)
	if !ok || !slices.Contains(declared, String) {
		return Expansion{}, operandMismatch(op, operand, declared)
	}
	e := Expansion{
		kind: kindStringOp, op: op,
		family: familyString, operandType: String, declared: slices.Clone(declared),
		strOperand: s,
	}
	// Swallowed deliberately: a pattern operand that will not compile still
	// yields a leaf whose Expansion never matches (nil strMatch here), for
	// callers outside this package that invoke ExpandLeaf directly and still
	// want that leaf built rather than an error.
	//
	// Prepare is not one of those callers: it rejects such a leaf
	// (ErrUnevaluableLeaf). It gets there by checking exp.strMatch == nil
	// AFTER this call returns, not by asking ValidateLeafPattern FIRST —
	// asking first would run compileLeafPattern twice per leaf and break the
	// once-per-query compile guarantee
	// (TestPrepare_CompilesRegexExactlyOncePerQuery /
	// TestPrepare_TokenisesLikeExactlyOncePerQuery). That after-the-fact
	// check is sound because TestValidatorAgreesWithKernel pins that
	// compileLeafPattern erroring is exactly when strMatch ends up nil.
	if m, err := compileLeafPattern(op, s); err == nil {
		e.strMatch = m
	}
	return e, nil
}

// expandCompare admits one of the six comparable operators and builds the
// conditions of the operand's family.
func expandCompare(op FilterOp, operand any, declared []DataType) (Expansion, error) {
	e := Expansion{kind: kindCompare, op: op, declared: slices.Clone(declared)}
	switch v := operand.(type) {
	case bool:
		if !slices.Contains(declared, Boolean) || !isEqualityOp(op) {
			return Expansion{}, operandMismatch(op, operand, declared)
		}
		e.family, e.operandType = familyBoolean, Boolean
		e.others = []otherCond{{typ: Boolean, val: v}}
		return e, nil

	case string:
		ts, ok := stringTypeOf(v, declared)
		if !ok || (!isEqualityOp(op) && !isOrderable(ts.typ)) {
			return Expansion{}, operandMismatch(op, operand, declared)
		}
		e.family, e.operandType = familyString, ts.typ
		switch ts.typ {
		case String:
			e.others = []otherCond{{typ: String, val: v}}
		case UUIDType:
			e.others = []otherCond{{typ: UUIDType, val: ts.id}}
		default: // a date or time type
			e.temporal = []TemporalSubCondition{{Type: ts.typ, Millis: ts.temporal.Millis(), Op: op}}
		}
		return e, nil
	}

	// A number. ValidateOperand has admitted operand, so it is one.
	numeric := numericOf(declared)
	if len(numeric) == 0 {
		return Expansion{}, operandMismatch(op, operand, declared)
	}
	dec, err := operandDecimal(operand)
	if err != nil {
		return Expansion{}, fmt.Errorf("ExpandLeaf: %w", err)
	}
	e.family, e.operandType = familyNumber, numeric[0]
	// One literal, one meaning. Ingestion classifies by value, after
	// stripping trailing zeros; the operand must be read the same way or
	// "5.0" and "5" denote different things on the two sides. Stripping here
	// rather than inside foldToInt covers both families: the decimal bucket
	// computes precision on the operand too, so "5.000000000000000000" would
	// otherwise be judged imprecise and have its EQUALS branch dropped.
	e.numeric = ExpandNumericOperand(dec.StripTrailingZeros(), numeric, op)
	return e, nil
}

// expandBetween admits a range for BETWEEN and BETWEEN_INCLUSIVE alike — op
// only decides the bound inclusivity applied at eval time (evalBetween). Both
// bounds have one type on the field, one an ordering applies to. Numeric
// bounds are compared with Decimal (no rounding, no double-widening); date and
// time bounds as epoch-millis of their type; String bounds by bytes.
func expandBetween(op FilterOp, lo, hi any, declared []DataType) (Expansion, error) {
	mismatch := func() (Expansion, error) {
		return Expansion{}, operandMismatch(op, []any{lo, hi}, declared)
	}
	e := Expansion{kind: kindBetween, op: op, declared: slices.Clone(declared)}
	loKind, hiKind := operandKindOf(lo), operandKindOf(hi)
	if loKind != hiKind {
		return mismatch()
	}
	switch loKind {
	case operandKindNumber:
		numeric := numericOf(declared)
		if len(numeric) == 0 {
			return mismatch()
		}
		loDec, err := operandDecimal(lo)
		if err != nil {
			return Expansion{}, fmt.Errorf("ExpandLeaf: %w", err)
		}
		hiDec, err := operandDecimal(hi)
		if err != nil {
			return Expansion{}, fmt.Errorf("ExpandLeaf: %w", err)
		}
		e.family, e.operandType = familyNumber, numeric[0]
		e.numOK, e.numLo, e.numHi, e.numTypes = true, loDec, hiDec, numeric
		return e, nil

	case operandKindString:
		loTS, loOK := stringTypeOf(lo.(string), declared)
		hiTS, hiOK := stringTypeOf(hi.(string), declared)
		if !loOK || !hiOK || loTS.typ != hiTS.typ || !isOrderable(loTS.typ) {
			return mismatch()
		}
		e.family, e.operandType = familyString, loTS.typ
		if loTS.typ == String {
			e.strBetween, e.strLo, e.strHi = true, lo.(string), hi.(string)
		} else {
			e.tempRanges = []tempRange{{typ: loTS.typ, lo: loTS.temporal.Millis(), hi: hiTS.temporal.Millis()}}
		}
		return e, nil
	}
	// Two booleans: no ordering applies to them.
	return mismatch()
}

// EvalLeaf reports whether stored satisfies the pre-built leaf Expansion.
// exp was built by ExpandLeaf, so it inherits that function's declared
// contract: a multi-numeric declared set was outside the kernel's
// guarantees when exp was built, and nothing here re-checks that.
func EvalLeaf(exp Expansion, stored gjson.Result) bool {
	// Unary ops decide purely on presence — handle before any classification.
	if exp.kind == kindUnary {
		present := stored.Exists() && stored.Type != gjson.Null
		switch exp.op {
		case FilterIsNull:
			return !present
		case FilterNotNull:
			return present
		}
		return false
	}

	// Null/absent uniformity: non-match for every binary op, negatives included.
	if !stored.Exists() || stored.Type == gjson.Null {
		return false
	}

	switch exp.kind {
	case kindStringOp:
		// A text operator compares stored strings of type String only. A
		// stored number, boolean, date or time — any present value of
		// another type — has no candidate: it follows operator polarity.
		if stored.Type != gjson.String {
			return isNegativeOp(exp.op)
		}
		s := stored.String()
		if ts, ok := stringTypeOf(s, exp.declared); !ok || ts.typ != String {
			return isNegativeOp(exp.op)
		}
		return evalStringOp(exp, s)
	case kindCompare:
		matched, hadCandidate := exp.evalCompare(stored)
		if !hadCandidate {
			return isNegativeOp(exp.op)
		}
		return matched
	case kindBetween:
		return exp.evalBetween(stored)
	}
	return false
}

// isNegativeOp reports whether op asserts the ABSENCE of a relation. When the
// stored value has no sub-condition to compare with — a present value of
// another type than the operand's, or one the declared types do not type —
// the comparison is unsatisfiable for that value: a positive operator is
// false and a negative one is true. Null and absent are handled earlier and
// never reach here.
func isNegativeOp(op FilterOp) bool {
	switch op {
	case FilterNe, FilterINe,
		FilterNotContains, FilterINotContains,
		FilterNotStartsWith, FilterINotStartsWith,
		FilterNotEndsWith, FilterINotEndsWith:
		return true
	}
	return false
}

// evalCompare compares stored with the operand's conditions. Only a stored
// value of the operand's family and type takes part.
//
// The second return, hadCandidate, reports whether a sub-condition was tried
// for the stored value. hadCandidate=false — a value of another type, one the
// declared types do not admit, or a number with no surviving sub-condition —
// leaves the answer to operator polarity (isNegativeOp). hadCandidate=true
// means matched is final.
func (e Expansion) evalCompare(stored gjson.Result) (matched bool, hadCandidate bool) {
	switch stored.Type {
	case gjson.Number:
		if e.family != familyNumber {
			return false, false
		}
		// A number ParseDecimal cannot read is a number no declared type
		// admits (admission reads stored numbers with the same function), so
		// it is a present value of no type: hadCandidate stays false.
		dec, err := ParseDecimal(stored.Raw)
		if err != nil {
			return false, false
		}
		for _, sc := range e.numeric {
			// Judge the stored value against what the declared type admits,
			// not against the label the value happens to classify as. A
			// [DOUBLE] leaf holds 2147483648 — the label LONG does not widen
			// into DOUBLE, but the value is inside DOUBLE's range and well
			// within its mantissa, so the leaf holds it and search must find
			// it. AdmitsNumeric is the same predicate ingestion used to let
			// the value in.
			if !AdmitsNumeric(sc.Type, dec) {
				continue
			}
			hadCandidate = true
			if sc.NotNull {
				return true, true // bare existence test: a present numeric of an assignable type
			}
			if cmpResult(dec.Cmp(sc.Value), sc.Op) {
				return true, true
			}
		}
		return false, hadCandidate

	case gjson.String:
		if e.family != familyString {
			return false, false
		}
		s := stored.String()
		ts, ok := stringTypeOf(s, e.declared)
		if !ok || ts.typ != e.operandType {
			return false, false
		}
		if len(e.temporal) > 0 {
			tc := e.temporal[0]
			return CompareTemporal(tc.Op, ts.temporal.Millis(), true, tc.Millis, true), true
		}
		oc := e.others[0]
		if oc.typ == UUIDType {
			return eqNeResult(ts.id == oc.val.(uuid.UUID), e.op), true
		}
		return cmpResult(strings.Compare(s, oc.val.(string)), e.op), true

	case gjson.True, gjson.False:
		if e.family != familyBoolean {
			return false, false
		}
		return eqNeResult(stored.Bool() == e.others[0].val.(bool), e.op), true
	}
	return false, false
}

// evalBetween applies the precise range test, EXCLUSIVE for BETWEEN and
// INCLUSIVE for BETWEEN_INCLUSIVE — the two share every admission step
// (expandBetween) and differ only in the final bound comparison, done here via
// rangeMatch/rangeMatchMs. A range is a positive operator: a stored value of
// another type than the bounds' does not match.
func (e Expansion) evalBetween(stored gjson.Result) bool {
	inclusive := e.op == FilterBetweenInclusive
	switch stored.Type {
	case gjson.Number:
		if !e.numOK {
			return false
		}
		dec, err := ParseDecimal(stored.Raw)
		if err != nil {
			return false
		}
		// Same admission discipline as evalCompare, but over the whole
		// declared numeric set rather than per sub-condition: expandBetween
		// carries e.numTypes, not a sub-condition list. Under the collapse
		// invariant the set has at most one member and the two coincide.
		if !slices.ContainsFunc(e.numTypes, func(u DataType) bool { return AdmitsNumeric(u, dec) }) {
			return false
		}
		return rangeMatch(e.numLo.Cmp(dec), dec.Cmp(e.numHi), inclusive)

	case gjson.String:
		if e.family != familyString {
			return false
		}
		s := stored.String()
		ts, ok := stringTypeOf(s, e.declared)
		if !ok || ts.typ != e.operandType {
			return false
		}
		if e.strBetween {
			return rangeMatch(strings.Compare(e.strLo, s), strings.Compare(s, e.strHi), inclusive)
		}
		tr := e.tempRanges[0]
		return rangeMatchMs(tr.lo, ts.temporal.Millis(), tr.hi, inclusive)
	}
	return false
}

// rangeMatch decides a BETWEEN/BETWEEN_INCLUSIVE bound test from two three-way
// comparisons: loCmp is lo-vs-value (Cmp semantics: <0 means lo < value) and
// hiCmp is value-vs-hi (<0 means value < hi). inclusive=false requires both
// strict (<0); inclusive=true also accepts the on-the-bound case (<=0).
func rangeMatch(loCmp, hiCmp int, inclusive bool) bool {
	if inclusive {
		return loCmp <= 0 && hiCmp <= 0
	}
	return loCmp < 0 && hiCmp < 0
}

// rangeMatchMs is rangeMatch specialized for millisecond bounds, avoiding a
// three-way-comparison allocation on the temporal hot path.
func rangeMatchMs(lo, ms, hi int64, inclusive bool) bool {
	if inclusive {
		return lo <= ms && ms <= hi
	}
	return lo < ms && ms < hi
}

// evalStringOp applies a string operator to a textual stored value. The stored
// value is already known to be textual (EvalLeaf gate). Case-insensitive
// variants fold both sides with strings.ToLower; IEQUALS/INOT_EQUAL use
// strings.EqualFold (the closest unicode-aware analogue of equalsIgnoreCase).
func evalStringOp(e Expansion, s string) bool {
	op := e.strOperand
	switch e.op {
	case FilterContains:
		return strings.Contains(s, op)
	case FilterStartsWith:
		return strings.HasPrefix(s, op)
	case FilterEndsWith:
		return strings.HasSuffix(s, op)
	case FilterNotContains:
		return !strings.Contains(s, op)
	case FilterNotStartsWith:
		return !strings.HasPrefix(s, op)
	case FilterNotEndsWith:
		return !strings.HasSuffix(s, op)
	case FilterLike, FilterMatchesRegex:
		return e.strMatch != nil && e.strMatch.matches(s)
	case FilterIEq:
		return strings.EqualFold(s, op)
	case FilterINe:
		return !strings.EqualFold(s, op)
	case FilterIContains:
		return strings.Contains(fold(s), fold(op))
	case FilterINotContains:
		return !strings.Contains(fold(s), fold(op))
	case FilterIStartsWith:
		return strings.HasPrefix(fold(s), fold(op))
	case FilterINotStartsWith:
		return !strings.HasPrefix(fold(s), fold(op))
	case FilterIEndsWith:
		return strings.HasSuffix(fold(s), fold(op))
	case FilterINotEndsWith:
		return !strings.HasSuffix(fold(s), fold(op))
	}
	return false
}

// --- small comparison helpers ---------------------------------------------

// cmpResult maps a three-way comparison (-1/0/+1) onto an ordering/equality op.
func cmpResult(cmp int, op FilterOp) bool {
	switch op {
	case FilterEq:
		return cmp == 0
	case FilterNe:
		return cmp != 0
	case FilterGt:
		return cmp > 0
	case FilterGte:
		return cmp >= 0
	case FilterLt:
		return cmp < 0
	case FilterLte:
		return cmp <= 0
	}
	return false
}

// eqNeResult handles the equality-only types (Boolean, UUID): ordering ops are
// non-matches for them.
func eqNeResult(equal bool, op FilterOp) bool {
	switch op {
	case FilterEq:
		return equal
	case FilterNe:
		return !equal
	}
	return false
}

func fold(s string) string { return strings.ToLower(s) }

// anchor wraps a regex body so it must match the WHOLE stored string, matching
// Java's Pattern.matcher(x).matches() semantics (Go's MatchString is otherwise
// an unanchored substring search).
//
// It is string concatenation, so it is only sound for a body that parses
// STANDALONE — see compileMatchesPattern.
func anchor(body string) string {
	return `\A(?:` + body + `)\z`
}

// --- pattern derivation ----------------------------------------------------

type regexMatcher struct{ re *regexp.Regexp }

func (m regexMatcher) matches(s string) bool { return m.re.MatchString(s) }

// invalidPatternError reports a regex failure by its syntax CODE only. It must
// never carry syntax.Error.Expr, which echoes the anchored expression and the
// caller's operand into a client-facing 400.
//
// It carries no operator name: naming the operator is the caller's job, in
// the vocabulary that caller's own caller speaks — [ValidateLeafPattern] names
// the FilterOp it was handed, [ValidateConditionPatterns] names the domain
// operator string the user wrote. Naming it here would fix it to neither.
func invalidPatternError(err error) error {
	var se *syntax.Error
	if errors.As(err, &se) {
		return fmt.Errorf("%w: %s", ErrInvalidPattern, se.Code)
	}
	return fmt.Errorf("%w: operand is not a valid regular expression", ErrInvalidPattern)
}

// compileMatchesPattern requires the operand to parse STANDALONE as well as
// compile ANCHORED.
//
// Anchoring is concatenation, so a body with a net-unmatched ')' escapes the
// group: ")|(" becomes \A(?:)|()\z, an alternation whose first branch \A(?:)
// matches the empty string at position 0 — it matches every stored value.
// Requiring a standalone parse makes that family unrepresentable, because RE2
// rejects an unmatched ')' on its own. The two accept-sets then agree in the
// safe direction: nothing is accepted that matches more than it says.
//
// The standalone check is syntax.Parse, NOT a second regexp.Compile.
// regexp.Compile is syntax.Parse plus program construction, so the parse alone
// rejects exactly the same operands — and building a second program we would
// throw away would make Prepare compile twice per query, breaking
// TestPrepare_CompilesRegexExactlyOncePerQuery.
//
// The standalone parse is also the honest diagnostic. For "[", it reports
// "missing closing ]"; the anchored form reports "invalid escape sequence"
// about a \z the caller never wrote.
func compileMatchesPattern(operand string) (patternMatcher, error) {
	if _, err := syntax.Parse(operand, syntax.Perl); err != nil {
		return nil, invalidPatternError(err)
	}
	re, err := compileRegex(anchor(operand))
	if err != nil {
		// The bare parse above already succeeded, so any syntax.Error.Code
		// here can only describe the \A(?:...)\z wrapper this function
		// added — never the operand the caller wrote. Reporting it would
		// point the caller at punctuation they never typed (e.g. a "missing
		// closing )" about anchor's own "(?:"). Report the honest, generic
		// fact instead: not usable as a whole-string pattern.
		return nil, fmt.Errorf("%w: operand is not usable as a whole-string pattern", ErrInvalidPattern)
	}
	return regexMatcher{re: re}, nil
}

// compileLeafPattern is the SINGLE derivation of what a pattern operand means.
// Both the kernel (via ExpandLeaf) and validators (via ValidateLeafPattern)
// route through it, so a validator cannot accept what the kernel refuses.
//
// It takes `any` and applies OperandString itself: a caller cannot supply a
// differently-derived operand because it does not derive one.
//
// A nil matcher with a nil error means "this operator compiles no pattern".
// Both nils must be UNTYPED — a typed-nil matcher through the interface is
// non-nil and evalStringOp would call a method on it.
func compileLeafPattern(op FilterOp, value any) (patternMatcher, error) {
	switch op {
	case FilterLike:
		return parseLikePattern(OperandString(value))
	case FilterMatchesRegex:
		return compileMatchesPattern(OperandString(value))
	}
	return nil, nil
}

// ValidateLeafPattern reports whether value is usable as op's pattern operand,
// using the SAME derivation the kernel evaluates with. A validator calling this
// cannot accept an operand the kernel will refuse, or refuse one it accepts.
//
// Returns nil for every operator that carries no pattern, so a caller can pass
// any leaf without switching on the operator first.
//
// It covers pattern VALIDITY only. Passing it is not the same as having
// validated the condition — see [ValidateConditionOperators] for operator
// names. Errors wrap [ErrInvalidPattern], name op (the exact FilterOp the
// caller passed in — accurate here, since the caller supplied it), and carry
// neither the operand nor the anchored form.
func ValidateLeafPattern(op FilterOp, value any) error {
	if _, err := compileLeafPattern(op, value); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}
