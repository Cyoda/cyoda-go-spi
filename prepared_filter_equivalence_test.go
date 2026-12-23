package spi

// The merge gate for the prepare/execute split.
//
// frozenMatchFilter below is a verbatim copy of the pre-split evaluator —
// the tree walk, the leaf evaluation and its fast path — taken before any of
// it was deleted. It is a COPY on purpose: it must keep
// answering the old way after the originals are gone, or the gate stops
// guarding anything the moment the deletion lands.
//
// What is frozen: the tree walk, the stored-value resolution, the fused
// expand-and-evaluate call, and the fast path — everything this change
// deleted from the live tree. Do not make this delegate to Prepare/Match;
// that would make the gate compare live code to itself.
//
// What is deliberately NOT frozen: ExpandLeaf and EvalLeaf, plus the shared
// helpers (metaGjsonResult, cmpResult, ParseDecimal) below it in the call
// graph. Both the frozen side and Prepare
// call the same live copies of these — freezing them would mean freezing the
// ~500-line kernel this change does not touch.
//
// What the agreement proves: the hoist. The frozen side calls ExpandLeaf once
// per row; Prepare calls it once per query. If the two still answer alike
// across the corpus, the hoist changed no answers. It does NOT guard the
// kernel itself — a change to ExpandLeaf or EvalLeaf moves both sides
// identically and this gate stays green regardless.
//
// Exception: frozenEvalLeafFast (single-declared-type String/UnboundDecimal,
// the six comparable ops) bypasses ExpandLeaf/EvalLeaf entirely, so it does
// NOT move automatically with a kernel change — it is a second, hand-rolled
// reimplementation of the same "stored value has no candidate" case, and it
// must be kept answering the SAME thing the kernel now does (polarity for a
// present value of another type, or one no declared type admits) or this
// file stops proving the fast path and the kernel ever agreed. It calls frozenIsNegativeOp, a second,
// independently-maintained copy of isNegativeOp's switch — not the live
// isNegativeOp — so a bug in isNegativeOp itself cannot move both sides of
// the gate together and hide behind a green run.

import (
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"
)

// --- frozen reference ------------------------------------------------------

func frozenMatchFilter(f Filter, data []byte, meta EntityMeta) bool {
	if f.Op == "" {
		return true
	}
	return frozenEvalFilter(f, data, meta)
}

func frozenEvalFilter(f Filter, data []byte, meta EntityMeta) bool {
	switch f.Op {
	case FilterAnd:
		for _, c := range f.Children {
			if !frozenEvalFilter(c, data, meta) {
				return false
			}
		}
		return true
	case FilterOr:
		for _, c := range f.Children {
			if frozenEvalFilter(c, data, meta) {
				return true
			}
		}
		return false
	}
	return frozenEvalLeafFilter(f, data, meta)
}

func frozenEvalLeafFilter(f Filter, data []byte, meta EntityMeta) bool {
	stored := frozenStoredResult(f, data, meta)
	matched, err := frozenEvalLeafOperand(f.Op, f.Value, f.Values, f.Declared, stored)
	return matched && err == nil
}

func frozenStoredResult(f Filter, data []byte, meta EntityMeta) gjson.Result {
	if f.Source == SourceMeta {
		r, _ := metaGjsonResult(f.Path, meta)
		return r
	}
	return gjson.GetBytes(data, f.Path)
}

func frozenEvalLeafOperand(op FilterOp, operand any, values []any, declared []DataType, stored gjson.Result) (bool, error) {
	if matched, handled := frozenEvalLeafFast(op, operand, declared, stored); handled {
		return matched, nil
	}
	exp, err := ExpandLeaf(op, operand, values, declared)
	if err != nil {
		return false, err
	}
	return EvalLeaf(exp, stored), nil
}

