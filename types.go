package spi

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type ModelRef struct {
	EntityName   string
	ModelVersion string
}

func (r ModelRef) String() string {
	return r.EntityName + "." + r.ModelVersion
}

type EntityMeta struct {
	ID       string
	TenantID TenantID
	// ModelRef is fixed at creation and never changes for the life of the
	// entity ID, including across delete/recreate. Save rejects a write that
	// would change it — see ErrEntityModelMismatch.
	ModelRef ModelRef
	State    string
	Version  int64
	// CreationDate is the instant the transaction that created this entity
	// committed. LastModifiedDate is the instant the transaction that wrote
	// this revision committed. Both are assigned by the store, never by the
	// caller; a value supplied on Save is ignored.
	CreationDate     time.Time
	LastModifiedDate time.Time
	// TransactionID is the transaction that wrote this revision, empty for
	// a write outside a transaction. ChangeType is "CREATED", "UPDATED" or
	// "DELETED" (see EntityStore). Both are assigned by the store, never by
	// the caller; a value supplied on Save or CompareAndSave is ignored.
	TransactionID           string
	ChangeType              string
	ChangeUser              string        // user ID who performed the change
	ChangeUserKind          PrincipalKind // kind of the attributed ChangeUser; empty on legacy rows
	ChangeExecutor          Principal     // the actual caller that performed the change, independent of attribution
	TransitionForLatestSave string
}

type Entity struct {
	Meta EntityMeta
	Data []byte
}

// EntityVersion represents a single version entry in an entity's change history.
type EntityVersion struct {
	Entity     *Entity
	ChangeType string
	User       string
	Timestamp  time.Time
	Version    int64
	Deleted    bool
	// AttributedKind is the kind of the attributed User above; empty on
	// legacy rows. Populated independently of Entity — GetVersionByTransaction,
	// EntityVersion's sole producer, contractually never returns a DELETED
	// tombstone (see its doc comment), so Entity is populated on every
	// EntityVersion in circulation today; AttributedKind is nonetheless
	// stamped as an independent field rather than derived from Entity, for
	// symmetry with EntityVersionMeta.
	AttributedKind PrincipalKind
	// Executor is the actual caller that performed the change, independent
	// of attribution. Populated independently of Entity for the same reason
	// as AttributedKind.
	Executor Principal
}

// VersionMetadataOptions bounds a GetVersionMetadata query.
type VersionMetadataOptions struct {
	// From, Until bound the returned window inclusively; a nil side is
	// unbounded.
	From, Until *time.Time
	// Limit caps the number of returned rows. 0 means all — unlike
	// GetPage, 0 is a valid "unbounded" value here, deliberately: the
	// result is bounded by one entity's own version history, not an
	// unbounded model-wide scan. See GetVersionMetadata's doc comment.
	Limit int
}

// EntityVersionMeta is one version's metadata — the audit-trail sibling of
// EntityVersion, without the entity payload. Returned by
// EntityStore.GetVersionMetadata, newest first, ties broken by Version DESC.
type EntityVersionMeta struct {
	Version    int64
	ChangeType string
	Timestamp  time.Time
	// User is the attributed user ID for this version's change.
	User string
	// AttributedKind is the kind of User above; empty on legacy rows.
	AttributedKind PrincipalKind
	// Executor is the actual caller that performed the change, independent
	// of attribution.
	Executor Principal
	// TransactionID is empty for a write outside a transaction.
	TransactionID string
	// Deleted is canonical: derived from ChangeType == "DELETED", not a
	// separately-stamped flag. True only on the tombstone row.
	Deleted bool
	// Transition is the TransitionForLatestSave the version was saved with;
	// empty for a DELETED tombstone.
	Transition string
}

// ModelState represents the lifecycle state of an entity model.
type ModelState string

const (
	ModelLocked   ModelState = "LOCKED"
	ModelUnlocked ModelState = "UNLOCKED"
)

// ChangeLevel controls which structural changes are permitted during data ingestion.
type ChangeLevel string

