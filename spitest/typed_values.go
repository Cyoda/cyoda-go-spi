package spitest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// typed_values.go holds a backend to the kernel over stored values of every
// kind at once: the order of a field of dates and of the built-in fields, the
// comparison of a stamp with an operand finer than it, and native groups. What
// is expected is computed from the entities the store returns, so it holds for
// a backend that stores a number in a spelling of its own.

// mixedValues are stored values of every kind a field of dates can hold: dates
// of each type in several spellings and precisions, near misses, text that has
// to be escaped, the other JSON kinds, numbers that one float64 stands for or
// none does, and "" for an absent field.
var mixedValues = []string{
	`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`, `"2024-01-01T00:00:00.5Z"`, `"2024-01-01T00:00:00,25Z"`,
	`"2024-01-01T00:00:00.500000001Z"`, `"2024-01-01T00:00:00.5000000019Z"`, `"2024-01-01T00:00Z"`, `"2024-01-01T5:00:00Z"`,
	`"0000-01-01T00:00:00+24:60"`, `"9999-12-31T23:59:59.999999999-24:60"`, `"1969-12-31T23:59:59.9Z"`, `"1969-12-31T23:59:59.1Z"`,
	`"2024-01-01T00:00:00"`, `"2024-01-01T00:00"`, `"2024-01-01T00:00:00.123456789"`, `"0000-02-29T12:00"`,
	`"2024-01-01"`, `"2024-02-29"`, `"2023-02-29"`, `"1900-02-29"`, `"2000-02-29"`, `"2024-13-01"`, `"9999-12-31"`,
	`"10:00"`, `"9:00"`, `"10:00:00.1"`, `"10:00:00,1"`, `"24:00"`, `"23:59:59.9999999999"`, `"10:00:60"`,
	`"2024"`, `"0000"`, `"9999"`, `"+2024"`, `"-2024"`, `"02024"`, `"2024-01"`, `"2024-00"`, `"2024-1"`,
	`"2024-01-01T00:00:00z"`, `"2024-01-01t00:00:00Z"`, `"2024-01-01 00:00:00Z"`, `"2024-01-01T00:00:00+0100"`, `"2024-01-01T00:00:00+25:00"`,
	`"2024-01-01T00:00:00.Z"`, `" 2024-01-01"`, `"2024-01-01 "`, `"2024-01-01\n"`, `"\u0032024-01-01"`,
	`""`, `"abc"`, `"ABC"`, `"é"`, `"\"quoted\""`, `"a\nb"`, `"z"`, `"𝒜"`, `"～"`, `"٢٠٢٤"`, `"5"`, `"true"`,
	`5`, `5.0`, `5e0`, `10`, `-1.50`, `1e3`, `0`, `-0`, `0.0`, `0.1`, `1E-1`, `true`, `false`, `{"a":1}`, `[1]`, `[1, 2]`, `null`, ``,
	// Two numbers with one float64 text, so that the entity id decides between
	// them and not their digits.
	`0.1234567890123456789`, `0.12345678901234568`, `0.1234567890123456789`, `0.12345678901234568`,
	// The first is the text of its float64, 18014398509481992, for it is
	// shorter and reads back as it. So it sorts before the second.
	`18014398509481990.0`, `18014398509481991`,
	`123456789012345678901234567890`, `123456789012345678901234567891`, `123456789012345678901234567890.0`,
	`1e-400`, `-1e-400`, `1e400`, `10e399`, `-1e400`,
}

// temporalTypes are the date and time types.
var temporalTypes = []spi.DataType{spi.Year, spi.YearMonth, spi.LocalDate, spi.LocalTime, spi.LocalDateTime, spi.ZonedDateTime}

// mixedStore is a model that holds mixedValues, each at the paths "v" and
// "in.v", in alternating states of which one is empty. Every entity but one was
// saved before at, and each of those has a whole number of its own at "n".
type mixedStore struct {
	ctx   context.Context
	store spi.EntityStore
	model spi.ModelRef
	at    time.Time
}

