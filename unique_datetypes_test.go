package spi

import (
	"encoding/json"
	"testing"
)

func TestDateTypeSet_JSON(t *testing.T) {
	got, err := json.Marshal(NewDateTypeSet(ZonedDateTime, LocalDate, String))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(got) != `["LOCAL_DATE","ZONED_DATE_TIME"]` {
		t.Fatalf("marshal: got %s", got)
	}

	var empty DateTypeSet
	if err := json.Unmarshal([]byte(`[]`), &empty); err != nil {
		t.Fatalf("unmarshal []: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("[] must read as an empty, non-nil set; got %#v", empty)
	}
	if got, err := json.Marshal(empty); err != nil || string(got) != `[]` {
		t.Fatalf("an empty set must write as []; got %s, %v", got, err)
	}

	for _, in := range []string{`["STRING"]`, `["NOPE"]`, `null`, `"LOCAL_DATE"`} {
		var s DateTypeSet
		if err := json.Unmarshal([]byte(in), &s); err == nil {
			t.Errorf("%s must not read as a date-type record; got %#v", in, s)
		}
	}

	var back DateTypeSet
	if err := json.Unmarshal([]byte(`["ZONED_DATE_TIME","LOCAL_DATE","LOCAL_DATE"]`), &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got, _ := json.Marshal(back); string(got) != `["LOCAL_DATE","ZONED_DATE_TIME"]` {
		t.Fatalf("a record reads back in the canonical order without duplicates; got %s", got)
	}

	if _, err := json.Marshal(DateTypeSet{String}); err == nil {
		t.Error("a set holding a type that is no date or time type must not marshal")
	}

	key := UniqueKey{ID: "k", Fields: []string{"$.d"}, DateTypes: []DateTypeSet{{}}}
	kb, err := json.Marshal(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	if string(kb) != `{"ID":"k","Fields":["$.d"],"DateTypes":[[]]}` {
		t.Fatalf("key: got %s", kb)
	}
}

func TestNewDateTypeSet_KeepsDateTypesOnly(t *testing.T) {
	got := NewDateTypeSet(String, Integer, UUIDType)
	if got == nil || len(got) != 0 {
		t.Fatalf("no date type: want an empty, non-nil set, got %#v", got)
	}
	all := NewDateTypeSet(ZonedDateTime, YearMonth, Year, LocalTime, LocalDateTime, LocalDate, Year)
	want := DateTypeSet{LocalDate, LocalDateTime, LocalTime, Year, YearMonth, ZonedDateTime}
	if len(all) != len(want) {
		t.Fatalf("got %v, want %v", all, want)
	}
	for i := range want {
		if all[i] != want[i] {
			t.Fatalf("got %v, want %v (sorted by name, deduplicated)", all, want)
		}
	}
}

// TestDateTypeSet_JSONNames pins the stored name of every date and time type.
// The names are the SPI's own literals and do not follow DataType.String, so
// renaming a DataType changes no stored record.
func TestDateTypeSet_JSONNames(t *testing.T) {
	names := map[DataType]string{
		Year:          "YEAR",
		YearMonth:     "YEAR_MONTH",
		LocalDate:     "LOCAL_DATE",
		LocalTime:     "LOCAL_TIME",
		LocalDateTime: "LOCAL_DATE_TIME",
		ZonedDateTime: "ZONED_DATE_TIME",
	}
	for typ, name := range names {
		got, err := json.Marshal(NewDateTypeSet(typ))
		if err != nil || string(got) != `["`+name+`"]` {
			t.Errorf("%s: marshal got %s, %v; want [%q]", name, got, err, name)
		}
		var back DateTypeSet
		if err := json.Unmarshal([]byte(`["`+name+`"]`), &back); err != nil || len(back) != 1 || back[0] != typ {
			t.Errorf("%s: unmarshal got %#v, %v", name, back, err)
		}
	}
}
