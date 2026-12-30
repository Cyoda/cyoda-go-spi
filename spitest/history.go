package spitest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// history.go compares the reads of a store with a reference. A random history
// is written through the store and recorded in this process as it is written;
// the reference is computed from the record alone. An entity at an instant is
// its latest version at or before the instant, and is absent when that version
// is a deletion. An entity inside a transaction is the version the transaction
// has staged, and otherwise the latest one committed before the transaction
// began.
//
// The instants come from the store: GetSubmitTime for a transaction, the
// version's own timestamp for a write outside one. So they have the digits the
// store keeps, whatever its resolution is, and no clock of this process takes
// part.

const (
	// The random choices have fixed seeds. A failure names its seed.
	historyAsAtSeed = 95
	historyInTxSeed = 96

	historyEntities = 8 // per tenant and model
	historyPageSize = 3 // below the usual number of rows, so that pages follow each other

	// historyLimit is above the number of rows of any read.
	historyLimit = 1000

	// maxHistoryProblems bounds how many problems of one reader are written out.
	maxHistoryProblems = 3
)

// historyModels are two versions of one model name.
var historyModels = []spi.ModelRef{
	{EntityName: "m-history", ModelVersion: "1"},
	{EntityName: "m-history", ModelVersion: "2"},
}

var historyStates = []string{"NEW", "OPEN", "DONE"}

func runHistorySuite(t *testing.T, h Harness, tracker *skipTracker) {
	runSubtest(t, h, tracker, "AsAt", testHistoryAsAt(tracker))
	runSubtest(t, h, tracker, "InTx", testHistoryInTx(tracker))
}

// testHistoryAsAt reads two tenants' entities with every as-at reader, at the
// instant of every commit of the tenant, one microsecond before each, and an
// hour before and after them all.
func testHistoryAsAt(tracker *skipTracker) func(*testing.T, Harness) {
	return func(t *testing.T, h Harness) {
		hist := newHistory(t, h, historyAsAtSeed)
		hist.write(t, historySteps)

		runSubtest(t, h, tracker, "Versions", func(t *testing.T, _ Harness) {
			reportHistory(t, hist.versionProblems())
		})
		runHistoryReaders(t, h, tracker, historyAsAtReaders, hist.viewsAsAt(t))
	}
}

// testHistoryInTx reads a tenant's current entities inside a transaction that
// began in the middle of the history and has writes of its own, after further
// commits to entities that the transaction does not touch. The reads show the
// state the transaction began with and its own writes over it.
func testHistoryInTx(tracker *skipTracker) func(*testing.T, Harness) {
	return func(t *testing.T, h Harness) {
		_, views := inTxHistory(t, h)
		runHistoryReaders(t, h, tracker, historyInTxReaders, views)
	}
}

func runHistoryReaders(t *testing.T, h Harness, tracker *skipTracker, readers []historyReader, views []historyView) {
	t.Helper()
	for _, r := range readers {
		runSubtest(t, h, tracker, r.name, func(t *testing.T, _ Harness) {
			if _, ok := views[0].store.(spi.GroupedAggregator); r.optional && !ok {
				t.Skip("EntityStore does not implement spi.GroupedAggregator (optional interface)")
			}
			reportHistory(t, r.problems(views))
		})
	}
}

func reportHistory(t *testing.T, problems []string) {
	t.Helper()
	for _, p := range problems[:min(len(problems), maxHistoryProblems)] {
		t.Error(p)
	}
	if len(problems) > maxHistoryProblems {
		t.Errorf("%d problems in all; the first %d are written out", len(problems), maxHistoryProblems)
	}
}

// --- The history ---------------------------------------------------------

// history is what was written through a store.
type history struct {
	h       Harness
	seed    uint64
	rng     *rand.Rand
	tenants []*historyTenant
}

// historyTenant writes and records one tenant's entities.
type historyTenant struct {
	h        Harness
	rng      *rand.Rand
	name     string
	id       spi.TenantID
	ctx      spiCtx
	store    spi.EntityStore
	tm       spi.TransactionManager
	entities []*historyEntity
	commits  []time.Time // in the order they were made
}

// historyEntity is an entity and its committed versions, oldest first.
type historyEntity struct {
	id, name string // name stands for the id in messages: ids differ from run to run
	tenant   spi.TenantID
	model    spi.ModelRef
	versions []historyVersion
	// reserved keeps the entity out of the random writes.
	reserved bool
}

