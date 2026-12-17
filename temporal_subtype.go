package spi

import (
	"fmt"
	"time"
)

// This file parses the six date and time types (LocalDate, LocalDateTime,
// LocalTime, ZonedDateTime, Year, YearMonth) from their ISO-8601 forms, and
// classifies a string to the one type it is written in. A string has exactly
// one date or time type, the most specific one it parses as; there is no
// conversion between them: a coarse value is not moved to the start of a
// finer period, a finer value is not cut to a coarser one, and an offset-less
// date-time is not read as UTC on a zoned field.
//
// Precision and zone convention: a value keeps every digit it is written
// with, to the nanosecond. Every zone-less type (Year, YearMonth, LocalDate,
// LocalDateTime, LocalTime) is read on the UTC wall clock — its wall-clock
// fields are placed at UTC. Only ZonedDateTime carries a real instant (its
// offset is honoured). Two values are compared only when they have the same
// type, so the anchor never decides an answer.

// TemporalValue is a parsed date or time together with its type. It is
// produced by ParseTemporalSubtype.
type TemporalValue struct {
	// Type is the date or time type of the value.
	Type DataType
	// at is the value at full precision, in UTC: the wall-clock fields of a
	// zone-less type, the instant of a ZonedDateTime.
	at time.Time
}

// At returns the value at full precision, in UTC. A zone-less type is read on
// the UTC wall clock; a ZonedDateTime is its instant. Two values of one type
// compare as their At values compare.
func (tv TemporalValue) At() time.Time {
	return tv.at
}

// Canonical is the one spelling of the value as its type: two values of one
// type have the same spelling exactly when they are equal, and
// [ParseTemporalSubtype] reads it back as the same value of the same type.
//
// It is the type's ISO-8601 form. Where the type has a time of day, the
// seconds are always written and a fraction of a second only as far as it has
// digits. A ZonedDateTime is written in UTC with "Z".
//
// The one exception is an instant whose year in UTC is before 0000 or after
// 9999, such as 9999-12-31T23:59:59-05:00: it has no spelling in UTC that
// reads back, so it is written at the offset of the fewest whole hours that
// brings its year into that range.
func (tv TemporalValue) Canonical() string {
	switch tv.Type {
	case Year:
		return tv.at.Format("2006")
	case YearMonth:
		return tv.at.Format("2006-01")
	case LocalDate:
		return tv.at.Format("2006-01-02")
	case LocalTime:
		return tv.at.Format("15:04:05.999999999")
	case LocalDateTime:
		return tv.at.Format(canonicalDateTimeLayout)
	case ZonedDateTime:
		return canonicalInstant(tv.at)
	}
	return ""
}

const canonicalDateTimeLayout = "2006-01-02T15:04:05.999999999"

// canonicalInstant writes the instant at, which is in UTC, as
// [TemporalValue.Canonical] defines it. An instant that ParseTemporalSubtype
// read is at most 25 hours outside the years 0000 to 9999: the largest offset
// it accepts is 24:60.
func canonicalInstant(at time.Time) string {
	sign, step := "", time.Duration(0)
	switch {
	case at.Year() > 9999:
		sign, step = "-", -time.Hour
	case at.Year() < 0:
		sign, step = "+", time.Hour
	default:
		return at.Format(canonicalDateTimeLayout) + "Z"
	}
	hours := 0
	for at.Year() > 9999 || at.Year() < 0 {
		at = at.Add(step)
		hours++
	}
	// 25 hours is written 24:60, the only spelling of it that reads back.
	hh := min(hours, 24)
	return fmt.Sprintf("%s%s%02d:%02d", at.Format(canonicalDateTimeLayout), sign, hh, (hours-hh)*60)
}

// epochYear, epochMonth and epochDay are java.time.LocalDate.EPOCH
// (1970-01-01), the anchor date of a LocalTime.
var epochYear, epochMonth, epochDay = 1970, time.January, 1

// ---------------------------------------------------------------------------
// Per-subtype parsing (LeafFieldParser.kt formatters)
// ---------------------------------------------------------------------------

// localDateTimeLayouts are the offset-less ISO_LOCAL_DATE_TIME shapes we
// accept. A date-time with an offset is a ZonedDateTime, not a LocalDateTime.
var localDateTimeLayouts = []string{
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
	"2006-01-02T15:04",
}

// zonedDateTimeLayouts are the offset-bearing ISO_ZONED_DATE_TIME shapes we
// accept beyond time.RFC3339Nano (which already covers every seconds-present
// form, fractional or not): the seconds-optional form. Java's
// ISO_ZONED_DATE_TIME / ISO_DATE_TIME treat the seconds field as optional;
// RFC3339 does not, so this fills that gap. The offset designator is
// mandatory in this layout — it is never used to accept an offset-less
// string.
var zonedDateTimeLayouts = []string{
	"2006-01-02T15:04Z07:00",
}

var localTimeLayouts = []string{
	"15:04:05.999999999",
	"15:04:05",
	"15:04",
}

