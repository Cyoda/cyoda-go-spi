package spi

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"reflect"
	"strings"
	"testing"
	"time"
)

// renderPush writes a pushed tree as "op(child,child)" for a group and
// "op:path" for a leaf, so a table row can state the wanted shape.
func renderPush(n *PushNode) string {
	if n == nil {
		return ""
	}
	if n.Leaf != nil {
		return string(n.Leaf.Op) + ":" + n.Leaf.Path
	}
	parts := make([]string, len(n.Children))
	for i := range n.Children {
		parts[i] = renderPush(&n.Children[i])
	}
	return string(n.Op) + "(" + strings.Join(parts, ",") + ")"
}

func pushLeaf(op FilterOp, path string, value any) Filter {
	return Filter{Op: op, Source: SourceData, Path: path, Value: value, Declared: []DataType{String}}
}

func pushGroup(op FilterOp, children ...Filter) Filter {
	return Filter{Op: op, Children: children}
}

func TestPlanPushdown(t *testing.T) {
	eqA, eqB := pushLeaf(FilterEq, "a", "x"), pushLeaf(FilterEq, "b", "x")
	neC := pushLeaf(FilterNe, "c", "x")
	regexC := pushLeaf(FilterMatchesRegex, "c", "x.*")

	cases := []struct {
		name    string
		filter  Filter
		classes map[string]LeafClass // by path; a path not listed is LeafExact
		pushed  string
		recheck bool // Residual != nil
	}{
		{name: "match-all", filter: Filter{}},
		{name: "empty AND", filter: pushGroup(FilterAnd)},
		{name: "AND whose children all vanish", filter: pushGroup(FilterAnd, pushGroup(FilterAnd), pushGroup(FilterAnd))},
		{name: "empty OR", filter: pushGroup(FilterOr), recheck: true},
		{name: "empty OR inside AND", filter: pushGroup(FilterAnd, eqA, pushGroup(FilterOr)), pushed: "eq:a", recheck: true},
		{name: "empty AND inside AND", filter: pushGroup(FilterAnd, eqA, pushGroup(FilterAnd)), pushed: "eq:a"},
		{name: "empty AND inside OR", filter: pushGroup(FilterOr, eqA, pushGroup(FilterAnd)), recheck: true},
		{name: "empty AND inside AND inside OR", filter: pushGroup(FilterOr, eqA, pushGroup(FilterAnd, eqB, pushGroup(FilterAnd))), recheck: true},
		{name: "single exact leaf", filter: eqA, pushed: "eq:a"},
		{name: "single superset leaf", filter: eqA, classes: map[string]LeafClass{"a": LeafSuperset}, pushed: "eq:a", recheck: true},
		{name: "single residual leaf", filter: eqA, classes: map[string]LeafClass{"a": LeafResidual}, recheck: true},
		{name: "a class outside the set is not pushed", filter: eqA, classes: map[string]LeafClass{"a": LeafClass(99)}, recheck: true},
		{name: "AND of exact leaves", filter: pushGroup(FilterAnd, eqA, eqB), pushed: "and(eq:a,eq:b)"},
		{name: "AND of exact and superset", filter: pushGroup(FilterAnd, eqA, eqB), classes: map[string]LeafClass{"b": LeafSuperset}, pushed: "and(eq:a,eq:b)", recheck: true},
		{name: "AND of exact and NE", filter: pushGroup(FilterAnd, eqA, neC), pushed: "eq:a", recheck: true},
		{name: "AND of two exact and NE", filter: pushGroup(FilterAnd, eqA, neC, eqB), pushed: "and(eq:a,eq:b)", recheck: true},
		{name: "AND whose children are all unpushable", filter: pushGroup(FilterAnd, neC, regexC), recheck: true},
		{name: "AND with one child", filter: pushGroup(FilterAnd, eqA), pushed: "eq:a"},
		{name: "OR all exact", filter: pushGroup(FilterOr, eqA, eqB), pushed: "or(eq:a,eq:b)"},
		{name: "OR with a superset child", filter: pushGroup(FilterOr, eqA, eqB), classes: map[string]LeafClass{"b": LeafSuperset}, pushed: "or(eq:a,eq:b)", recheck: true},
		{name: "OR with a MATCHES_REGEX child", filter: pushGroup(FilterOr, eqA, regexC), recheck: true},
		{name: "OR with a residual child", filter: pushGroup(FilterOr, eqA, eqB), classes: map[string]LeafClass{"b": LeafResidual}, recheck: true},
		{name: "OR holding an AND that is only partly pushable", filter: pushGroup(FilterOr, eqA, pushGroup(FilterAnd, eqB, neC)), recheck: true},
		{name: "OR holding a pushable AND", filter: pushGroup(FilterOr, eqA, pushGroup(FilterAnd, eqB, eqA)), pushed: "or(eq:a,and(eq:b,eq:a))"},
		{name: "AND holding a pushable OR", filter: pushGroup(FilterAnd, eqA, pushGroup(FilterOr, eqA, eqB)), pushed: "and(eq:a,or(eq:a,eq:b))"},
		{name: "AND holding an unpushable OR", filter: pushGroup(FilterAnd, eqA, pushGroup(FilterOr, eqB, neC)), pushed: "eq:a", recheck: true},
		{name: "NOT over an exact leaf", filter: pushGroup(FilterNot, eqA), recheck: true},
		{name: "NOT inside AND", filter: pushGroup(FilterAnd, eqA, pushGroup(FilterNot, eqB)), pushed: "eq:a", recheck: true},
		{name: "NOT inside OR", filter: pushGroup(FilterOr, eqA, pushGroup(FilterNot, eqB)), recheck: true},
		{name: "wildcard path", filter: pushLeaf(FilterEq, "tags[*]", "x"), recheck: true},
		{name: "wildcard path below another hop", filter: pushLeaf(FilterIsNull, "items[0].tags[*].name", nil), recheck: true},
		{name: "positional subscript", filter: pushLeaf(FilterEq, "tags[0]", "x"), pushed: "eq:tags[0]"},
		{
			name:   "NOT_NULL on creationDate",
			filter: Filter{Op: FilterNotNull, Source: SourceMeta, Path: "creationDate", Declared: []DataType{ZonedDateTime}},
			pushed: "not_null:creationDate",
		},
		{
			name:   "CONTAINS on state",
			filter: Filter{Op: FilterContains, Source: SourceMeta, Path: "state", Value: "x", Declared: []DataType{String}},
			pushed: "contains:state",
		},
		{
			name:   "CONTAINS on a data field named creationDate",
			filter: pushLeaf(FilterContains, "creationDate", "2024"),
			pushed: "contains:creationDate",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanPushdown(tc.filter, func(l LeafView) LeafClass {
				if c, ok := tc.classes[l.Path]; ok {
					return c
				}
				return LeafExact
			})
			if err != nil {
				t.Fatalf("PlanPushdown: %v", err)
			}
			if s := renderPush(got.Pushed); s != tc.pushed {
				t.Errorf("Pushed = %q, want %q", s, tc.pushed)
			}
			if (got.Residual != nil) != tc.recheck {
				t.Errorf("Residual != nil is %v, want %v", got.Residual != nil, tc.recheck)
			}
		})
	}
}

