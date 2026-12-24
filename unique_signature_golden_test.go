package spi_test

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
	"github.com/cyoda/cyoda-go-spi/spitest"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/claim_tokens.golden")

const claimTokensGolden = "testdata/claim_tokens.golden"

// TestClaimTokens_Golden pins the claim token of every value of a fixed
// corpus. A token is stored by every backend and compared with the tokens of
// later writes, so a change to any line changes which stored values collide.
func TestClaimTokens_Golden(t *testing.T) {
	allDates := spi.NewDateTypeSet(spi.Year, spi.YearMonth, spi.LocalDate, spi.LocalTime, spi.LocalDateTime, spi.ZonedDateTime)
	none := spi.NewDateTypeSet()

	var lines []string
	add := func(record spi.DateTypeSet, v any) {
		rb, err := json.Marshal(record)
		if err != nil {
			t.Fatalf("marshal record %v: %v", record, err)
		}
		tok, err := spi.ClaimToken(v, record)
		out := strconv.Quote(tok)
		if err != nil {
			out = "ERR other"
			if errors.Is(err, spi.ErrPartialUniqueKey) {
				out = "ERR partial"
			}
		}
		lines = append(lines, fmt.Sprintf("%s\t%s\t%s", rb, goldenInput(v), out))
	}

	for _, n := range spitest.PushdownStoredNumbers() {
		add(none, json.Number(n))
	}
	for _, b := range []bool{true, false} {
		add(none, b)
	}
	texts := []string{
		"", "a", "hello", "42", "4.2e1", "true", "null", "a\nc", "a\x1fb", "s1:a",
		"привет", "😀", "é", "e\u0301", "\U0010FFFF",
		// Text that looks like a date or a time and is none.
		"2024-13", "2024-02-30", "24:00", "999",
	}
	for _, s := range texts {
		add(none, s)
		add(allDates, s)
	}
	dates := []struct {
		typ    spi.DataType
		values []string
	}{
		{spi.Year, []string{"2024", "1969"}},
		{spi.YearMonth, []string{"2024-06", "1969-12"}},
		{spi.LocalDate, []string{"2024-06-01", "1969-12-31"}},
		{spi.LocalTime, []string{"10:00", "10:00:00", "10:00:00.000000000", "23:59:59.999999999"}},
		{spi.LocalDateTime, []string{"2024-06-01T10:00", "2024-06-01T10:00:00", "1969-12-31T23:59:59.5"}},
		{spi.ZonedDateTime, []string{
			"2024-01-01T00:00:00Z", "2024-01-01T01:00:00+01:00", "2024-01-01T00:00Z",
			"2023-12-31T19:00:00-05:00", "1969-12-31T23:59:59.5Z", "1970-01-01T00:59:59.5+01:00",
		}},
	}
	for _, d := range dates {
		for _, v := range d.values {
			add(spi.NewDateTypeSet(d.typ), v)
			add(allDates, v)
			add(none, v)
		}
	}
	// A date under a record of one other type is text: a string has one date
	// or time type, and is not read as another.
	for _, d := range dates {
		for _, other := range dates {
			if other.typ == d.typ {
				continue
			}
			for _, v := range d.values {
				add(spi.NewDateTypeSet(other.typ), v)
			}
		}
	}
	got := strings.Join(lines, "\n") + "\n"

	if *updateGolden {
		if err := os.WriteFile(claimTokensGolden, []byte(got), 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	raw, err := os.ReadFile(claimTokensGolden)
	if err != nil {
		t.Fatalf("read golden (run with -update to create it): %v", err)
	}
	want := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(want) != len(lines) {
		t.Errorf("golden has %d lines, the corpus %d", len(want), len(lines))
	}
	for i := range min(len(want), len(lines)) {
		if want[i] != lines[i] {
			t.Errorf("line %d:\n got  %s\n want %s", i+1, lines[i], want[i])
		}
	}
}

// goldenInput writes a corpus value for a golden line: a number as its
// literal, a string quoted, a boolean as itself. A literal too long to read is
// shortened to its start and length; its token column still pins it.
func goldenInput(v any) string {
	switch v := v.(type) {
	case json.Number:
		s := string(v)
		if len(s) > 80 {
			return fmt.Sprintf("%s… (%d bytes)", s[:40], len(s))
		}
		return s
	case string:
		return strconv.Quote(v)
	default:
		return fmt.Sprint(v)
	}
}
