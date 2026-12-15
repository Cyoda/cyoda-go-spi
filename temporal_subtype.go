package spi

import "time"

// This file parses the six date and time types (LocalDate, LocalDateTime,
// LocalTime, ZonedDateTime, Year, YearMonth) from their ISO-8601 forms, and
// classifies a string to the one type it is written in. A string has exactly
// one date or time type, the most specific one it parses as; there is no
// conversion between them: a coarse value is not moved to the start of a
// finer period, a finer value is not cut to a coarser one, and an offset-less
// date-time is not read as UTC on a zoned field.
//
// Millis/zone convention: every zone-less type (Year, YearMonth, LocalDate,
// LocalDateTime, LocalTime) is anchored to UTC when reduced to epoch-millis —
// its wall-clock fields are read as if the zone were UTC. Only ZonedDateTime
// carries a real instant (its offset is honoured). Two values are compared
// only when they have the same type, so the anchor never decides an answer.

// TemporalValue is a parsed date or time together with its type. It is
// produced by ParseTemporalSubtype.
type TemporalValue struct {
	// Type is the date or time type of the value.
	Type DataType
	// wall holds the value's wall-clock fields placed at UTC. For every zone-less
	// type this is the value itself; for a ZonedDateTime it is the local
	// (offset-zone) wall time.
	wall time.Time
	// offsetSecs is the ZonedDateTime offset east of UTC in seconds. It is
	// meaningful only while zoned is true.
	offsetSecs int
	// zoned is true only for a ZonedDateTime value.
	zoned bool
}

// Millis returns the value as floored epoch-milliseconds, ready to feed
// CompareTemporal. Zone-less subtypes are read at UTC; a live ZonedDateTime
// honours its offset to yield the true instant.
func (tv TemporalValue) Millis() int64 {
	if tv.zoned {
		return tv.wall.Add(-time.Duration(tv.offsetSecs) * time.Second).UnixMilli()
	}
	return tv.wall.UnixMilli()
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
				return TemporalValue{Type: LocalTime, wall: w}, true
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
		_, off := tt.Zone()
		return TemporalValue{
			Type:       ZonedDateTime,
			wall:       wallOf(tt),
			offsetSecs: off,
			zoned:      true,
		}, true

	default:
		return TemporalValue{}, false
	}
}

// zoneLess builds a zone-less TemporalValue from a time.Time whose fields are
// already the intended wall-clock values, re-anchored at UTC.
func zoneLess(t DataType, tt time.Time) TemporalValue {
	return TemporalValue{Type: t, wall: wallOf(tt)}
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
// type, the operand as epoch-millis, and the leaf's operator. Millis feeds
// CompareTemporal, against a stored value of the same type.
type TemporalSubCondition struct {
	Type   DataType
	Millis int64
	Op     FilterOp
}

func isTemporalSubtype(t DataType) bool {
	switch t {
	case LocalDate, LocalDateTime, LocalTime, ZonedDateTime, Year, YearMonth:
		return true
	default:
		return false
	}
}
