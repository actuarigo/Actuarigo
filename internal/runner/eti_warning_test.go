package runner

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// WL L3: the run log warns once per line when extended term elections
// bought a pure endowment above the face, naming the policies and the
// first cells; nothing without.
func TestETIEndowmentWarning(t *testing.T) {
	line := projection.Line{Name: "wl", Product: projection.ProductWholeLife}
	if w := etiEndowmentWarning(line, &projection.Aggregate{}); w != "" {
		t.Errorf("none bought: %q", w)
	}
	total := &projection.Aggregate{ETIEndowmentAboveFace: &projection.CellTally{Cells: 2, FirstCells: []string{"A1", "A2"}, Policies: 1.5}}
	w := etiEndowmentWarning(line, total)
	for _, want := range []string{"warning     wl: 1.50 policies in 2 cells (A1, A2) elected extended term and bought a pure endowment above the face"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning %q, want %q", w, want)
		}
	}
}

// USL01_2b: with cap_pure_endowment_at_face the run log reports the value
// the cap left unused; nothing when the cap was not met.
func TestETICapWarning(t *testing.T) {
	line := projection.Line{Name: "wl", Product: projection.ProductWholeLife}
	if w := etiCapWarning(line, &projection.Aggregate{}); w != "" {
		t.Errorf("none capped: %q", w)
	}
	total := &projection.Aggregate{ETIEndowmentCapped: &projection.CellTally{Cells: 1, FirstCells: []string{"A1"}, Policies: 2}, ETIEndowmentUnused: 10.295906}
	want := "warning     wl: 2.00 policies in 1 cell (A1) elected extended term with a pure endowment capped at the face (cap_pure_endowment_at_face): 10.30 of cash value is left unused"
	if w := etiCapWarning(line, total); !strings.Contains(w, want) {
		t.Errorf("warning %q, want %q", w, want)
	}
}