// The residual is the whole filter, not the part that was not pushed: a
// superset leaf's extra rows are dropped only by a re-check that includes it.
func TestPlanPushdown_ResidualIsTheWholeFilter(t *testing.T) {
	f := pushGroup(FilterAnd, pushLeaf(FilterEq, "a", "x"), pushLeaf(FilterNe, "b", "y"))
	plan, err := PlanPushdown(f, func(LeafView) LeafClass { return LeafSuperset })
	if err != nil {
		t.Fatalf("PlanPushdown: %v", err)
	}
	for doc, want := range map[string]bool{
		`{"a":"x","b":"z"}`:     true,
		`{"a":"other","b":"z"}`: false, // refused by the pushed leaf's condition
		`{"a":"x","b":"y"}`:     false, // refused by the leaf that was not pushed
	} {
		if got := plan.Residual.Match([]byte(doc), EntityMeta{}); got != want {
			t.Errorf("Residual.Match(%s) = %v, want %v", doc, got, want)
		}
	}
}

// A filter Prepare refuses is refused whatever its shape, also where every
// other leaf could be pushed as exact and no residual would be built.
func TestPlanPushdown_UnevaluableFilterIsRefused(t *testing.T) {
	isNull := pushLeaf(FilterIsNull, "a", nil)
	noPath := pushLeaf(FilterIsNull, "", nil)
	for name, f := range map[string]Filter{
		"alone":                  noPath,
		"beside a leaf, AND":     pushGroup(FilterAnd, isNull, noPath),
		"beside a leaf, OR":      pushGroup(FilterOr, isNull, noPath),
		"no declared type":       {Op: FilterEq, Source: SourceData, Path: "a", Value: "x"},
		"NOT of no child":        pushGroup(FilterNot),
		"unknown meta field":     {Op: FilterIsNull, Source: SourceMeta, Path: "entity_id"},
		"child without operator": pushGroup(FilterAnd, isNull, Filter{}),
	} {
		t.Run(name, func(t *testing.T) {
			plan, err := PlanPushdown(f, func(LeafView) LeafClass { return LeafExact })
			if !errors.Is(err, ErrUnevaluableLeaf) {
				t.Fatalf("err = %v, want ErrUnevaluableLeaf", err)
			}
			_, prepareErr := Prepare(f)
			if err.Error() != prepareErr.Error() {
				t.Errorf("err = %q, want Prepare's %q", err, prepareErr)
			}
			if plan.Pushed != nil || plan.Residual != nil {
				t.Errorf("plan = %+v, want the zero Pushdown beside an error", plan)
			}
		})
	}
}