// historyVersion is a version as it was written, with the metadata the store
// has to give it.
type historyVersion struct {
	number                             int64
	changeType, state, transition, doc string
	txID                               string    // "" outside a transaction
	at                                 time.Time // zero until it is committed
}

func (v historyVersion) deleted() bool { return v.changeType == "DELETED" }

// historyTx is a transaction, or one write outside a transaction, and the
// versions it has staged.
type historyTx struct {
	ctx    spiCtx
	store  spi.EntityStore
	id     string
	staged map[*historyEntity]historyVersion
}

// historyDoc is the document the history writes. Opt is absent in some; the
// others take few values, so that sorts have ties and groups have members.
type historyDoc struct {
	N   int               `json:"n"`
	S   string            `json:"s"`
	Opt string            `json:"opt,omitempty"`
	In  map[string]string `json:"in"`
}

// historyStep is one kind of commit, or two, and how often a tenant makes it.
type historyStep struct {
	name  string
	times int
	run   func(*historyTenant, *testing.T)
}

var historySteps = []historyStep{
	{"outside a transaction", 7, (*historyTenant).alone},
	{"several entities", 6, (*historyTenant).together},
	{"savepoint", 3, (*historyTenant).withSavepoint},
	{"create and delete", 2, (*historyTenant).createAndDelete},
	{"delete and save", 2, (*historyTenant).deleteAndSave},
	{"recreate", 3, (*historyTenant).recreate},
}

// newHistory returns an empty history of two tenants that use the same entity
// ids.
func newHistory(t *testing.T, h Harness, seed uint64) *history {
	t.Helper()
	t.Logf("history seed %d", seed)
	hist := &history{h: h, seed: seed, rng: rand.New(rand.NewPCG(seed, 0))}
	var ids []string
	for range len(historyModels) * historyEntities {
		ids = append(ids, newID())
	}
	for i := range 2 {
		tenant := h.NewTenant()
		ctx := tenantContext(tenant)
		tm, err := h.Factory.TransactionManager(ctx)
		require.NoError(t, err)
		ht := &historyTenant{h: h, rng: hist.rng, name: fmt.Sprintf("tenant %d", i+1), id: tenant, ctx: ctx,
			store: mustEntityStore(t, h, ctx), tm: tm}
		for _, model := range historyModels {
			EnsureLockedModel(t, h.Factory, ctx, model)
		}
		for n, id := range ids {
			ht.entities = append(ht.entities, &historyEntity{id: id, name: fmt.Sprintf("e%d", n+1),
				tenant: tenant, model: historyModels[n%len(historyModels)]})
		}
		hist.tenants = append(hist.tenants, ht)
	}
	return hist
}

// write makes every tenant's steps, in random order. The clock moves on after
// three commits in four, so that some commits follow each other as closely as
// the store dates them.
func (hist *history) write(t *testing.T, steps []historyStep) {
	t.Helper()
	var todo []func()
	for _, ht := range hist.tenants {
		for _, s := range steps {
			for range s.times {
				todo = append(todo, func() { s.run(ht, t) })
			}
		}
	}
	hist.rng.Shuffle(len(todo), func(i, j int) { todo[i], todo[j] = todo[j], todo[i] })
	for _, step := range todo {
		step()
		if hist.rng.IntN(4) > 0 {
			hist.h.AdvanceClock(time.Millisecond)
		}
	}
}

// pick returns up to n different entities in random order, of those that are
// not reserved and that ok accepts.
func (ht *historyTenant) pick(n int, ok func(*historyEntity) bool) []*historyEntity {
	var out []*historyEntity
	for _, i := range ht.rng.Perm(len(ht.entities)) {
		if e := ht.entities[i]; len(out) < n && !e.reserved && ok(e) {
			out = append(out, e)
		}
	}
	return out
}

func anyEntity(*historyEntity) bool { return true }

// live reports whether the entity exists in the committed state.
func (e *historyEntity) live() bool {
	return len(e.versions) > 0 && !e.versions[len(e.versions)-1].deleted()
}

func (e *historyEntity) dead() bool { return !e.live() }

// deletedBefore reports whether the last committed version is a deletion.
func (e *historyEntity) deletedBefore() bool { return e.dead() && len(e.versions) > 0 }

// alone writes one entity outside a transaction.
func (ht *historyTenant) alone(t *testing.T) {
	t.Helper()
	e := ht.pick(1, anyEntity)[0]
	tx := &historyTx{ctx: ht.ctx, store: ht.store, staged: map[*historyEntity]historyVersion{}}
	ht.change(t, tx, e)
	written, err := ht.store.GetVersionMetadata(ht.ctx, e.id, spi.VersionMetadataOptions{Limit: 1})
	require.NoError(t, err)
	require.Len(t, written, 1, "the version just written")
	ht.record(tx, written[0].Timestamp)
}

