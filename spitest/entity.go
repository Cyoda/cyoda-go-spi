package spitest

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

func runEntitySuite(t *testing.T, h Harness, tracker *skipTracker) {
	// CRUD group (Task 4)
	runSubtest(t, h, tracker, "CreateAndGet", testEntityCreateAndGet)
	runSubtest(t, h, tracker, "Update", testEntityUpdate)
	runSubtest(t, h, tracker, "Save/ModelReferenceIsImmutable", testEntityModelImmutable)
	runSubtest(t, h, tracker, "Save/ModelReferenceIsImmutableWithinTx", testEntityModelImmutableWithinTx)
	runSubtest(t, h, tracker, "Save/ModelReferenceIsImmutableWithinTxAfterDelete", testEntityModelImmutableWithinTxAfterDelete)
	runSubtest(t, h, tracker, "Save/ModelReferenceFreedBySavepointRollback", testEntityModelFreedBySavepointRollbackAfterDelete)
	runSubtest(t, h, tracker, "Save/ModelReferenceFreedBySavepointRollbackNoDelete", testEntityModelFreedBySavepointRollbackNoDelete)
	runSubtest(t, h, tracker, "Save/ModelReferenceIsImmutableAfterSameTxCreateDelete", testEntityModelImmutableAfterSameTxCreateDelete)
	runSubtest(t, h, tracker, "CompareAndSave/ModelReferenceIsImmutable", testEntityCompareAndSaveModelImmutable)
	runSubtest(t, h, tracker, "CompareAndSave/ModelReferenceIsImmutableWithinTx", testEntityCompareAndSaveModelImmutableWithinTx)
	runSubtest(t, h, tracker, "Save/ModelReferenceIsImmutableAfterSameTxCreateDeleteAll", testEntityModelImmutableAfterSameTxCreateDeleteAll)
	runSubtest(t, h, tracker, "Save/CallerCreationDateIgnored", testEntitySaveIgnoresCallerCreationDate)
	runSubtest(t, h, tracker, "Save/UpdateDoesNotRestampCreationDate", testEntityUpdateDoesNotRestampCreationDate)
	runSubtest(t, h, tracker, "Save/NonTxIgnoresCallerTransactionID", testEntityNonTxIgnoresCallerTransactionID)
	runSubtest(t, h, tracker, "Save/NonTxEachWriteOwnVersion", testEntityNonTxEachWriteOwnVersion)
	runSubtest(t, h, tracker, "Save/NonTxIgnoresCallerChangeType", testEntityNonTxIgnoresCallerChangeType)
	runSubtest(t, h, tracker, "Save/InTxIgnoresCallerChangeType", testEntityInTxIgnoresCallerChangeType)
	runSubtest(t, h, tracker, "Save/PendingReadCarriesStoreMetadata", testEntityPendingReadCarriesStoreMetadata)
	runSubtest(t, h, tracker, "SaveAll/Ordering", testEntitySaveAllOrdering)
	runSubtest(t, h, tracker, "SaveAll/PartialFailureAtomicity", testEntitySaveAllAtomicity)
	runSubtest(t, h, tracker, "Get/NotFound", testEntityGetNotFound)
	runSubtest(t, h, tracker, "Delete", testEntityDelete)
	runSubtest(t, h, tracker, "Delete/NotFound", testEntityDeleteNotFound)
	runSubtest(t, h, tracker, "DeleteAll", testEntityDeleteAll)
	runSubtest(t, h, tracker, "Exists", testEntityExists)
	runSubtest(t, h, tracker, "Count", testEntityCount)
	runSubtest(t, h, tracker, "CountByState", testEntityCountByState)
	runSubtest(t, h, tracker, "Count/AsAt", testEntityCountAsAt)
	runSubtest(t, h, tracker, "Count/AsAtCommittedOnlyInTx", testEntityCountAsAtCommittedOnlyInTx)
	runSubtest(t, h, tracker, "CountByState/AsAt", testEntityCountByStateAsAt)
	runSubtest(t, h, tracker, "CountByState/EmptyStateFilter", testEntityCountByStateEmptyStateFilter)
	runSubtest(t, h, tracker, "CountByState/AsAtCommittedOnlyInTx", testEntityCountByStateAsAtCommittedOnlyInTx)
	runSubtest(t, h, tracker, "GetVersionMetadata/CommittedOnlyInTx", testEntityVersionMetadataCommittedOnlyInTx)
	runSubtest(t, h, tracker, "Count/InTxBufferShapes", testEntityCountInTxBufferShapes)
	runSubtest(t, h, tracker, "JSONFidelity/DeepNesting", testEntityJSONFidelity)
	runSubtest(t, h, tracker, "DataFieldNamedMetaRoundTrips", testEntityDataFieldNamedMetaRoundTrips)

	// Temporal group (Task 5)
	runSubtest(t, h, tracker, "GetAsAt/Historical", testEntityGetAsAtHistorical)
	runSubtest(t, h, tracker, "GetAsAt/FullMetaPopulated", testEntityGetAsAtMeta)
	runSubtest(t, h, tracker, "GetAsAt/BeforeAnyWrite", testEntityGetAsAtBefore)
	runSubtest(t, h, tracker, "GetAsAt/AfterDelete", testEntityGetAsAtAfterDelete)
	runSubtest(t, h, tracker, "GetAsAt/CommittedOnlyInTx", testEntityGetAsAtCommittedOnlyInTx)
	runSubtest(t, h, tracker, "GetVersionMetadata/Ordering", testEntityVersionMetadataOrdering)
	runSubtest(t, h, tracker, "GetVersionMetadata/TransitionPerVersion", testEntityVersionMetadataTransitionPerVersion)
	runSubtest(t, h, tracker, "GetVersionMetadata/TombstoneTransitionEmpty", testEntityVersionMetadataTombstoneTransitionEmpty)
	runSubtest(t, h, tracker, "GetVersionMetadata/RecreateAfterDelete", testEntityVersionMetadataRecreateAfterDelete)
	runSubtest(t, h, tracker, "GetVersionMetadata/EmptyWindowIsNotAnError", testEntityGetVersionMetadataEmptyWindowIsNotAnError)
	runSubtest(t, h, tracker, "GetVersionMetadata/LimitCaps", testEntityGetVersionMetadataLimitCaps)
	runSubtest(t, h, tracker, "GetVersionMetadata/UntilBound", testEntityGetVersionMetadataUntilBound)

	// Paging + purposed history-read group (S5)
	runSubtest(t, h, tracker, "GetPage/OrderAndBounds", testEntityGetPageOrderAndBounds)
	runSubtest(t, h, tracker, "GetPage/AsAtSnapshot", testEntityGetPageAsAtSnapshot)
	runSubtest(t, h, tracker, "GetPage/AsAtCommittedOnlyInTx", testEntityGetPageAsAtCommittedOnlyInTx)
	runSubtest(t, h, tracker, "GetPage/InTxWithStagedDeletes", testEntityGetPageInTxWithStagedDeletes)
	runSubtest(t, h, tracker, "GetPage/InTxRecordsReadSet", testEntityGetPageInTxRecordsReadSet)
	runSubtest(t, h, tracker, "PointInTime/DeleteRecreateSameTxResolvesToRecreate", testEntityPITDeleteRecreateSameTxResolvesToRecreate)
	runSubtest(t, h, tracker, "GetVersionByTransaction/DeletedNeverMatches", testEntityGetVersionByTransactionDeletedNeverMatches)
	runSubtest(t, h, tracker, "GetVersionByTransaction/EmptyTxID", testEntityGetVersionByTransactionEmptyTxID)
	runSubtest(t, h, tracker, "GetVersionByTransaction/UnrelatedTxID", testEntityGetVersionByTransactionUnrelatedTxID)

	// Concurrent / Isolation group (Task 6)
	runSubtest(t, h, tracker, "CompareAndSave/Success", testEntityCompareAndSaveSuccess)
	runSubtest(t, h, tracker, "CompareAndSave/Conflict", testEntityCompareAndSaveConflict)
	runSubtest(t, h, tracker, "CompareAndSave/ExpectedIDIsLiteral", testEntityCompareAndSaveExpectedIDIsLiteral)
	runSubtest(t, h, tracker, "CompareAndSave/EmptyExpectedIDRejected", testEntityCompareAndSaveEmptyExpectedIDRejected)
	runSubtest(t, h, tracker, "Concurrent/ConflictingUpdate", testEntityConcurrentConflict)
	runSubtest(t, h, tracker, "Concurrent/DifferentEntities", testEntityConcurrentDifferent)
	runSubtest(t, h, tracker, "TenantIsolation/Get", testEntityTenantIsolationGet)
	runSubtest(t, h, tracker, "TenantIsolation/Delete", testEntityTenantIsolationDelete)
	runSubtest(t, h, tracker, "TenantIsolation/GetPage", testEntityTenantIsolationGetPage)
	runSubtest(t, h, tracker, "TenantIsolation/Search", testEntityTenantIsolationSearch)
	runSubtest(t, h, tracker, "TenantIsolation/Count", testEntityTenantIsolationCount)
	runSubtest(t, h, tracker, "EmptyTenant", testEntityEmptyTenant)

	// Attribution group (follow-on-action attribution design)
	runSubtest(t, h, tracker, "Attribution/ExecutorRoundTrip", testEntityExecutorRoundTrip)

	// One version per entity per transaction
	runOneVersionSuite(t, h, tracker)
}

func testEntityCreateAndGet(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-crud", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-crud", id, map[string]any{"k": "v"}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, id, got.Meta.ID)
	require.Equal(t, "m-crud", got.Meta.ModelRef.EntityName)
	// State is intentionally NOT asserted: it is set by the workflow engine
	// when a model has a workflow defined. Bare saves with no workflow
	// correctly leave State empty. State semantics are validated at the
	// app level (parity suite), not at the SPI layer.
	require.False(t, got.Meta.CreationDate.IsZero(), "CreationDate meta must be populated")
	require.False(t, got.Meta.LastModifiedDate.IsZero(), "LastModifiedDate meta must be populated")
	require.NotEmpty(t, got.Meta.TransactionID, "TransactionID meta must be populated")
}

func testEntityUpdate(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-upd", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-upd", id, map[string]any{"v": 1}))
		require.NoError(t, err)
	})

	h.AdvanceClock(1 * time.Millisecond)

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-upd", id, map[string]any{"v": 2}))
		require.NoError(t, err)
	})

	es, _ := h.Factory.EntityStore(ctx)
	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, id, got.Meta.ID)
	require.Contains(t, string(got.Data), `"v":2`)
}

// testEntitySaveIgnoresCallerCreationDate pins that an entity's creation
// date belongs to the STORE, not the caller: a value set on the entity
// before Save is ignored and the store assigns the committing transaction's
// instant instead.
//
// This is not hygiene. An engine typically populates Meta.CreationDate from
// its own clock when it builds the entity — before it opens the transaction
// — so a backend that honours the incoming value dates the entity at the
// moment the write STARTED rather than at the moment it committed. The gap
// is the whole transaction lifetime, processor callouts included, and it
// reintroduces exactly the defect commit-instant stamping removes: two
// entities written by one transaction can report different creation dates,
// and a point-in-time read at an instant between the two values disagrees
// with itself.
//
// Both write paths are covered, because a backend can easily fix one and
// leave the other: the transactional path and the direct, non-transactional
// one.
func testEntitySaveIgnoresCallerCreationDate(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "caller-creation-date", ModelVersion: "1"})
	planted := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

	txEntityID := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		e := newEntity(t, "caller-creation-date", txEntityID, map[string]any{"n": 1})
		e.Meta.CreationDate = planted
		e.Meta.LastModifiedDate = planted
		_, err := es.Save(txCtx, e)
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	got, err := es.Get(ctx, txEntityID)
	require.NoError(t, err)
	require.False(t, got.Meta.CreationDate.IsZero(), "CreationDate must be populated")
	require.False(t, got.Meta.CreationDate.Equal(planted),
		"a caller-supplied CreationDate must be ignored and replaced by the commit instant; got the planted value %v", planted)
	require.False(t, got.Meta.LastModifiedDate.Equal(planted),
		"a caller-supplied LastModifiedDate must be ignored and replaced by the commit instant")

	directID := newID()
	direct := newEntity(t, "caller-creation-date", directID, map[string]any{"n": 2})
	direct.Meta.CreationDate = planted
	direct.Meta.LastModifiedDate = planted
	_, err = es.Save(ctx, direct)
	require.NoError(t, err)

	gotDirect, err := es.Get(ctx, directID)
	require.NoError(t, err)
	require.False(t, gotDirect.Meta.CreationDate.IsZero(), "CreationDate must be populated")
	require.False(t, gotDirect.Meta.CreationDate.Equal(planted),
		"a caller-supplied CreationDate must be ignored on a non-transactional Save too")
	require.False(t, gotDirect.Meta.LastModifiedDate.Equal(planted),
		"a caller-supplied LastModifiedDate must be ignored on a non-transactional Save too")
}

// testEntityUpdateDoesNotRestampCreationDate pins the other half of the rule
// testEntitySaveIgnoresCallerCreationDate begins: a create takes the
// committing transaction's instant, and every LATER write must carry that
// date forward rather than take its own — whatever the caller supplies.
//
// Two history shapes, because they reach different code on any backend that
// derives the carried-forward date from the entity's version list:
//
//   - the ordinary one, whose history begins with the create; and
//   - one whose history begins with a TOMBSTONE, left by a create and a
//     delete committed in the same transaction — the shape
//     Save/ModelReferenceIsImmutableAfterSameTxCreateDelete also exercises.
//     A backend that asks for "the first version" instead of "the first
//     version that still carries an entity" finds no entity there, and
//     silently restamps the creation date on every subsequent update.
//
// In the second shape the entity was created by the transaction that also
// deleted it, so its creation date is that transaction's commit instant —
// the tombstone's timestamp — and the recreate and every later update keep
// it.
func testEntityUpdateDoesNotRestampCreationDate(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "update-creation-date", ModelVersion: "1"})
	planted := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	// Shape one — ordinary history.
	plainID := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		txEs, _ := h.Factory.EntityStore(txCtx)
		_, err := txEs.Save(txCtx, newEntity(t, "update-creation-date", plainID, map[string]any{"n": 1}))
		require.NoError(t, err)
	})

	created, err := es.Get(ctx, plainID)
	require.NoError(t, err)
	createdAt := created.Meta.CreationDate
	require.False(t, createdAt.IsZero(), "CreationDate must be populated")

	h.AdvanceClock(1 * time.Millisecond)

	withTx(t, h, ctx, func(txCtx context.Context) {
		txEs, _ := h.Factory.EntityStore(txCtx)
		upd := newEntity(t, "update-creation-date", plainID, map[string]any{"n": 2})
		upd.Meta.CreationDate = planted
		_, err := txEs.Save(txCtx, upd)
		require.NoError(t, err)
	})

	updated, err := es.Get(ctx, plainID)
	require.NoError(t, err)
	require.True(t, updated.Meta.CreationDate.Equal(createdAt),
		"an update must carry the entity's creation date forward: was %v, now %v", createdAt, updated.Meta.CreationDate)
	require.False(t, updated.Meta.CreationDate.Equal(planted),
		"an update must not adopt a caller-supplied CreationDate")

	// Shape two — history that begins with a tombstone.
	tombID := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		txEs, _ := h.Factory.EntityStore(txCtx)
		_, err := txEs.Save(txCtx, newEntity(t, "update-creation-date", tombID, map[string]any{"n": 1}))
		require.NoError(t, err)
		require.NoError(t, txEs.Delete(txCtx, tombID))
	})
	tombstones, err := es.GetVersionMetadata(ctx, tombID, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, tombstones, 1, "a create and a delete in one transaction record one version")
	firstCreatedAt := tombstones[0].Timestamp

	h.AdvanceClock(1 * time.Millisecond)

	withTx(t, h, ctx, func(txCtx context.Context) {
		txEs, _ := h.Factory.EntityStore(txCtx)
		_, err := txEs.Save(txCtx, newEntity(t, "update-creation-date", tombID, map[string]any{"n": 2}))
		require.NoError(t, err)
	})

	recreated, err := es.Get(ctx, tombID)
	require.NoError(t, err)
	recreatedAt := recreated.Meta.CreationDate
	require.True(t, recreatedAt.Equal(firstCreatedAt),
		"a recreate must keep the creation date of the transaction that created the entity: got %v, want %v",
		recreatedAt, firstCreatedAt)

	h.AdvanceClock(1 * time.Millisecond)

	withTx(t, h, ctx, func(txCtx context.Context) {
		txEs, _ := h.Factory.EntityStore(txCtx)
		upd := newEntity(t, "update-creation-date", tombID, map[string]any{"n": 3})
		upd.Meta.CreationDate = planted
		_, err := txEs.Save(txCtx, upd)
		require.NoError(t, err)
	})

	afterUpdate, err := es.Get(ctx, tombID)
	require.NoError(t, err)
	require.True(t, afterUpdate.Meta.CreationDate.Equal(recreatedAt),
		"an update must not restamp the creation date of an entity whose history begins with a tombstone: was %v, now %v",
		recreatedAt, afterUpdate.Meta.CreationDate)
	require.False(t, afterUpdate.Meta.CreationDate.Equal(planted),
		"an update must not adopt a caller-supplied CreationDate")
}

