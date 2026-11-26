package parquetcache

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func waitResult(t *testing.T, j *Job) (Result, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return j.Result(ctx)
}

func csvRequest(t *testing.T, path string) Request {
	t.Helper()
	r, err := FromCSV(path, layout.CSVSpec{Header: true}, []CSVColumn{{Name: "id"}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestServiceDoesNotWaitForSourceAndLatestWins(t *testing.T) {
	dir := t.TempDir()
	source, newer := filepath.Join(dir, "old.csv"), filepath.Join(dir, "new.csv")
	writeSource(t, source, "id\nold\n")
	writeSource(t, newer, "id\nnew\n")
	s, err := New(context.Background(), filepath.Join(dir, "cache"), 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	var unblock sync.Once
	defer s.Close()
	defer func() { unblock.Do(func() { close(release) }) }()
	restore := yamlx.SetOpenHook(func(path string) {
		if path == source {
			close(started)
			<-release
		}
	})
	defer restore()
	old, err := s.Schedule("inforce", csvRequest(t, source))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not start")
	}
	latest, err := s.Schedule("inforce", csvRequest(t, newer))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-old.Done():
		t.Fatal("blocked source should still be running")
	default:
	}
	unblock.Do(func() { close(release) })
	if r, err := waitResult(t, old); !errors.Is(err, ErrSuperseded) || r.Path != "" {
		t.Fatalf("old job: %+v %v", r, err)
	}
	r, err := waitResult(t, latest)
	if err != nil {
		t.Fatal(err)
	}
	_, rows := readParquet(t, r.Path)
	if len(rows) != 1 || rows[0][0].String() != "new" {
		t.Fatal(rows)
	}
}

func TestQueueFullDoesNotSupersedeAndCloseCancelsAll(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.csv")
	writeSource(t, source, "id\nA\n")
	s, err := New(context.Background(), filepath.Join(dir, "cache"), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	started, release := make(chan struct{}), make(chan struct{})
	var unblock sync.Once
	defer func() { unblock.Do(func() { close(release) }) }()
	restore := yamlx.SetOpenHook(func(path string) {
		if path == source {
			close(started)
			<-release
		}
	})
	defer restore()
	r := csvRequest(t, source)
	active, err := s.Schedule("active", r)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not start")
	}
	queued, err := s.Schedule("queued", r)
	if err != nil {
		t.Fatal(err)
	}
	// Coalescing keeps the newest selection even though the queue is full.
	replacement, err := s.Schedule("queued", r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := waitResult(t, queued); !errors.Is(err, ErrSuperseded) {
		t.Fatal(err)
	}
	queued = replacement
	if _, err := s.Schedule("active", r); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	// Schedule's mutex excludes close/enqueue races. Explicit cancellation
	// keeps this test deterministic without relying on scheduler timing.
	s.cancel()
	unblock.Do(func() { close(release) })
	s.Close()
	for _, j := range []*Job{active, queued} {
		if r, err := waitResult(t, j); !errors.Is(err, context.Canceled) || r.Path != "" {
			t.Fatalf("cancelled job: %+v %v", r, err)
		}
	}
	if _, err := s.Schedule("after-close", r); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	assertNoArtifacts(t, filepath.Join(dir, "cache"))
}

func TestWorkerFailureAndPanicLeaveServiceUsable(t *testing.T) {
	dir := t.TempDir()
	bad, good := filepath.Join(dir, "missing.csv"), filepath.Join(dir, "good.csv")
	writeSource(t, good, "id\nA\n")
	s, err := New(context.Background(), filepath.Join(dir, "cache"), 1, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	j, err := s.Schedule("missing", csvRequest(t, bad))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := waitResult(t, j); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	// The source-open hook simulates a panic in input processing. Recovery
	// must finish the job and leave the worker available for later loads.
	restore := yamlx.SetOpenHook(func(path string) {
		if path == good {
			panic("input panic")
		}
	})
	j, err = s.Schedule("panic", csvRequest(t, good))
	if err != nil {
		t.Fatal(err)
	}
	_, panicErr := waitResult(t, j)
	restore()
	if panicErr == nil {
		t.Fatal("panic did not become a job error")
	}
	j, err = s.Schedule("good", csvRequest(t, good))
	if err != nil {
		t.Fatal(err)
	}
	if r, err := waitResult(t, j); err != nil || r.Rows != 1 {
		t.Fatalf("after panic: %+v %v", r, err)
	}
}

func TestConcurrentSchedulesAndShutdown(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.csv")
	writeSource(t, source, "id\nA\n")
	s, err := New(context.Background(), filepath.Join(dir, "cache"), 3, 64)
	if err != nil {
		t.Fatal(err)
	}
	r := csvRequest(t, source)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j, err := s.Schedule("same-input", r)
			if err != nil {
				if !errors.Is(err, ErrClosed) {
					t.Error(err)
				}
				return
			}
			_, err = waitResult(t, j)
			if err != nil && !errors.Is(err, ErrSuperseded) && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		}()
	}
	s.Close()
	wg.Wait()
	s.Close()
}
