package spi

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// ValidateOperand reports whether value is an operand the leaf operator op
// can use. It is the one rule for operand shape: [ConditionToFilter] applies
// it to every leaf it translates and [Prepare] to every leaf it prepares, so
// no translator or evaluator in this module sees an operand it refuses. A
// caller that validates conditions at its own boundary calls it to refuse the
// same set, and maps the sentinels to its own wording.
//
// It accepts a closed set and refuses everything else. A scalar operand has
// one of these types: string, bool, json.Number, int, int8, int16, int32,
// int64, uint, uint8, uint16, uint32, uint64, float32, float64. JSON
// decoding, with or without UseNumber, produces only these, nil, []any and
// map[string]any.
//
// The rules, checked in this order:
//
//   - nil (a missing or JSON-null operand) is refused with
//     [ErrOperandMissing] for every operator except [FilterIsNull] and
//     [FilterNotNull], which take no operand. Accepting it would compare it
//     as the empty string: EQUALS would match "", and CONTAINS or
//     STARTS_WITH every string.
//   - A map of an unnamed type (a decoded JSON object is a map[string]any)
//     is refused with [ErrOperandObject] for every operator, IS_NULL and
//     NOT_NULL included.
//   - A slice or array of an unnamed type is refused with [ErrOperandArray]
//     for every operator except [FilterBetween] and [FilterBetweenInclusive].
//   - Any other value outside the scalar set is refused with
//     [ErrOperandNotScalar] for every operator: a pointer (nil or not), a
//     struct (time.Time included: its printed form is not ISO-8601, so it
//     would compare the wrong text), a func, a channel, a complex number, a
//     uintptr, and every named type other than json.Number, whatever its
//     kind (a String() method would make it compare as that text).
//   - Under FilterBetween and FilterBetweenInclusive the operand must be a
//     []any (a decoded JSON array) of exactly two bounds, each a scalar;
//     otherwise it is refused with an error wrapping [ErrBetweenBounds].
//
// A scalar under IS_NULL or NOT_NULL is accepted and ignored. The tree
// operators (and, or, not) carry no operand and are not leaves; do not call
// this for them.
//
// Every refusal wraps [ErrInvalidOperand]. The error does not name op or the
// leaf: the caller does, in its own vocabulary. The operand itself is not
// echoed, only its Go type or bound count.
func ValidateOperand(op FilterOp, value any) error {
	isRange := op == FilterBetween || op == FilterBetweenInclusive
	switch operandShapeOf(value) {
	case shapeMissing:
		if op == FilterIsNull || op == FilterNotNull {
			return nil
		}
		return ErrOperandMissing
	case shapeObject:
		return ErrOperandObject
	case shapeOther:
		return ErrOperandNotScalar
	case shapeArray:
		if !isRange {
			return ErrOperandArray
		}
		pair, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%w: got %T", ErrBetweenNotArray, value)
		}
		if len(pair) != 2 {
			return fmt.Errorf("%w: got %d", ErrBetweenCount, len(pair))
		}
		for _, b := range pair {
			switch operandShapeOf(b) {
			case shapeScalar:
			case shapeMissing:
				return ErrBetweenNullBound
			default:
				return ErrBetweenNonScalarBound
			}
		}
		return nil
	}
	if isRange {
		return fmt.Errorf("%w: got %T", ErrBetweenNotArray, value)
	}
	return nil
}

// operandShape is the shape class [ValidateOperand] judges an operand by.
type operandShape int

const (
	shapeScalar  operandShape = iota // in the accepted scalar set
	shapeMissing                     // nil
	shapeObject                      // an unnamed map type
	shapeArray                       // an unnamed slice or array type
	shapeOther                       // anything else
)

// operandShapeOf classifies v. The scalar set is named, not inferred: a value
// is a scalar only if its type is one of the accepted types, so a Go type the
// rule does not know is refused rather than compared as its printed form. A
// named type other than json.Number is never a scalar, whatever its kind: a
// String() method would make it print as that text.
func operandShapeOf(v any) operandShape {
	switch v.(type) {
	case nil:
		return shapeMissing
	case string, bool, json.Number,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64:
		return shapeScalar
	}
	t := reflect.TypeOf(v)
	if t.Name() != "" {
		return shapeOther
	}
	switch t.Kind() {
	case reflect.Map:
		return shapeObject
	case reflect.Slice, reflect.Array:
		return shapeArray
	}
	return shapeOther
}

// The JSON kinds a scalar operand can have.
const (
	operandKindNumber  = "number"
	operandKindString  = "string"
	operandKindBoolean = "boolean"
)

// operandKindOf is the JSON kind of a scalar operand: a string is a string, a
// bool a boolean, and a json.Number or any Go integer or float a number. It
// is "" for a value outside the scalar set, which [ValidateOperand] refuses.
func operandKindOf(v any) string {
	switch v.(type) {
	case string:
		return operandKindString
	case bool:
		return operandKindBoolean
	case json.Number,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64:
		return operandKindNumber
	}
	return ""
}

// operandDecimal reads a number operand exactly: a json.Number as written, a
// Go integer by its value, and a Go float by the shortest decimal that reads
// back as it. A number that is not a finite decimal — a json.Number that does
// not spell one, a NaN or an infinity — is refused with an error wrapping
// [ErrInvalidOperand].
func operandDecimal(v any) (Decimal, error) {
	var text string
	switch x := v.(type) {
	case json.Number:
		text = x.String()
	case int:
		text = strconv.FormatInt(int64(x), 10)
	case int8:
		text = strconv.FormatInt(int64(x), 10)
	case int16:
		text = strconv.FormatInt(int64(x), 10)
	case int32:
		text = strconv.FormatInt(int64(x), 10)
	case int64:
		text = strconv.FormatInt(x, 10)
	case uint:
		text = strconv.FormatUint(uint64(x), 10)
	case uint8:
		text = strconv.FormatUint(uint64(x), 10)
	case uint16:
		text = strconv.FormatUint(uint64(x), 10)
	case uint32:
		text = strconv.FormatUint(uint64(x), 10)
	case uint64:
		text = strconv.FormatUint(x, 10)
	case float32:
		text = strconv.FormatFloat(float64(x), 'g', -1, 32)
	case float64:
		text = strconv.FormatFloat(x, 'g', -1, 64)
	default:
		return Decimal{}, fmt.Errorf("%w: %T is not a number", ErrInvalidOperand, v)
	}
	d, err := ParseDecimal(text)
	if err != nil {
		return Decimal{}, fmt.Errorf("%w: the number %s is not a finite decimal", ErrInvalidOperand, truncateOperand(text))
	}
	return d, nil
}

// operandText writes an operand for an error message, its JSON kind visible:
// a string in quotes, a number and a boolean as written, a range pair in
// brackets. A long string is cut by [truncateOperand] before it is quoted, so
// the cost and the size of the message stay bounded.
func operandText(v any) string {
	switch x := v.(type) {
	case string:
		if len(x) > maxEchoedOperandBytes {
			return strconv.Quote(x[:maxEchoedOperandBytes]) + "...(truncated)"
		}
		return strconv.Quote(x)
	case []any:
		parts := make([]string, len(x))
		for i, b := range x {
			parts[i] = operandText(b)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case json.Number:
		return truncateOperand(x.String())
	}
	return truncateOperand(fmt.Sprint(v))
}
