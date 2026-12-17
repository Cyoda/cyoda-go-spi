package spi

import (
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// ParseTemporalSubtype — per-subtype ISO-8601 acceptance (LeafFieldParser.kt)
// ---------------------------------------------------------------------------

func TestTemporalParseSubtype_Acceptance(t *testing.T) {
	cases := []struct {
		operand string
		typ     DataType
		wantOK  bool
	}{
		{"2024", Year, true},
		{"2024-09", YearMonth, true},
		{"2024-09-09", LocalDate, true},
		{"2024-09-09T10:30:00", LocalDateTime, true},
		{"10:30:00", LocalTime, true},
		{"2024-09-09T10:30:00+01:00", ZonedDateTime, true},
		{"2024-09-09T10:30:00Z", ZonedDateTime, true},

		// Seconds-optional forms (Java ISO_ZONED_DATE_TIME / ISO_DATE_TIME
		// parity — seconds are optional, unlike RFC3339Nano).
		{"2024-09-09T10:30+01:00", ZonedDateTime, true},
		{"2024-09-09T10:30Z", ZonedDateTime, true},
		{"2024-09-09T10:30", LocalDateTime, true},

		// LOCAL_DATE_TIME REFUSES an offset: a date-time with one is a
		// ZonedDateTime, and its zone is never dropped.
		{"2024-09-09T10:30+01:00", LocalDateTime, false},
		{"2024-09-09T10:30:00Z", LocalDateTime, false},

		// ZONED_DATE_TIME REQUIRES an offset — offset-less input must fail
		// (the data-field offset-mandatory rule), seconds-present or not.
		{"2024-09-09T10:30:00", ZonedDateTime, false},
		{"2024-09-09T10:30", ZonedDateTime, false},

		// Cross-type rejections: a coarse string must not parse as a finer type.
		{"2024", YearMonth, false},
		{"2024", LocalDate, false},
		{"2024-09", LocalDate, false},
		{"2024-09-09", YearMonth, false},
		{"2024-09-09", Year, false},
		{"10:30:00", LocalDate, false},
		{"not-a-date", LocalDate, false},
	}
	for _, c := range cases {
		_, ok := ParseTemporalSubtype(c.operand, c.typ)
		if ok != c.wantOK {
			t.Errorf("ParseTemporalSubtype(%q, %v) ok=%v, want %v", c.operand, c.typ, ok, c.wantOK)
		}
	}
}

// At is the value at full precision, in UTC: a zone-less type on the UTC wall
// clock, a ZonedDateTime as its instant. No digit is cut.
func TestTemporalParseSubtype_At(t *testing.T) {
	cases := []struct {
		operand string
		typ     DataType
		want    time.Time
	}{
		{"2024", Year, time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)},
		{"2024-09", YearMonth, time.Date(2024, time.September, 1, 0, 0, 0, 0, time.UTC)},
		{"2024-09-09", LocalDate, time.Date(2024, time.September, 9, 0, 0, 0, 0, time.UTC)},
		{"2024-09-09T10:11:12.123456789", LocalDateTime, time.Date(2024, time.September, 9, 10, 11, 12, 123456789, time.UTC)},
		{"10:11:12.000000001", LocalTime, time.Date(1970, time.January, 1, 10, 11, 12, 1, time.UTC)},
		// 10:30+01:00 is 09:30Z.
		{"2024-09-09T10:30:00.0000001+01:00", ZonedDateTime, time.Date(2024, time.September, 9, 9, 30, 0, 100, time.UTC)},
	}
	for _, c := range cases {
		tv, ok := ParseTemporalSubtype(c.operand, c.typ)
		if !ok {
			t.Fatalf("ParseTemporalSubtype(%q, %v) ok=false", c.operand, c.typ)
		}
		if got := tv.At(); !got.Equal(c.want) || got.Location() != time.UTC {
			t.Errorf("ParseTemporalSubtype(%q, %v).At() = %v, want %v", c.operand, c.typ, got, c.want)
		}
	}
}

// TestTemporalParseSubtype_SecondsOptional pins the Java ISO_ZONED_DATE_TIME /
// ISO_DATE_TIME parity fix: seconds are optional, unlike time.RFC3339Nano
// which mandates them. A seconds-absent operand must parse to the same
// instant/wall-clock as its seconds-present (":00") equivalent, and
// ZonedDateTime must still require an explicit offset.
func TestTemporalParseSubtype_SecondsOptional(t *testing.T) {
	// ZonedDateTime, offset present, seconds absent: same instant as the
	// seconds-present form (seconds default to :00).
	withSecs, ok := ParseTemporalSubtype("2024-09-09T10:30:00+01:00", ZonedDateTime)
	if !ok {
		t.Fatalf("seconds-present ZDT operand failed to parse")
	}
	noSecs, ok := ParseTemporalSubtype("2024-09-09T10:30+01:00", ZonedDateTime)
	if !ok {
		t.Fatalf("ParseTemporalSubtype(%q, ZonedDateTime) ok=false, want true", "2024-09-09T10:30+01:00")
	}
	if !noSecs.At().Equal(withSecs.At()) {
		t.Fatalf("seconds-optional ZDT instant mismatch: got %v, want %v (from seconds-present form)",
			noSecs.At(), withSecs.At())
	}

	// LocalDateTime, offset absent, seconds absent: same wall-clock as the
	// seconds-present form.
	withSecsLDT, ok := ParseTemporalSubtype("2024-09-09T10:30:00", LocalDateTime)
	if !ok {
		t.Fatalf("seconds-present LocalDateTime operand failed to parse")
	}
	noSecsLDT, ok := ParseTemporalSubtype("2024-09-09T10:30", LocalDateTime)
	if !ok {
		t.Fatalf("ParseTemporalSubtype(%q, LocalDateTime) ok=false, want true", "2024-09-09T10:30")
	}
	if !noSecsLDT.At().Equal(withSecsLDT.At()) {
		t.Fatalf("seconds-optional LocalDateTime wall-clock mismatch: got %v, want %v (from seconds-present form)",
			noSecsLDT.At(), withSecsLDT.At())
	}

	// ZonedDateTime still REQUIRES an offset: a bare seconds-optional string
	// must not parse as ZonedDateTime, only as LocalDateTime.
	if _, ok := ParseTemporalSubtype("2024-09-09T10:30", ZonedDateTime); ok {
		t.Fatalf("ParseTemporalSubtype(%q, ZonedDateTime) ok=true, want false (offset still required)", "2024-09-09T10:30")
	}
}
