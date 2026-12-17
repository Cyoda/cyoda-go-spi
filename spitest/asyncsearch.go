package spitest

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	spi "github.com/cyoda/cyoda-go-spi"
)

func runAsyncSearchSuite(t *testing.T, h Harness, tracker *skipTracker) {
	runSubtest(t, h, tracker, "CreateAndGet", testASCreateAndGet)
	runSubtest(t, h, tracker, "CreateAndGet/ConditionVerbatim", testASConditionVerbatim)
	runSubtest(t, h, tracker, "GetJob/NotFound", testASGetJobNotFound)
	runSubtest(t, h, tracker, "UpdateStatus/Succeeded", testASUpdateSucceeded)
	runSubtest(t, h, tracker, "UpdateStatus/Failed", testASUpdateFailed)
	runSubtest(t, h, tracker, "SaveAndGetResults/Pagination", testASResultsPagination)
	runSubtest(t, h, tracker, "Cancel", testASCancel)
	runSubtest(t, h, tracker, "Cancel/NotFound", testASCancelNotFound)
	runSubtest(t, h, tracker, "DeleteJob", testASDeleteJob)
	runSubtest(t, h, tracker, "ReapExpired", testASReapExpired)
	runSubtest(t, h, tracker, "ReapExpired/CancelledIsReapable", testASReapExpiredCancelledIsReapable)
	runSubtest(t, h, tracker, "ReapExpired/FreshNotReaped", testASReapExpiredFreshNotReaped)
	runSubtest(t, h, tracker, "TenantIsolation", testASTenantIsolation)
	runSubtest(t, h, tracker, "Epoch/InitialisedToOne", testASEpochInitialisedToOne)
	runSubtest(t, h, tracker, "Epoch/FencedWrites", testASEpochFencedWrites)
	runSubtest(t, h, tracker, "Terminal/WriteOnce", testASTerminalWriteOnce)
	runSubtest(t, h, tracker, "Claim/StaleClaimed", testASClaimStaleClaimed)
	runSubtest(t, h, tracker, "Claim/FreshNotClaimed", testASClaimFreshNotClaimed)
	runSubtest(t, h, tracker, "Claim/HeartbeatStampedAtCreate", testASClaimHeartbeatStampedAtCreate)
	runSubtest(t, h, tracker, "Claim/ConcurrentDisjoint", testASClaimConcurrentDisjoint)
	runSubtest(t, h, tracker, "Claim/TerminalNeverClaimed", testASClaimTerminalNeverClaimed)
	runSubtest(t, h, tracker, "ClearResults/Idempotent", testASClearResultsIdempotent)
	runSubtest(t, h, tracker, "ClearResults/Fenced", testASClearResultsFenced)
	runSubtest(t, h, tracker, "ClearResults/TenantScoped", testASClearResultsTenantScoped)
	runSubtest(t, h, tracker, "SaveResults/ChunkSeqContinuity", testASSaveResultsChunkSeqContinuity)
	runSubtest(t, h, tracker, "SaveResults/CtxCancelObserved", testASSaveResultsCtxCancelObserved)
	runSubtest(t, h, tracker, "SaveResults/EmptySequenceFences", testASSaveResultsEmptySequenceFences)
	runSubtest(t, h, tracker, "GetResultIDs/DegenerateInputs", testASGetResultIDsDegenerateInputs)
	runSubtest(t, h, tracker, "GetResultIDs/NonTerminalPartial", testASGetResultIDsNonTerminalPartial)
	runSubtest(t, h, tracker, "UpdateStatus/MissingIsNotFound", testASUpdateStatusMissingIsNotFound)
	runSubtest(t, h, tracker, "UpdateStatus/ZeroFinishTimeAbsent", testASUpdateStatusZeroFinishTimeAbsent)
	runSubtest(t, h, tracker, "Heartbeat/Semantics", testASHeartbeatSemantics)
	runSubtest(t, h, tracker, "Release/ImmediatelyClaimable", testASReleaseImmediatelyClaimable)
	runSubtest(t, h, tracker, "Release/Semantics", testASReleaseSemantics)
	runSubtest(t, h, tracker, "Release/Idempotent", testASReleaseIdempotent)
	runSubtest(t, h, tracker, "Release/HeartbeatDoesNotResurrect", testASReleaseHeartbeatNoResurrect)
	runSubtest(t, h, tracker, "Release/ClaimClearsMark", testASReleaseClaimClearsMark)
	runSubtest(t, h, tracker, "Release/ClaimNotCounted", testASReleaseClaimNotCounted)
	runSubtest(t, h, tracker, "Claim/StaleClaimCounted", testASClaimStaleClaimCounted)
	runSubtest(t, h, tracker, "Claim/ReleasedNotTerminal", testASClaimReleasedNotTerminal)
}

// newSearchJob stamps CreateTime from the harness clock (h.Now), not real
// wall-clock time. CreateTime is the fallback baseline ClaimStale compares
// against the store's own (possibly virtual) clock when HeartbeatTime is
// nil; stamping it from a different clock domain than h.AdvanceClock drives
// makes the staleness cutoff unreachable on backends with real per-operation
// latency. See search_store.go's ClaimStale doc: "The staleness stamp and
// the staleness comparison use the same clock domain."
func newSearchJob(h Harness, tenantID spi.TenantID, id string) *spi.SearchJob {
	return &spi.SearchJob{
		ID:         id,
		TenantID:   tenantID,
		Status:     "RUNNING",
		ModelRef:   spi.ModelRef{EntityName: "m1", ModelVersion: "1"},
		CreateTime: h.Now().UTC(),
	}
}

