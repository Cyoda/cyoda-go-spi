package spitest

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	spi "github.com/cyoda/cyoda-go-spi"
)

// TestSortSoundness_Stub runs SortSoundness against sortStubFactory, a minimal
// store that sorts as the kernel does, so the suite itself is exercised in
// this module.
func TestSortSoundness_Stub(t *testing.T) {
	t.Parallel()
	SortSoundness(t, SortHarness{Factory: newSortStub(nil), Ctx: tenantContext(defaultNewTenant()), InTx: true})
}

// A store that reads every present value with gjson's own conversion, as a
// number under a numeric sort (a string by Go's float grammar, a boolean as 0
// or 1) or as a boolean under a boolean sort (the string "true" as true), is
// caught under that class only: the values of another kind come after the
// class's own, grouped by kind.
func TestSortSoundness_FindsAWrongOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind  spi.OrderKind
		class string
		key   func(gjson.Result) float64
	}{
		{spi.OrderNumeric, "numeric", gjson.Result.Float},
		{spi.OrderBool, "boolean", func(r gjson.Result) float64 {
			if r.Bool() {
				return 1
			}
			return 0
		}},
	} {
		t.Run(tc.class, func(t *testing.T) {
			t.Parallel()
			gjsonOrder := func(a, b *spi.Entity, order []spi.OrderSpec) int {
				if order[0].Kind != tc.kind {
					return 0
				}
				x, y := gjson.GetBytes(a.Data, order[0].Path), gjson.GetBytes(b.Data, order[0].Path)
				if !x.Exists() || x.Type == gjson.Null || !y.Exists() || y.Type == gjson.Null {
					return 0 // the kernel's rule for absent values
				}
				fx, fy := tc.key(x), tc.key(y)
				if order[0].Desc {
					fx, fy = fy, fx
				}
				switch {
				case fx < fy:
					return -1
				case fx > fy:
					return 1
				}
				return 0
			}
			h := SortHarness{Factory: newSortStub(gjsonOrder), Ctx: tenantContext(defaultNewTenant())}
			model := spi.ModelRef{EntityName: "sort-wrong", ModelVersion: "1"}
			EnsureLockedModel(t, h.Factory, h.Ctx, model)
			store, err := h.Factory.EntityStore(h.Ctx)
			require.NoError(t, err)
			// The long literals, which cost each comparison a read of 100,000
			// digits, are not needed to tell the two orders apart.
			values := slices.DeleteFunc(sortValues(), func(v string) bool { return len(v) > 2000 })
			for _, v := range values {
				saveSortValue(t, h.Ctx, store, model, uuid.NewString(), v)
			}

			problems := sortProblems(t, h.Ctx, store, model, len(values))
			require.NotEmpty(t, problems, "a %s order by gjson's reading is not found", tc.class)
			for _, p := range problems {
				require.Contains(t, p, "by "+tc.class, "only the %s order is wrong: %s", tc.class, p)
			}
		})
	}
}

func TestSortProblem(t *testing.T) {
	asc := []spi.OrderSpec{{Source: spi.SourceData, Path: "v", Kind: spi.OrderNumeric}}
	ent := func(id, data string) *spi.Entity {
		return &spi.Entity{Meta: spi.EntityMeta{ID: id}, Data: []byte(data)}
	}
	one, five, fiveAgain := ent("a", `{"v":1}`), ent("b", `{"v":5}`), ent("c", `{"v":5.0}`)
	all := []*spi.Entity{one, five, fiveAgain}

	require.Empty(t, sortProblem([]*spi.Entity{one, five, fiveAgain}, all, asc))
	require.Empty(t, sortProblem([]*spi.Entity{one, fiveAgain, five}, all, asc), "a tie may come in either order")
	require.Contains(t, sortProblem([]*spi.Entity{five, one, fiveAgain}, all, asc), "at 1 there is")
	require.Contains(t, sortProblem([]*spi.Entity{one, five}, all, asc), "there are 2 entities, want 3")
	require.Contains(t, sortProblem([]*spi.Entity{one, five, five}, all, asc), "returned twice")
}

