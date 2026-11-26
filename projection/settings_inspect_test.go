package projection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInspectSettingsRetainsStructureOnValidationError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 1\ntime_step: monthly\nvaluations: [{name: v, file: v.yaml}]\nlines_of_business:\n  - {name: term, product: term, inforce: a.csv, inforce_layout: a.yaml, assumptions: a.yaml}\nstructure: {blocks: blocks.yaml}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(filepath.Dir(p), "blocks.yaml"), []byte("blocks:\n - {name: a, entity: company, fungibility: pooled, lines: [term]}\n - {name: b, entity: company, fungibility: pooled, lines: [term]}\n"), 0o644)
	view, err := InspectSettings(p)
	if err == nil || view == nil || !strings.Contains(err.Error(), "exactly one block") || view.Structure == nil || !view.ReportingOn() {
		t.Fatalf("inspection: %+v %v", view, err)
	}
	strict, err := LoadSettings(p)
	if err == nil || strict.Structure != nil || strict.ReportingOn() {
		t.Fatalf("strict loader returned invalid settings: %+v %v", strict, err)
	}
}

func TestInspectSettingsUnreadableReturnsEmptyView(t *testing.T) {
	view, err := InspectSettings(filepath.Join(t.TempDir(), "missing.yaml"))
	if err == nil || view == nil || view.Structure != nil || view.ReportingOn() {
		t.Fatalf("unreadable inspection: %+v %v", view, err)
	}
}
