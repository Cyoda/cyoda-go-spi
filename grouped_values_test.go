package spi_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	spi "github.com/cyoda/cyoda-go-spi"
)

// groupKeyCase is one stored document and the key its value at path "k" has on
// a path that declares the types in declared.
type groupKeyCase struct {
	name     string
	declared []spi.DataType
	data     string
	want     any
}

const thirtyDigits = "123456789012345678901234567890"

var groupKeyCases = []groupKeyCase{
	{"an integer", []spi.DataType{spi.Integer}, `{"k":5}`, json.Number("5")},
	{"an integer with a zero fraction", []spi.DataType{spi.Integer}, `{"k":5.0}`, json.Number("5")},
	{"an integer with an exponent", []spi.DataType{spi.Integer}, `{"k":5e0}`, json.Number("5")},
	{"minus zero", []spi.DataType{spi.Integer}, `{"k":-0}`, json.Number("0")},
	{"a fraction", []spi.DataType{spi.Double}, `{"k":1.50}`, json.Number("1.5")},
	{"digits beyond float64", []spi.DataType{spi.BigInteger}, `{"k":` + thirtyDigits + `}`, json.Number(thirtyDigits)},
	{"a magnitude beyond float64", []spi.DataType{spi.UnboundDecimal}, `{"k":10e1000000}`, json.Number("1e1000001")},
	{"a number beside text", []spi.DataType{spi.Integer, spi.String}, `{"k":5}`, json.Number("5")},
	{"text that reads as a number", []spi.DataType{spi.Integer, spi.String}, `{"k":"5"}`, "5"},
	{"true", []spi.DataType{spi.Boolean}, `{"k":true}`, true},
	{"false", []spi.DataType{spi.Boolean}, `{"k":false}`, false},
	{"text that reads as a boolean", []spi.DataType{spi.Boolean, spi.String}, `{"k":"true"}`, "true"},
	{"text", []spi.DataType{spi.String}, `{"k":"a\"b"}`, `a"b`},
	{"empty text in entity data", []spi.DataType{spi.String}, `{"k":""}`, ""},
	{"a date-time with an offset", []spi.DataType{spi.ZonedDateTime}, `{"k":"2024-01-01T01:00:00+01:00"}`, "2024-01-01T00:00:00Z"},
	{"a date-time without seconds", []spi.DataType{spi.ZonedDateTime}, `{"k":"2024-01-01T00:00Z"}`, "2024-01-01T00:00:00Z"},
	{"a fraction of a second", []spi.DataType{spi.ZonedDateTime}, `{"k":"2024-01-01T00:00:00.5Z"}`, "2024-01-01T00:00:00.5Z"},
	{"a fraction with trailing zeros", []spi.DataType{spi.ZonedDateTime}, `{"k":"2024-01-01T00:00:00.500Z"}`, "2024-01-01T00:00:00.5Z"},
	{"a nanosecond", []spi.DataType{spi.ZonedDateTime}, `{"k":"2024-01-01T00:00:00.000000001Z"}`, "2024-01-01T00:00:00.000000001Z"},
	// The instant is in the year 10000 in UTC, and no date-time has a
	// five-digit year, so the key keeps an offset.
	{"an instant after the last UTC year", []spi.DataType{spi.ZonedDateTime}, `{"k":"9999-12-31T23:59:59.5-04:30"}`, "9999-12-31T23:29:59.5-05:00"},
	{"the same instant at another offset", []spi.DataType{spi.ZonedDateTime}, `{"k":"9999-12-31T18:59:59.5-09:30"}`, "9999-12-31T23:29:59.5-05:00"},
	{"the last instant of all", []spi.DataType{spi.ZonedDateTime}, `{"k":"9999-12-31T23:59:59-24:60"}`, "9999-12-31T23:59:59-24:60"},
	{"an instant before the first UTC year", []spi.DataType{spi.ZonedDateTime}, `{"k":"0000-01-01T00:00:00+05:00"}`, "0000-01-01T00:00:00+05:00"},
	{"the first instant of all", []spi.DataType{spi.ZonedDateTime}, `{"k":"0000-01-01T00:00:00+24:60"}`, "0000-01-01T00:00:00+24:60"},
	{"a local date-time without seconds", []spi.DataType{spi.LocalDateTime}, `{"k":"2024-01-01T10:00"}`, "2024-01-01T10:00:00"},
	{"a local date-time with a fraction", []spi.DataType{spi.LocalDateTime}, `{"k":"2024-01-01T10:00:00.120"}`, "2024-01-01T10:00:00.12"},
	{"a local time without seconds", []spi.DataType{spi.LocalTime}, `{"k":"10:00"}`, "10:00:00"},
	{"a date", []spi.DataType{spi.LocalDate}, `{"k":"2024-01-01"}`, "2024-01-01"},
	{"a month", []spi.DataType{spi.YearMonth}, `{"k":"2024-01"}`, "2024-01"},
	{"a year", []spi.DataType{spi.Year}, `{"k":"2024"}`, "2024"},
	{"a date-time beside text", []spi.DataType{spi.ZonedDateTime, spi.String}, `{"k":"2024-01-01T01:00:00+01:00"}`, "2024-01-01T00:00:00Z"},
	{"text beside a date-time", []spi.DataType{spi.ZonedDateTime, spi.String}, `{"k":"hello"}`, "hello"},
	{"a date on a year or text", []spi.DataType{spi.Year, spi.String}, `{"k":"2024-01-01"}`, "2024-01-01"},
	{"a date-time on text", []spi.DataType{spi.String}, `{"k":"2024-01-01T01:00:00+01:00"}`, "2024-01-01T01:00:00+01:00"},
	{"null", []spi.DataType{spi.Integer}, `{"k":null}`, nil},
	{"an object", []spi.DataType{spi.Integer}, `{"k":{"a":1}}`, nil},
	{"an array", []spi.DataType{spi.Integer}, `{"k":[5]}`, nil},
	{"an absent value", []spi.DataType{spi.Integer}, `{"other":5}`, nil},
}

