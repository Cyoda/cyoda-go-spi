package spitest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

// ShardFault is a way a shard of a self-executing store's job ends other than
// by succeeding. A [SelfExecutingHarness] makes it happen on demand.
type ShardFault int

const (
	// ShardPanics: the shard panics after PrepareJob, while it scans. The
	// store recovers the panic and fails the shard with an error wrapping
	// spi.ErrRecoveredPanic.
	ShardPanics ShardFault = iota + 1
	// ShardTimesOut: the shard runs past the store's time limit for async
	// search, and fails with an error wrapping spi.ErrSearchCeilingExceeded.
	ShardTimesOut
	// ShardExceedsResultLimit: the shard's matches exceed the store's
	// result-count limit, and it fails with an error wrapping
	// spi.ErrSearchResultLimitExceeded.
	ShardExceedsResultLimit
	// ShardWriteFails: the shard's write of its results fails with an error
	// of the store's own.
	ShardWriteFails
	// ShardHolds: the shard, after PrepareJob, waits until its context ends,
	// then ends as a cancelled or revoked shard does.
	ShardHolds
	// ShardStorageUnavailable: the shard's storage is unavailable, and it
	// fails with an error wrapping spi.ErrStorageUnavailable.
	ShardStorageUnavailable
)

// SelfExecutingHarness drives [SelfExecutingSearchConformance] against a store
// whose async search store is an spi.SelfExecutingSearchStore.
type SelfExecutingHarness struct {
	// Open opens a StoreFactory on a fresh store, built with opts, and
	// returns it with a func that closes it. The suite passes
	// spi.WithAsyncSearchRunner with a stub runner, or no option at all. The
	// close func returns only once every shard the store ran has returned.
	// Each subtest opens its own factory and closes it.
	Open func(t *testing.T, opts ...spi.FactoryOption) (spi.StoreFactory, func())

	// Shards is how many shards every job of a factory Open returns runs on,
	// numbered from 0. At least 2.
	Shards int

	// Fault makes the given shard of every job created on f from now on end
	// by fault. When after is not nil, the shard, after PrepareJob, first
	// waits until after is closed (or its context ends), so the suite can
	// order the failures of two shards.
	Fault func(f spi.StoreFactory, shard int, fault ShardFault, after <-chan struct{})

	// ShardOf returns the shard of f's jobs that reads the entity with the
	// given id of the given tenant and model. The suite seeds rows on the
	// shards it chooses, so the rows a job matches are spread across shards
	// in a known way.
	ShardOf func(f spi.StoreFactory, tenant spi.TenantID, model spi.ModelRef, entityID string) int

	// Wait returns once every shard of every job created on f has returned
	// and the store has recorded the job's outcome, without closing f. The
	// suite calls it only when every job's shards are ending, so it does not
	// wait on a shard that still runs.
	Wait func(f spi.StoreFactory)

	// NewTenant returns a fresh tenant ID. Optional; defaults to a
	// uuid-based generator.
	NewTenant func() spi.TenantID

	// Now returns the store's current clock time, for the job's point in
	// time and create time. Optional; defaults to time.Now.
	Now func() time.Time

	// JobTimeout bounds how long a subtest waits for a job to end.
	// Optional; defaults to 30s.
	JobTimeout time.Duration
}

