package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// tmpFiles lists the .tmp files under dir.
func tmpFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, tmpSuffix) {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func incompleteRun(out, lines string) Options {
	return Options{Projection: "../../testdata/projection.yaml", Lines: lines, Reserves: "none", Nonforfeiture: "none", Financials: "none",
		Out: out, PolicySummary: true, Detail: "all", LoadReport: true, RejectRows: true, Seriatim: true, Workers: 2, Batch: 3}
}

// A run that fails or is stopped leaves RUN_INCOMPLETE.txt with the reason,
// and no half-written file; one that finishes leaves neither.
func TestRunIncomplete(t *testing.T) {
	out := t.TempDir()
	if err := Run(context.Background(), incompleteRun(out, "preneed")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, IncompleteFile)); !os.IsNotExist(err) {
		t.Fatalf("a finished run left %s (%v)", IncompleteFile, err)
	}
	before, err := os.ReadFile(filepath.Join(out, "preneed", "policy_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}

	restore := projection.SetPanicForTest("A1_F50_G2")
	err = Run(context.Background(), incompleteRun(out, "preneed"))
	restore()
	if err == nil {
		t.Fatal("no error from the panicking run")
	}
	raw, _ := os.ReadFile(filepath.Join(out, IncompleteFile))
	if got := IncompleteReason(raw); !strings.Contains(got, "A1_F50_G2: internal error") || strings.Contains(got, "goroutine") {
		t.Errorf("failed run: reason %q", got)
	}
	if tmp := tmpFiles(t, out); len(tmp) != 0 {
		t.Errorf("failed run: temp files left: %v", tmp)
	}
	if after, _ := os.ReadFile(filepath.Join(out, "preneed", "policy_summary.csv")); string(after) != string(before) {
		t.Error("the failed run changed policy_summary.csv: a file it did not finish must stay as it was")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, incompleteRun(out, "preneed")); err == nil {
		t.Fatal("no error from the stopped run")
	}
	raw, _ = os.ReadFile(filepath.Join(out, IncompleteFile))
	if got := IncompleteReason(raw); got != "stopped by the user" {
		t.Errorf("stopped run: reason %q", got)
	}
	if tmp := tmpFiles(t, out); len(tmp) != 0 {
		t.Errorf("stopped run: temp files left: %v", tmp)
	}

	if err := Run(context.Background(), incompleteRun(out, "preneed")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, IncompleteFile)); !os.IsNotExist(err) {
		t.Errorf("the run after them left %s", IncompleteFile)
	}
}

// A run of one line into a folder keeps another line's outputs, and the
// user's own files.
func TestRunOneLineKeepsOthers(t *testing.T) {
	out := t.TempDir()
	if err := Run(context.Background(), incompleteRun(out, "preneed")); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(out, "notes.txt")
	os.WriteFile(mine, []byte("mine"), 0o644)
	if err := Run(context.Background(), incompleteRun(out, "term")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(out, "preneed", "aggregate_summary.csv"), filepath.Join(out, "term", "aggregate_summary.csv"), mine} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if tmp := tmpFiles(t, out); len(tmp) != 0 {
		t.Errorf("temp files left: %v", tmp)
	}
}