func seedMixedStore(t *testing.T, h Harness) mixedStore {
	t.Helper()
	m := mixedStore{ctx: tenantContext(h.NewTenant()), model: spi.ModelRef{EntityName: "m-mixed-values", ModelVersion: "1"}}
	EnsureLockedModel(t, h.Factory, m.ctx, m.model)
	save := func(values []string) {
		withTx(t, h, m.ctx, func(txCtx spiCtx) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			for i, v := range values {
				data := fmt.Sprintf(`{"n":%d}`, i+1)
				if v != "" {
					data = fmt.Sprintf(`{"n":%d,"v":%s,"in":{"v":%s}}`, i+1, v, v)
				}
				_, err := es.Save(txCtx, &spi.Entity{
					Meta: spi.EntityMeta{ID: newID(), ModelRef: m.model, State: []string{"", "open"}[i%2]},
					Data: []byte(data),
				})
				require.NoError(t, err, "save %s", v)
			}
		})
	}
	// Reversed, so that the entity ids, which grow, do not follow the list.
	values := slices.Clone(mixedValues)
	slices.Reverse(values)
	save(values)
	h.AdvanceClock(time.Millisecond)
	m.at = h.Now().UTC()
	h.AdvanceClock(time.Millisecond)
	save([]string{`"2024-06-01"`})

	var err error
	m.store, err = h.Factory.EntityStore(m.ctx)
	require.NoError(t, err)
	return m
}

// entities are the stored entities, at an instant when pit is set.
func (m mixedStore) entities(t *testing.T, pit *time.Time) []*spi.Entity {
	t.Helper()
	all, err := m.store.GetPage(m.ctx, m.model, 1000, 0, pit)
	require.NoError(t, err)
	want := len(mixedValues)
	if pit == nil {
		want++
	}
	require.Len(t, all, want, "the store holds another number of entities than were saved")
	return all
}

// kernelOrder sorts entities as [spi.LessByOrder] does, with ties in the
// backend's own order of entity ids, ascending. An order by "id" is one tie.
func kernelOrder(h Harness, entities []*spi.Entity, order []spi.OrderSpec) []*spi.Entity {
	sorted := slices.Clone(entities)
	slices.SortFunc(sorted, func(a, b *spi.Entity) int {
		x, y := *a, *b
		x.Meta.ID, y.Meta.ID = "", "" // a tie of the keys is a tie
		switch {
		case spi.LessByOrder(&x, &y, order):
			return -1
		case spi.LessByOrder(&y, &x, order):
			return 1
		}
		return h.IDOrder(a.Meta.ID, b.Meta.ID)
	})
	return sorted
}

// orderProblem is "" when got holds the entities of want in their order, and
// otherwise names the first place where it does not.
func orderProblem(got, want []*spi.Entity) string {
	show := func(e *spi.Entity) string {
		return fmt.Sprintf("%s (%s, state %q)", abbreviate(string(e.Data)), e.Meta.ID, e.Meta.State)
	}
	for i := range min(len(got), len(want)) {
		if got[i].Meta.ID != want[i].Meta.ID {
			return fmt.Sprintf("at %d there is %s, want %s", i, show(got[i]), show(want[i]))
		}
	}
	if len(got) != len(want) {
		return fmt.Sprintf("there are %d entities, want %d", len(got), len(want))
	}
	return ""
}

// orderedReader is a read of a model in an order.
type orderedReader func(t *testing.T, ctx context.Context, store spi.EntityStore, model spi.ModelRef, order []spi.OrderSpec, pit *time.Time) []*spi.Entity

func searchOrdered(t *testing.T, ctx context.Context, store spi.EntityStore, model spi.ModelRef, order []spi.OrderSpec, pit *time.Time) []*spi.Entity {
	t.Helper()
	got, err := store.Search(ctx, spi.Filter{}, spi.SearchOptions{
		ModelName: model.EntityName, ModelVersion: model.ModelVersion, Limit: 1000, OrderBy: order, PointInTime: pit})
	require.NoError(t, err)
	return got
}

func iterateOrdered(t *testing.T, ctx context.Context, store spi.EntityStore, model spi.ModelRef, order []spi.OrderSpec, pit *time.Time) []*spi.Entity {
	t.Helper()
	it, err := store.Iterate(ctx, model, spi.Filter{}, spi.IterateOptions{OrderBy: order, PointInTime: pit})
	require.NoError(t, err)
	got, err := drainIterator(t, it)
	require.NoError(t, err)
	return got
}

// testOrderedDataDates sorts a field of dates by each date and time type, and
// by String, under which no value is a date: dates of the type chronologically
// at full precision, then every other value grouped by its JSON kind
// ([spi.LessByOrder]), then the absent.
func testOrderedDataDates(read orderedReader) func(*testing.T, Harness) {
	return func(t *testing.T, h Harness) {
		m := seedMixedStore(t, h)
		for _, pit := range []*time.Time{nil, &m.at} {
			all := m.entities(t, pit)
			for _, typ := range append([]spi.DataType{spi.String}, temporalTypes...) {
				for _, desc := range []bool{false, true} {
					order := []spi.OrderSpec{{Source: spi.SourceData, Path: "v", Kind: spi.OrderTemporal, Type: typ, Desc: desc}}
					got := read(t, m.ctx, m.store, m.model, order, pit)
					if problem := orderProblem(got, kernelOrder(h, all, order)); problem != "" {
						t.Errorf("by %s, descending %v, at an instant %v: %s", typ, desc, pit != nil, problem)
					}
				}
			}
		}
	}
}