// The classifier sees only the leaves that can be pushed at all, so a planner
// needs no rule of its own for the other operators.
func TestPlanPushdown_AsksOnlyForPushableOperators(t *testing.T) {
	pushable := map[FilterOp]bool{
		FilterEq: true, FilterGt: true, FilterGte: true, FilterLt: true, FilterLte: true,
		FilterContains: true, FilterStartsWith: true, FilterEndsWith: true,
		FilterIsNull: true, FilterNotNull: true,
		FilterBetween: true, FilterBetweenInclusive: true,
	}
	others := []FilterOp{
		FilterNe, FilterLike, FilterMatchesRegex, FilterIEq, FilterINe,
		FilterIContains, FilterINotContains, FilterNotContains,
		FilterIStartsWith, FilterINotStartsWith, FilterNotStartsWith,
		FilterIEndsWith, FilterINotEndsWith, FilterNotEndsWith,
	}
	ops := others
	for op := range pushable {
		ops = append(ops, op)
	}
	for _, op := range ops {
		f := pushLeaf(op, "a", "x")
		if op == FilterBetween || op == FilterBetweenInclusive {
			f.Value, f.Values = nil, []any{"x", "y"}
		}
		asked := 0
		plan, err := PlanPushdown(f, func(LeafView) LeafClass { asked++; return LeafExact })
		if err != nil {
			t.Fatalf("%s: PlanPushdown: %v", op, err)
		}
		if want := pushable[op]; (asked == 1) != want || (plan.Pushed != nil) != want || (plan.Residual == nil) != want {
			t.Errorf("%s: asked %d times, pushed %v, residual %v; want pushable = %v",
				op, asked, plan.Pushed != nil, plan.Residual != nil, want)
		}
	}
}

// planLeaf returns the view of a filter that is one pushable leaf.
func planLeaf(t *testing.T, f Filter) LeafView {
	t.Helper()
	plan, err := PlanPushdown(f, func(LeafView) LeafClass { return LeafExact })
	if err != nil {
		t.Fatalf("PlanPushdown: %v", err)
	}
	if plan.Pushed == nil || plan.Pushed.Leaf == nil {
		t.Fatalf("Pushed = %+v, want one leaf", plan.Pushed)
	}
	return *plan.Pushed.Leaf
}

func dataLeaf(op FilterOp, value any, declared ...DataType) Filter {
	return Filter{Op: op, Source: SourceData, Path: "n", Value: value, Declared: declared}
}

func rangeLeaf(op FilterOp, lo, hi any, declared ...DataType) Filter {
	return Filter{Op: op, Source: SourceData, Path: "n", Values: []any{lo, hi}, Declared: declared}
}

