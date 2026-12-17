package spi

import (
	"testing"

	"github.com/tidwall/gjson"
)

// Dates and times compare at full precision: a value is compared exactly as
// written, to the nanosecond. An operand and a stored value that differ below
// a millisecond are different values.
func TestTemporal_FullPrecision(t *testing.T) {
	cases := []struct {
		name     string
		op       FilterOp
		operand  any // a range's operand is its pair of bounds
		declared []DataType
		stored   string
		want     bool
	}{
		{"a sub-millisecond difference is not equal", FilterEq, "2024-01-01T00:00:00Z", []DataType{ZonedDateTime}, `"2024-01-01T00:00:00.0009Z"`, false},
		{"a sub-millisecond difference orders", FilterGt, "2024-01-01T00:00:00.0005Z", []DataType{ZonedDateTime}, `"2024-01-01T00:00:00.0007Z"`, true},
		{"a zoned date-time compares by instant", FilterEq, "2024-01-01T01:00:00+01:00", []DataType{ZonedDateTime}, `"2024-01-01T00:00:00Z"`, true},
		{"a nanosecond is a different time", FilterEq, "10:00:00.000000001", []DataType{LocalTime}, `"10:00:00"`, false},
		{"a range holds a value between sub-millisecond bounds", FilterBetween, []any{"2024-01-01T00:00:00.0001Z", "2024-01-01T00:00:00.0003Z"}, []DataType{ZonedDateTime}, `"2024-01-01T00:00:00.0002Z"`, true},
		{"an exclusive range leaves out a value on its bound", FilterBetween, []any{"2024-01-01T00:00:00.0001Z", "2024-01-01T00:00:00.0003Z"}, []DataType{ZonedDateTime}, `"2024-01-01T00:00:00.0001Z"`, false},
		{"an inclusive range holds a value on its bound", FilterBetweenInclusive, []any{"2024-01-01T00:00:00.0001Z", "2024-01-01T00:00:00.0003Z"}, []DataType{ZonedDateTime}, `"2024-01-01T00:00:00.0003Z"`, true},
		{"an inclusive range leaves out a value just past its bound", FilterBetweenInclusive, []any{"2024-01-01T00:00:00.0001Z", "2024-01-01T00:00:00.0003Z"}, []DataType{ZonedDateTime}, `"2024-01-01T00:00:00.0003001Z"`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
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
