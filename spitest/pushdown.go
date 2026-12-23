package spitest

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// pushdown.go compares three answers to one filter on a real store: the rows
// the pushed predicate selects, the rows Search returns, and the rows the
// kernel ([spi.PreparedFilter.Match]) matches in this process. A pushed
// predicate that loses a row hides it from the re-check, so no later step can
// bring it back, and the pushed answer is therefore compared on its own.

// PushdownHarness is what [PushdownSoundness] and [FuzzPushdown] need from a
// storage plugin.
type PushdownHarness struct {
	// Factory is the store under test. Its clock has to move between two
	// commits by itself: a point in time between them is part of the suite.
	Factory spi.StoreFactory
	Ctx     context.Context // carries the tenant
	// Candidates returns the ids the pushed predicate selects before any Go
	// re-check, at pit when non-nil, and whether the backend's plan is exact.
	// It is called outside a transaction only: there the pushed predicate
	// answers alone, while a transaction's own writes may be merged in
	// afterwards. Nil for a backend that pushes nothing; then only Search is
	// compared. A backend that pushes has some exact plan, at least for a
	// presence test.
	Candidates func(ctx context.Context, model spi.ModelRef, f spi.Filter, pit *time.Time) (ids []string, exact bool, err error)
}

const (
	// pushdownSample is how many generated filters run in a transaction and at
	// a point in time (see sampleFilters). All of them run over the committed
	// state.
	pushdownSample = 1500

	// A generated run is worth its time only when its filters are evaluated
	// and select rows: where every answer is empty, nothing can be lost.
	minEvaluatedPercent = 90
	minSelectingPercent = 60

	// maxReportedFilters bounds how many failing filters a run writes out.
	maxReportedFilters = 25

	// pushdownLimit is above the number of rows of any view.
	pushdownLimit = 10_000
)

// PushdownSoundness checks a backend's pushed predicates against the kernel,
// over a fixed corpus and every filter built from it:
//
//  1. the pushed predicate selects every row the kernel matches;
//  2. the pushed predicate of an exact plan selects no other row;
//  3. Search returns the rows the kernel matches.
//
// It runs the named cases, then the generated filters over the committed
// state, and a sample of them inside a transaction that has written, changed
// and deleted a document, and at a point in time before a document changed.
func PushdownSoundness(t *testing.T, h PushdownHarness) {
	t.Helper()
	checkPushdownHarness(t, h)
	if h.Candidates == nil {
		t.Log("PushdownHarness.Candidates is nil: pushed predicates are not compared, only Search")
	}

	t.Run("Named", func(t *testing.T) {
		view := seedNamedCases(t, h, namedPushdownCases)
		for _, c := range namedPushdownCases {
			t.Run(c.name, func(t *testing.T) { view.checkNamed(t, c) })
		}
	})
	t.Run("Generated", func(t *testing.T) {
		corpus := seedPushdownCorpus(t, h)
		rng := rand.New(rand.NewPCG(pushdownSeed, 0))
		anchor := corpus.committed.rows[0].meta
		require.NotEmpty(t, anchor.TransactionID, "the store returns no TransactionID for an entity saved in a transaction")
		filters := pushdownFilters(rng, anchor)
		sample := sampleFilters(rng, corpus.committed, filters, pushdownSample)
		t.Run("LongNumbers", func(t *testing.T) {
			model := pushdownModel(t, h)
			rows := savePushdownDocs(t, h, model, longNumberDocs())
			openView(t, "long numbers", h, h.Ctx, model, rows, nil).checkGenerated(t, longNumberFilters())
		})
		t.Run("Committed", func(t *testing.T) {
			tally := corpus.committed.checkGenerated(t, filters)
			if h.Candidates != nil && tally.exact == 0 {
				t.Error("no filter has an exact plan, so no exact plan was compared: Candidates reports a plan as exact when no row is re-checked, as for a presence test")
			}
			corpus.committed.checkLimit(t)
		})
		t.Run("PointInTime", func(t *testing.T) {
			corpus.before.checkGenerated(t, sample)
			corpus.before.checkLimit(t)
		})
		t.Run("InTransaction", func(t *testing.T) {
			view := corpus.inTransaction(t, h)
			view.checkGenerated(t, sample)
			view.checkLimit(t)
		})
	})
}

