package gui

import (
	"strings"
	"testing"
)

// Every key a product page starts blank or fills (formerly Required, UI02_2a)
// declares its blank meaning once, on its schema row (Blank), or says it in
// its help ("Blank: ..."), or keeps its Default when left out (Defaulted):
// the page shows it and pending note UI02_blank_values lists it.
func TestBlankDeclared(t *testing.T) {
	starts := map[string]bool{}
	for p := range productLayouts {
		for _, k := range blankKeys(p) {
			starts[k] = true
		}
	}
	for _, f := range assumptionFields {
		if !f.Fill && !starts[f.Key] || f.Defaulted && !starts[f.Key] {
			continue
		}
		if f.Blank == "" && !strings.Contains(f.Help, "Blank:") {
			t.Errorf("%s starts blank or is filled, but declares no blank meaning (Blank)", f.Key)
		}
	}
}