func dataGroup(path string, declared ...spi.DataType) spi.GroupExpr {
	return spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: path, Declared: declared}
}

func TestGroupKeyValue_Typed(t *testing.T) {
	for _, c := range groupKeyCases {
		t.Run(c.name, func(t *testing.T) {
			got, err := spi.GroupKeyValue(dataGroup("k", c.declared...), &spi.Entity{Data: []byte(c.data)})
			if err != nil || got != c.want {
				t.Fatalf("GroupKeyValue(%s on %v) = %#v, %v; want %#v", c.data, c.declared, got, err, c.want)
			}
		})
	}
}

// A value has the key it has under the newest schema also where the caller's
// schema does not declare its type yet, unless the key depends on the type.
func TestGroupKeyValue_TypeNotDeclared(t *testing.T) {
	for _, c := range []struct {
		data string
		want any
	}{
		{`{"k":5.0}`, json.Number("5")},
		{`{"k":true}`, true},
		{`{"k":"hello"}`, "hello"},
		{`{"k":""}`, ""},
	} {
		got, err := spi.GroupKeyValue(dataGroup("k", spi.LocalDate), &spi.Entity{Data: []byte(c.data)})
		if err != nil || got != c.want {
			t.Errorf("GroupKeyValue(%s on [LOCAL_DATE]) = %#v, %v; want %#v", c.data, got, err, c.want)
		}
	}
}

func TestGroupKeyValue_StaleSchema(t *testing.T) {
	for _, c := range []struct {
		value    string
		declared []spi.DataType
	}{
		{"2024-01-01", []spi.DataType{spi.Year}},
		{"2024-01-01", []spi.DataType{spi.Integer}},
		{"2024", []spi.DataType{spi.Integer, spi.Boolean}},
		{"2024-01-01T10:00:00+02:00", []spi.DataType{spi.LocalDateTime}},
		{"2024-01-01", nil},
	} {
		got, err := spi.GroupKeyValue(dataGroup("k", c.declared...), &spi.Entity{Data: []byte(`{"k":"` + c.value + `"}`)})
		if !errors.Is(err, spi.ErrStaleSchema) || got != nil {
			t.Errorf("GroupKeyValue(%q on %v) = %#v, %v; want nil, ErrStaleSchema", c.value, c.declared, got, err)
			continue
		}
		if strings.Contains(err.Error(), c.value) {
			t.Errorf("the error %q repeats the stored value", err)
		}
	}
}

// A number the kernel cannot read has no key, and is never counted as null.
func TestGroupKeyValue_UnreadableNumber(t *testing.T) {
	got, err := spi.GroupKeyValue(dataGroup("k", spi.UnboundDecimal), &spi.Entity{Data: []byte(`{"k":1e99999999999}`)})
	if err == nil || got != nil || errors.Is(err, spi.ErrStaleSchema) {
		t.Fatalf("GroupKeyValue = %#v, %v; want nil and an error that is not ErrStaleSchema", got, err)
	}
}