// FuzzPushdown makes the three comparisons of [PushdownSoundness] for filters
// the fuzzing engine makes up, over the committed state of the same corpus.
//
// The store gives every run new ids and instants. A failing input on id,
// transactionId, creationDate or lastUpdateTime may therefore pass when it is
// run again; the failure message has the filter and the rows.
func FuzzPushdown(f *testing.F, h PushdownHarness) {
	f.Helper()
	checkPushdownHarness(f, h)
	view := seedPushdownCorpus(f, h).committed
	for _, s := range pushdownFuzzSeeds() {
		f.Add(s.op, s.declared, s.field, s.shape, s.other, s.a, s.b, s.quoted)
	}
	f.Fuzz(func(t *testing.T, op, declared, field, shape, other uint8, a, b string, quoted bool) {
		filter, ok := fuzzPushdownFilter(pushdownFuzzInput{
			op: op, declared: declared, field: field, shape: shape, other: other, a: a, b: b, quoted: quoted,
		})
		if !ok {
			t.Skip("no request can carry this filter")
		}
		verdict := view.check(filter)
		if !verdict.evaluated {
			t.Skip("the kernel refuses this filter")
		}
		if verdict.problem != "" {
			t.Error(verdict.problem)
		}
	})
}

func checkPushdownHarness(t testing.TB, h PushdownHarness) {
	t.Helper()
	mustBeSet(t, h.Factory != nil, "PushdownHarness.Factory must be set")
	mustBeSet(t, h.Ctx != nil, "PushdownHarness.Ctx must be set")
}

// testSearcherBoundary holds Search to the named cases. Every case is a
// subtest of its own under "Searcher/Boundary", so a backend skips one with
// the key "Searcher/Boundary/<case>". They share one model and one
// transaction of writes, without the values of a skipped case: the backend may
// not be able to store them.
func testSearcherBoundary(tracker *skipTracker) func(*testing.T, Harness) {
	return func(t *testing.T, h Harness) {
		view := seedNamedCases(t, PushdownHarness{Factory: h.Factory, Ctx: tenantContext(h.NewTenant())}, unskippedCases(h, skipKey(t.Name())))
		for _, c := range namedPushdownCases {
			runSubtest(t, h, tracker, c.name, func(t *testing.T, _ Harness) { view.checkNamed(t, c) })
		}
	}
}

// refusedOperandModel is the model testSearcherPrepareRefusesMismatchedOperands
// searches. Each run has a tenant of its own, so a fixed name does not collide.
const refusedOperandModel = "refused-operand"

// testSearcherPrepareRefusesMismatchedOperands holds the kernel and Search to
// the refusal of an operand that has no type on its field: [spi.Prepare]
// refuses each of refusedOperandCases with [spi.ErrOperandTypeMismatch], and
// Search refuses the same filter with that error and returns no row.
func testSearcherPrepareRefusesMismatchedOperands(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: refusedOperandModel, ModelVersion: "1"})
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	for _, c := range refusedOperandCases {
		t.Run(c.name, func(t *testing.T) {
			_, err := spi.Prepare(c.filter)
			require.ErrorIs(t, err, spi.ErrOperandTypeMismatch, "Prepare: %s", describeFilter(c.filter))
			got, err := es.Search(ctx, c.filter, spi.SearchOptions{
				ModelName:    refusedOperandModel,
				ModelVersion: "1",
				Limit:        10,
			})
			require.ErrorIs(t, err, spi.ErrOperandTypeMismatch, "Search: %s", describeFilter(c.filter))
			require.Empty(t, got, "a refused filter must not also return rows")
		})
	}
}

// unskippedCases are the named cases that h does not skip below parent.
func unskippedCases(h Harness, parent string) []pushdownCase {
	return slices.DeleteFunc(slices.Clone(namedPushdownCases), func(c pushdownCase) bool {
		_, skipped := h.Skip[parent+"/"+c.name]
		return skipped
	})
}

// --- A state of the store and the answers over it --------------------------

// pushdownRow is one stored document: what was written, and the metadata the
// store gave it.
type pushdownRow struct {
	id   string
	doc  pushdownDoc
	data []byte
	meta spi.EntityMeta
}

