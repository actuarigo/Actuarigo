package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The period subcommand is behind the valuations: list: a model without it
// is refused; with it, list reads the valuation's closes folder; with two
// valuations, -valuation names one, and left out the error names both
// (EB2a §1.3).
func TestPeriodCommand(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	line := "lines_of_business:\n  - name: term\n    product: term\n    inforce: " + filepath.Join(td, "modelpoints_term.csv") +
		"\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, "liability_assumptions_term.yaml") + "\n"
	off := filepath.Join(dir, "off.yaml")
	if err := os.WriteFile(off, []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n"+line), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := periodCommand([]string{"list", "-model", off}, &out); err == nil || err.Error() != "this model lists no valuation" {
		t.Errorf("flag off: %v", err)
	}
	on := filepath.Join(dir, "on.yaml")
	if err := os.WriteFile(filepath.Join(dir, "reporting.yaml"), []byte("format_version: 1\ncloses: periods\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(on, []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nvaluations: [{name: re, file: reporting.yaml}]\n"+line), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := periodCommand([]string{"list", "-model", on}, &out); err != nil || !strings.Contains(out.String(), "No periods in") {
		t.Errorf("list: %v %q", err, out.String())
	}
	if err := periodCommand([]string{"run", "-model", on}, &out); err == nil || !strings.Contains(err.Error(), "-date") {
		t.Errorf("run without a date: %v", err)
	}
	if err := periodCommand([]string{"bogus", "-model", on}, &out); err == nil || !strings.Contains(err.Error(), "unknown period command") {
		t.Errorf("bogus: %v", err)
	}
	two := filepath.Join(dir, "two.yaml")
	if err := os.WriteFile(filepath.Join(dir, "life.yaml"), []byte("format_version: 1\ncloses: life_closes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, []byte("valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nvaluations: [{name: re, file: reporting.yaml}, {name: life, file: life.yaml}]\n"+line), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, verb := range []string{"new", "run", "sign", "verify", "list", "reopen"} {
		if err := periodCommand([]string{verb, "-model", two, "-date", "2026-01-31"}, &out); err == nil || !strings.Contains(err.Error(), "re, life") {
			t.Errorf("%s with two valuations and none named: %v", verb, err)
		}
	}
	out.Reset()
	if err := periodCommand([]string{"list", "-model", two, "-valuation", "life"}, &out); err != nil || !strings.Contains(out.String(), filepath.Join(dir, "life_closes")) {
		t.Errorf("list -valuation life: %v %q", err, out.String())
	}
	if err := periodCommand([]string{"list", "-model", two, "-valuation", "nope"}, &out); err == nil || !strings.Contains(err.Error(), "no valuation nope") {
		t.Errorf("an unknown valuation: %v", err)
	}
}
