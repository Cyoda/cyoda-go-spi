package spi

import (
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// LessByOrder is this engine's strict-less-than comparator for OrderSpec
// sequences: each spec in precedence order, missing/null last (both
// directions), with a final entity_id tiebreaker.
//
// For data paths and non-id meta fields, Kind fixes the comparison, and it is
// the order every backend's sort must give (memory, sqlite, postgres,
// commercial), so ordering on those fields matches across backends. A data
// path orders its own values first, by the class's key: under OrderNumeric the
// numbers by their [NumberSortValue], under OrderText the strings by their
// bytes, under OrderBool the booleans false before true, and under
// OrderTemporal the strings that parse as the spec's date or time type, by
// their instant at full precision. Two own values equal on the key tie. Any
// other present value comes next, grouped by JSON kind in a fixed order:
// numbers by their [NumberSortValue], strings by their bytes, booleans false
// before true, and objects and arrays, which tie. The groups keep their order
// in both directions, and Desc applies inside each group.
//
// For Source=SourceMeta, Path="id" — including the terminal tiebreaker —
// Kind is IGNORED: the comparator is this engine's BYTE-WISE canonical
// entity-ID order, a per-engine choice documented per backend and NOT
// required to be identical across backends (see OrderSpec's doc comment).
func LessByOrder(a, b *Entity, specs []OrderSpec) bool {
	for _, s := range specs {
		if decided, less := lessByOrderKey(a, b, s); decided {
			return less
		}
	}
	// Terminal fallback: entity_id ascending. When the last spec already
	// resolves to entity_id, the loop above always decides for distinct IDs
	// (ties only occur for the same entity), so this fallback is reached
	// only when it agrees with — or is moot alongside — that spec.
	return a.Meta.ID < b.Meta.ID
}

// lessByOrderKey decides ordering for a single key, fully applying direction
// and nulls-last. decided=false means the two are equal under this key
// (advance to the next key). A present value always precedes a missing/null
// one, and an own value one of another kind, regardless of Desc.
func lessByOrderKey(a, b *Entity, s OrderSpec) (decided, less bool) {
	av, aok := orderLeafValue(a, s)
	bv, bok := orderLeafValue(b, s)
	if !aok || !bok {
		if aok == bok {
			return false, false // both missing ⇒ equal
		}
		return true, aok // present (aok) sorts first, irrespective of Desc
	}
	if av.group != bv.group {
		return true, av.group < bv.group // irrespective of Desc
	}
	c := compareOrderValues(av, bv)
	if c == 0 {
		return false, false
	}
	if s.Desc {
		return true, c > 0
	}
	return true, c < 0
}

// orderGroup is where a present value sorts under a spec: the class's own
// values first, then the values of another kind, one group per JSON kind.
type orderGroup int

const (
	groupOwn       orderGroup = iota // the class's own values
	groupNumber                      // numbers under another class
	groupString                      // strings under another class
	groupBool                        // booleans under another class
	groupComposite                   // objects and arrays, which tie
)

// orderValue is one present sort key: its group, and the value it compares
// by, which kind says.
type orderValue struct {
	group orderGroup
	kind  orderValueKind
	at    time.Time
	num   float64
	str   string
	b     bool
}

// orderValueKind is what an orderValue compares by.
type orderValueKind int

const (
	byInstant orderValueKind = iota
	byNumber
	byBytes
	byBool
	byNothing
)

// compareOrderValues returns -1/0/1 for two present values of one group, which
// compare by one kind.
func compareOrderValues(av, bv orderValue) int {
	switch av.kind {
	case byInstant:
		return av.at.Compare(bv.at)
	case byNumber:
		return cmpOrderFloat(av.num, bv.num)
	case byBytes:
		return strings.Compare(av.str, bv.str)
	case byBool:
		return cmpOrderBool(av.b, bv.b)
	default: // objects and arrays
		return 0
	}
}

// NumberSortValue is the sort value of a JSON value under [OrderNumeric],
// given its raw JSON text: for a JSON number, the float64 it stands for
// ([JSONNumberFloat64]), so +Inf from 2^1024 − 2^970 up, −Inf from
// −(2^1024 − 2^970) down, +0 (never −0) up to 2^-1075 in magnitude, and
// otherwise the nearest float64; ok is false for any other value, which has
// no number to sort by. Every backend's numeric sort key gives this value for
// a stored number.
func NumberSortValue(raw string) (float64, bool) {
	raw = strings.Trim(raw, " \t\n\r")
	// A JSON value that starts with a minus sign or a digit is a number.
	if raw == "" || raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') || !gjson.Valid(raw) {
		return 0, false
	}
	return numberSortValue(raw), true
}

