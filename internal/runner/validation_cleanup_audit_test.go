package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A failed attempt to start the temp file never renames a replacement
// onto the old result. IV2 promises to leave files it did not rewrite.
// A directory at the temp path forces open to fail without depending on
// operating-system permissions (the same cleanup path handles I/O errors).
func TestAuditSensitivityPreservesOutputItCouldNotRewrite(t *testing.T) {
	o := isolationModel(t, isolationFiles, sensLapse+sensWL)
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(o.Out, "sensitivities", "fda_lapse", "scenario_1", "fda1", "aggregate_summary.csv")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file+tmpSuffix, 0o755); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o.Log = &log
	err = Run(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "1 of 2 sensitivities failed: fda_lapse") || !strings.Contains(err.Error(), filepath.Base(file)+tmpSuffix) {
		t.Fatalf("expected only fda_lapse to fail opening %s, got %v", filepath.Base(file)+tmpSuffix, err)
	}
	if !strings.Contains(log.String(), "sensitivity wl_only done") {
		t.Error("the later sensitivity did not finish")
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("prior output changed despite failure to start replacement: before=%d bytes, after=%d bytes, error=%v", len(before), len(after), err)
	}
}

// An output can fail after its temp file opens, too. Only a completed
// replacement belongs to the failed run's cleanup.
func TestOutputWatchPreservesOutputRefusedAtClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result.csv")
	before := []byte("value\n1\n")
	if err := os.WriteFile(path, before, 0o644); err != nil {
		t.Fatal(err)
	}
	watch, stop := watchOutputs(dir)
	defer stop()
	if err := writeOutput(path, []byte("value\nNaN\n")); err == nil || !strings.Contains(err.Error(), "is not a finite number") {
		t.Fatalf("expected CSV validation to refuse the replacement at close, got %v", err)
	}
	other := filepath.Join(dir, "other.csv")
	if err := writeOutput(other, before); err != nil {
		t.Fatal(err)
	}
	if err := watch.remove(existing(dir)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("previous result changed: before=%q, after=%q, error=%v", before, after, err)
	}
	if _, err := os.Stat(other); !os.IsNotExist(err) {
		t.Errorf("completed replacement left after cleanup: %v", err)
	}
	if tmp := tmpFiles(t, dir); len(tmp) != 0 {
		t.Errorf("temp files left: %v", tmp)
	}
}
