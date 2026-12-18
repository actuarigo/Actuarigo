package period

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// The runner's sentences for a build that saves no results (PF1e): the
// test binary records no version, so it says the second.
const (
	storeOffDirty   = "The result store is off for this build: it has local changes, so its results could not be reproduced."
	storeOffNoStamp = "The result store is off for this build: it records no version, so its results could not be reproduced."
)

// syncBuffer is a log the graph's workers may write to at once.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// storeNoticeRun makes and runs the fixture's close with the store's
// build rule as anyBuild sets it, and returns the period's log (what the
// command line prints) and the close's run_log.txt.
func storeNoticeRun(t *testing.T, anyBuild bool) (log, runLog string) {
	t.Helper()
	was := runner.StoreAnyBuild(anyBuild)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	m, setup := fixture(t, testPlan)
	var buf syncBuffer
	f, err := Open(setup, m.Projection, Options{Version: "test", Workers: 1, Log: &buf, now: func() time.Time { return time.Date(2026, 2, 3, 9, 12, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(p.Dir, RunLogFile))
	if err != nil {
		t.Fatal(err)
	}
	return buf.String(), string(raw)
}

// timings are the parts of a log line that differ between two runs of the
// same close: a node's duration in the progress lines, a node's seconds in
// run_log.txt's tree.
var timings = regexp.MustCompile(`\s*\(?[0-9.]+(ns|µs|ms|s|m[0-9.]+s)\)?$`)

// lines are a log's lines without their timings, sorted (the graph's
// workers log in the order they finish).
func lines(log string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimRight(log, "\n"), "\n") {
		if l != "" {
			out = append(out, timings.ReplaceAllString(l, ""))
		}
	}
	slices.Sort(out)
	return out
}

// A build that cannot save results says so once a run, in the command
// line's log and in run_log.txt (tests 1); a build that can save says
// nothing, the logs otherwise the same (tests 2 and 3: the runner's other
// lines do not come through).
func TestStoreOffSaidOnce(t *testing.T) {
	offLog, offRunLog := storeNoticeRun(t, false)
	for name, log := range map[string]string{"the period's log": offLog, RunLogFile: offRunLog} {
		if n := strings.Count(log, storeOffNoStamp); n != 1 {
			t.Errorf("%s says %d times that the store is off:\n%s", name, n, log)
		}
		if strings.Contains(log, storeOffDirty) {
			t.Errorf("%s says a build with no version has local changes:\n%s", name, log)
		}
	}
	// The sentence opens the log after its first line, the build's stamp
	// and when the run started (CL2a).
	if !strings.HasPrefix(offRunLog, "actuarigo test (rev unknown), started 2026-02-03T09:12:00Z\n"+storeOffNoStamp+"\n") {
		t.Errorf("%s does not open with the stamp line and the sentence:\n%s", RunLogFile, offRunLog)
	}
	onLog, onRunLog := storeNoticeRun(t, true)
	for name, log := range map[string]string{"the period's log": onLog, RunLogFile: onRunLog} {
		if strings.Contains(log, "The result store is off") {
			t.Errorf("%s on a build that saves results says the store is off:\n%s", name, log)
		}
	}
	// Without the sentence, the logs of the two runs are the same lines.
	drop := func(log string) string { return strings.Replace(log, storeOffNoStamp+"\n", "", 1) }
	if got, want := lines(drop(offLog)), lines(onLog); !slices.Equal(got, want) {
		t.Errorf("the period's log gained lines beyond the sentence:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got, want := lines(drop(offRunLog)), lines(onRunLog); !slices.Equal(got, want) {
		t.Errorf("%s gained lines beyond the sentence:\n%s\nwant\n%s", RunLogFile, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(lines(onLog)) == 0 {
		t.Error("the period's log is empty: the comparison compares nothing")
	}
}