// testEntityModelImmutable asserts an entity's model reference cannot
// change. Backends that overwrite it silently rewrite which model the
// entity's history belongs to, and a point-in-time read of the former model
// then loses the entity entirely. The second Save runs outside a
// transaction (the same shape a compare-and-save or a direct client write
// takes), so this pins the check against COMMITTED state.
func testEntityModelImmutable(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model", ModelVersion: "2"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "immutable-model", id, map[string]any{"n": 1}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	second := newEntity(t, "immutable-model", id, map[string]any{"n": 2})
	second.Meta.ModelRef.ModelVersion = "2"
	_, err = es.Save(ctx, second)
	require.Error(t, err, "saving an existing entity under a different model must be rejected")
	require.True(t, errors.Is(err, spi.ErrEntityModelMismatch),
		"must wrap ErrEntityModelMismatch; got: %v", err)
}

// testEntityModelImmutableWithinTx pins the same rejection at the moment a
// buffered backend BUFFERS the conflicting write, not only when it later
// flushes at commit. memory and sqlite hold in-transaction writes in a
// per-transaction buffer rather than applying them to committed state
// immediately, so a naive implementation could defer the model check to
// flush time — silently accepting the mismatched Save call and only failing
// (or worse, not failing) at Commit, after the caller already believes the
// write succeeded. Save must reject it at the call that makes it.
func testEntityModelImmutableWithinTx(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-tx", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-tx", ModelVersion: "2"})
	id := newID()
	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx, err := tm.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tm.Rollback(txCtx, txID) }()

	es, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	_, err = es.Save(txCtx, newEntity(t, "immutable-model-tx", id, map[string]any{"n": 1}))
	require.NoError(t, err)

	second := newEntity(t, "immutable-model-tx", id, map[string]any{"n": 2})
	second.Meta.ModelRef.ModelVersion = "2"
	_, err = es.Save(txCtx, second)
	require.Error(t, err, "a same-transaction Save under a different model must be rejected at buffer time")
	require.True(t, errors.Is(err, spi.ErrEntityModelMismatch),
		"must wrap ErrEntityModelMismatch; got: %v", err)
}

// testEntityModelImmutableWithinTxAfterDelete pins that a delete does not free
// an entity's model inside the transaction either: create an id under one
// model and delete it in the same transaction, and a Save of that id under a
// different model is rejected at buffer time, as it is without the delete
// (Save/ModelReferenceIsImmutableWithinTx) and after the commit
// (Save/ModelReferenceIsImmutableAfterSameTxCreateDelete). The model is fixed
// at creation for the life of the id, including across delete and recreate.
//
// There is no CompareAndSave variant: after a delete staged in the caller's
// transaction no CompareAndSave can succeed (see its doc), so it never
// reaches a model check.
func testEntityModelImmutableWithinTxAfterDelete(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-tx-del", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-tx-del", ModelVersion: "2"})
	id := newID()
	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	_, txCtx := beginGuarded(t, tm, ctx) // rolled back at cleanup: a failed write aborts a postgres transaction

	es, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	_, err = es.Save(txCtx, newEntity(t, "immutable-model-tx-del", id, map[string]any{"n": 1}))
	require.NoError(t, err)
	require.NoError(t, es.Delete(txCtx, id))

	second := newEntity(t, "immutable-model-tx-del", id, map[string]any{"n": 2})
	second.Meta.ModelRef.ModelVersion = "2"
	_, err = es.Save(txCtx, second)
	require.Error(t, err, "a same-transaction Save under a different model after create and delete must be rejected at buffer time")
	require.True(t, errors.Is(err, spi.ErrEntityModelMismatch),
		"must wrap ErrEntityModelMismatch; got: %v", err)
}

// testEntityModelFreedBySavepointRollbackAfterDelete pins that a rollback to a
// savepoint undoes a create completely, its model included: savepoint, create
// an id under model A, delete it, roll back to the savepoint, and the id was
// never created, so a Save under model B creates it under model B.
func testEntityModelFreedBySavepointRollbackAfterDelete(t *testing.T, h Harness) {
	testEntityModelFreedBySavepointRollback(t, h, true)
}

// testEntityModelFreedBySavepointRollbackNoDelete is the same without the
// delete: savepoint, create under model A, roll back, Save under model B.
func testEntityModelFreedBySavepointRollbackNoDelete(t *testing.T, h Harness) {
	testEntityModelFreedBySavepointRollback(t, h, false)
}

func testEntityModelFreedBySavepointRollback(t *testing.T, h Harness, deleteBeforeRollback bool) {
	ctx := tenantContext(h.NewTenant())
	refA := spi.ModelRef{EntityName: "model-freed-by-sp", ModelVersion: "1"}
	refB := spi.ModelRef{EntityName: "model-freed-by-sp", ModelVersion: "2"}
	EnsureLockedModel(t, h.Factory, ctx, refA)
	EnsureLockedModel(t, h.Factory, ctx, refB)
	id := newID()
	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, ctx)
	es, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)

	sp, err := tm.Savepoint(txCtx, txID)
	require.NoError(t, err)
	_, err = es.Save(txCtx, newEntity(t, refA.EntityName, id, map[string]any{"n": 1}))
	require.NoError(t, err)
	if deleteBeforeRollback {
		require.NoError(t, es.Delete(txCtx, id))
	}
	require.NoError(t, tm.RollbackToSavepoint(txCtx, txID, sp))

	second := newEntity(t, refB.EntityName, id, map[string]any{"n": 2})
	second.Meta.ModelRef = refB
	_, err = es.Save(txCtx, second)
	require.NoError(t, err, "the rollback undid the create under model A, so a Save under model B creates the entity")
	require.NoError(t, tm.Commit(txCtx, txID))

	readEs, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	got, err := readEs.Get(ctx, id)
	require.NoError(t, err)
	require.Equal(t, refB, got.Meta.ModelRef, "the entity is stored under model B")
	metas, err := readEs.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, metas, 1, "one version: the create under model B")
	require.Equal(t, "CREATED", metas[0].ChangeType)
}

// testEntityModelImmutableAfterSameTxCreateDelete pins the rejection for the
// shape that most naturally hides it from a naive implementation: create and
// delete the same id inside ONE transaction, commit, then try to recreate it
// under a different model. A buffering backend's create is never separately
// flushed here — Delete evicts it from the transaction's buffer before
// commit, so the tombstone commit appends is the ONLY committed version for
// this id. That tombstone still marks the id as belonging to its original
// model: a soft-deleted entity keeps its row and its history, so recreating
// it under a different model is exactly the rewrite this invariant forbids.
// (The existing create-then-delete coverage elsewhere in this suite only
// ever rolls back, so it never commits the tombstone this case depends on.)
func testEntityModelImmutableAfterSameTxCreateDelete(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cd", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cd", ModelVersion: "2"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "immutable-model-cd", id, map[string]any{"n": 1}))
		require.NoError(t, err)
		require.NoError(t, es.Delete(txCtx, id))
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	second := newEntity(t, "immutable-model-cd", id, map[string]any{"n": 2})
	second.Meta.ModelRef.ModelVersion = "2"
	_, err = es.Save(ctx, second)
	require.Error(t, err, "recreating an id whose create+delete committed in one transaction must still be rejected under a different model")
	require.True(t, errors.Is(err, spi.ErrEntityModelMismatch),
		"must wrap ErrEntityModelMismatch; got: %v", err)
}

// testEntityCompareAndSaveModelImmutable pins the same rejection through
// CompareAndSave, not only Save. A backend whose CompareAndSave does not
// itself funnel through Save's enforcement (memory, sqlite — see their
// entity_store.go) needs its own check; postgres is covered incidentally
// because its CompareAndSave funnels through the same saveOn Save uses.
// expectedTxID is the entity's REAL current transaction ID, so the
// transaction-identity check a CAS also performs passes — isolating the
// model check as the only thing that can fail, on every backend
// regardless of which check it runs first internally.
func testEntityCompareAndSaveModelImmutable(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cas", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cas", ModelVersion: "2"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "immutable-model-cas", id, map[string]any{"n": 1}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.NotEmpty(t, got.Meta.TransactionID, "TransactionID meta must be populated")

	second := newEntity(t, "immutable-model-cas", id, map[string]any{"n": 2})
	second.Meta.ModelRef.ModelVersion = "2"
	_, err = es.CompareAndSave(ctx, second, got.Meta.TransactionID)
	require.Error(t, err, "CompareAndSave against a matching transaction ID must still be rejected under a different model")
	require.True(t, errors.Is(err, spi.ErrEntityModelMismatch),
		"must wrap ErrEntityModelMismatch; got: %v", err)
}

// testEntityCompareAndSaveModelImmutableWithinTx pins the same rejection as
// testEntityCompareAndSaveModelImmutable, but through the IN-TRANSACTION
// branch of CompareAndSave, not the non-transactional one. memory and sqlite
// implement a separate check on that branch (see checkModelImmutable /
// checkModelImmutableInTx in their entity_store.go, called before either the
// buffer or committed-store comparison runs) — a naive implementation could
// enforce the non-tx path and still let this one drop the check. The initial
// Save commits via withTx (not a rollback-only helper) so got.Meta.TransactionID
// names a REAL committed transaction; the CompareAndSave under test then runs
// inside a second, still-open transaction, isolating the model check as the
// only thing that can fail — the CAS's own transaction-identity comparison
// still passes because expectedTxID is that real committed value.
func testEntityCompareAndSaveModelImmutableWithinTx(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cas-tx", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cas-tx", ModelVersion: "2"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "immutable-model-cas-tx", id, map[string]any{"n": 1}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.NotEmpty(t, got.Meta.TransactionID, "TransactionID meta must be populated")

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx, err := tm.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = tm.Rollback(txCtx, txID) }()

	txEs, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	second := newEntity(t, "immutable-model-cas-tx", id, map[string]any{"n": 2})
	second.Meta.ModelRef.ModelVersion = "2"
	_, err = txEs.CompareAndSave(txCtx, second, got.Meta.TransactionID)
	require.Error(t, err, "an in-transaction CompareAndSave against the entity's real committed transaction ID must still be rejected under a different model")
	require.True(t, errors.Is(err, spi.ErrEntityModelMismatch),
		"must wrap ErrEntityModelMismatch; got: %v", err)
}

// testEntityModelImmutableAfterSameTxCreateDeleteAll pins the same rejection
// as testEntityModelImmutableAfterSameTxCreateDelete, but through DeleteAll's
// staging call site rather than Delete's. memory and sqlite evict
// same-transaction-buffered entities from DeleteAll through separately
// hand-written code (structurally parallel to, but not shared with, Delete's
// eviction) — a regression there would go uncaught by Delete's case because
// nothing else invokes DeleteAll against a same-transaction-buffered entity.
// Create and DeleteAll the same id inside ONE transaction, commit, then try
// to recreate it under a different model: the tombstone DeleteAll's flush
// appends is the only committed version for this id, and it still marks the
// id as belonging to its original model.
func testEntityModelImmutableAfterSameTxCreateDeleteAll(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cda", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "immutable-model-cda", ModelVersion: "2"})
	id := newID()
	mref := spi.ModelRef{EntityName: "immutable-model-cda", ModelVersion: "1"}
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "immutable-model-cda", id, map[string]any{"n": 1}))
		require.NoError(t, err)
		require.NoError(t, es.DeleteAll(txCtx, mref))
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	second := newEntity(t, "immutable-model-cda", id, map[string]any{"n": 2})
	second.Meta.ModelRef.ModelVersion = "2"
	_, err = es.Save(ctx, second)
	require.Error(t, err, "recreating an id whose create+DeleteAll committed in one transaction must still be rejected under a different model")
	require.True(t, errors.Is(err, spi.ErrEntityModelMismatch),
		"must wrap ErrEntityModelMismatch; got: %v", err)
}

func testEntityGetNotFound(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	es, _ := h.Factory.EntityStore(ctx)
	_, err := es.Get(ctx, newID()) // valid UUID that was never written
	require.ErrorIs(t, err, spi.ErrNotFound)
}

func testEntityDelete(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-del", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-del", id, map[string]any{}))
		require.NoError(t, err)
	})

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		require.NoError(t, es.Delete(txCtx, id))
	})

	es, _ := h.Factory.EntityStore(ctx)
	_, err := es.Get(ctx, id)
	require.ErrorIs(t, err, spi.ErrNotFound)
}

func testEntityDeleteNotFound(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		err := es.Delete(txCtx, newID()) // valid UUID that was never created
		require.ErrorIs(t, err, spi.ErrNotFound)
	})
}

func testEntityDeleteAll(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-delall", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-delall", ModelVersion: "1"}
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		for i := 0; i < 3; i++ {
			_, err := es.Save(txCtx, newEntity(t, "m-delall", newID(), map[string]any{}))
			require.NoError(t, err)
		}
	})

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		require.NoError(t, es.DeleteAll(txCtx, mref))
	})

	es, _ := h.Factory.EntityStore(ctx)
	n, err := es.Count(ctx, mref, nil)
	require.NoError(t, err)
	require.Equal(t, int64(0), n)
}

func testEntityExists(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-ex", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-ex", id, map[string]any{}))
		require.NoError(t, err)
	})
	es, _ := h.Factory.EntityStore(ctx)
	ok, err := es.Exists(ctx, id)
	require.NoError(t, err)
	require.True(t, ok)

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		require.NoError(t, es.Delete(txCtx, id))
	})
	ok, err = es.Exists(ctx, id)
	require.NoError(t, err)
	require.False(t, ok)
}

func testEntityCount(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cnt", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-cnt", ModelVersion: "1"}
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		for i := 0; i < 7; i++ {
			_, err := es.Save(txCtx, newEntity(t, "m-cnt", newID(), map[string]any{}))
			require.NoError(t, err)
		}
	})
	es, _ := h.Factory.EntityStore(ctx)
	n, err := es.Count(ctx, mref, nil)
	require.NoError(t, err)
	require.Equal(t, int64(7), n)
}