const (
	ChangeLevelArrayLength   ChangeLevel = "ARRAY_LENGTH"
	ChangeLevelArrayElements ChangeLevel = "ARRAY_ELEMENTS"
	ChangeLevelType          ChangeLevel = "TYPE"
	ChangeLevelStructural    ChangeLevel = "STRUCTURAL"
)

// validChangeLevels is the set of recognized ChangeLevel values.
var validChangeLevels = map[ChangeLevel]bool{
	ChangeLevelArrayLength:   true,
	ChangeLevelArrayElements: true,
	ChangeLevelType:          true,
	ChangeLevelStructural:    true,
}

// ValidateChangeLevel returns an error if the given string is not a known ChangeLevel.
func ValidateChangeLevel(s string) (ChangeLevel, error) {
	cl := ChangeLevel(s)
	if !validChangeLevels[cl] {
		return "", fmt.Errorf("BAD_REQUEST: invalid change level %q; valid values: ARRAY_LENGTH, ARRAY_ELEMENTS, TYPE, STRUCTURAL", s)
	}
	return cl, nil
}

// ModelDescriptor holds the full metadata and schema for an entity model.
type ModelDescriptor struct {
	Ref         ModelRef
	State       ModelState
	ChangeLevel ChangeLevel
	UpdateDate  time.Time
	Schema      []byte
	// UniqueKeys are the model's composite unique-key definitions. Additive;
	// persisted inside the descriptor by each model store. Empty = none.
	UniqueKeys []UniqueKey
}

// MessageHeader holds the fixed AMQP-aligned headers for an edge message.
type MessageHeader struct {
	Subject         string
	ContentType     string
	ContentLength   int64
	ContentEncoding string
	MessageID       string        // custom message ID from X-Message-ID header
	UserID          string        // attributed user id
	AttributedKind  PrincipalKind // kind of UserID
	Executor        Principal     // the client that sent the message
	Recipient       string
	ReplyTo         string
	CorrelationID   string
}

// MessageMetaData holds arbitrary key-value metadata for an edge message.
// Values preserve their original JSON types (string, number, bool, etc.).
type MessageMetaData struct {
	Values        map[string]any
	IndexedValues map[string]any
}

// --- Workflow types ---

// WorkflowDefinition represents a complete workflow configuration.
type WorkflowDefinition struct {
	Version      string                     `json:"version"`
	Name         string                     `json:"name"`
	Description  string                     `json:"desc,omitempty"`
	InitialState string                     `json:"initialState"`
	Active       bool                       `json:"active"`
	Criterion    json.RawMessage            `json:"criterion,omitempty"`
	States       map[string]StateDefinition `json:"states"`
	// Annotations is arbitrary client-owned metadata, stored and
	// round-tripped verbatim and never interpreted by the engine.
	Annotations json.RawMessage `json:"annotations,omitempty"`
	// CriterionAnnotations is client-owned metadata describing the
	// workflow-selection Criterion as a whole (a sibling to Criterion,
	// because the criterion value is opaque and round-trips verbatim).
	// Same bag shape as Annotations; engine-ignored.
	CriterionAnnotations json.RawMessage `json:"criterionAnnotations,omitempty"`
}

// StateDefinition represents a state with its transitions.
type StateDefinition struct {
	Transitions []TransitionDefinition `json:"transitions,omitempty"`
	// Annotations is arbitrary client-owned metadata, stored and
	// round-tripped verbatim and never interpreted by the engine.
	Annotations json.RawMessage `json:"annotations,omitempty"`
}

// TransitionDefinition represents a single transition from a state.
type TransitionDefinition struct {
	Name       string                `json:"name"`
	Next       string                `json:"next"`
	Manual     bool                  `json:"manual"`
	Disabled   bool                  `json:"disabled,omitempty"`
	Criterion  json.RawMessage       `json:"criterion,omitempty"`
	Processors []ProcessorDefinition `json:"processors,omitempty"`
	Schedule   *TransitionSchedule   `json:"schedule,omitempty"`
	// Annotations is arbitrary client-owned metadata, stored and
	// round-tripped verbatim and never interpreted by the engine.
	Annotations json.RawMessage `json:"annotations,omitempty"`
	// CriterionAnnotations is client-owned metadata describing this
	// transition's guard Criterion as a whole. Sibling to Criterion;
	// engine-ignored. See WorkflowDefinition.CriterionAnnotations.
	CriterionAnnotations json.RawMessage `json:"criterionAnnotations,omitempty"`
}