func testASCreateAndGet(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, err := h.Factory.AsyncSearchStore(ctx)
	require.NoError(t, err)
	id := newID()
	job := newSearchJob(h, tid, id)
	require.NoError(t, as.CreateJob(ctx, job))
	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, id, got.ID)
	require.Equal(t, tid, got.TenantID)
}

// testASConditionVerbatim: SearchJob.Condition is opaque to the store, which
// returns it byte for byte as given. A condition is any JSON the engine
// admits: its operand can be a number beyond any database numeric type, and
// its spelling (key order, white space, a number's exponent, an escaped
// character) is the client's. A store that parses it into a JSON type of its
// own refuses such a number, or answers a condition other than the one given.
func testASConditionVerbatim(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, err := h.Factory.AsyncSearchStore(ctx)
	require.NoError(t, err)
	cond := `{"value": 1e2000000000, "operatorType":"LESS_THAN",  "jsonPath":"$.n", "type":"simple", "x":"\u00e9 \ud800"}`
	id := newID()
	job := newSearchJob(h, tid, id)
	job.Condition = []byte(cond)
	require.NoError(t, as.CreateJob(ctx, job))
	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, cond, string(got.Condition), "the stored condition is returned byte for byte")
}

func testASGetJobNotFound(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	as, _ := h.Factory.AsyncSearchStore(ctx)
	_, err := as.GetJob(ctx, newID()) // valid UUID, never written
	require.ErrorIs(t, err, spi.ErrNotFound)
}

func testASUpdateSucceeded(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	finish := h.Now().UTC()
	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "SUCCESSFUL", 42, "", finish, 100))
	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "SUCCESSFUL", got.Status)
	require.Equal(t, 42, got.ResultCount)
	require.Equal(t, int64(100), got.CalcTimeMs)
	require.NotNil(t, got.FinishTime)
}

func testASUpdateFailed(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "FAILED", 0, "boom", h.Now().UTC(), 10))
	got, _ := as.GetJob(ctx, id)
	require.Equal(t, "FAILED", got.Status)
	require.Equal(t, "boom", got.Error)
}

func testASResultsPagination(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	// Use UUID-based IDs to satisfy backends that store result IDs as timeuuids
	// (e.g. Cassandra). Short literals like "a","b","c" are not valid UUIDs.
	ids := []string{newID(), newID(), newID(), newID(), newID(), newID(), newID(), newID()}
	require.NoError(t, as.SaveResults(ctx, id, 1, slices.Values(ids)))

	page1, total, err := as.GetResultIDs(ctx, id, 0, 3)
	require.NoError(t, err)
	require.Equal(t, 8, total)
	require.Equal(t, ids[0:3], page1)

	page2, total, err := as.GetResultIDs(ctx, id, 3, 3)
	require.NoError(t, err)
	require.Equal(t, 8, total)
	require.Equal(t, ids[3:6], page2)
}

func testASCancel(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))

	ft := h.Now()
	require.NoError(t, as.Cancel(ctx, id, ft))
	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "CANCELLED", got.Status)
	require.NotNil(t, got.FinishTime)

	// Idempotent: re-cancelling a terminal job with a LATER time is a no-op
	// that must not overwrite the original finish time.
	later := ft.Add(1 * time.Hour)
	require.NoError(t, as.Cancel(ctx, id, later), "re-cancelling a terminal job is a no-op")
	got2, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, got2.FinishTime)
	require.True(t, got.FinishTime.Equal(*got2.FinishTime), "re-cancel must not overwrite the original finish time")
}

func testASCancelNotFound(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	as, _ := h.Factory.AsyncSearchStore(ctx)
	err := as.Cancel(ctx, newID(), h.Now()) // valid UUID, never written
	require.ErrorIs(t, err, spi.ErrNotFound)
}

func testASDeleteJob(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.DeleteJob(ctx, id))
	_, err := as.GetJob(ctx, id)
	require.ErrorIs(t, err, spi.ErrNotFound)
}

// The ReapExpired subtests place every timestamp hours apart, so that no
// clock skew or scheduling delay can move a job across the reaper's cutoff.
// A finish time is the CALLER's stamp (UpdateJobStatus and Cancel record the
// time they are given) while the reaper's cutoff comes from the store's own
// clock, and the two need not be the same clock domain: the postgres harness
// reads h.Now from the database while the store reads the host, and a DB
// clock a millisecond ahead of the host was enough to lose the old
// millisecond margin. The offsets bracket the TTL from both sides:
//
//	reapJobAge  = 1h   the reaped job finished this long before h.Now
//	survivalTTL = 2h   > reapJobAge: the job is not yet expired, must survive
//	reapTTL     = 1min < reapJobAge: the job is expired, must be reaped
//	freshJobAge = 1min the fresh job finished this long before h.Now
//	freshTTL    = 1h   > freshJobAge: not expired, must survive
//
// A store that drops the TTL on the floor (cutoff = now) reaps the fresh job
// and fails; one whose cutoff is off by an hour in either direction fails one
// of the brackets. The fresh job's age is a minute rather than zero because
// on a virtual-clock backend h.Now IS the store's cutoff clock, and a finish
// time equal to "now" would sit exactly on the boundary.
const (
	reapJobAge  = time.Hour
	survivalTTL = 2 * time.Hour
	reapTTL     = time.Minute
	freshJobAge = time.Minute
	freshTTL    = time.Hour
)