func testEntityCountByState(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cbs", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-cbs", ModelVersion: "1"}

	// Empty model: nil filter -> empty map.
	es, _ := h.Factory.EntityStore(ctx)
	got, err := es.CountByState(ctx, mref, nil, nil)
	require.NoError(t, err)
	require.Empty(t, got, "empty model with nil filter should return empty map")

	// Empty model: non-nil-but-empty-slice filter -> empty map (no storage call expected).
	got, err = es.CountByState(ctx, mref, []string{}, nil)
	require.NoError(t, err)
	require.Empty(t, got, "empty filter slice should return empty map")

	// Save 3 in "new", 2 in "approved", 1 in "rejected", and 1 deleted "approved" (must NOT count).
	withTx(t, h, ctx, func(txCtx context.Context) {
		esTx, _ := h.Factory.EntityStore(txCtx)
		for i := 0; i < 3; i++ {
			e := newEntity(t, "m-cbs", newID(), map[string]any{"i": i})
			e.Meta.State = "new"
			_, err := esTx.Save(txCtx, e)
			require.NoError(t, err)
		}
		for i := 0; i < 2; i++ {
			e := newEntity(t, "m-cbs", newID(), map[string]any{"i": i})
			e.Meta.State = "approved"
			_, err := esTx.Save(txCtx, e)
			require.NoError(t, err)
		}
		e := newEntity(t, "m-cbs", newID(), map[string]any{"i": 99})
		e.Meta.State = "rejected"
		_, err := esTx.Save(txCtx, e)
		require.NoError(t, err)

		toDel := newEntity(t, "m-cbs", newID(), map[string]any{"i": 100})
		toDel.Meta.State = "approved"
		_, err = esTx.Save(txCtx, toDel)
		require.NoError(t, err)
		require.NoError(t, esTx.Delete(txCtx, toDel.Meta.ID))
	})

	// nil filter -> all states (deleted excluded).
	got, err = es.CountByState(ctx, mref, nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"new": 3, "approved": 2, "rejected": 1}, got)

	// Filter to "approved" only.
	got, err = es.CountByState(ctx, mref, []string{"approved"}, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"approved": 2}, got)

	// Filter including a missing state — missing omitted (not zero-valued).
	got, err = es.CountByState(ctx, mref, []string{"approved", "missing"}, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"approved": 2}, got)

	// Tenant isolation.
	otherCtx := tenantContext(h.NewTenant())
	esOther, _ := h.Factory.EntityStore(otherCtx)
	got, err = esOther.CountByState(otherCtx, mref, nil, nil)
	require.NoError(t, err)
	require.Empty(t, got, "different tenant must not see other tenant's entities")

	// Transactional visibility.
	withTx(t, h, ctx, func(txCtx context.Context) {
		esTx, _ := h.Factory.EntityStore(txCtx)
		e := newEntity(t, "m-cbs", newID(), map[string]any{"tx": true})
		e.Meta.State = "in_review"
		_, err := esTx.Save(txCtx, e)
		require.NoError(t, err)

		got, err := esTx.CountByState(txCtx, mref, []string{"in_review"}, nil)
		require.NoError(t, err)
		require.Equal(t, map[string]int64{"in_review": 1}, got, "uncommitted tx save must be visible inside tx")
	})

	// State transition: an entity saved at one state and re-saved at another
	// in a separate transaction must count under its CURRENT state, not its
	// prior state. This catches a class of indexed-backend bugs where same-
	// commit IN/OUT pairs from a re-save can be misclassified depending on
	// scan order across value-keyed partitions.
	//
	// "approved" → "rejected" is chosen deliberately: when an indexed backend
	// partitions by the indexed value (e.g. cassandra's index_string_data
	// keyed by period_val derived from the value), period_val("approved") =
	// "ap" sorts BEFORE period_val("rejected") = "re". A scan that processes
	// the OUT row in the "approved" partition first and uses strict
	// submitTime > w.submitTime to update its winner map will fail to update
	// the winner when the IN row arrives in the "rejected" partition with the
	// SAME submit_time — silently dropping the entity from the count. Any
	// backend that survives this scenario must tie-break IN over OUT at
	// equal submit_time.
	//
	// Backends that read state directly from the current entity row
	// (memory/sqlite/postgres in cyoda-go) pass this naturally because they
	// never see historical IN/OUT markers; the test still locks the contract
	// for them so a future indexed implementation cannot regress.
	// The payload also embeds {"_meta": {"state": ...}} alongside Meta.State
	// because some backends (notably the cassandra plugin's lifecycle indexer
	// at AddLifecycleIndexEntries) read the prior state from the prevData
	// payload, not from Meta.State. Without an embedded _meta.state in the
	// PRIOR payload, those backends see oldState="" on re-save and emit only
	// IN(newState) — the bug's IN+OUT-at-same-submit-time pattern never
	// arises and the bug is not exercised. Backends that read state directly
	// from the entity row (memory/sqlite/postgres) ignore the payload _meta
	// and pass naturally.
	transitionID := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		esTx, _ := h.Factory.EntityStore(txCtx)
		e := newEntity(t, "m-cbs", transitionID, map[string]any{
			"v":     1,
			"_meta": map[string]any{"state": "approved"},
		})
		e.Meta.State = "approved"
		_, err := esTx.Save(txCtx, e)
		require.NoError(t, err)
	})
	withTx(t, h, ctx, func(txCtx context.Context) {
		esTx, _ := h.Factory.EntityStore(txCtx)
		e := newEntity(t, "m-cbs", transitionID, map[string]any{
			"v":     2,
			"_meta": map[string]any{"state": "rejected"},
		})
		e.Meta.State = "rejected"
		_, err := esTx.Save(txCtx, e)
		require.NoError(t, err)
	})

	// After the transition, totals should be:
	//   new: 3 (unchanged from initial setup)
	//   approved: 2 (unchanged — transitionID was saved at approved then moved away)
	//   rejected: 2 (was 1 before; +1 for the transitioned entity)
	//   in_review: 1 (from the prior transactional-visibility section, which committed)
	got, err = es.CountByState(ctx, mref, nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"new": 3, "approved": 2, "rejected": 2, "in_review": 1}, got,
		"after state transition, entity must count under post-transition state")
}

// In-transaction Count and CountByState reflect the transaction's own view
// for every buffer shape: create, update with state change, delete of a
// committed entity, create-then-delete, delete-then-save, and DeleteAll.
func testEntityCountInTxBufferShapes(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cnt-tx", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-cnt-tx", ModelVersion: "1"}
	ids := make([]string, 4)
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		for i := range ids {
			ids[i] = newID()
			state := []string{"open", "closed"}[i%2]
			// The payload embeds _meta.state alongside Meta.State for the same
			// reason testEntityCountByState does — see its comment: a backend
			// whose lifecycle indexer derives the PRIOR state from the prior
			// payload sees oldState="" without it, never emits the OUT marker,
			// and the "update with state change" step below would not exercise
			// the transition its expectation depends on.
			e := newEntity(t, mref.EntityName, ids[i], map[string]any{
				"i":     i,
				"_meta": map[string]any{"state": state},
			})
			e.Meta.State = state
			_, err := es.Save(txCtx, e)
			require.NoError(t, err)
		}
	})

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	_, txCtx := beginGuarded(t, tm, ctx)
	es, _ := h.Factory.EntityStore(txCtx)
	save := func(id, state string) {
		// _meta.state as above: the re-save of a committed entity below is a
		// prior-state-derived transition on indexer-backed backends.
		e := newEntity(t, mref.EntityName, id, map[string]any{
			"_meta": map[string]any{"state": state},
		})
		e.Meta.State = state
		_, err := es.Save(txCtx, e)
		require.NoError(t, err)
	}
	check := func(step string, total int64, byState map[string]int64) {
		n, err := es.Count(txCtx, mref, nil)
		require.NoError(t, err, step)
		require.Equal(t, total, n, step)
		got, err := es.CountByState(txCtx, mref, nil, nil)
		require.NoError(t, err, step)
		require.Equal(t, byState, got, step)
	}
	check("baseline", 4, map[string]int64{"open": 2, "closed": 2})
	n0 := newID()
	save(n0, "open")
	check("create", 5, map[string]int64{"open": 3, "closed": 2})
	save(ids[1], "open")
	check("update with state change", 5, map[string]int64{"open": 4, "closed": 1})
	require.NoError(t, es.Delete(txCtx, ids[2]))
	check("delete committed", 4, map[string]int64{"open": 3, "closed": 1})
	n1 := newID()
	save(n1, "closed")
	require.NoError(t, es.Delete(txCtx, n1))
	check("create then delete", 4, map[string]int64{"open": 3, "closed": 1})
	require.NoError(t, es.Delete(txCtx, ids[3]))
	save(ids[3], "open")
	check("delete then save", 4, map[string]int64{"open": 4})
	require.NoError(t, es.DeleteAll(txCtx, mref))
	check("after DeleteAll", 0, map[string]int64{})
}

func testEntitySaveAllOrdering(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	mref := spi.ModelRef{EntityName: "m-sa", ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctx, mref)
	ents := []*spi.Entity{
		newEntity(t, "m-sa", newID(), map[string]any{"i": 0}),
		newEntity(t, "m-sa", newID(), map[string]any{"i": 1}),
		newEntity(t, "m-sa", newID(), map[string]any{"i": 2}),
	}
	var versions []int64
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		v, err := es.SaveAll(txCtx, iterSeq(ents))
		require.NoError(t, err)
		versions = v
	})
	require.Len(t, versions, 3)

	es, _ := h.Factory.EntityStore(ctx)
	n, _ := es.Count(ctx, mref, nil)
	require.Equal(t, int64(3), n)
}

func testEntitySaveAllAtomicity(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	mref := spi.ModelRef{EntityName: "m-saa", ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctx, mref)
	tm, _ := h.Factory.TransactionManager(ctx)
	txID, txCtx, err := tm.Begin(ctx)
	require.NoError(t, err)
	es, _ := h.Factory.EntityStore(txCtx)
	_, err = es.SaveAll(txCtx, iterSeq([]*spi.Entity{
		newEntity(t, "m-saa", newID(), map[string]any{}),
		newEntity(t, "m-saa", newID(), map[string]any{}),
	}))
	require.NoError(t, err)
	// Use txCtx (not ctx) so backends that embed tx-state in context (e.g.
	// Cassandra) can locate the transaction on Rollback.
	require.NoError(t, tm.Rollback(txCtx, txID))

	esOut, _ := h.Factory.EntityStore(ctx)
	n, _ := esOut.Count(ctx, mref, nil)
	require.Equal(t, int64(0), n, "no SaveAll entities visible after rollback")
}

func testEntityJSONFidelity(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-json", ModelVersion: "1"})
	id := newID()
	payload := map[string]any{
		"nested": map[string]any{
			"arr":     []any{1.0, 2.0, nil, "three", map[string]any{"k": "v"}},
			"unicode": "λ κόσμε 🌍",
			"null":    nil,
			"deep":    map[string]any{"d1": map[string]any{"d2": map[string]any{"d3": "bottom"}}},
		},
	}
	// Note: json.Unmarshal decodes JSON numbers as float64. The payload
	// above intentionally uses values that round-trip safely through
	// float64. Larger integers or precision-sensitive values would need
	// json.Number decoding for a reliable equality check.
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-json", id, payload))
		require.NoError(t, err)
	})
	es, _ := h.Factory.EntityStore(ctx)
	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	var roundTripped map[string]any
	require.NoError(t, json.Unmarshal(got.Data, &roundTripped))
	require.Equal(t, payload, roundTripped, "deep JSON payload must round-trip")
}

func testEntityGetAsAtHistorical(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-asat", ModelVersion: "1"})
	id := newID()
	// Write v=1, advance, capture tBetween12, advance, write v=2, advance.
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-asat", id, map[string]any{"v": 1}))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	tBetween12 := h.Now().UTC()
	h.AdvanceClock(1 * time.Millisecond)

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-asat", id, map[string]any{"v": 2}))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)

	es, _ := h.Factory.EntityStore(ctx)
	got, err := es.GetAsAt(ctx, id, tBetween12)
	require.NoError(t, err)
	require.Contains(t, string(got.Data), `"v":1`, "GetAsAt(tBetween12) must return v=1")
}

func testEntityGetAsAtMeta(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-meta", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-meta", id, map[string]any{}))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	asAt := h.Now().UTC()
	h.AdvanceClock(1 * time.Millisecond)

	es, _ := h.Factory.EntityStore(ctx)
	got, err := es.GetAsAt(ctx, id, asAt)
	require.NoError(t, err)
	// State intentionally not asserted (see testEntityCreateAndGet).
	require.False(t, got.Meta.CreationDate.IsZero(), "GetAsAt must populate CreationDate")
	require.False(t, got.Meta.LastModifiedDate.IsZero(), "GetAsAt must populate LastModifiedDate")
	require.NotEmpty(t, got.Meta.TransactionID, "GetAsAt must populate TransactionID")
	require.Equal(t, id, got.Meta.ID)
}

func testEntityGetAsAtBefore(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	past := h.Now().UTC().Add(-1 * time.Hour)
	es, _ := h.Factory.EntityStore(ctx)
	_, err := es.GetAsAt(ctx, newID(), past) // valid UUID, never written
	require.ErrorIs(t, err, spi.ErrNotFound)
}

// pitFixture is the shared setup for the point-in-time committed-only family
// (GetAsAt, GetPage(asAt), Iterate(PointInTime), Search(PointInTime)).
// See newPITCommittedOnlyFixture.
type pitFixture struct {
	// ModelRef scopes every collection-shaped read in the family.
	ModelRef spi.ModelRef
	// CommittedID exists in committed state carrying pitCommittedValue, and
	// has been UPDATED to pitDirtyValue inside the open transaction.
	CommittedID string
	// DirtyID was CREATED inside the open transaction and has never been
	// committed. No point-in-time read may surface it.
	DirtyID string
	// AsAt is the point-in-time bound every read in the family uses.
	AsAt time.Time
	// Store and Ctx are the transaction-scoped EntityStore and context. The
	// point-in-time read is issued through THESE, which is the whole point:
	// the read must ignore the transaction it is issued from.
	Store spi.EntityStore
	Ctx   spiCtx
}

const (
	pitCommittedValue = "committed"
	pitDirtyValue     = "dirty"
)

// newPITCommittedOnlyFixture builds the shared scenario for the point-in-time
// committed-only contract: a point-in-time read ignores any ambient
// transaction and answers from committed state as of the requested instant.
//
// It commits one entity, opens a transaction, and inside that transaction both
// CREATES a second entity and UPDATES the committed one. Both writes are
// covered because they fail differently: a backend that consults the
// transaction's overlay surfaces the create as an extra row, and the update as
// a correct row carrying the wrong payload — a result set of the right SHAPE
// that is silently wrong, which a create-only scenario never catches.
//
// AsAt is deliberately an hour in the FUTURE (on the harness clock, so it is
// the same clock domain the backend stamps versions from). Every uncommitted
// write therefore falls strictly INSIDE the requested window: the window
// itself can never be the reason a write is invisible, so the only thing the
// assertion can be passing on is committed-only routing. A cutoff placed
// before the transaction would pass on a backend that reads its own
// uncommitted writes, which is exactly the defect this pins.
//
// The transaction is left open — beginGuarded's cleanup rolls it back — so the
// caller reads through a genuinely in-flight transaction.
func newPITCommittedOnlyFixture(t *testing.T, h Harness, ctx spiCtx, modelName string) pitFixture {
	t.Helper()
	mref := spi.ModelRef{EntityName: modelName, ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctx, mref)

	committedID := newID()
	withTx(t, h, ctx, func(txCtx spiCtx) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, modelName, committedID, map[string]any{"v": pitCommittedValue}))
		require.NoError(t, err)
	})

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	_, txCtx := beginGuarded(t, tm, ctx)

	esTx, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)

	dirtyID := newID()
	_, err = esTx.Save(txCtx, newEntity(t, modelName, dirtyID, map[string]any{"v": pitDirtyValue}))
	require.NoError(t, err)
	_, err = esTx.Save(txCtx, newEntity(t, modelName, committedID, map[string]any{"v": pitDirtyValue}))
	require.NoError(t, err)

	return pitFixture{
		ModelRef:    mref,
		CommittedID: committedID,
		DirtyID:     dirtyID,
		AsAt:        h.Now().UTC().Add(1 * time.Hour),
		Store:       esTx,
		Ctx:         txCtx,
	}
}

// requireCommittedOnly asserts a collection-shaped point-in-time result holds
// exactly the committed entity at its committed payload — neither the
// transaction's uncommitted create nor its uncommitted update showing through.
func (f pitFixture) requireCommittedOnly(t *testing.T, method string, got []*spi.Entity) {
	t.Helper()
	ids := make([]string, 0, len(got))
	for _, e := range got {
		ids = append(ids, e.Meta.ID)
	}
	require.Equal(t, []string{f.CommittedID}, ids,
		"%s issued inside a transaction must not see the transaction's own uncommitted writes (got %v)", method, ids)
	require.Contains(t, string(got[0].Data), `"v":"`+pitCommittedValue+`"`,
		"%s issued inside a transaction must return the COMMITTED payload, not the transaction's uncommitted update", method)
}