func TestPlanPushdown_LeafView(t *testing.T) {
	t.Run("a fractional operand on INTEGER is the folded whole number", func(t *testing.T) {
		v := planLeaf(t, dataLeaf(FilterGt, json.Number("12.5"), Integer))
		if v.Kind != LeafCompare || v.Op != FilterGt || v.Source != SourceData || v.Path != "n" {
			t.Errorf("view = %+v, want a GT comparison of data field n", v)
		}
		if len(v.Numeric) != 1 {
			t.Fatalf("Numeric = %+v, want one condition", v.Numeric)
		}
		c := v.Numeric[0]
		if c.Type != Integer || c.Op != FilterGt || c.NotNull || c.Value.Cmp(mustDecimal(t, "12")) != 0 {
			t.Errorf("Numeric[0] = {%s %s %s NotNull:%v}, want {INTEGER gt 12}", c.Type, c.Op, c.Value.Canonical(), c.NotNull)
		}
	})

	t.Run("an operand above the type's range is a presence test", func(t *testing.T) {
		v := planLeaf(t, dataLeaf(FilterLt, json.Number("1e400"), Double))
		if len(v.Numeric) != 1 || !v.Numeric[0].NotNull {
			t.Errorf("Numeric = %+v, want one NotNull condition", v.Numeric)
		}
	})

	t.Run("a number and a string give the conditions of their own type only", func(t *testing.T) {
		number := planLeaf(t, dataLeaf(FilterEq, json.Number("42"), Integer, String))
		if len(number.Numeric) != 1 || number.Numeric[0].Value.Cmp(mustDecimal(t, "42")) != 0 || len(number.Others) != 0 {
			t.Errorf("view = %+v, want one numeric condition with value 42 and nothing else", number)
		}
		text := planLeaf(t, dataLeaf(FilterEq, "42", Integer, String))
		if want := []OtherCondition{{Type: String, Value: "42"}}; !reflect.DeepEqual(text.Others, want) || len(text.Numeric) != 0 {
			t.Errorf("view = %+v, want Others %+v and no numeric condition", text, want)
		}
	})

	t.Run("an instant on creationDate is kept to the nanosecond", func(t *testing.T) {
		v := planLeaf(t, Filter{Op: FilterLt, Source: SourceMeta, Path: "creationDate", Value: "2024-01-01T01:00:00.000000001+01:00", Declared: []DataType{ZonedDateTime}})
		want := []TemporalSubCondition{{Type: ZonedDateTime, At: time.Date(2024, time.January, 1, 0, 0, 0, 1, time.UTC), Op: FilterLt}}
		if !reflect.DeepEqual(v.Temporal, want) {
			t.Errorf("Temporal = %+v, want %+v", v.Temporal, want)
		}
		if v.ParsesStoredText() {
			t.Error("ParsesStoredText is true for a meta field, which no backend stores as text to parse")
		}
	})

	t.Run("boolean and uuid operands are typed values", func(t *testing.T) {
		const id = "7d444840-9dc0-11d1-b245-5ffdce74fad2"
		if v := planLeaf(t, dataLeaf(FilterEq, id, UUIDType)); !reflect.DeepEqual(v.Others, []OtherCondition{{Type: UUIDType, Value: uuid.MustParse(id)}}) {
			t.Errorf("Others = %+v, want the UUID %s", v.Others, id)
		}
		if v := planLeaf(t, dataLeaf(FilterEq, true, Boolean)); !reflect.DeepEqual(v.Others, []OtherCondition{{Type: Boolean, Value: true}}) {
			t.Errorf("Others = %+v, want true", v.Others)
		}
	})

	t.Run("a string operator carries its operand", func(t *testing.T) {
		v := planLeaf(t, dataLeaf(FilterContains, "a%b", String))
		if v.Kind != LeafStringOp || v.Op != FilterContains || v.Operand != "a%b" {
			t.Errorf("view = %+v, want CONTAINS a%%b", v)
		}
	})

	t.Run("a presence test is unary", func(t *testing.T) {
		if v := planLeaf(t, dataLeaf(FilterIsNull, nil, String)); v.Kind != LeafUnary || v.Op != FilterIsNull {
			t.Errorf("view = %+v, want a unary IS_NULL", v)
		}
	})

	t.Run("a numeric range leaves the other families out", func(t *testing.T) {
		v := planLeaf(t, rangeLeaf(FilterBetween, json.Number("1.5"), json.Number("2.50"), Integer))
		if v.Kind != LeafBetween || v.Op != FilterBetween {
			t.Errorf("view = %+v, want BETWEEN", v)
		}
		if v.NumericRange == nil {
			t.Fatal("NumericRange is nil")
		}
		r := *v.NumericRange
		if !reflect.DeepEqual(r.Types, []DataType{Integer}) || r.Lo.Cmp(mustDecimal(t, "1.5")) != 0 || r.Hi.Cmp(mustDecimal(t, "2.5")) != 0 {
			t.Errorf("NumericRange = %v [%s, %s], want [INTEGER] [1.5, 2.5]", r.Types, r.Lo.Canonical(), r.Hi.Canonical())
		}
		if v.StringRange != nil || len(v.TemporalRanges) != 0 {
			t.Errorf("StringRange = %v, TemporalRanges = %v, want neither", v.StringRange, v.TemporalRanges)
		}
	})

	t.Run("a string range leaves the numeric family out", func(t *testing.T) {
		v := planLeaf(t, rangeLeaf(FilterBetweenInclusive, "a", "b", Integer, String))
		if v.NumericRange != nil {
			t.Errorf("NumericRange = %+v, want nil: the bounds are not numbers", v.NumericRange)
		}
		if v.StringRange == nil || *v.StringRange != (StringRange{Lo: "a", Hi: "b"}) {
			t.Errorf("StringRange = %+v, want [a, b]", v.StringRange)
		}
	})

	t.Run("a temporal range keeps its bounds to the nanosecond", func(t *testing.T) {
		v := planLeaf(t, rangeLeaf(FilterBetween, "2024-01-01T00:00:00.0000001Z", "2024-01-02T00:00:00.0009Z", ZonedDateTime))
		want := []TemporalRange{{Type: ZonedDateTime,
			Lo: time.Date(2024, time.January, 1, 0, 0, 0, 100, time.UTC),
			Hi: time.Date(2024, time.January, 2, 0, 0, 0, 900_000, time.UTC)}}
		if !reflect.DeepEqual(v.TemporalRanges, want) {
			t.Errorf("TemporalRanges = %+v, want %+v", v.TemporalRanges, want)
		}
	})
}

