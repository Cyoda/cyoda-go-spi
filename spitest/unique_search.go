package spitest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// unique_search.go holds Search to the kernel on models with unique keys,
// where a store may find the rows of a search through a key's claims
// (spi.PlanKeyLookup). Every case passes the model's keys in
// SearchOptions.UniqueKeys and asserts that Search returns exactly the
// entities the kernel matches over the stored set, and that these are the
// entities the case names, so a case cannot pass on an empty answer.
//
// The cases inside a transaction state what any search there returns, whether
// or not the store uses the claims: the transaction's own holder of a value is
// found, an entity it moved off the value or deleted is not, and when another
// write moves a value after the transaction's snapshot, the snapshot's holder
// is found and not the new one.

const uniqueSearchModel = "m-unique-search"

func runUniqueSearchSuite(t *testing.T, h Harness, tracker *skipTracker) {
	runSubtest(t, h, tracker, "Holder", testUniqueSearchHolder)
	runSubtest(t, h, tracker, "HolderDeleted", testUniqueSearchHolderDeleted)
	runSubtest(t, h, tracker, "ValueMoved", testUniqueSearchValueMoved)
	runSubtest(t, h, tracker, "NumberSpellings", testUniqueSearchNumberSpellings)
	runSubtest(t, h, tracker, "NumberAndText", testUniqueSearchNumberAndText)
	runSubtest(t, h, tracker, "ZonedSpelling", testUniqueSearchZonedSpelling)
	runSubtest(t, h, tracker, "LocalTimeSpelling", testUniqueSearchLocalTimeSpelling)
	runSubtest(t, h, tracker, "DateAndText", testUniqueSearchDateAndText)
	runSubtest(t, h, tracker, "WideExponent", testUniqueSearchWideExponent)
	runSubtest(t, h, tracker, "OperandsBeyondClaims", testUniqueSearchOperandsBeyondClaims)
	runSubtest(t, h, tracker, "NulOperand", testUniqueSearchNulOperand)
	runSubtest(t, h, tracker, "Composite", testUniqueSearchComposite)
	runSubtest(t, h, tracker, "LimitWithOrder", testUniqueSearchLimitWithOrder)
	runSubtest(t, h, tracker, "OtherTenant", testUniqueSearchOtherTenant)
	runSubtest(t, h, tracker, "InTx/OwnHolder", testUniqueSearchInTxOwnHolder)
	runSubtest(t, h, tracker, "InTx/MovedOff", testUniqueSearchInTxMovedOff)
	runSubtest(t, h, tracker, "InTx/Deleted", testUniqueSearchInTxDeleted)
	runSubtest(t, h, tracker, "InTx/MovedAfterSnapshot", testUniqueSearchInTxMovedAfterSnapshot)
}

// keySearch is a fresh tenant with uniqueSearchModel, LOCKED, keyed by keys.
type keySearch struct {
	h    Harness
	ctx  spiCtx
	keys []spi.UniqueKey
}

func newKeySearch(t *testing.T, h Harness, keys ...spi.UniqueKey) *keySearch {
	t.Helper()
	k := &keySearch{h: h, ctx: tenantContext(h.NewTenant()), keys: keys}
	EnsureLockedModel(t, h.Factory, k.ctx, uniqueRef(uniqueSearchModel), keys...)
	return k
}

// oneFieldKey is a key over the one field path, recording dates for it.
func oneFieldKey(path string, dates ...spi.DataType) spi.UniqueKey {
	return spi.UniqueKey{ID: "k", Fields: []string{"$." + path}, DateTypes: []spi.DateTypeSet{spi.NewDateTypeSet(dates...)}}
}

func dataEq(path string, value any, declared ...spi.DataType) spi.Filter {
	return spi.Filter{Op: spi.FilterEq, Source: spi.SourceData, Path: path, Value: value, Declared: declared}
}

func (k *keySearch) store(t *testing.T, ctx spiCtx) spi.EntityStore {
	t.Helper()
	es, err := k.h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	return es
}

