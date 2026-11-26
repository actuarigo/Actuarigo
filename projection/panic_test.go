package projection

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

// runWithin runs e over mps and fails the test when the run does not return
// within a few seconds (a deadlock).
func runWithin(t *testing.T, e *Engine, src Source, opt RunOptions) error {
	t.Helper()
	errc := make(chan error, 1)
	go func() {
		_, err := e.Run(context.Background(), src, opt)
		errc <- err
	}()
	select {
	case err := <-errc:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not return: deadlock")
		return nil
	}
}

// settled waits for the goroutine count to fall back to base.
func settled(t *testing.T, base int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > base {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines after the run, %d before: a goroutine leaked", runtime.NumGoroutine(), base)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunPanicInWorkerIsAnError(t *testing.T) {
	mps, e := testBlock(t)
	id := mps[len(mps)/2].ID
	defer SetPanicForTest(id)()
	for _, workers := range []int{1, 4} {
		for _, size := range []int{1, 3, 1000} {
			base := runtime.NumGoroutine()
			err := runWithin(t, e, NewSliceSource(mps), RunOptions{Workers: workers, BatchSize: size})
			if err == nil {
				t.Fatalf("workers %d, batch %d: no error from a panicking policy", workers, size)
			}
			if msg := err.Error(); !strings.Contains(msg, "internal error") || !strings.HasPrefix(msg, id+": ") {
				t.Fatalf("workers %d, batch %d: error %q does not name the policy %s and an internal error", workers, size, firstLine(msg), id)
			}
			settled(t, base)
		}
	}
}

func TestRunPanicInCallbackIsAnError(t *testing.T) {
	mps, e := testBlock(t)
	base := runtime.NumGoroutine()
	err := runWithin(t, e, NewSliceSource(mps), RunOptions{Workers: 4, BatchSize: 2,
		OnPolicy: func(Summary) error { panic("writer") }})
	if err == nil || !strings.Contains(err.Error(), "internal error: writer") {
		t.Fatalf("error %v, want an internal error from the writer", err)
	}
	settled(t, base)
}

func TestRunPanicInReaderIsAnError(t *testing.T) {
	mps, e := testBlock(t)
	src := &countingPanic{mps: mps, at: 7}
	base := runtime.NumGoroutine()
	err := runWithin(t, e, src, RunOptions{Workers: 2, BatchSize: 3})
	if err == nil || !strings.Contains(err.Error(), "internal error: reader") {
		t.Fatalf("error %v, want an internal error from the reader", err)
	}
	settled(t, base)
}

// countingPanic hands out mps and panics at the at'th record.
type countingPanic struct {
	mps []ModelPoint
	at  int
	i   int
}

func (s *countingPanic) Next() (ModelPoint, error) {
	if s.i == s.at {
		panic("reader")
	}
	s.i++
	return s.mps[s.i-1], nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// A run its caller stops returns the caller's context.Canceled, not a
// result that looks finished.
func TestRunStoppedReturnsCanceled(t *testing.T) {
	mps, e := testBlock(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	batches := 0
	_, err := e.Run(ctx, NewSliceSource(mps), RunOptions{Workers: 2, BatchSize: 2,
		OnBatch: func(int) {
			if batches++; batches == 1 {
				cancel()
			}
		}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error %v, want context.Canceled", err)
	}
	// A run that is not stopped still returns its result.
	if _, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{Workers: 2, BatchSize: 2}); err != nil {
		t.Fatal(err)
	}
}