func TestGroupKeyValue_State(t *testing.T) {
	state := spi.GroupExpr{Kind: spi.GroupExprState}
	for _, c := range []struct {
		state string
		want  any
	}{
		{"APPROVED", "APPROVED"},
		{"2024-01-01", "2024-01-01"}, // a state is text, whatever it reads as
		{"", nil},
	} {
		got, err := spi.GroupKeyValue(state, &spi.Entity{Meta: spi.EntityMeta{State: c.state}, Data: []byte(`{}`)})
		if err != nil || got != c.want {
			t.Errorf("GroupKeyValue(state %q) = %#v, %v; want %#v", c.state, got, err, c.want)
		}
	}
}

func TestGroupKeyValue_Path(t *testing.T) {
	for _, c := range []struct {
		name, path, data string
		want             any
	}{
		{"a nested path", "a.b", `{"a":{"b":"x"}}`, "x"},
		// A hop named "0" is a field name, never the first element of an
		// array.
		{"a numeric segment is not an index", "obj.0", `{"obj":["X","Y"]}`, nil},
		{"a numeric segment is a field name", "obj.0", `{"obj":{"0":"X"}}`, "X"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := spi.GroupKeyValue(dataGroup(c.path, spi.String), &spi.Entity{Data: []byte(c.data)})
			if err != nil || got != c.want {
				t.Fatalf("GroupKeyValue(%s over %s) = %#v, %v; want %#v", c.path, c.data, got, err, c.want)
			}
		})
	}
}

// For every key but nil, EQUALS with the key selects the stored values of that
// group and no other.
func TestGroupKeyValue_RoundTrip(t *testing.T) {
	// Every fixture value again on one field of several types, so that each
	// key is also compared with the values of the other kinds.
	mixed := []spi.DataType{spi.UnboundDecimal, spi.Boolean, spi.ZonedDateTime, spi.String}
	sets := map[string][]groupKeyCase{}
	for _, c := range groupKeyCases {
		own := fmt.Sprint(c.declared)
		sets[own] = append(sets[own], c)
		c.declared = mixed
		sets[fmt.Sprint(mixed)] = append(sets[fmt.Sprint(mixed)], c)
	}
	compared := 0
	for name, cases := range sets {
		keys := make([]any, len(cases))
		for i, c := range cases {
			key, err := spi.GroupKeyValue(dataGroup("k", c.declared...), &spi.Entity{Data: []byte(c.data)})
			if err != nil {
				t.Fatalf("GroupKeyValue(%s on %s): %v", c.data, name, err)
			}
			keys[i] = key
		}
		for i, c := range cases {
			if keys[i] == nil {
				continue
			}
			pf, err := spi.Prepare(spi.Filter{
				Op: spi.FilterEq, Source: spi.SourceData, Path: "k", Value: keys[i], Declared: c.declared,
			})
			if err != nil {
				t.Errorf("EQUALS %#v on %s: %v", keys[i], name, err)
				continue
			}
			for j, other := range cases {
				compared++
				if got, want := pf.Match([]byte(other.data), spi.EntityMeta{}), keys[j] == keys[i]; got != want {
					t.Errorf("EQUALS %#v on %s matches %s = %t, want %t", keys[i], name, other.data, got, want)
				}
			}
		}
	}
	if compared < 1000 {
		t.Fatalf("only %d comparisons: the fixture does not mix its values", compared)
	}
}

func TestGroupKeyValue_StateRoundTrip(t *testing.T) {
	key, err := spi.GroupKeyValue(spi.GroupExpr{Kind: spi.GroupExprState}, &spi.Entity{Meta: spi.EntityMeta{State: "2024-01-01"}})
	if err != nil {
		t.Fatal(err)
	}
	pf, err := spi.Prepare(spi.Filter{
		Op: spi.FilterEq, Source: spi.SourceMeta, Path: "state", Value: key, Declared: []spi.DataType{spi.String},
	})
	if err != nil {
		t.Fatal(err)
	}
	for state, want := range map[string]bool{"2024-01-01": true, "2024-01-02": false, "": false} {
		if got := pf.Match([]byte(`{}`), spi.EntityMeta{State: state}); got != want {
			t.Errorf("state EQUALS %#v matches %q = %t, want %t", key, state, got, want)
		}
	}
}

