package spi

import "slices"

// pushdown.go splits a filter into the part a storage plugin's query language
// answers and the part the kernel re-checks. The split depends on the filter
// alone, so it is defined once, here. A plugin supplies two things: how well
// its query language can answer one leaf ([LeafClass]), and the rendering of
// the tree it gets back.

// LeafClass is how a plugin's query language answers one leaf.
type LeafClass int

const (
	// LeafResidual: the leaf is not pushed; the kernel alone decides it.
	LeafResidual LeafClass = iota
	// LeafSuperset: the pushed predicate selects every row the kernel
	// matches and may select more, so the kernel re-checks every candidate.
	LeafSuperset
	// LeafExact: the pushed predicate selects a row if and only if the kernel
	// matches it.
	LeafExact
)

// LeafKind is the operator family of a leaf. It says which fields of a
// [LeafView] carry its operand.
type LeafKind int

const (
	LeafUnary    LeafKind = iota // IS_NULL, NOT_NULL: no operand
	LeafStringOp                 // CONTAINS, STARTS_WITH, ENDS_WITH: Operand, tested on the stored text the field types as STRING
	LeafCompare                  // EQ, GT, GTE, LT, LTE: Numeric, Temporal, Others
	LeafBetween                  // BETWEEN, BETWEEN_INCLUSIVE: the three ranges
)

// LeafView is a read-only view of one leaf as the kernel evaluates it: the
// operand already resolved against the field's declared types. A planner
// renders this and never [Filter.Value] or [Filter.Values], so the type rules
// are applied once and the pushed predicate cannot read the operand
// differently from the re-check. Everything in it is a copy: changing it does
// not change the filter.
//
// The conditions are those of one family, the operand's: a number operand
// gives Numeric or NumericRange, a boolean the Boolean condition in Others,
// and a string operand the conditions of the one type [StringTypeOf] gives it
// on the field. A stored value is tested only against conditions of its own
// type; a stored value of any other type matches no condition here.
//
//   - A number is tested against Numeric, or NumericRange.
//   - Text is typed with [StringTypeOf] over the field's declared types, and
//     is tested against the conditions of that type only: Temporal or
//     TemporalRanges of its temporal type, or the String or UUIDType
//     condition in Others, or StringRange for String. A ZonedDateTime
//     condition does not match a stored "2024-01-01", which is a LocalDate;
//     a String condition does not match a stored "2024-01-01T00:00:00Z" on a
//     field that declares ZonedDateTime, which is a ZonedDateTime there.
//   - A boolean is tested against the Boolean condition in Others.
type LeafView struct {
	Kind   LeafKind
	Op     FilterOp
	Source FieldSource
	Path   string

	// LeafCompare. A numeric condition carries its own op, which folding the
	// operand to a type's whole numbers or range may change; a temporal
	// condition carries Op; every condition in Others is compared with Op. A
	// stored number also has to be one its condition's type admits
	// ([NumericAdmissionOf]).
	Numeric  []NumericSubCondition
	Temporal []TemporalSubCondition
	Others   []OtherCondition

	// LeafBetween: nil or empty when the family does not take part. Op says
	// whether the bounds are exclusive or inclusive.
	NumericRange   *NumericRange
	TemporalRanges []TemporalRange
	StringRange    *StringRange

	// LeafStringOp.
	Operand string
}

// OtherCondition is the operand as one declared type that is neither numeric
// nor temporal. By Type:
//
//   - String: Value is a string, compared in byte order.
//   - Boolean: Value is a bool, compared with a stored boolean.
//   - UUIDType: Value is a uuid.UUID, compared with stored text that parses as
//     a UUID.
//
// Boolean and UUIDType have equality only: an ordering op on such an operand
// is refused.
type OtherCondition struct {
	Type  DataType
	Value any
}

// NumericRange holds the bounds of a range over numbers. A stored number takes
// part when at least one of Types admits it ([NumericAdmissionOf]). The bounds
// are as written: not folded to whole numbers, not limited to a type's range.
type NumericRange struct {
	Types  []DataType
	Lo, Hi Decimal
}

// TemporalRange holds the bounds of a range over one temporal type. Both
// bounds are values of that type, as the epoch milliseconds of each
// ([TemporalValue.Millis]); a stored value of another type takes no part.
type TemporalRange struct {
	Type               DataType
	LoMillis, HiMillis int64
}

// StringRange holds the bounds of a range over text, in byte order.
type StringRange struct {
	Lo, Hi string
}

// ParsesStoredText reports whether the kernel has to parse the stored string
// to decide this leaf: a data field compared as a temporal or a UUID.
// Several spellings denote one such value, so a comparison over the stored
// text can miss rows.
func (l LeafView) ParsesStoredText() bool {
	if l.Source != SourceData {
		return false
	}
	if len(l.Temporal) > 0 || len(l.TemporalRanges) > 0 {
		return true
	}
	return slices.ContainsFunc(l.Others, func(c OtherCondition) bool {
		return c.Type == UUIDType
	})
}

// PushNode is one node of a pushed predicate: a FilterAnd or FilterOr group
// with at least one child, or a leaf. Leaf is set exactly on leaves, and Op is
// then the leaf's op.
type PushNode struct {
	Op       FilterOp
	Children []PushNode
	Leaf     *LeafView
}

// Pushdown is a filter split for a storage plugin.
//
// Pushed selects every row the filter matches. Residual is the whole filter,
// not the part left out of Pushed, because a superset leaf's extra rows are
// dropped only by evaluating that leaf again. It is nil exactly when Pushed
// alone decides the filter, and only then may a plugin skip the re-check, push
// a row limit, or aggregate in its query language.
type Pushdown struct {
	Pushed   *PushNode       // nil: no predicate to push
	Residual *PreparedFilter // nil: no row needs a re-check
}

