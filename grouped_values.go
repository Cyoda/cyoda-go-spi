package spi

import (
	"cmp"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// GroupKeyValue is the key of entity e in the group-by dimension g, the one
// rule by which the engine's tally and a plugin that groups in process key
// their buckets. Two entities are in one group exactly when their keys are
// equal, compared with == as values of type any.
//
// For GroupExprState the key is the entity's state, nil when it is empty.
// For GroupExprDataPath it is the value at g.Path, a dotted path without a
// "$." prefix and without subscripts, resolved as ResolvePath resolves it (a
// hop named "0" is a field name, never an array position), under the type it
// has among g.Declared:
//
//   - a number is a json.Number, spelled by [CanonicalNumberKey], so 5, 5.0
//     and 5e0 are one group;
//   - a boolean is a bool;
//   - a string that is a date or a time ([StringTypeOf]) is a string, spelled
//     by [TemporalValue.Canonical], so two offsets of one instant are one
//     group;
//   - any other string is its text;
//   - an absent value, null, an object and an array are nil.
//
// A number, a boolean and a string that reads as no date or time have that key
// also when g.Declared does not declare their type: their key is the same
// under every schema. A string that reads as a date or time whose type
// g.Declared does not hold is text if g.Declared holds String; if it does not,
// its key depends on a newer schema, and the error wraps [ErrStaleSchema].
//
// An EQUALS with a key that is not nil, on the same path and g.Declared,
// selects exactly the stored values of its group, provided that g.Declared
// covers them: it holds a numeric type that admits the number
// ([AdmitsNumeric]), Boolean for a boolean, or a type that [StringTypeOf]
// gives the string. The newest schema covers every stored value. Under an
// older one the key is the same, but the EQUALS can be refused, as for the
// text "hello" on [Year, LocalDate], or select nothing, as for 7.5 on
// [Integer].
//
// The key is nil whenever the error is not. No error repeats the stored
// string.
func GroupKeyValue(g GroupExpr, e *Entity) (any, error) {
	if g.Kind == GroupExprState {
		if e.Meta.State == "" {
			return nil, nil
		}
		return e.Meta.State, nil
	}
	res, ok := resolveOne(e.Data, g.Path)
	if !ok {
		return nil, nil
	}
	return dataGroupKey(g, res)
}

// GroupKeyOfJSON is the key [GroupKeyValue] gives an entity whose data holds
// value, the JSON text of one value, at the data path g.Path. It is for a
// plugin whose query groups by the stored value, or that keys a value inside
// its query language. An empty value is an absent one.
//
// A key that is not nil is, as JSON text, a value with the same key.
func GroupKeyOfJSON(g GroupExpr, value []byte) (any, error) {
	return dataGroupKey(g, gjson.ParseBytes(value))
}

// dataGroupKey is the key of the stored value res in the data dimension g.
func dataGroupKey(g GroupExpr, res gjson.Result) (any, error) {
	switch res.Type {
	case gjson.Number:
		key, err := CanonicalNumberKey(res.Raw)
		if err != nil {
			return nil, fmt.Errorf("group-by path %q: %w", g.Path, err)
		}
		return key, nil
	case gjson.True, gjson.False:
		return res.Bool(), nil
	case gjson.String:
		return stringGroupKey(g, res.String())
	}
	return nil, nil
}

// stringGroupKey is the key of the stored string s in the dimension g.
func stringGroupKey(g GroupExpr, s string) (any, error) {
	ts, ok := stringTypeOf(s, g.Declared)
	if ok && isTemporalSubtype(ts.typ) {
		return ts.temporal.Canonical(), nil
	}
	if !ok {
		if t, dated := ClassifyTemporalString(s); dated {
			return nil, fmt.Errorf("%w: group-by path %q holds a %s, and its declared types are %v",
				ErrStaleSchema, g.Path, t, g.Declared)
		}
	}
	return s, nil
}

// maxKeyPadding is how many zeros that are not digits of the coefficient
// [CanonicalNumberKey] writes out before it uses an exponent.
const maxKeyPadding = 20

// CanonicalNumberKey is the one spelling of the number raw as a group key: two
// numbers have the same spelling exactly when they have the same value. raw is
// a JSON number, or any other text [ParseDecimal] reads; a text it does not
// read is an error.
//
// The spelling is exact and is a JSON number. The number is taken as its
// coefficient, the digits without trailing zeros, times a power of ten:
//
//   - zero is "0", also for -0;
//   - a number is written in plain decimal notation, without an exponent and
//     without trailing zeros after the point, when that adds at most 20 zeros
//     to the coefficient, after it or between the point and it: "5", "-12.5",
//     "1000", "0.001", and every integer of up to 21 digits;
//   - any other number is the whole coefficient, "e" and the exponent, as
//     [Decimal.ExponentString] writes it: 10^21 is "1e21", 1.5e300 is
//     "15e299", 1.2e-22 is "12e-23".
//
// So the length follows the number of significant digits and never the
// magnitude.
func CanonicalNumberKey(raw string) (json.Number, error) {
	d, err := ParseDecimal(raw)
	if err != nil {
		// ParseDecimal's own text repeats raw in full, whatever its length.
		return "", fmt.Errorf("canonical number key: %s is not a number the kernel reads", truncateOperand(raw))
	}
	d = d.StripTrailingZeros()
	padding := -int64(d.Scale())
	if d.Scale() > 0 {
		padding = int64(d.Scale()) - int64(d.Precision())
	}
	if padding <= maxKeyPadding {
		return json.Number(d.Canonical()), nil
	}
	return json.Number(d.ExponentString()), nil
}

// EncodeGroupKey writes the group key key as one string, for a map of buckets:
// two keys have one encoding exactly when they have the same number of
// values and their values are equal, value by value. The paths do not enter
// it. The number 5 and the string "5" are two keys, as are nil and "", and no
// two keys run together, whatever their strings hold.
//
// The values are keys as [GroupKeyValue] returns them: nil, a bool, a
// json.Number or a string. Keys of stored values that are one group are
// equal, so they have one encoding. Any other value is no key, and
// EncodeGroupKey panics on it.
func EncodeGroupKey(key []GroupKeyEntry) string {
	buf := make([]byte, 0, 16*len(key))
	text := func(tag byte, s string) {
		buf = append(buf, tag)
		buf = binary.BigEndian.AppendUint64(buf, uint64(len(s)))
		buf = append(buf, s...)
	}
	for _, e := range key {
		switch v := e.Value.(type) {
		case nil:
			buf = append(buf, 'n')
		case bool:
			if v {
				buf = append(buf, 't')
			} else {
				buf = append(buf, 'f')
			}
		case json.Number:
			text('#', v.String())
		case string:
			text('s', v)
		default:
			panic(fmt.Sprintf("spi.EncodeGroupKey: a %T is no group key", e.Value))
		}
	}
	return string(buf)
}

// The kinds of group key, in the order CompareGroupKeyValue gives them.
const (
	keyRankNull = iota
	keyRankFalse
	keyRankTrue
	keyRankNumber
	keyRankString
	keyRankOther
)

// CompareGroupKeyValue is the order of two group keys of the dimension g: nil,
// then false, then true, then numbers by exact value, then strings. It returns
// -1, 0 or 1, and 0 only for equal canonical keys: two spellings of one
// number, of which at most one is canonical ([CanonicalNumberKey]), are equal
// in the order.
//
// Strings are ordered by meaning. On a data dimension a string has its type
// among g.Declared ([StringTypeOf]), and strings are ranked by that type
// first, in the order Year, YearMonth, LocalDate, LocalDateTime,
// ZonedDateTime, LocalTime, String, UUIDType, and last a string with no type
// on g. Within a date or time type they are ordered by value at full
// precision ([TemporalValue.At]), so chronologically: "08:00:00Z" before
// "08:00:00.5Z", and the keys at the year limits, which [TemporalValue.Canonical]
// writes with an offset, before 0000 and after 9999 in UTC. Any other strings,
// and the states of a state dimension, are ordered by their bytes. Two
// distinct strings of equal value, which are not both canonical keys of g,
// are ordered by their bytes, so two strings are equal in the order only when
// they are equal.
//
// a and b are keys as [GroupKeyValue] returns them for g: nil, a bool, a
// json.Number or a string. Anything else, a json.Number that is no number
// included, comes after every key and is equal to anything else that is no
// key.
//
// To sort many keys, make each key's [GroupKeyOrder] once: this function
// reads both keys under g's types at every call.
func CompareGroupKeyValue(g GroupExpr, a, b any) int {
	return NewGroupKeyOrder(g, a).Compare(NewGroupKeyOrder(g, b))
}

// GroupKeyOrder is a group key of one dimension with its place in the order
// of [CompareGroupKeyValue] worked out once: the key is read under the
// dimension's types when the GroupKeyOrder is made, and never when it is
// compared. Two GroupKeyOrders made for one dimension compare as
// CompareGroupKeyValue compares their keys on it. GroupKeyOrders made for two
// dimensions do not compare.
type GroupKeyOrder struct {
	kind   int
	number Decimal
	// typeRank is the place of a string's type in stringKeyTypeOrder.
	typeRank int
	// timed reports that the string is a date or a time, and at is its
	// value.
	timed bool
	at    time.Time
	text  string
}

// NewGroupKeyOrder is the GroupKeyOrder of the key v of the dimension g.
func NewGroupKeyOrder(g GroupExpr, v any) GroupKeyOrder {
	var o GroupKeyOrder
	o.kind, o.number = groupKeyRank(v)
	if o.kind != keyRankString {
		return o
	}
	o.text = v.(string)
	if g.Kind == GroupExprState {
		return o
	}
	ts, typed := stringTypeOf(o.text, g.Declared)
	o.typeRank = stringKeyTypeRank(ts.typ, typed)
	if typed && isTemporalSubtype(ts.typ) {
		o.timed, o.at = true, ts.temporal.At()
	}
	return o
}

// Compare returns -1, 0 or 1 as the key of o comes before, is equal to or
// comes after the key of p in the order of CompareGroupKeyValue.
func (o GroupKeyOrder) Compare(p GroupKeyOrder) int {
	if o.kind != p.kind {
		return cmp.Compare(o.kind, p.kind)
	}
	switch o.kind {
	case keyRankNumber:
		return o.number.Cmp(p.number)
	case keyRankString:
		if c := cmp.Compare(o.typeRank, p.typeRank); c != 0 {
			return c
		}
		// One rank is one type, so both or neither are dates or times.
		if o.timed {
			if c := o.at.Compare(p.at); c != 0 {
				return c
			}
		}
		return strings.Compare(o.text, p.text)
	}
	return 0
}

// stringKeyTypeOrder is the order of the types of string keys. A string with
// no type on the dimension comes after all of them.
var stringKeyTypeOrder = []DataType{
	Year, YearMonth, LocalDate, LocalDateTime, ZonedDateTime, LocalTime, String, UUIDType,
}

// stringKeyTypeRank is the place of the type t in stringKeyTypeOrder, and the
// place after it for a string with no type.
func stringKeyTypeRank(t DataType, typed bool) int {
	if i := slices.Index(stringKeyTypeOrder, t); typed && i >= 0 {
		return i
	}
	return len(stringKeyTypeOrder)
}

// groupKeyRank is the kind of the group key v, and its value when v is a
// number.
func groupKeyRank(v any) (int, Decimal) {
	switch x := v.(type) {
	case nil:
		return keyRankNull, Decimal{}
	case bool:
		if x {
			return keyRankTrue, Decimal{}
		}
		return keyRankFalse, Decimal{}
	case json.Number:
		if d, err := ParseDecimal(x.String()); err == nil {
			return keyRankNumber, d
		}
	case string:
		return keyRankString, Decimal{}
	}
	return keyRankOther, Decimal{}
}

// AggregateSample is the sample an aggregate reads from data at path, the one
// rule by which the engine's tally and a plugin that aggregates in process
// read their samples for AggregateAccumulator. path is a dotted path without
// a "$." prefix and without subscripts, resolved as ResolvePath resolves it.
//
// The sample is the JSON number at path read with JSONNumberFloat64. ok is
// false, and the entity has no sample, when the value there is no JSON number
// (text that reads as a number included, a boolean, null, an object, an array
// or nothing) or a number beyond float64.
func AggregateSample(data []byte, path string) (x float64, ok bool) {
	res, found := resolveOne(data, path)
	if !found || res.Type != gjson.Number {
		return 0, false
	}
	x = JSONNumberFloat64(res.Raw)
	if math.IsInf(x, 0) {
		return 0, false
	}
	return x, true
}

// resolveOne is the one value path names in data, if there is one.
func resolveOne(data []byte, path string) (gjson.Result, bool) {
	hops, err := ParseFilterPath(path)
	if err != nil {
		return gjson.Result{}, false
	}
	results := ResolvePath(data, hops)
	if len(results) != 1 || !results[0].Exists() {
		return gjson.Result{}, false
	}
	return results[0], true
}
