// Package spi defines the storage-plugin contract for cyoda-go.
//
// # Plugin Authoring — Minimal Example
//
// A storage plugin is a Go module that implements the Plugin interface
// and registers itself at package init() time:
//
//	package myplugin
//
//	import (
//		"context"
//		spi "github.com/cyoda/cyoda-go-spi"
//	)
//
//	func init() { spi.Register(&plugin{}) }
//
//	type plugin struct{}
//
//	func (p *plugin) Name() string { return "myplugin" }
//
//	func (p *plugin) NewFactory(
//		ctx context.Context,
//		getenv func(string) string,
//		opts ...spi.FactoryOption,
//	) (spi.StoreFactory, error) {
//		// Parse config via getenv (not os.Getenv — the core injects a
//		// closure so tests can supply a fake environment).
//		dsn := getenv("MYPLUGIN_DSN")
//
//		// Resolve options (e.g., a ClusterBroadcaster for cluster-wide
//		// notifications). Plugins that don't need any option can skip.
//		cfg := spi.ApplyFactoryOptions(opts)
//		_ = cfg.ClusterBroadcaster() // nil if unset
//
//		// Connect, run migrations, return a ready factory. Use ctx for
//		// all blocking setup work so unreachable infra fails fast.
//		return newStoreFactory(ctx, dsn), nil
//	}
//
// The binary is built with a blank import of the plugin:
//
//	import _ "example.com/myplugin"
//
// which causes init() to run and Register to install the plugin in the
// process-global registry. The core resolves the active backend at
// startup by calling spi.GetPlugin(name).
//
// # The getenv injection
//
// Plugins read their configuration through the injected getenv function,
// not os.Getenv directly. In production the core passes os.Getenv; in
// tests the core passes a closure over a map[string]string so that test
// fixtures can provide exactly the variables the test needs without
// leaking into the process environment.
//
// # Plugin-owned TransactionManager
//
// Each plugin provides its own TransactionManager via StoreFactory's
// TransactionManager(ctx) method. The plugin's TM implementation is
// free to couple tightly to the plugin's stores (memory does) or be a
// lightweight lifecycle tracker (postgres does — the pgx.Tx is tracked
// in a plugin-internal registry and stores look it up by txID when
// called inside an active transaction). The pattern for bridging a
// logical txID to a physical transaction handle:
//
//	// Begin registers the handle in the plugin's internal registry.
//	func (tm *TM) Begin(ctx context.Context) (string, context.Context, error) {
//		phys := openPhysical(ctx)
//		txID := uuid.UUID(tm.uuids.NewTimeUUID()).String()
//		tm.registry.Register(txID, phys)
//		state := &spi.TransactionState{ID: txID}
//		return txID, spi.WithTransaction(ctx, state), nil
//	}
//
//	// Stores resolve the handle from context.
//	func (f *StoreFactory) queryExecutor(ctx context.Context) Querier {
//		if state := spi.GetTransaction(ctx); state != nil {
//			if phys, ok := f.tm.Lookup(state.ID); ok {
//				return phys
//			}
//		}
//		return f.defaultExecutor  // e.g., a connection pool
//	}
//
// # Startable and Close — symmetry
//
// Plugins with background goroutines implement the optional Startable
// interface. The core calls Start(ctx) immediately after NewFactory
// and before any store-facing call (including TransactionManager), so
// plugins whose TransactionManager depends on Start's side effects
// (e.g. cassandra's shard-rebalance wait) can rely on the ordering.
// Plugins must tear down those goroutines in StoreFactory.Close():
// each goroutine observes either ctx.Done() or a shutdown channel
// closed by Close(); Close() waits (bounded) for them to exit with a
// sync.WaitGroup. Leaked goroutines compound under test-driven
// create/destroy cycles.
//
// # Dependencies
//
// The spi package depends on the Go standard library plus google/uuid
// and tidwall/gjson. Plugin authors depend only on this module; they do
// not depend on cyoda-go itself.
//
// # Predicate AST, and translating it
//
// Submodule spi/predicate holds the search-predicate AST and JSON
// parse/marshal helpers. Plugins with no search semantics may ignore it.
//
// A plugin that receives a predicate.Condition should translate it with
// [ConditionToFilter] rather than interpreting the AST itself. The
// resulting [Filter] is what the leaf-comparison kernel ([Prepare],
// [EvalLeaf]) evaluates, and building one any other way means answering
// the same query differently from every other backend — the comparison
// rules are type-directed and subtle enough that an independent
// implementation drifts rather than merely lagging. Declared types come
// from [FieldsMapFromSchema] over ModelDescriptor.Schema; supplying a nil
// fields map is not a safe degraded mode, and ConditionToFilter documents
// why.
//
// Narrowing on parts of a Filter in the plugin's own query dialect (SQL,
// CQL) is the separate and expected step, and [PlanPushdown] defines the
// split. The contract of a pushed leaf:
//
//   - It is exact ([LeafExact]), selecting a row if and only if the kernel
//     matches it, or a superset ([LeafSuperset]), selecting every row the
//     kernel matches and maybe more. A pushed predicate never under-selects:
//     a row it leaves out is never re-checked, so the result is silently
//     short.
//   - It is rendered from the [LeafView] the plan carries, not from the
//     Filter's raw operand.
//   - The kernel re-checks every candidate against the whole filter unless
//     the plan is exact: everything was pushed and every pushed leaf is
//     exact ([Pushdown].Residual is nil). Only then may a plugin skip the
//     re-check, push a row limit or aggregate in its own dialect.
//
// # Unique keys
//
// A store enforces the unique keys of its stored model ([UniqueKey]) and
// computes the claims of an entity with [ComputeClaims], never by its own
// reading of the document. A claim compares values as an EQUALS condition
// does, so a date or time is claimed by its value: each key records, in
// UniqueKey.DateTypes, the date and time types of each of its fields, and
// [ClaimToken] types a string by that record alone, with no schema. A store
// keeps the record with the key and returns it unchanged; a key without one
// cannot be claimed.
//
// A search whose EQUALS leaves cover a whole key may find its rows through
// that key's claims: the engine passes the model's keys in
// SearchOptions.UniqueKeys, and [PlanKeyLookup] gives the key and the claim
// signatures to look up. The claims hold the current committed state: there
// every entity the filter matches holds one of them, so the lookup is only an
// access path, and the filter is still applied to every row it finds. They do
// not cover any other state. At a point in time a store does not use them.
// Inside a transaction they miss two kinds of match: the transaction's own
// writes, which claim nothing until it commits, and, when the transaction
// reads at a snapshot older than the claims, the snapshot's holder of a value
// that a later commit moved to another entity. A store uses them inside a
// transaction only if it reads the claims at the transaction's snapshot and
// adds the entities the transaction wrote; otherwise it does not use them
// there.
package spi