// ProcessorDefinition represents a processor attached to a transition.
type ProcessorDefinition struct {
	// Type is the execution-location axis. Import accepts only
	// "externalized" (dispatched via gRPC to a calculation node selected by
	// Config.CalculationNodesTags); any other value is refused. An omitted or
	// empty type is stored as "externalized".
	Type          string `json:"type"`
	Name          string `json:"name"`
	ExecutionMode string `json:"executionMode,omitempty"`
	// StartNewTxOnDispatch, when true and ExecutionMode is COMMIT_BEFORE_DISPATCH,
	// causes the cascade engine to open a fresh transaction before dispatching
	// the processor (so the processor may perform transactional work via that
	// tx's token). When false (default) the processor runs with no transaction
	// context and the connection is released entirely during dispatch.
	// Ignored for any other ExecutionMode.
	StartNewTxOnDispatch *bool           `json:"startNewTxOnDispatch,omitempty"`
	Config               ProcessorConfig `json:"config,omitempty"`
	// Annotations is arbitrary client-owned metadata, stored and
	// round-tripped verbatim and never interpreted by the engine.
	// Well-known renderer keys (displayName, description) are a documented
	// convention only — the engine validates object-shape and size, not
	// the value types.
	Annotations json.RawMessage `json:"annotations,omitempty"`
}

// ProcessorConfig holds configuration for a processor.
type ProcessorConfig struct {
	// AttachEntity is written also when false: an importer reads an absent
	// attachEntity as true.
	AttachEntity         bool   `json:"attachEntity"`
	CalculationNodesTags string `json:"calculationNodesTags,omitempty"`
	ResponseTimeoutMs    int64  `json:"responseTimeoutMs,omitempty"`
	RetryPolicy          string `json:"retryPolicy,omitempty"`
	// Idempotent is the workflow author's declaration that running this
	// processor again is safe — for the engine's own data and for every
	// system the processor touches. When true, a consuming engine may give
	// the work to another compute member after a member that received it
	// went silent or dropped its connection. When false (the default) it
	// must not: the first member may have acted. The engine takes the
	// declaration on trust and cannot verify it.
	Idempotent bool   `json:"idempotent,omitempty"`
	Context    string `json:"context,omitempty"`

	// AsyncResult, when true, requests that the cascade engine suspend
	// the transaction at processor dispatch and resume only when the
	// processor's result eventually arrives via the async-result
	// delivery slot. The runtime that implements this — durable
	// suspend state, work-stealing recovery, distributed timer
	// coordination — is gated on storage-engine primitives not
	// available in every backend. Consuming engines that do not
	// implement async-result semantics MUST reject this field at
	// import (or the equivalent configuration-boundary) rather than
	// silently degrade to synchronous dispatch.
	//
	// Pointer so that nil (absent) and &false (explicit no-async) are
	// distinguishable on the wire and round-trip byte-equivalent.
	AsyncResult *bool `json:"asyncResult,omitempty"`

	// CrossoverToAsyncMs is the timer, in milliseconds, after which
	// the engine crosses over from sync-wait to async-result delivery
	// for an AsyncResult=true processor. Effective only when
	// AsyncResult is true. Consuming engines that do not implement
	// async-result semantics MUST reject any non-nil value at import.
	CrossoverToAsyncMs *int64 `json:"crossoverToAsyncMs,omitempty"`
}

