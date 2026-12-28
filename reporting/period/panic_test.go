package period

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// panicExhibits is a workbook builder that panics while on.
type panicExhibits struct{ on bool }

func (w *panicExhibits) Workbook(ExhibitClose) ([]byte, error) {
	if w.on {
		var none []int
		_ = none[len(none)]
	}
	return []byte("workbook"), nil
}

// panicLadder is an analysis of change that panics while on.
type panicLadder struct{ on bool }

func (l *panicLadder) Ladder(*LadderBase) (*LadderPlan, error) {
	if l.on {
		panic("the ladder broke")
	}
	return nil, nil
}

// A panic in the workbook's builder is a workbook not written, as its error
// would be: the run finishes with its requirements and results, says so in
// one line, and keeps the stack in the run log; a sign-off stops with
// nothing changed.
func TestWorkbookPanicIsNotWritten(t *testing.T) {
	m, setup := fixture(t, testPlan)
	w := &panicExhibits{on: true}
	f, err := Open(setup, m.Projection, Options{Version: "test", Workers: 1, Exhibits: w})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("the run failed: %v", err)
	}
	if line := res.WorkbookNotWritten; !strings.Contains(line, "was not written: internal error: ") || strings.Contains(line, "\n") {
		t.Errorf("the run's line: %q", line)
	}
	if log, _ := os.ReadFile(filepath.Join(p.Dir, RunLogFile)); !strings.Contains(string(log), "was not written: internal error: ") || !strings.Contains(string(log), "panic_test.go") {
		t.Errorf("the run log has no internal error with its stack:\n%s", log)
	}
	if _, _, err := p.Waiting(); err != nil {
		t.Errorf("the close does not read as run: %v", err)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "is not signed: the results workbook") {
		t.Fatalf("sign-off went on: %v", err)
	}
	if s, _ := p.Signed(); s != "" || !p.Open() {
		t.Errorf("the close is signed %q, open %v", s, p.Open())
	}
	w.on = false
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
}

// A panic in a close's run outside its nodes is the run's error: the close
// stays open, reads as not run and cannot be signed, no work folder is
// left, and the next run goes on.
func TestRunPanicIsAnError(t *testing.T) {
	m, setup := fixture(t, testPlan)
	l := &panicLadder{}
	f, err := Open(setup, m.Projection, Options{Version: "test", Workers: 1, Ladder: l})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	// An earlier run's requirements do not outlive the failed one.
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	l.on = true
	res, err := p.Run(context.Background())
	if err == nil || res != nil || !strings.HasPrefix(err.Error(), "period 2026-01-31: internal error: the ladder broke\n") {
		t.Fatalf("the run: %+v, error %v", res, err)
	}
	if _, _, err := p.Waiting(); err == nil || !strings.Contains(err.Error(), "has not been run") {
		t.Errorf("the close reads as run: %v", err)
	}
	if err := p.Sign("A. Actuary"); err == nil {
		t.Error("a close whose run stopped was signed")
	}
	if _, err := os.Stat(filepath.Join(p.Dir, WorkFolder)); !os.IsNotExist(err) {
		t.Errorf("the work folder was left: %v", err)
	}
	l.on = false
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatalf("the next run: %v", err)
	}
}