// testEntityGetAsAtCommittedOnlyInTx: GetAsAt issued inside a transaction
// answers from committed state — the committed version of an entity the
// transaction has updated, and ErrNotFound for one the transaction created.
func testEntityGetAsAtCommittedOnlyInTx(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	f := newPITCommittedOnlyFixture(t, h, ctx, "m-pit-getasat")

	got, err := f.Store.GetAsAt(f.Ctx, f.CommittedID, f.AsAt)
	require.NoError(t, err)
	require.Contains(t, string(got.Data), `"v":"`+pitCommittedValue+`"`,
		"GetAsAt issued inside a transaction must return the COMMITTED payload, not the transaction's uncommitted update")

	_, err = f.Store.GetAsAt(f.Ctx, f.DirtyID, f.AsAt)
	require.ErrorIs(t, err, spi.ErrNotFound,
		"GetAsAt must not surface an entity the ambient transaction created but has not committed")
}

// testEntityGetPageAsAtCommittedOnlyInTx holds GetPage's asAt path to the same
// family contract its own doc comment already states ("asAt != nil ignores any
// ambient transaction and reads committed-only state as of that instant").
//
// GetPage/AsAtSnapshot already covers the uncommitted CREATE half against a
// cutoff placed after the buffered write. This adds the half that scenario
// cannot reach: an uncommitted UPDATE of an entity that legitimately belongs on
// the page, where the row count stays correct and only the payload is wrong.
func testEntityGetPageAsAtCommittedOnlyInTx(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	f := newPITCommittedOnlyFixture(t, h, ctx, "m-pit-getpage")

	got, err := f.Store.GetPage(f.Ctx, f.ModelRef, 10, 0, &f.AsAt)
	require.NoError(t, err)
	f.requireCommittedOnly(t, "GetPage(asAt)", got)
}

// testEntityVersionMetadataOrdering seeds 3 saves + 1 delete and asserts
// GetVersionMetadata returns all 4 rows newest-first (tie-break Version
// DESC), with Deleted true only on the tombstone and Version populated on
// every row, including the tombstone.
func testEntityVersionMetadataOrdering(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-hist", ModelVersion: "1"})
	id := newID()
	for i := 0; i < 3; i++ {
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, _ := h.Factory.EntityStore(txCtx)
			_, err := es.Save(txCtx, newEntity(t, "m-hist", id, map[string]any{"v": i}))
			require.NoError(t, err)
		})
		h.AdvanceClock(1 * time.Millisecond)
	}
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		require.NoError(t, es.Delete(txCtx, id))
	})
	es, _ := h.Factory.EntityStore(ctx)
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, metas, 4, "3 saves + 1 delete tombstone")

	for i := 1; i < len(metas); i++ {
		require.False(t, metas[i].Timestamp.After(metas[i-1].Timestamp),
			"metas must be newest-first by Timestamp (meta %d after meta %d)", i, i-1)
		if metas[i].Timestamp.Equal(metas[i-1].Timestamp) {
			require.Greater(t, metas[i-1].Version, metas[i].Version,
				"equal-timestamp metas must tie-break Version DESC")
		}
	}

	require.True(t, metas[0].Deleted, "the newest meta (index 0) must be the DELETE tombstone")
	for i := 1; i < len(metas); i++ {
		require.False(t, metas[i].Deleted, "no version before the tombstone may be marked Deleted")
	}

	for i, m := range metas {
		require.NotZero(t, m.Version, "meta %d must have Version populated", i)
	}
}

// testEntityVersionMetadataRecreateAfterDelete pins that a version number is
// never reused: a save after a committed delete takes the next number after
// the tombstone's, so (entity id, version) names exactly one history row.
func testEntityVersionMetadataRecreateAfterDelete(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-recreate", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-recreate", id, map[string]any{"v": 1}))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		require.NoError(t, es.Delete(txCtx, id))
	})
	h.AdvanceClock(1 * time.Millisecond)
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-recreate", id, map[string]any{"v": 2}))
		require.NoError(t, err)
	})

	es, _ := h.Factory.EntityStore(ctx)
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, metas, 3, "create + tombstone + recreate")
	for i := 1; i < len(metas); i++ {
		require.Greater(t, metas[i-1].Version, metas[i].Version,
			"versions must strictly decrease newest first; got %d then %d", metas[i-1].Version, metas[i].Version)
	}
	require.True(t, metas[1].Deleted, "the middle row must be the tombstone")
}

// testEntityGetVersionMetadataEmptyWindowIsNotAnError pins the intended
// contract (see GetVersionMetadata's doc comment): ErrNotFound is returned
// ONLY when entityID has no version history at all. An entity that EXISTS
// but whose versions all fall outside the requested From/Until window must
// come back as an empty slice with a nil error — never ErrNotFound. Two
// real backends diverged here: one returned ErrNotFound for an existing
// entity whose window excluded all its versions; the other correctly
// returned (empty slice, nil). A buggy backend conflating "no rows in the
// window" with "no such entity" fails the first assertion below.
func testEntityGetVersionMetadataEmptyWindowIsNotAnError(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-vmw", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-vmw", id, map[string]any{}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	// A window entirely in the future excludes every version this entity
	// actually has. The entity still EXISTS, so this must come back
	// empty+nil, never ErrNotFound. Derived from h.Now() rather than a
	// wall-clock literal so it stays correct under any backend's clock.
	future := h.Now().UTC().Add(365 * 24 * time.Hour)
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{From: &future})
	require.NoError(t, err, "an existing entity queried with an empty window must not return an error")
	require.Empty(t, metas, "a window excluding all of an existing entity's versions must yield an empty slice")

	// A genuinely missing entity (no version history at all) must still
	// return ErrNotFound — the window-vs-missing-entity distinction is the
	// whole point of this contract.
	_, err = es.GetVersionMetadata(ctx, newID(), spi.VersionMetadataOptions{})
	require.ErrorIs(t, err, spi.ErrNotFound, "an entity with no version history at all must return ErrNotFound")
}

// testEntityGetVersionMetadataLimitCaps pins opts.Limit as a genuine cap on
// the returned row count, not a hint a backend may ignore. It seeds 6
// versions, reads the full unbounded history, then reads again with
// Limit=3 and asserts the capped read returns EXACTLY the first 3 rows of
// the unbounded read (same newest-first prefix) — a backend that ignores
// Limit and returns all 6 fails the length assertion; a backend that caps
// but reorders or drops the wrong rows fails the prefix-equality assertion.
func testEntityGetVersionMetadataLimitCaps(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-vlim", ModelVersion: "1"})
	id := newID()
	const n = 6
	for i := 0; i < n; i++ {
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			_, err = es.Save(txCtx, newEntity(t, "m-vlim", id, map[string]any{"v": i}))
			require.NoError(t, err)
		})
		h.AdvanceClock(1 * time.Millisecond)
	}

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	full, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, full, n, "sanity: unbounded read must return every seeded version")

	const limit = 3
	capped, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{Limit: limit})
	require.NoError(t, err)
	require.Len(t, capped, limit, "Limit must cap the returned row count; a backend that ignores Limit returns all %d rows instead of %d", n, limit)
	for i := range capped {
		require.Equal(t, full[i].Version, capped[i].Version,
			"the capped read must be the same newest-first prefix as the unbounded read (row %d)", i)
	}
}

// testEntityGetVersionMetadataUntilBound pins opts.Until as an inclusive
// upper bound on the returned window, mirroring GetAsAt's asAt semantics: a
// version written strictly after Until must never be returned, even though
// it is newer and would otherwise sort first. A backend that ignores Until
// returns every version instead of only the pre-cutoff one.
func testEntityGetVersionMetadataUntilBound(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-vuntil", ModelVersion: "1"})
	id := newID()

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-vuntil", id, map[string]any{"v": 1}))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	until := h.Now().UTC()
	h.AdvanceClock(1 * time.Millisecond)

	// Two more versions written AFTER until — must be excluded.
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-vuntil", id, map[string]any{"v": 2}))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-vuntil", id, map[string]any{"v": 3}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{Until: &until})
	require.NoError(t, err)
	require.Len(t, metas, 1, "Until must exclude every version written after the cutoff, even though they are newer")
	require.False(t, metas[0].Timestamp.After(until), "the one returned version must not be timestamped after Until")
}

// testEntityGetPageOrderAndBounds seeds 5 entities and checks that
// GetPage(0,4) ≡ GetPage(0,2) ++ GetPage(2,2) under h.IDOrder, that the page
// itself is h.IDOrder-ascending, and that limit<1 / offset<0 are contract
// violations.
func testEntityGetPageOrderAndBounds(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-page", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-page", ModelVersion: "1"}
	const n = 5
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for i := 0; i < n; i++ {
			_, err := es.Save(txCtx, newEntity(t, "m-page", newID(), map[string]any{"i": i}))
			require.NoError(t, err)
		}
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	full, err := es.GetPage(ctx, mref, 4, 0, nil)
	require.NoError(t, err)
	require.Len(t, full, 4, "GetPage(limit=4,offset=0) must return 4 of the 5 seeded entities")
	for i := 1; i < len(full); i++ {
		require.LessOrEqual(t, h.IDOrder(full[i-1].Meta.ID, full[i].Meta.ID), 0,
			"GetPage must yield entities in h.IDOrder ascending order")
	}

	first, err := es.GetPage(ctx, mref, 2, 0, nil)
	require.NoError(t, err)
	require.Len(t, first, 2)

	second, err := es.GetPage(ctx, mref, 2, 2, nil)
	require.NoError(t, err)
	require.Len(t, second, 2)

	require.Equal(t, []string{full[0].Meta.ID, full[1].Meta.ID},
		[]string{first[0].Meta.ID, first[1].Meta.ID},
		"page 0-2 must match the first 2 entities of page 0-4")
	require.Equal(t, []string{full[2].Meta.ID, full[3].Meta.ID},
		[]string{second[0].Meta.ID, second[1].Meta.ID},
		"page 2-2 must match the last 2 entities of page 0-4")

	_, err = es.GetPage(ctx, mref, 0, 0, nil)
	require.Error(t, err, "limit 0 must be a contract violation")

	_, err = es.GetPage(ctx, mref, 1, -1, nil)
	require.Error(t, err, "negative offset must be a contract violation")
}

// testEntityGetPageAsAtSnapshot verifies GetPage's asAt parameter reads
// committed-only state as of the given instant, excluding writes after it —
// mirroring GetAsAt's contract — AND that asAt ignores any ambient
// transaction's own overlay, reading committed-only state even when called
// through a transaction's own context.
func testEntityGetPageAsAtSnapshot(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-page-asat", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-page-asat", ModelVersion: "1"}
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for i := 0; i < 3; i++ {
			_, err := es.Save(txCtx, newEntity(t, "m-page-asat", newID(), map[string]any{"i": i}))
			require.NoError(t, err)
		}
	})
	h.AdvanceClock(1 * time.Millisecond)
	asAt := h.Now().UTC()
	h.AdvanceClock(1 * time.Millisecond)

	// Fourth entity written AFTER asAt — must not be returned.
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-page-asat", newID(), map[string]any{"i": 99}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	got, err := es.GetPage(ctx, mref, 10, 0, &asAt)
	require.NoError(t, err)
	require.Len(t, got, 3, "GetPage with asAt must exclude writes after the cutoff")

	// asAt must also ignore the ambient transaction's own uncommitted
	// overlay, not just future committed writes. Capture a committed-only
	// baseline right before opening a transaction, buffer a new save inside
	// that transaction (uncommitted), capture a cutoff AFTER the buffered
	// write, and confirm GetPage(asAt) — called through the transaction's
	// own context — still returns exactly the pre-transaction baseline: if
	// the overlay were consulted instead, the buffered entity's write-time
	// would fall inside the cutoff and it would wrongly appear.
	h.AdvanceClock(1 * time.Millisecond)
	beforeTxAsAt := h.Now().UTC()
	baseline, err := es.GetPage(ctx, mref, 10, 0, &beforeTxAsAt)
	require.NoError(t, err)

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, ctx)
	esTx, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	bufferedID := newID()
	_, err = esTx.Save(txCtx, newEntity(t, "m-page-asat", bufferedID, map[string]any{"i": 100}))
	require.NoError(t, err)
	h.AdvanceClock(1 * time.Millisecond)
	laterAsAt := h.Now().UTC()

	gotInTx, err := esTx.GetPage(txCtx, mref, 10, 0, &laterAsAt)
	require.NoError(t, err)
	require.Len(t, gotInTx, len(baseline),
		"GetPage with asAt must ignore the ambient transaction's own uncommitted write — count must match the committed-only baseline captured just before the transaction opened")
	for _, e := range gotInTx {
		require.NotEqual(t, bufferedID, e.Meta.ID,
			"the buffered, uncommitted entity must never appear on an asAt page")
	}
	require.NoError(t, tm.Rollback(txCtx, txID))
}

// entityIDs extracts Meta.ID from a GetPage result in order.
func entityIDs(es []*spi.Entity) []string {
	ids := make([]string, len(es))
	for i, e := range es {
		ids[i] = e.Meta.ID
	}
	return ids
}