// TransitionSchedule configures automatic firing of a future state
// transition. Presence of this struct on a TransitionDefinition marks
// the transition as scheduled.
//
// Semantics. The transition is due at scheduledTime = stateEntryTime +
// DelayMs, or at the time Function computes. TimeoutMs, when set, bounds
// how late it may fire: deadline = scheduledTime + *TimeoutMs.
//   - If TimeoutMs is nil, the task is attempted until it fires. A failed
//     attempt is retried without end.
//   - If a first attempt would start after the deadline, it is not made:
//     the task expires.
//   - A failed attempt is retried until the deadline. A task that has not
//     fired by then ends FAILED instead of expiring. The consuming engine
//     sets the retry delay.
//
// TimeoutMs gives operators control over how the system handles
// backlog and intermittent-offline conditions. Short positive values
// prefer freshness — stale tasks are discarded rather than fired
// against a possibly-changed entity. Nil prefers eventual execution.
//
// Scheduled transitions are mutually exclusive with Manual=true.
//
// Scheduled transitions are a special case of a generic ScheduledTask
// abstraction. The lateness-tolerance concept (TimeoutMs) applies
// uniformly across all ScheduledTask variants.
type TransitionSchedule struct {
	// DelayMs is the delay between source-state entry and the
	// scheduled execution time, in milliseconds. Must be > 0 for a
	// fixed-delay schedule. A schedule driven by Function has none, and
	// the field is then omitted from the document.
	DelayMs int64 `json:"delayMs,omitempty"`

	// TimeoutMs is the late-tolerance window past the scheduled
	// execution time, in milliseconds. Nil means no timeout — the
	// task is attempted until it fires. Non-nil zero is the strictest
	// setting — a first attempt that starts late expires the task.
	// Non-nil positive N sets the deadline N milliseconds after
	// scheduledTime (see the type's Semantics). Independent of DelayMs;
	// the two measure different quantities.
	TimeoutMs *int64 `json:"timeoutMs,omitempty"`

	// Function configures a Function callout that computes the firing
	// time (and optional expiry) per entity instead of a static DelayMs.
	// Mutually exclusive with DelayMs (enforced by the engine at import).
	Function *ScheduleFunction `json:"function,omitempty"`
}

// ScheduleFunction configures a Function callout that computes a scheduled
// transition's firing time (and optional expiry) per entity. Mutually
// exclusive with TransitionSchedule.DelayMs (enforced by the engine at import).
type ScheduleFunction struct {
	Name                 string `json:"name"`
	ResultKind           string `json:"resultKind"` // must be "Schedule"
	CalculationNodesTags string `json:"calculationNodesTags"`
	AttachEntity         bool   `json:"attachEntity"`
	Context              string `json:"context,omitempty"`
	ResponseTimeoutMs    int64  `json:"responseTimeoutMs,omitempty"`
	// RetryPolicy selects the server-resolved retry strategy for this
	// callout: "NONE" (one try), "FIXED" or empty (the server-configured
	// number of tries). Same vocabulary as ProcessorConfig.RetryPolicy. A
	// plain string keeps the struct comparable.
	RetryPolicy string `json:"retryPolicy,omitempty"`
}

// SchedulerActivityReport is what ScheduledTaskStore.SchedulerActivity
// answers: the state of the scheduler's queue across all tenants.
type SchedulerActivityReport struct {
	// EarliestWaitingMs is the smallest NextAttemptTime, in unix
	// milliseconds, of any WAITING task. It is meaningful only when
	// HasWaiting is true, and is 0 otherwise.
	EarliestWaitingMs int64
	// HasWaiting reports whether any task is WAITING.
	HasWaiting bool
	// Running reports whether any task is RUNNING.
	Running bool
}

// ScheduledTaskStatus is where a scheduled task is in its life.
type ScheduledTaskStatus string

const (
	// ScheduledTaskWaiting: armed, not claimed. Claimable once
	// NextAttemptTime has passed.
	ScheduledTaskWaiting ScheduledTaskStatus = "WAITING"
	// ScheduledTaskRunning: claimed. Claim names the owner and the claim.
	ScheduledTaskRunning ScheduledTaskStatus = "RUNNING"
	// ScheduledTaskFailed: ended without firing. Never claimed. Kept until
	// the entity is written again, leaves the state, or is deleted.
	ScheduledTaskFailed ScheduledTaskStatus = "FAILED"
)

// ScheduledTaskFailureReason says why a task is FAILED.
type ScheduledTaskFailureReason string

