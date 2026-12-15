package spi

import (
	"math"

	"github.com/tidwall/gjson"
)

// GroupKeyValue is the value of the group-by dimension g for entity e, the
// one rule by which the engine's tally and a plugin that groups in process
// key their buckets.
//
// For GroupExprState it is the entity's state, nil when the state is empty.
// For GroupExprDataPath it is the value at g.Path, a dotted path without a
// "$." prefix and without subscripts, resolved as ResolvePath resolves it (a
// hop named "0" is a field name, never an array position): a string is its
// text; a number or a boolean is its JSON text as stored, such as "1.50" or
// "true"; an absent value, null, an object and an array are nil.
func GroupKeyValue(g GroupExpr, e *Entity) any {
	if g.Kind == GroupExprState {
		if e.Meta.State == "" {
			return nil
		}
		return e.Meta.State
	}
	res, ok := resolveOne(e.Data, g.Path)
	if !ok {
		return nil
	}
	switch res.Type {
	case gjson.String:
		return res.String()
	case gjson.Number, gjson.True, gjson.False:
		return res.Raw
	}
	return nil
}

// AggregateSample is the sample an aggregate reads from data at path, the one
// rule by which the engine's tally and a plugin that aggregates in process
// read their samples for AggregateAccumulator. path is a dotted path without
// a "$." prefix and without subscripts, resolved as ResolvePath resolves it.
//
// The sample is the JSON number at path read with JSONNumberFloat64. ok is
// false, and the entity has no sample, when the value there is no JSON number
// (text that reads as a number included, a boolean, null, an object, an array
// or nothing) or a number beyond float64.
func AggregateSample(data []byte, path string) (x float64, ok bool) {
	res, found := resolveOne(data, path)
	if !found || res.Type != gjson.Number {
		return 0, false
	}
	x = JSONNumberFloat64(res.Raw)
	if math.IsInf(x, 0) {
		return 0, false
	}
	return x, true
}

// resolveOne is the one value path names in data, if there is one.
func resolveOne(data []byte, path string) (gjson.Result, bool) {
	hops, err := ParseFilterPath(path)
	if err != nil {
		return gjson.Result{}, false
	}
	results := ResolvePath(data, hops)
	if len(results) != 1 || !results[0].Exists() {
		return gjson.Result{}, false
	}
	return results[0], true
}
