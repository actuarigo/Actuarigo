package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunFileRoundTripAndPaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config", "run.yaml")
	want := DefaultRunFile()
	want.Nonforfeiture = "none"
	want.Lines = []string{"term", "preneed"}
	want.Detail = "A1,B2"
	want.Workers = 3
	if err := SaveRunFile(path, want); err == nil {
		t.Fatal("saving into a missing folder should fail")
	}
	path = filepath.Join(dir, "run.yaml")
	if err := SaveRunFile(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRunFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Projection != want.Projection || got.Nonforfeiture != "none" || got.Detail != "A1,B2" ||
		got.Workers != 3 || !got.PolicySummary || len(got.Lines) != 2 || got.Lines[0] != "term" {
		t.Fatalf("round trip: got %+v, want %+v", got, want)
	}

	o := got.Options(path)
	if o.Projection != filepath.Join(dir, "projection.yaml") {
		t.Errorf("projection resolved to %q", o.Projection)
	}
	if o.Out != filepath.Join(filepath.Dir(dir), "output") {
		t.Errorf("out resolved to %q", o.Out)
	}
	if o.Nonforfeiture != "none" || o.Lines != "term,preneed" {
		t.Errorf("got nonforfeiture %q, lines %q", o.Nonforfeiture, o.Lines)
	}
	// load_report is on unless the file turns it off; reject_rows is off
	// unless it turns it on. Neither is written while at its default.
	if !o.LoadReport || o.RejectRows {
		t.Errorf("defaults: load report %v, reject rows %v", o.LoadReport, o.RejectRows)
	}
	if raw, _ := os.ReadFile(path); strings.Contains(string(raw), "load_report") || strings.Contains(string(raw), "reject_rows") {
		t.Errorf("defaults written:\n%s", raw)
	}
	off := false
	want.LoadReport, want.RejectRows = &off, true
	if err := SaveRunFile(path, want); err != nil {
		t.Fatal(err)
	}
	if got, err = LoadRunFile(path); err != nil {
		t.Fatal(err)
	}
	if o := got.Options(path); o.LoadReport || !o.RejectRows {
		t.Errorf("load report %v, reject rows %v; want off, on", o.LoadReport, o.RejectRows)
	}
}

func TestLoadRunFileRejectsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.yaml")
	if err := writeFile(path, "projection: p.yaml\nreserve: r.yaml\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRunFile(path); err == nil {
		t.Fatal("expected an error for the misspelt key")
	}
}

func writeFile(path, s string) error { return os.WriteFile(path, []byte(s), 0o644) }

// A run file that starts with a byte-order mark reads as without it, and
// saving it keeps the mark.
func TestRunFileByteOrderMark(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.yaml")
	want := DefaultRunFile()
	if err := SaveRunFile(path, want); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	marked := "\ufeff" + string(raw)
	if err := os.WriteFile(path, []byte(marked), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRunFile(path)
	if err != nil || got.Projection != want.Projection || got.Financials != want.Financials {
		t.Fatalf("%+v, %v", got, err)
	}
	if err := SaveRunFile(path, got); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(path); string(after) != marked {
		t.Errorf("saved with no change: %.80q", after)
	}
}