const (
	FailureUnsafeWorkNotCompleted     ScheduledTaskFailureReason = "UNSAFE_WORK_NOT_COMPLETED"
	FailureOwnerLostRepeatedly        ScheduledTaskFailureReason = "OWNER_LOST_REPEATEDLY"
	FailureExpiredAfterFailedAttempts ScheduledTaskFailureReason = "EXPIRED_AFTER_FAILED_ATTEMPTS"
	FailureRunPanicked                ScheduledTaskFailureReason = "RUN_PANICKED"
	FailureStoppedAfterPartialCommit  ScheduledTaskFailureReason = "STOPPED_AFTER_PARTIAL_COMMIT"
)

// TaskClaim is the claim a RUNNING task is held under. Token is drawn by
// the store on every claim and never reused. Owner is the incarnation of
// the consuming engine's process that holds the claim.
type TaskClaim struct {
	Token uuid.UUID `json:"token"`
	Owner uuid.UUID `json:"owner"`
}

// ScheduledTaskType discriminates ScheduledTask variants. Only
// fire-transition is implemented today; the runtime is generic so
// future variants (delayed export, async-result crossover) reuse it.
type ScheduledTaskType string

const ScheduledTaskFireTransition ScheduledTaskType = "fire-transition"

// ScheduledTask is a durable "do something at ScheduledTime, with
// TimeoutMs lateness tolerance" record. For fire-transition, the
// payload fields identify the entity+transition to fire.
//
// A task has lives. Every arm (ScheduledTaskStore.ReconcileForEntity)
// starts a new life with a new ArmToken, whatever the status it replaces.
// The fields from Status on are the store's: the store sets them on arm
// and on each state change, and ignores whatever a caller puts in them.
type ScheduledTask struct {
	// ID is deterministic and engine-defined: the same
	// (tenant, entity, source state, transition) always derives the same
	// ID, so re-arming a still-scheduled transition replaces the existing
	// row, as a new life, instead of creating a duplicate. Tenant and
	// entity are incorporated so IDs can never collide across tenants or
	// entities. The exact derivation (hash inputs, encoding) is an
	// engine-internal detail, not part of this SPI's contract — stores
	// must treat ID as an opaque, stable key.
	ID       string            `json:"id"`
	TenantID TenantID          `json:"tenantId"`
	Type     ScheduledTaskType `json:"type"`
	// ScheduledTime is unix-millis; due when <= now.
	ScheduledTime int64 `json:"scheduledTime"`
	// TimeoutMs is the lateness tolerance in ms; nil = never expires.
	TimeoutMs *int64 `json:"timeoutMs,omitempty"`

	// --- fire-transition payload ---
	EntityID     string `json:"entityId,omitempty"`
	ModelName    string `json:"modelName,omitempty"`
	ModelVersion int    `json:"modelVersion,omitempty"`
	Transition   string `json:"transition,omitempty"`
	SourceState  string `json:"sourceState,omitempty"`

	ArmedAt int64 `json:"armedAt,omitempty"`

	// ArmedBy is the arming principal (chain origin at arm time, per the
	// follow-on-action attribution design); zero on legacy rows — fire
	// treats zero as the system principal. omitempty does not omit a zero
	// struct; readers rely on the zero-value check, never field absence.
	ArmedBy Principal `json:"armedBy,omitempty"`

	// --- life: set by the store only ---

	Status ScheduledTaskStatus `json:"status"`
	// ArmToken names the current life. Drawn by the store on every arm.
	ArmToken uuid.UUID `json:"armToken"`
	// NextAttemptTime is unix-millis on the consuming engine's clock; a
	// WAITING task is claimable when NextAttemptTime <= ClaimRequest.NowMs.
	// Equals ScheduledTime on arm.
	NextAttemptTime int64 `json:"nextAttemptTime"`
	// Attempts counts the attempts recorded as failed in this life.
	Attempts int `json:"attempts"`
	// LostOwners counts the claims of this life taken from an owner that
	// stopped heartbeating.
	LostOwners      int                        `json:"lostOwners"`
	LastAttemptTime *int64                     `json:"lastAttemptTime,omitempty"`
	LastError       string                     `json:"lastError,omitempty"`
	FailureReason   ScheduledTaskFailureReason `json:"failureReason,omitempty"`
	FailedTime      *int64                     `json:"failedTime,omitempty"`
	// PartialCommit is set when a run of this life committed the entity
	// into a state other than the task's source state.
	PartialCommit bool `json:"partialCommit"`
	// Claim is set while the task is RUNNING, and nil otherwise.
	Claim *TaskClaim `json:"claim,omitempty"`
	// UnsafeMarked is read-only: a mark (ScheduledTaskStore.MarkUnsafe)
	// exists for this life.
	UnsafeMarked bool `json:"unsafeMarked"`
	// ClaimedFromLostOwner is read-only and set only on a task returned by
	// ScheduledTaskStore.ClaimDue: this claim took the task from an owner
	// whose liveness record was missing or stale. Never stored, never
	// serialised; every other read returns false.
	ClaimedFromLostOwner bool `json:"-"`
}

