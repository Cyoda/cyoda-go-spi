package spi

import (
	"bytes"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// LessByOrder is this engine's strict-less-than comparator for OrderSpec
// sequences: each spec in precedence order, missing/null last (both
// directions), with a final entity_id tiebreaker.
//
// For data paths and non-id meta fields, Kind fixes the comparison (byte
// order text, a number's [NumberSortValue], bool false<true, chronological
// instant; under the numeric and temporal classes a value of another kind
// after those of the class, by its text) and every backend (memory, sqlite,
// postgres, commercial) applies the same comparison for a given Kind, so
// ordering on those fields matches across backends. It mirrors the SQL ORDER BY built by plugins/sqlite/searcher.go
// and plugins/postgres/searcher.go's orderByFieldExpr for that shared-Kind
// subset.
//
// For Source=SourceMeta, Path="id" — including the terminal tiebreaker —
// Kind is IGNORED: the comparator is this engine's BYTE-WISE canonical
// entity-ID order, a per-engine choice documented per backend and NOT
// required to be identical across backends (see OrderSpec's doc comment).
// Ported from internal/domain/search/ordersort.go (sortEntities/lessByKey).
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
// one regardless of Desc.
func lessByOrderKey(a, b *Entity, s OrderSpec) (decided, less bool) {
	av, aok := orderLeafValue(a, s)
	bv, bok := orderLeafValue(b, s)
	if !aok || !bok {
		if aok == bok {
			return false, false // both missing ⇒ equal
		}
		return true, aok // present (aok) sorts first, irrespective of Desc
	}
	if av.ranked() != bv.ranked() {
		// A value of the ordering class's own kind (a number, or a date or
		// time of the field's type) sorts before one that is not,
		// irrespective of Desc.
		return true, av.ranked()
	}
	var c int
	if s.Source == SourceMeta && s.Path == "id" {
		// Entity-ID ordering is the engine's canonical byte-wise order, not
		// a Kind-selected comparison: Kind is ignored for this path.
		c = bytes.Compare([]byte(av.r.String()), []byte(bv.r.String()))
	} else {
		c = compareOrderValues(av, bv, s.Kind)
	}
	if c == 0 {
		return false, false
	}
	if s.Desc {
		return true, c > 0
	}
	return true, c < 0
}

// orderValue is one present sort key: a date or time at full precision when
// dated, a number's [NumberSortValue] when numbered, else the JSON value r.
type orderValue struct {
	r        gjson.Result
	at       time.Time
	dated    bool
	num      float64
	numbered bool
}

// ranked reports whether the value is of the ordering class's own kind, which
// sorts before every other present value.
func (v orderValue) ranked() bool { return v.dated || v.numbered }

// compareOrderValues returns -1/0/1 for two present values, both ranked or
// neither. Dates compare chronologically, with nothing cut, and numbers by
// their sort value; other values compare under the ordering class.
func compareOrderValues(av, bv orderValue, kind OrderKind) int {
	switch {
	case av.dated:
		return av.at.Compare(bv.at)
	case av.numbered:
		return cmpOrderFloat(av.num, bv.num)
	case kind == OrderBool:
		return cmpOrderBool(av.r.Bool(), bv.r.Bool())
	default: // OrderText, and under OrderNumeric or OrderTemporal a value of another kind
		return bytes.Compare([]byte(av.r.String()), []byte(bv.r.String()))
	}
}

// NumberSortValue is the sort value of a JSON value under [OrderNumeric],
// given its raw JSON text: for a JSON number, the float64 it stands for
// ([JSONNumberFloat64]), so +Inf from 2^1024 − 2^970 up, −Inf from
// −(2^1024 − 2^970) down, 0 up to 2^-1075 in magnitude, and otherwise the
// nearest float64; ok is false for any other value, which has no number to
// sort by. Every backend's numeric sort key gives this value for a stored
// number.
func NumberSortValue(raw string) (float64, bool) {
	raw = strings.Trim(raw, " \t\n\r")
	// A JSON value that starts with a minus sign or a digit is a number.
	if raw == "" || raw[0] != '-' && (raw[0] < '0' || raw[0] > '9') || !gjson.Valid(raw) {
		return 0, false
	}
	return JSONNumberFloat64(raw), true
}

// orderLeafValue resolves s.Path against e.Data through [ParseFilterPath] and
// [ResolvePath] — the same addressing rule every other resolver in the stack
// applies — rather than gjson.GetBytes's own path syntax, which resolves an
// all-digit segment against an ARRAY receiver as a positional index. A sort
// key never carries a subscript (see the plugin validators that reject one on
// an OrderSpec), so this is always a 0-or-1-value resolution: absent, or the
// single value the path names. Under OrderTemporal a stored string of the
// field's date or time type (s.Type) is read as that type. A stored number is
// read as its [NumberSortValue]: under OrderNumeric that is its key, and under
// any other class its text, when not all digits, is that value's.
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
	if !r.Exists() || r.Type == gjson.Null {
		return orderValue{}, false
	}
	if s.Kind == OrderTemporal && r.Type == gjson.String {
		if tv, ok := ParseTemporalSubtype(r.Str, s.Type); ok {
			return orderValue{at: tv.At(), dated: true}, true
		}
	}
	if r.Type == gjson.Number {
		x, _ := NumberSortValue(r.Raw)
		if s.Kind == OrderNumeric {
			return orderValue{num: x, numbered: true}, true
		}
		// The text of a number that is not all digits is that of its value,
		// which gjson's own reading misses for some literals.
		r.Num = x
	}
	return orderValue{r: r}, true
}

func orderMetaLeaf(e *Entity, path string) (orderValue, bool) {
	text := func(s string) (orderValue, bool) {
		return orderValue{r: gjson.Result{Type: gjson.String, Str: s}}, s != ""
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
	return orderValue{at: t, dated: true}, true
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