// Stored text is typed with StringTypeOf over the field's declared types, and
// a condition applies only to stored text of its own type. Each row states the
// view and the kernel's answers for the same leaf.
func TestPlanPushdown_LeafView_TextIsTyped(t *testing.T) {
	const instant = `{"n":"2024-01-01T00:00:00Z"}`
	const date = `{"n":"2024-01-01"}`
	cases := []struct {
		name     string
		filter   Filter
		temporal int // conditions or ranges in the view
		text     bool
		match    []string
		noMatch  []string
	}{
		{
			name:   "a plain string operand is a String condition, and stored date-time text is not String there",
			filter: dataLeaf(FilterLt, "abc", ZonedDateTime, String),
			text:   true,
			match:  []string{`{"n":"abb"}`}, noMatch: []string{instant, `{"n":"abd"}`, `{"n":1}`},
		},
		{
			name:     "a temporal condition applies only to stored text of its own type",
			filter:   dataLeaf(FilterGt, "2023-01-01T00:00:00Z", ZonedDateTime),
			temporal: 1,
			match:    []string{instant}, noMatch: []string{date, `{"n":"x"}`},
		},
		{
			name:     "a date-time operand beside String gives the temporal condition only",
			filter:   dataLeaf(FilterGt, "2023-01-01T00:00:00Z", ZonedDateTime, String),
			temporal: 1,
			match:    []string{instant}, noMatch: []string{date, `{"n":"x"}`, `{"n":"1"}`},
		},
		{
			name:     "a temporal range applies only to stored text of its own type",
			filter:   rangeLeaf(FilterBetween, "2023-01-01T00:00:00Z", "2025-01-01T00:00:00Z", ZonedDateTime),
			temporal: 1,
			match:    []string{instant}, noMatch: []string{date},
		},
		{
			name:     "a date-time range beside String gives the temporal range only",
			filter:   rangeLeaf(FilterBetween, "2023-01-01T00:00:00Z", "2025-01-01T00:00:00Z", ZonedDateTime, String),
			temporal: 1,
			match:    []string{instant}, noMatch: []string{date, `{"n":"2026"}`},
		},
		{
			name:   "a string range beside a date-time type is a String range",
			filter: rangeLeaf(FilterBetween, "a", "c", ZonedDateTime, String),
			text:   true,
			match:  []string{`{"n":"b"}`}, noMatch: []string{instant, `{"n":"d"}`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := planLeaf(t, tc.filter)
			if got := len(v.Temporal) + len(v.TemporalRanges); got != tc.temporal {
				t.Errorf("view has %d temporal conditions, want %d: %+v", got, tc.temporal, v)
			}
			if got := len(v.Others) == 1 || v.StringRange != nil; got != tc.text {
				t.Errorf("view has a String condition: %v, want %v: %+v", got, tc.text, v)
			}
			p, err := Prepare(tc.filter)
			if err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			for _, doc := range tc.match {
				if !p.Match([]byte(doc), EntityMeta{}) {
					t.Errorf("the kernel does not match %s", doc)
				}
			}
			for _, doc := range tc.noMatch {
				if p.Match([]byte(doc), EntityMeta{}) {
					t.Errorf("the kernel matches %s", doc)
				}
			}
		})
	}
}

