package gui

import (
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// resultReads counts the reads of saved results files (*.scalars.yaml)
// through the server's Files.
type resultReads struct {
	Files
	n atomic.Int64
}

func (r *resultReads) Read(path string) ([]byte, error) {
	if strings.HasSuffix(path, ".scalars.yaml") {
		r.n.Add(1)
	}
	return r.Files.Read(path)
}

// closeResultFiles is the number of saved results files in close dir.
func closeResultFiles(t *testing.T, dir string) int64 {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, period.ResultsFolder, "*.scalars.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("the close's results: %v %v", files, err)
	}
	return int64(len(files))
}

// A valuation's page reads its close's saved results once, however many of
// its parts show them (the close's status, its headline in the list of
// closes, Results): each read takes every file twice (its header, then its
// values), so one read of the close is twice its files.
func TestValuationPageReadsTheCloseOnce(t *testing.T) {
	s, dir := usStatShort(t)
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	n := closeResultFiles(t, usStatCloseDir(t, filepath.Join(dir, "a", "closes")))
	reads := &resultReads{Files: s.files()}
	s.fs = reads
	usStatPage(t, s, "a_stat")
	if got := reads.n.Load(); got > 2*n+20 {
		t.Errorf("one page read %d results files of a close of %d: more than one read of the close", got, n)
	}
}

// A close's headline (its total on Home, in the list of closes) reads only
// its step's results, and gives the rows reading the whole close gives: for
// every step of the close, its rows read alone are the close's rows of it.
func TestCloseHeadlineReadsItsStepOnly(t *testing.T) {
	s, dir := usStatShort(t)
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	n := closeResultFiles(t, usStatCloseDir(t, filepath.Join(dir, "a", "closes")))
	vc, err := s.valuationContext("a_stat")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(vc.setup, s.modelPath(), session.Options(s.version, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(vc.date)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := p.ReadResults(period.ReadbackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	byStep := map[string][]period.DisplayScalar{}
	var steps []string
	for _, b := range whole {
		for _, r := range b.Rows {
			if byStep[r.Step] == nil {
				steps = append(steps, r.Step)
			}
			byStep[r.Step] = append(byStep[r.Step], r)
		}
	}
	head := valuationHeadlines["us_stat"].step
	if len(byStep[head]) == 0 || len(steps) < 10 {
		t.Fatalf("the close's rows: %d steps, %d of %s", len(steps), len(byStep[head]), head)
	}
	for _, step := range steps {
		got, err := p.ReadStepRows(period.ReadbackOptions{}, step)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, byStep[step]) {
			t.Errorf("step %s read alone: %+v, the close's %+v", step, got, byStep[step])
		}
	}
	// The headline, with nothing read yet in the request: a few files of
	// the close's hundreds.
	reads := &resultReads{Files: s.files()}
	s.fs = reads
	vc.reads = period.NewReadCache()
	total, ok := s.closeTotal(vc, p)
	if got := reads.n.Load(); !ok || got > n/10 {
		t.Errorf("the headline %v (%v) read %d results files of a close of %d", total, ok, got, n)
	}
	// With the whole close already read in the request, none.
	if _, err := p.ReadNodes(period.ReadbackOptions{ReadFile: reads.Read, Cache: vc.reads}); err != nil {
		t.Fatal(err)
	}
	reads.n.Store(0)
	if again, ok := s.closeTotal(vc, p); !ok || again != total || reads.n.Load() != 0 {
		t.Errorf("the headline after the whole close was read: %v (%v), %d files read", again, ok, reads.n.Load())
	}
}