// together writes two to four entities in one transaction, and one in two of
// them a second time.
func (ht *historyTenant) together(t *testing.T) {
	t.Helper()
	ht.inTx(t, func(tx *historyTx) {
		for _, e := range ht.pick(2+ht.rng.IntN(3), anyEntity) {
			ht.change(t, tx, e)
			if ht.rng.IntN(2) == 0 {
				ht.change(t, tx, e)
			}
		}
	})
}

// withSavepoint writes the first of three entities, takes a savepoint, writes
// the first two, rolls back to the savepoint, and writes the second or third.
func (ht *historyTenant) withSavepoint(t *testing.T) {
	t.Helper()
	e := ht.pick(3, anyEntity)
	ht.inTx(t, func(tx *historyTx) {
		ht.change(t, tx, e[0])
		ht.rolledBack(t, tx, func() {
			ht.change(t, tx, e[0])
			ht.change(t, tx, e[1])
		})
		ht.change(t, tx, e[1+ht.rng.IntN(2)])
	})
}

// createAndDelete saves an absent entity and deletes it in one transaction.
func (ht *historyTenant) createAndDelete(t *testing.T) {
	t.Helper()
	ht.inTx(t, func(tx *historyTx) {
		for _, e := range ht.pick(1, (*historyEntity).dead) {
			ht.save(t, tx, e)
			ht.remove(t, tx, e)
		}
		ht.change(t, tx, ht.pick(1, func(e *historyEntity) bool { return !tx.wrote(e) })[0])
	})
}

// deleteAndSave deletes a live entity and saves it again in one transaction.
func (ht *historyTenant) deleteAndSave(t *testing.T) {
	t.Helper()
	ht.inTx(t, func(tx *historyTx) {
		for _, e := range ht.pick(1, (*historyEntity).live) {
			ht.remove(t, tx, e)
			ht.save(t, tx, e)
		}
		ht.change(t, tx, ht.pick(1, func(e *historyEntity) bool { return !tx.wrote(e) })[0])
	})
}

// recreate saves an entity that an earlier transaction deleted. When there is
// none it deletes a live one first.
func (ht *historyTenant) recreate(t *testing.T) {
	t.Helper()
	e := ht.pick(1, (*historyEntity).deletedBefore)
	if len(e) == 0 {
		e = ht.pick(1, (*historyEntity).live)
		if len(e) > 0 {
			ht.inTx(t, func(tx *historyTx) { ht.remove(t, tx, e[0]) })
		} else {
			e = ht.pick(1, anyEntity)
		}
	}
	ht.inTx(t, func(tx *historyTx) { ht.save(t, tx, e[0]) })
}

func (tx *historyTx) wrote(e *historyEntity) bool {
	_, ok := tx.staged[e]
	return ok
}

// change deletes an entity that the transaction sees as live one time in
// three, and saves it otherwise.
func (ht *historyTenant) change(t *testing.T, tx *historyTx, e *historyEntity) {
	t.Helper()
	live := e.live()
	if v, ok := tx.staged[e]; ok {
		live = !v.deleted()
	}
	if live && ht.rng.IntN(3) == 0 {
		ht.remove(t, tx, e)
		return
	}
	ht.save(t, tx, e)
}

func (ht *historyTenant) save(t *testing.T, tx *historyTx, e *historyEntity) {
	t.Helper()
	doc := historyDoc{
		N:  20 * ht.rng.IntN(5),
		S:  []string{"ant", "Bee", "cat"}[ht.rng.IntN(3)],
		In: map[string]string{"k": fmt.Sprint(ht.rng.IntN(1000))},
	}
	if ht.rng.IntN(3) > 0 {
		doc.Opt = fmt.Sprintf("opt%d", ht.rng.IntN(10))
	}
	data, err := json.Marshal(doc)
	require.NoError(t, err)
	v := historyVersion{
		number: int64(len(e.versions)) + 1, changeType: "UPDATED",
		state:      historyStates[ht.rng.IntN(len(historyStates))],
		transition: fmt.Sprintf("transition-%d", ht.rng.IntN(10)),
		doc:        string(data), txID: tx.id,
	}
	if v.number == 1 {
		v.changeType = "CREATED"
	}
	_, err = tx.store.Save(tx.ctx, &spi.Entity{
		Meta: spi.EntityMeta{ID: e.id, ModelRef: e.model, State: v.state, TransitionForLatestSave: v.transition},
		Data: data,
	})
	require.NoError(t, err, "save %s", e.name)
	tx.staged[e] = v
}