// frozenIsNegativeOp is a verbatim, INDEPENDENTLY maintained copy of
// isNegativeOp's switch (eval_leaf.go). frozenEvalLeafFast calls this, never
// the live isNegativeOp: if it called the live function, a bug introduced
// into isNegativeOp itself would move both sides of the equivalence gate
// identically and TestPrepare_EquivalentToFrozenMatchFilter would stay green
// while catching nothing — exactly the divergence-blindness this whole file
// exists to avoid (see the file header). Keep this list in sync BY HAND with
// isNegativeOp; letting them drift apart defeats the point just as much as
// sharing the function would.
func frozenIsNegativeOp(op FilterOp) bool {
	switch op {
	case FilterNe, FilterINe,
		FilterNotContains, FilterINotContains,
		FilterNotStartsWith, FilterINotStartsWith,
		FilterNotEndsWith, FilterINotEndsWith:
		return true
	}
	return false
}

func frozenEvalLeafFast(op FilterOp, operand any, declared []DataType, stored gjson.Result) (matched, handled bool) {
	if len(declared) != 1 {
		return false, false
	}
	switch op {
	case FilterEq, FilterNe, FilterGt, FilterGte, FilterLt, FilterLte:
	default:
		return false, false
	}
	nullish := !stored.Exists() || stored.Type == gjson.Null

	switch declared[0] {
	case String:
		text, ok := operand.(string)
		if !ok {
			return false, false
		}
		if nullish {
			return false, true
		}
		if stored.Type != gjson.String {
			// No candidate: a present value of another type — same
			// unsatisfiable-comparison rule EvalLeaf/evalCompare applies:
			// answer by operator polarity, not unconditionally false.
			return frozenIsNegativeOp(op), true
		}
		return cmpResult(strings.Compare(stored.String(), text), op), true

	case UnboundDecimal:
		number, ok := operand.(json.Number)
		if !ok {
			return false, false
		}
		opDec, err := ParseDecimal(number.String())
		if err != nil {
			return false, false
		}
		if nullish {
			return false, true
		}
		if stored.Type != gjson.Number {
			// Genuine type-family mismatch — follows polarity.
			return frozenIsNegativeOp(op), true
		}
		storedDec, err := ParseDecimal(stored.Raw)
		if err != nil {
			// A number no declared type admits is a present value of no
			// type: it follows polarity, as in evalCompare.
			return frozenIsNegativeOp(op), true
		}
		return cmpResult(storedDec.Cmp(opDec), op), true
	}
	return false, false
}

// --- generated corpus ------------------------------------------------------

// The generator emits only WELL-FORMED filters — the shapes ConditionToFilter
// actually produces. Spec §5's changed cases are malformed by construction and
// are covered by hand-written tables elsewhere (Tasks 9 and 14), not here.

var genOps = []FilterOp{
	FilterEq, FilterNe, FilterGt, FilterGte, FilterLt, FilterLte,
	FilterContains, FilterStartsWith, FilterEndsWith, FilterLike, FilterMatchesRegex,
	FilterNotContains, FilterNotStartsWith, FilterNotEndsWith,
	FilterIEq, FilterINe, FilterIContains, FilterINotContains,
	FilterIStartsWith, FilterINotStartsWith, FilterIEndsWith, FilterINotEndsWith,
	FilterIsNull, FilterNotNull,
	FilterBetween, FilterBetweenInclusive,
}

var genDeclared = [][]DataType{
	{String},
	{Integer},
	{Long},
	{UnboundDecimal},
	{Double},
	{Boolean},
	{UUIDType},
	{ZonedDateTime},
	{LocalDate},
	{Integer, String},
	{Double, Integer},
	{ZonedDateTime, String},
	nil,
}

var genDataPaths = []string{"name", "qty", "price", "flag", "uid", "when", "missing", "nested.inner"}

var genMetaPaths = []string{"state", "id", "creationDate", "lastUpdateTime", "transactionId", "transitionForLatestSave"}

