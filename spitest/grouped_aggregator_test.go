package spitest

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

func bucket(count int64, keys ...any) spi.GroupedAggregateBucket {
	b := spi.GroupedAggregateBucket{Count: count}
	for _, k := range keys {
		b.GroupKey = append(b.GroupKey, spi.GroupKeyEntry{Path: "k", Value: k})
	}
	return b
}

// Each case states its groups by hand. GroupKeyValue defines them, so it has to
// agree.
func TestGroupedKeyCases_MatchGroupKeyValue(t *testing.T) {
	for _, c := range groupedKeyCases {
		t.Run(c.name, func(t *testing.T) {
			tally := map[string]spi.GroupedAggregateBucket{}
			var firstErr error
			for _, doc := range c.docs {
				e := &spi.Entity{Meta: spi.EntityMeta{State: doc.state}, Data: []byte(doc.data)}
				keys := make([]any, len(c.groupBy))
				for i, g := range c.groupBy {
					key, err := spi.GroupKeyValue(g, e)
					if err != nil && firstErr == nil {
						firstErr = err
					}
					keys[i] = key
				}
				name := describeKey(keys)
				tally[name] = bucket(tally[name].Count+1, keys...)
			}
			if c.stale {
				require.ErrorIs(t, firstErr, spi.ErrStaleSchema)
				return
			}
			require.NoError(t, firstErr)
			var got []spi.GroupedAggregateBucket
			for _, b := range tally {
				got = append(got, b)
			}
			_, problem := c.compare(got, nil)
			require.Empty(t, problem)
		})
	}
}

// compare accepts the right groups in any order, and a declined request, and
// reports every other answer.
func TestGroupedKeyCase_Compare(t *testing.T) {
	c := groupedKeyCase{
		groupBy: []spi.GroupExpr{{Kind: spi.GroupExprDataPath, Path: "k"}},
		want: []groupedKeyWant{
			{3, []any{json.Number("5")}}, {1, []any{"5"}}, {1, []any{true}}, {2, []any{nil}},
		},
	}
	five, text, yes, null := bucket(3, json.Number("5")), bucket(1, "5"), bucket(1, true), bucket(2, nil)
	type answer = []spi.GroupedAggregateBucket
	for _, a := range []struct {
		name     string
		buckets  answer
		err      error
		declined bool
		ok       bool
	}{
		{"the groups", answer{five, text, yes, null}, nil, false, true},
		{"the groups in another order", answer{null, yes, five, text}, nil, false, true},
		{"declined", nil, fmt.Errorf("no: %w", spi.ErrAggregationNotPushdownable), true, true},
		{"declined, yet with groups", answer{five}, spi.ErrAggregationNotPushdownable, true, false},
		{"another error", nil, errors.New("broken"), false, false},
		{"a stale schema that is not one", nil, spi.ErrStaleSchema, false, false},
		{"a string for a number", answer{bucket(3, "5"), text, yes, null}, nil, false, false},
		{"a number and its text in one group", answer{bucket(4, "5"), yes, null}, nil, false, false},
		{"a float for a number", answer{bucket(3, float64(5)), text, yes, null}, nil, false, false},
		{"a number in another spelling", answer{bucket(3, json.Number("5.0")), text, yes, null}, nil, false, false},
		{"a string for a boolean", answer{five, text, bucket(1, "true"), null}, nil, false, false},
		{"text null for null", answer{five, text, yes, bucket(2, "null")}, nil, false, false},
		{"another count", answer{bucket(2, json.Number("5")), text, yes, null}, nil, false, false},
		{"a missing group", answer{five, text, yes}, nil, false, false},
		{"a group too many", answer{five, text, yes, null, bucket(1, "x")}, nil, false, false},
		{"a group in two buckets", answer{five, text, yes, bucket(1, nil), bucket(1, nil)}, nil, false, false},
		{"a key with too many entries", answer{bucket(3, json.Number("5"), nil), text, yes, null}, nil, false, false},
	} {
		t.Run(a.name, func(t *testing.T) {
			declined, problem := c.compare(a.buckets, a.err)
			require.Equal(t, a.declined, declined)
			require.Equal(t, a.ok, problem == "", "problem: %s", problem)
		})
	}
}

// A path whose schema is older than its values has no groups: the only right
// answers are the error and a declined request.
func TestGroupedKeyCase_CompareStale(t *testing.T) {
	c := groupedKeyCase{groupBy: []spi.GroupExpr{{Kind: spi.GroupExprDataPath, Path: "k"}}, stale: true}
	for _, a := range []struct {
		name    string
		buckets []spi.GroupedAggregateBucket
		err     error
		ok      bool
	}{
		{"the error", nil, fmt.Errorf("group: %w", spi.ErrStaleSchema), true},
		{"declined", nil, spi.ErrAggregationNotPushdownable, true},
		{"another error", nil, errors.New("broken"), false},
		{"the text as the key", []spi.GroupedAggregateBucket{bucket(1, "2024-01-01")}, nil, false},
		{"null as the key", []spi.GroupedAggregateBucket{bucket(1, nil)}, nil, false},
		{"no group", nil, nil, false},
	} {
		t.Run(a.name, func(t *testing.T) {
			_, problem := c.compare(a.buckets, a.err)
			require.Equal(t, a.ok, problem == "", "problem: %s", problem)
		})
	}
}