// SelfExecutingSearchConformance holds a self-executing store to the
// obligation on spi.SelfExecutingSearchStore, with a stub runner:
//
//   - the filter and the order come only from PrepareJob, which is given
//     the job's tenant, model, condition and options;
//   - the results of several shards are merged in the prepared order;
//   - every row is re-checked with the prepared filter, also a row the
//     filter alone selects;
//   - every failure records exactly the reason FailureReason returned for
//     it: a refusal, a panic, a timeout, a result limit, a storage outage
//     and a write error;
//   - a cancelled job ends CANCELLED with no reason, also once its shards
//     have returned, and calls FailureReason for nothing;
//   - the reason of a job with several failed shards is the one returned for
//     the shard with the lowest id, whichever shard fails first;
//   - with no runner, CreateJob refuses and persists nothing.
//
// It does not check that a store takes no job before the factory's Start:
// that needs a job the store did not create through this factory, such as
// one another node created, and the harness opens one factory at a time.
func SelfExecutingSearchConformance(t *testing.T, h SelfExecutingHarness) {
	t.Helper()
	mustBeSet(t, h.Open != nil, "SelfExecutingHarness.Open must be set")
	mustBeSet(t, h.Fault != nil, "SelfExecutingHarness.Fault must be set")
	mustBeSet(t, h.Wait != nil, "SelfExecutingHarness.Wait must be set")
	mustBeSet(t, h.ShardOf != nil, "SelfExecutingHarness.ShardOf must be set")
	mustBeSet(t, h.Shards >= 2, "SelfExecutingHarness.Shards must be at least 2")
	if h.NewTenant == nil {
		h.NewTenant = defaultNewTenant
	}
	if h.Now == nil {
		h.Now = time.Now
	}
	if h.JobTimeout <= 0 {
		h.JobTimeout = 30 * time.Second
	}

	t.Run("FilterAndOrderFromPrepareJob", func(t *testing.T) { testSEFilterAndOrderFromPrepareJob(t, h) })
	t.Run("RecheckWithPrepared", func(t *testing.T) { testSERecheckWithPrepared(t, h) })
	t.Run("Failure/Refusal", func(t *testing.T) { testSERefusal(t, h) })
	t.Run("Failure/Panic", func(t *testing.T) { testSEShardFault(t, h, ShardPanics, spi.ErrRecoveredPanic) })
	t.Run("Failure/Timeout", func(t *testing.T) { testSEShardFault(t, h, ShardTimesOut, spi.ErrSearchCeilingExceeded) })
	t.Run("Failure/ResultLimit", func(t *testing.T) {
		testSEShardFault(t, h, ShardExceedsResultLimit, spi.ErrSearchResultLimitExceeded)
	})
	t.Run("Failure/StorageUnavailable", func(t *testing.T) {
		testSEShardFault(t, h, ShardStorageUnavailable, spi.ErrStorageUnavailable)
	})
	t.Run("Failure/WriteError", func(t *testing.T) { testSEShardFault(t, h, ShardWriteFails, nil) })
	t.Run("Failure/LowestShardReason", func(t *testing.T) { testSELowestShardReason(t, h) })
	t.Run("Cancel/EndsCancelled", func(t *testing.T) { testSECancel(t, h) })
	t.Run("NoRunner/CreateJobRefuses", func(t *testing.T) { testSENoRunner(t, h) })
}

// selfExecModel is the model every subtest seeds. Each subtest has a tenant
// and a store of its own.
var selfExecModel = spi.ModelRef{EntityName: "selfexec", ModelVersion: "1"}

// selfExecCondition is the job's stored condition. It selects the decoys, the
// opposite of the stub's filter, so a store that reads it instead of the
// prepared filter returns the wrong rows.
var selfExecCondition = json.RawMessage(`{"type":"simple","jsonPath":"$.kind","operatorType":"EQUALS","value":"decoy"}`)

// selfExecOpts is the job's stored options: no orderBy, so a store that
// orders by anything but the prepared specs returns the wrong order.
var selfExecOpts = json.RawMessage(`{"limit":100}`)

// selfExecSeed is the seeded entities' rank, kind and shard, in seed order.
// The results are ranks 5, 4, 2. Shard 0 holds 5 and 2 and shard 1 holds 4,
// so the shards' results joined in either order (5, 2, 4 or 4, 5, 2) are out
// of order: a store that concatenates its shards' results instead of merging
// them fails on every run. A decoy lands on any shard (shard -1).
var selfExecSeed = []struct {
	rank  int
	kind  string
	shard int
}{{1, "decoy", -1}, {2, "match", 0}, {3, "decoy", -1}, {4, "match", 1}, {5, "match", 0}, {6, "decoy", -1}}