// The corpus reaches every class: numbers at each threshold of their sort
// value, values of every other JSON kind, and for each date or time type values of
// the type, and for each type with a time of day two spellings of one value.
// A year, a year and month and a date have one spelling each.
func TestSortCorpus_ReachesEveryClass(t *testing.T) {
	values := sortValues()
	sortValuesOf := map[float64]bool{}
	numbers, others := 0, 0
	for _, v := range values {
		if x, ok := spi.NumberSortValue(v); ok {
			numbers++
			sortValuesOf[x] = true
		} else if v != "" && v != "null" {
			others++
		}
	}
	require.Greater(t, numbers, 30)
	require.Greater(t, others, 100)
	// Every class meets values of every other JSON kind.
	kinds := map[gjson.Type]int{}
	for _, v := range values {
		kinds[gjson.Parse(v).Type]++
	}
	for _, k := range []gjson.Type{gjson.Number, gjson.String, gjson.True, gjson.False, gjson.JSON, gjson.Null} {
		require.Greater(t, kinds[k], 0, "no stored value of the JSON kind %s", k)
	}
	for _, x := range []float64{math.Inf(1), math.Inf(-1), math.MaxFloat64, -math.MaxFloat64, 5e-324, -5e-324, 0, 2.5, -2.5} {
		require.True(t, sortValuesOf[x], "no stored number has the sort value %v", x)
	}

	for _, typ := range temporalTypes {
		instants := map[int64]int{}
		dates := 0
		for _, v := range values {
			var s string
			if !strings.HasPrefix(v, `"`) || json.Unmarshal([]byte(v), &s) != nil {
				continue
			}
			if tv, ok := spi.ParseTemporalSubtype(s, typ); ok {
				dates++
				instants[tv.At().UnixNano()]++
			}
		}
		require.Greater(t, dates, 5, "too few values are a %s", typ)
		if typ == spi.Year || typ == spi.YearMonth || typ == spi.LocalDate {
			continue
		}
		require.True(t, slices.ContainsFunc(slices.Collect(maps.Values(instants)), func(n int) bool { return n > 1 }),
			"no two spellings of one %s", typ)
	}
}

// --- The stub -----------------------------------------------------------

// sortStubFactory is a StoreFactory holding entities in memory, with
// transactions that buffer their writes. Search sorts by misorder when it is
// set and by spi.LessByOrder otherwise. It implements only what SortSoundness
// calls; any other method panics on the nil embedded interface.
type sortStubFactory struct {
	spi.StoreFactory
	misorder func(a, b *spi.Entity, order []spi.OrderSpec) int

	mu       sync.Mutex
	entities map[spi.TenantID]map[string]*spi.Entity
	models   map[spi.TenantID]map[spi.ModelRef]*spi.ModelDescriptor
}

func newSortStub(misorder func(a, b *spi.Entity, order []spi.OrderSpec) int) *sortStubFactory {
	return &sortStubFactory{
		misorder: misorder,
		entities: map[spi.TenantID]map[string]*spi.Entity{},
		models:   map[spi.TenantID]map[spi.ModelRef]*spi.ModelDescriptor{},
	}
}

// sortStubTx is a transaction's buffered writes; a nil entity is a delete.
type sortStubTx struct {
	writes map[string]*spi.Entity
}

type sortStubTxKey struct{}

func sortStubTxOf(ctx context.Context) *sortStubTx {
	tx, _ := ctx.Value(sortStubTxKey{}).(*sortStubTx)
	return tx
}

func (f *sortStubFactory) EntityStore(context.Context) (spi.EntityStore, error) {
	return &sortStubEntities{f: f}, nil
}

func (f *sortStubFactory) ModelStore(context.Context) (spi.ModelStore, error) {
	return &sortStubModels{f: f}, nil
}

func (f *sortStubFactory) TransactionManager(context.Context) (spi.TransactionManager, error) {
	return sortStubTM{f: f}, nil
}

type sortStubTM struct {
	spi.TransactionManager
	f *sortStubFactory
}

func (sortStubTM) Begin(ctx context.Context) (string, context.Context, error) {
	return "tx", context.WithValue(ctx, sortStubTxKey{}, &sortStubTx{writes: map[string]*spi.Entity{}}), nil
}

func (m sortStubTM) Commit(ctx context.Context, _ string) error {
	tx := sortStubTxOf(ctx)
	m.f.mu.Lock()
	defer m.f.mu.Unlock()
	tenant := stubTenant(ctx)
	if m.f.entities[tenant] == nil {
		m.f.entities[tenant] = map[string]*spi.Entity{}
	}
	for id, e := range tx.writes {
		if e == nil {
			delete(m.f.entities[tenant], id)
		} else {
			m.f.entities[tenant][id] = e
		}
	}
	tx.writes = map[string]*spi.Entity{}
	return nil
}