// ParseTemporalSubtype parses operand as exactly the temporal subtype t,
// returning ok=false if the string is not a valid representation of that
// subtype. ZonedDateTime requires an explicit offset (Z or +/-hh:mm), and
// LocalDateTime refuses one: an offset-less string is not a ZonedDateTime,
// and one with an offset is not a LocalDateTime. t must be one of the six
// temporal subtypes; any other DataType yields ok=false.
func ParseTemporalSubtype(operand string, t DataType) (TemporalValue, bool) {
	switch t {
	case Year:
		if !isAllDigits(operand) || len(trimSign(operand)) < 4 {
			return TemporalValue{}, false
		}
		tt, err := time.Parse("2006", operand)
		if err != nil {
			return TemporalValue{}, false
		}
		return zoneLess(Year, tt), true

	case YearMonth:
		tt, err := time.Parse("2006-01", operand)
		if err != nil {
			return TemporalValue{}, false
		}
		return zoneLess(YearMonth, tt), true

	case LocalDate:
		tt, err := time.Parse("2006-01-02", operand)
		if err != nil {
			return TemporalValue{}, false
		}
		return zoneLess(LocalDate, tt), true

	case LocalTime:
		for _, layout := range localTimeLayouts {
			if tt, err := time.Parse(layout, operand); err == nil {
				// Go anchors a time-only parse to year 0; move it to EPOCH.
				w := time.Date(epochYear, epochMonth, epochDay,
					tt.Hour(), tt.Minute(), tt.Second(), tt.Nanosecond(), time.UTC)
				return TemporalValue{Type: LocalTime, at: w}, true
			}
		}
		return TemporalValue{}, false

	case LocalDateTime:
		for _, layout := range localDateTimeLayouts {
			if tt, err := time.Parse(layout, operand); err == nil {
				return zoneLess(LocalDateTime, tt), true
			}
		}
		return TemporalValue{}, false

	case ZonedDateTime:
		// Requires an explicit offset. RFC3339Nano covers every
		// seconds-present form; fall back to the seconds-optional layout for
		// ISO_ZONED_DATE_TIME parity. An offset-less string fails both.
		tt, err := time.Parse(time.RFC3339Nano, operand)
		if err != nil {
			for _, layout := range zonedDateTimeLayouts {
				if tt, err = time.Parse(layout, operand); err == nil {
					break
				}
			}
		}
		if err != nil {
			return TemporalValue{}, false
		}
		return TemporalValue{Type: ZonedDateTime, at: tt.UTC()}, true

	default:
		return TemporalValue{}, false
	}
}

// zoneLess builds a zone-less TemporalValue from a time.Time whose fields are
// already the intended wall-clock values, re-anchored at UTC.
func zoneLess(t DataType, tt time.Time) TemporalValue {
	return TemporalValue{Type: t, at: wallOf(tt)}
}

// wallOf reads a time.Time's wall-clock fields (in its own location) and places
// them at UTC, discarding any offset.
func wallOf(tt time.Time) time.Time {
	return time.Date(tt.Year(), tt.Month(), tt.Day(),
		tt.Hour(), tt.Minute(), tt.Second(), tt.Nanosecond(), time.UTC)
}

func trimSign(s string) string {
	if len(s) > 0 && (s[0] == '+' || s[0] == '-') {
		return s[1:]
	}
	return s
}

func isAllDigits(s string) bool {
	s = trimSign(s)
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// naturalParseOrder is the precedence for classifying an operand to its natural
// subtype: the finest shape that parses wins. ZonedDateTime precedes
// LocalDateTime so an offset-bearing datetime keeps its offset (the two-way
// ambiguity noted in DataType.kt is resolved in favour of the more specific
// subtype).
var naturalParseOrder = []DataType{
	ZonedDateTime, LocalDateTime, LocalDate, LocalTime, YearMonth, Year,
}

// parseNatural classifies operand to its most specific temporal subtype.
func parseNatural(operand string) (TemporalValue, bool) {
	for _, t := range naturalParseOrder {
		if v, ok := ParseTemporalSubtype(operand, t); ok {
			return v, true
		}
	}
	return TemporalValue{}, false
}

// ClassifyTemporalString reports the most specific temporal DataType the given
// string parses as (per the natural-subtype precedence), or false if it is not
// a temporal value. Model discovery uses this to classify a data field's
// ISO-8601 string values as a temporal subtype, matching exactly how the leaf
// kernel classifies stored temporal values — so a field discovered as a
// temporal type evaluates with the same subtype the stored value carries.
func ClassifyTemporalString(s string) (DataType, bool) {
	v, ok := parseNatural(s)
	if !ok {
		return Null, false
	}
	return v.Type, true
}

// TemporalSubCondition is the date or time comparison of a leaf: the operand's
// type, the operand at full precision ([TemporalValue.At]), and the leaf's
// operator. It applies to a stored value of the same type only, compared with
// [CompareTemporal].
type TemporalSubCondition struct {
	Type DataType
	At   time.Time
	Op   FilterOp
}

func isTemporalSubtype(t DataType) bool {
	switch t {
	case LocalDate, LocalDateTime, LocalTime, ZonedDateTime, Year, YearMonth:
		return true
	default:
		return false
	}
}
