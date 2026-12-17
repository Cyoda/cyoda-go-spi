package spitest

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"sync"
	"testing"
	"time"

	spi "github.com/cyoda/cyoda-go-spi"
)

// TestSelfExecutingSearchConformance_Stub runs the self-executing suite
// against selfExecStubFactory, a minimal store that meets the obligation, so
// the suite itself is exercised in this module.
func TestSelfExecutingSearchConformance_Stub(t *testing.T) {
	SelfExecutingSearchConformance(t, SelfExecutingHarness{
		Shards: selfExecStubShards,
		Open: func(_ *testing.T, opts ...spi.FactoryOption) (spi.StoreFactory, func()) {
			f := newSelfExecStubFactory(spi.ApplyFactoryOptions(opts).AsyncSearchRunner())
			return f, f.closeAndWait
		},
		Fault: func(f spi.StoreFactory, shard int, fault ShardFault, after <-chan struct{}) {
			s := f.(*selfExecStubFactory)
			s.mu.Lock()
			defer s.mu.Unlock()
			s.faults[shard] = selfExecStubFault{kind: fault, after: after}
		},
		Wait: func(f spi.StoreFactory) { f.(*selfExecStubFactory).shards.Wait() },
		ShardOf: func(_ spi.StoreFactory, _ spi.TenantID, _ spi.ModelRef, entityID string) int {
			return selfExecStubShardOf(entityID)
		},
	})
}

const selfExecStubShards = 3

// selfExecStubFactory is a StoreFactory holding entities and jobs in memory,
// whose async search store runs each job on selfExecStubShards goroutines.
// It implements only what the self-executing suite calls; any other method
// panics on the nil embedded interface.
type selfExecStubFactory struct {
	spi.StoreFactory
	runner spi.AsyncSearchRunner

	mu       sync.Mutex
	entities map[spi.TenantID][]*spi.Entity
	models   map[spi.TenantID]map[spi.ModelRef]*spi.ModelDescriptor
	jobs     map[string]*selfExecStubJob
	faults   map[int]selfExecStubFault
	shards   sync.WaitGroup
}

// selfExecStubFault is a shard's fault and the channel it waits on first.
type selfExecStubFault struct {
	kind  ShardFault
	after <-chan struct{}
}

type selfExecStubJob struct {
	job     spi.SearchJob
	cancel  context.CancelFunc
	results []string
}

func newSelfExecStubFactory(r spi.AsyncSearchRunner) *selfExecStubFactory {
	return &selfExecStubFactory{
		runner:   r,
		entities: map[spi.TenantID][]*spi.Entity{},
		models:   map[spi.TenantID]map[spi.ModelRef]*spi.ModelDescriptor{},
		jobs:     map[string]*selfExecStubJob{},
		faults:   map[int]selfExecStubFault{},
	}
}

func (f *selfExecStubFactory) closeAndWait() {
	func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, j := range f.jobs {
			j.cancel()
		}
	}()
	f.shards.Wait()
}

func stubTenant(ctx context.Context) spi.TenantID {
	return spi.GetUserContext(ctx).Tenant.ID
}

func (f *selfExecStubFactory) EntityStore(context.Context) (spi.EntityStore, error) {
	return &selfExecStubEntities{f: f}, nil
}

func (f *selfExecStubFactory) ModelStore(context.Context) (spi.ModelStore, error) {
	return &selfExecStubModels{f: f}, nil
}

func (f *selfExecStubFactory) TransactionManager(context.Context) (spi.TransactionManager, error) {
	return selfExecStubTM{}, nil
}

func (f *selfExecStubFactory) AsyncSearchStore(context.Context) (spi.AsyncSearchStore, error) {
	return &selfExecStubJobs{f: f}, nil
}

type selfExecStubEntities struct {
	spi.EntityStore
	f *selfExecStubFactory
}

func (s *selfExecStubEntities) Save(ctx context.Context, e *spi.Entity) (int64, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	t := stubTenant(ctx)
	c := *e
	s.f.entities[t] = append(s.f.entities[t], &c)
	return 1, nil
}

type selfExecStubModels struct {
	spi.ModelStore
	f *selfExecStubFactory
}

func (s *selfExecStubModels) Get(ctx context.Context, ref spi.ModelRef) (*spi.ModelDescriptor, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if d, ok := s.f.models[stubTenant(ctx)][ref]; ok {
		return d, nil
	}
	return nil, spi.ErrNotFound
}

func (s *selfExecStubModels) Save(ctx context.Context, d *spi.ModelDescriptor) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	t := stubTenant(ctx)
	if s.f.models[t] == nil {
		s.f.models[t] = map[spi.ModelRef]*spi.ModelDescriptor{}
	}
	c := *d
	s.f.models[t][d.Ref] = &c
	return nil
}

func (s *selfExecStubModels) Lock(ctx context.Context, ref spi.ModelRef) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.models[stubTenant(ctx)][ref].State = spi.ModelLocked
	return nil
}

type selfExecStubTM struct{ spi.TransactionManager }

func (selfExecStubTM) Begin(ctx context.Context) (string, context.Context, error) {
	return "tx", ctx, nil
}
func (selfExecStubTM) Commit(context.Context, string) error   { return nil }
func (selfExecStubTM) Rollback(context.Context, string) error { return nil }

type selfExecStubJobs struct {
	spi.AsyncSearchStore
	f *selfExecStubFactory
}

func (s *selfExecStubJobs) UsesAsyncSearchRunner() {}

var _ spi.SelfExecutingSearchStore = (*selfExecStubJobs)(nil)

