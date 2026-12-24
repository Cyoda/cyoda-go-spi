package spi

import (
	"time"
)

// SearchOptions configures EntityStore.Search: bounding, ordering and
// scoping. There is no Offset: direct search does not paginate (async
// search does, over its persisted result-ID list).
type SearchOptions struct {
	ModelName    string
	ModelVersion string
	PointInTime  *time.Time

	// Limit is a bounded-or-fail cap on the matched set. Limit >= 1 is
	// REQUIRED; Limit <= 0 is a contract violation and the implementation
	// MUST return an error. See EntityStore.Search's doc comment — the full
	// contract is load-bearing.
	Limit   int
	OrderBy []OrderSpec

	// TrackingRead, when true and a transaction is active, records the
	// entities this search returns into the transaction's read-set, so
	// commit-time first-committer-wins validates them (a FOR-SHARE / locking
	// read, implemented optimistically). Default false: a plain snapshot
	// predicate read that records nothing. No-op when no transaction is
	// active. In-transaction search never prevents phantoms regardless of
	// this flag (see cyoda-go's docs/CONSISTENCY.md).
	//
	// Returned, not scanned: a row the filter excludes is never handed to the
	// caller and MUST NOT be recorded, whichever layer excluded it — a
	// storage predicate or an in-process re-check. Recording a
	// scanned-but-excluded row aborts the transaction on a concurrent commit
	// it never had a reason to conflict with. IterateOptions.TrackingRead
	// carries the identical rule, per yielded row.
	TrackingRead bool

	// UniqueKeys are the unique keys of the model searched, as its stored
	// model holds them; nil when the caller gives none. A store may find the
	// candidate rows of a search through the claims of one of them
	// ([PlanKeyLookup]) and still applies the filter to every row it finds,
	// so the result is the same with or without them. The claims cover the
	// current committed state only: a search at a PointInTime does not use
	// them, and inside a transaction they miss the transaction's own writes
	// and, at a snapshot older than the claims, the snapshot's holder of a
	// value a later commit moved. See "Unique keys" in the package doc.
	//
	// The slice is read-only: it is the model's keys as the engine holds
	// them, shared with its model cache, and a store must not modify it.
	UniqueKeys []UniqueKey
}

// OrderKind selects the canonical comparison applied to a sort key. For data
// paths and non-id meta fields, every backend (memory, sqlite, postgres,
// commercial) applies the same comparison for a given Kind (byte-order text,
// IEEE-754 numeric, bool false<true, chronological instant), so ordering on
// those fields matches across backends. It does NOT apply to entity-ID
// ordering: see OrderSpec for the Path="id" case, where Kind is ignored and
// the comparator is the engine's own canonical ID order instead. The zero
// value is OrderText (byte-order string comparison).
type OrderKind int

const (
	OrderText     OrderKind = iota // byte order: BINARY / COLLATE "C" / bytes.Compare
	OrderNumeric                   // a number's NumberSortValue; numbers first (data paths: see OrderSpec)
	OrderBool                      // false < true
	OrderTemporal                  // chronological, at full precision (data paths: see OrderSpec.Type)
)

// OrderSpec is one sort key. Path is a scalar leaf: a dotted data path
// (Source=SourceData) or a canonical meta field name (Source=SourceMeta) —
// one of: state, creationDate, lastUpdateTime, transitionForLatestSave,
// transactionId, id. Kind fixes the cross-backend comparison for every path
// except one: for Source=SourceMeta, Path="id" the comparator is the
// engine's canonical entity-ID order — one total, stable, deterministic
// order per engine, documented per backend, and NOT required to be
// identical across backends — and Kind is ignored for that path. Absent/null
// values sort last. When OrderBy is empty the default order is the engine's
// canonical entity-ID order (engine-specific, documented per backend).
//
// Under OrderTemporal on a data path, Type is the one date or time type the
// field declares, and the caller has to set it: a stored string is read as
// that type ([ParseTemporalSubtype]) and orders by its [TemporalValue.At]. A
// present value that is not of that type sorts after every value that is, and
// before absent ones, in both directions; such values order by their text.
// With no date or time type in Type, that is every value. A field that
// declares several string-kind types has no single chronological order: it
// sorts with Kind OrderText. Type is not read for any other Kind, nor for a
// meta path.
//
// Under OrderNumeric on a data path a stored number orders by its
// [NumberSortValue]. A present value that is no number sorts after every
// number, and before absent ones, in both directions; such values order by
// their text.
type OrderSpec struct {
	Path   string
	Source FieldSource
	Desc   bool
	Kind   OrderKind
	Type   DataType
}
