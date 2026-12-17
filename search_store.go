package spi

import (
	"context"
	"encoding/json"
	"iter"
	"time"
)

// SearchJob represents the persistent state of an async search operation.
type SearchJob struct {
	ID       string
	TenantID TenantID
	Status   string // RUNNING, SUCCESSFUL, FAILED, CANCELLED
	ModelRef ModelRef

	// Condition is the client's predicate in the DOMAIN wire syntax
	// ([predicate.Condition] as JSON), deliberately NOT translated to a
	// [Filter]. It is the one plugin-facing field that carries domain syntax;
	// every other predicate surface here (EntityStore.Search,
	// EntityStore.Iterate, GroupedAggregate) takes a Filter.
	//
	// It is OPAQUE to every store: persist it and return it byte for byte,
	// without parsing it into a JSON type of the store's own, which could
	// refuse a number beyond its range or respell one. The
	// engine reads it back and translates it itself. A store the engine
	// executes never reads it; a [SelfExecutingSearchStore] passes it, with
	// SearchOpts, to [AsyncSearchRunner.PrepareJob] and runs the filter and
	// order that returns. No store parses, translates or evaluates it.
	//
	// The shape is settled. Carrying a translated Filter here instead was
	// considered and rejected: a job runs on the schema its node holds when
	// it runs, which can be newer than the one at submission, so the engine
	// translates when the job runs, not when it is submitted.
	Condition json.RawMessage

	PointInTime time.Time
	SearchOpts  json.RawMessage
	ResultCount int
	Error       string
	CreateTime  time.Time

	// FinishTime is nil while the job is RUNNING. On a terminal job it is
	// the instant its terminal write was given (UpdateJobStatus or Cancel),
	// and it does not change once the job is terminal. The engine gives one
	// on every terminal write, and a SelfExecutingSearchStore sets one on
	// every terminal job it reports. The engine refuses to serve a terminal
	// job without one: the job's expiration (FinishTime plus the snapshot
	// TTL, see ReapExpired) is then undefined.
	FinishTime *time.Time
	CalcTimeMs int64

	// HeartbeatTime is the last liveness stamp from the owning executor.
	// CreateJob stamps it from the store's physical clock, ignoring any
	// value on the input job, so it is never nil on a job read after
	// CreateJob. It is a liveness stamp, not a business time: CreateTime,
	// which the engine supplies, takes no part in staleness.
	HeartbeatTime *time.Time

	// Epoch is the claim/attempt counter. CreateJob persists 1 regardless
	// of the value set on the input job; ClaimStale increments it on each
	// successful claim. Callers fence writes (UpdateJobStatus, SaveResults,
	// Heartbeat) against the Epoch they were claimed with.
	Epoch int64

	// StaleClaims counts how many times ClaimStale took this job because
	// its heartbeat went stale — an executor lost without releasing. A
	// claim of a released job (see Release) does NOT count. CreateJob
	// persists 0 regardless of the value on the input job; ClaimStale
	// increments it, atomically with the claim, only for a staleness claim.
	// The engine's attempt cap bounds this counter, not Epoch, so a graceful
	// handoff (Release then claim) never advances a job toward being failed.
	StaleClaims int64
}

