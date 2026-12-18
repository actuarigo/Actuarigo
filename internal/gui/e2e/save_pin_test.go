//go:build e2e

package e2e

// Decision 3 for a product over a base: a value the file held as its own
// when opened, typed equal to the base's, is written (a pin), as main
// writes it: never left out to follow the base. A number (an endowment's
// accumulation rate) and a part of a block (dynamic lapse's sensitivity).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveKeepsAPinEqualToTheBase(t *testing.T) {
	e := moreEnv(t)
	// The endowment's own accumulation rate is 0.037; its base's 0.035.
	acc := `[data-rate="dividends.accumulation_rate"] [data-rate-part=rate]`
	e.moreOpen("/product/endowment/dividends/option", acc)
	e.typeIn(acc+" input", "0.035")
	var saved bool
	e.js(saveClick, &saved)
	if got := e.readFile("more_endow.yaml"); !saved || !strings.Contains(got, "accumulation_rate: 0.035") {
		t.Errorf("the accumulation rate typed equal to the base's (saved %v):\n%s", saved, got)
	}

	// A UL over a base with dynamic lapse on, its own sensitivity 11; the
	// base's 10.
	w := func(name, text string) {
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("more_ul_parent.yaml", "format_version: 2\nextends: liability_assumptions_ul.yaml\nbasis_name: more_ul_parent\nlapse:\n  dynamic:\n    market_rate: {tenor: 5y, scalar: 1.0, spread: -0.01}\n    sensitivity: 10\n    floor: 0.5\n    cap: 3.0\n")
	w("more_ul.yaml", "format_version: 2\nextends: more_ul_parent.yaml\nbasis_name: more_ul_dynamic_base\nlapse:\n  dynamic:\n    sensitivity: 11\n")
	sel := `[data-dynamic-lapse] [data-dyn='sensitivity']`
	e.moreOpen("/product/ul/lapse/dynamic", sel)
	e.typeIn(sel+" input", "10")
	e.js(saveClick, &saved)
	got := e.readFile("more_ul.yaml")
	if !saved || !strings.Contains(got, "dynamic") || !strings.Contains(got, "sensitivity: 10") {
		t.Errorf("dynamic lapse's own sensitivity typed equal to the base's (saved %v):\n%s", saved, got)
	}
}
