package spi

import (
	"slices"

	"github.com/google/uuid"
)

// StringTypeOf reports the type a string has on a field that declares the
// types in declared. The rule is the one ingestion uses, and it types a
// stored string and a string operand alike:
//
//   - the date or time type [ClassifyTemporalString] gives s, if the field
//     declares it;
//   - else String, if the field declares it;
//   - else UUIDType, if the field declares it and s is a UUID in its
//     36-character hyphenated form, in either case;
//   - else none: ok is false.
//
// So on [LocalDate, String] "2024-06-01" is a LocalDate and "hello" a String,
// and on [LocalDateTime] "2024-01-01T10:00:00+02:00" has no type: it is a
// ZonedDateTime. No other declared type — a number, Boolean, Character,
// TimeUUIDType — gives a string a type: a string is not converted to another
// JSON kind.
func StringTypeOf(s string, declared []DataType) (DataType, bool) {
	ts, ok := stringTypeOf(s, declared)
	return ts.typ, ok
}

// typedString is a string with its type on a field, and the parsed value of
// that type when it has one: the TemporalValue of a date or time, the UUID of
// a UUID.
type typedString struct {
	typ      DataType
	temporal TemporalValue
	id       uuid.UUID
}

// hyphenatedUUIDLen is the length of a UUID written 8-4-4-4-12.
const hyphenatedUUIDLen = 36

// stringTypeOf is [StringTypeOf] that also keeps the value it parsed, so a
// caller does not parse s twice.
func stringTypeOf(s string, declared []DataType) (typedString, bool) {
	var hasTemporal, hasString, hasUUID bool
	for _, t := range declared {
		switch {
		case isTemporalSubtype(t):
			hasTemporal = true
		case t == String:
			hasString = true
		case t == UUIDType:
			hasUUID = true
		}
	}
	if hasTemporal {
		if tv, ok := parseNatural(s); ok && slices.Contains(declared, tv.Type) {
			return typedString{typ: tv.Type, temporal: tv}, true
		}
	}
	if hasString {
		return typedString{typ: String}, true
	}
	if hasUUID {
		// uuid.Parse also reads braces, a urn and bare digits, and does not
		// look at the two outer characters of a 38-character string. Only the
		// hyphenated form has this length.
		if len(s) == hyphenatedUUIDLen {
			if id, err := uuid.Parse(s); err == nil {
				return typedString{typ: UUIDType, id: id}, true
			}
		}
	}
	return typedString{}, false
}
