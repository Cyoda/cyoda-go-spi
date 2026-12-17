package spi

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/tidwall/gjson"
)

// An operand is admitted only when it has a type on the field and the
// operator applies to that type. No value is converted between JSON types:
// a quoted number is not a number, a quoted boolean is not a boolean, a
// number is not text and not a year, and a date or time operand is written
// in the format of the declared type itself.
func TestExpandLeaf_AdmissionTable(t *testing.T) {
	cases := []struct {
		name     string
		op       FilterOp
		operand  any
		values   []any
		declared []DataType
		wantErr  bool
	}{
		{"quoted number on a number field", FilterEq, "7", nil, []DataType{Integer}, true},
		{"number on a text field", FilterEq, json.Number("7"), nil, []DataType{String}, true},
		{"boolean as a text fragment", FilterContains, true, nil, []DataType{String}, true},
		{"quoted boolean on a boolean field", FilterEq, "true", nil, []DataType{Boolean}, true},
		{"number on a year field", FilterEq, json.Number("2024"), nil, []DataType{Year}, true},
		{"coarse date on a zoned field", FilterLt, "2024", nil, []DataType{ZonedDateTime}, true},
		{"offset date-time on a local date-time field", FilterEq, "2024-01-01T10:00:00+02:00", nil, []DataType{LocalDateTime}, true},
		{"offset-less date-time on a zoned field", FilterEq, "2024-01-01T10:00:00", nil, []DataType{ZonedDateTime}, true},
		{"ordering on a boolean", FilterGt, true, nil, []DataType{Boolean}, true},
		{"text operator on a date field", FilterContains, "x", nil, []DataType{ZonedDateTime}, true},
		{"text operator on a number field", FilterContains, "x", nil, []DataType{Integer}, true},
		{"operand on a NULL-only field", FilterEq, json.Number("1"), nil, []DataType{Null}, true},
		{"operand on a field with no declared type", FilterEq, json.Number("1"), nil, nil, true},
		{"range bounds of two types", FilterBetween, nil, []any{"2024-01-01", "zzz"}, []DataType{LocalDate, String}, true},
		{"ordering on a uuid", FilterGt, "550e8400-e29b-41d4-a716-446655440000", nil, []DataType{UUIDType}, true},
		{"uuid in braces", FilterEq, "{550e8400-e29b-41d4-a716-446655440000}", nil, []DataType{UUIDType}, true},
		{"uuid as a urn", FilterEq, "urn:uuid:550e8400-e29b-41d4-a716-446655440000", nil, []DataType{UUIDType}, true},
		{"uuid without hyphens", FilterEq, "550e8400e29b41d4a716446655440000", nil, []DataType{UUIDType}, true},
		{"uuid between two other characters", FilterEq, "x7d444840-9dc0-11d1-b245-5ffdce74fad2y", nil, []DataType{UUIDType}, true},
		{"range over booleans", FilterBetween, nil, []any{false, true}, []DataType{Boolean}, true},
		{"number as a text fragment", FilterContains, json.Number("5"), nil, []DataType{String}, true},

		{"fractional number on an integer field", FilterEq, json.Number("7.5"), nil, []DataType{Integer}, false},
		{"text on a number-or-text field", FilterEq, "42", nil, []DataType{Integer, String}, false},
		{"number on a number-or-text field", FilterEq, json.Number("42"), nil, []DataType{Integer, String}, false},
		{"text pattern on a text field", FilterLike, "a%", nil, []DataType{String}, false},
		{"date ordering on a date-or-text field", FilterGt, "2024-06-01", nil, []DataType{LocalDate, String}, false},
		{"zoned date-time on a zoned field", FilterEq, "2024-01-01T00:00:00Z", nil, []DataType{ZonedDateTime}, false},
		{"presence test on a NULL-only field", FilterIsNull, nil, nil, []DataType{Null}, false},
		{"uppercase uuid on a uuid field", FilterEq, "550E8400-E29B-41D4-A716-446655440000", nil, []DataType{UUIDType}, false},
		{"text on a text field", FilterEq, "a", nil, []DataType{String}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ExpandLeaf(c.op, c.operand, c.values, c.declared)
			if !c.wantErr {
				if err != nil {
					t.Fatalf("ExpandLeaf(%s %v on %v) = %v, want admitted", c.op, c.operand, c.declared, err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ExpandLeaf(%s %v %v on %v) admitted the leaf, want ErrOperandTypeMismatch", c.op, c.operand, c.values, c.declared)
			}
			if !errors.Is(err, ErrOperandTypeMismatch) {
				t.Fatalf("ExpandLeaf(%s %v %v on %v) = %v, want ErrOperandTypeMismatch", c.op, c.operand, c.values, c.declared, err)
			}
		})
	}
}

// A positive operator compares the operand only with stored values of the
// operand's type. A present value of any other type is a non-match for a
// positive operator and a match for a negative one; null matches no binary
// operator.
func TestEvalLeaf_TypedMatching(t *testing.T) {
	cases := []struct {
		name     string
		op       FilterOp
		operand  any
		declared []DataType
		stored   string
		want     bool
	}{
		{"number sees a stored number", FilterEq, json.Number("42"), []DataType{Integer, String}, `42`, true},
		{"number does not see stored text", FilterEq, json.Number("42"), []DataType{Integer, String}, `"42"`, false},
		{"text sees stored text", FilterEq, "42", []DataType{Integer, String}, `"42"`, true},
		{"text does not see a stored number", FilterEq, "42", []DataType{Integer, String}, `42`, false},
		{"text ordering does not see a stored date-time", FilterGt, "b", []DataType{ZonedDateTime, String}, `"2024-01-01T00:00:00Z"`, false},
		{"text ordering sees stored text", FilterGt, "b", []DataType{ZonedDateTime, String}, `"c"`, true},
		{"text operator does not see a stored date-time", FilterContains, "2024", []DataType{ZonedDateTime, String}, `"2024-01-01T00:00:00Z"`, false},
		{"text operator sees stored text", FilterContains, "2024", []DataType{ZonedDateTime, String}, `"x2024"`, true},
		{"negative text operator over a stored date-time", FilterNotContains, "2024", []DataType{ZonedDateTime, String}, `"2024-01-01T00:00:00Z"`, true},
		{"date ordering does not see stored text", FilterGt, "2024-06-01", []DataType{LocalDate, String}, `"hello"`, false},
		{"negative operator over an untyped present value", FilterNe, json.Number("5"), []DataType{Integer}, `"hello"`, true},
		{"negative operator over null", FilterNe, json.Number("5"), []DataType{Integer}, `null`, false},
		{"uuid sees a stored uuid in the other case", FilterEq, "550e8400-e29b-41d4-a716-446655440000", []DataType{UUIDType}, `"550E8400-E29B-41D4-A716-446655440000"`, true},
		{"uuid does not see a stored uuid in braces", FilterEq, "550e8400-e29b-41d4-a716-446655440000", []DataType{UUIDType}, `"{550e8400-e29b-41d4-a716-446655440000}"`, false},
		{"number does not see a quoted number", FilterEq, json.Number("5"), []DataType{Integer}, `"5"`, false},
		// A range compares only stored values of its bounds' type.
		{"year range does not see a stored date", FilterBetween, []any{"2023", "2025"}, []DataType{Year, LocalDate}, `"2024-06-01"`, false},
		{"year range sees a stored year", FilterBetween, []any{"2023", "2025"}, []DataType{Year, LocalDate}, `"2024"`, true},
		{"text range does not see a stored date", FilterBetween, []any{"1", "3"}, []DataType{LocalDate, String}, `"2024-06-01"`, false},
		{"text range sees stored text", FilterBetween, []any{"1", "3"}, []DataType{LocalDate, String}, `"2x"`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// A range operator's operand is the pair of bounds.
			operand, values := c.operand, []any(nil)
			if pair, ok := c.operand.([]any); ok {
				operand, values = nil, pair
			}
			exp, err := ExpandLeaf(c.op, operand, values, c.declared)
			if err != nil {
				t.Fatalf("ExpandLeaf(%s %v on %v) = %v", c.op, c.operand, c.declared, err)
			}
			if got := EvalLeaf(exp, gjson.Parse(c.stored)); got != c.want {
				t.Errorf("EvalLeaf(%s %v on %v, stored %s) = %v, want %v", c.op, c.operand, c.declared, c.stored, got, c.want)
			}
		})
	}
}
