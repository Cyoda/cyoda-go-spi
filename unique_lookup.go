package spi

import (
	"math/big"
	"slices"
	"strings"
)

// KeyLookup is a search answered from a unique key's claims: the entities that
// hold a claim of KeyID with one of Signatures are a superset of the entities
// the filter matches. Signatures is never empty.
type KeyLookup struct {
	KeyID      string
	Signatures []string
}

// lookupExpMargin widens maxNumExp for a lookup operand. A claimed number has
// at most maxCoeffDigits coefficient characters and an exponent within
// ±maxNumExp as written; stripping its trailing zeros raises the exponent by
// fewer than maxCoeffDigits. So every claimed number has a stripped exponent
// within ±(maxNumExp + lookupExpMargin), and "10e6144", which is claimed, is
// found by "1e6145", the same value, whose exponent ComputeClaims refuses.
const lookupExpMargin = maxCoeffDigits

// PlanKeyLookup reports whether a search for f can be answered from the claims
// of one of keys, the model's unique keys, and with which signatures.
//
// It can when f is one EQUALS leaf, or an AND whose direct children include
// EQUALS leaves, and the EQUALS leaves on data paths cover every field of a
// key: a leaf covers a key field when its path has the field's hops ($.a.b and
// a.b), with no array subscript. Every leaf on a key field has to give tokens,
// by the rule ComputeClaims uses for a stored value under the key's date-type
// record ([ClaimToken]), so that a value the kernel finds equal to the operand
// has the operand's token:
//
//   - a string operand, of type String or a date or time type: its token
//     under the field's record. A date of a type the record does not hold
//     gives no token;
//   - a boolean: b:true or b:false;
//   - a number: the token of each of the leaf's numeric conditions. A number
//     whose coefficient, stripped of trailing zeros, has more than 64 digits,
//     or whose stripped exponent is beyond what any claimed number has, gives
//     no token: the lookup is not used, and the search answers as it would
//     without it.
//
// A UUID operand gives no token: the kernel compares a UUID ignoring letter
// case, a token compares bytes. Neither does a token holding U+0000, which a
// backend may not be able to bind. A field with several EQUALS leaves takes the
// tokens they share. A key's signatures are every combination of its fields'
// tokens, joined in the key's field order as ComputeClaims joins them. Of the
// keys that can be used, the first in keys is.
//
// The lookup changes only how rows are found: a backend still applies f to
// them. The claims are a superset of the EQUALS matches only in the current
// committed state, never at a point in time. Inside a transaction they miss the
// transaction's own writes and, when the transaction reads at a snapshot older
// than the claims, the snapshot's holder of a value a later commit moved; a
// backend uses the lookup there only if it covers both (see "Unique keys" in
// the package doc).
func PlanKeyLookup(f Filter, keys []UniqueKey) (KeyLookup, bool) {
	if len(keys) == 0 {
		return KeyLookup{}, false
	}
	prepared, err := Prepare(f)
	if err != nil || prepared.root == nil {
		return KeyLookup{}, false
	}
	leaves := eqDataLeaves(f, prepared.root)
	if len(leaves) == 0 {
		return KeyLookup{}, false
	}
	for _, key := range keys {
		if sigs, ok := keySignatures(key, leaves); ok {
			return KeyLookup{KeyID: key.ID, Signatures: sigs}, true
		}
	}
	return KeyLookup{}, false
}

// eqLeaf is an EQUALS leaf on a data path with no array subscript: the dotted
// names of its hops, its raw operand and its view.
type eqLeaf struct {
	path    string
	operand any
	view    LeafView
}

// eqDataLeaves are the EQUALS leaves of f that can cover a key field: f itself,
// or the direct children of an AND. n is f prepared.
func eqDataLeaves(f Filter, n *preparedNode) []eqLeaf {
	if n.op != FilterAnd {
		if l, ok := eqDataLeafOf(f, n); ok {
			return []eqLeaf{l}
		}
		return nil
	}
	var out []eqLeaf
	for i := range n.children {
		if l, ok := eqDataLeafOf(f.Children[i], &n.children[i]); ok {
			out = append(out, l)
		}
	}
	return out
}