// ParsesStoredText marks the one leaf no backend pushes: a UUID condition on a
// data field. A date or time condition compares values too, and is pushed over
// a key that reads the stored text as the kernel does.
func TestParsesStoredText_OnlyUUID(t *testing.T) {
	const id = "7d444840-9dc0-11d1-b245-5ffdce74fad2"
	cases := []struct {
		name   string
		filter Filter
		want   bool
	}{
		{"uuid", dataLeaf(FilterEq, id, UUIDType), true},
		{"uuid beside a date type", dataLeaf(FilterEq, id, UUIDType, LocalDate), true},
		{"temporal comparison", dataLeaf(FilterGt, "2024-01-01", LocalDate), false},
		{"temporal equality", dataLeaf(FilterEq, "2024-01-01T00:00:00Z", ZonedDateTime), false},
		{"temporal range", rangeLeaf(FilterBetween, "2024-01-01", "2024-01-02", LocalDate), false},
		{"temporal comparison beside String", dataLeaf(FilterGt, "2024-01-01", LocalDate, String), false},
		{"uuid-shaped text beside a string is a String condition", dataLeaf(FilterEq, id, String, UUIDType), false},
		{"plain string on a temporal or string field", dataLeaf(FilterEq, "abc", ZonedDateTime, String), false},
		{"plain string on a uuid or string field", dataLeaf(FilterEq, "abc", UUIDType, String), false},
		{"number", dataLeaf(FilterEq, json.Number("1"), Integer), false},
		{"presence of a temporal field", dataLeaf(FilterNotNull, nil, LocalDate), false},
		{"text operator on a date or string field", dataLeaf(FilterContains, "2024", LocalDate, String), false},
		{"meta uuid", Filter{Op: FilterEq, Source: SourceMeta, Path: "id", Value: id, Declared: []DataType{UUIDType}}, false},
		{"meta temporal", Filter{Op: FilterGt, Source: SourceMeta, Path: "creationDate", Value: "2024-01-01T00:00:00Z", Declared: []DataType{ZonedDateTime}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := planLeaf(t, tc.filter).ParsesStoredText(); got != tc.want {
				t.Errorf("ParsesStoredText = %v, want %v", got, tc.want)
			}
		})
	}
}

// The view carries the operand's type and the field's declared types, for
// every kind of leaf.
func TestLeafView_OperandTypeAndDeclared(t *testing.T) {
	const id = "7d444840-9dc0-11d1-b245-5ffdce74fad2"
	for _, tc := range []struct {
		name   string
		filter Filter
		want   DataType
	}{
		{"number", dataLeaf(FilterEq, json.Number("1"), Long, String), Long},
		{"boolean", dataLeaf(FilterEq, true, Boolean, String), Boolean},
		{"text", dataLeaf(FilterGt, "abc", ZonedDateTime, String), String},
		{"date", dataLeaf(FilterGt, "2024-01-01", LocalDate, String), LocalDate},
		{"uuid", dataLeaf(FilterEq, id, UUIDType), UUIDType},
		{"number range", rangeLeaf(FilterBetween, json.Number("1"), json.Number("2"), Long, String), Long},
		{"text range", rangeLeaf(FilterBetween, "a", "b", Long, String), String},
		{"date range", rangeLeaf(FilterBetween, "2024-01-01", "2024-01-02", LocalDate, String), LocalDate},
		{"text operator", dataLeaf(FilterContains, "2024-01-01", LocalDate, String), String},
		{"presence", dataLeaf(FilterNotNull, nil, LocalDate, String), 0},
	} {
		v := planLeaf(t, tc.filter)
		if v.OperandType != tc.want {
			t.Errorf("%s: OperandType = %s, want %s", tc.name, v.OperandType, tc.want)
		}
		if !reflect.DeepEqual(v.Declared, tc.filter.Declared) {
			t.Errorf("%s: Declared = %v, want %v", tc.name, v.Declared, tc.filter.Declared)
		}
	}
}

// StoredTextSelectsDates is the one rule for a text leaf on a field that also
// declares a date or time type: a test of the plain stored text selects the
// stored dates too, except under EQUALS.
func TestLeafView_StoredTextSelectsDates(t *testing.T) {
	cases := []struct {
		name   string
		filter Filter
		want   bool
	}{
		{"text operator beside a date-time type", dataLeaf(FilterContains, "2024", ZonedDateTime, String), true},
		{"text operator with a date-shaped fragment", dataLeaf(FilterStartsWith, "2024-01-01", LocalDate, String), true},
		{"text ordering beside a date-time type", dataLeaf(FilterGt, "abc", ZonedDateTime, String), true},
		{"text ordering beside a year type", dataLeaf(FilterLt, "abc", Year, String), true},
		{"text range beside a time type", rangeLeaf(FilterBetween, "a", "b", LocalTime, String), true},
		{"text equality beside a date-time type", dataLeaf(FilterEq, "abc", ZonedDateTime, String), false},
		{"instant beside String", dataLeaf(FilterGt, "2024-01-01T00:00:00Z", ZonedDateTime, String), false},
		{"date range beside String", rangeLeaf(FilterBetween, "2024-01-01", "2024-01-02", LocalDate, String), false},
		{"presence", dataLeaf(FilterNotNull, nil, ZonedDateTime, String), false},
		{"number beside dates and text", dataLeaf(FilterGt, json.Number("1"), Integer, LocalDate, String), false},
		{"text operator on text only", dataLeaf(FilterContains, "2024", String), false},
		{"text ordering beside a number type", dataLeaf(FilterGt, "abc", Integer, String), false},
		{"text operator on state", Filter{Op: FilterContains, Source: SourceMeta, Path: "state", Value: "x", Declared: []DataType{String}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := planLeaf(t, tc.filter)
			if got := v.StoredTextSelectsDates(); got != tc.want {
				t.Errorf("StoredTextSelectsDates = %v, want %v", got, tc.want)
			}
			if tc.want && v.ParsesStoredText() {
				t.Error("ParsesStoredText is true as well: the two state opposite errors of a text comparison")
			}
		})
	}
}

