package spi

// UniqueKey is a model-level composite unique key over scalar leaf fields.
// Fields are ordered dotted JSONPath leaves (same form as the schema's field paths).
//
// A store enforces the unique-key definitions of an entity's model as its
// own model store holds them (ModelDescriptor.UniqueKeys), read at commit.
// No caller passes unique-key definitions.
//
// The caller changes a model's state or its unique-key definitions (save,
// lock, unlock) only while no transaction that will write entities of that
// model is open. A store may read the unique-key definitions inside the
// committing transaction, so if the caller breaks this, the commit of such a
// transaction may check the unique-key definitions as they were when it
// began.
//
// A transaction's claims are computed at commit, from its final entities:
//
//  1. The commit reads the unique-key definitions of the model of every
//     entity whose final write in the transaction is a save, one read per
//     distinct model, from its stored model. The model's state is not
//     checked: the caller saves entities only into a LOCKED model (see
//     ModelStore). An entity whose final write is a delete needs no model
//     read.
//  2. It releases the claims of every entity the transaction wrote or
//     deleted.
//  3. It computes the claims of every entity whose final write is a save
//     (ComputeClaims), from the bytes that write was given, never from a
//     re-read of stored data, with the model's unique-key definitions as
//     read in step 1. A partial composite key fails the commit with
//     ErrPartialUniqueKey.
//  4. It inserts those claims. A value claimed twice inside the
//     transaction, or held by an entity outside the transaction's writes
//     (committed, or claimed by a concurrent transaction that commits
//     first), fails the commit with ErrUniqueViolation.
//
// A refused commit stores nothing. A save inside a transaction does no claim
// work, so a swap of values between entities, a chain of moves and a claim
// before the holder's free all commit when the final state is unique. A
// write outside a transaction is its own transaction and does steps 1-4
// atomically with the write.
//
// Two commits that each claim a value the other frees in the same commit
// can deadlock in a store that inserts claims under row locks. One of them
// fails with the retryable ErrConflict, and the other with
// ErrUniqueViolation, because the value it claims is still held when the
// first rolls back; the retry gets ErrUniqueViolation.
//
// A key compares values as an EQUALS condition does: two values that
// condition calls equal claim the same value, and two it calls different do
// not. A date or time is compared by value of its type, so two spellings of
// one instant collide. DateTypes records, per field, which strings are dates:
// a string is a date of the one recorded type [StringTypeOf] gives it over
// that field's record; any other string is text, compared byte for byte.
type UniqueKey struct {
	ID     string
	Fields []string
	// DateTypes is parallel to Fields: the date and time types each field
	// declared when the key was defined. A field with none has an empty set.
	// It is required: ComputeClaims refuses a key whose DateTypes does not
	// have one set per field, as an internal error. A store keeps it as it
	// keeps the rest of the key; in JSON each set is a list of type names
	// and an empty set is [], distinct from no record.
	DateTypes []DateTypeSet
}

// UniqueClaim is a computed assertion: the store must guarantee no OTHER live
// entity in the same (tenant, model name, model version) holds the same
// (KeyID, Signature). Signature is an opaque, type-tagged canonical encoding.
type UniqueClaim struct {
	KeyID     string
	Signature string
}

// CompositeUniqueKeyCapable is OPTIONAL on a StoreFactory: advertises composite
// unique-key support. Absence (or false) = unsupported. Additive; NOT part of
// the StoreFactory interface.
type CompositeUniqueKeyCapable interface {
	SupportsCompositeUniqueKeys() bool
}