// SelfExecutingSearchStore is implemented by an AsyncSearchStore whose
// CreateJob also starts the job's execution and persists its results itself,
// for example across shards on several nodes. The engine detects it with a
// type assertion and runs no executor of its own for its jobs: it does not
// call SaveResults, UpdateJobStatus, Heartbeat, ClaimStale, ClearResults or
// Release on it, and such a store may refuse or no-op them.
//
// A store the engine executes does NOT implement it: its CreateJob only
// persists the job, and the engine runs the search.
//
// # Obligation
//
// The engine's rules for a job hold on every store: its condition is held to
// the tenant's current model and translated, its order is the client's
// orderBy, and its failure is worded by the engine. A self-executing store
// keeps only the scan: where its shards run, how they read rows, and how it
// persists results. It meets the engine's rules through the
// [AsyncSearchRunner] it is given with [WithAsyncSearchRunner]:
//
//   - Take the filter, the prepared filter and the order only from
//     [AsyncSearchRunner.PrepareJob]. Re-check every candidate row with the
//     prepared filter ([PreparedFilter.Match]), and order the results by the
//     returned specs ([LessByOrder] within a shard, [MergeOrdered] across
//     shards). Ship no condition parser, evaluator or comparator of its own:
//     a second implementation answers the same query differently from every
//     other backend.
//   - Record a failed job's reason only from [AsyncSearchRunner.FailureReason],
//     for every failure: a refusal from PrepareJob, a panic the store recovers
//     (wrapped in [ErrRecoveredPanic]), a time limit of its own (wrapped in
//     [ErrSearchCeilingExceeded]), a result-count limit (wrapped in
//     [ErrSearchResultLimitExceeded]), a storage outage (wrapped in
//     [ErrStorageUnavailable]), and any other error. No text of the store's
//     own is recorded as a reason.
//   - A cancelled job or a revoked shard is not a failure. When the job's or
//     the shard's context has ended, end the shard on the cancel or revoke
//     path and do not call FailureReason.
//   - Serve one reason per failed job: the reason recorded by the failed
//     shard with the lowest shard id. Each shard calls FailureReason once,
//     for its own failure.
//   - Take no job before the factory's Start (see [Startable]): the engine
//     makes the runner ready before it calls Start.
//   - Given no runner, refuse to create a job: CreateJob returns an error and
//     persists nothing.
//
// Each shard calls PrepareJob on its own node, so it prepares on that node's
// read of the model.
//
// The conformance suite spitest.SelfExecutingSearchConformance checks these
// rules with a stub runner, except the rule on Start, which it does not
// check.
type SelfExecutingSearchStore interface {
	AsyncSearchStore

	// UsesAsyncSearchRunner states that the store meets the obligation above:
	// it prepares every job and words every failure through the
	// [AsyncSearchRunner] it was given. It is the anchor of that obligation,
	// so a store written before the runner existed does not satisfy this
	// interface, and the engine runs its jobs itself instead.
	UsesAsyncSearchRunner()
}

// AsyncSearchRunner is the engine's part of an async job that a
// [SelfExecutingSearchStore] runs: preparing the job and wording its failure,
// so that every backend refuses, translates, orders and words a failure
// alike. The engine gives it to the store factory with [WithAsyncSearchRunner].
// It is safe for concurrent use.
type AsyncSearchRunner interface {
	// PrepareJob prepares a job for its scan, from the job's tenant, model,
	// Condition and SearchOpts as the job record holds them. It holds the
	// condition to the tenant's current model, as the engine holds a job it
	// runs itself, translates it and prepares it, and decodes the order.
	//
	// It reads only the given tenant's model. A refusal is an error to give
	// to FailureReason, as is every other error it returns.
	PrepareJob(ctx context.Context, tenant TenantID, model ModelRef, condition, searchOpts json.RawMessage) (PreparedJob, error)

	// FailureReason returns the reason to record for a job that failed with
	// err, and logs the failure once per call. The reason holds only the
	// engine's text. The engine recognises an error of its own, and a
	// store's condition only through a sentinel: [ErrSearchCeilingExceeded]
	// (the ceiling text), [ErrSearchResultLimitExceeded] (SEARCH_RESULT_LIMIT),
	// [ErrStorageUnavailable] (STORAGE_UNAVAILABLE) and [ErrRecoveredPanic]
	// (a server error with a ticket). Any other error is recorded as a server
	// error with a ticket. A store's text reaches the log only.
	FailureReason(ctx context.Context, jobID string, err error) string
}

// PreparedJob is a job ready for its scan, as [AsyncSearchRunner.PrepareJob]
// returns it.
type PreparedJob struct {
	// Filter is the job's condition, translated. A store may push it down to
	// narrow the rows it reads; every row it reads is still re-checked with
	// Prepared.
	Filter Filter

	// Prepared is Filter prepared, the check every candidate row passes.
	Prepared PreparedFilter

	// OrderBy is the order of the job's results. It is never empty.
	OrderBy []OrderSpec
}

