package spitest

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// runGroupedAggregatorSuite exercises the optional spi.GroupedAggregator
// contract. Gated on a type assertion (not a Skip key) because the interface
// is optional and a never-matching Skip key fails the run.
func runGroupedAggregatorSuite(t *testing.T, h Harness, tracker *skipTracker) {
	ctx := tenantContext(h.NewTenant())
	store, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	if _, ok := store.(spi.GroupedAggregator); !ok {
		t.Skip("EntityStore does not implement spi.GroupedAggregator (optional interface)")
	}
	runSubtest(t, h, tracker, "InTxRecordsNothing", testGroupedAggregatorInTxRecordsNothing)
	runSubtest(t, h, tracker, "TenantIsolation", testGroupedAggregatorTenantIsolation)
	runSubtest(t, h, tracker, "TypedKeys", testGroupedAggregatorTypedKeys(tracker))
	runSubtest(t, h, tracker, "MixedValues", testGroupedAggregatorMixedValues)
	runSubtest(t, h, tracker, "BoundCountsGroups", testGroupedAggregatorBoundCountsGroups)
}

// groupedKeyDoc is one stored document of a groupedKeyCase.
type groupedKeyDoc struct {
	state, data string
}

// groupedKeyWant is one group: how many documents it counts, and its key,
// typed as [spi.GroupKeyValue] types it.
type groupedKeyWant struct {
	count int64
	key   []any
}

// groupedKeyCase is one grouped request and its groups.
type groupedKeyCase struct {
	name    string
	groupBy []spi.GroupExpr
	docs    []groupedKeyDoc
	want    []groupedKeyWant
	// stale: a document holds a date whose type groupBy does not declare, so
	// the request has no answer under this schema.
	stale bool
}

// groupedByK is the dimension at path "k" with the given declared types.
func groupedByK(declared ...spi.DataType) spi.GroupExpr {
	return spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: "k", Declared: declared}
}

// docsOfK returns one document for each JSON value, at path "k".
func docsOfK(values ...string) []groupedKeyDoc {
	docs := make([]groupedKeyDoc, len(values))
	for i, v := range values {
		docs[i] = groupedKeyDoc{state: "open", data: `{"k":` + v + `}`}
	}
	return docs
}