func (s *selfExecStubJobs) CreateJob(ctx context.Context, job *spi.SearchJob) error {
	if s.f.runner == nil {
		return errors.New("stub: no async search runner")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	j := &selfExecStubJob{job: *job, cancel: cancel}
	j.job.Epoch = 1
	s.f.jobs[job.ID] = j
	faults := make(map[int]selfExecStubFault, len(s.f.faults))
	for k, v := range s.f.faults {
		faults[k] = v
	}
	var rows []*spi.Entity
	for _, e := range s.f.entities[job.TenantID] {
		if e.Meta.ModelRef == job.ModelRef {
			rows = append(rows, e)
		}
	}
	s.f.shards.Add(1)
	go s.f.run(runCtx, j, faults, rows)
	return nil
}

// run runs a job's shards and records its outcome: the merged results, or
// the reason of the lowest failed shard, or nothing when the job was
// cancelled.
func (f *selfExecStubFactory) run(ctx context.Context, j *selfExecStubJob, faults map[int]selfExecStubFault, rows []*spi.Entity) {
	defer f.shards.Done()
	type outcome struct {
		ids    []*spi.Entity
		err    error
		reason string
		order  []spi.OrderSpec
	}
	outs := make([]outcome, selfExecStubShards)
	var wg sync.WaitGroup
	for shard := range selfExecStubShards {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rows, order, err := f.runShard(ctx, j, shard, faults[shard], rows)
			if err != nil && ctx.Err() == nil {
				outs[shard] = outcome{err: err, reason: f.runner.FailureReason(ctx, j.job.ID, err)}
				return
			}
			outs[shard] = outcome{ids: rows, err: err, order: order}
		}()
	}
	wg.Wait()

	f.mu.Lock()
	defer f.mu.Unlock()
	if ctx.Err() != nil || j.job.Status != "RUNNING" {
		return
	}
	now := time.Now().UTC()
	j.job.FinishTime = &now
	for _, o := range outs {
		if o.reason != "" {
			j.job.Status, j.job.Error = "FAILED", o.reason
			return
		}
	}
	var merged []*spi.Entity
	var order []spi.OrderSpec
	for _, o := range outs {
		merged = append(merged, o.ids...)
		order = o.order
	}
	sort.SliceStable(merged, func(a, b int) bool { return spi.LessByOrder(merged[a], merged[b], order) })
	for _, e := range merged {
		j.results = append(j.results, e.Meta.ID)
	}
	j.job.Status, j.job.ResultCount = "SUCCESSFUL", len(j.results)
}

// selfExecStubShardOf is the shard that reads the entity with id entityID.
func selfExecStubShardOf(entityID string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(entityID))
	return int(h.Sum32() % selfExecStubShards)
}

// runShard scans the rows that hash to shard with the prepared filter.
func (f *selfExecStubFactory) runShard(ctx context.Context, j *selfExecStubJob, shard int, fault selfExecStubFault, rows []*spi.Entity) (out []*spi.Entity, order []spi.OrderSpec, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("stub shard %d: %w", shard, spi.ErrRecoveredPanic)
		}
	}()
	prepared, err := f.runner.PrepareJob(ctx, j.job.TenantID, j.job.ModelRef, j.job.Condition, j.job.SearchOpts)
	if err != nil {
		return nil, nil, err
	}
	if fault.after != nil {
		select {
		case <-fault.after:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	switch fault.kind {
	case ShardPanics:
		panic("stub shard panic")
	case ShardTimesOut:
		return nil, nil, fmt.Errorf("stub shard %d ran too long: %w", shard, spi.ErrSearchCeilingExceeded)
	case ShardExceedsResultLimit:
		return nil, nil, fmt.Errorf("stub shard %d matched too many: %w", shard, spi.ErrSearchResultLimitExceeded)
	case ShardStorageUnavailable:
		return nil, nil, fmt.Errorf("stub shard %d storage down: %w", shard, spi.ErrStorageUnavailable)
	case ShardWriteFails:
		return nil, nil, errors.New("stub result write failed")
	case ShardHolds:
		<-ctx.Done()
		return nil, nil, ctx.Err()
	}
	for _, e := range rows {
		if selfExecStubShardOf(e.Meta.ID) == shard && prepared.Prepared.Match(e.Data, e.Meta) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return spi.LessByOrder(out[a], out[b], prepared.OrderBy) })
	return out, prepared.OrderBy, nil
}

func (s *selfExecStubJobs) GetJob(ctx context.Context, jobID string) (*spi.SearchJob, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	j, ok := s.f.jobs[jobID]
	if !ok || j.job.TenantID != stubTenant(ctx) {
		return nil, spi.ErrNotFound
	}
	c := j.job
	return &c, nil
}

func (s *selfExecStubJobs) GetResultIDs(ctx context.Context, jobID string, offset, limit int) ([]string, int, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	j, ok := s.f.jobs[jobID]
	if !ok || j.job.TenantID != stubTenant(ctx) {
		return nil, 0, spi.ErrNotFound
	}
	end := min(offset+limit, len(j.results))
	return append([]string(nil), j.results[offset:end]...), len(j.results), nil
}

func (s *selfExecStubJobs) Cancel(ctx context.Context, jobID string, finishTime time.Time) error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	j, ok := s.f.jobs[jobID]
	if !ok || j.job.TenantID != stubTenant(ctx) {
		return spi.ErrNotFound
	}
	if j.job.Status == "RUNNING" {
		j.job.Status, j.job.FinishTime = "CANCELLED", &finishTime
		j.cancel()
	}
	return nil
}
