//go:build bench

// Package starter profiles a close of the BM starter sizing model
// (tools/perf/starter/README.md). Behind the bench build tag: shipped code has
// no profiling switch, so this drives the same entry points the command line's
// `actuarigo period new` and `period run` call (cmd/actuarigo/period.go), and
// go test writes the profiles:
//
//	BM_MODEL=$PWD/tools/perf/starter/work/tenth/config/projection.yaml BM_VALUATION=bermuda_ebs \
//	  go test -tags bench ./tools/perf/starter -run TestProfileClose -count 1 -timeout 0 \
//	  -cpuprofile cpu.out -memprofile mem.out -blockprofile block.out -mutexprofile mutex.out -trace trace.out
//
// BM_HEAP_PEAK, a file, also gets the heap profile at the run's peak heap in
// use (sampled every 250 ms). The close is created fresh: the valuation's
// closes folder and the model's store are removed first unless BM_WARM=1.
package starter

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

func TestProfileClose(t *testing.T) {
	model, val := os.Getenv("BM_MODEL"), os.Getenv("BM_VALUATION")
	if model == "" || val == "" {
		t.Skip("set BM_MODEL and BM_VALUATION")
	}
	model, err := filepath.Abs(model)
	if err != nil {
		t.Fatal(err)
	}
	// The CLI runs from the model's folder; so does this.
	t.Chdir(filepath.Dir(model))
	model = filepath.Base(model)
	set, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, val)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("BM_WARM") != "1" {
		os.RemoveAll("store")
	}
	f, err := period.Open(setup, model, session.Options("bench", io.Discard, nil))
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("BM_WARM") != "1" {
		os.RemoveAll(f.Dir)
	}
	stop := heapPeak(t, os.Getenv("BM_HEAP_PEAK"))
	defer stop()
	start := time.Now()
	p, err := f.New(period.Model{Projection: model}, "2025-12-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("close %s: %s, %d requirement(s) open, %d node(s) failed or skipped", val, time.Since(start), len(res.Open), len(res.Failed))
}

// heapPeak writes the heap profile to file each time the heap in use passes
// its largest so far (at most every 2 s), until stop.
func heapPeak(t *testing.T, file string) (stop func()) {
	if file == "" {
		return func() {}
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var peak uint64
		last := time.Time{}
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			if ms.HeapInuse > peak && time.Since(last) > 2*time.Second {
				peak, last = ms.HeapInuse, time.Now()
				out, err := os.Create(file)
				if err != nil {
					t.Error(err)
					return
				}
				pprof.Lookup("heap").WriteTo(out, 0)
				out.Close()
				t.Logf("heap in use %d MB at %s", peak>>20, last.Format(time.TimeOnly))
			}
		}
	}()
	return func() { close(done); wg.Wait() }
}
