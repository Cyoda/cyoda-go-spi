package spitest

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// sort_soundness.go holds a backend's sort to the kernel's ([spi.LessByOrder])
// over stored values of every kind at once, under every ordering class: the
// numbers at the edges of their sort value, the dates and times of each type
// in several spellings, text, booleans, null and absent values.

// SortHarness is what [SortSoundness] needs from a storage plugin.
type SortHarness struct {
	Factory spi.StoreFactory
	Ctx     context.Context // carries the tenant
	// InTx also runs every order inside a transaction that has written new
	// values, changed one and deleted one: a backend may order a
	// transaction's own writes apart from the committed rows and merge the
	// two.
	InTx bool
}

// sortLimit is above the number of rows SortSoundness stores.
const sortLimit = 10_000

// sortPaths are the paths every value is stored at.
var sortPaths = []string{"v", "in.v"}

// sortValues are the stored values of the sort corpus as raw JSON, each once;
// "" stands for an absent field.
func sortValues() []string {
	values := slices.Concat(mixedValues, storedSortNumbers, storedOthers, []string{`"NaN"`, `"Infinity"`})
	for _, s := range storedTexts {
		values = append(values, quoteJSON(s))
	}
	for _, typ := range storedTemporals {
		for _, s := range typ.texts {
			values = append(values, quoteJSON(s))
		}
	}
	slices.Sort(values)
	return slices.Compact(values)
}

// sortTxValues are the values a transaction writes in SortSoundness: the
// numbers at the edges of their sort value, and a value of every other kind.
var sortTxValues = []string{
	"1e400", "-1e400", "1e-400", "-0", "167296.634425856245799", "123456789012345678901", longLiteral,
	`"abc"`, `"NaN"`, `"2024-01-01T00:00:00Z"`, `"2024-01-01T01:00:00+01:00"`, `"2024-01-01"`, `"10:00"`, `"2024"`,
	"true", "null", "",
}

// sortOrders are the orders SortSoundness runs, each in both directions: every
// ordering class at each of sortPaths, a date class once per date or time type.
func sortOrders() [][]spi.OrderSpec {
	var out [][]spi.OrderSpec
	for _, path := range sortPaths {
		for _, desc := range []bool{false, true} {
			spec := spi.OrderSpec{Source: spi.SourceData, Path: path, Desc: desc}
			for _, kind := range []spi.OrderKind{spi.OrderText, spi.OrderNumeric, spi.OrderBool} {
				spec.Kind = kind
				out = append(out, []spi.OrderSpec{spec})
			}
			for _, typ := range temporalTypes {
				spec.Kind, spec.Type = spi.OrderTemporal, typ
				out = append(out, []spi.OrderSpec{spec})
			}
		}
	}
	return out
}

// SortSoundness checks a backend's sort against the kernel's. It stores the
// sort corpus in a model of its own, sorts it with Search under every ordering
// class (text, numeric, boolean, and a date class for each date or time type),
// in both directions, with a limit above the number of rows and with a limit
// equal to it, and compares each answer with [spi.LessByOrder] over the same
// rows. Rows that tie under the order may come in any order: a backend breaks
// the tie by its own order of entity ids. With h.InTx it does the same inside a
// transaction that has written, changed and deleted rows.
func SortSoundness(t *testing.T, h SortHarness) {
	t.Helper()
	require.NotNil(t, h.Factory, "SortHarness.Factory must be set")
	require.NotNil(t, h.Ctx, "SortHarness.Ctx must be set")

	model := spi.ModelRef{EntityName: "sort-" + newID(), ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, h.Ctx, model)
	values := sortValues()
	ids := make(map[string]string, len(values)) // value → id
	withTx(t, Harness{Factory: h.Factory}, h.Ctx, func(txCtx spiCtx) {
		store, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for _, v := range values {
			ids[v] = saveSortValue(t, txCtx, store, model, newID(), v)
		}
	})

	t.Run("Committed", func(t *testing.T) {
		store, err := h.Factory.EntityStore(h.Ctx)
		require.NoError(t, err)
		for _, p := range sortProblems(t, h.Ctx, store, model, len(values)) {
			t.Error(p)
		}
	})
	if !h.InTx {
		return
	}
	t.Run("InTransaction", func(t *testing.T) {
		tm, err := h.Factory.TransactionManager(h.Ctx)
		require.NoError(t, err)
		_, txCtx := beginGuarded(t, tm, h.Ctx)
		store, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for _, v := range sortTxValues {
			saveSortValue(t, txCtx, store, model, newID(), v)
		}
		saveSortValue(t, txCtx, store, model, ids["5"], `"0.5"`)
		require.NoError(t, store.Delete(txCtx, ids[`"abc"`]))
		for _, p := range sortProblems(t, txCtx, store, model, len(values)+len(sortTxValues)-1) {
			t.Error(p)
		}
	})
}

