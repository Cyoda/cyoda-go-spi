package spitest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// The suite passes against a store that answers as the contract says, with and
// without native groups.
func TestHistory_Stub(t *testing.T) {
	for name, wrong := range map[string]historyWrong{
		"groups": {}, "declines groups": {declinesGroups: true}, "has no groups": {noGroups: true},
	} {
		t.Run(name, func(t *testing.T) {
			runHistorySuite(t, historyStubHarness(wrong), newSkipTracker())
		})
	}
}

// Each wrong store is wrong in one method, or in all of them, and the reader of
// that method and no other finds it. A store that writes the wrong history is
// found by every reader that shows what is wrong.
func TestHistory_FindsAWrongStore(t *testing.T) {
	names := func(readers []historyReader) []string {
		var out []string
		for _, r := range readers {
			out = append(out, r.name)
		}
		return out
	}
	inTx, asAt := names(historyInTxReaders), names(historyAsAtReaders)
	showEntities := []string{"GetAsAt", "GetPage", "Iterate", "Search"}

	type wrongStore struct {
		name  string
		wrong historyWrong
		inTx  bool
		found []string
	}
	cases := []wrongStore{
		{name: "a savepoint rollback keeps the writes", wrong: historyWrong{keepsRolledBack: true}, found: asAt},
		{name: "a savepoint rollback keeps the writes, in the transaction", wrong: historyWrong{keepsRolledBack: true}, inTx: true, found: inTx},
		{name: "a recreate gets a creation date of its own", wrong: historyWrong{redatesRecreated: true}, found: showEntities},
		{name: "a search returns a prefix at its limit", wrong: historyWrong{truncates: true}, found: []string{"Search"}},
	}
	for _, only := range asAt {
		for name, wrong := range map[string]historyWrong{
			"a version ends 1 microsecond late":   {endsLate: time.Microsecond},
			"a version ends 1 microsecond early":  {endsLate: -time.Microsecond},
			"a deleted entity is still there":     {keepsDeleted: true},
			"another tenant's entities are read":  {firstTenant: true},
			"the other model version is read too": {anyModelVersion: true},
		} {
			if only == "GetAsAt" && wrong.anyModelVersion {
				continue // the id alone names the entity
			}
			wrong.only = only
			cases = append(cases, wrongStore{name: only + ": " + name, wrong: wrong, found: []string{only}})
		}
	}
	for _, only := range inTx {
		for name, wrong := range map[string]historyWrong{
			"a transaction sees later commits":       {noSnapshot: true},
			"a transaction does not see its writes":  {noOwnWrites: true},
			"a transaction sees what it has deleted": {keepsDeleted: true},
		} {
			wrong.only = only
			cases = append(cases, wrongStore{name: only + ": " + name, wrong: wrong, inTx: true, found: []string{only}})
		}
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := historyStubHarness(c.wrong)
			readers := historyAsAtReaders
			var views []historyView
			if c.inTx {
				readers = historyInTxReaders
				_, views = inTxHistory(t, h)
			} else {
				hist := newHistory(t, h, historyAsAtSeed)
				hist.write(t, historySteps)
				views = hist.viewsAsAt(t)
			}
			var found []string
			for _, r := range readers {
				if len(r.problems(views)) > 0 {
					found = append(found, r.name)
				}
			}
			require.Equal(t, c.found, found)
		})
	}
}

