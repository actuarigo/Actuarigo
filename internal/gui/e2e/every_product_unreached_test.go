//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// Every product, Scale over inputs only some products give (owner,
// 2026-12-23): a schedule one universal life gives and the other does not,
// and a number with no default (the ART policy fee) one term product gives
// and the one with no post-level period does not. Scale and Add are offered;
// the field's quiet line and the sensitivity's page name the product not
// changed, once and with no warning; the save says nothing else; and the run
// scales the products that give the input and leaves the others as the base.
// On one product's page they are offered only on the product that gives it.
func TestEveryProductScalesOnlyThoseGiven(t *testing.T) {
	e := newEnvWith(t, act176Projection+"  - {name: level, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml, reserve_method: pv_cash_flows}\n")
	e.edit("liability_assumptions_ul.yaml", "\nuniversal_life:\n", "\nuniversal_life:\n  account_value_bonus_pct_by_policy_year: [0, 0.01]\n")
	os.Remove(filepath.Join(e.td, "sensitivities.yaml")) // the fixture's, of lines not here
	for name, base := range map[string]string{"one_ul": "ul", "one_ulsg": "ulsg"} {
		writeTo(t, filepath.Join(e.td, name+".yaml"), "format_version: 2\nextends: liability_assumptions_"+base+".yaml\n")
		e.addSens(name, base, filepath.Join(e.td, name+".yaml"))
	}
	file := filepath.Join(e.td, "every.yaml")
	writeTo(t, file, "format_version: 2\n")
	e.addSens("every", "", file)

	const bonus, fee = "universal_life.account_value_bonus_pct_by_policy_year", "post_level_term.art_policy_fee_annual"
	sel := func(key string) string { return "[id='field-" + key + "']" }
	for name, want := range map[string]bool{"one_ul": true, "one_ulsg": false} {
		e.coldOpen(sensRoute(name, strings.TrimPrefix(name, "one_"), "crediting"))
		if got := e.menuOf(sel(bonus)); slices.Contains(got, "scale") != want || slices.Contains(got, "add") != want {
			t.Errorf("%s: the menu offers %v, want Scale and Add %v", name, got, want)
		}
	}
	for _, c := range []struct{ section, key, x, says string }{
		{"crediting", bonus, "2", "each product's own × 2; not changed: ulsg (none given)"},
		{"features/post_level_term", fee, "2", "each product's own × 2; not changed: level (none given)"},
	} {
		said := `(document.querySelector(` + jsString(sel(c.key)+" [data-sens-result]") + `) || {}).textContent === ` + jsString(c.says)
		e.coldOpen(sensRoute("every", "", c.section))
		if got := e.menuOf(sel(c.key)); !slices.Contains(got, "scale") || !slices.Contains(got, "add") {
			t.Fatalf("%s: the menu offers %v", c.key, got)
		}
		e.sensPick(sel(c.key), "scale")
		e.wait(`!!document.querySelector(` + jsString(sel(c.key)+" input[data-operand]") + `)`)
		e.typeIn(sel(c.key)+" input[data-operand]", c.x)
		e.wait(said)
		var saved bool
		if e.js(saveClick, &saved); !saved {
			t.Fatalf("%s: not saved: %s", c.key, e.banners())
		}
		if b := e.banners(); strings.Contains(b, "will not run") {
			t.Errorf("%s: the save says %q", c.key, b)
		}
		e.coldOpen(sensRoute("every", "", c.section))
		e.wait(said) // opened again
	}
	e.coldOpen("/sensitivity/every")
	e.wait(`!!document.querySelector("[data-effect]")`)
	var effects []string
	e.js(`[...document.querySelectorAll("[data-effect]")].map((x) => x.textContent.trim()).filter((x) => /not changed/.test(x))`, &effects)
	slices.Sort(effects)
	if want := []string{"not changed: level (none given)", "not changed: ulsg (none given)"}; !slices.Equal(effects, want) {
		t.Errorf("the sensitivity's page says %q, want %q", effects, want)
	}
	e.screenshot("every_product_not_changed")
	e.noErrors("a scale some products are not reached by")

	// The run, against each reached product's own numbers typed.
	control := "format_version: 2\nsensitivities:\n  - name: every\n    lines:\n"
	for line, over := range map[string]string{
		"ul":   "extends: liability_assumptions_ul.yaml\nuniversal_life:\n  account_value_bonus_pct_by_policy_year: [0, 0.02]\n",
		"term": "extends: liability_assumptions_term_plt.yaml\npost_level_term:\n  art_policy_fee_annual: 130\n",
	} {
		writeTo(t, filepath.Join(e.td, "typed_"+line+".yaml"), over)
		control += "      " + line + ": typed_" + line + ".yaml\n"
	}
	writeTo(t, filepath.Join(e.td, "control.yaml"), control)
	if err := runner.CheckAllLinesFile(file); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	for _, s := range []string{"sensitivities", "control"} {
		if err := e.act112Run(filepath.Join(e.td, "e2e_projection.yaml"), "", filepath.Join(e.td, s+".yaml"), filepath.Join(out, s)); err != nil {
			t.Fatalf("the run of %s: %v", s, err)
		}
	}
	for line, scaled := range map[string]bool{"ul": true, "ulsg": false, "iswl": false, "term": true, "level": false} {
		read := func(dir ...string) string {
			raw, err := os.ReadFile(filepath.Join(append(append([]string{out}, dir...), line, "aggregate_cashflows.csv")...))
			if err != nil {
				t.Fatal(err)
			}
			return string(raw)
		}
		base, got := read("sensitivities"), read("sensitivities", "sensitivities", "every")
		if (got != base) != scaled {
			t.Errorf("%s: changed by the sensitivity %v, want %v", line, got != base, scaled)
		}
		if scaled && got != read("control", "sensitivities", "every") {
			t.Errorf("%s does not run as its numbers typed", line)
		}
	}
}