// stubPreparedJob is what the stub runner prepares: kind EQUALS "match",
// ordered by rank, highest first.
func stubPreparedJob(t *testing.T) spi.PreparedJob {
	t.Helper()
	f := spi.Filter{Op: spi.FilterEq, Path: "kind", Source: spi.SourceData, Value: "match", Declared: []spi.DataType{spi.String}}
	p, err := spi.Prepare(f)
	require.NoError(t, err)
	return spi.PreparedJob{
		Filter:   f,
		Prepared: p,
		OrderBy:  []spi.OrderSpec{{Path: "rank", Source: spi.SourceData, Desc: true, Kind: spi.OrderNumeric}},
	}
}

// stubRunner is the runner the suite gives a store. It records every call,
// and words each failure with a reason no store can produce by itself.
type stubRunner struct {
	job    spi.PreparedJob
	refuse error
	token  string

	// reasoned is closed by the first FailureReason call, before it
	// returns.
	reasoned     chan struct{}
	reasonedOnce sync.Once

	mu       sync.Mutex
	prepares []stubPrepareCall
	reasons  []stubReasonCall
}

type stubPrepareCall struct {
	tenant    spi.TenantID
	model     spi.ModelRef
	condition json.RawMessage
	opts      json.RawMessage
}

type stubReasonCall struct {
	jobID  string
	err    error
	reason string
}

func newStubRunner(t *testing.T) *stubRunner {
	return &stubRunner{job: stubPreparedJob(t), token: uuid.NewString(), reasoned: make(chan struct{})}
}

func (r *stubRunner) PrepareJob(_ context.Context, tenant spi.TenantID, model spi.ModelRef, condition, searchOpts json.RawMessage) (spi.PreparedJob, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prepares = append(r.prepares, stubPrepareCall{
		tenant:    tenant,
		model:     model,
		condition: append(json.RawMessage(nil), condition...),
		opts:      append(json.RawMessage(nil), searchOpts...),
	})
	if r.refuse != nil {
		return spi.PreparedJob{}, r.refuse
	}
	return r.job, nil
}

func (r *stubRunner) FailureReason(_ context.Context, jobID string, err error) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	reason := fmt.Sprintf("stub reason %s/%d", r.token, len(r.reasons))
	r.reasons = append(r.reasons, stubReasonCall{jobID: jobID, err: err, reason: reason})
	r.reasonedOnce.Do(func() { close(r.reasoned) })
	return reason
}

func (r *stubRunner) prepareCalls() []stubPrepareCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]stubPrepareCall(nil), r.prepares...)
}

func (r *stubRunner) reasonCalls() []stubReasonCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]stubReasonCall(nil), r.reasons...)
}

// openWithRunner opens a factory given r, closed when the subtest ends
// unless the subtest closes it first.
func openWithRunner(t *testing.T, h SelfExecutingHarness, r spi.AsyncSearchRunner) (spi.StoreFactory, func()) {
	t.Helper()
	f, closeF := h.Open(t, spi.WithAsyncSearchRunner(r))
	var once sync.Once
	closeOnce := func() { once.Do(closeF) }
	t.Cleanup(closeOnce)
	return f, closeOnce
}

// seedSelfExec seeds selfExecSeed for the given tenant, whose context ctx
// is, and returns the entity ids by rank.
func seedSelfExec(t *testing.T, h SelfExecutingHarness, f spi.StoreFactory, ctx context.Context, tenant spi.TenantID) map[int]string {
	t.Helper()
	EnsureLockedModel(t, f, ctx, selfExecModel)
	ids := map[int]string{}
	withTx(t, Harness{Factory: f}, ctx, func(txCtx spiCtx) {
		es, err := f.EntityStore(txCtx)
		require.NoError(t, err)
		for _, s := range selfExecSeed {
			id := selfExecIDOnShard(t, h, f, tenant, s.shard)
			_, err := es.Save(txCtx, newEntity(t, selfExecModel.EntityName, id, map[string]any{"kind": s.kind, "rank": s.rank}))
			require.NoError(t, err)
			ids[s.rank] = id
		}
	})
	return ids
}