// save writes the entity id outside a transaction, a new one when id is "",
// and returns its id.
func (k *keySearch) save(t *testing.T, id string, payload map[string]any) string {
	t.Helper()
	if id == "" {
		id = newID()
	}
	_, err := k.store(t, k.ctx).Save(k.ctx, newEntity(t, uniqueSearchModel, id, payload))
	require.NoError(t, err)
	k.h.AdvanceClock(time.Millisecond)
	return id
}

func (k *keySearch) delete(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, k.store(t, k.ctx).Delete(k.ctx, id))
	k.h.AdvanceClock(time.Millisecond)
}

// requireSearch asserts that the kernel matches exactly want over the
// entities ctx sees, and that Search, given the model's keys, returns them.
func (k *keySearch) requireSearch(t *testing.T, ctx spiCtx, filter spi.Filter, want ...string) {
	t.Helper()
	k.requireSearchWith(t, ctx, filter, spi.SearchOptions{Limit: 100}, want...)
}

func (k *keySearch) requireSearchWith(t *testing.T, ctx spiCtx, filter spi.Filter, opts spi.SearchOptions, want ...string) {
	t.Helper()
	es := k.store(t, ctx)
	all, err := es.GetPage(ctx, uniqueRef(uniqueSearchModel), 1000, 0, nil)
	require.NoError(t, err)
	prepared, err := spi.Prepare(filter)
	require.NoError(t, err, describeFilter(filter))
	var kernel []string
	for _, e := range all {
		if prepared.Match(e.Data, e.Meta) {
			kernel = append(kernel, e.Meta.ID)
		}
	}
	require.ElementsMatch(t, want, kernel, "the case's entities are the kernel's answer to %s", describeFilter(filter))

	opts.ModelName, opts.ModelVersion = uniqueSearchModel, "1"
	opts.UniqueKeys = k.keys
	got, err := es.Search(ctx, filter, opts)
	require.NoError(t, err, describeFilter(filter))
	ids := make([]string, len(got))
	for i, e := range got {
		ids[i] = e.Meta.ID
	}
	require.ElementsMatch(t, want, ids, "Search returns the kernel's answer to %s", describeFilter(filter))
}

// The holder of a value is found, and only it.
func testUniqueSearchHolder(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	a := k.save(t, "", codeOf("A"))
	k.save(t, "", codeOf("B"))
	k.requireSearch(t, k.ctx, dataEq("code", "A", spi.String), a)
}

// A value held in one tenant is not found by another, which may hold the
// same value itself: each finds only its own entity.
func testUniqueSearchOtherTenant(t *testing.T, h Harness) {
	a := newKeySearch(t, h, oneFieldKey("code"))
	b := newKeySearch(t, h, oneFieldKey("code"))
	inA := a.save(t, "", codeOf("V"))
	b.requireSearch(t, b.ctx, dataEq("code", "V", spi.String))
	inB := b.save(t, "", codeOf("V"))
	require.NotEqual(t, inA, inB)
	b.requireSearch(t, b.ctx, dataEq("code", "V", spi.String), inB)
	a.requireSearch(t, a.ctx, dataEq("code", "V", spi.String), inA)
}

// After the holder is deleted nothing holds the value, and nothing is found.
func testUniqueSearchHolderDeleted(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	a := k.save(t, "", codeOf("A"))
	k.save(t, "", codeOf("B"))
	k.delete(t, a)
	k.requireSearch(t, k.ctx, dataEq("code", "A", spi.String))
}

// After a value moves to another entity, the new holder alone is found.
func testUniqueSearchValueMoved(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	a := k.save(t, "", codeOf("A"))
	b := k.save(t, "", codeOf("B"))
	k.save(t, a, codeOf("C"))
	k.save(t, b, codeOf("A"))
	k.requireSearch(t, k.ctx, dataEq("code", "A", spi.String), b)
	k.requireSearch(t, k.ctx, dataEq("code", "B", spi.String))
	k.requireSearch(t, k.ctx, dataEq("code", "C", spi.String), a)
}

