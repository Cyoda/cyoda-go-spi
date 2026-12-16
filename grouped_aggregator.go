package spi

import (
	"context"
	"time"
)

// GroupedAggregator is an optional capability on a storage backend that
// answers a grouped-stats query natively (e.g. via SQL GROUP BY).
//
// May decline a specific request shape via ErrAggregationNotPushdownable;
// the caller (typically the service layer) should then fall through to
// the streaming-tally path via EntityStore.Iterate.
//
// The groups and their keys are the ones [GroupKeyValue] gives for the
// entities the filter matches, key for key and Go type for Go type: the
// number 5 is a json.Number and never the string "5". An implementation that
// cannot produce them for a request declines it and never approximates, for
// example when it cannot tell two long numbers apart, or cannot type a stored
// string as a date. Where GroupKeyValue answers [ErrStaleSchema], it returns
// that error or declines. The order of the buckets is the caller's, by count
// and then by [CompareGroupKeyValue] on each dimension.
type GroupedAggregator interface {
	GroupedAggregate(
		ctx context.Context,
		model ModelRef,
		groupBy []GroupExpr,
		filter Filter,
		opts GroupedAggregationsOptions,
	) ([]GroupedAggregateBucket, error)
}

// GroupExprKind selects between the lifecycle state and a scalar data path.
type GroupExprKind int

const (
	// GroupExprState groups by the entity's lifecycle state.
	GroupExprState GroupExprKind = iota
	// GroupExprDataPath groups by a scalar JSONPath into entity data.
	GroupExprDataPath
)

// GroupExpr is one dimension of the group-by.
type GroupExpr struct {
	Kind GroupExprKind
	// Path is the path of the grouped value in entity data, without a "$."
	// prefix; only meaningful when Kind == GroupExprDataPath.
	Path string
	// Declared is the set of types the model's schema declares at Path,
	// filled in by the caller. It decides whether a stored string is a date, a
	// time or text ([StringTypeOf]), and so its key. It is not read for
	// GroupExprState.
	Declared []DataType
}

// AggregateOp enumerates the supported per-bucket aggregations.
type AggregateOp string

const (
	AggSum AggregateOp = "sum"
	AggAvg AggregateOp = "avg"
	AggMin AggregateOp = "min"
	AggMax AggregateOp = "max"
	// AggStdev is sample standard deviation (n-1 denominator).
	AggStdev AggregateOp = "stdev"
)

// AggregateExpr is one requested aggregation.
type AggregateExpr struct {
	Op    AggregateOp
	Field string // scalar JSONPath
	// Alias is the response key. If blank, the server synthesizes
	// <op>_<field>.
	Alias string
}

// GroupedAggregationsOptions parameterizes the GroupedAggregate call.
type GroupedAggregationsOptions struct {
	PointInTime *time.Time
	// MaxBuckets is the result cardinality ceiling. MUST be > 0; the SPI
	// does not define semantics for zero or negative values, and the
	// caller (typically the service layer) is responsible for applying a
	// default when the user omits the value. Implementations MUST return
	// ErrGroupCardinalityExceeded if the result would exceed this count.
	MaxBuckets   int
	Aggregations []AggregateExpr
}

// GroupKeyEntry is one (path, value) pair in a bucket's key.
type GroupKeyEntry struct {
	// Path names the dimension of the request the entry belongs to: "state"
	// for GroupExprState, and GroupExpr.Path unchanged, so without a "$."
	// prefix, for GroupExprDataPath.
	Path string
	// Value is the typed key [GroupKeyValue] gives: a json.Number in the
	// spelling of [CanonicalNumberKey], a bool, a string (text, or a date or
	// time in the spelling of [TemporalValue.Canonical]), or nil for an
	// absent value, null, an empty state, an object and an array.
	Value any
}

// GroupedAggregateBucket is one row of the grouped-stats result.
type GroupedAggregateBucket struct {
	// GroupKey is ordered, matching the request groupBy order.
	GroupKey []GroupKeyEntry
	Count    int64
	// Aggregations maps alias to float64 or nil. nil means the bucket had
	// zero numeric samples for that field (fewer than two for AggStdev).
	//
	// A float64 that is not a finite number (NaN or ±Inf) makes the caller
	// answer the whole request through its own tally over
	// EntityStore.Iterate instead of this result. For a value it cannot
	// compute exactly — for example a running sum or a square that leaves
	// float64 on the way to a finite result, or one that falls below
	// float64's normal numbers — an implementation returns a value that is
	// not finite, or declines the request with ErrAggregationNotPushdownable,
	// and never returns a finite value standing in for the true one.
	//
	// Carried as any rather than *float64 to leave room for future
	// non-numeric aggregations (mode, percentile_bucket, etc.) without
	// breaking the SPI surface.
	Aggregations map[string]any
}