// pushdownView is one state of the store that a filter runs over, with the
// rows it holds.
type pushdownView struct {
	name  string
	ctx   context.Context
	store spi.EntityStore
	model spi.ModelRef
	pit   *time.Time
	// candidates is nil where the pushed predicate does not answer alone.
	candidates func(ctx context.Context, model spi.ModelRef, f spi.Filter, pit *time.Time) ([]string, bool, error)

	rows []pushdownRow
	byID map[string]*pushdownRow
}

func newPushdownView(name string, rows []pushdownRow) *pushdownView {
	v := &pushdownView{name: name, rows: rows, byID: make(map[string]*pushdownRow, len(rows))}
	for i := range v.rows {
		v.byID[v.rows[i].id] = &v.rows[i]
	}
	return v
}

// kernel returns the ids of the rows f matches, or the kernel's refusal of f.
func (v *pushdownView) kernel(f spi.Filter) ([]string, error) {
	prepared, err := spi.Prepare(f)
	if err != nil {
		return nil, err
	}
	var ids []string
	for i := range v.rows {
		if prepared.Match(v.rows[i].data, v.rows[i].meta) {
			ids = append(ids, v.rows[i].id)
		}
	}
	return ids, nil
}

func (v *pushdownView) search(f spi.Filter, limit int) ([]string, error) {
	got, err := v.store.Search(v.ctx, f, spi.SearchOptions{
		ModelName: v.model.EntityName, ModelVersion: v.model.ModelVersion, PointInTime: v.pit, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(got))
	for i, e := range got {
		ids[i] = e.Meta.ID
	}
	return ids, nil
}

// pushdownVerdict is the outcome of one filter.
type pushdownVerdict struct {
	evaluated bool   // false: the kernel refuses the filter
	problem   string // "" when all answers agree
	failed    bool   // the store returned an error
	matches   int
	exact     bool
}

// candidateAnswer is what the pushed predicate selects.
type candidateAnswer struct {
	ids   []string
	exact bool
}

// check runs f and compares the answers.
func (v *pushdownView) check(f spi.Filter) pushdownVerdict {
	kernel, err := v.kernel(f)
	if err != nil {
		return pushdownVerdict{}
	}
	verdict := pushdownVerdict{evaluated: true, matches: len(kernel)}
	fail := func(who string, err error) pushdownVerdict {
		verdict.failed = true
		verdict.problem = fmt.Sprintf("%s fails, the kernel answers\n  filter: %s\n  error:  %v\n  kernel: %s",
			who, describeFilter(f), err, v.describeRows(kernel))
		return verdict
	}
	var candidates *candidateAnswer
	if v.candidates != nil {
		ids, exact, err := v.candidates(v.ctx, v.model, f, v.pit)
		if err != nil {
			return fail("the pushed predicate", err)
		}
		candidates = &candidateAnswer{ids: ids, exact: exact}
		verdict.exact = exact
	}
	search, err := v.search(f, pushdownLimit)
	if err != nil {
		return fail("Search", err)
	}
	verdict.problem = v.compare(f, kernel, candidates, search)
	return verdict
}

// compare returns what is wrong with the answers to f, "" when nothing is.
func (v *pushdownView) compare(f spi.Filter, kernel []string, candidates *candidateAnswer, search []string) string {
	var problems []string
	report := func(format string, ids []string) {
		if len(ids) > 0 {
			problems = append(problems, fmt.Sprintf(format, v.describeRows(ids)))
		}
	}
	answers := ""
	if candidates != nil {
		report("UNDER-SELECT: the candidates of the pushed predicate lack %s", without(kernel, candidates.ids))
		if candidates.exact {
			report("OVER-SELECT: the plan is exact, yet its pushed predicate also selects %s", without(candidates.ids, kernel))
		}
		report("the pushed predicate selects twice: %s", repeated(candidates.ids))
		answers = fmt.Sprintf("\n  candidates: %s, exact plan: %t", v.describeRows(candidates.ids), candidates.exact)
	}
	report("UNDER-SELECT: Search does not return %s", without(kernel, search))
	report("OVER-SELECT: Search also returns %s", without(search, kernel))
	report("Search returns twice: %s", repeated(search))
	if len(problems) == 0 {
		return ""
	}
	return fmt.Sprintf("%s\n  filter:     %s%s\n  Search:     %s\n  kernel:     %s",
		strings.Join(problems, "\n"), describeFilter(f), answers, v.describeRows(search), v.describeRows(kernel))
}

// without returns the ids of a that b lacks.
func without(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(id string) bool { return slices.Contains(b, id) })
}

