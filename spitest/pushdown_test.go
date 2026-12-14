package spitest

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// newTestView returns docs as a view with no store behind it, every document
// created at the same instant.
func newTestView(docs []pushdownDoc) *pushdownView {
	at := time.Date(2024, 6, 1, 12, 0, 0, 123456000, time.UTC)
	rows := make([]pushdownRow, len(docs))
	for i, d := range docs {
		id := newID()
		rows[i] = pushdownRow{id: id, doc: d, data: d.data(), meta: spi.EntityMeta{
			ID: id, State: d.state, TransitionForLatestSave: d.transition,
			TransactionID: "11111111-1111-1111-1111-111111111111",
			CreationDate:  at, LastModifiedDate: at,
		}}
	}
	return newPushdownView("test", rows)
}

// Each named case states by hand which stored values its filters select. The
// kernel defines a match, so it has to agree, and a case that selects nothing
// could not see a lost row.
func TestPushdownCorpus_NamedCasesMatchKernel(t *testing.T) {
	view := newTestView(namedPushdownDocs())
	for _, c := range namedPushdownCases {
		t.Run(c.name, func(t *testing.T) {
			require.NotEmpty(t, c.checks)
			for _, check := range c.checks {
				require.NotEmpty(t, check.want, "%s must select a row", describeFilter(check.filter))
				want := view.namedIDs(t, c.name, check.want)
				got, err := view.kernel(check.filter)
				require.NoError(t, err, describeFilter(check.filter))
				require.ElementsMatch(t, want, got, "%s: the case says %s, the kernel says %s",
					describeFilter(check.filter), view.describeRows(want), view.describeRows(got))
			}
		})
	}
}

// Every stored value is one that every backend can store: cyoda-go refuses the
// others before they reach a store.
func TestPushdownCorpus_StoredValuesAreStorable(t *testing.T) {
	docs := slices.Concat(namedPushdownDocs(), pushdownDocs(), longNumberDocs())
	require.NotEmpty(t, docs)
	for _, d := range docs {
		require.True(t, json.Valid(d.data()), "%s is not JSON", d)
	}
	for _, raw := range PushdownStoredNumbers() {
		v, err := spi.ParseDecimal(raw)
		require.NoError(t, err)
		// The limits are PostgreSQL's numeric, which reads the literal as
		// written, so the scale is the written one.
		require.LessOrEqual(t, int64(v.Scale()), int64(16383), "%s", abbreviate(raw))
		require.LessOrEqual(t, int64(v.Precision())-int64(v.Scale()), int64(131072), "%s", abbreviate(raw))
	}
}

// The generated run is only worth its time when its filters are valid, select
// rows, and reach every operator, declared type and field.
func TestPushdownCorpus_GeneratedFilters(t *testing.T) {
	seen := map[string]bool{}
	run := func(view *pushdownView, filters []spi.Filter) {
		var tally pushdownTally
		for _, f := range filters {
			got, err := view.kernel(f)
			if err != nil {
				t.Errorf("%s is not valid: %v", describeFilter(f), err)
			}
			tally.add(pushdownVerdict{evaluated: err == nil, matches: len(got)})
			collectFeatures(f, seen)
		}
		t.Log(tally)
		require.NoError(t, tally.plausible())
	}
	run(newTestView(longNumberDocs()), longNumberFilters())
	view := newTestView(pushdownDocs())
	run(view, pushdownFilters(rand.New(rand.NewPCG(pushdownSeed, 0)), view.rows[0].meta))

	for _, want := range []string{
		"op eq", "op ne", "op gt", "op gte", "op lt", "op lte", "op between", "op between_inclusive",
		"op contains", "op starts_with", "op ends_with", "op is_null", "op not_null", "op and", "op or", "op not",
		"[INTEGER]", "[LONG]", "[BIG_INTEGER]", "[UNBOUND_INTEGER]", "[DOUBLE]", "[BIG_DECIMAL]", "[UNBOUND_DECIMAL]",
		"[STRING]", "[CHARACTER]", "[BOOLEAN]", "[UUID_TYPE]", "[INTEGER, STRING]", "[LONG, DOUBLE]", "[ZONED_DATE_TIME, STRING]",
		"path v", "path a.b", "path tags[0]", "path obj.0", "path tags[*]",
		"path id", "path state", "path transitionForLatestSave", "path transactionId", "path creationDate", "path lastUpdateTime",
		"json.Number operand", "quoted number operand",
	} {
		require.True(t, seen[want], "no generated filter has %s", want)
	}
}

func collectFeatures(f spi.Filter, seen map[string]bool) {
	seen["op "+string(f.Op)] = true
	for _, c := range f.Children {
		collectFeatures(c, seen)
	}
	if len(f.Children) > 0 {
		return
	}
	seen["path "+f.Path] = true
	seen[describeDeclared(f.Declared)] = true
	for _, v := range append([]any{f.Value}, f.Values...) {
		switch x := v.(type) {
		case json.Number:
			seen["json.Number operand"] = true
		case string:
			if _, err := spi.ParseDecimal(x); err == nil {
				seen["quoted number operand"] = true
			}
		}
	}
}