// testEntityGetPageInTxWithStagedDeletes reproduces a Critical bug: a
// backend that prefetches a BOUNDED committed prefix (`LIMIT offset+limit`)
// and then merges the ambient transaction's overlay silently under-fills or
// empties the page, because the merge skips committed rows whose IDs are
// staged for deletion without ever extending the prefetch to compensate —
// the scan runs off the end of the artificially bounded prefix. Reproduced
// on one backend: 10 committed entities, deletes staged on the first 5
// inside the ambient tx, GetPage(limit=5, offset=0) returned 0 rows instead
// of the correct next 5.
//
// Three independent entity groups exercise three shapes of the defect, all
// read through ONE shared ambient transaction:
//
//	(a) deletes exactly fill the head of the requested page — the reported
//	    repro: a naive `LIMIT offset+limit` prefetch returns nothing left
//	    to merge.
//	(b) deletes span across the naive prefetch boundary: the deleted block
//	    starts inside the window a naive `LIMIT offset+limit` would fetch
//	    and extends past it, so the naive fetch under-fills even though
//	    most of the deleted rows lie outside the requested page.
//	(c) the same spanning shape as (b), with offset > 0.
//
// A fourth check, layered on group (a), confirms a staged ADD inside the
// same tx still appears in the merged page at its correct h.IDOrder
// position alongside the delete-thinned committed survivors — complementing
// (not duplicating) the existing add-only overlay coverage
// (testIterableOverlaySnapshotAtOpen), which asserts add-visibility but not
// page position.
func testEntityGetPageInTxWithStagedDeletes(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-page-txdel-a", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-page-txdel-b", ModelVersion: "1"})
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-page-txdel-c", ModelVersion: "1"})

	// idOrderSort sorts ids in place by h.IDOrder — used only where the
	// expected order cannot be read directly off an already-ordered
	// GetPage result (i.e. once a freshly-generated ID is mixed in).
	idOrderSort := func(ids []string) {
		sort.Slice(ids, func(i, j int) bool { return h.IDOrder(ids[i], ids[j]) < 0 })
	}

	// seedOrdered commits n freshly-created entities under mref and returns
	// their IDs in canonical h.IDOrder-ascending order (read back via a
	// committed-only GetPage, per GetPage's documented canonical-order
	// contract).
	seedOrdered := func(mref spi.ModelRef, n int) []string {
		t.Helper()
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			for i := 0; i < n; i++ {
				_, err := es.Save(txCtx, newEntity(t, mref.EntityName, newID(), map[string]any{"i": i}))
				require.NoError(t, err)
			}
		})
		es, err := h.Factory.EntityStore(ctx)
		require.NoError(t, err)
		page, err := es.GetPage(ctx, mref, n, 0, nil)
		require.NoError(t, err)
		require.Len(t, page, n)
		return entityIDs(page)
	}

	mrefA := spi.ModelRef{EntityName: "m-page-txdel-a", ModelVersion: "1"}
	mrefB := spi.ModelRef{EntityName: "m-page-txdel-b", ModelVersion: "1"}
	mrefC := spi.ModelRef{EntityName: "m-page-txdel-c", ModelVersion: "1"}

	orderA := seedOrdered(mrefA, 10)
	orderB := seedOrdered(mrefB, 10)
	orderC := seedOrdered(mrefC, 10)

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, ctx)
	esTx, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)

	// (a) deletes exactly fill the head of the requested page.
	for _, id := range orderA[:5] {
		require.NoError(t, esTx.Delete(txCtx, id))
	}
	gotA, err := esTx.GetPage(txCtx, mrefA, 5, 0, nil)
	require.NoError(t, err)
	require.Equal(t, orderA[5:10], entityIDs(gotA),
		"GetPage must return the full next page in canonical order when the entire requested page's committed prefix is staged-deleted")

	// Layer a staged ADD onto the same overlay and confirm it appears at
	// its correct h.IDOrder position once merged with the delete-thinned
	// committed survivors.
	bufferedID := newID()
	_, err = esTx.Save(txCtx, newEntity(t, mrefA.EntityName, bufferedID, map[string]any{"buffered": true}))
	require.NoError(t, err)
	survivorsPlusAdd := append(append([]string{}, orderA[5:10]...), bufferedID)
	idOrderSort(survivorsPlusAdd)
	gotAWithAdd, err := esTx.GetPage(txCtx, mrefA, 6, 0, nil)
	require.NoError(t, err)
	require.Equal(t, survivorsPlusAdd, entityIDs(gotAWithAdd),
		"a staged ADD inside the same tx must appear in the merged page at its correct h.IDOrder position, alongside the delete-thinned committed survivors")

	// (b) deletes span across the naive `LIMIT offset+limit` prefetch
	// boundary: orderB[3:8] (5 rows) are deleted, straddling the boundary a
	// naive backend would compute for GetPage(limit=4, offset=0) — a
	// `LIMIT 4` prefetch covers only orderB[0:4], of which just orderB[3]
	// falls inside; the other 4 deletes (orderB[4:8]) lie entirely outside
	// that naive window, so a backend that never looks past it silently
	// under-fills the page even though most deletes aren't even requested.
	for _, id := range orderB[3:8] {
		require.NoError(t, esTx.Delete(txCtx, id))
	}
	survivorsB := append(append([]string{}, orderB[0:3]...), orderB[8:10]...)
	gotB, err := esTx.GetPage(txCtx, mrefB, 4, 0, nil)
	require.NoError(t, err)
	require.Equal(t, survivorsB[:4], entityIDs(gotB),
		"GetPage must extend past a naive offset+limit prefetch boundary when staged deletes span it, returning the full next page")

	// (c) the same spanning shape as (b), with offset > 0 — a naive
	// `LIMIT offset+limit` = `LIMIT 4` prefetch (orderC[0:4], one deleted)
	// leaves only 2 survivors after applying offset=1, one short of the
	// requested 3; the correct 3rd row (orderC[8]) lies well past the
	// naive window.
	for _, id := range orderC[3:8] {
		require.NoError(t, esTx.Delete(txCtx, id))
	}
	survivorsC := append(append([]string{}, orderC[0:3]...), orderC[8:10]...)
	gotC, err := esTx.GetPage(txCtx, mrefC, 3, 1, nil)
	require.NoError(t, err)
	require.Equal(t, survivorsC[1:4], entityIDs(gotC),
		"GetPage must return the correct full page when offset > 0 and staged deletes span the naive prefetch boundary")

	require.NoError(t, tm.Commit(txCtx, txID))
}

// testEntityGetPageInTxRecordsReadSet pins GetPage's documented unconditional
// (non-opt-in) read-set recording when asAt == nil inside a transaction —
// unlike Search's and Iterate's opt-in TrackingRead — and, discriminatingly,
// that the recording is scoped to the PAGE, not the whole model. This is
// the deliberate narrowing of first-committer-wins from model-wide to
// page-wide the GetPage doc comment calls out.
//
// Observed black-box (never via internal state), the same technique the
// TrackingRead read-set cases use (trackingread.go): read a page in tx A,
// have a second, independent tx B modify an entity and commit, then check
// whether tx A's own commit is aborted by first-committer-wins.
//
//   - EntityOnPage: B modifies an entity A's page actually returned — A's
//     commit must be rejected (ErrConflict). A backend that implements
//     GetPage as a plain snapshot read with no read-set effect fails this
//     half by committing successfully instead.
//   - EntityOffPage: B modifies an entity that exists in the model but was
//     NOT on A's returned page — A's commit must succeed. A backend that
//     over-broadly records the whole model (not just the page) fails this
//     half by aborting A's commit.
func testEntityGetPageInTxRecordsReadSet(t *testing.T, h Harness) {
	t.Run("EntityOnPage/ConflictAborts", func(t *testing.T) {
		testEntityGetPageReadSetOutcome(t, h, true, false)
	})
	t.Run("EntityOffPage/ConflictSucceeds", func(t *testing.T) {
		testEntityGetPageReadSetOutcome(t, h, false, true)
	})
}

func testEntityGetPageReadSetOutcome(t *testing.T, h Harness, conflictOnPage, wantCommitSucceeds bool) {
	t.Helper()
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-page-readset", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-page-readset", ModelVersion: "1"}

	// Seed 4 entities and read back committed canonical order so we know
	// exactly which id lands on a 2-entity first page vs off it.
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for i := 0; i < 4; i++ {
			_, err := es.Save(txCtx, newEntity(t, mref.EntityName, newID(), map[string]any{"i": i}))
			require.NoError(t, err)
		}
	})
	es0, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	full, err := es0.GetPage(ctx, mref, 4, 0, nil)
	require.NoError(t, err)
	require.Len(t, full, 4)

	onPageID := full[0].Meta.ID
	offPageID := full[3].Meta.ID

	targetID := offPageID
	if conflictOnPage {
		targetID = onPageID
	}

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, ctx)
	esA, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)

	page, err := esA.GetPage(txCtx, mref, 2, 0, nil) // asAt == nil: unconditional read-set recording
	require.NoError(t, err)
	require.Len(t, page, 2)
	require.Equal(t, onPageID, page[0].Meta.ID, "sanity: the 2-entity first page must contain onPageID")

	err = commitAfterConflictingWrite(t, h, ctx, mref, targetID, trackingTx{tm: tm, id: txID, ctx: txCtx})
	if wantCommitSucceeds {
		require.NoError(t, err,
			"a concurrent write to an entity NOT on the returned page must not abort the GetPage transaction — read-set recording is page-scoped, not model-wide")
		return
	}
	require.Error(t, err, "a concurrent write to an entity ON the returned page must abort the GetPage transaction under first-committer-wins")
	require.ErrorIs(t, err, spi.ErrConflict)
}

// testEntityPITDeleteRecreateSameTxResolvesToRecreate pins the point-in-time
// reads of an entity that one transaction saves, deletes and saves again
// under the SAME model, committing once. The transaction records one version
// of the entity, its last write (see EntityStore), so a point-in-time read
// after the commit must return the recreate, never the tombstone of the
// intermediate delete or the first save.
//
// This is deliberately NOT the model-immutability shape covered by
// testEntityModelImmutableAfterSameTxCreateDelete: that family recreates
// under a DIFFERENT model and asserts rejection. Recreating under the SAME
// model is a legitimate write.
//
// Both instant-resolving read paths are exercised because they are separate
// queries on at least one backend and must agree: GetAsAt (single-entity)
// and GetPage(asAt) (the model-scoped list/page read).
func testEntityPITDeleteRecreateSameTxResolvesToRecreate(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	const modelName = "m-pit-recreate"
	mref := spi.ModelRef{EntityName: modelName, ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctx, mref)
	id := newID()

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, modelName, id, map[string]any{"gen": 1}))
		require.NoError(t, err)
		require.NoError(t, es.Delete(txCtx, id))
		_, err = es.Save(txCtx, newEntity(t, modelName, id, map[string]any{"gen": 2}))
		require.NoError(t, err)
	})

	// asAt sits strictly after the transaction's commit instant, on the same
	// clock domain the backend stamps versions from — see pit_time.go's
	// parity-layer rationale for why this must be the harness clock rather
	// than time.Now().
	h.AdvanceClock(1 * time.Millisecond)
	asAt := h.Now().UTC()

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	gotAsAt, err := es.GetAsAt(ctx, id, asAt)
	require.NoError(t, err,
		"GetAsAt after a same-tx delete+recreate must resolve to the recreated entity, not ErrNotFound for a tombstone")
	require.Contains(t, string(gotAsAt.Data), `"gen":2`,
		"GetAsAt must resolve to the recreate (gen=2) — the later write in the transaction — not the tombstone or the original create (gen=1)")

	page, err := es.GetPage(ctx, mref, 10, 0, &asAt)
	require.NoError(t, err)
	require.Len(t, page, 1,
		"GetPage(asAt) after a same-tx delete+recreate must list exactly the recreated entity, not zero (tombstone) or two")
	require.Equal(t, id, page[0].Meta.ID)
	require.Contains(t, string(page[0].Data), `"gen":2`,
		"GetPage(asAt) must resolve to the recreate (gen=2), not the tombstone")
}

// testEntityGetVersionByTransactionDeletedNeverMatches verifies that a
// DELETED tombstone never matches GetVersionByTransaction, even queried by
// its own deleting transaction's ID: this method surfaces entity content,
// and a tombstone has none.
func testEntityGetVersionByTransactionDeletedNeverMatches(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-gvbt-del", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-gvbt-del", id, map[string]any{}))
		require.NoError(t, err)
	})

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		require.NoError(t, es.Delete(txCtx, id))
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	// Recover the deleting transaction's ID from the tombstone's metadata —
	// Get(id) would just return ErrNotFound, since the entity is gone.
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.NotEmpty(t, metas)
	deleteTxID := metas[0].TransactionID
	require.NotEmpty(t, deleteTxID, "tombstone's TransactionID must be populated to drive this test")

	_, err = es.GetVersionByTransaction(ctx, id, deleteTxID)
	require.ErrorIs(t, err, spi.ErrNotFound,
		"GetVersionByTransaction must never match a DELETED tombstone, even by its own deleting txID")
}

// testEntityGetVersionByTransactionEmptyTxID verifies that an empty txID
// never matches, in either of the two ways it could accidentally succeed:
// as a wildcard against an entity with a real, non-empty TransactionID, or
// by matching a stored-empty TransactionID. The latter requires an entity
// actually written with no ambient transaction — a plain Save on a bare
// (non-tx) ctx is a legal SPI operation, and it stamps an empty
// TransactionID (see EntityVersionMeta.TransactionID's doc comment). Both
// scenarios must return ErrNotFound.
func testEntityGetVersionByTransactionEmptyTxID(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-gvbt-empty", ModelVersion: "1"})
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	// Scenario 1 (wildcard non-match): the entity has a real, non-empty
	// TransactionID; an empty query txID must not match it.
	idReal := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		esTx, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = esTx.Save(txCtx, newEntity(t, "m-gvbt-empty", idReal, map[string]any{}))
		require.NoError(t, err)
	})
	_, err = es.GetVersionByTransaction(ctx, idReal, "")
	require.ErrorIs(t, err, spi.ErrNotFound,
		"empty txID must not match an entity with a real, non-empty TransactionID")

	// Scenario 2 (stored-empty non-match): a plain Save with no ambient
	// transaction leaves a stored-empty TransactionID; an empty query txID
	// must not match that either.
	idBare := newID()
	_, err = es.Save(ctx, newEntity(t, "m-gvbt-empty", idBare, map[string]any{}))
	require.NoError(t, err)
	gotBare, err := es.Get(ctx, idBare)
	require.NoError(t, err)
	require.Empty(t, gotBare.Meta.TransactionID,
		"a non-transactional Save must leave TransactionID empty — the scenario this subtest pins")

	_, err = es.GetVersionByTransaction(ctx, idBare, "")
	require.ErrorIs(t, err, spi.ErrNotFound,
		"empty txID must never match a stored-empty TransactionID; it must always return ErrNotFound")
}

// testEntityGetVersionByTransactionUnrelatedTxID verifies the third
// non-match case alongside EmptyTxID (an empty txID) and
// DeletedNeverMatches (a DELETED tombstone): a well-formed, real,
// non-empty txID that simply never wrote to this entity must also return
// ErrNotFound.
func testEntityGetVersionByTransactionUnrelatedTxID(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-gvbt-unrel", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-gvbt-unrel", id, map[string]any{}))
		require.NoError(t, err)
	})

	// Obtain a real, well-formed txID by writing an UNRELATED entity in its
	// own transaction — that txID never touched id.
	otherID := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-gvbt-unrel", otherID, map[string]any{}))
		require.NoError(t, err)
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	otherEntity, err := es.Get(ctx, otherID)
	require.NoError(t, err)
	unrelatedTxID := otherEntity.Meta.TransactionID
	require.NotEmpty(t, unrelatedTxID)

	_, err = es.GetVersionByTransaction(ctx, id, unrelatedTxID)
	require.ErrorIs(t, err, spi.ErrNotFound,
		"a well-formed, non-empty txID that never wrote to this entity must return ErrNotFound")
}

func testEntityCompareAndSaveSuccess(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cas", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-cas", id, map[string]any{"v": 1}))
		require.NoError(t, err)
	})

	es, _ := h.Factory.EntityStore(ctx)
	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	firstTxID := got.Meta.TransactionID
	require.NotEmpty(t, firstTxID,
		"a transactional write must stamp EntityMeta.TransactionID; an empty expectedTxID is a contract violation, not a comparable value")

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.CompareAndSave(txCtx, newEntity(t, "m-cas", id, map[string]any{"v": 2}), firstTxID)
		require.NoError(t, err)
	})

	got, err = es.Get(ctx, id)
	require.NoError(t, err)
	require.Contains(t, string(got.Data), `"v":2`)
}

func testEntityCompareAndSaveConflict(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cas", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-cas", id, map[string]any{}))
		require.NoError(t, err)
	})

	tm, _ := h.Factory.TransactionManager(ctx)
	txID, txCtx, err := tm.Begin(ctx)
	require.NoError(t, err)
	// Use txCtx so backends that embed tx-state in context (e.g. Cassandra)
	// can locate the transaction on Rollback.
	defer func() { _ = tm.Rollback(txCtx, txID) }()
	es, _ := h.Factory.EntityStore(txCtx)
	_, err = es.CompareAndSave(txCtx, newEntity(t, "m-cas", id, map[string]any{}), "stale-tx-id")
	require.ErrorIs(t, err, spi.ErrConflict, "CompareAndSave with stale expectedTxID must return ErrConflict")
}

// testEntityCompareAndSaveExpectedIDIsLiteral pins the comparison rule for
// a NON-EMPTY expectedTxID: it is compared literally against the entity's
// current EntityMeta.TransactionID, with no existence test folded in. So a
// non-empty ID conflicts against a missing entity — CompareAndSave never
// creates — and a stale non-empty ID conflicts against an entity that
// exists. Run both outside a transaction and inside one, since the
// comparison is against the caller's own transactional view either way.
//
// The empty expectedTxID is not part of this case: it is a contract
// violation, pinned by CompareAndSave/EmptyExpectedIDRejected below.
//
// The "existing entity" is still seeded through a committed transaction, so
// it carries a real, non-empty transaction ID. A non-transactional write
// stamps none (see EntityVersionMeta.TransactionID's doc comment), so a
// non-transactionally seeded entity would carry the empty ID, and this leg
// would degenerate into the same non-empty-versus-empty comparison the
// missing-entity leg already makes.
func testEntityCompareAndSaveExpectedIDIsLiteral(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cas-lit", ModelVersion: "1"})

	// seedExistingTransactional creates an entity via its own committed
	// transaction — separate from, and completed before, any transaction
	// assertLiteralComparison itself runs under — so it carries a real
	// transaction ID, which a non-transactional write never stamps.
	seedExistingTransactional := func() string {
		id := newID()
		withTx(t, h, ctx, func(txCtx spiCtx) {
			es, _ := h.Factory.EntityStore(txCtx)
			_, err := es.Save(txCtx, newEntity(t, "m-cas-lit", id, map[string]any{"v": 3}))
			require.NoError(t, err)
		})
		return id
	}

	assertLiteralComparison := func(opCtx spiCtx, es spi.EntityStore, existingID, label string) {
		// A non-empty expectedTxID against a missing entity conflicts —
		// it does not create, even though there is nothing to compare
		// against but "no entity".
		missingID := newID()
		_, err := es.CompareAndSave(opCtx, newEntity(t, "m-cas-lit", missingID, map[string]any{"v": 1}), "nonexistent-tx-id")
		require.ErrorIs(t, err, spi.ErrConflict,
			"%s: non-empty expectedTxID against a missing entity must conflict, not create", label)
		_, err = es.Get(opCtx, missingID)
		require.ErrorIs(t, err, spi.ErrNotFound,
			"%s: a conflicting CompareAndSave must not have created the entity", label)

		// A stale non-empty expectedTxID against an entity that exists
		// conflicts: the stored transaction ID is real and different.
		_, err = es.CompareAndSave(opCtx, newEntity(t, "m-cas-lit", existingID, map[string]any{"v": 4}), "nonexistent-tx-id")
		require.ErrorIs(t, err, spi.ErrConflict,
			"%s: stale non-empty expectedTxID against an existing entity must conflict", label)
		got, err := es.Get(opCtx, existingID)
		require.NoError(t, err)
		require.JSONEq(t, `{"v":3}`, string(got.Data),
			"%s: a conflicting CompareAndSave must not have written", label)
	}

	outsideExistingID := seedExistingTransactional()
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	assertLiteralComparison(ctx, es, outsideExistingID, "outside tx")

	insideExistingID := seedExistingTransactional()
	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, ctx)
	esTx, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	assertLiteralComparison(txCtx, esTx, insideExistingID, "inside tx")
	require.NoError(t, tm.Commit(txCtx, txID))
}

