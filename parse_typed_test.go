package spi

import "testing"

// A string has the date or time type it classifies as, if the field declares
// it; else String, if declared; else UUID, if declared and the string reads as
// one; else no type. No other declared type gives a string a type.
func TestStringTypeOf(t *testing.T) {
	const id = "550e8400-e29b-41d4-a716-446655440000"
	cases := []struct {
		s        string
		declared []DataType
		want     DataType
		ok       bool
	}{
		{"2024-06-01", []DataType{LocalDate, String}, LocalDate, true},
		{"hello", []DataType{LocalDate, String}, String, true},
		{"2024-01-01T10:00:00+02:00", []DataType{LocalDateTime}, 0, false},
		{"2024-01-01T10:00:00+02:00", []DataType{LocalDateTime, String}, String, true},
		{"2024-01-01T10:00:00", []DataType{ZonedDateTime}, 0, false},
		{"2024-01-01T10:00:00Z", []DataType{ZonedDateTime}, ZonedDateTime, true},
		{"2024", []DataType{ZonedDateTime}, 0, false},
		{"2024", []DataType{Year}, Year, true},
		{"2024", []DataType{Integer}, 0, false},
		{"2024-06-01", []DataType{String}, String, true},
		{"", []DataType{String}, String, true},
		{"true", []DataType{Boolean}, 0, false},
		{"a", []DataType{Character}, 0, false},
		{id, []DataType{TimeUUIDType}, 0, false},
		{id, []DataType{UUIDType}, UUIDType, true},
		{"550E8400-E29B-41D4-A716-446655440000", []DataType{UUIDType}, UUIDType, true},
		{"not-a-uuid", []DataType{UUIDType}, 0, false},
		{"x", []DataType{Null}, 0, false},
		{"x", nil, 0, false},
	}
	for _, c := range cases {
		got, ok := StringTypeOf(c.s, c.declared)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("StringTypeOf(%q, %v) = %v, %v; want %v, %v", c.s, c.declared, got, ok, c.want, c.ok)
		}
	}
}