// genOperands carry their JSON kind: a json.Number is a number, a bool a
// boolean, and a string text — "30" and "true" are text, not a number or a
// boolean.
var genOperands = []any{
	"Alice", "alice", "ALICE", "Bob", "", "A%", "A.*", "a.*e", "%ice",
	json.Number("30"), json.Number("30.0"), json.Number("12.78"), json.Number("-5"), json.Number("0"),
	json.Number("9223372036854775807"), json.Number("1e3"),
	"30", "12.78",
	true, false, "true",
	"6ba7b810-9dad-11d1-80b4-00c04fd430c8",
	"2024-01-01T00:00:00Z", "2024-06-01", "2024", "2024-01-01T00:00:00+02:00",
	"não", "日本", "\\%literal",
}

var genDocs = []string{
	`{"name":"Alice","qty":30,"price":12.78,"flag":true,"uid":"6ba7b810-9dad-11d1-80b4-00c04fd430c8","when":"2024-01-01T00:00:00Z","nested":{"inner":"deep"}}`,
	`{"name":"alice","qty":31,"price":-5,"flag":false,"when":"2024-06-01"}`,
	`{"name":"","qty":0,"price":0.0,"when":"2024"}`,
	`{"name":"não","qty":9223372036854775807,"when":"2024-01-01T00:00:00+02:00"}`,
	`{"name":null,"qty":null}`,
	`{}`,
	`{"name":30,"qty":"30"}`,
	`{"name":["Alice","Bob"],"qty":[1,2]}`,
}

// genOperandsOfType are operands that have the type on a field declaring it,
// so that most generated leaves are admitted and compared. The numeric types
// share one pool.
var genOperandsOfType = map[DataType][]any{
	String: {"Alice", "alice", "ALICE", "Bob", "", "A%", "A.*", "a.*e", "%ice", "30", "não", "日本", "\\%literal"},
	Integer: {json.Number("30"), json.Number("30.0"), json.Number("12.78"), json.Number("-5"), json.Number("0"),
		json.Number("9223372036854775807"), json.Number("1e3")},
	Boolean:       {true, false},
	UUIDType:      {"6ba7b810-9dad-11d1-80b4-00c04fd430c8"},
	ZonedDateTime: {"2024-01-01T00:00:00Z", "2024-01-01T00:00:00+02:00", "2024-06-01T00:00:00Z"},
	LocalDate:     {"2024-06-01", "2024-01-01"},
}

// genOperand picks an operand for a leaf: one in eight from every operand,
// which the field may refuse, and the others of a type the field declares —
// String for a text operator when the field declares it.
func genOperand(r *rand.Rand, op FilterOp, declared []DataType) any {
	if len(declared) == 0 || r.Intn(8) == 0 {
		return genOperands[r.Intn(len(genOperands))]
	}
	t := declared[r.Intn(len(declared))]
	if kind, _ := leafKindOf(op); kind == kindStringOp && slices.Contains(declared, String) {
		t = String
	}
	if IsNumeric(t) {
		t = Integer
	}
	pool := genOperandsOfType[t]
	return pool[r.Intn(len(pool))]
}

// genDeclaredText are the entries of genDeclared that declare String, the
// fields a text operator takes an operand on.
var genDeclaredText = slices.DeleteFunc(slices.Clone(genDeclared), func(d []DataType) bool {
	return !slices.Contains(d, String)
})