func TestPushdownCorpus_PlausibleRun(t *testing.T) {
	good := pushdownTally{filters: 100, evaluated: 100, selecting: 100}
	require.NoError(t, good.plausible())

	notEvaluated := good
	notEvaluated.evaluated = 89
	require.ErrorContains(t, notEvaluated.plausible(), "evaluated")

	selectsNothing := good
	selectsNothing.selecting = 10
	require.ErrorContains(t, selectsNothing.plausible(), "select")

	require.Error(t, pushdownTally{}.plausible())
}

// The three assertions, on answers made up for the test.
func TestPushdownCorpus_Compare(t *testing.T) {
	view := newTestView([]pushdownDoc{
		{path: "v", raw: "1e400"}, {path: "v", raw: "5"}, {path: "v", raw: `"x"`},
	})
	big, five, text := view.rows[0].id, view.rows[1].id, view.rows[2].id
	f := spi.Filter{Op: spi.FilterLt, Source: spi.SourceData, Path: "v",
		Value: json.Number("1e500"), Declared: []spi.DataType{spi.UnboundDecimal}}
	kernel := []string{big, five}

	for _, c := range []struct {
		name       string
		candidates *candidateAnswer
		search     []string
		want       []string // each must appear; empty: no problem
	}{
		{name: "equal", candidates: &candidateAnswer{ids: kernel, exact: true}, search: kernel},
		{name: "superset candidates", candidates: &candidateAnswer{ids: []string{big, five, text}}, search: kernel},
		{name: "no candidates function", search: kernel},
		{name: "candidates lose a row", candidates: &candidateAnswer{ids: []string{five}}, search: kernel,
			want: []string{"UNDER-SELECT", "candidates", "v = 1e400", "[UNBOUND_DECIMAL] v lt 1e500"}},
		{name: "exact candidates lose a row", candidates: &candidateAnswer{ids: []string{five}, exact: true}, search: kernel,
			want: []string{"UNDER-SELECT", "candidates", "v = 1e400"}},
		{name: "exact plan selects more", candidates: &candidateAnswer{ids: []string{big, five, text}, exact: true}, search: kernel,
			want: []string{"OVER-SELECT", "exact", `v = "x"`}},
		{name: "search loses a row", candidates: &candidateAnswer{ids: kernel}, search: []string{five},
			want: []string{"UNDER-SELECT", "Search", "v = 1e400", "kernel", "v = 5"}},
		{name: "search selects more", search: []string{big, five, text},
			want: []string{"OVER-SELECT", "Search", `v = "x"`}},
		{name: "search returns a row twice", search: []string{big, five, five},
			want: []string{"twice", "Search", "v = 5"}},
		{name: "search returns an unknown row", search: []string{big, five, "no-such-id"},
			want: []string{"OVER-SELECT", "no-such-id"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := view.compare(f, kernel, c.candidates, c.search)
			if len(c.want) == 0 {
				require.Empty(t, got)
				return
			}
			for _, w := range c.want {
				require.Contains(t, got, w)
			}
		})
	}
}

func TestPushdownCorpus_LongLiteralsAreAbbreviated(t *testing.T) {
	long := pushdownDoc{path: "v", raw: longLiteral}
	require.Less(t, len(long.String()), 100)
	require.Contains(t, long.String(), "100011 bytes")
	require.Less(t, len(describeFilter(compareLeaf(spi.FilterEq, "v", longLiteral, spi.Double))), 120)
	// A cut never splits a character.
	require.True(t, strings.HasPrefix(abbreviate(strings.Repeat("п", 200)), "пп"))
	require.NotContains(t, abbreviate("a"+strings.Repeat("п", 200)), "�")
}

// A fuzz input becomes a filter only when its operands can be sent: text that
// is valid UTF-8 without U+0000, and an unquoted operand that is a JSON value.
func TestPushdownCorpus_FuzzFilter(t *testing.T) {
	for _, s := range pushdownFuzzSeeds {
		f, ok := fuzzPushdownFilter(s)
		require.True(t, ok, "%+v", s)
		_, err := spi.Prepare(f)
		require.NoError(t, err, describeFilter(f))
	}
	for _, bad := range []string{"\x00", "a\x00b", "\xff"} {
		_, ok := fuzzPushdownFilter(pushdownFuzzInput{a: bad, b: "1"})
		require.False(t, ok, "%q", bad)
	}
	f, ok := fuzzPushdownFilter(pushdownFuzzInput{a: "+5", b: "1"})
	require.True(t, ok)
	require.Equal(t, "+5", f.Value, "+5 is not a JSON number, so it stays text")
}
