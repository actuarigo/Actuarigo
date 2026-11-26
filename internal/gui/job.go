package gui

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"
)

// job is a background task's claim and record: at most one running at a
// time. The run (runState) and the generation (genState) embed it, and
// guard their own fields with its mu.
type job struct {
	mu      sync.Mutex
	running bool
	began   time.Time
	ended   time.Time
	cancel  context.CancelFunc
}

// claim marks the job running, with cancel to stop it, and calls start
// (when not nil) in the same critical section, so two requests at once
// cannot both start one. It is false, with cancel called, when one is
// running.
func (j *job) claim(cancel context.CancelFunc, start func()) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running {
		cancel()
		return false
	}
	j.running, j.cancel = true, cancel
	if start != nil {
		start()
	}
	return true
}

// unclaim gives up a claim whose job did not start.
func (j *job) unclaim() {
	j.mu.Lock()
	j.running = false
	j.mu.Unlock()
}

// finish records the job's end, calling record (when not nil) under the
// lock first.
func (j *job) finish(record func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if record != nil {
		record()
	}
	j.running, j.ended = false, time.Now()
}

// stop cancels the job when one is running.
func (j *job) stop() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.running && j.cancel != nil {
		j.cancel()
	}
}

// elapsed is how long the job ran, or has run so far; 0 before the first.
// The caller holds j.mu.
func (j *job) elapsed() time.Duration {
	if j.began.IsZero() {
		return 0
	}
	end := j.ended
	if j.running {
		end = time.Now()
	}
	return end.Sub(j.began)
}

func (j *job) isRunning() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running
}

// guard calls fn; a panic in it becomes its error ("internal error", with
// the stack), so the app keeps serving.
func guard(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v\n%s", r, debug.Stack())
		}
	}()
	return fn()
}