// selfExecIDOnShard returns a new entity id that ShardOf places on shard, or
// any new id when shard is -1.
func selfExecIDOnShard(t *testing.T, h SelfExecutingHarness, f spi.StoreFactory, tenant spi.TenantID, shard int) string {
	t.Helper()
	if shard < 0 {
		return newID()
	}
	for range 64 * h.Shards {
		if id := newID(); h.ShardOf(f, tenant, selfExecModel, id) == shard {
			return id
		}
	}
	t.Fatalf("no new entity id landed on shard %d in %d tries", shard, 64*h.Shards)
	return ""
}

// createSelfExecJob creates a job over selfExecModel and returns it.
func createSelfExecJob(t *testing.T, h SelfExecutingHarness, f spi.StoreFactory, ctx context.Context, tenant spi.TenantID) *spi.SearchJob {
	t.Helper()
	as, err := f.AsyncSearchStore(ctx)
	require.NoError(t, err)
	_, isSelf := as.(spi.SelfExecutingSearchStore)
	require.True(t, isSelf, "the store's AsyncSearchStore must be an spi.SelfExecutingSearchStore")
	now := h.Now().UTC()
	job := &spi.SearchJob{
		ID:          newID(),
		TenantID:    tenant,
		Status:      "RUNNING",
		ModelRef:    selfExecModel,
		Condition:   selfExecCondition,
		SearchOpts:  selfExecOpts,
		PointInTime: now,
		CreateTime:  now,
	}
	require.NoError(t, as.CreateJob(ctx, job))
	return job
}