// backdatedJob is newSearchJob with CreateTime moved age (plus a minute of
// slack) into the past, so the job is unambiguously past any cutoff shorter
// than age. The reap subtests also stamp finish times age ago, and the slack
// keeps every such finish time after the job's own creation — a finish before
// creation is a shape no production caller produces, and one a backend is
// free to reject.
func backdatedJob(h Harness, tid spi.TenantID, id string, age time.Duration) *spi.SearchJob {
	job := newSearchJob(h, tid, id)
	job.CreateTime = job.CreateTime.Add(-age - time.Minute)
	return job
}

func testASReapExpired(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, backdatedJob(h, tid, id, reapJobAge)))
	// Move the job to a terminal state so ReapExpired considers it eligible.
	// Running jobs are intentionally skipped by the reaper (they may still
	// have live goroutines writing results).
	finishTime := h.Now().UTC().Add(-reapJobAge)
	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "SUCCESSFUL", 0, "", finishTime, 0))

	// Not expired under a TTL longer than its age: survives.
	_, err := as.ReapExpired(ctx, survivalTTL)
	require.NoError(t, err)
	_, err = as.GetJob(ctx, id)
	require.NoError(t, err, "a job finished within the TTL must not be reaped")

	// Expired under a TTL shorter than its age: reaped.
	n, err := as.ReapExpired(ctx, reapTTL)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 1)
	_, err = as.GetJob(ctx, id)
	require.ErrorIs(t, err, spi.ErrNotFound)
}

// testASReapExpiredCancelledIsReapable is the acceptance that a cancelled
// job — not just a SUCCESSFUL/FAILED one — is reapable, i.e. Cancel stamps a
// finish time on the transition it performs.
func testASReapExpiredCancelledIsReapable(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, backdatedJob(h, tid, id, reapJobAge)))
	require.NoError(t, as.Cancel(ctx, id, h.Now().UTC().Add(-reapJobAge)))

	n, err := as.ReapExpired(ctx, reapTTL)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 1)
	_, err = as.GetJob(ctx, id)
	require.ErrorIs(t, err, spi.ErrNotFound)
}

// testASReapExpiredFreshNotReaped is the other half of "deletes eligible
// expired jobs": a job that finished a minute ago is not expired under a
// one-hour TTL and must survive the reap, and a running job is not eligible
// at all, however old — this one was created an hour ago and has never
// finished.
func testASReapExpiredFreshNotReaped(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	fresh, running := newID(), newID()
	require.NoError(t, as.CreateJob(ctx, backdatedJob(h, tid, fresh, freshJobAge)))
	require.NoError(t, as.CreateJob(ctx, backdatedJob(h, tid, running, reapJobAge)))
	require.NoError(t, as.UpdateJobStatus(ctx, fresh, 1, "SUCCESSFUL", 0, "", h.Now().UTC().Add(-freshJobAge), 0))

	_, err := as.ReapExpired(ctx, freshTTL)
	require.NoError(t, err)
	_, err = as.GetJob(ctx, fresh)
	require.NoError(t, err, "a job finished within the TTL must not be reaped")
	_, err = as.GetJob(ctx, running)
	require.NoError(t, err, "a running job is never eligible, however old")
}

func testASTenantIsolation(t *testing.T, h Harness) {
	tA, tB := h.NewTenant(), h.NewTenant()
	id := newID()
	asA, _ := h.Factory.AsyncSearchStore(tenantContext(tA))
	asB, _ := h.Factory.AsyncSearchStore(tenantContext(tB))
	require.NoError(t, asA.CreateJob(tenantContext(tA), newSearchJob(h, tA, id)))
	_, err := asB.GetJob(tenantContext(tB), id)
	require.ErrorIs(t, err, spi.ErrNotFound)
}

// findClaimed returns the job with the given ID from a ClaimStale batch, or
// nil if absent. ClaimStale is cross-tenant (search_store.go:121-129) and the
// conformance suite shares one backend across every subtest in the run, so a
// batch may legitimately include stale RUNNING jobs left behind by earlier,
// unrelated subtests. Claim/* tests must look up their own job by ID rather
// than assert an exact batch length or contents.
func findClaimed(batch []*spi.SearchJob, id string) *spi.SearchJob {
	for _, j := range batch {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func testASEpochInitialisedToOne(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	job := newSearchJob(h, tid, id)
	job.Epoch = 42 // CreateJob must ignore this and persist 1 regardless.
	require.NoError(t, as.CreateJob(ctx, job))
	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, int64(1), got.Epoch)
}

func testASEpochFencedWrites(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))

	// The job's real epoch is 1; every write below is stamped with epoch 2
	// (never claimed) and must be fenced off.
	err := as.UpdateJobStatus(ctx, id, 2, "SUCCESSFUL", 1, "", h.Now(), 5)
	require.ErrorIs(t, err, spi.ErrStaleClaim)

	err = as.Heartbeat(ctx, id, 2)
	require.ErrorIs(t, err, spi.ErrStaleClaim)

	err = as.SaveResults(ctx, id, 2, slices.Values([]string{newID()}))
	require.ErrorIs(t, err, spi.ErrStaleClaim)

	// A fenced write must not partially apply: the job stays RUNNING at
	// epoch 1 with no results persisted.
	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "RUNNING", got.Status, "a fenced UpdateJobStatus must not change status")
	require.Equal(t, int64(1), got.Epoch, "a fenced write must not touch Epoch")
	_, total, err := as.GetResultIDs(ctx, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, 0, total, "a fenced SaveResults must not persist any ids")
}