func TestCanonicalNumberKey(t *testing.T) {
	zeros := func(n int) string { return strings.Repeat("0", n) }
	for want, spellings := range map[string][]string{
		"0":                                 {"0", "-0", "0.0", "-0.00", "0e5", "0e-400"},
		"5":                                 {"5", "5.0", "5e0", "0.5e1", "50e-1", "5E+0"},
		"-5":                                {"-5", "-5.00", "-50e-1"},
		"12.5":                              {"12.5", "12.50", "125e-1", "0.125e2"},
		"1000":                              {"1000", "1e3", "1000.0"},
		"0.001":                             {"0.001", "1e-3", "0.0010"},
		thirtyDigits:                        {thirtyDigits, thirtyDigits + ".0"},
		"0.1234567890123456789012345678901": {"0.1234567890123456789012345678901"},

		// The longest padding written out, and the first value past it, on
		// both sides of the point.
		"1" + zeros(20):         {"1e20", "1" + zeros(20)},
		"1e21":                  {"1e21", "1" + zeros(21), "10e20"},
		"0." + zeros(20) + "12": {"12e-22", "0." + zeros(20) + "12"},
		"12e-23":                {"12e-23", "1.2e-22", "0." + zeros(21) + "12"},
		"-15e299":               {"-1.5e300", "-15" + zeros(299)},

		"1e1000000":     {"1e1000000", "10e999999"},
		"1e-1000000":    {"1e-1000000", "0.1e-999999"},
		"1e-2147483647": {"1e-2147483647"},
		"1e2147483648":  {"1e2147483648", "10e2147483647"},
		"10e2147483648": {"10e2147483648", "100e2147483647"}, // 1e2147483649 is beyond what the kernel reads
	} {
		for _, raw := range spellings {
			got, err := spi.CanonicalNumberKey(raw)
			if err != nil || got != json.Number(want) {
				t.Errorf("CanonicalNumberKey(%.40s) = %.60s, %v; want %.60s", raw, got, err, want)
				continue
			}
			if !json.Valid([]byte(got)) {
				t.Errorf("CanonicalNumberKey(%.40s) = %s is not JSON", raw, got)
			}
			if again, err := spi.CanonicalNumberKey(got.String()); err != nil || again != got {
				t.Errorf("CanonicalNumberKey(%s) = %s, %v; want it unchanged", got, again, err)
			}
		}
	}
	for _, raw := range []string{"", "abc", "NaN", "Infinity", "1e99999999999", strings.Repeat("9", 5000) + "x"} {
		got, err := spi.CanonicalNumberKey(raw)
		if err == nil || got != "" {
			t.Errorf("CanonicalNumberKey(%.40s) = %q, want an error", raw, got)
		} else if len(err.Error()) > 400 {
			t.Errorf("the error for a %d-byte text has %d bytes", len(raw), len(err.Error()))
		}
	}
}

// textDim is a dimension whose strings are text.
var textDim = spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: "k", Declared: []spi.DataType{spi.Integer, spi.Boolean, spi.String}}