// The recorded history holds every shape the suite is about.
func TestHistory_Coverage(t *testing.T) {
	h := historyStubHarness(historyWrong{})
	hist := newHistory(t, h, historyAsAtSeed)
	hist.write(t, historySteps)
	require.Empty(t, hist.versionProblems())

	for _, ht := range hist.tenants {
		shapes := map[string]int{}
		perTx := map[string]int{}
		for _, e := range ht.entities {
			for i, v := range e.versions {
				inTx := "outside"
				if v.txID != "" {
					inTx = "inside"
					perTx[v.txID]++
				}
				shapes[v.changeType+" "+inTx]++
				if i > 0 && e.versions[i-1].deleted() && !v.deleted() {
					shapes["recreated"]++
				}
				if i == 0 && v.deleted() {
					shapes["created and deleted in one transaction"]++
				}
			}
			if len(e.versions) > 0 {
				shapes["model "+e.model.ModelVersion]++
			}
		}
		for _, n := range perTx {
			if n > 1 {
				shapes["several entities in one transaction"]++
			}
		}
		for i, at := range ht.commits[1:] {
			if at.Sub(ht.commits[i]) == time.Microsecond {
				shapes["commits 1 microsecond apart"]++
			}
		}
		for _, shape := range []string{
			"CREATED outside", "UPDATED outside", "DELETED outside", "CREATED inside", "UPDATED inside", "DELETED inside",
			"recreated", "created and deleted in one transaction", "several entities in one transaction",
			"commits 1 microsecond apart", "model 1", "model 2",
		} {
			require.Positive(t, shapes[shape], "%s has no entity that is: %s", ht.name, shape)
		}
	}
	for _, a := range hist.tenants[0].entities {
		require.True(t, slices.ContainsFunc(hist.tenants[1].entities, func(b *historyEntity) bool { return a.id == b.id }),
			"the two tenants have to use the same ids")
	}
	pages := 0
	for _, v := range hist.viewsAsAt(t) {
		if len(v.rows) > historyPageSize {
			pages++
		}
	}
	require.Positive(t, pages, "no view has a second page")

	hist, views := inTxHistory(t, h)
	for i, v := range views {
		now := hist.newView(hist.tenants[0], &historyTx{ctx: hist.tenants[0].ctx}, historyModels[i], nil, "now", (*historyEntity).current)
		reserved := func(e *spi.Entity) bool {
			return slices.ContainsFunc(v.entities, func(x *historyEntity) bool { return x.id == e.Meta.ID && x.reserved })
		}
		require.NotEqual(t, now.lines(slices.DeleteFunc(now.rows, reserved)), v.lines(slices.DeleteFunc(slices.Clone(v.rows), reserved)),
			"no commit after the snapshot changes model %v", v.model)
	}
}

// --- The stub ------------------------------------------------------------

// historyWrong is what a historyStub does wrong; the zero value is right.
type historyWrong struct {
	only string // the one method whose reads are wrong, "" for all

	endsLate        time.Duration // a version is replaced this much after the next one's instant
	keepsDeleted    bool          // a deleted entity is shown in its last state before
	firstTenant     bool          // every tenant reads the first one's entities
	anyModelVersion bool          // the model version is ignored
	noSnapshot      bool          // a transaction reads the latest commits
	noOwnWrites     bool          // a transaction reads the committed state only
	truncates       bool          // Search returns Limit rows where more match

	keepsRolledBack  bool // RollbackToSavepoint does nothing
	redatesRecreated bool // a save after a deletion starts a new creation date

	declinesGroups bool // GroupedAggregate declines
	noGroups       bool // the store has no GroupedAggregate
}

// historyStub is a store that keeps every version in memory and answers reads
// from them by definition. It has a clock that stands still between two
// advances, and dates commits at least one microsecond apart. It implements only
// what the history suite calls; any other method panics on the nil embedded
// interface.
type historyStub struct {
	spi.StoreFactory
	wrong   historyWrong
	models  *sortStubFactory
	now     time.Time
	last    time.Time
	tenants []spi.TenantID // in the order of their first write
	stored  map[spi.TenantID]map[string][]*spi.Entity
	txs     map[string]*historyStubTx
	commits int
}

type historyStubTx struct {
	id         string
	began      int // the number of commits before it
	staged     map[string]*spi.Entity
	savepoints []map[string]*spi.Entity
	submitted  time.Time
}

func historyStubHarness(wrong historyWrong) Harness {
	f := &historyStub{wrong: wrong, models: newSortStub(nil), now: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		stored: map[spi.TenantID]map[string][]*spi.Entity{}, txs: map[string]*historyStubTx{}}
	return Harness{
		Factory:      f,
		AdvanceClock: func(d time.Duration) { f.now = f.now.Add(d) },
		NewTenant:    defaultNewTenant,
		IDOrder:      strings.Compare,
	}
}