func testASTerminalWriteOnce(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "SUCCESSFUL", 5, "", h.Now(), 10))

	err := as.UpdateJobStatus(ctx, id, 1, "FAILED", 0, "boom", h.Now(), 5)
	require.ErrorIs(t, err, spi.ErrAlreadyTerminal)

	err = as.Heartbeat(ctx, id, 1)
	require.ErrorIs(t, err, spi.ErrAlreadyTerminal)

	err = as.SaveResults(ctx, id, 1, slices.Values([]string{newID()}))
	require.ErrorIs(t, err, spi.ErrAlreadyTerminal)

	// Cancel is the sole idempotent-nil exception: it must not error, and
	// must not overwrite the terminal status already recorded.
	require.NoError(t, as.Cancel(ctx, id, h.Now()))

	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "SUCCESSFUL", got.Status, "terminal status must not be overwritten by later writes, including Cancel")
	require.Equal(t, 5, got.ResultCount, "rejected writes must not overwrite fields set by the original terminal transition")
}

// Staleness is judged on the store's physical clock, from the HeartbeatTime
// that CreateJob stamps. A heartbeat is stamped from that clock and cannot be
// backdated, so a test that needs a stale job lets the clock run past a short
// window with AdvanceClock: delay only makes the job staler, so that
// direction cannot lose to load. A test that needs a job to stay fresh
// claims with claimStaleAfter, a minute of slack no scheduling delay between
// two calls closes. On postgres every stamp and every comparison is the
// database's own clock, and AdvanceClock is capped well under a second, which
// is why the stale window stays short.
const (
	claimStaleAfter = time.Minute
	claimShortStale = 20 * time.Millisecond
	// claimAdvance is how far a test advances the clock to pass
	// claimShortStale.
	claimAdvance = 3 * claimShortStale
)

func testASClaimStaleClaimed(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.Heartbeat(ctx, id, 1))
	before, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, before.HeartbeatTime, "Heartbeat must stamp HeartbeatTime")

	// The heartbeat goes stale by the clock advancing past a short window.
	// Delay only makes it staler, so this direction cannot lose to load.
	// This is the one sweep that keeps a fine-grained staleAfter: it pins
	// that a heartbeat, not only a CreateTime, is what goes stale, and that
	// staleAfter is honoured at millisecond granularity.
	staleAfter := 10 * time.Millisecond
	h.AdvanceClock(2 * staleAfter)

	claimed, err := as.ClaimStale(ctx, staleAfter, 1000)
	require.NoError(t, err)
	job := findClaimed(claimed, id)
	require.NotNil(t, job, "ClaimStale must return the stale job")
	require.Equal(t, int64(2), job.Epoch, "claiming must bump Epoch")
	require.NotNil(t, job.HeartbeatTime, "claiming must stamp a heartbeat")

	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, int64(2), got.Epoch, "the epoch bump must be persisted, not just reflected in the return value")
	require.NotNil(t, got.HeartbeatTime)
	require.True(t, got.HeartbeatTime.After(*before.HeartbeatTime),
		"claiming must refresh the persisted HeartbeatTime past the one it found stale")
	// That a refreshed heartbeat keeps the job out of the next sweep is
	// Claim/ConcurrentDisjoint's assertion, against an hour-old job where
	// a missing refresh would show.
}

// A heartbeat is what keeps a job out of the sweep. The clock runs 600 ms,
// the job heartbeats, 10 ms more pass, and the claim uses a 400 ms window: a
// store whose Heartbeat does nothing sees a job 610 ms old and claims it; a
// correct one sees a job 10 ms past its heartbeat. The margin on the fresh
// side is 390 ms.
func testASClaimFreshNotClaimed(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	for range 12 {
		h.AdvanceClock(50 * time.Millisecond)
	}
	require.NoError(t, as.Heartbeat(ctx, id, 1))
	h.AdvanceClock(10 * time.Millisecond)

	claimed, err := as.ClaimStale(ctx, 400*time.Millisecond, 1000)
	require.NoError(t, err)
	require.Nil(t, findClaimed(claimed, id), "a job heartbeated within staleAfter must not be claimed")
}