func TestCompareGroupKeyValue_Order(t *testing.T) {
	want := []any{
		nil, false, true,
		json.Number("-1e1000000"), json.Number("-5"), json.Number("0"), json.Number("9"), json.Number("10"),
		json.Number("9007199254740992"), json.Number("9007199254740993"), json.Number("1e1000000"),
		"", "10", "9", "B", "a", "b", "\u00e9",
	}
	for i, a := range want {
		for j, b := range want {
			if got, want := spi.CompareGroupKeyValue(textDim, a, b), cmp.Compare(i, j); got != want {
				t.Errorf("CompareGroupKeyValue(%#v, %#v) = %d, want %d", a, b, got, want)
			}
		}
	}
	// What is no key comes after every key, and none of it is ordered.
	noKeys := []any{json.Number("x"), 5}
	for _, a := range noKeys {
		for _, b := range want {
			if after, before := spi.CompareGroupKeyValue(textDim, a, b), spi.CompareGroupKeyValue(textDim, b, a); after != 1 || before != -1 {
				t.Errorf("CompareGroupKeyValue(%#v, %#v) = %d, reversed %d; want 1 and -1", a, b, after, before)
			}
		}
		for _, b := range noKeys {
			if got := spi.CompareGroupKeyValue(textDim, a, b); got != 0 {
				t.Errorf("CompareGroupKeyValue(%#v, %#v) = %d, want 0", a, b, got)
			}
		}
	}
	got := []any{"b", json.Number("10"), nil, true, json.Number("9"), false, "a"}
	slices.SortFunc(got, func(a, b any) int { return spi.CompareGroupKeyValue(textDim, a, b) })
	if want := []any{nil, false, true, json.Number("9"), json.Number("10"), "a", "b"}; !slices.Equal(got, want) {
		t.Errorf("sorted = %#v, want %#v", got, want)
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

// GroupKeyOfJSON keys a value's JSON text as GroupKeyValue keys the value in
// its document.
func TestGroupKeyOfJSON(t *testing.T) {
	for _, tc := range groupKeyCases {
		var doc map[string]json.RawMessage
		if err := json.Unmarshal([]byte(tc.data), &doc); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		g := spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: "k", Declared: tc.declared}
		got, err := spi.GroupKeyOfJSON(g, doc["k"])
		if err != nil || got != tc.want {
			t.Errorf("%s: GroupKeyOfJSON(%s) = %T %v, %v; want %T %v", tc.name, doc["k"], got, got, err, tc.want, tc.want)
		}
		text, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if again, err := spi.GroupKeyOfJSON(g, text); err != nil || again != got {
			t.Errorf("%s: the key of the key %s = %T %v, %v", tc.name, text, again, again, err)
		}
	}
	g := spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: "due.at", Declared: []spi.DataType{spi.Integer}}
	got, err := spi.GroupKeyOfJSON(g, []byte(`"2024-01-01"`))
	if !errors.Is(err, spi.ErrStaleSchema) || got != nil || !strings.Contains(err.Error(), `"due.at"`) {
		t.Errorf("a date on an INTEGER path = %v, %v; want ErrStaleSchema that names the path", got, err)
	}
}

// dim is a data dimension declaring types.
func dim(types ...spi.DataType) spi.GroupExpr {
	return spi.GroupExpr{Kind: spi.GroupExprDataPath, Path: "k", Declared: types}
}

// assertKeyOrder asserts that CompareGroupKeyValue on g orders keys as they
// are listed, each pair both ways.
func assertKeyOrder(t *testing.T, g spi.GroupExpr, keys ...any) {
	t.Helper()
	for i, a := range keys {
		for j, b := range keys {
			if got, want := spi.CompareGroupKeyValue(g, a, b), cmp.Compare(i, j); got != want {
				t.Errorf("CompareGroupKeyValue(%v, %#v, %#v) = %d, want %d", g.Declared, a, b, got, want)
			}
		}
	}
}

// TestCompareGroupKeyValue_DatesByMeaning: keys of a date or time type are
// ordered by value at full precision, so chronologically: a key with a
// fraction after the whole second before it, and the keys at the year limits,
// spelled with a fixed offset, before 0000 and after 9999 in UTC.
func TestCompareGroupKeyValue_DatesByMeaning(t *testing.T) {
	t.Run("ZONED_DATE_TIME", func(t *testing.T) {
		assertKeyOrder(t, dim(spi.ZonedDateTime),
			"0000-01-01T00:00:00+24:60", // -0001-12-30T23:00Z
			"0000-01-01T00:30:00+01:00", // -0001-12-31T23:30Z
			"0000-01-01T00:00:00Z",
			"2024-06-01T08:00:00Z",
			"2024-06-01T08:00:00.000000001Z",
			"2024-06-01T08:00:00.5Z",
			"2024-06-01T08:00:01Z",
			"9999-12-31T23:59:59Z",
			"9999-12-31T23:59:59-05:00", // 10000-01-01T04:59:59Z
		)
	})
	t.Run("LOCAL_TIME", func(t *testing.T) {
		assertKeyOrder(t, dim(spi.LocalTime),
			"00:00:00", "08:00:00", "08:00:00.000000001", "08:00:00.5", "08:00:01", "23:59:59.999999999")
	})
	t.Run("LOCAL_DATE_TIME", func(t *testing.T) {
		assertKeyOrder(t, dim(spi.LocalDateTime),
			"2024-06-01T08:00:00", "2024-06-01T08:00:00.5", "2024-06-01T08:00:01")
	})
}

