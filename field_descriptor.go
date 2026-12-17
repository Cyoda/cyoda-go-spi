package spi

// FieldDescriptor is a flat representation of a single leaf field in a model's
// schema tree — one entry of the flattened "fields map" keyed by JSONPath.
//
// It lives here, rather than in the engine's model package, for the same
// reason DataType does (see datatype.go): the search leaf-comparison kernel
// and [ConditionToFilter] both need it. The engine's schema.FieldDescriptor
// is an alias of this type.
type FieldDescriptor struct {
	// Path is the leaf's key in the flattened field view, in the model
	// tree's JSONPath convention: a "$." prefix, and array hops rendered as
	// "[*]" (e.g. "$.name", "$.items[*].price"). The convention is
	// load-bearing, not cosmetic — a lookup that misses yields empty Types,
	// which the kernel treats as described on [ConditionToFilter].
	Path string

	// Types is the declared type set for the leaf — what [Filter.Declared]
	// carries and what the kernel dispatches on. Empty is meaningful and
	// dangerous: see [ConditionToFilter].
	Types []DataType

	// IsArray marks a leaf reached directly as an array's element type.
	IsArray bool
}