// TaskRef names one claim of one life. Every fenced ScheduledTaskStore
// method takes it.
type TaskRef struct {
	TenantID   TenantID
	ID         string
	ArmToken   uuid.UUID
	ClaimToken uuid.UUID
}

// ClaimRequest is the input of ScheduledTaskStore.ClaimDue.
type ClaimRequest struct {
	// Owner is the claiming incarnation.
	Owner uuid.UUID
	// NowMs is the caller's clock, compared with NextAttemptTime.
	NowMs int64
	// StaleAfter is how old an owner's liveness record may be, on the
	// store clock, before its RUNNING tasks count as lost.
	StaleAfter time.Duration
	// Limit caps the number of tasks claimed by this call. Must be >= 1;
	// ClaimDue returns an error satisfying errors.Is(err, ErrStoreRejected)
	// otherwise.
	Limit int
	// PerTenantLimit caps, per tenant, TenantInProgress[tenant] plus the
	// tasks of that tenant claimed by this call. Must be >= 1; ClaimDue
	// returns an error satisfying errors.Is(err, ErrStoreRejected)
	// otherwise.
	PerTenantLimit int
	// TenantInProgress is the caller's count of runs in progress per
	// tenant. A missing tenant counts as 0. A negative count is a caller
	// error: ClaimDue returns an error satisfying errors.Is(err,
	// ErrStoreRejected).
	TenantInProgress map[TenantID]int
	// AllowLostOwner lets the call claim RUNNING tasks whose owner's
	// liveness record is missing or older than StaleAfter.
	AllowLostOwner bool
}

// Attempt is the input of ScheduledTaskStore.RecordAttempt.
type Attempt struct {
	// Error is the recorded error text. The caller sanitises it: at most
	// 1024 bytes, valid UTF-8, no NUL. A store refuses any other text with
	// an error that satisfies errors.Is(err, ErrStoreRejected).
	Error string
	// AtMs is when the attempt ended, unix-millis.
	AtMs int64
	// NextAttemptTime is when the task is claimable again, unix-millis.
	NextAttemptTime int64
	// NotCounted leaves Attempts unchanged. Error and AtMs are recorded
	// all the same.
	NotCounted bool
	// ClearOwnMark removes the mark this claim wrote, in the same write.
	ClearOwnMark bool
}

// Failure is the input of ScheduledTaskStore.Fail.
type Failure struct {
	// Reason must be one of the ScheduledTaskFailureReason constants. An
	// unknown or empty Reason is rejected on every backend, with an error
	// that satisfies errors.Is(err, ErrStoreRejected), and changes nothing.
	// See ValidateFailureReason (scheduled_task_helpers.go).
	Reason ScheduledTaskFailureReason
	// Error follows the same rules as Attempt.Error. It always replaces
	// LastError, even when it is empty.
	Error string
	// AtMs is the failure time, unix-millis. Stored as FailedTime.
	AtMs int64
}