// TestCompareGroupKeyValue_StringKindsByType: string-kind keys are ranked by
// their type under the dimension's declared types first — the date and time
// types in the order YEAR, YEAR_MONTH, LOCAL_DATE, LOCAL_DATE_TIME,
// ZONED_DATE_TIME, LOCAL_TIME, then STRING, then UUID, then a string with no
// type on the dimension — and within a type by meaning.
func TestCompareGroupKeyValue_StringKindsByType(t *testing.T) {
	t.Run("ZONED_DATE_TIME and STRING", func(t *testing.T) {
		assertKeyOrder(t, dim(spi.ZonedDateTime, spi.String),
			json.Number("5"),
			"2024-06-01T08:00:00Z", "2024-06-01T08:00:00.5Z", "2024-06-01T09:00:00Z",
			// "2024" is a YEAR, which the dimension does not declare: text.
			"", "2024", "2024-06-01T08:00:00.5Z!", "abc")
	})
	t.Run("YEAR and LOCAL_DATE", func(t *testing.T) {
		assertKeyOrder(t, dim(spi.Year, spi.LocalDate),
			"2023", "2024", "2023-12-31", "2024-01-01")
	})
	t.Run("every date and time type, text and UUID", func(t *testing.T) {
		assertKeyOrder(t, dim(spi.Year, spi.YearMonth, spi.LocalDate, spi.LocalDateTime, spi.ZonedDateTime, spi.LocalTime, spi.String),
			"2024", "2024-06", "2024-06-01", "2024-06-01T08:00:00", "2024-06-01T08:00:00Z", "08:00:00", "a")
		assertKeyOrder(t, dim(spi.UUIDType),
			"0b6b8a1e-6f3c-4c8e-9a51-6d1f0e4b7a21", "f47ac10b-58cc-4372-a567-0e02b2c3d479", "not a uuid")
	})
	t.Run("a string with no type on the dimension", func(t *testing.T) {
		// The dimension declares LOCAL_DATE only: "hello" and a time have no
		// type on it. They come after every typed key, by their bytes.
		assertKeyOrder(t, dim(spi.LocalDate),
			"2023-12-31", "2024-01-01", "08:00:00", "hello", "zz")
	})
	t.Run("state", func(t *testing.T) {
		state := spi.GroupExpr{Kind: spi.GroupExprState}
		assertKeyOrder(t, state, nil, "2024-06-01T08:00:00.5Z", "2024-06-01T08:00:00Z", "B", "a")
	})
}

// TestCompareGroupKeyValue_TotalOrder: on every dimension, over keys of every
// kind, the order is total: a key equals only itself, reversing a pair
// reverses its result, and it is transitive.
// orderCase is a dimension and keys to order on it: the keys of stored values,
// and the stored strings as they are, which need not be keys of the dimension.
type orderCase struct {
	g    spi.GroupExpr
	keys []any
}

// orderCases are the dimensions and keys the order's property tests run on.
func orderCases() []orderCase {
	stored := []string{
		`null`, `true`, `false`, `-1`, `0`, `5.0`, `9`, `10`, `1e400`, `"5"`, `""`, `"abc"`, `"zz"`,
		`"2024"`, `"2023"`, `"2024-06"`, `"2024-06-01"`, `"2023-12-31"`,
		`"2024-06-01T08:00:00"`, `"2024-06-01T08:00:00.5"`,
		`"2024-06-01T08:00:00Z"`, `"2024-06-01T10:00:00+02:00"`, `"2024-06-01T08:00:00.5Z"`, `"2024-06-01T07:59:59.9-00:00"`,
		`"0000-01-01T00:30:00+01:00"`, `"0000-01-01T00:00:00Z"`, `"9999-12-31T23:59:59-05:00"`, `"9999-12-31T23:59:59Z"`,
		`"08:00:00"`, `"08:00:00.5"`, `"23:59:59.999999999"`,
		`"f47ac10b-58cc-4372-a567-0e02b2c3d479"`,
	}
	all := []spi.DataType{spi.Year, spi.YearMonth, spi.LocalDate, spi.LocalDateTime, spi.ZonedDateTime, spi.LocalTime}
	dims := []spi.GroupExpr{
		{Kind: spi.GroupExprState},
		dim(),
		dim(spi.String),
		dim(spi.ZonedDateTime),
		dim(spi.ZonedDateTime, spi.String),
		dim(spi.Year, spi.LocalDate),
		dim(append(slices.Clone(all), spi.String)...),
		dim(all...),
		dim(spi.UUIDType, spi.LocalTime),
	}
	var keys []any
	for _, raw := range stored {
		if k, err := spi.GroupKeyOfJSON(dim(append(slices.Clone(all), spi.String, spi.Integer, spi.Boolean)...), []byte(raw)); err == nil {
			keys = append(keys, k)
		}
		var s string
		if json.Unmarshal([]byte(raw), &s) == nil {
			keys = append(keys, s)
		}
	}
	out := make([]orderCase, len(dims))
	for i, g := range dims {
		out[i] = orderCase{g: g, keys: keys}
	}
	return out
}

