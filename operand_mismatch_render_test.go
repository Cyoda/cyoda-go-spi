package spi

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// wantMismatchText is the message as the builder's fields read verbatim,
// the path quoted with %q: what Error rendered before it bounded anything.
func wantMismatchText(m *OperandTypeMismatchError) string {
	var b strings.Builder
	b.WriteString(ErrOperandTypeMismatch.Error())
	if m.Path != "" {
		fmt.Fprintf(&b, ": path %q", m.Path)
	}
	fmt.Fprintf(&b, ": op %q: the %s operand %s has no type among the declared types %v that the operator applies to",
		m.Op, m.OperandKind, m.Operand, m.Declared)
	return b.String()
}

// hasRawControl reports whether s holds a control byte or DEL as is.
func hasRawControl(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// TestOperandTypeMismatchError_RenderBoundsAndEscapes: the message is a 400
// detail, so Error bounds and escapes the operand and its kind itself, also
// on a struct no builder cut: a 1 MB operand full of control characters.
func TestOperandTypeMismatchError_RenderBoundsAndEscapes(t *testing.T) {
	huge := strings.Repeat("a\x00\n\x1b[31m\x7f\xff", 1<<20/8)
	for _, e := range []*OperandTypeMismatchError{
		{Path: "$.n", Op: FilterEq, OperandKind: "string", Operand: huge, Declared: []DataType{Integer}},
		{Path: "$.n", Op: FilterEq, OperandKind: huge, Operand: `"x"`, Declared: []DataType{Integer}},
	} {
		msg := e.Error()
		if len(msg) > 2*maxRenderedOperandBytes {
			t.Errorf("message is %d bytes, want at most %d", len(msg), 2*maxRenderedOperandBytes)
		}
		if hasRawControl(msg) {
			t.Errorf("message holds a raw control byte: %q", msg[:min(len(msg), 300)])
		}
		if !strings.Contains(msg, "...(truncated)") {
			t.Errorf("a cut operand does not say so: %q", msg[:min(len(msg), 300)])
		}
	}
}

// TestOperandTypeMismatchError_BuilderTextUnchanged: the text ExpandLeaf
// already cut and quoted is rendered as it is, never quoted again.
func TestOperandTypeMismatchError_BuilderTextUnchanged(t *testing.T) {
	cases := []struct {
		op     FilterOp
		value  any
		values []any
	}{
		{FilterEq, "abc", nil},
		{FilterEq, "a\x01b\u2028c\ufffd\xff", nil},
		{FilterEq, strings.Repeat("\x01", 1<<20), nil},
		{FilterEq, strings.Repeat("z", 1<<20), nil},
		{FilterEq, true, nil},
		{FilterBetween, nil, []any{strings.Repeat("\x02", 1<<20), strings.Repeat("y", 1<<20)}},
	}
	for _, c := range cases {
		_, err := ExpandLeaf(c.op, c.value, c.values, []DataType{Integer})
		var mismatch *OperandTypeMismatchError
		if !errors.As(err, &mismatch) {
			t.Fatalf("%v %T: want an *OperandTypeMismatchError, got %v", c.op, c.value, err)
		}
		if got, want := mismatch.Error(), wantMismatchText(mismatch); got != want {
			t.Errorf("builder text re-rendered:\n got %q\nwant %q", got, want)
		}
	}
}

// TestOperandTypeMismatchError_RenderBoundsPath: the path is cut too, on a
// struct no builder made: a 1 MB path renders bounded and quoted.
func TestOperandTypeMismatchError_RenderBoundsPath(t *testing.T) {
	e := &OperandTypeMismatchError{
		Path: "$." + strings.Repeat("p\x01", 1<<20/2), Op: FilterEq, OperandKind: "string", Operand: `"x"`, Declared: []DataType{Integer},
	}
	msg := e.Error()
	if len(msg) > 2*maxRenderedOperandBytes {
		t.Errorf("message is %d bytes, want at most %d", len(msg), 2*maxRenderedOperandBytes)
	}
	if hasRawControl(msg) {
		t.Errorf("message holds a raw control byte: %q", msg[:min(len(msg), 300)])
	}
	if !strings.Contains(msg, "...(truncated)") {
		t.Errorf("a cut path does not say so: %q", msg[:min(len(msg), 300)])
	}
}

// TestOperandTypeMismatchError_PreparedPathUnchanged: the path Prepare
// fills in is rendered with %q as before, up to the render cap.
func TestOperandTypeMismatchError_PreparedPathUnchanged(t *testing.T) {
	for _, path := range []string{"n", "a.b", "items[*].price", strings.Repeat("k", maxRenderedOperandBytes)} {
		_, err := Prepare(Filter{Op: FilterEq, Path: path, Source: SourceData, Value: "abc", Declared: []DataType{Integer}})
		var mismatch *OperandTypeMismatchError
		if !errors.As(err, &mismatch) {
			t.Fatalf("path %.20q: want an *OperandTypeMismatchError, got %v", path, err)
		}
		if mismatch.Path != path {
			t.Fatalf("Prepare filled in path %.20q, want %.20q", mismatch.Path, path)
		}
		if got, want := mismatch.Error(), wantMismatchText(mismatch); got != want {
			t.Errorf("path %.20q re-rendered:\n got %.200q\nwant %.200q", path, got, want)
		}
	}
}