// A test on the plain stored text errs in opposite directions for the two
// polarities on a field of dates and text. CONTAINS also selects a date-time
// whose text holds the operand, which the re-check drops. NOT_CONTAINS would
// lose that date-time, which the kernel matches because a date-time is not
// text, and no re-check brings a lost row back. So a negative operator is never
// handed to the classifier, also where it would call everything exact.
func TestPlanPushdown_NegativeTextOnADateFieldIsNotPushed(t *testing.T) {
	const instant, text = `{"n":"2024-01-01T00:00:00Z"}`, `{"n":"2024x"}`
	positive := dataLeaf(FilterContains, "2024", ZonedDateTime, String)
	plan, err := PlanPushdown(positive, func(LeafView) LeafClass { return LeafSuperset })
	if err != nil {
		t.Fatalf("PlanPushdown: %v", err)
	}
	if plan.Pushed == nil || plan.Residual == nil {
		t.Fatalf("plan = %+v, want CONTAINS pushed and re-checked", plan)
	}
	if plan.Residual.Match([]byte(instant), EntityMeta{}) || !plan.Residual.Match([]byte(text), EntityMeta{}) {
		t.Error("the re-check of CONTAINS must drop the date-time and keep the text")
	}

	for _, tc := range []struct {
		op      FilterOp
		operand string
		// loses: a test of the plain stored text is false for the date-time.
		loses bool
	}{
		{FilterNe, "2024", false}, {FilterINe, "2024", false},
		{FilterNotContains, "2024", true}, {FilterINotContains, "2024", true},
		{FilterNotStartsWith, "2024", true}, {FilterINotStartsWith, "2024", true},
		{FilterNotEndsWith, "Z", true}, {FilterINotEndsWith, "Z", true},
	} {
		op, leaf := tc.op, dataLeaf(tc.op, tc.operand, ZonedDateTime, String)
		for _, f := range []Filter{leaf, pushGroup(FilterAnd, positive, leaf), pushGroup(FilterOr, positive, leaf)} {
			plan, err := PlanPushdown(f, func(l LeafView) LeafClass {
				if l.Op == op {
					t.Errorf("%s: the classifier is asked about a negative operator", op)
				}
				return LeafExact
			})
			if err != nil {
				t.Fatalf("%s: PlanPushdown: %v", op, err)
			}
			if plan.Residual == nil {
				t.Errorf("%s: a filter with a negative leaf has no residual", op)
			}
		}
		if tc.loses && !mustPrepare(t, leaf).Match([]byte(instant), EntityMeta{}) {
			t.Errorf("%s: the kernel does not match a date-time, which is not text", op)
		}
	}
}