// testEntityCompareAndSaveEmptyExpectedIDRejected pins the empty
// expectedTxID as a CONTRACT VIOLATION: the implementation must return an
// error rather than comparing it. The empty string is what a missing
// entity, a deleted entity and an entity written outside any transaction
// all carry, so it distinguishes nothing; treating it as "expect no
// entity" would let CompareAndSave overwrite an entity that exists.
//
// The rejection carries no sentinel — a caller bug is not a domain outcome
// — so only require.Error is asserted, never a particular error value.
//
// Covered against every state the entity can be in: missing, existing, and
// (inside a transaction, the only place the state exists) an entity with a
// delete staged in the caller's own transaction. The existing-entity leg
// re-reads afterwards, so a backend that errors AFTER writing fails here.
func testEntityCompareAndSaveEmptyExpectedIDRejected(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cas-empty", ModelVersion: "1"})

	seedExisting := func() string {
		id := newID()
		withTx(t, h, ctx, func(txCtx spiCtx) {
			es, _ := h.Factory.EntityStore(txCtx)
			_, err := es.Save(txCtx, newEntity(t, "m-cas-empty", id, map[string]any{"v": 1}))
			require.NoError(t, err)
		})
		return id
	}

	assertRejected := func(opCtx spiCtx, es spi.EntityStore, existingID, label string) {
		// Missing entity: rejected, and nothing created.
		missingID := newID()
		_, err := es.CompareAndSave(opCtx, newEntity(t, "m-cas-empty", missingID, map[string]any{"v": 2}), "")
		require.Error(t, err,
			"%s: empty expectedTxID against a missing entity must error, not create", label)
		_, err = es.Get(opCtx, missingID)
		require.ErrorIs(t, err, spi.ErrNotFound,
			"%s: a rejected CompareAndSave must not have created the entity", label)

		// Existing entity: rejected, and the entity is untouched.
		_, err = es.CompareAndSave(opCtx, newEntity(t, "m-cas-empty", existingID, map[string]any{"v": 3}), "")
		require.Error(t, err,
			"%s: empty expectedTxID against an existing entity must error", label)
		got, err := es.Get(opCtx, existingID)
		require.NoError(t, err)
		require.JSONEq(t, `{"v":1}`, string(got.Data),
			"%s: a rejected CompareAndSave must not have written", label)
	}

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	assertRejected(ctx, es, seedExisting(), "outside tx")

	insideExistingID := seedExisting()
	stagedDeleteID := seedExisting()
	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx := beginGuarded(t, tm, ctx)
	esTx, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	assertRejected(txCtx, esTx, insideExistingID, "inside tx")

	// Third state: a delete staged in this transaction. The entity's
	// current transaction ID is empty in the transaction's own view, which
	// is precisely the reading the old "expect no entity" rule would have
	// matched — it must be rejected here too, and must not resurrect the
	// entity.
	require.NoError(t, esTx.Delete(txCtx, stagedDeleteID))
	_, err = esTx.CompareAndSave(txCtx, newEntity(t, "m-cas-empty", stagedDeleteID, map[string]any{"v": 4}), "")
	require.Error(t, err,
		"inside tx: empty expectedTxID against a same-tx staged delete must error, not resurrect")
	_, err = esTx.Get(txCtx, stagedDeleteID)
	require.ErrorIs(t, err, spi.ErrNotFound,
		"inside tx: a rejected CompareAndSave must leave the staged delete standing")

	require.NoError(t, tm.Rollback(txCtx, txID))
}

func testEntityConcurrentConflict(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cc", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-cc", id, map[string]any{"v": 0}))
		require.NoError(t, err)
	})
	es0, _ := h.Factory.EntityStore(ctx)
	got, _ := es0.Get(ctx, id)
	baseTxID := got.Meta.TransactionID

	errs := make(chan error, 2)
	run := func(v int) {
		tm, e := h.Factory.TransactionManager(ctx)
		if e != nil {
			errs <- e
			return
		}
		txID, txCtx, e := tm.Begin(ctx)
		if e != nil {
			errs <- e
			return
		}
		es, _ := h.Factory.EntityStore(txCtx)
		_, e = es.CompareAndSave(txCtx, newEntity(t, "m-cc", id, map[string]any{"v": v}), baseTxID)
		if e != nil {
			// Use txCtx so backends that embed tx-state in context can
			// locate the transaction on Rollback (e.g. Cassandra).
			_ = tm.Rollback(txCtx, txID)
			errs <- e
			return
		}
		// Use txCtx so backends that embed tx-state in context can
		// locate the transaction on Commit (e.g. Cassandra).
		errs <- tm.Commit(txCtx, txID)
	}
	go run(1)
	go run(2)
	results := []error{<-errs, <-errs}

	var winners, conflicts int
	for _, e := range results {
		switch {
		case e == nil:
			winners++
		case errors.Is(e, spi.ErrConflict):
			conflicts++
		default:
			t.Fatalf("unexpected error: %v", e)
		}
	}
	require.Equal(t, 1, winners, "exactly one winner")
	require.Equal(t, 1, conflicts, "exactly one ErrConflict")
}

func testEntityConcurrentDifferent(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cd", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-cd", ModelVersion: "1"}
	const n = 8
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			id := newID()
			tm, e := h.Factory.TransactionManager(ctx)
			if e != nil {
				errs <- e
				return
			}
			txID, txCtx, e := tm.Begin(ctx)
			if e != nil {
				errs <- e
				return
			}
			es, _ := h.Factory.EntityStore(txCtx)
			_, e = es.Save(txCtx, newEntity(t, "m-cd", id, map[string]any{"i": i}))
			if e != nil {
				// Use txCtx so backends that embed tx-state in context can
				// locate the transaction on Rollback (e.g. Cassandra).
				_ = tm.Rollback(txCtx, txID)
				errs <- e
				return
			}
			// Use txCtx so backends that embed tx-state in context can
			// locate the transaction on Commit (e.g. Cassandra).
			errs <- tm.Commit(txCtx, txID)
		}(i)
	}
	for i := 0; i < n; i++ {
		require.NoError(t, <-errs)
	}
	es, _ := h.Factory.EntityStore(ctx)
	count, err := es.Count(ctx, mref, nil)
	require.NoError(t, err)
	require.Equal(t, int64(n), count)
}

func testEntityTenantIsolationGet(t *testing.T, h Harness) {
	tA := h.NewTenant()
	tB := h.NewTenant()
	ctxA, ctxB := tenantContext(tA), tenantContext(tB)
	EnsureLockedModel(t, h.Factory, ctxA, spi.ModelRef{EntityName: "m-ti", ModelVersion: "1"})
	id := newID()

	withTx(t, h, ctxA, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-ti", id, map[string]any{"t": "A"}))
		require.NoError(t, err)
	})

	esB, _ := h.Factory.EntityStore(ctxB)
	_, err := esB.Get(ctxB, id)
	require.ErrorIs(t, err, spi.ErrNotFound, "cross-tenant Get must return ErrNotFound")
}

func testEntityTenantIsolationDelete(t *testing.T, h Harness) {
	tA, tB := h.NewTenant(), h.NewTenant()
	ctxA, ctxB := tenantContext(tA), tenantContext(tB)
	EnsureLockedModel(t, h.Factory, ctxA, spi.ModelRef{EntityName: "m-tidel", ModelVersion: "1"})
	id := newID()

	withTx(t, h, ctxA, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-tidel", id, map[string]any{}))
		require.NoError(t, err)
	})

	tmB, _ := h.Factory.TransactionManager(ctxB)
	txIDB, txCtxB, err := tmB.Begin(ctxB)
	require.NoError(t, err)
	// Always roll back the test tx — even if Delete returns ErrNotFound
	// (which is the expected outcome), the tx is still open and must be
	// cleaned up. Use txCtxB so backends that embed tx-state in the
	// context (e.g. Cassandra) can locate the transaction.
	defer func() { _ = tmB.Rollback(txCtxB, txIDB) }()
	esB, _ := h.Factory.EntityStore(txCtxB)
	err = esB.Delete(txCtxB, id)
	require.ErrorIs(t, err, spi.ErrNotFound, "cross-tenant Delete must return ErrNotFound")
}

func testEntityTenantIsolationGetPage(t *testing.T, h Harness) {
	tA, tB := h.NewTenant(), h.NewTenant()
	ctxA, ctxB := tenantContext(tA), tenantContext(tB)
	EnsureLockedModel(t, h.Factory, ctxA, spi.ModelRef{EntityName: "m-tigetpage", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-tigetpage", ModelVersion: "1"}

	withTx(t, h, ctxA, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-tigetpage", newID(), map[string]any{}))
		require.NoError(t, err)
	})

	esB, _ := h.Factory.EntityStore(ctxB)
	got, err := esB.GetPage(ctxB, mref, 10, 0, nil)
	require.NoError(t, err)
	require.Len(t, got, 0, "tenant B must not see tenant A's writes")

	it, err := esB.Iterate(ctxB, mref, spi.Filter{}, spi.IterateOptions{})
	require.NoError(t, err)
	require.NotNil(t, it, "Iterate returned a nil Iterator with a nil error")
	rows, err := drainIterator(t, it)
	require.NoError(t, err)
	require.Len(t, rows, 0, "tenant B must not iterate tenant A's writes")
}

// testEntityTenantIsolationSearch: tenant B's Search over a predicate that
// matches tenant A's entity must return nothing.
//
// Search is a required EntityStore method, so every backend pushes this
// predicate down; a pushdown whose WHERE clause forgets the tenant column
// leaks A's rows to B on the read path the engine uses for every direct
// search. The positive control — the identical Search from tenant A, which
// MUST find the entity — is what makes the empty result from B evidence of
// scoping rather than evidence that the seed or the predicate silently did
// nothing.
func testEntityTenantIsolationSearch(t *testing.T, h Harness) {
	tA, tB := h.NewTenant(), h.NewTenant()
	ctxA, ctxB := tenantContext(tA), tenantContext(tB)
	EnsureLockedModel(t, h.Factory, ctxA, spi.ModelRef{EntityName: "m-tisearch", ModelVersion: "1"})
	const model = "m-tisearch"
	filter := spi.Filter{
		Op:       spi.FilterEq,
		Source:   spi.SourceData,
		Path:     "status",
		Value:    searcherMatchValue,
		Declared: []spi.DataType{spi.String},
	}
	opts := spi.SearchOptions{ModelName: model, ModelVersion: "1", Limit: 100}

	withTx(t, h, ctxA, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, model, newID(),
			map[string]any{"status": searcherMatchValue}))
		require.NoError(t, err)
	})

	esA, _ := h.Factory.EntityStore(ctxA)
	ownerGot, err := esA.Search(ctxA, filter, opts)
	require.NoError(t, err)
	require.Len(t, ownerGot, 1,
		"control: the owning tenant's Search must find the seeded entity, so tenant B's empty result below is evidence of tenant scoping")

	esB, _ := h.Factory.EntityStore(ctxB)
	got, err := esB.Search(ctxB, filter, opts)
	require.NoError(t, err)
	require.Len(t, got, 0, "cross-tenant Search must not return tenant A's entities")
}

// testEntityTenantIsolationCount: tenant B's Count and CountByState over
// tenant A's model must report zero and an empty map.
//
// The counting reads are aggregate pushdowns of their own — a COUNT(*) or a
// GROUP BY that omits the tenant column leaks A's population to B as a
// number even though no row crosses the boundary. Tenant A's own Count and
// CountByState are asserted first as the positive control.
func testEntityTenantIsolationCount(t *testing.T, h Harness) {
	tA, tB := h.NewTenant(), h.NewTenant()
	ctxA, ctxB := tenantContext(tA), tenantContext(tB)
	EnsureLockedModel(t, h.Factory, ctxA, spi.ModelRef{EntityName: "m-ticount", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-ticount", ModelVersion: "1"}

	withTx(t, h, ctxA, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		for _, state := range []string{"open", "closed"} {
			e := newEntity(t, mref.EntityName, newID(), map[string]any{})
			e.Meta.State = state
			_, err := es.Save(txCtx, e)
			require.NoError(t, err)
		}
	})

	esA, _ := h.Factory.EntityStore(ctxA)
	ownerN, err := esA.Count(ctxA, mref, nil)
	require.NoError(t, err)
	require.Equal(t, int64(2), ownerN,
		"control: the owning tenant must count its own entities, so tenant B's zero below is evidence of tenant scoping")
	ownerByState, err := esA.CountByState(ctxA, mref, nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"open": 1, "closed": 1}, ownerByState,
		"control: the owning tenant must see its own per-state counts")

	esB, _ := h.Factory.EntityStore(ctxB)
	n, err := esB.Count(ctxB, mref, nil)
	require.NoError(t, err)
	require.Equal(t, int64(0), n, "cross-tenant Count must not count tenant A's entities")
	byState, err := esB.CountByState(ctxB, mref, nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{}, byState,
		"cross-tenant CountByState must return an empty (non-nil) map, not tenant A's per-state counts")
}

// testEntityExecutorRoundTrip verifies that the ChangeUser/ChangeUserKind/
// ChangeExecutor attribution fields a caller stamps on Entity.Meta before
// Save round-trip through GetVersionMetadata as EntityVersionMeta.User/
// AttributedKind/Executor — including for a DELETED version. Unlike the
// deleted EntityVersion.Entity field on some backends, EntityVersionMeta
// carries no entity payload at all, so there is nothing to dereference:
// User/AttributedKind/Executor are populated directly on every row.
func testEntityExecutorRoundTrip(t *testing.T, h Harness) {
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-exec", ModelVersion: "1"})
	id := newID()
	createdExecutor := spi.Principal{ID: "svc-1", Kind: spi.PrincipalService}

	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = es.Save(txCtx, newAttributedEntity(t, "m-exec", id, map[string]any{"v": 1},
			"origin-user", spi.PrincipalUser, createdExecutor))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)

	wantDeleteExecutor := spi.Principal{ID: "del-user", Kind: spi.PrincipalUser}
	deleterCtx := tenantContextAs(tenant, wantDeleteExecutor.ID, wantDeleteExecutor.Kind)
	withTx(t, h, deleterCtx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		require.NoError(t, es.Delete(txCtx, id))
	})

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, metas, 2, "one CREATE version + one DELETE tombstone")

	// Newest-first: metas[0] is the DELETE tombstone, metas[1] is the CREATE.
	deletedMeta := metas[0]
	createdMeta := metas[1]

	require.Equal(t, "origin-user", createdMeta.User,
		"CREATE version's User must equal Meta.ChangeUser as written at Save")
	require.Equal(t, spi.PrincipalUser, createdMeta.AttributedKind,
		"CREATE version's AttributedKind must equal Meta.ChangeUserKind as written at Save")
	require.Equal(t, createdExecutor, createdMeta.Executor,
		"CREATE version's Executor must equal Meta.ChangeExecutor as written at Save")

	require.True(t, deletedMeta.Deleted, "the newest version must be the DELETE tombstone")
	require.Equal(t, wantDeleteExecutor.ID, deletedMeta.User,
		"a DELETED version's User (attributed) must equal the deleting caller's origin identity")
	require.Equal(t, wantDeleteExecutor.Kind, deletedMeta.AttributedKind,
		"a DELETED version's AttributedKind must likewise round-trip")
	require.Equal(t, wantDeleteExecutor, deletedMeta.Executor,
		"a DELETED version's Executor must be readable directly — EntityVersionMeta has no Entity field to dereference")
}

