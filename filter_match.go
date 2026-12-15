package spi

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/tidwall/gjson"
)

// --- Filter operand and meta-value plumbing ---
//
// The helpers below are what the prepared evaluator (prepared_filter.go)
// uses; the sqlite/postgres post-filter steps reach them transitively
// through spi.Prepare/Match rather than calling them directly.

// metaGjsonResult bridges a SourceMeta value into a gjson.Result so the kernel
// classifies it uniformly with data values. It reuses extractFilterMetaValue for
// the canonical meta keyset, then JSON-encodes the value and parses it: a meta
// string becomes a gjson String, a numeric meta a gjson Number, and a time.Time
// an RFC3339 String the kernel's temporal branch parses (the domain stamps
// Declared=[ZonedDateTime] for temporal meta leaves).
//
// An absent meta path — or a present-but-unset zero time.Time — yields a
// non-existent Result so the kernel treats it as absent/null (IS_NULL true;
// every binary op, negatives included, a non-match). The zero-time exclusion
// preserves the invariant that an unset creationDate/lastUpdateTime is "no
// value", not a comparable ~year-1 instant.
func metaGjsonResult(path string, meta EntityMeta) (gjson.Result, bool) {
	v, found := extractFilterMetaValue(path, meta)
	if !found || v == nil {
		return gjson.Result{}, false
	}
	if t, ok := v.(time.Time); ok && t.IsZero() {
		return gjson.Result{}, false
	}
	b, err := json.Marshal(v)
	if err != nil {
		return gjson.Result{}, false
	}
	return gjson.ParseBytes(b), true
}

// OperandString writes a text-operator operand — a fragment or a pattern —
// as the text it is matched with: a string as itself, a json.Number in its
// exact lexical form, a bool as "true" or "false", and a nil operand as the
// empty string.
//
// It is for text-operator fragments and patterns only. A comparison operand
// keeps its JSON kind and is never stringified: [ExpandLeaf] takes it as it
// is, and the string "7" and the number 7 are different operands.
func OperandString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case json.Number:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}

// extractFilterMetaValue resolves a SourceMeta Filter path against meta. Its
// cases are exactly the canonical meta field names ([MetaFieldNames]): the one
// meta vocabulary below the API. A backend's storage spelling of a field (a
// column name such as entity_id or created_at) is not a meta path, and a path
// outside these names is not found.
func extractFilterMetaValue(path string, meta EntityMeta) (any, bool) {
	switch path {
	case "id":
		return meta.ID, true
	case "state":
		return meta.State, true
	case "creationDate":
		return meta.CreationDate, true // time.Time (temporal)
	case "lastUpdateTime":
		return meta.LastModifiedDate, true // time.Time (temporal)
	case "transitionForLatestSave":
		return meta.TransitionForLatestSave, true
	case "transactionId":
		return meta.TransactionID, true
	default:
		return nil, false
	}
}

// isRecognizedMetaPath reports whether path is a member of the closed meta
// vocabulary extractFilterMetaValue recognizes — checked by asking
// extractFilterMetaValue itself whether it would find path at all, against a
// zero-value EntityMeta. Its "found" return is decided purely by path
// membership in the switch above, never by the receiver's field values (every
// explicit case returns true regardless of whether that field happens to be
// the type's zero value), so calling it with a placeholder EntityMeta is safe
// and keeps this a single source of truth rather than a second, driftable
// keyset. Used by prepareNode to reject a SourceMeta leaf whose Path is empty
// or unrecognized (ErrUnevaluableLeaf) before Match ever resolves it to
// silent not-found.
func isRecognizedMetaPath(path string) bool {
	_, found := extractFilterMetaValue(path, EntityMeta{})
	return found
}

// timeToMicro converts a time.Time to microseconds since Unix epoch.
//
// The t.IsZero() guard is intentional: a zero time.Time is year 1
// (0001-01-01 UTC), which UnixMicro() reports as a very large negative
// number (~-62,135,596,800,000,000), not 0. Without the guard, ordering on
// creationDate/lastUpdateTime of a zero-time entity would silently classify
// it as "much earlier than any valid timestamp" rather than "unset/sentinel
// zero".
func timeToMicro(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMicro()
}
