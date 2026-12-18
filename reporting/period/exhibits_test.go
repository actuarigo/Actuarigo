package period

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeExhibits is a workbook builder that writes who signed, or fails.
type fakeExhibits struct {
	fail  error
	calls []ExhibitClose
}

func (w *fakeExhibits) Workbook(c ExhibitClose) ([]byte, error) {
	w.calls = append(w.calls, c)
	if w.fail != nil {
		return nil, w.fail
	}
	return []byte("workbook of " + c.Valuation + " " + c.Date + " signed by " + c.SignedBy + " at " + c.SignedAt), nil
}

// readWorkbook is the close's workbook and whether its sum file holds its
// SHA-256 and name.
func readWorkbook(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no workbook: %v", err)
	}
	sum, err := os.ReadFile(path + WorkbookSumSuffix)
	if err != nil {
		t.Fatalf("no sum: %v", err)
	}
	h := sha256.Sum256(raw)
	if want := hex.EncodeToString(h[:]) + "  " + filepath.Base(path) + "\n"; string(sum) != want {
		t.Errorf("the sum file is %q, want %q", sum, want)
	}
	return string(raw)
}

// VX: a run writes the close's workbook beside its results, with its
// SHA-256; sign-off writes it again, signed, before the close is hashed
// (SIGNED covers it and Verify passes); re-open keeps the signed one in
// results_signed/ and the next run writes its own.
func TestCloseWorkbook(t *testing.T) {
	m, setup := fixture(t, testPlan)
	w := &fakeExhibits{}
	f, err := Open(setup, m.Projection, Options{Version: "test", Workers: 1, Exhibits: w, now: func() time.Time { return time.Date(2026, 2, 3, 9, 12, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	name := WorkbookName(setup.Name, "2026-01-31")
	if setup.Name == "" || p.WorkbookPath() != filepath.Join(p.Dir, name) {
		t.Fatalf("the workbook's path: %q (valuation %q)", p.WorkbookPath(), setup.Name)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.WorkbookNotWritten != "" {
		t.Errorf("not written: %s", res.WorkbookNotWritten)
	}
	if got := readWorkbook(t, p.WorkbookPath()); got != "workbook of "+setup.Name+" 2026-01-31 signed by  at " {
		t.Errorf("the run's workbook: %q", got)
	}
	if c := w.calls[len(w.calls)-1]; c.Dir != p.Dir || c.Model != m.Projection {
		t.Errorf("the builder was handed %+v", c)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	signed, err := f.Get("2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if got := readWorkbook(t, signed.WorkbookPath()); got != "workbook of "+setup.Name+" 2026-01-31 signed by A. Actuary at 2026-02-03T09:12:00Z" {
		t.Errorf("the signed workbook: %q", got)
	}
	h, err := Hash(signed.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := signed.Signed(); s != h {
		t.Errorf("SIGNED %s, the folder hashes to %s", s, h)
	}
	// The hash covers the workbook: changed, the close no longer verifies.
	if _, err := f.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	before, _ := os.ReadFile(signed.WorkbookPath())
	if err := os.WriteFile(signed.WorkbookPath(), []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Verify(context.Background(), "2026-01-31"); err == nil || !strings.Contains(err.Error(), "has changed since sign-off") {
		t.Errorf("an edited workbook verified: %v", err)
	}
	if err := os.WriteFile(signed.WorkbookPath(), before, 0o644); err != nil {
		t.Fatal(err)
	}
	re, err := f.Reopen("2026-01-31", "a restatement")
	if err != nil {
		t.Fatal(err)
	}
	if got := readWorkbook(t, filepath.Join(re.Dir, SignedResultsFolder, name)); !strings.Contains(got, "signed by A. Actuary") {
		t.Errorf("the kept signed workbook: %q", got)
	}
	if _, err := re.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := readWorkbook(t, re.WorkbookPath()); strings.Contains(got, "A. Actuary") {
		t.Errorf("the re-run's workbook is the signed one: %q", got)
	}
}

// VX §4: a workbook that cannot be written does not fail the run (its
// reason is the run log's last line and the result's) and leaves none; it
// stops a sign-off with nothing changed.
func TestCloseWorkbookNotWritten(t *testing.T) {
	m, setup := fixture(t, testPlan)
	w := &fakeExhibits{fail: errors.New("the disk is full")}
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
	if !strings.Contains(res.WorkbookNotWritten, "was not written: the disk is full") {
		t.Errorf("the run's line: %q", res.WorkbookNotWritten)
	}
	if log, _ := os.ReadFile(filepath.Join(p.Dir, RunLogFile)); !strings.HasSuffix(string(log), res.WorkbookNotWritten+"\n") {
		t.Errorf("the run log does not end with it:\n%s", log)
	}
	if _, err := os.Stat(p.WorkbookPath()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a workbook was left: %v", err)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "is not signed: the results workbook") {
		t.Fatalf("sign-off went on: %v", err)
	}
	if _, err := os.Stat(filepath.Join(setup.Periods, "2026-01-31.tmp", PeriodFile)); err != nil {
		t.Errorf("the close is no longer open: %v", err)
	}
	if s, _ := p.Signed(); s != "" {
		t.Errorf("SIGNED written: %q", s)
	}
	// Fixed, sign-off goes on.
	w.fail = nil
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
}

// A run removes an older run's workbook before it starts.
func TestCloseWorkbookRemovedAtRun(t *testing.T) {
	m, setup := fixture(t, testPlan)
	f := open(t, setup, m)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.WorkbookPath(), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.WorkbookPath()+WorkbookSumSuffix, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{p.WorkbookPath(), p.WorkbookPath() + WorkbookSumSuffix} {
		if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s left with no builder: %v", f, err)
		}
	}
}