func (f *historyStub) ModelStore(ctx context.Context) (spi.ModelStore, error) {
	return f.models.ModelStore(ctx)
}

func (f *historyStub) TransactionManager(context.Context) (spi.TransactionManager, error) {
	return historyStubTM{f: f}, nil
}

func (f *historyStub) EntityStore(context.Context) (spi.EntityStore, error) {
	if f.wrong.noGroups {
		return struct{ spi.EntityStore }{historyStubEntities{f: f}}, nil
	}
	return historyStubEntities{f: f}, nil
}

// commit stores the staged versions at one instant and returns it. Seq, the
// place of the commit, is kept in ChangeUser, which the suite does not read.
func (f *historyStub) commit(ctx context.Context, staged map[string]*spi.Entity) time.Time {
	at := f.now
	if floor := f.last.Add(time.Microsecond); at.Before(floor) {
		at = floor
	}
	f.last = at
	f.commits++
	tenant := stubTenant(ctx)
	if f.stored[tenant] == nil {
		f.stored[tenant] = map[string][]*spi.Entity{}
		f.tenants = append(f.tenants, tenant)
	}
	for id, e := range staged {
		history := f.stored[tenant][id]
		e.Meta.LastModifiedDate, e.Meta.CreationDate = at, at
		if n := len(history); n > 0 && !(f.wrong.redatesRecreated && history[n-1].Meta.ChangeType == "DELETED") {
			e.Meta.CreationDate = history[n-1].Meta.CreationDate
		}
		e.Meta.ChangeUser = fmt.Sprintf("%09d", f.commits)
		f.stored[tenant][id] = append(history, e)
	}
	return at
}

type historyStubTxKey struct{}

func historyStubTxOf(ctx context.Context) *historyStubTx {
	tx, _ := ctx.Value(historyStubTxKey{}).(*historyStubTx)
	return tx
}

type historyStubTM struct {
	spi.TransactionManager
	f *historyStub
}

func (m historyStubTM) Begin(ctx context.Context) (string, context.Context, error) {
	tx := &historyStubTx{id: newID(), began: m.f.commits, staged: map[string]*spi.Entity{}}
	m.f.txs[tx.id] = tx
	return tx.id, context.WithValue(ctx, historyStubTxKey{}, tx), nil
}

func (m historyStubTM) Commit(ctx context.Context, txID string) error {
	m.f.txs[txID].submitted = m.f.commit(ctx, m.f.txs[txID].staged)
	return nil
}

func (historyStubTM) Rollback(context.Context, string) error { return nil }

func (m historyStubTM) GetSubmitTime(_ context.Context, txID string) (time.Time, error) {
	return m.f.txs[txID].submitted, nil
}

func (m historyStubTM) Savepoint(_ context.Context, txID string) (string, error) {
	tx, before := m.f.txs[txID], map[string]*spi.Entity{}
	for id, e := range tx.staged {
		before[id] = e
	}
	tx.savepoints = append(tx.savepoints, before)
	return "savepoint", nil
}

func (m historyStubTM) RollbackToSavepoint(_ context.Context, txID, _ string) error {
	if tx := m.f.txs[txID]; !m.f.wrong.keepsRolledBack {
		tx.staged = tx.savepoints[len(tx.savepoints)-1]
	}
	return nil
}

type historyStubEntities struct {
	spi.EntityStore
	f *historyStub
}

// put stages the version in the transaction, or commits it when there is none.
func (s historyStubEntities) put(ctx context.Context, e *spi.Entity) {
	history := s.f.stored[stubTenant(ctx)][e.Meta.ID]
	e.Meta.TenantID = stubTenant(ctx)
	e.Meta.Version = int64(len(history)) + 1
	if e.Meta.ChangeType == "" {
		e.Meta.ChangeType = "UPDATED"
		if len(history) == 0 {
			e.Meta.ChangeType = "CREATED"
		}
	}
	if len(history) > 0 {
		e.Meta.CreationDate = history[0].Meta.CreationDate
	}
	if tx := historyStubTxOf(ctx); tx != nil {
		e.Meta.TransactionID = tx.id
		tx.staged[e.Meta.ID] = e
		return
	}
	s.f.commit(ctx, map[string]*spi.Entity{e.Meta.ID: e})
}