// saveSortValue saves raw at every path of sortPaths, or an entity without
// them when raw is "", and returns the id.
func saveSortValue(t *testing.T, ctx context.Context, store spi.EntityStore, model spi.ModelRef, id, raw string) string {
	t.Helper()
	data := `{}`
	if raw != "" {
		data = fmt.Sprintf(`{"v":%s,"in":{"v":%s}}`, raw, raw)
	}
	_, err := store.Save(ctx, &spi.Entity{Meta: spi.EntityMeta{ID: id, ModelRef: model, State: "available"}, Data: []byte(data)})
	require.NoError(t, err, "save %s", abbreviate(raw))
	return id
}

// sortProblems runs every order of sortOrders with Search, with a limit above
// the rows and with one equal to them, and returns what is wrong with each
// answer. The store has to hold rows entities of model.
func sortProblems(t *testing.T, ctx context.Context, store spi.EntityStore, model spi.ModelRef, rows int) []string {
	t.Helper()
	all, err := store.GetPage(ctx, model, sortLimit, 0, nil)
	require.NoError(t, err)
	require.Len(t, all, rows, "the store holds another number of entities than were written")

	var problems []string
	for _, order := range sortOrders() {
		for _, limit := range []int{sortLimit, len(all)} {
			got, err := store.Search(ctx, spi.Filter{}, spi.SearchOptions{
				ModelName: model.EntityName, ModelVersion: model.ModelVersion, Limit: limit, OrderBy: order})
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s, limit %d: %v", describeOrder(order), limit, err))
				continue
			}
			if p := sortProblem(got, all, order); p != "" {
				problems = append(problems, fmt.Sprintf("%s, limit %d: %s", describeOrder(order), limit, p))
			}
		}
	}
	return problems
}

// sortProblem is "" when got holds each entity of all once, in an order that
// [spi.LessByOrder] allows: no entity comes after one that the order puts
// behind it. Entities that tie under the order may come in any order.
func sortProblem(got, all []*spi.Entity, order []spi.OrderSpec) string {
	if len(got) != len(all) {
		return fmt.Sprintf("there are %d entities, want %d", len(got), len(all))
	}
	want := make(map[string]bool, len(all))
	for _, e := range all {
		want[e.Meta.ID] = true
	}
	for _, e := range got {
		if !want[e.Meta.ID] {
			return fmt.Sprintf("%s is returned twice or is not among the stored entities", showSortEntity(e))
		}
		delete(want, e.Meta.ID)
	}
	for i := 1; i < len(got); i++ {
		if keyLess(got[i], got[i-1], order) {
			return fmt.Sprintf("at %d there is %s, after %s, which the kernel puts behind it",
				i, showSortEntity(got[i]), showSortEntity(got[i-1]))
		}
	}
	return ""
}

// keyLess reports whether a sorts before b under the keys of order alone,
// without the entity id that breaks a tie.
func keyLess(a, b *spi.Entity, order []spi.OrderSpec) bool {
	x, y := *a, *b
	x.Meta.ID, y.Meta.ID = "", ""
	return spi.LessByOrder(&x, &y, order)
}

func showSortEntity(e *spi.Entity) string {
	return fmt.Sprintf("%s (%s)", abbreviate(string(e.Data)), e.Meta.ID)
}

var orderKindNames = map[spi.OrderKind]string{
	spi.OrderText: "text", spi.OrderNumeric: "numeric", spi.OrderBool: "boolean", spi.OrderTemporal: "date",
}

func describeOrder(order []spi.OrderSpec) string {
	s := order[0]
	class := orderKindNames[s.Kind]
	if s.Kind == spi.OrderTemporal {
		class = s.Type.String()
	}
	direction := "ascending"
	if s.Desc {
		direction = "descending"
	}
	return fmt.Sprintf("%s by %s, %s", s.Path, class, direction)
}