// testASClaimHeartbeatStampedAtCreate pins that CreateJob stamps
// HeartbeatTime from the store's physical clock, ignoring the input's value
// and CreateTime, and that staleness is measured from that stamp alone: a
// job whose engine-supplied CreateTime is long past is not claimed until the
// store's clock has run past staleAfter.
func testASClaimHeartbeatStampedAtCreate(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	job := newSearchJob(h, tid, id)
	job.CreateTime = job.CreateTime.Add(-365 * 24 * time.Hour)
	inputBeat := job.CreateTime.Add(-time.Hour)
	job.HeartbeatTime = &inputBeat
	require.NoError(t, as.CreateJob(ctx, job))

	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, got.HeartbeatTime, "CreateJob must stamp HeartbeatTime")
	require.True(t, got.HeartbeatTime.After(inputBeat.Add(24*time.Hour)),
		"the stamp is the store's clock, not the input job's HeartbeatTime or CreateTime")

	claimed, err := as.ClaimStale(ctx, claimStaleAfter, 1000)
	require.NoError(t, err)
	require.Nil(t, findClaimed(claimed, id),
		"a new job is not stale, whatever its CreateTime: staleness is measured from the heartbeat stamped at create")

	h.AdvanceClock(claimAdvance)
	claimed, err = as.ClaimStale(ctx, claimShortStale, 1000)
	require.NoError(t, err)
	require.NotNil(t, findClaimed(claimed, id), "once the store's clock passes staleAfter the job is claimed")
}

func testASClaimConcurrentDisjoint(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	ids := []string{newID(), newID(), newID()}
	for _, id := range ids {
		require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	}

	// Two sequential claims stand in for concurrent claimers: since claiming
	// bumps Epoch and refreshes HeartbeatTime, the second call must not
	// re-take anything the first call already took. The second call keeps
	// the minute of slack, so the refresh itself is asserted on the stored
	// HeartbeatTime, which the claim must move past the stamp it found stale.
	before := map[string]time.Time{}
	for _, id := range ids {
		j, err := as.GetJob(ctx, id)
		require.NoError(t, err)
		require.NotNil(t, j.HeartbeatTime)
		before[id] = *j.HeartbeatTime
	}
	h.AdvanceClock(claimAdvance)
	first, err := as.ClaimStale(ctx, claimShortStale, 1000)
	require.NoError(t, err)
	for _, id := range ids {
		require.NotNil(t, findClaimed(first, id), "first claim must pick up job %s", id)
		j, err := as.GetJob(ctx, id)
		require.NoError(t, err)
		require.True(t, j.HeartbeatTime.After(before[id]), "claiming job %s must refresh its heartbeat", id)
	}

	second, err := as.ClaimStale(ctx, claimStaleAfter, 1000)
	require.NoError(t, err)
	for _, id := range ids {
		require.Nil(t, findClaimed(second, id), "second claim must not re-take job %s the first claim already took", id)
	}
}

func testASClaimTerminalNeverClaimed(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "SUCCESSFUL", 0, "", h.Now(), 0))

	// Arbitrarily stale, to rule out any staleAfter/limit edge case masking
	// a store that claims terminal jobs.
	h.AdvanceClock(365 * 24 * time.Hour)

	claimed, err := as.ClaimStale(ctx, 10*time.Millisecond, 1000)
	require.NoError(t, err)
	require.Nil(t, findClaimed(claimed, id), "a terminal job must never be claimed regardless of staleness")
}

func testASClearResultsIdempotent(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	ids := []string{newID(), newID(), newID()}
	require.NoError(t, as.SaveResults(ctx, id, 1, slices.Values(ids)))

	require.NoError(t, as.ClearResults(ctx, id, 1))
	_, total, err := as.GetResultIDs(ctx, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, 0, total, "ClearResults must delete the persisted result ids")

	require.NoError(t, as.ClearResults(ctx, id, 1), "ClearResults on an already-cleared job must be idempotent")
}

// testASClearResultsFenced: a clear is fenced like Heartbeat and Release. A
// clear from a superseded epoch — a late clear from the executor the job was
// reclaimed from — must delete nothing, or it would wipe the rows the current
// epoch has saved. A terminal job's results are its answer and are never
// cleared.
func testASClearResultsFenced(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)

	require.ErrorIs(t, as.ClearResults(ctx, newID(), 1), spi.ErrNotFound, "clear of a missing job")

	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	h.AdvanceClock(claimAdvance)
	claimed, err := as.ClaimStale(ctx, claimShortStale, 1000)
	require.NoError(t, err)
	job := findClaimed(claimed, id)
	require.NotNil(t, job, "job must be claimed to advance its epoch for this scenario")
	require.Equal(t, int64(2), job.Epoch)

	ids := []string{newID(), newID(), newID()}
	require.NoError(t, as.SaveResults(ctx, id, 2, slices.Values(ids)))

	require.ErrorIs(t, as.ClearResults(ctx, id, 1), spi.ErrStaleClaim, "clear from the superseded epoch")
	_, total, err := as.GetResultIDs(ctx, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, len(ids), total, "a clear from the superseded epoch must delete nothing")

	require.NoError(t, as.ClearResults(ctx, id, 2), "clear at the current epoch")
	_, total, err = as.GetResultIDs(ctx, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, 0, total, "a clear at the current epoch deletes the results")

	done := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, done)))
	require.NoError(t, as.SaveResults(ctx, done, 1, slices.Values(ids)))
	require.NoError(t, as.UpdateJobStatus(ctx, done, 1, "SUCCESSFUL", len(ids), "", h.Now(), 0))
	require.ErrorIs(t, as.ClearResults(ctx, done, 1), spi.ErrAlreadyTerminal, "clear of a terminal job")
	_, total, err = as.GetResultIDs(ctx, done, 0, 10)
	require.NoError(t, err)
	require.Equal(t, len(ids), total, "a terminal job's results must survive a refused clear")
}