func genLeaf(r *rand.Rand) Filter {
	if r.Intn(20) == 0 {
		return Filter{} // zero-Op child: unevaluable to Prepare, always-false to frozen
	}
	f := Filter{Op: genOps[r.Intn(len(genOps))]}
	if r.Intn(4) == 0 {
		f.Source = SourceMeta
		f.Path = genMetaPaths[r.Intn(len(genMetaPaths))]
	} else {
		f.Source = SourceData
		f.Path = genDataPaths[r.Intn(len(genDataPaths))]
	}
	f.Declared = genDeclared[r.Intn(len(genDeclared))]
	if kind, _ := leafKindOf(f.Op); kind == kindStringOp && r.Intn(8) != 0 {
		// A text operator mostly on a field that declares String, where its
		// operand is admitted.
		f.Declared = genDeclaredText[r.Intn(len(genDeclaredText))]
	}
	if f.Source == SourceMeta {
		// A built-in field has its vocabulary type and no other: Prepare
		// refuses any other Declared (TestPrepare_MetaLeafTypeIsTheVocabularys).
		mf, _ := ResolveMetaField(f.Path)
		f.Declared = []DataType{mf.Type}
	}
	if f.Op == FilterBetween || f.Op == FilterBetweenInclusive {
		// Deliberately also emit the wrong arity sometimes: ExpandLeaf's arity
		// error is a per-row non-match for frozen and an unevaluable leaf
		// (Prepare rejects the whole filter) for the live side — the
		// deliberate carve-out TestPrepare_EquivalentToFrozenMatchFilter
		// documents.
		switch r.Intn(4) {
		case 0:
			f.Values = []any{genOperand(r, f.Op, f.Declared)}
		default:
			f.Values = []any{genOperand(r, f.Op, f.Declared), genOperand(r, f.Op, f.Declared)}
		}
		return f
	}
	f.Value = genOperand(r, f.Op, f.Declared)
	return f
}

// genFilter deliberately never emits FilterNot. frozenMatchFilter above is a
// verbatim copy of the pre-split evaluator taken before FilterNot existed —
// it has no NOT case and cannot be taught one without becoming a second,
// hand-maintained NOT implementation whose only purpose would be to compare
// against itself, which is exactly the failure mode this file's header
// warns the frozen side against. Corpus coverage for FilterNot instead lives
// where a real second implementation already exists to compare against:
// internal/match/prepared_equivalence_test.go, in cyoda-go, which checks
// spi.Prepare/Match against the engine's independent in-memory evaluator.
// This is a deliberate absence, not an oversight — see
// docs/cloud-parity/negation.md's "Test surface" section in cyoda-go for the
// same record.
func genFilter(r *rand.Rand, depth int) Filter {
	if depth <= 0 || r.Intn(3) == 0 {
		return genLeaf(r)
	}
	op := FilterAnd
	if r.Intn(2) == 0 {
		op = FilterOr
	}
	n := r.Intn(4) // 0..3 children — zero children exercises the group identities
	f := Filter{Op: op}
	for i := 0; i < n; i++ {
		f.Children = append(f.Children, genFilter(r, depth-1))
	}
	return f
}

func genMeta(r *rand.Rand) EntityMeta {
	metas := []EntityMeta{
		{ID: "ent-1", State: "active", Version: 7,
			CreationDate: mustTime("2024-01-01T00:00:00Z"), LastModifiedDate: mustTime("2024-06-01T00:00:00Z"),
			ChangeType: "UPDATED", TransactionID: "tx-1", TransitionForLatestSave: "approve"},
		{ID: "ent-2", State: "", Version: 0},
		{},
	}
	return metas[r.Intn(len(metas))]
}

// Corpus size and seed are overridable so a one-off widened exploration is
// reproducible. The committed defaults ARE the standing gate; -count alone
// widens nothing, because a fixed seed regenerates the same corpus.
func equivCases() int  { return envInt("SPI_EQUIV_CASES", 200000) }
func equivSeed() int64 { return int64(envIntFrom(0, "SPI_EQUIV_SEED", 0x30C0DE)) }

func envInt(key string, def int) int {
	return envIntFrom(1, key, def)
}

// envIntFrom parses key as a base-10 int, accepting any value >= min. Passing
// min=0 lets a caller distinguish "unset" from "explicitly zero" — needed for
// SPI_EQUIV_SEED, where 0 is a valid seed someone might set to reproduce a
// specific run, not a sentinel for "use the default".
func envIntFrom(min int, key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= min {
			return n
		}
	}
	return def
}

