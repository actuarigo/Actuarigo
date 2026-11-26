package stress

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// G1: a panic inside a run is the run's error, naming the policy, in the
// CLI's runner and in the GUI, which keeps serving.
func TestG1PanicIsAnError(t *testing.T) {
	defer projection.SetPanicForTest("A1_F50_G2")()
	_, proj, _ := preneedRun(t, nil, 0, 2)
	within(t, 5*time.Second, func() {
		err := runner.Run(context.Background(), runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Seriatim: true, Workers: 4, Batch: 3})
		if err == nil || !strings.Contains(err.Error(), "A1_F50_G2: internal error") {
			t.Errorf("runner: error %v, want an internal error naming A1_F50_G2", err)
		}
	})
	s := guiServer(t)
	runFile, _, _ := preneedRun(t, nil, 0, 2)
	within(t, 5*time.Second, func() {
		if rec := call(s, "POST", "/api/run", map[string]any{"path": runFile}); rec.Code != http.StatusOK {
			t.Errorf("run: %d %s", rec.Code, rec.Body)
			return
		}
		if st := waitRun(t, s); !strings.Contains(st.Error, "A1_F50_G2: internal error") {
			t.Errorf("GUI: status error %q, want an internal error naming A1_F50_G2", st.Error)
		}
	})
}

// G2, G3: the GUI quits when every tab has gone, not when one of several
// closes, and not during a long silence it slept through.
func TestG2G3QuitWhenEveryTabHasGone(t *testing.T) {
	s := guiServer(t)
	ticks := make(chan time.Time)
	exited := make(chan string, 1)
	go s.ExitWhenIdle(ticks, func(why string) { exited <- why })
	defer close(ticks)
	now := time.Now()
	// tick sends n ticks step apart from the last, and reports a quit.
	tick := func(n int, step time.Duration) string {
		for range n {
			now = now.Add(step)
			select {
			case ticks <- now:
			case why := <-exited:
				return why
			}
		}
		select {
		case why := <-exited:
			return why
		case <-time.After(20 * time.Millisecond):
			return ""
		}
	}
	// The server stamps pings and byes with the clock; the ticks then run
	// ahead of it.
	ping := func(id string) { call(s, "POST", "/api/ping", map[string]string{"id": id}); now = time.Now() }
	bye := func(id string) { call(s, "POST", "/api/bye?t="+s.Token()+"&id="+id, nil); now = time.Now() }
	within(t, 5*time.Second, func() {
		ping("a")
		ping("b")
		bye("a")
		if why := tick(30, time.Second); why != "" {
			t.Errorf("quit (%s) with tab b still open", why)
		}
		bye("b")
		if why := tick(3, time.Second); why != "" {
			t.Errorf("quit (%s) within 5 s of the last bye", why)
		}
		now = now.Add(2 * time.Hour) // the computer slept: no tick for two hours
		if why := tick(1, time.Second); why != "" {
			t.Errorf("quit (%s) on waking", why)
		}
		if why := tick(8, time.Second); why != "every browser tab closed" {
			t.Errorf("quit %q after the last bye, want every browser tab closed", why)
		}
	})
}

// W1: Stop stops the run: the error is context.Canceled, and the GUI says
// stopped, with how far it got, in its status and its run log.
func TestW1StopIsAStop(t *testing.T) {
	_, proj, _ := preneedRun(t, nil, 2000, 1)
	ctx, cancel := context.WithCancel(context.Background())
	p := &runner.Progress{}
	go func() {
		for p.Done.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	within(t, 5*time.Second, func() {
		err := runner.Run(ctx, runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Seriatim: true, Workers: 1, Batch: 10, Progress: p})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("runner: error %v, want context.Canceled", err)
		}
	})
	if d := p.Done.Load(); d == 0 || d >= 2000 || p.Total.Load() != 2000 {
		t.Errorf("progress %d of %d, want part of 2000", d, p.Total.Load())
	}
}

// W6: one run at a time: of runs started at once, one starts and the others
// are refused; Stop stops the one that started.
func TestW6OneRunAtATime(t *testing.T) {
	s := guiServer(t)
	runFile, _, out := preneedRun(t, nil, 20000, 1) // seconds of work
	within(t, 8*time.Second, func() {
		codes := make(chan int, 8)
		var start, all sync.WaitGroup
		start.Add(1)
		for range cap(codes) {
			all.Add(1)
			go func() {
				defer all.Done()
				start.Wait()
				codes <- call(s, "POST", "/api/run", map[string]any{"path": runFile}).Code
			}()
		}
		start.Done()
		all.Wait()
		close(codes)
		n := map[int]int{}
		for c := range codes {
			n[c]++
		}
		if n[http.StatusOK] != 1 || n[http.StatusConflict] != cap(codes)-1 {
			t.Errorf("answers %v: want one 200 and %d 409", n, cap(codes)-1)
		}
		call(s, "POST", "/api/run/stop", nil)
		st := waitRun(t, s)
		if !regexp.MustCompile(`^stopped by the user after \d+ of 20000 records$`).MatchString(st.Stopped) || st.Error != "" {
			t.Errorf("after Stop: stopped %q, error %q", st.Stopped, st.Error)
		}
		if raw, err := os.ReadFile(filepath.Join(out, "run_log.txt")); err != nil || !strings.Contains(string(raw), "STOPPED: "+st.Stopped) {
			t.Errorf("run_log.txt: %v %q", err, raw)
		}
	})
}

// W7: policy IDs make detail file names inside the output folder, one file
// each.
func TestW7PolicyIDsInFileNames(t *testing.T) {
	ids := []string{"../x", "a/b", "a_b", "CON", "con.txt", strings.Repeat("z", 300), strings.Repeat("z", 300) + "y"}
	_, proj, _ := preneedRun(t, ids, 0, 2)
	out := filepath.Join(t.TempDir(), "out")
	within(t, 5*time.Second, func() {
		if err := runner.Run(context.Background(), runner.Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none",
			Out: out, Detail: "all", Seriatim: true, Workers: 2}); err != nil {
			t.Error(err)
		}
	})
	var files []string
	filepath.WalkDir(filepath.Dir(out), func(path string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, "_cashflows.csv") && !strings.HasSuffix(path, "aggregate_cashflows.csv") {
			files = append(files, path)
		}
		return nil
	})
	if len(files) != len(ids) {
		t.Fatalf("%d detail files for %d IDs: %v", len(files), len(ids), files)
	}
	for _, f := range files {
		if filepath.Dir(f) != filepath.Join(out, "preneed") {
			t.Errorf("detail file %s is not in the line's output folder", f)
		}
	}
}