func (ht *historyTenant) remove(t *testing.T, tx *historyTx, e *historyEntity) {
	t.Helper()
	require.NoError(t, tx.store.Delete(tx.ctx, e.id), "delete %s", e.name)
	tx.staged[e] = historyVersion{number: int64(len(e.versions)) + 1, changeType: "DELETED", txID: tx.id}
}

// begin begins a transaction. It is rolled back when the test ends, if it is
// still open then.
func (ht *historyTenant) begin(t *testing.T) *historyTx {
	t.Helper()
	txID, txCtx := beginGuarded(t, ht.tm, ht.ctx)
	return &historyTx{ctx: txCtx, store: mustEntityStore(t, ht.h, txCtx), id: txID, staged: map[*historyEntity]historyVersion{}}
}

// inTx runs fn in a transaction, commits it and records what it wrote.
func (ht *historyTenant) inTx(t *testing.T, fn func(*historyTx)) {
	t.Helper()
	tx := ht.begin(t)
	fn(tx)
	require.NoError(t, ht.tm.Commit(tx.ctx, tx.id))
	at, err := ht.tm.GetSubmitTime(ht.ctx, tx.id)
	require.NoError(t, err)
	ht.record(tx, at)
}

// rolledBack runs fn after a savepoint and rolls back to it.
func (ht *historyTenant) rolledBack(t *testing.T, tx *historyTx, fn func()) {
	t.Helper()
	before := map[*historyEntity]historyVersion{}
	for e, v := range tx.staged {
		before[e] = v
	}
	sp, err := ht.tm.Savepoint(tx.ctx, tx.id)
	require.NoError(t, err)
	fn()
	require.NoError(t, ht.tm.RollbackToSavepoint(tx.ctx, tx.id, sp))
	tx.staged = before
}

// record adds the staged versions to the committed ones, dated at.
func (ht *historyTenant) record(tx *historyTx, at time.Time) {
	for e, v := range tx.staged {
		v.at = at
		e.versions = append(e.versions, v)
	}
	ht.commits = append(ht.commits, at)
}

// --- The reference -------------------------------------------------------

// asAt is the entity at the instant, or nil when it is absent then.
func (e *historyEntity) asAt(at time.Time) *spi.Entity {
	for _, v := range slices.Backward(e.versions) {
		if !v.at.After(at) {
			return e.entity(v)
		}
	}
	return nil
}

// current is the entity's latest committed version, or nil when it is absent.
func (e *historyEntity) current() *spi.Entity {
	if e.dead() {
		return nil
	}
	return e.entity(e.versions[len(e.versions)-1])
}

// entity is the entity in version v, or nil when v is a deletion. The creation
// date is the instant of its first version.
func (e *historyEntity) entity(v historyVersion) *spi.Entity {
	if v.deleted() {
		return nil
	}
	created := v.at
	if len(e.versions) > 0 {
		created = e.versions[0].at
	}
	return &spi.Entity{
		Meta: spi.EntityMeta{
			ID: e.id, TenantID: e.tenant, ModelRef: e.model, State: v.state, Version: v.number,
			CreationDate: created, LastModifiedDate: v.at, TransactionID: v.txID, ChangeType: v.changeType,
			TransitionForLatestSave: v.transition,
		},
		Data: []byte(v.doc),
	}
}

// versionProblems compares every entity's version metadata with the record. The
// reference depends on the numbers and dates of the versions.
func (hist *history) versionProblems() []string {
	var problems []string
	for _, ht := range hist.tenants {
		for _, e := range ht.entities {
			got, err := ht.store.GetVersionMetadata(ht.ctx, e.id, spi.VersionMetadataOptions{})
			if errors.Is(err, spi.ErrNotFound) && len(e.versions) == 0 {
				continue
			}
			var gotLines, wantLines []string
			for _, m := range got {
				gotLines = append(gotLines, versionLine(historyVersion{number: m.Version, changeType: m.ChangeType,
					transition: m.Transition, txID: m.TransactionID, at: m.Timestamp}, m.Deleted))
			}
			for _, v := range slices.Backward(e.versions) {
				wantLines = append(wantLines, versionLine(v, v.deleted()))
			}
			if d := historyDifference(gotLines, wantLines, err); d != "" {
				problems = append(problems, fmt.Sprintf("GetVersionMetadata of %s, %s, seed %d: %s", ht.name, e.name, hist.seed, d))
			}
		}
	}
	return problems
}