// numberSortValue is [NumberSortValue] of literal, a JSON number.
func numberSortValue(literal string) float64 {
	x := JSONNumberFloat64(literal)
	if x == 0 {
		return 0 // one zero: a SQL numeric has no negative zero
	}
	return x
}

// orderLeafValue resolves s.Path against e.Data through [ParseFilterPath] and
// [ResolvePath] — the same addressing rule every other resolver in the stack
// applies — rather than gjson.GetBytes's own path syntax, which resolves an
// all-digit segment against an ARRAY receiver as a positional index. A sort
// key never carries a subscript (see the plugin validators that reject one on
// an OrderSpec), so this is always a 0-or-1-value resolution: absent, or the
// single value the path names. The value's group and key follow
// [LessByOrder]: a stored number is read as its [NumberSortValue], and under
// OrderTemporal a stored string of the field's date or time type (s.Type) as
// that type.
func orderLeafValue(e *Entity, s OrderSpec) (orderValue, bool) {
	if s.Source == SourceMeta {
		return orderMetaLeaf(e, s.Path)
	}
	if s.Path == "" {
		// An empty Path addresses no field — legal only for a Filter tree
		// operator, never for a sort key, which always names one scalar
		// value per entity. ParseFilterPath("") legitimately succeeds with
		// a nil hop slice (that tree-operator convention), and
		// ResolvePath(data, nil) resolves a nil hop slice to the parsed
		// ROOT DOCUMENT — so without this guard an empty-Path OrderSpec
		// sorted by the entity's own document instead of being treated as
		// missing. See the identical guard in prepareNode
		// (prepared_filter.go) for the leaf-match side of the same defect.
		return orderValue{}, false
	}
	hops, err := ParseFilterPath(s.Path)
	if err != nil {
		return orderValue{}, false
	}
	results := ResolvePath(e.Data, hops)
	if len(results) != 1 {
		return orderValue{}, false
	}
	r := results[0]
	switch r.Type {
	case gjson.Number:
		return orderValue{group: strayUnless(s.Kind == OrderNumeric, groupNumber), kind: byNumber, num: numberSortValue(r.Raw)}, true
	case gjson.String:
		if s.Kind == OrderTemporal {
			if tv, ok := ParseTemporalSubtype(r.Str, s.Type); ok {
				return orderValue{group: groupOwn, kind: byInstant, at: tv.At()}, true
			}
		}
		return orderValue{group: strayUnless(s.Kind == OrderText, groupString), kind: byBytes, str: r.Str}, true
	case gjson.True, gjson.False:
		return orderValue{group: strayUnless(s.Kind == OrderBool, groupBool), kind: byBool, b: r.Type == gjson.True}, true
	case gjson.JSON:
		return orderValue{group: groupComposite, kind: byNothing}, true
	default: // absent, or JSON null
		return orderValue{}, false
	}
}

// strayUnless is groupOwn when own holds, and otherwise the stray group g.
func strayUnless(own bool, g orderGroup) orderGroup {
	if own {
		return groupOwn
	}
	return g
}

// orderMetaLeaf is the sort key of a meta field, which holds values of its own
// type only. The id compares by its bytes whatever the Kind.
func orderMetaLeaf(e *Entity, path string) (orderValue, bool) {
	text := func(s string) (orderValue, bool) {
		return orderValue{kind: byBytes, str: s}, s != ""
	}
	switch path {
	case "state":
		return text(e.Meta.State)
	case "transitionForLatestSave":
		return text(e.Meta.TransitionForLatestSave)
	case "transactionId":
		return text(e.Meta.TransactionID)
	case "id":
		return text(e.Meta.ID)
	case "creationDate":
		return orderTime(e.Meta.CreationDate)
	case "lastUpdateTime":
		return orderTime(e.Meta.LastModifiedDate)
	}
	return orderValue{}, false
}

// orderTime is the sort key of a temporal meta field: the date as the store
// stamped it, at full precision. An unset (zero) date is absent, so it sorts
// last rather than as the earliest instant.
func orderTime(t time.Time) (orderValue, bool) {
	if t.IsZero() {
		return orderValue{}, false
	}
	return orderValue{kind: byInstant, at: t}, true
}

func cmpOrderFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func cmpOrderBool(a, b bool) int {
	switch {
	case !a && b:
		return -1
	case a && !b:
		return 1
	default:
		return 0
	}
}