// testOrderedMetadata sorts by each built-in field. Two stamps differ by as
// little as the store's stamps can, and an empty state and transaction id are
// absent values, last in both directions.
func testOrderedMetadata(read orderedReader) func(*testing.T, Harness) {
	return func(t *testing.T, h Harness) {
		c := newClockStore(t, h, clockStart)
		model := spi.ModelRef{EntityName: "m-order-meta", ModelVersion: "1"}
		EnsureLockedModel(t, c.h.Factory, c.ctx, model)
		save := func(ctx spiCtx, state, transition string) {
			es, err := c.h.Factory.EntityStore(ctx)
			require.NoError(t, err)
			_, err = es.Save(ctx, &spi.Entity{Data: []byte(`{}`),
				Meta: spi.EntityMeta{ID: newID(), ModelRef: model, State: state, TransitionForLatestSave: transition}})
			require.NoError(t, err)
			c.clock.Advance(clockFloorStep)
		}
		save(c.ctx, "b", "") // no transaction, so no transaction id
		for _, e := range [][2]string{{"", "t"}, {"a", ""}, {"B", "T"}, {"é", "a"}} {
			withTx(t, c.h, c.ctx, func(txCtx spiCtx) { save(txCtx, e[0], e[1]) })
		}

		store, err := c.h.Factory.EntityStore(c.ctx)
		require.NoError(t, err)
		all, err := store.GetPage(c.ctx, model, 1000, 0, nil)
		require.NoError(t, err)
		require.Len(t, all, 5)
		stamps, withoutTx := map[time.Time]bool{}, 0
		for _, e := range all {
			stamps[e.Meta.CreationDate.UTC()] = true
			if e.Meta.TransactionID == "" {
				withoutTx++
			}
		}
		require.Len(t, stamps, 5, "five commits have five stamps")
		require.Equal(t, 1, withoutTx, "a save outside a transaction has no transaction id")

		for _, field := range spi.MetaFieldNames() {
			mf, ok := spi.ResolveMetaField(field)
			require.True(t, ok)
			for _, desc := range []bool{false, true} {
				order := []spi.OrderSpec{{Source: spi.SourceMeta, Path: field, Kind: mf.Kind, Type: mf.Type, Desc: desc}}
				got := read(t, c.ctx, store, model, order, nil)
				want := kernelOrder(h, all, order)
				if field == "id" && desc {
					slices.Reverse(want) // kernelOrder has the ids ascending
				}
				if problem := orderProblem(got, want); problem != "" {
					t.Errorf("by %s, descending %v: %s", field, desc, problem)
				}
			}
		}
	}
}