// TestPrepare_EquivalentToFrozenMatchFilter is the merge gate. Exact
// agreement whenever both sides can answer.
//
// One deliberate carve-out, dated to Task 2 (ErrUnevaluableLeaf): frozen
// never errors — an unevaluable leaf (a zero-Op child, an operand parsing
// into no declared type, a BETWEEN arity mismatch, …) is absorbed into
// `matched && err == nil` and reported as an ordinary false, wherever that
// leaf sits in the tree. Prepare now refuses the whole filter instead,
// because a leaf silently reported as false is exactly the leaf a future NOT
// would invert into matches-everything, and because frozen's per-leaf
// swallowing has its own documented bug (see
// TestConditionToFilter_NilFields_OperandLeavesAreUnevaluable): an unevaluable
// leaf under OR can make frozen answer true off a sibling, which Prepare's
// hard rejection does not attempt to reproduce. So a Prepare error is not
// compared against frozen's boolean at all — it is checked only for shape
// (wraps ErrUnevaluableLeaf). Whenever Prepare succeeds, every leaf in the
// tree expanded cleanly and the two sides still must agree exactly.
func TestPrepare_EquivalentToFrozenMatchFilter(t *testing.T) {
	cases := equivCases()
	r := rand.New(rand.NewSource(equivSeed()))

	compared := 0
	for i := 0; i < cases; i++ {
		f := genFilter(r, 3)
		data := []byte(genDocs[r.Intn(len(genDocs))])
		meta := genMeta(r)

		p, err := Prepare(f)
		if err != nil {
			if !errors.Is(err, ErrUnevaluableLeaf) {
				t.Fatalf("Prepare error at case %d is not ErrUnevaluableLeaf: %v\n  filter=%#v", i, err, f)
			}
			continue
		}

		want := frozenMatchFilter(f, data, meta)
		got := p.Match(data, meta)

		if got != want {
			t.Fatalf("DIVERGENCE at case %d\n  prepared=%v frozen=%v\n  filter=%#v\n  data=%s\n  meta=%+v",
				i, got, want, f, data, meta)
		}
		compared++
	}
	// A gate that never actually compares anything passes vacuously, and
	// compared == 0 only catches TOTAL collapse. The carve-out already skips
	// a measured ~30% of the default-seed corpus (a leaf with an operand on
	// the nil declared set, or one in eight operands drawn without regard to
	// the declared types, is refused), so the floor sits comfortably below
	// the observed compare rate while still catching a regression that walks
	// Prepare's rejection rate toward 100%.
	if floor := cases / 2; compared <= floor {
		t.Fatalf("compared %d of %d cases (%.1f%%), want more than %d (50%%): the carve-out is swallowing too much of the corpus for this gate to mean anything",
			compared, cases, 100*float64(compared)/float64(cases), floor)
	}
}

// TestPrepare_MatchIsRepeatable pins that a prepared filter gives the same
// answer on every call — no state is consumed by evaluation. A filter Prepare
// rejects (see TestPrepare_EquivalentToFrozenMatchFilter's carve-out) has no
// PreparedFilter to check repeatability on, so it is skipped here too — with
// the same rate floor as that gate, for the same reason: skipping everything
// would pass vacuously.
func TestPrepare_MatchIsRepeatable(t *testing.T) {
	r := rand.New(rand.NewSource(0xBEEFED))
	const n = 2000
	compared := 0
	for i := 0; i < n; i++ {
		f := genFilter(r, 3)
		data := []byte(genDocs[r.Intn(len(genDocs))])
		meta := genMeta(r)
		p, err := Prepare(f)
		if err != nil {
			continue
		}
		compared++
		first := p.Match(data, meta)
		for k := 0; k < 5; k++ {
			if p.Match(data, meta) != first {
				t.Fatalf("non-repeatable answer at case %d: filter=%#v", i, f)
			}
		}
	}
	if floor := n / 2; compared <= floor {
		t.Fatalf("compared %d of %d cases (%.1f%%), want more than %d (50%%): the carve-out is swallowing too much of the corpus for this gate to mean anything",
			compared, n, 100*float64(compared)/float64(n), floor)
	}
}

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}
