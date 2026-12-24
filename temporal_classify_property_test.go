package spi_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
	"github.com/cyoda/cyoda-go-spi/spitest"
)

// A string that ParseTemporalSubtype reads as a date or time type T is one that
// ClassifyTemporalString types as T. A date key of type T, built on the
// parse, is therefore non-NULL exactly for the stored strings a condition of
// type T applies to, and a date condition over it is exact.
//
// The strings are the corpus's stored strings and 200,000 date-shaped strings
// from a fixed seed: fields at and beyond their limits, every separator and
// offset form the parse has to refuse, and single-character mutations.
func TestParseTemporalSubtype_ImpliesClassify(t *testing.T) {
	types := []spi.DataType{spi.Year, spi.YearMonth, spi.LocalDate, spi.LocalTime, spi.LocalDateTime, spi.ZonedDateTime}
	texts := append(spitest.PushdownStoredStrings(), dateShapedStrings(200_000)...)

	parsed := map[spi.DataType]int{}
	for _, s := range texts {
		classified, isDate := spi.ClassifyTemporalString(s)
		for _, typ := range types {
			if _, ok := spi.ParseTemporalSubtype(s, typ); !ok {
				continue
			}
			parsed[typ]++
			if !isDate || classified != typ {
				t.Errorf("%q parses as %s, and ClassifyTemporalString gives %s, %v", s, typ, classified, isDate)
			}
		}
	}
	// Each type has to be reached often enough for the property to say much.
	for _, typ := range types {
		if parsed[typ] < 1000 {
			t.Errorf("only %d of the strings parse as %s: the property is tested too little", parsed[typ], typ)
		}
	}
}

// dateShapedStrings returns n strings built like dates and times of every
// type, many of them valid, from a fixed seed.
func dateShapedStrings(n int) []string {
	rng := rand.New(rand.NewPCG(1, 2))
	pick := func(of ...string) string { return of[rng.IntN(len(of))] }
	days := []string{"2024-02-29", "2023-02-29", "1900-02-29", "2000-02-29", "2023-02-28", "0000-01-01", "9999-12-31",
		"1969-12-31", "1970-01-01", "2024-01-01", "2024-12-31", "2024-04-31", "2024-06-00", "2024-6-01", "2024-01-32"}
	others := []string{"2024", "1969", "0000", "9999", "+2024", "-2024", "02024", "999", "2024-06", "0000-01", "9999-12",
		"2024-00", "2024-13", "2024-1", ""}
	out := make([]string, 0, n)
	for range n {
		var s string
		switch rng.IntN(3) {
		case 0: // a year, a year and month, or a near miss of one
			s = pick(others...)
		default: // a date, and mostly a time on it
			s = pick(days...)
			if rng.IntN(4) > 0 {
				s += pick("T", "T", "T", "T", " ", "t", "") + pick("00", "09", "23", "7", "24", "007") +
					pick(":", ":", ":", "") + pick("00", "59", "30", "60", "5")
				if rng.IntN(3) > 0 {
					s += ":" + pick("00", "01", "59", "60", "3") +
						pick("", "", ".5", ",5", ".", ".000000001", ".9999999999999", ".1234567891", ".120", ".x")
				}
				if rng.IntN(2) == 0 { // an offset, or none: a local date-time
					s += pick("Z", "Z", "z", "+00:00", "-00:00", "+01:00", "+24:00", "-24:00", "+24:60", "+00:60",
						"-24:60", "+25:00", "+05:61", "+05:30", "-0530", "+0100", "+05", "-5:00", "Z ")
				}
				if rng.IntN(3) == 0 {
					_, s, _ = strings.Cut(s, "T") // the time alone
				}
			}
		}
		if b := []byte(s); len(b) > 0 && rng.IntN(5) == 0 {
			b[rng.IntN(len(b))] = "0123456789-:.,TZ+ x"[rng.IntN(19)]
			s = string(b)
		}
		out = append(out, s)
	}
	return out
}