// testASClearResultsTenantScoped: a job id is unique only within its tenant.
// A clear in one tenant deletes that tenant's rows and never the rows another
// tenant saved under the same job id.
func testASClearResultsTenantScoped(t *testing.T, h Harness) {
	tA, tB := h.NewTenant(), h.NewTenant()
	ctxA, ctxB := tenantContext(tA), tenantContext(tB)
	asA, err := h.Factory.AsyncSearchStore(ctxA)
	require.NoError(t, err)
	asB, err := h.Factory.AsyncSearchStore(ctxB)
	require.NoError(t, err)

	id := newID()
	require.NoError(t, asA.CreateJob(ctxA, newSearchJob(h, tA, id)))
	require.NoError(t, asB.CreateJob(ctxB, newSearchJob(h, tB, id)))
	idsA := []string{newID(), newID()}
	idsB := []string{newID(), newID(), newID()}
	require.NoError(t, asA.SaveResults(ctxA, id, 1, slices.Values(idsA)))
	require.NoError(t, asB.SaveResults(ctxB, id, 1, slices.Values(idsB)))

	require.NoError(t, asA.ClearResults(ctxA, id, 1), "clear in tenant A at its current epoch")

	_, total, err := asA.GetResultIDs(ctxA, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, 0, total, "tenant A's clear deletes tenant A's rows")
	page, total, err := asB.GetResultIDs(ctxB, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, len(idsB), total, "tenant A's clear must not delete tenant B's rows under the same job id")
	require.Equal(t, idsB, page)
}

// testASSaveResultsChunkSeqContinuity guards against a store that keys
// result rows by (jobID, seq) without accounting for the epoch: reclaiming a
// job and clearing its prior results must leave no trace of the epoch-1
// write for a subsequent epoch-2 write to collide or interleave with.
func testASSaveResultsChunkSeqContinuity(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))

	firstIDs := []string{newID(), newID(), newID()}
	require.NoError(t, as.SaveResults(ctx, id, 1, slices.Values(firstIDs)))

	h.AdvanceClock(claimAdvance)
	claimed, err := as.ClaimStale(ctx, claimShortStale, 1000)
	require.NoError(t, err)
	job := findClaimed(claimed, id)
	require.NotNil(t, job, "job must be claimed to advance its epoch for this scenario")
	require.Equal(t, int64(2), job.Epoch)

	require.NoError(t, as.ClearResults(ctx, id, 2))

	secondIDs := []string{newID(), newID(), newID(), newID()}
	require.NoError(t, as.SaveResults(ctx, id, 2, slices.Values(secondIDs)))

	page, total, err := as.GetResultIDs(ctx, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, len(secondIDs), total, "epoch-1 rows must not resurrect after ClearResults")
	require.Equal(t, secondIDs, page, "second save's ids must page back in second-save order, uncontaminated by the epoch-1 write")
}

// testASSaveResultsCtxCancelObserved verifies SaveResults observes ctx
// cancellation mid-stream (its doc comment: "The store observes ctx
// cancellation") rather than draining the caller's iter.Seq to completion.
// The sequence itself triggers the cancellation deterministically — no
// sleeps, no goroutines racing a timer — by calling cancel() a few items in,
// then continuing to yield far more items than any backend's internal
// chunk-flush boundary (the largest currently in this SPI's plugins is in
// the low thousands): a conformant backend must stop pulling from the
// sequence well short of the full count and return a ctx-derived error; a
// backend that ignores ctx and drains the whole sequence would return nil
// and a pulled count equal to total, failing both assertions below.
func testASSaveResultsCtxCancelObserved(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, err := h.Factory.AsyncSearchStore(ctx)
	require.NoError(t, err)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))

	cancelCtx, cancel := context.WithCancel(ctx)

	const total = 5000
	const cancelAfter = 2 // trigger cancellation a few items into the stream
	pulled := 0
	seq := func(yield func(string) bool) {
		for i := 0; i < total; i++ {
			pulled++
			if i == cancelAfter {
				cancel()
			}
			if !yield(newID()) {
				return
			}
		}
	}

	err = as.SaveResults(cancelCtx, id, 1, seq)
	require.Error(t, err, "SaveResults must return an error once ctx is cancelled mid-stream")
	require.ErrorIs(t, err, context.Canceled, "the returned error must be ctx-derived (wrap context.Canceled)")
	require.Less(t, pulled, total,
		"SaveResults must stop consuming the sequence once cancellation is observed, not drain it to completion (pulled %d of %d)", pulled, total)
}