// AsyncSearchStore provides persistence for async search jobs and their
// results.
//
// Terminal statuses (SUCCESSFUL/FAILED/CANCELLED) are write-once: once a job
// reaches one, UpdateJobStatus, Heartbeat, and SaveResults against it return
// ErrAlreadyTerminal (SaveResults checks this at least at chunk boundaries).
// Cancel is the sole idempotent-nil exception — cancelling an already-terminal
// job returns nil and leaves it unchanged. ClaimStale never claims a terminal
// job.
//
// Epoch fencing: UpdateJobStatus, SaveResults, Heartbeat, Release, and
// ClearResults each take the epoch the caller was claimed under and MUST
// refuse a call whose epoch does not match the job's current Epoch with
// ErrStaleClaim — this is how a reclaimed job fences off writes from the
// executor it was taken from.
//
// Retention: a store removes a job only on DeleteJob or ReapExpired, so a
// terminal job stays readable until at least its FinishTime plus the ttl
// ReapExpired is given. The engine refuses every read of a terminal job from
// that instant on, so a store need not remove it at once.
type AsyncSearchStore interface {
	// CreateJob persists a new job row. Epoch is always persisted as 1,
	// regardless of the value set on job.Epoch by the caller, and
	// HeartbeatTime is always stamped from the store's physical clock,
	// regardless of the value set on job.HeartbeatTime. A store given a
	// business clock (WithClock) still stamps it from its physical clock.
	CreateJob(ctx context.Context, job *SearchJob) error

	GetJob(ctx context.Context, jobID string) (*SearchJob, error)

	// UpdateJobStatus fences on epoch (ErrStaleClaim on mismatch) and refuses
	// a terminal job (ErrAlreadyTerminal). Against a missing job it returns
	// ErrNotFound. A zero finishTime is stored as absent (NULL/nil); the
	// engine never passes one for a terminal status.
	UpdateJobStatus(ctx context.Context, jobID string, epoch int64, status string, resultCount int, errMsg string, finishTime time.Time, calcTimeMs int64) error

	// SaveResults streams entityIDs into the job's persisted result set.
	// Exactly one call is made per claim epoch; yield order is preserved as
	// GetResultIDs order. Implementations batch internally as they see fit,
	// but the result sequence position must increase strictly across chunks.
	// The store observes ctx cancellation. A nil return means everything
	// yielded was durably stored — it is NOT a statement about job success,
	// which is recorded separately via UpdateJobStatus.
	//
	// Fences on epoch (ErrStaleClaim) and terminal status (ErrAlreadyTerminal,
	// checked at least at chunk boundaries), matching UpdateJobStatus. A
	// missing job returns ErrNotFound.
	//
	// The fence is a property of the CALL, not of the rows it carries: an
	// entityIDs sequence that yields nothing MUST still be fenced, and MUST
	// still report ErrStaleClaim / ErrAlreadyTerminal / ErrNotFound where a
	// non-empty sequence would have. A search matching zero entities is an
	// ordinary outcome, so short-circuiting on "nothing to write" is exactly
	// the case where a reclaimed executor is most likely to learn — or fail to
	// learn — that it has been fenced off.
	SaveResults(ctx context.Context, jobID string, epoch int64, entityIDs iter.Seq[string]) error

	// GetResultIDs requires offset >= 0 && limit >= 1; a violation returns an
	// error, never a panic. Reading a non-terminal job answers with the
	// results saved so far.
	GetResultIDs(ctx context.Context, jobID string, offset, limit int) (entityIDs []string, total int, err error)

	DeleteJob(ctx context.Context, jobID string) error

	// ReapExpired deletes eligible expired jobs. A job's age is measured from
	// its FinishTime, a business time, against the store's business clock
	// (WithClock). Cross-tenant: obtain with a
	// background/tenant-less context, as with ScheduledTaskStore.ClaimDue.
	ReapExpired(ctx context.Context, ttl time.Duration) (int, error)

	// Cancel marks the job CANCELLED and stamps the given finishTime on the
	// job it transitions. Idempotent: cancelling a job already in a
	// terminal state returns nil AND does not overwrite the existing finish
	// time. Cancelling a non-existent job returns ErrNotFound. The finish
	// time is caller-supplied so all backends record the same instant — the
	// engine is the single clock.
	Cancel(ctx context.Context, jobID string, finishTime time.Time) error

	// Heartbeat stamps HeartbeatTime, fenced by epoch. Returns ErrStaleClaim
	// if epoch does not match the job's current Epoch, ErrAlreadyTerminal if
	// the job is already terminal, and ErrNotFound if the job does not exist.
	//
	// A backend may instead answer errors.Is(err, ErrTaskBusy) when the
	// job's row is held by an open write of the same job — for example a
	// SaveResults chunk's fencing transaction. Postgres may return this;
	// memory and SQLite never lock-wait there. Heartbeat does not wait and
	// makes no write in this case; the caller treats the answer as a missed
	// tick, not a lost claim — ErrStaleClaim, not ErrTaskBusy, is what means
	// the claim was lost.
	Heartbeat(ctx context.Context, jobID string, epoch int64) error

	// ClaimStale atomically claims up to limit RUNNING jobs whose heartbeat
	// (HeartbeatTime only; CreateJob stamps it, so it is never nil) is older
	// than staleAfter. It never claims a terminal job. Claiming
	// bumps Epoch and stamps HeartbeatTime from the store's current clock,
	// strictly later than the stamp it found stale; concurrent claimers
	// obtain disjoint sets of jobs. The staleness stamp and the staleness
	// comparison use the same clock: the store's physical clock, never the
	// business clock a store is given by WithClock.
	// A released job (see Release) is eligible regardless of staleAfter;
	// claiming it clears the released mark and does NOT increment
	// StaleClaims. A job claimed because its heartbeat went stale has
	// StaleClaims incremented, atomically with the claim.
	// Cross-tenant, like ReapExpired: obtain with a background/tenant-less
	// context, as with ScheduledTaskStore.ClaimDue.
	ClaimStale(ctx context.Context, staleAfter time.Duration, limit int) ([]*SearchJob, error)

	// ClearResults deletes the job's persisted result IDs, fenced by epoch
	// like Heartbeat and Release: it returns ErrStaleClaim if epoch is not
	// the job's current Epoch, ErrAlreadyTerminal if the job is terminal (a
	// terminal job's results are its answer), and ErrNotFound if the job does
	// not exist. A refused clear deletes nothing. The fence check and the
	// delete are atomic: a ClaimStale or terminal write that lands between
	// them must not let a clear from the superseded epoch delete rows the
	// current epoch saved. Idempotent at the current epoch. Tenant-scoped,
	// like Heartbeat.
	ClearResults(ctx context.Context, jobID string, epoch int64) error

	// Release relinquishes the caller's claim on a RUNNING job without
	// finishing it: the job stays RUNNING and becomes eligible for
	// ClaimStale immediately, regardless of staleAfter, so a live node can
	// take it over without waiting for the heartbeat to age out. Fenced by
	// epoch like every executor-side write: ErrStaleClaim if epoch is not
	// the job's current Epoch, ErrAlreadyTerminal if the job is terminal,
	// ErrNotFound if it does not exist. Idempotent at the same epoch.
	// Release does NOT bump Epoch and does NOT increment StaleClaims — a
	// release is a graceful handoff, not an attempt. The released mark
	// survives a later Heartbeat at the same epoch (a stray stamp from a
	// node that is going away cannot resurrect the job) and is cleared by
	// the ClaimStale that takes the job. Tenant-scoped, like Heartbeat.
	Release(ctx context.Context, jobID string, epoch int64) error
}