// groupedKeyCases are the requests testGroupedAggregatorTypedKeys makes.
var groupedKeyCases = []groupedKeyCase{
	{
		// The same digits as a number and as text, and two 30-digit numbers
		// that one float64 stands for.
		name:    "MixedKinds",
		groupBy: []spi.GroupExpr{groupedByK(spi.BigInteger, spi.Boolean, spi.String)},
		docs: append(docsOfK(`5`, `5.0`, `5e0`, `"5"`, `"5.0"`, `true`, `"true"`, `false`, `null`, `{"a":1}`, `[5]`,
			`123456789012345678901234567890`, `123456789012345678901234567891`, `123456789012345678901234567890`),
			groupedKeyDoc{state: "open", data: `{"other":5}`}),
		want: []groupedKeyWant{
			{3, []any{json.Number("5")}},
			{1, []any{"5"}},
			{1, []any{"5.0"}},
			{1, []any{true}},
			{1, []any{"true"}},
			{1, []any{false}},
			{4, []any{nil}},
			{2, []any{json.Number("123456789012345678901234567890")}},
			{1, []any{json.Number("123456789012345678901234567891")}},
		},
	},
	{
		name:    "NumbersByValue",
		groupBy: []spi.GroupExpr{groupedByK(spi.UnboundDecimal)},
		docs: docsOfK(`0`, `-0`, `0.0`, `0.1`, `0.10`, `1e-1`, `0.1000000000000000055511151231257827`,
			`100`, `1e2`, `-12.50`, `1e30`, `1000000000000000000000000000000`),
		want: []groupedKeyWant{
			{3, []any{json.Number("0")}},
			{3, []any{json.Number("0.1")}},
			{1, []any{json.Number("0.1000000000000000055511151231257827")}},
			{2, []any{json.Number("100")}},
			{1, []any{json.Number("-12.5")}},
			{2, []any{json.Number("1e30")}},
		},
	},
	{
		name:    "Text",
		groupBy: []spi.GroupExpr{groupedByK(spi.String)},
		docs: docsOfK(`"a"`, `"a"`, `"A"`, `"a "`, `""`, `"null"`, `"\u00e9"`, `"e\u0301"`,
			`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`),
		want: []groupedKeyWant{
			{2, []any{"a"}},
			{1, []any{"A"}},
			{1, []any{"a "}},
			{1, []any{""}},
			{1, []any{"null"}},
			{1, []any{"\u00e9"}},
			{1, []any{"e\u0301"}},
			{1, []any{"2024-01-01T00:00:00Z"}},
			{1, []any{"2024-01-01T01:00:00+01:00"}},
		},
	},
	{
		name:    "Instants",
		groupBy: []spi.GroupExpr{groupedByK(spi.ZonedDateTime)},
		docs: docsOfK(`"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`, `"2024-01-01T00:00Z"`,
			`"2024-01-01T00:00:00.5Z"`, `"2024-01-01T00:00:00.0000001Z"`, `"2024-01-01T00:00:00.0000002Z"`),
		want: []groupedKeyWant{
			{3, []any{"2024-01-01T00:00:00Z"}},
			{1, []any{"2024-01-01T00:00:00.5Z"}},
			{1, []any{"2024-01-01T00:00:00.0000001Z"}},
			{1, []any{"2024-01-01T00:00:00.0000002Z"}},
		},
	},
	{
		name:    "DatesAndText",
		groupBy: []spi.GroupExpr{groupedByK(spi.LocalDateTime, spi.String)},
		docs: docsOfK(`"2024-01-01T10:00"`, `"2024-01-01T10:00:00"`, `"2024-01-01T10:00:00.000"`,
			`"2024-01-01T10:00:00Z"`, `"2024-01-01"`, `"hello"`),
		want: []groupedKeyWant{
			{3, []any{"2024-01-01T10:00:00"}},
			{1, []any{"2024-01-01T10:00:00Z"}},
			{1, []any{"2024-01-01"}},
			{1, []any{"hello"}},
		},
	},
	{
		name:    "StateAndPath",
		groupBy: []spi.GroupExpr{{Kind: spi.GroupExprState}, groupedByK(spi.Integer, spi.String)},
		docs: []groupedKeyDoc{
			{"open", `{"k":5}`}, {"open", `{"k":5.0}`}, {"open", `{"k":"5"}`},
			{"5", `{"k":5}`}, {"", `{"k":5}`}, {"", `{}`},
		},
		want: []groupedKeyWant{
			{2, []any{"open", json.Number("5")}},
			{1, []any{"open", "5"}},
			{1, []any{"5", json.Number("5")}},
			{1, []any{nil, json.Number("5")}},
			{1, []any{nil, nil}},
		},
	},
	{
		name:    "StaleSchema",
		groupBy: []spi.GroupExpr{groupedByK(spi.Integer)},
		docs:    docsOfK(`5`, `"2024-01-01"`),
		stale:   true,
	},
}

// compare judges a backend's answer to c. declined is true when the backend
// leaves the request to the caller's tally. problem is "" when the answer is
// right: c's groups in any order, each key of the same Go type and value with
// each entry at the path of its dimension, a declined request, or
// [spi.ErrStaleSchema] where c is stale.
func (c groupedKeyCase) compare(got []spi.GroupedAggregateBucket, err error) (declined bool, problem string) {
	if errors.Is(err, spi.ErrAggregationNotPushdownable) {
		if len(got) > 0 {
			return true, fmt.Sprintf("the request is declined, yet it has %d buckets", len(got))
		}
		return true, ""
	}
	if c.stale {
		if !errors.Is(err, spi.ErrStaleSchema) {
			return false, fmt.Sprintf("a stored date has no declared type: want ErrStaleSchema or a declined request, got error %v and the groups %s",
				err, describeGroups(got))
		}
		return false, ""
	}
	if err != nil {
		return false, fmt.Sprintf("the request fails: %v", err)
	}
	// describeKey names the Go type of every key, so a string is not taken for
	// the number it spells.
	want := make(map[string]int64, len(c.want))
	for _, w := range c.want {
		want[describeKey(w.key)] = w.count
	}
	var problems []string
	seen := make(map[string]bool, len(got))
	for _, b := range got {
		key := describeKey(bucketKey(b))
		// A key of another length is no group of c, which is reported below.
		for i, e := range b.GroupKey[:min(len(b.GroupKey), len(c.groupBy))] {
			if path := groupKeyPath(c.groupBy[i]); e.Path != path {
				problems = append(problems, fmt.Sprintf("entry %d of the key %s has the path %q, want %q", i, key, e.Path, path))
			}
		}
		count, ok := want[key]
		switch {
		case !ok:
			problems = append(problems, fmt.Sprintf("no group has the key %s", key))
		case seen[key]:
			problems = append(problems, fmt.Sprintf("two buckets have the key %s", key))
		case b.Count != count:
			problems = append(problems, fmt.Sprintf("the group %s counts %d, want %d", key, b.Count, count))
		}
		seen[key] = true
	}
	for _, w := range c.want {
		if key := describeKey(w.key); !seen[key] {
			problems = append(problems, fmt.Sprintf("the group %s is missing", key))
		}
	}
	if len(problems) == 0 {
		return false, ""
	}
	return false, strings.Join(problems, "\n") + "\ngot: " + describeGroups(got)
}

