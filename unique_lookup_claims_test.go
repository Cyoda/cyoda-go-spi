package spi_test

import (
	"encoding/json"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
	"github.com/cyoda/cyoda-go-spi/spitest"
)

// TestPlanKeyLookup_SignatureIsTheClaim holds the lookup to ComputeClaims: a
// search for a value the store claims looks up the very signature the claim
// of that value has, for every claimable number of the pushdown corpus and
// for dates of each type in several spellings.
func TestPlanKeyLookup_SignatureIsTheClaim(t *testing.T) {
	check := func(t *testing.T, raw string, operand any, record spi.DateTypeSet, declared ...spi.DataType) {
		t.Helper()
		key := spi.UniqueKey{ID: "k", Fields: []string{"$.v"}, DateTypes: []spi.DateTypeSet{record}}
		claims, err := spi.ComputeClaims([]spi.UniqueKey{key}, []byte(`{"v":`+raw+`}`))
		if err != nil {
			return // not claimable, so never held
		}
		filter := spi.Filter{Op: spi.FilterEq, Source: spi.SourceData, Path: "v", Value: operand, Declared: declared}
		plan, ok := spi.PlanKeyLookup(filter, []spi.UniqueKey{key})
		if !ok {
			t.Errorf("%s: claimed as %q, but the lookup is not used", raw, claims[0].Signature)
			return
		}
		if len(plan.Signatures) != 1 || plan.Signatures[0] != claims[0].Signature {
			t.Errorf("%s: claimed as %q, looked up as %q", raw, claims[0].Signature, plan.Signatures)
		}
	}
	t.Run("numbers", func(t *testing.T) {
		for _, n := range spitest.PushdownStoredNumbers() {
			check(t, n, json.Number(n), spi.NewDateTypeSet(), spi.UnboundDecimal)
		}
	})
	t.Run("dates", func(t *testing.T) {
		for typ, spellings := range map[spi.DataType][]string{
			spi.Year:          {"2024", "1969"},
			spi.YearMonth:     {"2024-06", "1969-12"},
			spi.LocalDate:     {"2024-06-01", "1969-12-31"},
			spi.LocalTime:     {"10:00", "10:00:00", "10:00:00.000000000", "23:59:59.999999999"},
			spi.LocalDateTime: {"2024-06-01T10:00", "2024-06-01T10:00:00", "1969-12-31T23:59:59.5"},
			spi.ZonedDateTime: {"2024-01-01T00:00:00Z", "2024-01-01T01:00:00+01:00", "2023-12-31T19:00:00-05:00", "1969-12-31T23:59:59.5Z"},
		} {
			for _, s := range spellings {
				raw, _ := json.Marshal(s)
				check(t, string(raw), s, spi.NewDateTypeSet(typ), typ, spi.String)
			}
		}
	})
}
