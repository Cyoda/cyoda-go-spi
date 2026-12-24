package spi

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// DateTypeSet is the record of a unique-key field's date and time types: the
// types among Year, YearMonth, LocalDate, LocalTime, LocalDateTime and
// ZonedDateTime the field declared when the key was defined. [ClaimToken]
// types a string by it, so a claim needs no schema.
//
// A set holds date and time types only, in one canonical order (by type name)
// without duplicates; [NewDateTypeSet] builds one. In JSON it is a list of
// type names in that order, and a set with no type is [], never null. The
// names are those of claimTypeName, not DataType.String.
type DateTypeSet []DataType

// NewDateTypeSet returns the set of the date and time types among types,
// sorted by name and without duplicates. Every other type is left out. The
// result is never nil: a field with no date or time type has an empty set.
func NewDateTypeSet(types ...DataType) DateTypeSet {
	set := DateTypeSet{}
	for _, t := range types {
		if isTemporalSubtype(t) && !slices.Contains(set, t) {
			set = append(set, t)
		}
	}
	slices.SortFunc(set, func(a, b DataType) int { return strings.Compare(claimTypeName[a], claimTypeName[b]) })
	return set
}

// MarshalJSON writes the set as a list of type names, sorted. It refuses a
// set that holds a type that is no date or time type.
func (s DateTypeSet) MarshalJSON() ([]byte, error) {
	names := make([]string, 0, len(s))
	for _, t := range s {
		name, ok := claimTypeName[t]
		if !ok {
			return nil, fmt.Errorf("date-type record holds %s, which is no date or time type", t)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	return json.Marshal(names)
}

// UnmarshalJSON reads a list of type names as claimTypeName writes them. A
// name that is no date or time type, null and anything but a list are
// refused. The set read is in the canonical order and never nil.
func (s *DateTypeSet) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return fmt.Errorf("date-type record is a list of type names, not null")
	}
	var names []string
	if err := json.Unmarshal(b, &names); err != nil {
		return fmt.Errorf("date-type record is a list of type names: %w", err)
	}
	types := make([]DataType, 0, len(names))
	for _, name := range names {
		t, ok := claimTypeOf[name]
		if !ok {
			return fmt.Errorf("date-type record names %q, which is no date or time type", name)
		}
		types = append(types, t)
	}
	*s = NewDateTypeSet(types...)
	return nil
}

// claimTypeName is the name of a date or time type in both stored forms of a
// unique key: a claim token and the key's date-type record (DateTypeSet in
// JSON). The names are written out here, not taken from DataType.String, so
// renaming a type changes neither a stored token nor a stored record.
var claimTypeName = map[DataType]string{
	Year:          "YEAR",
	YearMonth:     "YEAR_MONTH",
	LocalDate:     "LOCAL_DATE",
	LocalTime:     "LOCAL_TIME",
	LocalDateTime: "LOCAL_DATE_TIME",
	ZonedDateTime: "ZONED_DATE_TIME",
}

// claimTypeOf is the inverse of claimTypeName.
var claimTypeOf = func() map[string]DataType {
	m := make(map[string]DataType, len(claimTypeName))
	for t, name := range claimTypeName {
		m[name] = t
	}
	return m
}()