// testSearcherMetaDatePrecision compares two stamps, as close together as the
// store stamps them, with operands on and around them. An operand finer than
// the stamps equals neither, and each is on its own side of it: a comparison at
// the precision of the stamps finds one too many or one too few.
func testSearcherMetaDatePrecision(t *testing.T, h Harness) {
	c := newClockStore(t, h, clockStart)
	model := spi.ModelRef{EntityName: "m-date-precision", ModelVersion: "1"}
	EnsureLockedModel(t, c.h.Factory, c.ctx, model)
	for range 2 {
		withTx(t, c.h, c.ctx, func(txCtx spiCtx) {
			es, err := c.h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			_, err = es.Save(txCtx, newEntity(t, model.EntityName, newID(), map[string]any{}))
			require.NoError(t, err)
		})
		c.clock.Advance(clockFloorStep)
	}
	store, err := c.h.Factory.EntityStore(c.ctx)
	require.NoError(t, err)
	stored, err := store.GetPage(c.ctx, model, 10, 0, nil)
	require.NoError(t, err)
	require.Len(t, stored, 2)

	holds := map[spi.FilterOp]func(stamp, at time.Time) bool{
		spi.FilterEq:  time.Time.Equal,
		spi.FilterNe:  func(s, at time.Time) bool { return !s.Equal(at) },
		spi.FilterLt:  time.Time.Before,
		spi.FilterLte: func(s, at time.Time) bool { return !s.After(at) },
		spi.FilterGt:  time.Time.After,
		spi.FilterGte: func(s, at time.Time) bool { return !s.Before(at) },
	}
	for _, field := range []string{"creationDate", "lastUpdateTime"} {
		stamp := func(e *spi.Entity) time.Time {
			if field == "creationDate" {
				return e.Meta.CreationDate
			}
			return e.Meta.LastModifiedDate
		}
		first, second := stamp(stored[0]), stamp(stored[1])
		if second.Before(first) {
			first, second = second, first
		}
		require.True(t, first.Before(second), "two commits have two stamps")
		check := func(f spi.Filter, want func(time.Time) bool) {
			t.Helper()
			var ids []string
			for _, e := range stored {
				if want(stamp(e)) {
					ids = append(ids, e.Meta.ID)
				}
			}
			found, err := store.Search(c.ctx, f, spi.SearchOptions{ModelName: model.EntityName, ModelVersion: model.ModelVersion, Limit: 10})
			require.NoError(t, err, "%s", describeFilter(f))
			got := make([]string, len(found))
			for i, e := range found {
				got[i] = e.Meta.ID
			}
			require.ElementsMatch(t, ids, got, "%s over the stamps %s and %s", describeFilter(f), first, second)
		}
		operands := []time.Time{first.Add(-1), first, first.Add(1), first.Add(second.Sub(first) / 2), second.Add(-1), second, second.Add(1)}
		for _, at := range operands {
			for op, holds := range holds {
				check(metaLeaf(op, field, at.UTC().Format(time.RFC3339Nano)), func(s time.Time) bool { return holds(s, at) })
			}
			for _, hi := range operands {
				lo, hiText := at.UTC().Format(time.RFC3339Nano), hi.UTC().Format(time.RFC3339Nano)
				check(metaRangeLeaf(spi.FilterBetween, field, lo, hiText), func(s time.Time) bool { return s.After(at) && s.Before(hi) })
				check(metaRangeLeaf(spi.FilterBetweenInclusive, field, lo, hiText), func(s time.Time) bool { return !s.Before(at) && !s.After(hi) })
			}
		}
	}
}

// --- Grouping --------------------------------------------------------------

// sumOf is the sum of the samples at field, under the field's name.
func sumOf(field string) spi.AggregateExpr {
	return spi.AggregateExpr{Op: spi.AggSum, Field: field, Alias: field}
}

// groupTally is one group of the kernel's tally: its size, and the aggregates
// over it by alias.
type groupTally struct {
	count      int64
	aggregates map[string]*spi.AggregateAccumulator
}

// kernelTally groups entities in process, by [spi.GroupKeyValue], and
// aggregates the samples [spi.AggregateSample] reads.
func kernelTally(t *testing.T, entities []*spi.Entity, groupBy []spi.GroupExpr, aggs []spi.AggregateExpr) map[string]groupTally {
	t.Helper()
	tally := map[string]groupTally{}
	for _, e := range entities {
		key := make([]any, len(groupBy))
		for i, g := range groupBy {
			var err error
			key[i], err = spi.GroupKeyValue(g, e)
			require.NoError(t, err)
		}
		name := describeKey(key)
		group, ok := tally[name]
		if !ok {
			group.aggregates = map[string]*spi.AggregateAccumulator{}
			for _, a := range aggs {
				group.aggregates[a.Alias] = spi.NewAggregateAccumulator(a.Op)
			}
		}
		group.count++
		for _, a := range aggs {
			if x, ok := spi.AggregateSample(e.Data, a.Field); ok {
				group.aggregates[a.Alias].Observe(x)
			}
		}
		tally[name] = group
	}
	return tally
}

// compareTally holds buckets to the groups and the aggregates of want. problem
// is "" when they agree. notFinite counts the aggregates that are no finite
// number: the backend did not compute those, and the caller's tally does
// ([spi.GroupedAggregateBucket]).
func compareTally(buckets []spi.GroupedAggregateBucket, want map[string]groupTally) (problem string, notFinite int) {
	var problems []string
	seen := map[string]bool{}
	for _, b := range buckets {
		key := describeKey(bucketKey(b))
		group, ok := want[key]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("no group has the key %s", key))
			continue
		case seen[key]:
			problems = append(problems, fmt.Sprintf("two buckets have the key %s", key))
		case b.Count != group.count:
			problems = append(problems, fmt.Sprintf("the group %s counts %d, want %d", key, b.Count, group.count))
		}
		seen[key] = true
		for alias, aggregate := range group.aggregates {
			got, present := b.Aggregations[alias]
			if x, ok := got.(float64); ok && (math.IsInf(x, 0) || math.IsNaN(x)) {
				notFinite++
				continue
			}
			wanted, hasSample := aggregate.Result()
			if !present || !isAggregate(got, wanted, hasSample) {
				expected := "nil"
				if hasSample {
					expected = fmt.Sprintf("float64 %v", wanted)
				}
				problems = append(problems, fmt.Sprintf("the group %s has the aggregate %s = %T %v (present: %v), want %s", key, alias, got, got, present, expected))
			}
		}
	}
	for key := range want {
		if !seen[key] {
			problems = append(problems, fmt.Sprintf("the group %s is missing", key))
		}
	}
	slices.Sort(problems)
	return strings.Join(problems, "\n"), notFinite
}