// PlanPushdown prepares f and splits it. It returns [Prepare]'s error
// unchanged, for every shape of filter: a leaf that cannot be evaluated is
// never planned around. The zero Filter matches everything and gives the zero
// Pushdown.
//
// classify judges one leaf. It is asked only about a leaf that could be pushed
// by some query language. Never pushed, and not asked about, are:
//
//   - an op other than EQ, GT, GTE, LT, LTE, CONTAINS, STARTS_WITH, ENDS_WITH,
//     IS_NULL, NOT_NULL, BETWEEN and BETWEEN_INCLUSIVE;
//   - a path with a [*] subscript, which holds when some element does;
//   - a string op on a temporal meta field, which has no stored text.
//
// An AND pushes the children it can. An OR is pushed only whole: a child left
// out would drop the rows only that child matches. A NOT is never pushed:
// inverting a superset would drop rows. An empty AND matches everything, so at
// the root or inside an AND it disappears. An empty OR, and an OR with an empty
// group anywhere below it, is left to the kernel.
func PlanPushdown(f Filter, classify func(LeafView) LeafClass) (Pushdown, error) {
	prepared, err := Prepare(f)
	if err != nil {
		return Pushdown{}, err
	}
	if prepared.root == nil {
		return Pushdown{}, nil
	}
	s := pushdownSplit{classify: classify}
	plan := Pushdown{Pushed: s.split(prepared.root)}
	if s.recheck {
		plan.Residual = &prepared
	}
	return plan, nil
}

// pushdownSplit is the state of one PlanPushdown walk.
type pushdownSplit struct {
	classify func(LeafView) LeafClass
	// recheck is set when anything was left out or pushed as a superset.
	recheck bool
}

// split returns the part of n that can be pushed, nil when there is none.
func (s *pushdownSplit) split(n *preparedNode) *PushNode {
	switch n.op {
	case FilterAnd:
		var pushed []PushNode
		for i := range n.children {
			if c := s.split(&n.children[i]); c != nil {
				pushed = append(pushed, *c)
			}
		}
		return pushGroupOf(FilterAnd, pushed)
	case FilterOr:
		return s.whole(n)
	case FilterNot:
		s.recheck = true
		return nil
	}
	return s.leaf(n)
}

// whole returns n pushed in full, or nil when any part of it cannot be.
func (s *pushdownSplit) whole(n *preparedNode) *PushNode {
	switch n.op {
	case FilterAnd, FilterOr:
		pushed := make([]PushNode, 0, len(n.children))
		for i := range n.children {
			c := s.whole(&n.children[i])
			if c == nil {
				return nil
			}
			pushed = append(pushed, *c)
		}
		if len(pushed) == 0 {
			s.recheck = true
		}
		return pushGroupOf(n.op, pushed)
	case FilterNot:
		s.recheck = true
		return nil
	}
	return s.leaf(n)
}

// leaf returns n pushed, or nil when it is left to the kernel.
func (s *pushdownSplit) leaf(n *preparedNode) *PushNode {
	if !isPushableLeaf(n) {
		s.recheck = true
		return nil
	}
	view := viewOf(n)
	switch s.classify(view) {
	case LeafExact:
	case LeafSuperset:
		s.recheck = true
	default:
		s.recheck = true
		return nil
	}
	return &PushNode{Op: n.op, Leaf: &view}
}

// pushGroupOf groups pushed children: none is nothing to push, and an AND of
// one child is that child.
func pushGroupOf(op FilterOp, children []PushNode) *PushNode {
	if len(children) == 0 {
		return nil
	}
	if op == FilterAnd && len(children) == 1 {
		return &children[0]
	}
	return &PushNode{Op: op, Children: children}
}

// isPushableLeaf is the rule [PlanPushdown] states for the leaves a classifier
// is asked about.
func isPushableLeaf(n *preparedNode) bool {
	switch n.op {
	case FilterEq, FilterGt, FilterGte, FilterLt, FilterLte,
		FilterIsNull, FilterNotNull,
		FilterBetween, FilterBetweenInclusive:
	case FilterContains, FilterStartsWith, FilterEndsWith:
		if n.source == SourceMeta && IsTemporalMetaField(n.path) {
			return false
		}
	default:
		return false
	}
	for _, hop := range n.hops {
		for _, sub := range hop.Subs {
			if sub.Wildcard {
				return false
			}
		}
	}
	return true
}

// viewOf copies n's expansion into a view.
func viewOf(n *preparedNode) LeafView {
	v := LeafView{Op: n.op, Source: n.source, Path: n.path}
	switch n.exp.kind {
	case kindUnary:
		v.Kind = LeafUnary
	case kindStringOp:
		v.Kind = LeafStringOp
		v.Operand = n.exp.strOperand
	case kindCompare:
		v.Kind = LeafCompare
		v.Numeric = slices.Clone(n.exp.numeric)
		v.Temporal = slices.Clone(n.exp.temporal)
		for _, c := range n.exp.others {
			v.Others = append(v.Others, OtherCondition{Type: c.typ, Value: c.val})
		}
	case kindBetween:
		v.Kind = LeafBetween
		if n.exp.family == familyNumber {
			v.NumericRange = &NumericRange{Types: slices.Clone(n.exp.numTypes), Lo: n.exp.numLo, Hi: n.exp.numHi}
		}
		for _, r := range n.exp.tempRanges {
			v.TemporalRanges = append(v.TemporalRanges, TemporalRange{Type: r.typ, LoMillis: r.lo, HiMillis: r.hi})
		}
		if n.exp.strBetween {
			v.StringRange = &StringRange{Lo: n.exp.strLo, Hi: n.exp.strHi}
		}
	}
	return v
}