func testEntityEmptyTenant(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	mref := spi.ModelRef{EntityName: "m-empty", ModelVersion: "1"}
	es, _ := h.Factory.EntityStore(ctx)
	got, err := es.GetPage(ctx, mref, 10, 0, nil)
	require.NoError(t, err)
	require.NotNil(t, got, "GetPage on an empty model must return a non-nil, empty page")
	require.Len(t, got, 0)
	n, err := es.Count(ctx, mref, nil)
	require.NoError(t, err)
	require.Equal(t, int64(0), n)
}

func testEntityCountAsAt(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cnt-at", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-cnt-at", ModelVersion: "1"}
	var ids []string
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for i := 0; i < 3; i++ {
			id := newID()
			ids = append(ids, id)
			_, err := es.Save(txCtx, newEntity(t, "m-cnt-at", id, map[string]any{}))
			require.NoError(t, err)
		}
	})
	h.AdvanceClock(10 * time.Millisecond)
	mid := h.Now()
	h.AdvanceClock(10 * time.Millisecond)
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		require.NoError(t, es.Delete(txCtx, ids[0]))
		_, err = es.Save(txCtx, newEntity(t, "m-cnt-at", newID(), map[string]any{}))
		require.NoError(t, err)
		_, err = es.Save(txCtx, newEntity(t, "m-cnt-at", newID(), map[string]any{}))
		require.NoError(t, err)
	})
	h.AdvanceClock(10 * time.Millisecond)
	after := h.Now()
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	n, err := es.Count(ctx, mref, &mid)
	require.NoError(t, err)
	require.Equal(t, int64(3), n, "as at mid: three live entities")
	n, err = es.Count(ctx, mref, &after)
	require.NoError(t, err)
	require.Equal(t, int64(4), n, "as at after: one deleted, two added")
	n, err = es.Count(ctx, mref, nil)
	require.NoError(t, err)
	require.Equal(t, int64(4), n, "now: one deleted, two added")
}

func testEntityCountAsAtCommittedOnlyInTx(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	f := newPITCommittedOnlyFixture(t, h, ctx, "m-pit-count")
	n, err := f.Store.Count(f.Ctx, f.ModelRef, &f.AsAt)
	require.NoError(t, err)
	require.Equal(t, int64(1), n,
		"Count issued inside a transaction must not see the transaction's own uncommitted writes")
}

func testEntityCountByStateAsAt(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cbs-at", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-cbs-at", ModelVersion: "1"}
	keepID, deletedEarlyID, deletedLateID := newID(), newID(), newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		for _, id := range []string{keepID, deletedEarlyID, deletedLateID} {
			e := newEntity(t, "m-cbs-at", id, map[string]any{})
			e.Meta.State = "new"
			_, err := es.Save(txCtx, e)
			require.NoError(t, err)
		}
	})
	h.AdvanceClock(10 * time.Millisecond)
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		require.NoError(t, es.Delete(txCtx, deletedEarlyID))
	})
	h.AdvanceClock(10 * time.Millisecond)
	mid := h.Now()
	h.AdvanceClock(10 * time.Millisecond)
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		got, err := es.Get(txCtx, keepID)
		require.NoError(t, err)
		got.Meta.State = "approved"
		_, err = es.Save(txCtx, got)
		require.NoError(t, err)
		require.NoError(t, es.Delete(txCtx, deletedLateID))
	})
	h.AdvanceClock(10 * time.Millisecond)
	after := h.Now()
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	m, err := es.CountByState(ctx, mref, nil, &mid)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"new": 2}, m,
		"as at mid: the entity deleted before mid is absent, the one deleted after is present")
	m, err = es.CountByState(ctx, mref, []string{"approved"}, &mid)
	require.NoError(t, err)
	require.NotNil(t, m)
	require.Empty(t, m)
	m, err = es.CountByState(ctx, mref, nil, &after)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"approved": 1}, m, "as at after: both deleted entities absent")
	m, err = es.CountByState(ctx, mref, nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"approved": 1}, m)
}

func testEntityCountByStateAsAtCommittedOnlyInTx(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	f := newPITCommittedOnlyFixture(t, h, ctx, "m-pit-cbs")
	// The fixture's committed entity carries the default state; read it
	// outside the transaction to learn what it is.
	esOut, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	committed, err := esOut.Get(ctx, f.CommittedID)
	require.NoError(t, err)
	m, err := f.Store.CountByState(f.Ctx, f.ModelRef, nil, &f.AsAt)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{committed.Meta.State: 1}, m,
		"CountByState issued inside a transaction must see only the committed entity")
}

func testEntityVersionMetadataCommittedOnlyInTx(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-vm-tx", ModelVersion: "1"})
	id := newID()
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, _ := h.Factory.EntityStore(txCtx)
		_, err := es.Save(txCtx, newEntity(t, "m-vm-tx", id, map[string]any{"v": 1}))
		require.NoError(t, err)
	})
	tm, _ := h.Factory.TransactionManager(ctx)
	txID, txCtx := beginGuarded(t, tm, ctx)
	esTx, _ := h.Factory.EntityStore(txCtx)
	got, err := esTx.Get(txCtx, id)
	require.NoError(t, err)
	_, err = esTx.Save(txCtx, got)
	require.NoError(t, err)
	vs, err := esTx.GetVersionMetadata(txCtx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, vs, 1, "the transaction's own uncommitted version must not be listed")
	require.NoError(t, tm.Rollback(txCtx, txID))
}

// testEntityCountByStateEmptyStateFilter: an entity with no state is counted
// under "", so a filter naming "" finds it, live and at an instant.
func testEntityCountByStateEmptyStateFilter(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-cbs-empty", ModelVersion: "1"})
	mref := spi.ModelRef{EntityName: "m-cbs-empty", ModelVersion: "1"}
	withTx(t, h, ctx, func(txCtx context.Context) {
		es, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		stateless := newEntity(t, "m-cbs-empty", newID(), map[string]any{})
		stateless.Meta.State = ""
		_, err = es.Save(txCtx, stateless)
		require.NoError(t, err)
		withState := newEntity(t, "m-cbs-empty", newID(), map[string]any{})
		withState.Meta.State = "new"
		_, err = es.Save(txCtx, withState)
		require.NoError(t, err)
	})
	h.AdvanceClock(10 * time.Millisecond)
	at := h.Now()
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	got, err := es.CountByState(ctx, mref, []string{""}, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"": 1}, got, "live: a state-less entity is counted under the empty state")
	got, err = es.CountByState(ctx, mref, []string{""}, &at)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"": 1}, got, "at an instant: a state-less entity is counted under the empty state")
	got, err = es.CountByState(ctx, mref, nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"": 1, "new": 1}, got)
}

// The NonTx cases pin the rule that an entity's metadata belongs to the
// store, not the caller, on the write path that has no transaction: every
// auto-commit write is its own transaction and its own version (see
// EntityStore), so a transaction id or change type the caller left on the
// entity is ignored. The stored transaction id is the empty one a
// non-transactional write stamps (see EntityVersionMeta.TransactionID and
// CompareAndSave), so GetVersionByTransaction never matches the write, and
// the change type is derived: CREATED for the entity's first version, UPDATED
// after it.
//
// Both non-transactional write paths are covered, Save and CompareAndSave,
// because a backend can route them through different code.
const nonTxModel = "m-non-tx-meta"

// testEntityNonTxIgnoresCallerTransactionID: a caller-supplied transaction id
// is neither stored nor matched.
func testEntityNonTxIgnoresCallerTransactionID(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: nonTxModel, ModelVersion: "1"})
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	// Save.
	id := newID()
	e := newEntity(t, nonTxModel, id, map[string]any{"v": 1})
	e.Meta.TransactionID = "caller-x"
	_, err = es.Save(ctx, e)
	require.NoError(t, err)

	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.Empty(t, got.Meta.TransactionID,
		"Save outside a transaction must not store the caller's transaction id")
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, metas, 1)
	require.Empty(t, metas[0].TransactionID,
		"the version of a Save outside a transaction must not record the caller's transaction id")
	_, err = es.GetVersionByTransaction(ctx, id, "caller-x")
	require.ErrorIs(t, err, spi.ErrNotFound,
		"GetVersionByTransaction must not match a Save outside a transaction by the caller's id")

	// CompareAndSave: the expected id is the seeding transaction's, the
	// caller's id on the entity is another value again.
	casID := newID()
	withTx(t, h, ctx, func(txCtx spiCtx) {
		txEs, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = txEs.Save(txCtx, newEntity(t, nonTxModel, casID, map[string]any{"v": 1}))
		require.NoError(t, err)
	})
	seeded, err := es.Get(ctx, casID)
	require.NoError(t, err)
	require.NotEmpty(t, seeded.Meta.TransactionID)
	h.AdvanceClock(1 * time.Millisecond)

	cas := newEntity(t, nonTxModel, casID, map[string]any{"v": 2})
	cas.Meta.TransactionID = "caller-y"
	_, err = es.CompareAndSave(ctx, cas, seeded.Meta.TransactionID)
	require.NoError(t, err)

	got, err = es.Get(ctx, casID)
	require.NoError(t, err)
	require.JSONEq(t, `{"v":2}`, string(got.Data))
	require.Empty(t, got.Meta.TransactionID,
		"CompareAndSave outside a transaction must not store the caller's transaction id")
	_, err = es.GetVersionByTransaction(ctx, casID, "caller-y")
	require.ErrorIs(t, err, spi.ErrNotFound,
		"GetVersionByTransaction must not match a CompareAndSave outside a transaction by the caller's id")
}

// testEntityNonTxEachWriteOwnVersion: two auto-commit writes that carry the
// same caller transaction id are two transactions, not one with two versions.
func testEntityNonTxEachWriteOwnVersion(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: nonTxModel, ModelVersion: "1"})
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	id := newID()
	for v := 1; v <= 2; v++ {
		e := newEntity(t, nonTxModel, id, map[string]any{"v": v})
		e.Meta.TransactionID = "caller-x"
		_, err = es.Save(ctx, e)
		require.NoError(t, err)
		h.AdvanceClock(1 * time.Millisecond)
	}

	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, metas, 2, "each auto-commit write records its own version")
	for _, m := range metas {
		require.NotEqual(t, "caller-x", m.TransactionID,
			"version %d must not record the caller's transaction id", m.Version)
	}
	_, err = es.GetVersionByTransaction(ctx, id, "caller-x")
	require.ErrorIs(t, err, spi.ErrNotFound,
		"no auto-commit write matches GetVersionByTransaction by the caller's id")
}