// Every spelling of a held number finds its holder.
func testUniqueSearchNumberSpellings(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("n"))
	a := k.save(t, "", map[string]any{"n": json.Number("42")})
	k.save(t, "", map[string]any{"n": json.Number("43")})
	for _, spelling := range []string{"42", "42.0", "4.2e1"} {
		k.requireSearch(t, k.ctx, dataEq("n", json.Number(spelling), spi.Integer), a)
	}
}

// On a field of numbers and text, the number 42 and the text "42" are two
// values: each finds its own holder.
func testUniqueSearchNumberAndText(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("v"))
	number := k.save(t, "", map[string]any{"v": json.Number("42")})
	text := k.save(t, "", map[string]any{"v": "42"})
	k.requireSearch(t, k.ctx, dataEq("v", json.Number("42"), spi.Integer, spi.String), number)
	k.requireSearch(t, k.ctx, dataEq("v", "42", spi.Integer, spi.String), text)
}

// Another spelling of a held instant finds its holder.
func testUniqueSearchZonedSpelling(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("d", spi.ZonedDateTime))
	a := k.save(t, "", map[string]any{"d": "2024-01-01T00:00:00Z"})
	k.save(t, "", map[string]any{"d": "2024-01-02T00:00:00Z"})
	k.requireSearch(t, k.ctx, dataEq("d", "2024-01-01T01:00:00+01:00", spi.ZonedDateTime), a)
}

// Another spelling of a held time finds its holder.
func testUniqueSearchLocalTimeSpelling(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("d", spi.LocalTime))
	a := k.save(t, "", map[string]any{"d": "10:00"})
	k.save(t, "", map[string]any{"d": "11:00"})
	k.requireSearch(t, k.ctx, dataEq("d", "10:00:00", spi.LocalTime), a)
}

// On a field of dates and text, a date is found as a date and a text as text.
func testUniqueSearchDateAndText(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("d", spi.LocalDate))
	date := k.save(t, "", map[string]any{"d": "2024-06-01"})
	text := k.save(t, "", map[string]any{"d": "hello"})
	k.requireSearch(t, k.ctx, dataEq("d", "2024-06-01", spi.LocalDate, spi.String), date)
	k.requireSearch(t, k.ctx, dataEq("d", "hello", spi.LocalDate, spi.String), text)
}

// A held 10e6144 is found by 1e6145, the same value, whose exponent as
// written is beyond what a claim accepts.
func testUniqueSearchWideExponent(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("n"))
	a := k.save(t, "", map[string]any{"n": json.Number("10e6144")})
	k.save(t, "", map[string]any{"n": json.Number("1e6144")})
	k.requireSearch(t, k.ctx, dataEq("n", json.Number("1e6145"), spi.UnboundInteger), a)
}

// A number no claim can hold, of 65 digits or with an exponent far beyond
// every claim, is no error: the search answers as the kernel does.
func testUniqueSearchOperandsBeyondClaims(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("n"))
	k.save(t, "", map[string]any{"n": json.Number("1")})
	k.requireSearch(t, k.ctx, dataEq("n", json.Number("1"+strings.Repeat("0", 63)+"1"), spi.UnboundInteger))
	k.requireSearch(t, k.ctx, dataEq("n", json.Number("1e2000000000"), spi.UnboundInteger))
}

// An operand holding U+0000 is no error.
func testUniqueSearchNulOperand(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	k.save(t, "", codeOf("ab"))
	k.requireSearch(t, k.ctx, dataEq("code", "a\x00b", spi.String))
}

// A composite key covered whole finds its holder; covered in part, the
// search answers as the kernel does.
func testUniqueSearchComposite(t *testing.T, h Harness) {
	k := newKeySearch(t, h, spi.UniqueKey{ID: "ab", Fields: []string{"$.a", "$.b"}, DateTypes: []spi.DateTypeSet{{}, {}}})
	e1 := k.save(t, "", map[string]any{"a": "1", "b": "x"})
	e2 := k.save(t, "", map[string]any{"a": "1", "b": "y"})
	k.save(t, "", map[string]any{"a": "2", "b": "x"})
	both := spi.Filter{Op: spi.FilterAnd, Children: []spi.Filter{
		dataEq("a", "1", spi.String), dataEq("b", "x", spi.String),
	}}
	k.requireSearch(t, k.ctx, both, e1)
	part := spi.Filter{Op: spi.FilterAnd, Children: []spi.Filter{dataEq("a", "1", spi.String)}}
	k.requireSearch(t, k.ctx, part, e1, e2)
}

