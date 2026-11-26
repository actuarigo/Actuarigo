package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A Sunset layout without channel, read by a line whose basis has a
// channel lapse scalar and uw_class mortality rules, reports channel as a
// missing attribute (the run stops) and uw_class as a missing field (its
// rules never match).
func TestLayoutNeeds(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(td, "inforce", "sunset_preneed.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "  channel: {column: CHANNEL}\n", "", 1)
	if text == string(raw) {
		t.Fatal("no channel attribute to take out")
	}
	layoutPath := filepath.Join(dir, "sunset.yaml")
	os.WriteFile(layoutPath, []byte(text), 0o644)
	basis := "extends: " + filepath.Join(td, "liability_assumptions.yaml") + "\n" +
		"mortality:\n  scalar:\n    - {uw_class: preferred, value: 0.9}\n    - {value: 1}\n" +
		"lapse:\n  scalar:\n    - {channel: FH, value: 1.2}\n    - {value: 1}\n"
	os.WriteFile(filepath.Join(dir, "basis.yaml"), []byte(basis), 0o644)
	proj := filepath.Join(dir, "projection.yaml")
	os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: sunset, product: preneed, inforce: "+filepath.Join(td, "inforce", "sunset_preneed.txt")+", inforce_layout: sunset.yaml, assumptions: basis.yaml}\n"+
		"  - {name: other, product: preneed, inforce: "+filepath.Join(td, "inforce", "sunset_preneed.txt")+", inforce_layout: sunset.yaml, assumptions: "+filepath.Join(td, "liability_assumptions.yaml")+"}\n"), 0o644)
	lines, err := projectionLines(proj)
	if err != nil {
		t.Fatal(err)
	}
	layout, err := projection.LoadInforceLayout(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	got := needsOf(nil, proj, lines, []string{"sunset", "other"}, layout)
	if len(got) != 1 || got[0].Line != "sunset" || len(got[0].Missing) != 2 {
		t.Fatalf("needs %+v", got)
	}
	f, a := got[0].Missing[0], got[0].Missing[1]
	if f.Name != "uw_class" || f.Kind != "field" || f.Effect != "the rules on underwriting class never match; every record takes the others" {
		t.Errorf("field %+v", f)
	}
	if a.Name != "channel" || a.Kind != "attribute" || a.Effect != "the run will stop: the assumptions vary by channel" {
		t.Errorf("attribute %+v", a)
	}
	// The full Sunset layout declares channel: only uw_class is missing.
	full, _ := projection.LoadInforceLayout(filepath.Join(td, "inforce", "sunset_preneed.yaml"))
	if got := needsOf(nil, proj, lines, []string{"sunset"}, full); len(got) != 1 || len(got[0].Missing) != 1 || got[0].Missing[0].Name != "uw_class" {
		t.Errorf("full layout: %+v", got)
	}
}
