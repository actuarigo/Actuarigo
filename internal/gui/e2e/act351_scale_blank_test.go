//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// ACT-351: Scale and Add on one number the loader has no default to apply
// them to (the discount rate) are not offered on a product that leaves it
// blank. On every product's page they are while one product gives it (owner,
// 2026-12-23), and not once none does: the run would stop. A number with a
// default (the lapse scale) offers them over a blank as before.
func TestACT351ScaleNeedsBase(t *testing.T) {
	e := newEnvWith(t, act176Projection)
	os.Remove(filepath.Join(e.td, "sensitivities.yaml")) // the fixture's, of lines not here
	for name, text := range map[string]string{"every": "format_version: 2\n", "one": "format_version: 2\nextends: liability_assumptions_ulsg.yaml\n"} {
		writeTo(t, filepath.Join(e.td, name+".yaml"), text)
	}
	e.addSens("every", "", filepath.Join(e.td, "every.yaml"))
	e.addSens("one", "ulsg", filepath.Join(e.td, "one.yaml"))
	check := func(name, line, section, key string, want bool) {
		t.Helper()
		e.coldOpen(sensRoute(name, line, section))
		menu := e.menuOf("[id='field-" + key + "']")
		if slices.Contains(menu, "scale") != want || slices.Contains(menu, "add") != want || !slices.Contains(menu, "value") {
			t.Errorf("%s, %s: the menu offers %v, want Scale and Add %v", name, key, menu, want)
		}
	}
	for i, blank := range [][]string{nil, {"ulsg"}, {"ul", "iswl", "term"}} { // the products left blank from here on
		for _, l := range blank {
			e.edit("liability_assumptions_"+l+".yaml", "\ndiscount_rate:", "\n# discount_rate:")
		}
		check("every", "", "modeling", "discount_rate", i < 2)
		check("one", "ulsg", "modeling", "discount_rate", i < 1)
		check("every", "", "lapse", "lapse.scalar", true)
		check("one", "ulsg", "lapse", "lapse.scalar", true)
	}
	e.noErrors("Scale over a blank")
}