// A key search with Limit 1 and an order returns its one holder.
func testUniqueSearchLimitWithOrder(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	a := k.save(t, "", codeOf("A"))
	k.save(t, "", codeOf("B"))
	k.requireSearchWith(t, k.ctx, dataEq("code", "A", spi.String), spi.SearchOptions{
		Limit:   1,
		OrderBy: []spi.OrderSpec{{Path: "code", Source: spi.SourceData, Kind: spi.OrderText}},
	}, a)
}

// inTx runs fn in a transaction that is rolled back afterwards.
func (k *keySearch) inTx(t *testing.T, fn func(txCtx spiCtx, es spi.EntityStore)) {
	t.Helper()
	tm, err := k.h.Factory.TransactionManager(k.ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, k.ctx)
	fn(txCtx, k.store(t, txCtx))
	require.NoError(t, tm.Rollback(txCtx, txID))
}

// Inside a transaction, the transaction's own uncommitted holder of a value
// is found.
func testUniqueSearchInTxOwnHolder(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	k.save(t, "", codeOf("A"))
	k.inTx(t, func(txCtx spiCtx, es spi.EntityStore) {
		b := newID()
		_, err := es.Save(txCtx, newEntity(t, uniqueSearchModel, b, codeOf("T")))
		require.NoError(t, err)
		k.requireSearch(t, txCtx, dataEq("code", "T", spi.String), b)
	})
}

// Inside a transaction, an entity it moved off a value is not found by that
// value, and is found by the new one.
func testUniqueSearchInTxMovedOff(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	a := k.save(t, "", codeOf("M"))
	k.inTx(t, func(txCtx spiCtx, es spi.EntityStore) {
		_, err := es.Save(txCtx, newEntity(t, uniqueSearchModel, a, codeOf("N")))
		require.NoError(t, err)
		k.requireSearch(t, txCtx, dataEq("code", "M", spi.String))
		k.requireSearch(t, txCtx, dataEq("code", "N", spi.String), a)
	})
}

// Inside a transaction, an entity it deleted is not found.
func testUniqueSearchInTxDeleted(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	a := k.save(t, "", codeOf("D"))
	k.inTx(t, func(txCtx spiCtx, es spi.EntityStore) {
		require.NoError(t, es.Delete(txCtx, a))
		k.requireSearch(t, txCtx, dataEq("code", "D", spi.String))
	})
}

// Inside a transaction whose snapshot shows A holding a value, a commit that
// moves the value from A to B after the snapshot is not seen: the search finds
// A, the snapshot's holder, and not B. The transaction's snapshot is its view
// as of Begin; a store may take it lazily, so the transaction reads first.
func testUniqueSearchInTxMovedAfterSnapshot(t *testing.T, h Harness) {
	k := newKeySearch(t, h, oneFieldKey("code"))
	a := k.save(t, "", codeOf("X"))
	b := k.save(t, "", codeOf("Z"))
	k.inTx(t, func(txCtx spiCtx, es spi.EntityStore) {
		_, err := es.Get(txCtx, a) // pins the snapshot: A holds X
		require.NoError(t, err)

		withTx(t, h, k.ctx, func(otherCtx spiCtx) {
			other, err := h.Factory.EntityStore(otherCtx)
			require.NoError(t, err)
			_, err = other.Save(otherCtx, newEntity(t, uniqueSearchModel, a, codeOf("Y")))
			require.NoError(t, err)
			_, err = other.Save(otherCtx, newEntity(t, uniqueSearchModel, b, codeOf("X")))
			require.NoError(t, err)
		})
		h.AdvanceClock(time.Millisecond)
		k.requireSearch(t, k.ctx, dataEq("code", "X", spi.String), b)

		k.requireSearch(t, txCtx, dataEq("code", "X", spi.String), a)
		k.requireSearch(t, txCtx, dataEq("code", "Z", spi.String), b)
	})
}