// repeated returns the ids that ids holds more than once.
func repeated(ids []string) []string {
	var out []string
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			out = append(out, id)
		}
		seen[id] = true
	}
	return out
}

// describeRows names rows by what they store, the first ones of a long list.
func (v *pushdownView) describeRows(ids []string) string {
	const most = 8
	if len(ids) == 0 {
		return "no row"
	}
	names := make([]string, 0, most)
	for _, id := range ids[:min(len(ids), most)] {
		if row, ok := v.byID[id]; ok {
			names = append(names, row.doc.String())
		} else {
			names = append(names, "an entity outside this state, id "+id)
		}
	}
	out := strings.Join(names, "; ")
	if len(ids) > most {
		out += fmt.Sprintf("; ... (%d rows)", len(ids))
	}
	return out
}

// namedIDs returns the ids of the rows that store the given values for the
// named case.
func (v *pushdownView) namedIDs(t testing.TB, name string, stored []string) []string {
	t.Helper()
	var ids []string
	for _, row := range v.rows {
		if row.doc.path == name && slices.Contains(stored, row.doc.raw) {
			ids = append(ids, row.id)
		}
	}
	require.Len(t, ids, len(stored), "case %s names a value it does not store", name)
	return ids
}

// checkNamed compares the kernel with what the case states, then the store
// with the kernel.
func (v *pushdownView) checkNamed(t *testing.T, c pushdownCase) {
	t.Helper()
	for _, check := range c.checks {
		want := v.namedIDs(t, c.name, check.want)
		kernel, err := v.kernel(check.filter)
		require.NoError(t, err, "%s", describeFilter(check.filter))
		require.ElementsMatch(t, want, kernel, "the kernel contradicts the case: %s selects %s, the case says %s",
			describeFilter(check.filter), v.describeRows(kernel), v.describeRows(want))
		if problem := v.check(check.filter).problem; problem != "" {
			t.Error(problem)
		}
	}
}

// pushdownTally counts what a generated run did.
type pushdownTally struct {
	filters, evaluated, selecting, exact int
}

func (c *pushdownTally) add(f spi.Filter, v pushdownVerdict) {
	c.filters++
	if v.evaluated {
		c.evaluated++
	}
	if v.matches > 0 {
		c.selecting++
	}
	if v.exact && hasLeaf(f) { // a filter without a leaf needs no plan
		c.exact++
	}
}

func (c pushdownTally) String() string {
	return fmt.Sprintf("%d filters: %d evaluated, %d select at least one row, %d with an exact plan (seed %d)",
		c.filters, c.evaluated, c.selecting, c.exact, pushdownSeed)
}

// plausible reports a run that could not have seen a lost row. Every generated
// filter has an operand that one of its declared types reads, so a kernel that
// refuses many of them points at the suite or at the kernel.
func (c pushdownTally) plausible() error {
	switch {
	case c.filters == 0:
		return errors.New("no filter was generated")
	case c.evaluated*100 < c.filters*minEvaluatedPercent:
		return fmt.Errorf("under %d%% of the filters were evaluated: %s", minEvaluatedPercent, c)
	case c.selecting*100 < c.filters*minSelectingPercent:
		return fmt.Errorf("under %d%% of the filters select a row: %s", minSelectingPercent, c)
	}
	return nil
}

// checkGenerated runs the filters over v.
func (v *pushdownView) checkGenerated(t *testing.T, filters []spi.Filter) pushdownTally {
	t.Helper()
	start := time.Now()
	var tally pushdownTally
	failing := 0
	for _, f := range filters {
		verdict := v.check(f)
		tally.add(f, verdict)
		if verdict.problem == "" {
			continue
		}
		failing++
		if failing <= maxReportedFilters {
			t.Errorf("%s: %s", v.name, verdict.problem)
		}
		if verdict.failed && spi.GetTransaction(v.ctx) != nil {
			t.Fatalf("%s: the transaction may have ended with the failed statement; the other filters did not run", v.name)
		}
	}
	if failing > maxReportedFilters {
		t.Errorf("%s: %d filters fail, the first %d are reported", v.name, failing, maxReportedFilters)
	}
	t.Logf("%s: %s in %s", v.name, tally, time.Since(start).Round(time.Millisecond))
	if err := tally.plausible(); err != nil {
		t.Errorf("%s: %v", v.name, err)
	}
	return tally
}