func (s historyStubEntities) Save(ctx context.Context, e *spi.Entity) (int64, error) {
	c := *e
	c.Data = slices.Clone(e.Data)
	s.put(ctx, &c)
	return c.Meta.Version, nil
}

func (s historyStubEntities) Delete(ctx context.Context, id string) error {
	before := &spi.Entity{}
	if history := s.f.stored[stubTenant(ctx)][id]; len(history) > 0 {
		before = history[len(history)-1]
	}
	if tx := historyStubTxOf(ctx); tx != nil && tx.staged[id] != nil {
		before = tx.staged[id]
	}
	s.put(ctx, &spi.Entity{Meta: spi.EntityMeta{ID: id, ModelRef: before.Meta.ModelRef, ChangeType: "DELETED"}})
	return nil
}

func (s historyStubEntities) GetVersionMetadata(ctx context.Context, id string, opts spi.VersionMetadataOptions) ([]spi.EntityVersionMeta, error) {
	history := s.f.stored[stubTenant(ctx)][id]
	if len(history) == 0 {
		return nil, spi.ErrNotFound
	}
	var out []spi.EntityVersionMeta
	for _, e := range slices.Backward(history) {
		m := e.Meta
		out = append(out, spi.EntityVersionMeta{Version: m.Version, ChangeType: m.ChangeType, Timestamp: m.LastModifiedDate,
			TransactionID: m.TransactionID, Deleted: m.ChangeType == "DELETED", Transition: m.TransitionForLatestSave})
	}
	if opts.Limit > 0 {
		out = out[:min(opts.Limit, len(out))]
	}
	return out, nil
}

// view is the entities that ok accepts, by id, as the method reads them.
func (s historyStubEntities) view(ctx context.Context, method string, at *time.Time, ok func(spi.EntityMeta, historyWrong) bool) []*spi.Entity {
	wrong := s.f.wrong
	if wrong.only != "" && wrong.only != method {
		wrong = historyWrong{}
	}
	tenant := stubTenant(ctx)
	if wrong.firstTenant {
		tenant = s.f.tenants[0]
	}
	tx := historyStubTxOf(ctx)
	if at != nil {
		tx = nil
	}
	versions := map[string][]*spi.Entity{}
	for id, history := range s.f.stored[tenant] {
		for i, e := range history {
			begins := e.Meta.LastModifiedDate
			if i > 0 {
				begins = begins.Add(wrong.endsLate)
			}
			if at != nil && begins.After(*at) ||
				tx != nil && !wrong.noSnapshot && e.Meta.ChangeUser > fmt.Sprintf("%09d", tx.began) {
				break
			}
			versions[id] = append(versions[id], e)
		}
	}
	if tx != nil && !wrong.noOwnWrites {
		for id, e := range tx.staged {
			versions[id] = append(versions[id], e)
		}
	}
	var out []*spi.Entity
	for _, history := range versions {
		if wrong.keepsDeleted {
			history = slices.DeleteFunc(history, func(e *spi.Entity) bool { return e.Meta.ChangeType == "DELETED" })
		}
		if n := len(history); n > 0 && history[n-1].Meta.ChangeType != "DELETED" && ok(history[n-1].Meta, wrong) {
			out = append(out, history[n-1])
		}
	}
	slices.SortFunc(out, func(a, b *spi.Entity) int { return strings.Compare(a.Meta.ID, b.Meta.ID) })
	return out
}

func (s historyStubEntities) ofModel(ctx context.Context, method string, model spi.ModelRef, at *time.Time) []*spi.Entity {
	return s.view(ctx, method, at, func(m spi.EntityMeta, wrong historyWrong) bool {
		return m.ModelRef == model || wrong.anyModelVersion && m.ModelRef.EntityName == model.EntityName
	})
}

