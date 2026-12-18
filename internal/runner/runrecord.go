package runner

import "time"

// runClock is the clock a run's record reads (runRecord's started and
// finished); the runner's tests fix it (TestMain), so the files a run
// writes do not depend on the time it ran.
var runClock = time.Now

// runRecord is what a run records about itself (CL2a, P13): the build that
// made it (buildstamp's stamp) and when it started and finished. It is the
// first line of the run's log ("<stamp>, started <time>"), the program,
// started and finished rows of run_inputs.csv and the same keys of
// run_manifest.yaml.
type runRecord struct {
	program           string
	started, finished time.Time
}

// stampTime is a record's time as the run files write it: RFC 3339, UTC,
// to the second; "" for none.
func stampTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func (r runRecord) startedText() string  { return stampTime(r.started) }
func (r runRecord) finishedText() string { return stampTime(r.finished) }

// logLine is the run log's first line: "<stamp>, started <time>".
func (r runRecord) logLine() string { return r.program + ", started " + r.startedText() }