// awaitTerminal polls the job until it leaves RUNNING.
func awaitTerminal(t *testing.T, h SelfExecutingHarness, f spi.StoreFactory, ctx context.Context, jobID string) *spi.SearchJob {
	t.Helper()
	as, err := f.AsyncSearchStore(ctx)
	require.NoError(t, err)
	deadline := time.Now().Add(h.JobTimeout)
	for {
		got, err := as.GetJob(ctx, jobID)
		require.NoError(t, err)
		if got.Status != "RUNNING" {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s still RUNNING after %s", jobID, h.JobTimeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// requirePreparedFromJob: every PrepareJob call named the job's own tenant,
// model, condition and options, and there was at least one per shard.
func requirePreparedFromJob(t *testing.T, h SelfExecutingHarness, r *stubRunner, job *spi.SearchJob) {
	t.Helper()
	calls := r.prepareCalls()
	require.GreaterOrEqual(t, len(calls), h.Shards, "every shard prepares the job through PrepareJob")
	for _, c := range calls {
		require.Equal(t, job.TenantID, c.tenant, "PrepareJob is given the job's tenant")
		require.Equal(t, job.ModelRef, c.model, "PrepareJob is given the job's model")
		require.JSONEq(t, string(job.Condition), string(c.condition), "PrepareJob is given the job's condition as stored")
		require.JSONEq(t, string(job.SearchOpts), string(c.opts), "PrepareJob is given the job's options as stored")
	}
}

// requireRecordedReason: the job FAILED with a reason FailureReason returned
// for it, one call per failed shard, and that reason is the one pick selects.
func requireRecordedReason(t *testing.T, got *spi.SearchJob, r *stubRunner, failedShards int, pick func(stubReasonCall) bool) {
	t.Helper()
	require.Equal(t, "FAILED", got.Status)
	require.NotNil(t, got.FinishTime, "a terminal job carries a finish time")
	calls := r.reasonCalls()
	require.Len(t, calls, failedShards, "each failed shard calls FailureReason once")
	var want []string
	for _, c := range calls {
		require.Equal(t, got.ID, c.jobID, "FailureReason is given the job's id")
		require.Error(t, c.err, "FailureReason is given the shard's error")
		if pick(c) {
			want = append(want, c.reason)
		}
	}
	require.NotEmpty(t, want, "no FailureReason call matches the expected failure")
	require.Contains(t, want, got.Error, "the job's reason is exactly what FailureReason returned")
}

func testSEFilterAndOrderFromPrepareJob(t *testing.T, h SelfExecutingHarness) {
	r := newStubRunner(t)
	f, _ := openWithRunner(t, h, r)
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	ids := seedSelfExec(t, h, f, ctx, tenant)

	job := createSelfExecJob(t, h, f, ctx, tenant)
	got := awaitTerminal(t, h, f, ctx, job.ID)
	require.Equal(t, "SUCCESSFUL", got.Status, "job error: %s", got.Error)
	requirePreparedFromJob(t, h, r, job)
	require.Empty(t, r.reasonCalls(), "a job that succeeded calls FailureReason for nothing")

	as, err := f.AsyncSearchStore(ctx)
	require.NoError(t, err)
	results, total, err := as.GetResultIDs(ctx, job.ID, 0, 100)
	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Equal(t, 3, got.ResultCount)
	require.Equal(t, []string{ids[5], ids[4], ids[2]}, results,
		"results are the rows the prepared filter matches, in the prepared order — not the stored condition's rows")
}

// testSERecheckWithPrepared gives a Filter wider than the prepared filter,
// as a store's pushed-down query can be wider than the kernel: it also
// selects the decoys. A store must keep only the rows the prepared filter
// matches, so one that trusts the filter alone returns the decoys.
func testSERecheckWithPrepared(t *testing.T, h SelfExecutingHarness) {
	r := newStubRunner(t)
	leaf := func(kind string) spi.Filter {
		return spi.Filter{Op: spi.FilterEq, Path: "kind", Source: spi.SourceData, Value: kind, Declared: []spi.DataType{spi.String}}
	}
	r.job.Filter = spi.Filter{Op: spi.FilterOr, Children: []spi.Filter{leaf("match"), leaf("decoy")}}
	f, _ := openWithRunner(t, h, r)
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	ids := seedSelfExec(t, h, f, ctx, tenant)

	job := createSelfExecJob(t, h, f, ctx, tenant)
	got := awaitTerminal(t, h, f, ctx, job.ID)
	require.Equal(t, "SUCCESSFUL", got.Status, "job error: %s", got.Error)

	as, err := f.AsyncSearchStore(ctx)
	require.NoError(t, err)
	results, total, err := as.GetResultIDs(ctx, job.ID, 0, 100)
	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Equal(t, []string{ids[5], ids[4], ids[2]}, results,
		"every row is re-checked with the prepared filter: a row the filter alone selects is not a result")
}

func testSERefusal(t *testing.T, h SelfExecutingHarness) {
	refusal := errors.New("stub refusal")
	r := newStubRunner(t)
	r.refuse = refusal
	f, _ := openWithRunner(t, h, r)
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	seedSelfExec(t, h, f, ctx, tenant)

	job := createSelfExecJob(t, h, f, ctx, tenant)
	got := awaitTerminal(t, h, f, ctx, job.ID)
	requirePreparedFromJob(t, h, r, job)
	requireRecordedReason(t, got, r, h.Shards, func(c stubReasonCall) bool { return errors.Is(c.err, refusal) })
}

// testSEShardFault fails shard 1 by fault and requires the job's reason to be
// the one FailureReason returned for that shard's error, which wraps want
// (any error when want is nil).
func testSEShardFault(t *testing.T, h SelfExecutingHarness, fault ShardFault, want error) {
	r := newStubRunner(t)
	f, _ := openWithRunner(t, h, r)
	h.Fault(f, 1, fault, nil)
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	seedSelfExec(t, h, f, ctx, tenant)

	job := createSelfExecJob(t, h, f, ctx, tenant)
	got := awaitTerminal(t, h, f, ctx, job.ID)
	requirePreparedFromJob(t, h, r, job)
	requireRecordedReason(t, got, r, 1, func(c stubReasonCall) bool { return want == nil || errors.Is(c.err, want) })
}

// testSELowestShardReason fails shards 0 and 1 with two different limits, in
// both orders: the later shard waits until the earlier one has called
// FailureReason. Either way the reason is the one returned for shard 0, so a
// store that keeps the first or the last failure fails one of the cases.
func testSELowestShardReason(t *testing.T, h SelfExecutingHarness) {
	cases := []struct {
		name          string
		zero, one     ShardFault
		zeroFailsLast bool
		want          error
	}{
		{"Shard0FailsLast", ShardExceedsResultLimit, ShardTimesOut, true, spi.ErrSearchResultLimitExceeded},
		{"Shard0FailsFirst", ShardTimesOut, ShardExceedsResultLimit, false, spi.ErrSearchCeilingExceeded},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newStubRunner(t)
			f, _ := openWithRunner(t, h, r)
			if tc.zeroFailsLast {
				h.Fault(f, 0, tc.zero, r.reasoned)
				h.Fault(f, 1, tc.one, nil)
			} else {
				h.Fault(f, 0, tc.zero, nil)
				h.Fault(f, 1, tc.one, r.reasoned)
			}
			tenant := h.NewTenant()
			ctx := tenantContext(tenant)
			seedSelfExec(t, h, f, ctx, tenant)

			job := createSelfExecJob(t, h, f, ctx, tenant)
			got := awaitTerminal(t, h, f, ctx, job.ID)
			requireRecordedReason(t, got, r, 2, func(c stubReasonCall) bool { return errors.Is(c.err, tc.want) })
		})
	}
}

// testSECancel holds every shard, cancels the job, and requires it to end
// CANCELLED with no FailureReason call and no reason, also once every shard
// has returned and the store has recorded the job's outcome: a store that
// records a cancelled shard as a failure of its own fails it then.
func testSECancel(t *testing.T, h SelfExecutingHarness) {
	r := newStubRunner(t)
	f, closeF := openWithRunner(t, h, r)
	for shard := range h.Shards {
		h.Fault(f, shard, ShardHolds, nil)
	}
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	seedSelfExec(t, h, f, ctx, tenant)

	job := createSelfExecJob(t, h, f, ctx, tenant)
	deadline := time.Now().Add(h.JobTimeout)
	for len(r.prepareCalls()) < h.Shards {
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d shards called PrepareJob", len(r.prepareCalls()), h.Shards)
		}
		time.Sleep(10 * time.Millisecond)
	}

	as, err := f.AsyncSearchStore(ctx)
	require.NoError(t, err)
	require.NoError(t, as.Cancel(ctx, job.ID, h.Now().UTC()))
	got, err := as.GetJob(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", got.Status)

	h.Wait(f)
	got, err = as.GetJob(ctx, job.ID)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", got.Status, "a cancelled job stays CANCELLED once its shards have returned")
	require.Empty(t, got.Error, "a cancelled job records no reason")
	require.Empty(t, r.reasonCalls(), "a cancelled or revoked shard is not a failure: FailureReason is not called")
	closeF()
}

func testSENoRunner(t *testing.T, h SelfExecutingHarness) {
	f, closeF := h.Open(t)
	t.Cleanup(closeF)
	tenant := h.NewTenant()
	ctx := tenantContext(tenant)
	as, err := f.AsyncSearchStore(ctx)
	require.NoError(t, err)
	now := h.Now().UTC()
	job := &spi.SearchJob{
		ID: newID(), TenantID: tenant, Status: "RUNNING", ModelRef: selfExecModel,
		Condition: selfExecCondition, SearchOpts: selfExecOpts, PointInTime: now, CreateTime: now,
	}
	require.Error(t, as.CreateJob(ctx, job), "a self-executing store given no runner refuses to create a job")
	_, err = as.GetJob(ctx, job.ID)
	require.ErrorIs(t, err, spi.ErrNotFound, "a refused job is not persisted")
}