// testASSaveResultsEmptySequenceFences pins that the epoch/terminal fence is a
// property of the CALL, not of the rows it happens to carry: SaveResults with a
// sequence that yields nothing must answer exactly as a non-empty one does.
//
// A search matching zero rows is an ordinary outcome, not an edge case, so this
// is the shape a reclaimed executor most often reaches the store in. A backend
// that short-circuits on "nothing to write" and returns nil skips the very
// check that tells that executor it has been fenced off — and does so silently,
// where a non-empty save would have reported ErrStaleClaim. The loser then
// proceeds to call UpdateJobStatus believing its (empty) result set was
// accepted.
//
// All four outcomes are covered against an empty sequence: the positive control
// (a live claim succeeds and persists nothing), plus each of the three refusals
// SaveResults documents — ErrStaleClaim, ErrAlreadyTerminal, ErrNotFound.
func testASSaveResultsEmptySequenceFences(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, err := h.Factory.AsyncSearchStore(ctx)
	require.NoError(t, err)

	// An iter.Seq that yields nothing — the sequence a search matching zero
	// entities produces.
	empty := func(yield func(string) bool) {}

	// Missing job: a valid UUID that was never written.
	err = as.SaveResults(ctx, newID(), 1, empty)
	require.ErrorIs(t, err, spi.ErrNotFound,
		"SaveResults against a missing job must return ErrNotFound even when the sequence is empty")

	// Positive control: a live claim at the current epoch succeeds, and
	// persists nothing. Its writes complete before the sweep below, so the
	// job is still at epoch 1 when SaveResults runs against it.
	liveID := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, liveID)))
	require.NoError(t, as.SaveResults(ctx, liveID, 1, empty),
		"an empty sequence under a live claim is a successful no-op, not an error")
	_, total, err := as.GetResultIDs(ctx, liveID, 0, 10)
	require.NoError(t, err)
	require.Equal(t, 0, total, "an empty sequence must persist no result ids")

	// Stale epoch: ClaimStale bumps the job to epoch 2, so the original
	// executor's epoch-1 write must be fenced.
	staleID := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, staleID)))
	h.AdvanceClock(claimAdvance)
	claimed, err := as.ClaimStale(ctx, claimShortStale, 1000)
	require.NoError(t, err)
	job := findClaimed(claimed, staleID)
	require.NotNil(t, job, "the job must be reclaimed to advance its epoch for this scenario")
	require.Equal(t, int64(2), job.Epoch)

	err = as.SaveResults(ctx, staleID, 1, empty)
	require.ErrorIs(t, err, spi.ErrStaleClaim,
		"SaveResults at a superseded epoch must be fenced with ErrStaleClaim even when the sequence is empty")

	// Terminal job: write-once applies to an empty save too.
	terminalID := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, terminalID)))
	require.NoError(t, as.UpdateJobStatus(ctx, terminalID, 1, "SUCCESSFUL", 0, "", h.Now(), 0))

	err = as.SaveResults(ctx, terminalID, 1, empty)
	require.ErrorIs(t, err, spi.ErrAlreadyTerminal,
		"SaveResults against a terminal job must return ErrAlreadyTerminal even when the sequence is empty")
}

func testASGetResultIDsDegenerateInputs(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))

	require.NotPanics(t, func() {
		_, _, err := as.GetResultIDs(ctx, id, -1, 10)
		require.Error(t, err, "offset -1 must be rejected, not silently clamped")
	})
	require.NotPanics(t, func() {
		_, _, err := as.GetResultIDs(ctx, id, 0, 0)
		require.Error(t, err, "limit 0 must be rejected")
	})
	require.NotPanics(t, func() {
		_, _, err := as.GetResultIDs(ctx, id, 0, -1)
		require.Error(t, err, "limit -1 must be rejected")
	})
}

func testASGetResultIDsNonTerminalPartial(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	ids := []string{newID(), newID(), newID(), newID(), newID()}
	require.NoError(t, as.SaveResults(ctx, id, 1, slices.Values(ids)))

	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "RUNNING", got.Status, "job must still be RUNNING for this to exercise the partial-read path")

	page, total, err := as.GetResultIDs(ctx, id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, 5, total)
	require.Equal(t, ids, page)
}

func testASUpdateStatusMissingIsNotFound(t *testing.T, h Harness) {
	ctx := tenantContext(h.NewTenant())
	as, _ := h.Factory.AsyncSearchStore(ctx)
	err := as.UpdateJobStatus(ctx, newID(), 1, "SUCCESSFUL", 0, "", h.Now(), 0) // valid UUID, never written
	require.ErrorIs(t, err, spi.ErrNotFound)
}

func testASUpdateStatusZeroFinishTimeAbsent(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "FAILED", 0, "boom", time.Time{}, 0))

	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Nil(t, got.FinishTime, "a zero finishTime must be stored as absent, not persisted as a real zero-value timestamp")
}

func testASHeartbeatSemantics(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)

	err := as.Heartbeat(ctx, newID(), 1) // valid UUID, never written
	require.ErrorIs(t, err, spi.ErrNotFound, "heartbeat against a missing job")

	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	err = as.Heartbeat(ctx, id, 2) // real epoch is 1
	require.ErrorIs(t, err, spi.ErrStaleClaim, "heartbeat with the wrong epoch")

	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "SUCCESSFUL", 0, "", h.Now(), 0))
	err = as.Heartbeat(ctx, id, 1)
	require.ErrorIs(t, err, spi.ErrAlreadyTerminal, "heartbeat against a terminal job")
}

func testASReleaseImmediatelyClaimable(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.Release(ctx, id, 1))

	// staleAfter of an hour: only the released mark, not age, can make this
	// claimable (its CreateTime is "now" from h.Now). limit 1000 + findClaimed
	// because the suite is cross-tenant and earlier subtests leave stale rows.
	claimed, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	job := findClaimed(claimed, id)
	require.NotNil(t, job, "a released job must be claimable regardless of staleAfter")
	require.Equal(t, int64(2), job.Epoch, "claiming a released job still bumps Epoch")
	require.Equal(t, int64(0), job.StaleClaims, "claiming a RELEASED job must not count as a stale claim")
	require.Equal(t, "RUNNING", job.Status)

	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, int64(2), got.Epoch)
	require.Equal(t, int64(0), got.StaleClaims)
}

