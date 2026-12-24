package spi

import (
	"slices"
	"strings"
	"time"
)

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
//
// # Which way a query may err
//
// A pushed predicate may select too many rows, never too few. One that selects
// more than the kernel matches is a [LeafSuperset], whose extra rows the
// re-check drops. One that misses a row is wrong, for no re-check brings the
// row back. Every Op here is a positive operator or a presence test.
//
// A test of the plain stored text on a field that also declares a date or time
// type errs the allowed way ([LeafView.StoredTextSelectsDates]). It also
// selects stored dates, which are text to the query language and no String to
// the kernel. A backend may classify such a leaf LeafExact only if its query
// excludes every stored string that StringTypeOf types as a date or time;
// otherwise the leaf is at most LeafSuperset. An EQ test needs nothing more to
// exclude them: text equal to the operand has the operand's type.
//
// A date, time or UUID leaf compares the value, not the text. A test of the
// plain stored text can miss rows there: two spellings of one value are two
// texts. A date or time leaf on a data field is pushed only over a key that
// reads each stored string as [ParseTemporalSubtype] reads it as the
// condition's type, and is no key for any other value; the stored strings it
// reads as that type are those [StringTypeOf] types as it. A UUID leaf on a
// data field is not pushed ([LeafView.ParsesStoredText]). A comparison of
// values that is coarser than the operand, for example at microseconds, is a
// LeafSuperset only if it rounds outward: a lower bound down, an upper bound
// up, an exclusive bound made inclusive, and EQ turned into the range that
// holds the operand. This applies to creationDate and lastUpdateTime too: an
// operand may be finer than the precision the store stamps with.
//
// For a negative operator (NOT_EQUAL, the NOT_ and the INOT_ forms) the same
// test errs the forbidden way. The operator matches every present value of
// another type, so on [ZonedDateTime, String] NOT_CONTAINS "2024" matches the
// stored "2024-01-01T00:00:00Z", which a test of the plain text leaves out.
// [PlanPushdown] therefore pushes no negative operator, and no view holds one.
// A plugin that renders one on its own has to select those date-typed rows as
// well, and every other present value that is not of the operand's type.
//
// # Built-in fields
//
// A leaf with Source [SourceMeta] has the type its [MetaField] states. An empty
// state, transitionForLatestSave or transactionId is an absent value: IS_NULL
// matches it and nothing else does. A backend that stores it as an empty text
// reads that text as absent in every leaf, not only in a presence test: it
// sorts before every other text and starts with the empty operand
// ([LeafView.SelectsEmptyText]). A date operand may be finer than the units the
// store's column has ([StoredInstantCondition]).
type LeafView struct {
	Kind   LeafKind
	Op     FilterOp
	Source FieldSource
	Path   string

	// OperandType is the operand's type on the field: the type that
	// [StringTypeOf] gives a string, Boolean, or the declared numeric type of a
	// number. It is String for LeafStringOp, and the zero DataType, which says
	// nothing, for LeafUnary.
	OperandType DataType
	// Declared are the field's declared types ([Filter.Declared]).
	Declared []DataType

	// LeafCompare. A numeric condition carries its own op, which folding the
	// operand to a type's whole numbers or range may change. A temporal
	// condition carries its own op field too, which always equals Op. Every
	// condition in Others is compared with Op. A stored number also has to be
	// one its condition's type admits ([NumericAdmissionOf]).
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
//   - UUIDType: Value is a uuid.UUID, compared with stored text that is a UUID
//     in its 36-character hyphenated form, in either case. The built-in id and
//     transactionId hold a UUID in its canonical form, so there it is also a
//     comparison with the text of Value.String().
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

// TemporalRange holds the bounds of a range over one date or time type. Both
// bounds are values of that type at full precision ([TemporalValue.At]); a
// stored value of another type takes no part.
type TemporalRange struct {
	Type   DataType
	Lo, Hi time.Time
}

// StringRange holds the bounds of a range over text, in byte order.
type StringRange struct {
	Lo, Hi string
}

// ParsesStoredText reports whether the leaf is a UUID condition on a data
// field, which a backend leaves to the kernel ([LeafResidual]). It compares the
// UUID a stored string denotes, and not its text: several spellings denote one
// UUID, so a test of the stored text can miss rows and is not even a
// [LeafSuperset]. Model discovery never declares UUID on a data field, so no
// request reaches this leaf. It is false for a built-in field, whose store
// holds a UUID in one spelling, and for a date or time condition, which a
// backend pushes over a date key (see "Which way a query may err" on
// [LeafView]).
//
// [LeafView.StoredTextSelectsDates] is the opposite case: there the leaf
// compares text, and a test of the stored text can only select too many rows.
// At most one of the two is true.
func (l LeafView) ParsesStoredText() bool {
	return l.Source == SourceData && l.OperandType == UUIDType
}

// StoredTextSelectsDates reports whether a test of the plain stored text
// selects rows the kernel does not match: the leaf compares text (a text
// operator, or an operand of type String) on a field that also declares a date
// or time type, by any operator but EQ. Such a test also selects the stored
// strings [StringTypeOf] types as a date or time, which are no String to the
// kernel, so a backend whose query does not exclude them classifies the leaf
// [LeafSuperset]. Under EQ text equal to the operand has the operand's type.
// See "Which way a query may err" on [LeafView].
func (l LeafView) StoredTextSelectsDates() bool {
	return l.OperandType == String && l.Op != FilterEq && slices.ContainsFunc(l.Declared, isTemporalSubtype)
}

// SelectsEmptyText reports whether the leaf's text comparison selects the empty
// text. On a text column that holds an absent built-in field as the empty text
// such a comparison selects absent values, so the query has to leave them out;
// any other comparison leaves them out by itself. It is false for a leaf that
// compares no text, a presence test among them.
func (l LeafView) SelectsEmptyText() bool {
	switch l.Kind {
	case LeafStringOp: // every text contains, starts and ends with the empty one
		return l.Operand == ""
	case LeafCompare:
		for _, c := range l.Others {
			if operand, ok := c.Value.(string); ok {
				return cmpResult(strings.Compare("", operand), l.Op)
			}
		}
	case LeafBetween:
		if r := l.StringRange; r != nil {
			return rangeMatch(strings.Compare(r.Lo, ""), strings.Compare("", r.Hi), l.Op == FilterBetweenInclusive)
		}
	}
	return false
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
//     IS_NULL, NOT_NULL, BETWEEN and BETWEEN_INCLUSIVE. Every negative
//     operator is among these: it matches each present value of another type
//     than the operand's, and a query that misses one loses the row for good
//     (see [LeafView]);
//   - a path with a [*] subscript, which holds when some element does.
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
		FilterContains, FilterStartsWith, FilterEndsWith,
		FilterIsNull, FilterNotNull,
		FilterBetween, FilterBetweenInclusive:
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
	v := LeafView{
		Op: n.op, Source: n.source, Path: n.path,
		OperandType: n.exp.operandType, Declared: slices.Clone(n.exp.declared),
	}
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
		v.TemporalRanges = slices.Clone(n.exp.tempRanges)
		if n.exp.strBetween {
			v.StringRange = &StringRange{Lo: n.exp.strLo, Hi: n.exp.strHi}
		}
	}
	return v
}