func versionLine(v historyVersion, deleted bool) string {
	return fmt.Sprintf("v%d %s deleted=%t by %q in %q at %s", v.number, v.changeType, deleted, v.transition, v.txID, historyTime(v.at))
}

func historyTime(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

// --- The views -----------------------------------------------------------

// historyView is one state of one model of one tenant: how to read it, and the
// entities the reads have to find.
type historyView struct {
	where    string
	ctx      spiCtx
	store    spi.EntityStore
	model    spi.ModelRef
	at       *time.Time // nil reads the current state
	txID     string     // the transaction ctx carries, "" for none
	entities []*historyEntity
	rows     []*spi.Entity // in the store's order of entity ids
	idOrder  func(a, b string) int
}

// newView is a view of the entities of model; state gives an entity as the view
// has it, or nil.
func (hist *history) newView(ht *historyTenant, tx *historyTx, model spi.ModelRef, at *time.Time, when string,
	state func(*historyEntity) *spi.Entity) historyView {
	v := historyView{
		where: fmt.Sprintf("%s, model version %s, %s, seed %d", ht.name, model.ModelVersion, when, hist.seed),
		ctx:   tx.ctx, store: tx.store, txID: tx.id, model: model, at: at, idOrder: hist.h.IDOrder,
	}
	for _, e := range ht.entities {
		if e.model != model {
			continue
		}
		v.entities = append(v.entities, e)
		if row := state(e); row != nil {
			v.rows = append(v.rows, row)
		}
	}
	slices.SortFunc(v.rows, func(a, b *spi.Entity) int { return v.idOrder(a.Meta.ID, b.Meta.ID) })
	return v
}

// viewsAsAt are the views at the instants of testHistoryAsAt.
func (hist *history) viewsAsAt(t *testing.T) []historyView {
	t.Helper()
	var views []historyView
	for _, ht := range hist.tenants {
		noTx := &historyTx{ctx: ht.ctx, store: ht.store}
		add := func(at time.Time, when string) {
			for _, model := range historyModels {
				views = append(views, hist.newView(ht, noTx, model, &at, fmt.Sprintf("at %s (%s)", historyTime(at), when),
					func(e *historyEntity) *spi.Entity { return e.asAt(at) }))
			}
		}
		instants := slices.SortedFunc(slices.Values(ht.commits), time.Time.Compare)
		instants = slices.CompactFunc(instants, time.Time.Equal)
		require.NotEmpty(t, instants, "the history is empty")
		add(instants[0].Add(-time.Hour), "before the history")
		for i, at := range instants {
			add(at.Add(-time.Microsecond), fmt.Sprintf("1 microsecond before commit instant %d", i+1))
			add(at, fmt.Sprintf("commit instant %d", i+1))
		}
		add(instants[len(instants)-1].Add(time.Hour), "after the history")
	}
	return views
}

// inTxHistory opens the transaction of testHistoryInTx, makes its writes and
// the commits outside it, and returns the views inside it.
func inTxHistory(t *testing.T, h Harness) (*history, []historyView) {
	t.Helper()
	hist := newHistory(t, h, historyInTxSeed)
	hist.write(t, historySteps)
	ht := hist.tenants[0]

	// The entities the transaction writes: five live ones and three absent.
	reserved := ht.entities[:8]
	for _, e := range reserved {
		e.reserved = true
	}
	live, absent := reserved[:5], reserved[5:]
	ht.inTx(t, func(tx *historyTx) {
		for _, e := range live {
			ht.save(t, tx, e)
		}
		for _, e := range absent {
			if e.live() {
				ht.remove(t, tx, e)
			}
		}
	})
	h.AdvanceClock(time.Millisecond)

	snapshot := map[*historyEntity]*spi.Entity{}
	for _, e := range ht.entities {
		snapshot[e] = e.current()
	}
	tx := ht.begin(t)
	// The snapshot is the transaction's view as of Begin. A store may take it
	// lazily, so the transaction reads before anything else commits.
	_, err := tx.store.Count(tx.ctx, historyModels[0], nil)
	require.NoError(t, err)

	outside := []historyStep{
		{"outside a transaction", 3, (*historyTenant).alone},
		{"several entities", 2, (*historyTenant).together},
		{"recreate", 1, (*historyTenant).recreate},
	}
	hist.write(t, outside)
	ht.save(t, tx, live[0])
	ht.remove(t, tx, live[1])
	ht.remove(t, tx, live[2])
	ht.save(t, tx, live[2])
	ht.save(t, tx, live[3])
	hist.write(t, outside)
	ht.rolledBack(t, tx, func() {
		ht.remove(t, tx, live[3])
		ht.remove(t, tx, live[4])
		ht.save(t, tx, absent[0])
	})
	ht.save(t, tx, absent[1])
	ht.save(t, tx, absent[2])
	ht.remove(t, tx, absent[2])
	hist.write(t, outside)

	var views []historyView
	for _, model := range historyModels {
		views = append(views, hist.newView(ht, tx, model, nil, "inside a transaction with later commits outside it",
			func(e *historyEntity) *spi.Entity {
				if v, ok := tx.staged[e]; ok {
					return e.entity(v)
				}
				return snapshot[e]
			}))
	}
	return hist, views
}

// line is an entity as text, so that two can be compared. Dates are compared
// as instants and documents as JSON values. The dates of a version the
// transaction has staged are provisional, so they are left out, except the
// creation date of an entity that existed before.
func (v historyView) line(e *spi.Entity) string {
	m := e.Meta
	name := m.ID
	if i := slices.IndexFunc(v.entities, func(e *historyEntity) bool { return e.id == m.ID }); i >= 0 {
		name = v.entities[i].name
	}
	created, modified := historyTime(m.CreationDate), historyTime(m.LastModifiedDate)
	if v.txID != "" && m.TransactionID == v.txID {
		modified = "provisional"
		if m.ChangeType == "CREATED" {
			created = "provisional"
		}
	}
	owner := "the tenant"
	if m.TenantID != v.tenant() {
		owner = fmt.Sprintf("another tenant %q", m.TenantID)
	}
	return fmt.Sprintf("%s v%d %s %s [%s by %q in tx %q, created %s, modified %s, model %s/%s of %s]", name, m.Version, m.State,
		historyJSON(e.Data), m.ChangeType, m.TransitionForLatestSave, m.TransactionID, created, modified,
		m.ModelRef.EntityName, m.ModelRef.ModelVersion, owner)
}

func (v historyView) tenant() spi.TenantID { return spi.GetUserContext(v.ctx).Tenant.ID }

func (v historyView) lines(entities []*spi.Entity) []string {
	var out []string
	for _, e := range entities {
		out = append(out, v.line(e))
	}
	return out
}

// historyJSON writes a document with sorted keys and no spaces, so that equal
// values are equal text. Text that is not JSON stays as it is.
func historyJSON(doc []byte) string {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return string(doc)
	}
	out, err := json.Marshal(value)
	if err != nil {
		return string(doc)
	}
	return string(out)
}