// TestCompareGroupKeyValue_TotalOrder: the order is total, and two keys are
// equal in it only when they are equal.
func TestCompareGroupKeyValue_TotalOrder(t *testing.T) {
	for _, oc := range orderCases() {
		g, keys := oc.g, oc.keys
		for _, a := range keys {
			for _, b := range keys {
				ab, ba := spi.CompareGroupKeyValue(g, a, b), spi.CompareGroupKeyValue(g, b, a)
				if ab != -ba {
					t.Errorf("%v: (%#v, %#v) = %d, reversed %d", g.Declared, a, b, ab, ba)
				}
				if (ab == 0) != (a == b) {
					t.Errorf("%v: (%#v, %#v) = %d; a key equals only itself", g.Declared, a, b, ab)
				}
				for _, c := range keys {
					if ab <= 0 && spi.CompareGroupKeyValue(g, b, c) <= 0 && spi.CompareGroupKeyValue(g, a, c) > 0 {
						t.Errorf("%v: %#v <= %#v <= %#v, but %#v > %#v", g.Declared, a, b, c, a, c)
					}
				}
			}
		}
	}
}

// TestGroupKeyOrder_IsCompareGroupKeyValue: keys put in their order once, by
// NewGroupKeyOrder, compare as CompareGroupKeyValue compares them, and a sort
// by them gives the sequence a sort by CompareGroupKeyValue gives, from any
// starting order.
func TestGroupKeyOrder_IsCompareGroupKeyValue(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	for _, oc := range orderCases() {
		g := oc.g
		for _, a := range oc.keys {
			oa := spi.NewGroupKeyOrder(g, a)
			for _, b := range oc.keys {
				if got, want := oa.Compare(spi.NewGroupKeyOrder(g, b)), spi.CompareGroupKeyValue(g, a, b); got != want {
					t.Errorf("%v: order of (%#v, %#v) = %d, CompareGroupKeyValue = %d", g.Declared, a, b, got, want)
				}
			}
		}
		for range 20 {
			keys := slices.Clone(oc.keys)
			r.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
			byValue := slices.Clone(keys)
			slices.SortFunc(byValue, func(a, b any) int { return spi.CompareGroupKeyValue(g, a, b) })
			type ordered struct {
				key   any
				order spi.GroupKeyOrder
			}
			byOrder := make([]ordered, len(keys))
			for i, k := range keys {
				byOrder[i] = ordered{k, spi.NewGroupKeyOrder(g, k)}
			}
			slices.SortFunc(byOrder, func(a, b ordered) int { return a.order.Compare(b.order) })
			for i := range keys {
				if byOrder[i].key != byValue[i] {
					t.Fatalf("%v: position %d is %#v by GroupKeyOrder, %#v by CompareGroupKeyValue", g.Declared, i, byOrder[i].key, byValue[i])
				}
			}
		}
	}
}

// TestCompareGroupKeyValue_NonCanonicalNumber: two spellings of one number
// are equal in the order; only canonical keys are equal exactly when they
// are equal.
func TestCompareGroupKeyValue_NonCanonicalNumber(t *testing.T) {
	if got := spi.CompareGroupKeyValue(dim(spi.Integer), json.Number("5"), json.Number("5.0")); got != 0 {
		t.Errorf("CompareGroupKeyValue(5, 5.0) = %d, want 0", got)
	}
}