// checkLimit holds Search to its row limit for a filter that a backend may
// answer in its query language alone, for one it cannot push at all, and for
// one of which it can push a part: the rows are bounded in different places. Of
// the last filter's two leaves the kernel decides one, and that one drops most
// of the rows the other selects. A limit on the pushed part cuts off matches.
func (v *pushdownView) checkLimit(t *testing.T) {
	t.Helper()
	for _, f := range []spi.Filter{
		compareLeaf(spi.FilterStartsWith, "v", "a", spi.String),
		compareLeaf(spi.FilterNe, "v", "a", spi.String),
		groupOf(spi.FilterAnd,
			compareLeaf(spi.FilterStartsWith, "v", "a", spi.String), compareLeaf(spi.FilterIContains, "v", "BC", spi.String)),
	} {
		kernel, err := v.kernel(f)
		require.NoError(t, err)
		matches := len(kernel)
		require.Greater(t, matches, 1, "%s: the limit needs two matches of %s", v.name, describeFilter(f))

		got, err := v.search(f, matches)
		require.NoError(t, err, "%s: %s has %d matches, and the limit is %d", v.name, describeFilter(f), matches, matches)
		require.ElementsMatch(t, kernel, got, "%s: %s at its limit", v.name, describeFilter(f))

		got, err = v.search(f, matches-1)
		require.ErrorIs(t, err, spi.ErrSearchResultLimitExceeded, "%s: %s has %d matches, and the limit is %d",
			v.name, describeFilter(f), matches, matches-1)
		require.Empty(t, got)
	}
}

// --- Seeding ---------------------------------------------------------------

// pushdownModel is a model of its own per run, so that two runs may share a
// store and a tenant.
func pushdownModel(t testing.TB, h PushdownHarness) spi.ModelRef {
	t.Helper()
	model := spi.ModelRef{EntityName: "pushdown-" + newID(), ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, h.Ctx, model)
	return model
}

// savePushdownDocs saves docs in one transaction, and then those that are to
// have no transaction id outside one. It returns their rows, still without
// metadata.
func savePushdownDocs(t testing.TB, h PushdownHarness, model spi.ModelRef, docs []pushdownDoc) []pushdownRow {
	t.Helper()
	rows := make([]pushdownRow, len(docs))
	save := func(ctx context.Context, outsideTx bool) {
		store, err := h.Factory.EntityStore(ctx)
		require.NoError(t, err)
		for i, d := range docs {
			if d.outsideTx == outsideTx {
				rows[i] = savePushdownDoc(t, ctx, store, model, newID(), d)
			}
		}
	}
	withTx(t, Harness{Factory: h.Factory}, h.Ctx, func(txCtx spiCtx) { save(txCtx, false) })
	save(h.Ctx, true)
	return rows
}

func savePushdownDoc(t testing.TB, ctx context.Context, store spi.EntityStore, model spi.ModelRef, id string, d pushdownDoc) pushdownRow {
	t.Helper()
	row := pushdownRow{id: id, doc: d, data: d.data()}
	_, err := store.Save(ctx, &spi.Entity{
		Meta: spi.EntityMeta{ID: id, ModelRef: model, State: d.state, TransitionForLatestSave: d.transition},
		Data: slices.Clone(row.data),
	})
	require.NoError(t, err, "save %s", d)
	return row
}

