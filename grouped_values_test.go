package spi_test

import (
	"math"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
)

func TestGroupKeyValue(t *testing.T) {
	state := spi.GroupExpr{Kind: spi.GroupExprState}
	for _, c := range []struct {
		name  string
		state string
		data  string
		want  any
	}{
		{"a state is its name", "APPROVED", `{}`, "APPROVED"},
		{"an empty state is null", "", `{}`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := &spi.Entity{Meta: spi.EntityMeta{State: c.state}, Data: []byte(c.data)}
			if got := spi.GroupKeyValue(state, e); got != c.want {
				t.Fatalf("GroupKeyValue(state %q) = %#v, want %#v", c.state, got, c.want)
			}
		})
	}
	for _, c := range []struct {
		name, path, data string
		want             any
	}{
		{"text is its text", "k", `{"k":"a\"b"}`, `a"b`},
		{"a number is its JSON text as stored", "k", `{"k":1.50}`, "1.50"},
		{"a number beyond float64 is its JSON text", "k", `{"k":1e400}`, "1e400"},
		{"true is its JSON text", "k", `{"k":true}`, "true"},
		{"false is its JSON text", "k", `{"k":false}`, "false"},
		{"null is null", "k", `{"k":null}`, nil},
		{"an object is null", "k", `{"k":{"a":1}}`, nil},
		{"an array is null", "k", `{"k":["a"]}`, nil},
		{"an absent value is null", "k", `{"other":"a"}`, nil},
		{"a nested path", "a.b", `{"a":{"b":"x"}}`, "x"},
		// A hop named "0" is a field name, never the first element of an
		// array.
		{"a numeric segment is not an index", "obj.0", `{"obj":["X","Y"]}`, nil},
		{"a numeric segment is a field name", "obj.0", `{"obj":{"0":"X"}}`, "X"},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: c.path}
			e := &spi.Entity{Meta: spi.EntityMeta{State: "CREATED"}, Data: []byte(c.data)}
			if got := spi.GroupKeyValue(g, e); got != c.want {
				t.Fatalf("GroupKeyValue(%s over %s) = %#v, want %#v", c.path, c.data, got, c.want)
			}
		})
	}
}

func TestAggregateSample(t *testing.T) {
	for _, c := range []struct {
		name, path, data string
		want             float64
		ok               bool
	}{
		{"a JSON number", "n", `{"n":7}`, 7, true},
		{"a long literal is read correctly rounded", "n", `{"n":0.1000000000000000055511151231257827}`, 0.1, true},
		{"a number nearer to 0 than the smallest float64 is 0", "n", `{"n":1e-400}`, 0, true},
		{"a nested path", "a.b", `{"a":{"b":-2.5}}`, -2.5, true},
		{"a number beyond float64 is skipped", "n", `{"n":1e400}`, 0, false},
		{"a negative number beyond float64 is skipped", "n", `{"n":-1e400}`, 0, false},
		{"text that reads as a number is skipped", "n", `{"n":"7"}`, 0, false},
		{"a boolean is skipped", "n", `{"n":true}`, 0, false},
		{"null is skipped", "n", `{"n":null}`, 0, false},
		{"an object is skipped", "n", `{"n":{"a":1}}`, 0, false},
		{"an array is skipped", "n", `{"n":[1]}`, 0, false},
		{"an absent value is skipped", "n", `{"m":1}`, 0, false},
		// A hop named "0" is a field name, never the first element of an
		// array.
		{"a numeric segment is not an index", "obj.0", `{"obj":[1,2]}`, 0, false},
		{"a numeric segment is a field name", "obj.0", `{"obj":{"0":3}}`, 3, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := spi.AggregateSample([]byte(c.data), c.path)
			if ok != c.ok || (ok && got != c.want) || math.Signbit(got) != math.Signbit(c.want) {
				t.Fatalf("AggregateSample(%s over %s) = %v, %t; want %v, %t", c.path, c.data, got, ok, c.want, c.ok)
			}
		})
	}
}