// isAggregate reports whether got stands for the kernel's aggregate want, nil
// where the group has no sample. A backend adds the samples in an order of its
// own, so a sum may differ in the last digits.
func isAggregate(got any, want float64, hasSample bool) bool {
	if !hasSample {
		return got == nil
	}
	x, ok := got.(float64)
	return ok && math.Abs(x-want) <= 1e-12*math.Abs(want)
}

// testGroupedAggregatorMixedValues holds native groups over values of every
// kind to the kernel's tally: the dates of the field's types under one key per
// value, all other text as it is, and numbers by value. The sum at "n", which
// differs per entity, is wrong if one spelling of a group is left out of it;
// the sum at "v", the grouped value, has no sample in a group that holds no
// number. A backend may decline a request.
func testGroupedAggregatorMixedValues(t *testing.T, h Harness) {
	m := seedMixedStore(t, h)
	aggregator := m.store.(spi.GroupedAggregator)
	requests, declined, aggregates, notFinite := 0, 0, 0, 0
	for _, declared := range [][]spi.DataType{
		{spi.String},
		{spi.ZonedDateTime, spi.String, spi.Integer},
		append([]spi.DataType{spi.String}, temporalTypes...),
		temporalTypes,
	} {
		path := spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: "in.v", Declared: declared}
		for _, groupBy := range [][]spi.GroupExpr{{path}, {{Kind: spi.GroupExprState}, path}} {
			for _, pit := range []*time.Time{nil, &m.at} {
				for _, aggs := range [][]spi.AggregateExpr{nil, {sumOf("n"), sumOf("v")}} {
					got, err := aggregator.GroupedAggregate(m.ctx, m.model, groupBy, spi.Filter{},
						spi.GroupedAggregationsOptions{MaxBuckets: 1000, PointInTime: pit, Aggregations: aggs})
					requests++
					if errors.Is(err, spi.ErrAggregationNotPushdownable) {
						declined++
						continue
					}
					require.NoError(t, err)
					problem, skipped := compareTally(got, kernelTally(t, m.entities(t, pit), groupBy, aggs))
					aggregates += len(got) * len(aggs)
					notFinite += skipped
					if problem != "" {
						t.Errorf("declared %v, %d dimensions, at an instant %v, %d aggregates:\n%s", declared, len(groupBy), pit != nil, len(aggs), problem)
					}
				}
			}
		}
	}
	t.Logf("%d of %d requests declined, %d of %d sums not finite: the caller's tally answers them", declined, requests, notFinite, aggregates)
}

// testGroupedAggregatorBoundCountsGroups: MaxBuckets bounds the groups, not the
// spellings of their values. Four spellings of two instants are within a bound
// of two, and the request is answered or declined, never refused as too large.
func testGroupedAggregatorBoundCountsGroups(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	model := spi.ModelRef{EntityName: "m-ga-bound", ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctx, model)
	withTx(t, h, ctx, func(txCtx spiCtx) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for _, doc := range docsOfK(`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`, `"2024-01-01T00:00Z"`, `"2025-01-01T00:00:00Z"`) {
			_, err := es.Save(txCtx, &spi.Entity{Meta: spi.EntityMeta{ID: newID(), ModelRef: model, State: doc.state}, Data: []byte(doc.data)})
			require.NoError(t, err)
		}
	})
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	group := func(bound int) ([]spi.GroupedAggregateBucket, error) {
		return es.(spi.GroupedAggregator).GroupedAggregate(ctx, model, []spi.GroupExpr{groupedByK(spi.ZonedDateTime)}, spi.Filter{},
			spi.GroupedAggregationsOptions{MaxBuckets: bound})
	}
	for _, bound := range []int{2, 4} {
		got, err := group(bound)
		if errors.Is(err, spi.ErrAggregationNotPushdownable) {
			continue
		}
		require.NoError(t, err, "two groups within a bound of %d", bound)
		require.Len(t, got, 2, "two groups within a bound of %d", bound)
	}
	got, err := group(1)
	if !errors.Is(err, spi.ErrAggregationNotPushdownable) {
		require.ErrorIs(t, err, spi.ErrGroupCardinalityExceeded, "two groups over a bound of 1, got %s", describeGroups(got))
	}
}
