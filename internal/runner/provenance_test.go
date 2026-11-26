package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunLogProvenance: a line's header names every file its basis was read
// from (the extends chain) and the in-force file's own hash.
func TestRunLogProvenance(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	base := td + "/liability_assumptions_spia.yaml"
	child := filepath.Join(dir, "spia_child.yaml")
	if err := os.WriteFile(child, []byte("extends: "+base+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inforce := td + "/modelpoints_spia.csv"
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+
		"  - {name: spia, product: spia, inforce: "+inforce+", inforce_layout: "+td+"/inforce/actuarigo_spia.yaml, assumptions: "+child+"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o := Options{Projection: proj, Reserves: td + "/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "none", Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	want := hex.EncodeToString(sum[:])[:12]
	var basis, inf string
	for _, l := range strings.Split(log.String(), "\n") {
		switch {
		case strings.HasPrefix(l, "basis "):
			basis = l
		case strings.HasPrefix(l, "in-force "):
			inf = l
		}
	}
	if !strings.Contains(basis, child+" extends "+base) {
		t.Errorf("basis line %q does not name %s extends %s", basis, child, base)
	}
	if !strings.Contains(inf, "(sha256 "+want+"; layout ") {
		t.Errorf("in-force line %q: want the file's sha256 %s", inf, want)
	}
	// The header comes before the projection's notes.
	if h, g := strings.Index(log.String(), "== line spia"), strings.Index(log.String(), "grouped "); h < 0 || g >= 0 && g < h {
		t.Errorf("the header is not first:\n%s", log.String())
	}
}