func (sortStubTM) Rollback(ctx context.Context, _ string) error {
	sortStubTxOf(ctx).writes = map[string]*spi.Entity{}
	return nil
}

type sortStubEntities struct {
	spi.EntityStore
	f *sortStubFactory
}

func (s *sortStubEntities) Save(ctx context.Context, e *spi.Entity) (int64, error) {
	c := *e
	c.Data = slices.Clone(e.Data)
	if tx := sortStubTxOf(ctx); tx != nil {
		tx.writes[e.Meta.ID] = &c
		return 1, nil
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	tenant := stubTenant(ctx)
	if s.f.entities[tenant] == nil {
		s.f.entities[tenant] = map[string]*spi.Entity{}
	}
	s.f.entities[tenant][e.Meta.ID] = &c
	return 1, nil
}

func (s *sortStubEntities) Delete(ctx context.Context, id string) error {
	if tx := sortStubTxOf(ctx); tx != nil {
		tx.writes[id] = nil
		return nil
	}
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	delete(s.f.entities[stubTenant(ctx)], id)
	return nil
}

// view is the entities of model that ctx sees, in id order.
func (s *sortStubEntities) view(ctx context.Context, model spi.ModelRef) []*spi.Entity {
	seen := map[string]*spi.Entity{}
	func() {
		s.f.mu.Lock()
		defer s.f.mu.Unlock()
		for id, e := range s.f.entities[stubTenant(ctx)] {
			seen[id] = e
		}
	}()
	if tx := sortStubTxOf(ctx); tx != nil {
		for id, e := range tx.writes {
			seen[id] = e
		}
	}
	var out []*spi.Entity
	for _, e := range seen {
		if e != nil && e.Meta.ModelRef == model {
			c := *e
			out = append(out, &c)
		}
	}
	slices.SortFunc(out, func(a, b *spi.Entity) int { return strings.Compare(a.Meta.ID, b.Meta.ID) })
	return out
}

func (s *sortStubEntities) GetPage(ctx context.Context, model spi.ModelRef, limit, offset int, _ *time.Time) ([]*spi.Entity, error) {
	all := s.view(ctx, model)
	return all[min(offset, len(all)):min(offset+limit, len(all))], nil
}

func (s *sortStubEntities) Search(ctx context.Context, _ spi.Filter, opts spi.SearchOptions) ([]*spi.Entity, error) {
	if opts.Limit <= 0 {
		return nil, errors.New("sort stub: Limit must be at least 1")
	}
	out := s.view(ctx, spi.ModelRef{EntityName: opts.ModelName, ModelVersion: opts.ModelVersion})
	if len(out) > opts.Limit {
		return nil, spi.ErrSearchResultLimitExceeded
	}
	slices.SortFunc(out, func(a, b *spi.Entity) int {
		if s.f.misorder != nil {
			if c := s.f.misorder(a, b, opts.OrderBy); c != 0 {
				return c
			}
		}
		switch {
		case spi.LessByOrder(a, b, opts.OrderBy):
			return -1
		case spi.LessByOrder(b, a, opts.OrderBy):
			return 1
		}
		return 0
	})
	return out, nil
}

type sortStubModels struct {
	spi.ModelStore
	f *sortStubFactory
}

func (s *sortStubModels) Get(ctx context.Context, ref spi.ModelRef) (*spi.ModelDescriptor, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if d, ok := s.f.models[stubTenant(ctx)][ref]; ok {
		return d, nil
	}
	return nil, spi.ErrNotFound
}

func (s *sortStubModels) Save(ctx context.Context, d *spi.ModelDescriptor) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	tenant := stubTenant(ctx)
	if s.f.models[tenant] == nil {
		s.f.models[tenant] = map[spi.ModelRef]*spi.ModelDescriptor{}
	}
	c := *d
	s.f.models[tenant][d.Ref] = &c
	return nil
}

func (s *sortStubModels) Lock(ctx context.Context, ref spi.ModelRef) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.models[stubTenant(ctx)][ref].State = spi.ModelLocked
	return nil
}