// groupKeyPath is the [spi.GroupKeyEntry.Path] of the dimension g.
func groupKeyPath(g spi.GroupExpr) string {
	if g.Kind == spi.GroupExprState {
		return "state"
	}
	return g.Path
}

// bucketKey returns the key values of b.
func bucketKey(b spi.GroupedAggregateBucket) []any {
	key := make([]any, len(b.GroupKey))
	for i, e := range b.GroupKey {
		key[i] = e.Value
	}
	return key
}

// describeKey writes a key with the Go type of each value: [json.Number 5] and
// [string "5"] differ.
func describeKey(key []any) string {
	parts := make([]string, len(key))
	for i, v := range key {
		switch x := v.(type) {
		case nil:
			parts[i] = "nil"
		case string:
			parts[i] = fmt.Sprintf("string %+q", x)
		default:
			parts[i] = fmt.Sprintf("%T %v", v, v)
		}
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func describeGroups(buckets []spi.GroupedAggregateBucket) string {
	parts := make([]string, len(buckets))
	for i, b := range buckets {
		parts[i] = fmt.Sprintf("%s: %d", describeKey(bucketKey(b)), b.Count)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// testGroupedAggregatorTypedKeys holds a native grouping to the groups and the
// typed keys of [spi.GroupKeyValue]. Every case is a subtest of its own under
// "GroupedAggregator/TypedKeys". A backend may decline any of them; the subtest
// then passes and logs it.
func testGroupedAggregatorTypedKeys(tracker *skipTracker) func(*testing.T, Harness) {
	return func(t *testing.T, h Harness) {
		for _, c := range groupedKeyCases {
			runSubtest(t, h, tracker, c.name, func(t *testing.T, h Harness) {
				ctx := tenantContext(h.NewTenant())
				mref := spi.ModelRef{EntityName: "m-ga-keys", ModelVersion: "1"}
				EnsureLockedModel(t, h.Factory, ctx, mref)
				withTx(t, h, ctx, func(txCtx spiCtx) {
					es, err := h.Factory.EntityStore(txCtx)
					require.NoError(t, err)
					for _, doc := range c.docs {
						_, err := es.Save(txCtx, &spi.Entity{
							Meta: spi.EntityMeta{ID: newID(), ModelRef: mref, State: doc.state},
							Data: []byte(doc.data),
						})
						require.NoError(t, err, "save %s", doc.data)
					}
				})
				es, err := h.Factory.EntityStore(ctx)
				require.NoError(t, err)
				aggregator, ok := es.(spi.GroupedAggregator)
				require.True(t, ok, "EntityStore must implement spi.GroupedAggregator for every tenant when it implements it for one")
				got, err := aggregator.GroupedAggregate(ctx, mref, c.groupBy, spi.Filter{},
					spi.GroupedAggregationsOptions{MaxBuckets: 100})
				declined, problem := c.compare(got, err)
				if problem != "" {
					t.Fatal(problem)
				}
				if declined {
					t.Log("declined: the caller's tally answers this request")
				}
			})
		}
	}
}

// testGroupedAggregatorTenantIsolation: tenant B's grouped aggregation over
// tenant A's model must aggregate none of tenant A's entities.
//
// A grouped aggregation is a pushdown that answers with counts rather than
// rows, so a GROUP BY whose WHERE clause omits the tenant column leaks A's
// population to B without any entity crossing the boundary — the one
// tenant-scoping bug the row-returning cases cannot see. Tenant A's own
// aggregation is asserted first as the positive control: without it, B's
// empty result would be equally consistent with a seed that never landed.
func testGroupedAggregatorTenantIsolation(t *testing.T, h Harness) {
	tA, tB := h.NewTenant(), h.NewTenant()
	ctxA, ctxB := tenantContext(tA), tenantContext(tB)
	mref := spi.ModelRef{EntityName: "m-ga-ti", ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctxA, mref)

	withTx(t, h, ctxA, func(txCtx spiCtx) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for _, state := range []string{"open", "open", "closed"} {
			e := newEntity(t, mref.EntityName, newID(), map[string]any{})
			e.Meta.State = state
			_, err := es.Save(txCtx, e)
			require.NoError(t, err)
		}
	})

	aggregate := func(ctx spiCtx) []spi.GroupedAggregateBucket {
		t.Helper()
		es, err := h.Factory.EntityStore(ctx)
		require.NoError(t, err)
		agg, ok := es.(spi.GroupedAggregator)
		require.True(t, ok, "EntityStore must implement spi.GroupedAggregator for every tenant when it implements it for one")
		got, err := agg.GroupedAggregate(ctx, mref,
			[]spi.GroupExpr{{Kind: spi.GroupExprState}}, spi.Filter{},
			spi.GroupedAggregationsOptions{MaxBuckets: 10})
		require.NoError(t, err)
		return got
	}

	ownerTotal := int64(0)
	for _, b := range aggregate(ctxA) {
		ownerTotal += b.Count
	}
	require.Equal(t, int64(3), ownerTotal,
		"control: the owning tenant must aggregate its own 3 entities, so tenant B's zero below is evidence of tenant scoping")

	leaked := int64(0)
	for _, b := range aggregate(ctxB) {
		leaked += b.Count
	}
	require.Equal(t, int64(0), leaked,
		"cross-tenant GroupedAggregate must aggregate none of tenant A's entities")
}

// testGroupedAggregatorInTxRecordsNothing has two arms:
//
//   - The main arm: in-transaction grouped aggregation records nothing into
//     the read-set — a concurrent commit to an aggregated entity must not
//     abort the aggregating transaction. (The engine requests no tracking for
//     stats; a backend that recorded the whole model would abort every
//     in-transaction stats caller on any concurrent write.)
//   - A positive control, run after the main arm on a fresh transaction C:
//     a GetPage read of the same entity (which the SPI documents as recording
//     unconditionally in-transaction — see GetPage/InTxRecordsReadSet in
//     entity.go) followed by the same concurrent-overwrite-and-commit must
//     abort C. Without this control, a backend whose commit-time conflict
//     check short-circuits whenever the committing transaction made no
//     writes would pass the main arm for the wrong reason — not because it
//     recorded no read-set, but because it never checks read-sets on a
//     read-only commit at all.
func testGroupedAggregatorInTxRecordsNothing(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	mref := spi.ModelRef{EntityName: "m-ga-tx", ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctx, mref)
	id := newID()
	withTx(t, h, ctx, func(txCtx spiCtx) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		e := newEntity(t, mref.EntityName, id, map[string]any{})
		e.Meta.State = "open"
		_, err = es.Save(txCtx, e)
		require.NoError(t, err)
	})

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, ctx)
	esA, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	aggregator, ok := esA.(spi.GroupedAggregator)
	require.True(t, ok, "tx-scoped EntityStore must implement spi.GroupedAggregator when the plain store does")
	_, err = aggregator.GroupedAggregate(txCtx, mref,
		[]spi.GroupExpr{{Kind: spi.GroupExprState}}, spi.Filter{},
		spi.GroupedAggregationsOptions{MaxBuckets: 10})
	require.NoError(t, err)

	// A concurrent transaction overwrites the aggregated entity and commits.
	tm2, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID2, txCtx2, err := tm2.Begin(ctx)
	require.NoError(t, err)
	esB, err := h.Factory.EntityStore(txCtx2)
	require.NoError(t, err)
	_, err = esB.Save(txCtx2, newEntity(t, mref.EntityName, id, map[string]any{"v": "conflict"}))
	require.NoError(t, err)
	require.NoError(t, tm2.Commit(txCtx2, txID2))

	require.NoError(t, tm.Commit(txCtx, txID),
		"grouped aggregation must record nothing, so the concurrent commit must not abort this transaction")

	// Positive control: a recorded read of the same entity, in an otherwise
	// identical shape, must abort on the same concurrent-write pattern. This
	// proves the backend's commit-time conflict check actually validates
	// read-only transactions, so the NoError above is evidence that grouped
	// aggregation records nothing rather than evidence that the check never
	// runs.
	txIDC, txCtxC := beginGuarded(t, tm, ctx)
	esC, err := h.Factory.EntityStore(txCtxC)
	require.NoError(t, err)
	_, err = esC.GetPage(txCtxC, mref, 10, 0, nil) // asAt == nil: unconditional read-set recording
	require.NoError(t, err)

	tm3, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID3, txCtx3, err := tm3.Begin(ctx)
	require.NoError(t, err)
	esD, err := h.Factory.EntityStore(txCtx3)
	require.NoError(t, err)
	_, err = esD.Save(txCtx3, newEntity(t, mref.EntityName, id, map[string]any{"v": "conflict-2"}))
	require.NoError(t, err)
	require.NoError(t, tm3.Commit(txCtx3, txID3))

	err = tm.Commit(txCtxC, txIDC)
	require.Error(t, err,
		"control: a recorded read of the same entity must abort — proves the backend validates read-only commits, so the grouped-aggregation arm above passed for the right reason")
	require.ErrorIs(t, err, spi.ErrConflict)
}
