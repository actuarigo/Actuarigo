package parquetcache

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

var (
	ErrClosed     = errors.New("parquetcache: service is closed")
	ErrQueueFull  = errors.New("parquetcache: background queue is full; retry on the next load")
	ErrSuperseded = errors.New("parquetcache: a newer request replaced this slot")
)

// Job is one scheduled attempt. Done closes exactly once; Result may be called
// after it closes. Errors are available for logging; they never affect loaders.
type Job struct {
	done    chan struct{}
	result  Result
	err     error
	slot    string
	request Request
	ctx     context.Context
	cancel  context.CancelFunc
}

func (j *Job) Done() <-chan struct{} { return j.done }

// Result waits only for this job or ctx. It does not cancel the shared worker.
func (j *Job) Result(ctx context.Context) (Result, error) {
	select {
	case <-j.done:
		return j.result, j.err
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

// Service owns a bounded background queue. A slot identifies a logical input
// (for example "line-A/inforce"). Successfully scheduling a new request for a
// slot supersedes its older pending work, including work already converting.
// Artifacts are immutable and keyed by content; old jobs cannot overwrite a
// newer artifact. Consumers use only the job for their current input selection.
type Service struct {
	root    string
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	closed  bool
	latest  map[string]*Job
	pending map[string]*Job
	queue   chan string
	wg      sync.WaitGroup
	cleanup sync.Once
}

// New starts workers but performs no disk I/O. Close cancels work and joins all
// workers. A small worker count (normally 1) limits competition with foreground
// loads. workers must be 1..16 and capacity 1..1024.
func New(parent context.Context, root string, workers, capacity int) (*Service, error) {
	if root == "" || workers < 1 || workers > 16 || capacity < 1 || capacity > 1024 {
		return nil, errors.New("parquetcache: root is required, workers must be 1..16, capacity 1..1024")
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Service{root: root, ctx: ctx, cancel: cancel, latest: make(map[string]*Job), pending: make(map[string]*Job), queue: make(chan string, capacity)}
	for i := 0; i < workers; i++ {
		s.wg.Add(1)
		go s.worker()
	}
	return s, nil
}

// Schedule does no hashing, conversion, or disk I/O and never waits for queue
// space. It is safe to call concurrently with Schedule and Close. A failed
// enqueue does not supersede the current job.
func (s *Service) Schedule(slot string, req Request) (*Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	if err := s.ctx.Err(); err != nil {
		return nil, err
	}
	if slot == "" || req.layout == nil {
		return nil, errors.New("parquetcache: slot and valid request are required")
	}
	ctx, cancel := context.WithCancel(s.ctx)
	j := &Job{slot: slot, request: req, done: make(chan struct{}), ctx: ctx, cancel: cancel}
	// Repeated field/layout edits replace a queued request in place, so an
	// older selection cannot fill the queue and prevent its update.
	if old := s.pending[slot]; old != nil {
		old.cancel()
		old.err = ErrSuperseded
		close(old.done)
		s.pending[slot], s.latest[slot] = j, j
		return j, nil
	}
	select {
	case s.queue <- slot:
		if old := s.latest[slot]; old != nil {
			old.cancel()
		}
		s.pending[slot] = j
		s.latest[slot] = j
		return j, nil
	default:
		cancel()
		return nil, ErrQueueFull
	}
}

func (s *Service) worker() {
	defer s.wg.Done()
	s.cleanup.Do(func() {
		if _, err := SweepTemp(s.root, time.Now().Add(-TempMaxAge)); err != nil {
			slog.WarnContext(s.ctx, "Parquet cache temporary-file cleanup failed", "error", err)
		}
	})
	for slot := range s.queue {
		s.mu.Lock()
		j := s.pending[slot]
		delete(s.pending, slot)
		s.mu.Unlock()
		s.execute(j)
	}
}

func (s *Service) execute(j *Job) {
	defer func() {
		j.cancel()
		if p := recover(); p != nil {
			j.result, j.err = Result{}, fmt.Errorf("parquetcache: worker panic: %v", p)
		}
		s.mu.Lock()
		if s.latest[j.slot] != j {
			j.result, j.err = Result{}, ErrSuperseded
		} else {
			delete(s.latest, j.slot)
		}
		s.mu.Unlock()
		var failure *ConversionError
		remembered := errors.As(j.err, &failure) && failure.Remembered
		if j.err != nil && !remembered && !errors.Is(j.err, context.Canceled) && !errors.Is(j.err, ErrSuperseded) {
			slog.WarnContext(s.ctx, "Parquet cache conversion failed; original input remains available", "slot", j.slot, "error", j.err)
		}
		close(j.done)
	}()
	s.mu.Lock()
	current := s.latest[j.slot] == j
	s.mu.Unlock()
	if !current {
		j.err = ErrSuperseded
		return
	}
	j.result, j.err = Build(j.ctx, s.root, j.request)
}

// Close is idempotent and waits for running and queued jobs to finish cancelling.
func (s *Service) Close() {
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.cancel()
		close(s.queue)
	}
	s.mu.Unlock()
	s.wg.Wait()
}