func eqDataLeafOf(f Filter, n *preparedNode) (eqLeaf, bool) {
	if n.op != FilterEq || n.source != SourceData {
		return eqLeaf{}, false
	}
	names := make([]string, len(n.hops))
	for i, hop := range n.hops {
		if len(hop.Subs) > 0 {
			return eqLeaf{}, false
		}
		names[i] = hop.Name
	}
	return eqLeaf{path: strings.Join(names, "."), operand: f.Value, view: viewOf(n)}, true
}

// keySignatures returns the signatures of key that leaves give, or false when
// they do not cover the key or a covering leaf gives no token.
func keySignatures(key UniqueKey, leaves []eqLeaf) ([]string, bool) {
	if len(key.DateTypes) != len(key.Fields) {
		return nil, false
	}
	sigs := []string{""}
	for i, field := range key.Fields {
		path, ok := keyFieldPath(field)
		if !ok {
			return nil, false
		}
		var tokens []string
		covered := false
		for _, l := range leaves {
			if l.path != path {
				continue
			}
			lt, ok := leafTokens(l, key.DateTypes[i])
			if !ok {
				return nil, false
			}
			if !covered {
				tokens, covered = lt, true
				continue
			}
			tokens = slices.DeleteFunc(tokens, func(tok string) bool { return !slices.Contains(lt, tok) })
		}
		if len(tokens) == 0 {
			return nil, false
		}
		next := make([]string, 0, len(sigs)*len(tokens))
		for _, sig := range sigs {
			for _, tok := range tokens {
				if i > 0 {
					next = append(next, sig+"\x1f"+tok)
				} else {
					next = append(next, tok)
				}
			}
		}
		sigs = next
	}
	return sigs, true
}

// keyFieldPath is a key field's path in the form a filter writes it: $.a.b is
// a.b. A field outside the filter path grammar, or with a subscript, which a
// key field does not address, is no such path.
func keyFieldPath(field string) (string, bool) {
	rest, ok := strings.CutPrefix(field, "$.")
	if !ok {
		return "", false
	}
	hops, err := ParseFilterPath(rest)
	if err != nil {
		return "", false
	}
	for _, hop := range hops {
		if len(hop.Subs) > 0 {
			return "", false
		}
	}
	return rest, true
}

// leafTokens returns the distinct tokens a stored value the kernel finds equal
// to l's operand has under record, or false when l gives none.
func leafTokens(l eqLeaf, record DateTypeSet) ([]string, bool) {
	var tokens []string
	switch t := l.view.OperandType; {
	case isTemporalSubtype(t) && !slices.Contains(record, t):
		// The holders of other spellings of the date are claimed as text.
		return nil, false
	case t == String || t == Boolean || isTemporalSubtype(t):
		tok, err := ClaimToken(l.operand, record)
		if err != nil || strings.ContainsRune(tok, 0) {
			return nil, false
		}
		tokens = []string{tok}
	case NumericFamily(t) != 0:
		for _, c := range l.view.Numeric {
			tok, ok := lookupNumToken(c.Value)
			if !ok {
				return nil, false
			}
			if !slices.Contains(tokens, tok) {
				tokens = append(tokens, tok)
			}
		}
	default: // UUIDType
		return nil, false
	}
	return tokens, len(tokens) > 0
}

// lookupNumToken is the token of d, as canonNum writes it for a claimed number
// of the same value, or false when d is beyond every claimed number.
func lookupNumToken(d Decimal) (string, bool) {
	d = d.StripTrailingZeros()
	if d.Precision() > maxCoeffDigits {
		return "", false
	}
	if bound := int64(maxNumExp + lookupExpMargin); int64(d.scale) > bound || int64(d.scale) < -bound {
		return "", false
	}
	scale := int64(d.scale)
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(max(scale, -scale)), nil)
	r := new(big.Rat).SetInt(d.unscaled)
	if scale > 0 {
		r.Quo(r, new(big.Rat).SetInt(pow))
	} else {
		r.Mul(r, new(big.Rat).SetInt(pow))
	}
	return "n:" + r.RatString(), true
}