// historyDifference describes the first line in which got and want differ, or
// the error of the read, or is "".
func historyDifference(got, want []string, err error) string {
	if err != nil {
		return fmt.Sprintf("the read fails: %v", err)
	}
	line := func(lines []string, i int) string {
		if i < len(lines) {
			return lines[i]
		}
		return "nothing"
	}
	for i := range max(len(got), len(want)) {
		if g, w := line(got, i), line(want, i); g != w {
			return fmt.Sprintf("row %d of %d is\n\t%s\nwant (of %d)\n\t%s", i+1, len(got), g, len(want), w)
		}
	}
	return ""
}

// --- The readers ---------------------------------------------------------

// historyReader compares one read method with the rows of a view.
type historyReader struct {
	name string
	// optional marks the read of the optional interface spi.GroupedAggregator.
	optional bool
	// check calls report for every request it makes, with what differs or "".
	check func(v historyView, report func(request, difference string))
}

func (r historyReader) problems(views []historyView) []string {
	var problems []string
	for _, v := range views {
		r.check(v, func(request, difference string) {
			if difference != "" {
				problems = append(problems, fmt.Sprintf("%s, %s: %s", request, v.where, difference))
			}
		})
	}
	return problems
}

// historyInTxReaders are the reads of a whole model that the contract gives a
// transactional view (see [spi.EntityStore]). GroupedAggregate is not one of
// them: [spi.GroupedAggregator] does not say what it reads inside a
// transaction.
var historyInTxReaders = []historyReader{
	{name: "GetPage", check: checkHistoryPages},
	{name: "Count", check: checkHistoryCount},
	{name: "CountByState", check: checkHistoryCountByState},
	{name: "Iterate", check: checkHistoryIterate},
	{name: "Search", check: checkHistorySearch},
}