// What a planner receives is a copy: overwriting any of it changes neither the
// residual of the same plan nor a later plan of the same filter.
func TestPlanPushdown_ViewIsACopy(t *testing.T) {
	// Every plan here is a superset plan, so each has a residual to check.
	cases := []struct {
		name    string
		filter  Filter
		match   string
		corrupt func(*LeafView)
	}{
		{"numeric", dataLeaf(FilterEq, json.Number("42"), Integer), `{"n":42}`,
			func(v *LeafView) { v.Numeric[0] = NumericSubCondition{} }},
		{"temporal", dataLeaf(FilterEq, "2024-01-01", LocalDate), `{"n":"2024-01-01"}`,
			func(v *LeafView) { v.Temporal[0] = TemporalSubCondition{} }},
		{"other", dataLeaf(FilterEq, "x", String), `{"n":"x"}`,
			func(v *LeafView) { v.Others[0] = OtherCondition{Type: String, Value: "y"} }},
		{"numeric range", rangeLeaf(FilterBetween, json.Number("1"), json.Number("3"), Integer), `{"n":2}`,
			func(v *LeafView) { v.NumericRange.Types[0] = String; v.NumericRange.Hi = Decimal{} }},
		{"temporal range", rangeLeaf(FilterBetweenInclusive, "2024-01-01", "2024-01-02", LocalDate), `{"n":"2024-01-01"}`,
			func(v *LeafView) { v.TemporalRanges[0] = TemporalRange{} }},
		{"declared types", dataLeaf(FilterEq, "x", LocalDate, String), `{"n":"x"}`,
			func(v *LeafView) { v.Declared[1] = Integer }},
		{"string range", rangeLeaf(FilterBetween, "a", "c", String), `{"n":"b"}`,
			func(v *LeafView) { *v.StringRange = StringRange{} }},
	}
	superset := func(LeafView) LeafClass { return LeafSuperset }
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := PlanPushdown(tc.filter, superset)
			if err != nil {
				t.Fatalf("PlanPushdown: %v", err)
			}
			before, err := PlanPushdown(tc.filter, superset)
			if err != nil {
				t.Fatalf("PlanPushdown: %v", err)
			}
			tc.corrupt(plan.Pushed.Leaf)
			if !plan.Residual.Match([]byte(tc.match), EntityMeta{}) {
				t.Errorf("Residual no longer matches %s after the view was overwritten", tc.match)
			}
			after, err := PlanPushdown(tc.filter, superset)
			if err != nil {
				t.Fatalf("PlanPushdown: %v", err)
			}
			if !reflect.DeepEqual(after.Pushed, before.Pushed) {
				t.Errorf("a second plan gives %+v, want %+v", after.Pushed.Leaf, before.Pushed.Leaf)
			}
		})
	}
}

// SelectsEmptyText is the answer of the kernel's own text comparison for the
// empty text: the kernel does match a stored "" in a data field.
func TestLeafView_SelectsEmptyText(t *testing.T) {
	const id = "7d444840-9dc0-11d1-b245-5ffdce74fad2"
	for _, tc := range []struct {
		name   string
		filter Filter
		want   bool
	}{
		{"EQ empty", dataLeaf(FilterEq, "", String), true},
		{"EQ", dataLeaf(FilterEq, "a", String), false},
		{"LT", dataLeaf(FilterLt, "a", String), true},
		{"LT empty", dataLeaf(FilterLt, "", String), false},
		{"LTE", dataLeaf(FilterLte, "a", String), true},
		{"LTE empty", dataLeaf(FilterLte, "", String), true},
		{"GT", dataLeaf(FilterGt, "a", String), false},
		{"GT empty", dataLeaf(FilterGt, "", String), false},
		{"GTE", dataLeaf(FilterGte, "a", String), false},
		{"GTE empty", dataLeaf(FilterGte, "", String), true},
		{"CONTAINS empty", dataLeaf(FilterContains, "", String), true},
		{"CONTAINS", dataLeaf(FilterContains, "a", String), false},
		{"STARTS_WITH empty", dataLeaf(FilterStartsWith, "", String), true},
		{"STARTS_WITH", dataLeaf(FilterStartsWith, "a", String), false},
		{"ENDS_WITH empty", dataLeaf(FilterEndsWith, "", String), true},
		{"ENDS_WITH", dataLeaf(FilterEndsWith, "a", String), false},
		{"BETWEEN from empty", rangeLeaf(FilterBetween, "", "b", String), false},
		{"BETWEEN_INCLUSIVE from empty", rangeLeaf(FilterBetweenInclusive, "", "b", String), true},
		{"BETWEEN_INCLUSIVE", rangeLeaf(FilterBetweenInclusive, "a", "b", String), false},
		{"uuid", dataLeaf(FilterEq, id, UUIDType), false},
		{"number", dataLeaf(FilterLt, json.Number("5"), Integer), false},
		{"number range", rangeLeaf(FilterBetween, json.Number("1"), json.Number("2"), Integer), false},
		{"date", dataLeaf(FilterLt, "2024-01-01", LocalDate), false},
		{"boolean", dataLeaf(FilterEq, true, Boolean), false},
	} {
		if got := planLeaf(t, tc.filter).SelectsEmptyText(); got != tc.want {
			t.Errorf("%s: SelectsEmptyText = %v, want %v", tc.name, got, tc.want)
		}
		p, err := Prepare(tc.filter)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := p.Match([]byte(`{"n":""}`), EntityMeta{}); got != tc.want {
			t.Errorf("%s: the kernel matches a stored \"\" = %v, want %v", tc.name, got, tc.want)
		}
	}
	// A presence test is no comparison with a text.
	for _, op := range []FilterOp{FilterIsNull, FilterNotNull} {
		if planLeaf(t, dataLeaf(op, nil, String)).SelectsEmptyText() {
			t.Errorf("%s: SelectsEmptyText = true, want false", op)
		}
	}
}