func (s historyStubEntities) filtered(ctx context.Context, method string, model spi.ModelRef, f spi.Filter, at *time.Time) ([]*spi.Entity, error) {
	prepared, err := spi.Prepare(f)
	if err != nil {
		return nil, err
	}
	var out []*spi.Entity
	for _, e := range s.ofModel(ctx, method, model, at) {
		if prepared.Match(e.Data, e.Meta) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s historyStubEntities) GetAsAt(ctx context.Context, id string, at time.Time) (*spi.Entity, error) {
	found := s.view(ctx, "GetAsAt", &at, func(m spi.EntityMeta, _ historyWrong) bool { return m.ID == id })
	if len(found) == 0 {
		return nil, spi.ErrNotFound
	}
	return found[0], nil
}

func (s historyStubEntities) GetPage(ctx context.Context, model spi.ModelRef, limit, offset int, at *time.Time) ([]*spi.Entity, error) {
	all := s.ofModel(ctx, "GetPage", model, at)
	return all[min(offset, len(all)):min(offset+limit, len(all))], nil
}

func (s historyStubEntities) Count(ctx context.Context, model spi.ModelRef, at *time.Time) (int64, error) {
	return int64(len(s.ofModel(ctx, "Count", model, at))), nil
}

func (s historyStubEntities) CountByState(ctx context.Context, model spi.ModelRef, states []string, at *time.Time) (map[string]int64, error) {
	out := map[string]int64{}
	for _, e := range s.ofModel(ctx, "CountByState", model, at) {
		if states == nil || slices.Contains(states, e.Meta.State) {
			out[e.Meta.State]++
		}
	}
	return out, nil
}

func (s historyStubEntities) Search(ctx context.Context, f spi.Filter, opts spi.SearchOptions) ([]*spi.Entity, error) {
	out, err := s.filtered(ctx, "Search", spi.ModelRef{EntityName: opts.ModelName, ModelVersion: opts.ModelVersion}, f, opts.PointInTime)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b *spi.Entity) int {
		if spi.LessByOrder(a, b, opts.OrderBy) {
			return -1
		}
		return 1
	})
	if len(out) > opts.Limit {
		if s.f.wrong.truncates {
			return out[:opts.Limit], nil
		}
		return nil, spi.ErrSearchResultLimitExceeded
	}
	return out, nil
}

func (s historyStubEntities) Iterate(ctx context.Context, model spi.ModelRef, f spi.Filter, opts spi.IterateOptions) (spi.Iterator, error) {
	out, err := s.filtered(ctx, "Iterate", model, f, opts.PointInTime)
	return &historyStubIterator{rest: out}, err
}

type historyStubIterator struct {
	row  *spi.Entity
	rest []*spi.Entity
}

func (it *historyStubIterator) Next() bool {
	if len(it.rest) == 0 {
		return false
	}
	it.row, it.rest = it.rest[0], it.rest[1:]
	return true
}
func (it *historyStubIterator) Entity() *spi.Entity { return it.row }
func (it *historyStubIterator) Err() error          { return nil }
func (it *historyStubIterator) Close() error        { return nil }

func (s historyStubEntities) GroupedAggregate(ctx context.Context, model spi.ModelRef, by []spi.GroupExpr, f spi.Filter,
	opts spi.GroupedAggregationsOptions) ([]spi.GroupedAggregateBucket, error) {
	if s.f.wrong.declinesGroups {
		return nil, spi.ErrAggregationNotPushdownable
	}
	if len(by) != 1 || len(opts.Aggregations) != 1 {
		return nil, errors.New("history stub: one dimension and one sum")
	}
	matched, err := s.filtered(ctx, "GroupedAggregate", model, f, opts.PointInTime)
	if err != nil {
		return nil, err
	}
	var out []spi.GroupedAggregateBucket
	for _, e := range matched {
		key, err := spi.GroupKeyValue(by[0], e)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(out, func(b spi.GroupedAggregateBucket) bool { return b.GroupKey[0].Value == key })
		if i < 0 {
			i = len(out)
			out = append(out, spi.GroupedAggregateBucket{GroupKey: []spi.GroupKeyEntry{{Path: groupKeyPath(by[0]), Value: key}},
				Aggregations: map[string]any{opts.Aggregations[0].Alias: 0.0}})
		}
		out[i].Count++
		out[i].Aggregations["sum"] = out[i].Aggregations["sum"].(float64) + float64(historyDocOf(e).N)
	}
	return out, nil
}