// historyAsAtReaders are the reads at an instant.
var historyAsAtReaders = slices.Concat(
	[]historyReader{{name: "GetAsAt", check: checkHistoryGetAsAt}},
	historyInTxReaders,
	[]historyReader{{name: "GroupedAggregate", check: checkHistoryGrouped, optional: true}},
)

// historyFilter is a filter and the same condition in Go.
type historyFilter struct {
	name    string
	filter  spi.Filter
	matches func(*spi.Entity) bool
}

var historyOptEven = regexp.MustCompile(`^opt[02468]$`)

var historyFilters = []historyFilter{
	{"no filter", spi.Filter{}, func(*spi.Entity) bool { return true }},
	{"n >= 40", compareLeaf(spi.FilterGte, "n", json.Number("40"), spi.Integer),
		func(e *spi.Entity) bool { return historyDocOf(e).N >= 40 }},
	{"state OPEN", metaLeaf(spi.FilterEq, "state", "OPEN"),
		func(e *spi.Entity) bool { return e.Meta.State == "OPEN" }},
	// A backend can rarely decide a regular expression in its own query, so
	// it reads the version itself to test it.
	{"opt is even", spi.Filter{Op: spi.FilterMatchesRegex, Source: spi.SourceData, Path: "opt",
		Value: historyOptEven.String(), Declared: []spi.DataType{spi.String}},
		func(e *spi.Entity) bool { return historyOptEven.MatchString(historyDocOf(e).Opt) }},
}

var historyByN = []spi.OrderSpec{{Source: spi.SourceData, Path: "n", Kind: spi.OrderNumeric, Desc: true}}

func historyDocOf(e *spi.Entity) historyDoc {
	var doc historyDoc
	if err := json.Unmarshal(e.Data, &doc); err != nil {
		panic(fmt.Sprintf("spitest: a document of the history: %v", err))
	}
	return doc
}

// matching are the rows that f selects, in the store's order of entity ids.
func (v historyView) matching(f historyFilter) []*spi.Entity {
	var out []*spi.Entity
	for _, e := range v.rows {
		if f.matches(e) {
			out = append(out, e)
		}
	}
	return out
}

func checkHistoryGetAsAt(v historyView, report func(string, string)) {
	for _, e := range v.entities {
		var got, want []string
		if i := slices.IndexFunc(v.rows, func(row *spi.Entity) bool { return row.Meta.ID == e.id }); i >= 0 {
			want = v.lines(v.rows[i : i+1])
		}
		entity, err := v.store.GetAsAt(v.ctx, e.id, *v.at)
		switch {
		case errors.Is(err, spi.ErrNotFound):
			err = nil
		case err == nil:
			got = v.lines([]*spi.Entity{entity})
		}
		report("GetAsAt "+e.name, historyDifference(got, want, err))
	}
}

// checkHistoryPages reads page after page until one is empty, and compares
// what each page holds.
func checkHistoryPages(v historyView, report func(string, string)) {
	var got, want []string
	for i, line := range v.lines(v.rows) {
		want = append(want, fmt.Sprintf("page %d: %s", i/historyPageSize+1, line))
	}
	var err error
	for page := 1; page <= historyLimit; page++ {
		var entities []*spi.Entity
		entities, err = v.store.GetPage(v.ctx, v.model, historyPageSize, (page-1)*historyPageSize, v.at)
		if err != nil || len(entities) == 0 {
			break
		}
		for _, line := range v.lines(entities) {
			got = append(got, fmt.Sprintf("page %d: %s", page, line))
		}
	}
	report("GetPage", historyDifference(got, want, err))
}

func checkHistoryCount(v historyView, report func(string, string)) {
	n, err := v.store.Count(v.ctx, v.model, v.at)
	report("Count", historyDifference([]string{fmt.Sprint(n)}, []string{fmt.Sprint(len(v.rows))}, err))
}

func checkHistoryCountByState(v historyView, report func(string, string)) {
	lines := func(counts map[string]int64) []string {
		var out []string
		for state, n := range counts {
			out = append(out, fmt.Sprintf("%s: %d", state, n))
		}
		slices.Sort(out)
		return out
	}
	for _, states := range [][]string{nil, {"NEW", "OPEN"}} {
		want := map[string]int64{}
		for _, e := range v.rows {
			if states == nil || slices.Contains(states, e.Meta.State) {
				want[e.Meta.State]++
			}
		}
		got, err := v.store.CountByState(v.ctx, v.model, states, v.at)
		report(fmt.Sprintf("CountByState of %v", states), historyDifference(lines(got), lines(want), err))
	}
}