// testEntityNonTxIgnoresCallerChangeType: the change type of an auto-commit
// write is derived by the store, whatever the caller left on the entity.
func testEntityNonTxIgnoresCallerChangeType(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: nonTxModel, ModelVersion: "1"})
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	id := newID()
	first := newEntity(t, nonTxModel, id, map[string]any{"v": 1})
	first.Meta.ChangeType = "UPDATED"
	_, err = es.Save(ctx, first)
	require.NoError(t, err)
	h.AdvanceClock(1 * time.Millisecond)

	second := newEntity(t, nonTxModel, id, map[string]any{"v": 2})
	second.Meta.ChangeType = "DELETED"
	_, err = es.Save(ctx, second)
	require.NoError(t, err)
	h.AdvanceClock(1 * time.Millisecond)

	// CompareAndSave needs a real expected id, so the third version comes
	// from a transaction and the fourth is the auto-commit CompareAndSave.
	withTx(t, h, ctx, func(txCtx spiCtx) {
		txEs, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		_, err = txEs.Save(txCtx, newEntity(t, nonTxModel, id, map[string]any{"v": 3}))
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	seeded, err := es.Get(ctx, id)
	require.NoError(t, err)
	cas := newEntity(t, nonTxModel, id, map[string]any{"v": 4})
	cas.Meta.ChangeType = "DELETED"
	_, err = es.CompareAndSave(ctx, cas, seeded.Meta.TransactionID)
	require.NoError(t, err)

	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.JSONEq(t, `{"v":4}`, string(got.Data), "a caller DELETED change type must not delete the entity")

	byVersion := changeTypesByVersion(t, es, ctx, id)
	require.Equal(t, map[int64]string{1: "CREATED", 2: "UPDATED", 3: "UPDATED", 4: "UPDATED"}, byVersion,
		"the store derives the change type: CREATED for the first version, UPDATED after it")
}

// testEntityInTxIgnoresCallerChangeType: inside a transaction too the change
// type of the transaction's one version is the store's (see EntityStore), not
// a value the caller left on the entity.
func testEntityInTxIgnoresCallerChangeType(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: nonTxModel, ModelVersion: "1"})
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	id := newID()
	withTx(t, h, ctx, func(txCtx spiCtx) {
		txEs, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		e := newEntity(t, nonTxModel, id, map[string]any{"v": 1})
		e.Meta.ChangeType = "UPDATED"
		_, err = txEs.Save(txCtx, e)
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	withTx(t, h, ctx, func(txCtx spiCtx) {
		txEs, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		e := newEntity(t, nonTxModel, id, map[string]any{"v": 2})
		e.Meta.ChangeType = "DELETED"
		_, err = txEs.Save(txCtx, e)
		require.NoError(t, err)
	})
	h.AdvanceClock(1 * time.Millisecond)
	seeded, err := es.Get(ctx, id)
	require.NoError(t, err)
	withTx(t, h, ctx, func(txCtx spiCtx) {
		txEs, err := h.Factory.EntityStore(txCtx)
		require.NoError(t, err)
		e := newEntity(t, nonTxModel, id, map[string]any{"v": 3})
		e.Meta.ChangeType = "DELETED"
		_, err = txEs.CompareAndSave(txCtx, e, seeded.Meta.TransactionID)
		require.NoError(t, err)
	})

	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.JSONEq(t, `{"v":3}`, string(got.Data), "a caller DELETED change type must not delete the entity")

	byVersion := changeTypesByVersion(t, es, ctx, id)
	require.Equal(t, map[int64]string{1: "CREATED", 2: "UPDATED", 3: "UPDATED"}, byVersion,
		"the store derives the change type: CREATED for the first version, UPDATED after it")
}

// changeTypesByVersion maps each committed version of id to its change type.
func changeTypesByVersion(t *testing.T, es spi.EntityStore, ctx spiCtx, id string) map[int64]string {
	t.Helper()
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	out := make(map[int64]string, len(metas))
	for _, m := range metas {
		out[m.Version] = m.ChangeType
	}
	return out
}

// testEntityPendingReadCarriesStoreMetadata pins that a read inside the
// transaction of the transaction's pending version returns the store's
// metadata for it, never the values the caller left on the entity: the
// transaction id is the transaction's, the tenant is the transaction's, the
// change type is derived (see EntityStore), the version number is the one
// the commit records, and the dates are the store's. The dates of a pending
// version are provisional until the commit stamps them, so the case asserts
// what holds before the stamp: neither is the caller's value, and an existing
// entity keeps its committed creation date.
func testEntityPendingReadCarriesStoreMetadata(t *testing.T, h Harness) {
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: nonTxModel, ModelVersion: "1"})
	planted := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	withCallerMeta := func(id string, payload map[string]any) *spi.Entity {
		e := newEntity(t, nonTxModel, id, payload)
		e.Meta.TenantID = "caller-tenant"
		e.Meta.TransactionID = "caller-x"
		e.Meta.ChangeType = "DELETED"
		e.Meta.Version = 99
		e.Meta.CreationDate = planted
		e.Meta.LastModifiedDate = planted
		return e
	}
	assertPending := func(label string, got *spi.Entity, txID, changeType string, version int64) {
		t.Helper()
		require.Equal(t, txID, got.Meta.TransactionID, "%s: pending transaction id", label)
		require.Equal(t, tenant, got.Meta.TenantID, "%s: pending tenant", label)
		require.Equal(t, changeType, got.Meta.ChangeType, "%s: pending change type", label)
		require.Equal(t, version, got.Meta.Version, "%s: pending version", label)
		require.False(t, got.Meta.CreationDate.IsZero(), "%s: pending creation date", label)
		require.False(t, got.Meta.CreationDate.Equal(planted), "%s: the caller's creation date must be ignored", label)
		require.False(t, got.Meta.LastModifiedDate.IsZero(), "%s: pending last-modified date", label)
		require.False(t, got.Meta.LastModifiedDate.Equal(planted), "%s: the caller's last-modified date must be ignored", label)
	}
	assertCommitted := func(label, id, changeType string, version int64) {
		t.Helper()
		metas := changeTypesByVersion(t, mustEntityStore(t, h, ctx), ctx, id)
		require.Equal(t, changeType, metas[version], "%s: committed change type of version %d", label, version)
		require.Len(t, metas, int(version), "%s: committed versions", label)
	}

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)

	// A new entity: CREATED, version 1.
	newID1 := newID()
	txID, txCtx := beginGuarded(t, tm, ctx)
	es, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	_, err = es.Save(txCtx, withCallerMeta(newID1, map[string]any{"v": 1}))
	require.NoError(t, err)
	got, err := es.Get(txCtx, newID1)
	require.NoError(t, err)
	assertPending("new entity", got, txID, "CREATED", 1)
	require.False(t, got.Meta.CreationDate.After(got.Meta.LastModifiedDate),
		"new entity: pending creation date must not follow its last-modified date")
	require.NoError(t, tm.Commit(txCtx, txID))
	h.AdvanceClock(1 * time.Millisecond)
	assertCommitted("new entity", newID1, "CREATED", 1)

	// An existing entity: UPDATED, the next version number, and its
	// committed creation date — also when the transaction's second write
	// replaces its pending version.
	committed, err := mustEntityStore(t, h, ctx).Get(ctx, newID1)
	require.NoError(t, err)
	txID, txCtx = beginGuarded(t, tm, ctx)
	es, err = h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	for i, payload := range []map[string]any{{"v": 2}, {"v": 3}} {
		label := []string{"existing entity", "existing entity, replaced pending"}[i]
		_, err = es.Save(txCtx, withCallerMeta(newID1, payload))
		require.NoError(t, err)
		got, err = es.Get(txCtx, newID1)
		require.NoError(t, err)
		assertPending(label, got, txID, "UPDATED", 2)
		require.True(t, got.Meta.CreationDate.Equal(committed.Meta.CreationDate),
			"%s: pending creation date %v, want the committed creation date %v", label, got.Meta.CreationDate, committed.Meta.CreationDate)
	}
	// A CompareAndSave naming the transaction's own id replaces the pending
	// version the same way.
	_, err = es.CompareAndSave(txCtx, withCallerMeta(newID1, map[string]any{"v": 4}), txID)
	require.NoError(t, err)
	got, err = es.Get(txCtx, newID1)
	require.NoError(t, err)
	assertPending("existing entity, CompareAndSave", got, txID, "UPDATED", 2)
	require.NoError(t, tm.Commit(txCtx, txID))
	h.AdvanceClock(1 * time.Millisecond)
	assertCommitted("existing entity", newID1, "UPDATED", 2)

	// A CompareAndSave as the transaction's first write of an existing
	// entity.
	committed, err = mustEntityStore(t, h, ctx).Get(ctx, newID1)
	require.NoError(t, err)
	txID, txCtx = beginGuarded(t, tm, ctx)
	es, err = h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	_, err = es.CompareAndSave(txCtx, withCallerMeta(newID1, map[string]any{"v": 5}), committed.Meta.TransactionID)
	require.NoError(t, err)
	got, err = es.Get(txCtx, newID1)
	require.NoError(t, err)
	assertPending("existing entity, first write a CompareAndSave", got, txID, "UPDATED", 3)
	require.True(t, got.Meta.CreationDate.Equal(committed.Meta.CreationDate),
		"first write a CompareAndSave: pending creation date %v, want the committed creation date %v", got.Meta.CreationDate, committed.Meta.CreationDate)
	require.NoError(t, tm.Commit(txCtx, txID))
	h.AdvanceClock(1 * time.Millisecond)
	assertCommitted("existing entity, first write a CompareAndSave", newID1, "UPDATED", 3)

	// A new entity saved, deleted and saved again in one transaction keeps
	// the first save's pending creation date.
	newID2 := newID()
	txID, txCtx = beginGuarded(t, tm, ctx)
	es, err = h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	_, err = es.Save(txCtx, withCallerMeta(newID2, map[string]any{"v": 1}))
	require.NoError(t, err)
	first, err := es.Get(txCtx, newID2)
	require.NoError(t, err)
	h.AdvanceClock(1 * time.Millisecond)
	require.NoError(t, es.Delete(txCtx, newID2))
	h.AdvanceClock(1 * time.Millisecond)
	_, err = es.Save(txCtx, withCallerMeta(newID2, map[string]any{"v": 2}))
	require.NoError(t, err)
	got, err = es.Get(txCtx, newID2)
	require.NoError(t, err)
	assertPending("new entity saved, deleted, saved", got, txID, "CREATED", 1)
	require.True(t, got.Meta.CreationDate.Equal(first.Meta.CreationDate),
		"new entity saved, deleted, saved: pending creation date %v, want the first save's %v", got.Meta.CreationDate, first.Meta.CreationDate)
	require.NoError(t, tm.Commit(txCtx, txID))
	assertCommitted("new entity saved, deleted, saved", newID2, "CREATED", 1)
}

// mustEntityStore returns the factory's entity store for ctx.
func mustEntityStore(t *testing.T, h Harness, ctx spiCtx) spi.EntityStore {
	t.Helper()
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	return es
}

// newEntityWithTransition is newEntity carrying the transition the save is
// stamped with.
func newEntityWithTransition(t *testing.T, modelName, id, transition string, payload map[string]any) *spi.Entity {
	t.Helper()
	e := newEntity(t, modelName, id, payload)
	e.Meta.TransitionForLatestSave = transition
	return e
}

// testEntityVersionMetadataTransitionPerVersion saves one entity in three
// transactions with three different transitions and asserts each version
// reports the transition it was saved with, newest first.
func testEntityVersionMetadataTransitionPerVersion(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-hist-tr", ModelVersion: "1"})
	id := newID()
	for i, tr := range []string{"loopback", "submit", "approve"} {
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			_, err = es.Save(txCtx, newEntityWithTransition(t, "m-hist-tr", id, tr, map[string]any{"v": i}))
			require.NoError(t, err)
		})
		h.AdvanceClock(1 * time.Millisecond)
	}
	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)
	metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
	require.NoError(t, err)
	require.Len(t, metas, 3)
	require.Equal(t, "approve", metas[0].Transition, "the newest version carries the last save's transition")
	require.Equal(t, "submit", metas[1].Transition)
	require.Equal(t, "loopback", metas[2].Transition, "the oldest version carries the first save's transition")
}

// testEntityVersionMetadataTombstoneTransitionEmpty asserts a DELETED
// tombstone reports an empty Transition however it was produced, and that
// the version before it keeps the transition it was saved with.
func testEntityVersionMetadataTombstoneTransitionEmpty(t *testing.T, h Harness) {
	const model = "m-hist-tomb"
	mref := spi.ModelRef{EntityName: model, ModelVersion: "1"}

	// seed commits a first version saved with "submit" and returns its id.
	seed := func(t *testing.T, ctx context.Context) string {
		t.Helper()
		id := newID()
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			_, err = es.Save(txCtx, newEntityWithTransition(t, model, id, "submit", map[string]any{"v": 1}))
			require.NoError(t, err)
		})
		h.AdvanceClock(1 * time.Millisecond)
		return id
	}
	// requireTombstoneEmpty asserts the newest version is the tombstone with
	// an empty Transition and, when wantPrior, the one before it is "submit".
	requireTombstoneEmpty := func(t *testing.T, ctx context.Context, id string, wantPrior bool) {
		t.Helper()
		es, err := h.Factory.EntityStore(ctx)
		require.NoError(t, err)
		metas, err := es.GetVersionMetadata(ctx, id, spi.VersionMetadataOptions{})
		require.NoError(t, err)
		require.NotEmpty(t, metas)
		require.True(t, metas[0].Deleted, "the newest version is the tombstone")
		for _, m := range metas {
			if m.Deleted {
				require.Empty(t, m.Transition, "a tombstone carries no transition")
			}
		}
		if wantPrior {
			require.Len(t, metas, 2)
			require.Equal(t, "submit", metas[1].Transition, "the version before the tombstone keeps its transition")
		}
	}

	t.Run("DeleteOutsideTransaction", func(t *testing.T) {
		ctx := tenantContext(h.NewTenant())
		EnsureLockedModel(t, h.Factory, ctx, mref)
		id := seed(t, ctx)
		es, err := h.Factory.EntityStore(ctx)
		require.NoError(t, err)
		require.NoError(t, es.Delete(ctx, id))
		requireTombstoneEmpty(t, ctx, id, true)
	})
	t.Run("DeleteInOwnTransaction", func(t *testing.T) {
		ctx := tenantContext(h.NewTenant())
		EnsureLockedModel(t, h.Factory, ctx, mref)
		id := seed(t, ctx)
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			require.NoError(t, es.Delete(txCtx, id))
		})
		requireTombstoneEmpty(t, ctx, id, true)
	})
	t.Run("SaveThenDeleteInOneTransaction", func(t *testing.T) {
		ctx := tenantContext(h.NewTenant())
		EnsureLockedModel(t, h.Factory, ctx, mref)
		id := seed(t, ctx)
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			_, err = es.Save(txCtx, newEntityWithTransition(t, model, id, "submit", map[string]any{"v": 2}))
			require.NoError(t, err)
			require.NoError(t, es.Delete(txCtx, id))
		})
		requireTombstoneEmpty(t, ctx, id, true)
	})
	t.Run("CreateThenDeleteInOneTransaction", func(t *testing.T) {
		ctx := tenantContext(h.NewTenant())
		EnsureLockedModel(t, h.Factory, ctx, mref)
		id := newID()
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			_, err = es.Save(txCtx, newEntityWithTransition(t, model, id, "submit", map[string]any{"v": 1}))
			require.NoError(t, err)
			require.NoError(t, es.Delete(txCtx, id))
		})
		requireTombstoneEmpty(t, ctx, id, false)
	})
	t.Run("DeleteAll", func(t *testing.T) {
		ctx := tenantContext(h.NewTenant())
		EnsureLockedModel(t, h.Factory, ctx, mref)
		id := seed(t, ctx)
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			require.NoError(t, es.DeleteAll(txCtx, mref))
		})
		requireTombstoneEmpty(t, ctx, id, true)
	})
}

// testEntityDataFieldNamedMetaRoundTrips: an entity whose own data has a
// top-level field named "_meta" keeps it, and that field never stands in for
// the platform's metadata (state, deleted) on any read path.
func testEntityDataFieldNamedMetaRoundTrips(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	mref := spi.ModelRef{EntityName: "m-datameta", ModelVersion: "1"}
	EnsureLockedModel(t, h.Factory, ctx, mref)
	id := newID()
	data := `{"_meta":{"state":"X","deleted":true,"k":1},"a":1}`

	e := newEntity(t, "m-datameta", id, nil)
	e.Data = []byte(data)
	e.Meta.State = "approved"

	tm, err := h.Factory.TransactionManager(ctx)
	require.NoError(t, err)
	txID, txCtx, err := tm.Begin(ctx)
	require.NoError(t, err)
	committed := false
	defer func() {
		if !committed {
			_ = tm.Rollback(txCtx, txID)
		}
	}()
	txEs, err := h.Factory.EntityStore(txCtx)
	require.NoError(t, err)
	_, err = txEs.Save(txCtx, e)
	require.NoError(t, err)
	require.NoError(t, tm.Commit(txCtx, txID))
	committed = true

	h.AdvanceClock(1 * time.Millisecond)
	asAt := h.Now().UTC()
	h.AdvanceClock(1 * time.Millisecond)

	es, err := h.Factory.EntityStore(ctx)
	require.NoError(t, err)

	got, err := es.Get(ctx, id)
	require.NoError(t, err)
	require.JSONEq(t, data, string(got.Data), "Get must return the data unchanged")
	require.Equal(t, "approved", got.Meta.State)

	got, err = es.GetAsAt(ctx, id, asAt)
	require.NoError(t, err)
	require.JSONEq(t, data, string(got.Data), "GetAsAt must return the data unchanged")
	require.Equal(t, "approved", got.Meta.State)

	page, err := es.GetPage(ctx, mref, 10, 0, nil)
	require.NoError(t, err)
	require.Len(t, page, 1, "the entity must be listed")
	require.Equal(t, id, page[0].Meta.ID)
	require.JSONEq(t, data, string(page[0].Data), "GetPage must return the data unchanged")
	require.Equal(t, "approved", page[0].Meta.State, "GetPage must report the entity's own state")

	counts, err := es.CountByState(ctx, mref, nil, nil)
	require.NoError(t, err)
	require.Equal(t, map[string]int64{"approved": 1}, counts)

	v, err := es.GetVersionByTransaction(ctx, id, txID)
	require.NoError(t, err)
	require.NotNil(t, v)
	require.NotNil(t, v.Entity)
	require.JSONEq(t, data, string(v.Entity.Data), "GetVersionByTransaction must return the data unchanged")
	require.Equal(t, "approved", v.Entity.Meta.State, "GetVersionByTransaction must report the entity's own state")
}

// testEntityGetAsAtAfterDelete: GetAsAt at an instant after the entity was
// deleted is ErrNotFound, whether the delete ran outside or inside a
// transaction; at an instant before the delete it still returns the entity.
func testEntityGetAsAtAfterDelete(t *testing.T, h Harness) {
	run := func(t *testing.T, deleteInTx bool) {
		ctx := tenantContext(h.NewTenant())
		EnsureLockedModel(t, h.Factory, ctx, spi.ModelRef{EntityName: "m-asat-del", ModelVersion: "1"})
		id := newID()
		withTx(t, h, ctx, func(txCtx context.Context) {
			es, err := h.Factory.EntityStore(txCtx)
			require.NoError(t, err)
			_, err = es.Save(txCtx, newEntity(t, "m-asat-del", id, map[string]any{"v": 1}))
			require.NoError(t, err)
		})
		h.AdvanceClock(1 * time.Millisecond)
		t1 := h.Now().UTC()
		h.AdvanceClock(1 * time.Millisecond)

		if deleteInTx {
			withTx(t, h, ctx, func(txCtx context.Context) {
				es, err := h.Factory.EntityStore(txCtx)
				require.NoError(t, err)
				require.NoError(t, es.Delete(txCtx, id))
			})
		} else {
			es, err := h.Factory.EntityStore(ctx)
			require.NoError(t, err)
			require.NoError(t, es.Delete(ctx, id))
		}
		h.AdvanceClock(1 * time.Millisecond)
		t2 := h.Now().UTC()
		h.AdvanceClock(1 * time.Millisecond)

		es, err := h.Factory.EntityStore(ctx)
		require.NoError(t, err)
		got, err := es.GetAsAt(ctx, id, t1)
		require.NoError(t, err)
		require.Equal(t, id, got.Meta.ID)
		require.Contains(t, string(got.Data), `"v":1`)

		_, err = es.GetAsAt(ctx, id, t2)
		require.ErrorIs(t, err, spi.ErrNotFound, "GetAsAt after the delete must be not-found")
	}
	t.Run("NonTx", func(t *testing.T) { run(t, false) })
	t.Run("InTx", func(t *testing.T) { run(t, true) })
}