func testASReleaseSemantics(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)

	require.ErrorIs(t, as.Release(ctx, newID(), 1), spi.ErrNotFound, "release of a missing job")

	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.ErrorIs(t, as.Release(ctx, id, 2), spi.ErrStaleClaim, "release with the wrong epoch")
	// A failed release must not mark the job: an hour-later stale sweep with a
	// long staleAfter still claims nothing off THIS fresh job.
	claimed, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	require.Nil(t, findClaimed(claimed, id), "a rejected release must not leave the job marked released")

	require.NoError(t, as.UpdateJobStatus(ctx, id, 1, "SUCCESSFUL", 0, "", h.Now(), 0))
	require.ErrorIs(t, as.Release(ctx, id, 1), spi.ErrAlreadyTerminal, "release of a terminal job")
}

func testASReleaseIdempotent(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.Release(ctx, id, 1))
	require.NoError(t, as.Release(ctx, id, 1), "release is idempotent at the same epoch")

	claimed, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	require.NotNil(t, findClaimed(claimed, id), "two releases still yield exactly one claimable job")
	// The job was claimed once (epoch 2); a second claim finds nothing new.
	again, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	require.Nil(t, findClaimed(again, id), "a claimed job is no longer released")
}

func testASReleaseHeartbeatNoResurrect(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.Release(ctx, id, 1))
	// A stray heartbeat from the departing executor at the same epoch must
	// not clear the released mark.
	require.NoError(t, as.Heartbeat(ctx, id, 1))
	claimed, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	require.NotNil(t, findClaimed(claimed, id), "a heartbeat must not resurrect a released job")
}

func testASReleaseClaimClearsMark(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.Release(ctx, id, 1))
	claimed, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	require.NotNil(t, findClaimed(claimed, id))
	// The new claimant heartbeats at epoch 2; the released mark is gone, so a
	// fresh long-staleAfter sweep no longer takes it.
	require.NoError(t, as.Heartbeat(ctx, id, 2))
	again, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	require.Nil(t, findClaimed(again, id), "claiming must clear the released mark")
}

func testASReleaseClaimNotCounted(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.Release(ctx, id, 1))
	claimed, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	job := findClaimed(claimed, id)
	require.NotNil(t, job)
	require.Equal(t, int64(0), job.StaleClaims, "a release-then-claim must not count")

	// Now let it go stale as-of the store clock and claim by staleness. Use a
	// small window (like Claim/StaleClaimed): the heartbeat the prior claim
	// stamped is the store's live clock and cannot be backdated, so postgres
	// (no virtual clock, AdvanceClock sleeps) must actually let it elapse —
	// keep that sub-second.
	const reStale = 40 * time.Millisecond
	h.AdvanceClock(2 * reStale)
	staled, err := as.ClaimStale(ctx, reStale, 1000)
	require.NoError(t, err)
	after := findClaimed(staled, id)
	require.NotNil(t, after, "the job (epoch 2, heartbeated by the prior claim then aged) must go stale")
	require.Equal(t, int64(1), after.StaleClaims, "a staleness claim increments StaleClaims")
}

func testASClaimStaleClaimCounted(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))

	h.AdvanceClock(claimAdvance)
	claimed, err := as.ClaimStale(ctx, claimShortStale, 1000)
	require.NoError(t, err)
	job := findClaimed(claimed, id)
	require.NotNil(t, job)
	require.Equal(t, int64(1), job.StaleClaims, "first staleness claim sets StaleClaims to 1")
	got, err := as.GetJob(ctx, id)
	require.NoError(t, err)
	require.Equal(t, int64(1), got.StaleClaims, "the increment is persisted")

	// Age it again (the claim refreshed the heartbeat) and re-claim. Small
	// window (see Claim/StaleClaimed): the refreshed heartbeat is the store's
	// live clock, not backdatable, so keep the elapse sub-second for postgres.
	const reStale = 40 * time.Millisecond
	h.AdvanceClock(2 * reStale)
	again, err := as.ClaimStale(ctx, reStale, 1000)
	require.NoError(t, err)
	job2 := findClaimed(again, id)
	require.NotNil(t, job2)
	require.Equal(t, int64(2), job2.StaleClaims, "a second staleness claim makes it 2")

	// CreateJob ignores an input StaleClaims.
	id2 := newID()
	seed := newSearchJob(h, tid, id2)
	seed.StaleClaims = 7
	require.NoError(t, as.CreateJob(ctx, seed))
	got2, err := as.GetJob(ctx, id2)
	require.NoError(t, err)
	require.Equal(t, int64(0), got2.StaleClaims, "CreateJob persists StaleClaims as 0")
}

func testASClaimReleasedNotTerminal(t *testing.T, h Harness) {
	tid := h.NewTenant()
	ctx := tenantContext(tid)
	as, _ := h.Factory.AsyncSearchStore(ctx)
	id := newID()
	require.NoError(t, as.CreateJob(ctx, newSearchJob(h, tid, id)))
	require.NoError(t, as.Release(ctx, id, 1))
	// Cancel wins over the released mark: a terminal job is never claimed.
	require.NoError(t, as.Cancel(ctx, id, h.Now()))
	claimed, err := as.ClaimStale(ctx, time.Hour, 1000)
	require.NoError(t, err)
	require.Nil(t, findClaimed(claimed, id), "a released-then-cancelled job must never be claimed")
}