// checkHistoryIterate sorts both sides: without an order, the order in which
// Iterate yields is not specified.
func checkHistoryIterate(v historyView, report func(string, string)) {
	for _, f := range historyFilters {
		got, err := func() ([]string, error) {
			it, err := v.store.Iterate(v.ctx, v.model, f.filter, spi.IterateOptions{PointInTime: v.at})
			if err != nil {
				return nil, err
			}
			defer func() { _ = it.Close() }()
			var out []string
			for it.Next() {
				out = append(out, v.line(it.Entity()))
			}
			return out, it.Err()
		}()
		want := v.lines(v.matching(f))
		slices.Sort(got)
		slices.Sort(want)
		report("Iterate, "+f.name, historyDifference(got, want, err))
	}
}

// checkHistorySearch searches with every filter: by entity id with a limit
// above the result, by a data field with a limit equal to it, and with a limit
// one below it, which is refused.
func checkHistorySearch(v historyView, report func(string, string)) {
	search := func(f historyFilter, order []spi.OrderSpec, limit int) ([]*spi.Entity, error) {
		return v.store.Search(v.ctx, f.filter, spi.SearchOptions{
			ModelName: v.model.EntityName, ModelVersion: v.model.ModelVersion,
			PointInTime: v.at, Limit: limit, OrderBy: order,
		})
	}
	for _, f := range historyFilters {
		want := v.matching(f)
		got, err := search(f, nil, historyLimit)
		report("Search, "+f.name, historyDifference(v.lines(got), v.lines(want), err))

		// The sort is stable, so entities with one value of n stay in the
		// store's order of ids.
		byN := slices.Clone(want)
		slices.SortStableFunc(byN, func(a, b *spi.Entity) int { return historyDocOf(b).N - historyDocOf(a).N })
		got, err = search(f, historyByN, max(len(want), 1))
		report("Search at its limit, "+f.name+", sorted by n", historyDifference(v.lines(got), v.lines(byN), err))

		if len(want) < 2 {
			continue
		}
		for _, order := range [][]spi.OrderSpec{nil, historyByN} {
			got, err = search(f, order, len(want)-1)
			if !errors.Is(err, spi.ErrSearchResultLimitExceeded) {
				report("Search with a limit one below the result, "+f.name,
					fmt.Sprintf("%d rows and error %v, want ErrSearchResultLimitExceeded", len(got), err))
			}
		}
	}
}

// checkHistoryGrouped groups by the state and by a data field, with the sum of
// n. A store may decline any request.
func checkHistoryGrouped(v historyView, report func(string, string)) {
	aggregator := v.store.(spi.GroupedAggregator)
	for _, by := range []struct {
		name string
		expr spi.GroupExpr
		key  func(*spi.Entity) string
	}{
		{"state", spi.GroupExpr{Kind: spi.GroupExprState}, func(e *spi.Entity) string { return e.Meta.State }},
		{"s", spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: "s", Declared: []spi.DataType{spi.String}},
			func(e *spi.Entity) string { return historyDocOf(e).S }},
	} {
		for _, f := range historyFilters {
			counts, sums := map[string]int64{}, map[string]float64{}
			for _, e := range v.matching(f) {
				counts[by.key(e)]++
				sums[by.key(e)] += float64(historyDocOf(e).N)
			}
			var got, want []string
			for key, n := range counts {
				want = append(want, fmt.Sprintf("%v: %d, sum %v", []any{key}, n, sums[key]))
			}
			buckets, err := aggregator.GroupedAggregate(v.ctx, v.model, []spi.GroupExpr{by.expr}, f.filter,
				spi.GroupedAggregationsOptions{PointInTime: v.at, MaxBuckets: historyLimit,
					Aggregations: []spi.AggregateExpr{{Op: spi.AggSum, Field: "n", Alias: "sum"}}})
			if errors.Is(err, spi.ErrAggregationNotPushdownable) {
				continue
			}
			for _, b := range buckets {
				got = append(got, fmt.Sprintf("%v: %d, sum %v", bucketKey(b), b.Count, b.Aggregations["sum"]))
			}
			slices.Sort(got)
			slices.Sort(want)
			report("GroupedAggregate by "+by.name+", "+f.name, historyDifference(got, want, err))
		}
	}
}