// openView reads the metadata of rows from the store and returns the view.
// The rows have to be exactly the entities the store holds in that state.
func openView(t testing.TB, name string, h PushdownHarness, ctx context.Context, model spi.ModelRef, rows []pushdownRow, pit *time.Time) *pushdownView {
	t.Helper()
	store, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	stored, err := store.GetPage(ctx, model, pushdownLimit, 0, pit)
	require.NoError(t, err)
	require.Len(t, stored, len(rows), "%s: the store holds another number of entities than were written", name)
	metas := make(map[string]spi.EntityMeta, len(stored))
	for _, e := range stored {
		metas[e.Meta.ID] = e.Meta
	}
	rows = slices.Clone(rows)
	for i := range rows {
		meta, ok := metas[rows[i].id]
		require.True(t, ok, "%s: the store does not hold %s", name, rows[i].doc)
		rows[i].meta = meta
	}
	v := newPushdownView(name, rows)
	v.ctx, v.store, v.model, v.pit, v.candidates = ctx, store, model, pit, h.Candidates
	return v
}

func seedNamedCases(t testing.TB, h PushdownHarness, cases []pushdownCase) *pushdownView {
	t.Helper()
	model := pushdownModel(t, h)
	rows := savePushdownDocs(t, h, model, namedPushdownDocs(cases))
	return openView(t, "named cases", h, h.Ctx, model, rows, nil)
}

// pushdownCorpus is the stored corpus and two of its states.
type pushdownCorpus struct {
	committed *pushdownView // the committed state
	before    *pushdownView // at an instant after which one document changed
}

// seedPushdownCorpus stores the corpus in three transactions, so that the
// metadata differs between documents, and then changes one document.
func seedPushdownCorpus(t testing.TB, h PushdownHarness) pushdownCorpus {
	t.Helper()
	model := pushdownModel(t, h)
	docs := pushdownDocs()
	var rows []pushdownRow
	for part := range slices.Chunk(docs, (len(docs)+2)/3) {
		rows = append(rows, savePushdownDocs(t, h, model, part)...)
	}
	changing := savePushdownDocs(t, h, model, []pushdownDoc{{path: "v", raw: "43", state: "before"}})[0]
	rows = append(rows, changing)

	store, err := h.Factory.EntityStore(h.Ctx)
	require.NoError(t, err)
	last, err := store.Get(h.Ctx, changing.id)
	require.NoError(t, err)
	pit := last.Meta.LastModifiedDate

	time.Sleep(5 * time.Millisecond) // let the store's clock move
	after := slices.Clone(rows)
	withTx(t, Harness{Factory: h.Factory}, h.Ctx, func(txCtx spiCtx) {
		store, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		after[len(after)-1] = savePushdownDoc(t, txCtx, store, model, changing.id, pushdownDoc{path: "v", raw: `"abd"`, state: "after"})
	})
	changed, err := store.Get(h.Ctx, changing.id)
	require.NoError(t, err)
	require.True(t, changed.Meta.LastModifiedDate.After(pit),
		"two commits 5 ms apart have the same instant: PushdownHarness.Factory needs a clock that moves by itself")

	return pushdownCorpus{
		committed: openView(t, "committed state", h, h.Ctx, model, after, nil),
		before:    openView(t, "point in time", h, h.Ctx, model, rows, &pit),
	}
}

// inTransaction opens a transaction, writes one new document, changes one and
// deletes one, and returns the transaction's own state. The transaction is
// rolled back when t ends.
func (c pushdownCorpus) inTransaction(t *testing.T, h PushdownHarness) *pushdownView {
	t.Helper()
	tm, err := h.Factory.TransactionManager(h.Ctx)
	require.NoError(t, err)
	_, txCtx := beginGuarded(t, tm, h.Ctx)
	store, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)

	model := c.committed.model
	rows := slices.Clone(c.committed.rows)
	at := func(raw string) int {
		i := slices.IndexFunc(rows, func(r pushdownRow) bool { return r.doc.path == "v" && r.doc.raw == raw })
		require.GreaterOrEqual(t, i, 0, "the corpus does not store %s", raw)
		return i
	}
	changed, deleted := at("2.5"), at("-50")
	rows[changed] = savePushdownDoc(t, txCtx, store, model, rows[changed].id, pushdownDoc{path: "v", raw: `"abe"`, state: "shipped"})
	require.NoError(t, store.Delete(txCtx, rows[deleted].id))
	rows = slices.Delete(rows, deleted, deleted+1)
	rows = append(rows, savePushdownDoc(t, txCtx, store, model, newID(), pushdownDoc{path: "v", raw: "1e401", state: "available"}))

	v := openView(t, "in a transaction", h, txCtx, model, rows, nil)
	v.candidates = nil
	return v
}