// TestEncodeGroupKey_TellsKeysApart: two keys have one encoding exactly when
// they are equal value by value, also where their texts read alike or a naive
// join would run them together.
func TestEncodeGroupKey_TellsKeysApart(t *testing.T) {
	keys := [][]any{
		{}, {nil}, {nil, nil}, {""}, {"", ""}, {"null"}, {true}, {"true"}, {false}, {"false"},
		{json.Number("5")}, {"5"}, {json.Number("6")}, {json.Number("1e21")}, {"1e21"},
		{"a|b", "c"}, {"a", "b|c"}, {"ab", ""}, {"", "ab"}, {"a", "b"},
		{nil, ""}, {"", nil}, {json.Number("5"), "5"}, {"5", json.Number("5")},
		{"\x00\x00\x00\x00\x00\x00\x00\x01a"}, {"a\x00"},
		// The encoding of "a" and "b" in one string, were there no lengths.
		{"as\x00\x00\x00\x00\x00\x00\x00\x00b"},
	}
	seen := map[string]int{}
	for i, k := range keys {
		enc := spi.EncodeGroupKey(entries(k...))
		if enc != spi.EncodeGroupKey(entries(slices.Clone(k)...)) {
			t.Errorf("%#v: two encodings", k)
		}
		if j, dup := seen[enc]; dup {
			t.Errorf("%#v and %#v have one encoding", keys[j], k)
		}
		seen[enc] = i
	}
}

// TestEncodeGroupKey_CanonicalEqualKeysEncodeEqual: the keys of two stored
// values with one key, two spellings of a number or two offsets of an
// instant, have one encoding; the path does not enter it.
func TestEncodeGroupKey_CanonicalEqualKeysEncodeEqual(t *testing.T) {
	cases := []struct {
		g    spi.GroupExpr
		a, b string
	}{
		{dim(spi.Integer), `5`, `5.0`},
		{dim(spi.Integer), `5`, `5e0`},
		{dim(spi.Double), `0.10`, `1e-1`},
		{dim(spi.Integer), `-0`, `0`},
		{dim(spi.Integer), `1` + thirtyDigits, `1` + thirtyDigits + `.000`},
		{dim(spi.ZonedDateTime), `"2024-06-01T08:00:00Z"`, `"2024-06-01T10:00:00+02:00"`},
		{dim(spi.LocalTime), `"08:00"`, `"08:00:00.000"`},
	}
	for _, c := range cases {
		ka, errA := spi.GroupKeyOfJSON(c.g, []byte(c.a))
		kb, errB := spi.GroupKeyOfJSON(c.g, []byte(c.b))
		if errA != nil || errB != nil {
			t.Fatalf("%s, %s: %v, %v", c.a, c.b, errA, errB)
		}
		ea := spi.EncodeGroupKey([]spi.GroupKeyEntry{{Path: "a", Value: ka}})
		eb := spi.EncodeGroupKey([]spi.GroupKeyEntry{{Path: "b", Value: kb}})
		if ea != eb {
			t.Errorf("%s (%#v) and %s (%#v) encode apart", c.a, ka, c.b, kb)
		}
	}
}

// FuzzEncodeGroupKey: two keys of two values, each a string or nil, have one
// encoding exactly when they are equal.
func FuzzEncodeGroupKey(f *testing.F) {
	f.Add([]byte("a|b"), []byte("c"), []byte("a"), []byte("b|c"), false, false)
	f.Add([]byte(""), []byte(""), []byte(""), []byte(""), true, false)
	f.Add([]byte{0x00}, []byte{0x01}, []byte{0x01}, []byte{0x00}, false, true)
	f.Add([]byte{0x00, 0x00, 0x00, 0x08, 'a'}, []byte(""), []byte("a"), []byte(""), false, false)
	f.Add([]byte("as\x00\x00\x00\x00\x00\x00\x00\x00b"), []byte("c"), []byte("a"), []byte("bs\x00\x00\x00\x00\x00\x00\x00\x00c"), false, false)
	f.Fuzz(func(t *testing.T, a1, a2, b1, b2 []byte, nilA, nilB bool) {
		value := func(b []byte, isNil bool) any {
			if isNil {
				return nil
			}
			return string(b)
		}
		ka := []any{value(a1, nilA), string(a2)}
		kb := []any{value(b1, nilB), string(b2)}
		equal := ka[0] == kb[0] && ka[1] == kb[1]
		if same := spi.EncodeGroupKey(entries(ka...)) == spi.EncodeGroupKey(entries(kb...)); same != equal {
			t.Fatalf("%#v and %#v: one encoding %v, equal %v", ka, kb, same, equal)
		}
	})
}

// entries is a group key of values.
func entries(values ...any) []spi.GroupKeyEntry {
	out := make([]spi.GroupKeyEntry, len(values))
	for i, v := range values {
		out[i] = spi.GroupKeyEntry{Path: "k", Value: v}
	}
	return out
}