// ScheduledTaskCursor is a position in the (ScheduledTime, ID) order of
// ScheduledTaskStore.Query. IDs compare byte-wise.
type ScheduledTaskCursor struct {
	ScheduledTime int64
	ID            string
}

// ScheduledTaskQuery filters ScheduledTaskStore.Query.
type ScheduledTaskQuery struct {
	Statuses     []ScheduledTaskStatus // empty = all
	ModelName    string                // "" = any
	ModelVersion int                   // 0 = any; only with ModelName
	EntityID     string                // "" = any
	After        *ScheduledTaskCursor  // exclusive
	// Limit caps the page size: 1..1000, validated by the caller. Limit < 1
	// is a caller error; ScheduledTaskStore.Query returns an error
	// satisfying errors.Is(err, ErrStoreRejected) and no page.
	Limit int
}

// ScheduledTaskPage is one page of ScheduledTaskStore.Query.
type ScheduledTaskPage struct {
	Items []ScheduledTask
	Next  *ScheduledTaskCursor // nil when there is no further page
}

// --- State machine event types ---

// StateMachineEventType represents the type of state machine event.
type StateMachineEventType string

const (
	SMEventStarted                    StateMachineEventType = "STATE_MACHINE_START"
	SMEventFinished                   StateMachineEventType = "STATE_MACHINE_FINISH"
	SMEventCancelled                  StateMachineEventType = "CANCEL"
	SMEventForcedSuccess              StateMachineEventType = "FORCE_SUCCESS"
	SMEventWorkflowFound              StateMachineEventType = "WORKFLOW_FOUND"
	SMEventWorkflowNotFound           StateMachineEventType = "WORKFLOW_NOT_FOUND"
	SMEventWorkflowSkipped            StateMachineEventType = "WORKFLOW_SKIP"
	SMEventTransitionMade             StateMachineEventType = "TRANSITION_MAKE"
	SMEventTransitionNotFound         StateMachineEventType = "TRANSITION_NOT_FOUND"
	SMEventTransitionCriterionNoMatch StateMachineEventType = "TRANSITION_NOT_MATCH_CRITERION"
	SMEventProcessCriterionNoMatch    StateMachineEventType = "PROCESS_NOT_MATCH_CRITERION"
	SMEventProcessingPaused           StateMachineEventType = "PAUSE_FOR_PROCESSING"
	SMEventStateProcessResult         StateMachineEventType = "STATE_PROCESS_RESULT"

	SMEventScheduledTransitionArmed     StateMachineEventType = "SCHEDULED_TRANSITION_ARM"
	SMEventScheduledTransitionFired     StateMachineEventType = "SCHEDULED_TRANSITION_FIRE"
	SMEventScheduledTransitionExpired   StateMachineEventType = "SCHEDULED_TRANSITION_EXPIRE"
	SMEventScheduledTransitionCancelled StateMachineEventType = "SCHEDULED_TRANSITION_CANCEL"
	SMEventScheduledTransitionFailed    StateMachineEventType = "SCHEDULED_TRANSITION_FAIL"
)

// StateMachineEvent represents a single event in a state machine execution.
type StateMachineEvent struct {
	EventType StateMachineEventType `json:"eventType"`
	EntityID  string                `json:"entityId"`
	// TimeUUID is the event's identity, assigned by the store on Record (a
	// caller's value is ignored) and returned on every read. See
	// StateMachineAuditStore.
	TimeUUID      string         `json:"timeUuid"`
	State         string         `json:"state,omitempty"`
	TransactionID string         `json:"transactionId,omitempty"`
	Details       string         `json:"details"`
	Data          map[string]any `json:"data,omitempty"`
	Timestamp     time.Time      `json:"timestamp"`
	// Attributed is who the change is for; Executor is who made it. Both are
	// stamped by the engine from AttributionFor at record time.
	Attributed Principal `json:"attributed,omitzero"`
	Executor   Principal `json:"executor,omitzero"`
}

// ExecutionResult holds the outcome of a workflow engine execution: the
// entity's state when the run settled. A run that cannot complete returns an
// error rather than a result, so no success flag or error field is carried.
type ExecutionResult struct {
	State string
}
