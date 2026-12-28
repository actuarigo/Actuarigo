//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// act176Projection has the lines whose schedules by policy year ACT-176
// names: two universal lives, an interest-sensitive whole life and a term
// with a post-level term.
const act176Projection = `valuation_date: 2026-01-31
horizon_years: 20
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml, reserve_method: pv_cash_flows}
  - {name: ulsg, product: ul, inforce: modelpoints_ulsg.csv, inforce_layout: inforce/actuarigo_ulsg.yaml, assumptions: liability_assumptions_ulsg.yaml, reserve_method: pv_cash_flows}
  - {name: iswl, product: iswl, inforce: modelpoints_iswl.csv, inforce_layout: inforce/actuarigo_iswl.yaml, assumptions: liability_assumptions_iswl.yaml, reserve_method: pv_cash_flows}
  - {name: term, product: term, inforce: modelpoints_term_plt.csv, inforce_layout: inforce/actuarigo_term_plt.yaml, assumptions: liability_assumptions_term_plt.yaml, reserve_method: pv_cash_flows}
`

// edit replaces old, which the file must hold, in a file of the model.
func (e *env) edit(name, old, now string) {
	e.t.Helper()
	p := filepath.Join(e.td, name)
	raw, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(raw), old) {
		e.t.Fatalf("%s does not hold %q (%v)", name, old, err)
	}
	if err := os.WriteFile(p, []byte(strings.Replace(string(raw), old, now, 1)), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// menuOf opens the source menu of the field at sel, reads its choices'
// values and closes it.
func (e *env) menuOf(sel string) []string {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.clickSel(sel + " .src")
	e.wait(`!!document.querySelector(".kmenu button")`)
	var out []string
	e.js(`(() => { const m = document.querySelector(".kmenu"); const xs = [...m.querySelectorAll(":scope button")].map((b) => b.dataset.value);
		document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true })); return xs; })()`, &out)
	return out
}

// Every product, Scale and Add on an input that is a schedule by policy
// year (ACT-176, K06): saved, read back from disk, and run as each
// product's own schedule scaled by hand. (Where only some give one:
// TestEveryProductScalesOnlyThoseGiven.)
func TestEveryProductScalesSchedules(t *testing.T) {
	e := newEnvWith(t, act176Projection)
	const bonus = "account_value_bonus_pct_by_policy_year: [0, 0, 0.01, 0.015]"
	e.edit("liability_assumptions_ul.yaml", "\nuniversal_life:\n", "\nuniversal_life:\n  "+bonus+"\n")
	os.Remove(filepath.Join(e.td, "sensitivities.yaml")) // the fixture's, of lines not here
	e.addSens("every", "", filepath.Join(e.td, "every.yaml"))
	file := filepath.Join(e.td, "every.yaml")
	os.WriteFile(file, []byte("format_version: 2\npost_level_term:\n  deterioration_method: cohort\n"), 0o644)
	sel := func(key string) string { return "[id='field-" + key + "']" }
	open := func(section string) {
		t.Helper()
		e.open("/sensitivities/all")
		e.open(sensRoute("every", "", section))
		e.wait(`!!document.querySelector("#sens-head") && !!document.querySelector(".kpage")`)
	}

	const bonusKey = "universal_life.account_value_bonus_pct_by_policy_year"
	open("crediting")
	if got := e.menuOf(sel(bonusKey)); !slices.Contains(got, "scale") || !slices.Contains(got, "add") {
		t.Errorf("one of two universal lifes gives a bonus: the menu offers %v", got)
	}
	one := filepath.Join(e.td, "one.yaml")
	os.WriteFile(one, []byte("format_version: 2\nextends: liability_assumptions_ulsg.yaml\n"), 0o644)
	e.openSens("one", "ulsg", one, "crediting")
	if got := e.menuOf(sel(bonusKey)); slices.Contains(got, "scale") || slices.Contains(got, "add") || !slices.Contains(got, "value") {
		t.Errorf("the one product gives no bonus: its menu offers %v", got)
	}
	// An empty list, as a new product's file writes it, is none too: an
	// operator over it would save and change nothing.
	const empty = "account_value_bonus_pct_by_policy_year: []"
	e.edit("liability_assumptions_ulsg.yaml", "\nuniversal_life:\n", "\nuniversal_life:\n  "+empty+"\n")
	e.open("/sensitivities/all")
	e.reload()
	e.open(sensRoute("one", "ulsg", "crediting"))
	e.wait(`!!document.querySelector("#sens-head") && !!document.querySelector("` + sel(bonusKey) + `")`)
	if got := e.menuOf(sel(bonusKey)); slices.Contains(got, "scale") || slices.Contains(got, "add") || !slices.Contains(got, "value") {
		t.Errorf("the one product's bonus is an empty list: its menu offers %v", got)
	}
	e.edit("liability_assumptions_ulsg.yaml", empty, bonus)

	changes := []struct{ section, key, op, x string }{
		{"charges", "universal_life.charges.per_1000_face_monthly_by_policy_year", "scale", "1.04"},
		{"premiums", "universal_life.premium_persistency_by_policy_year", "scale", "0.9"},
		{"crediting", bonusKey, "add", "0.002"},
		{"features/surrender", "interest_sensitive_whole_life.surrender_charge_by_policy_year", "scale", "1.09"},
		{"features/post_level_term", "post_level_term.excess_lapse_reference", "add", "0.003"},
	}
	for _, c := range changes {
		open(c.section)
		e.wait(`!!document.querySelector("` + sel(c.key) + ` .num[data-source=base]")`)
		if got := e.menuOf(sel(c.key)); !slices.Contains(got, "scale") || !slices.Contains(got, "add") {
			t.Fatalf("%s: the menu offers %v", c.key, got)
		}
		e.sensPick(sel(c.key), c.op)
		e.wait(`!!document.querySelector("` + sel(c.key) + ` input[data-operand]")`)
		e.typeIn(sel(c.key)+" input[data-operand]", c.x)
		var saved bool
		e.js(saveClick, &saved)
		if !saved {
			t.Fatalf("%s: %s %s is not saved", c.key, c.op, c.x)
		}
		open(c.section)
		e.wait(`!!document.querySelector("` + sel(c.key) + ` input[data-operand=` + c.op + `]")`)
		var back string
		e.js(`document.querySelector("`+sel(c.key)+` input[data-operand]").value`, &back)
		if back != c.x {
			t.Errorf("%s reopens at %q, not %s", c.key, back, c.x)
		}
	}
	if got := sensKeys(t, file); !strings.Contains(got, "deterioration_method: cohort") {
		t.Errorf("the file lost what it held: %s", got)
	}
	e.noErrors("schedules scaled")
	if err := runner.CheckAllLinesFile(file); err != nil {
		t.Fatal(err)
	}

	// The control: each product's own file, the schedules worked out here.
	scaled := func(by float64, xs ...float64) string {
		return act176List(xs, func(x float64) float64 { return x * by })
	}
	added := func(by float64, xs ...float64) string {
		return act176List(xs, func(x float64) float64 { return x + by })
	}
	control := map[string]string{
		"ul": "universal_life:\n  account_value_bonus_pct_by_policy_year: " + added(0.002, 0, 0, 0.01, 0.015) +
			"\n  charges:\n    per_1000_face_monthly_by_policy_year: " + scaled(1.04, 0.07, 0.07, 0.07, 0.07, 0.07, 0.07, 0.07, 0.07, 0.07, 0.07, 0) +
			"\n  premium_persistency_by_policy_year:\n    - {plan: ULP, value: " + scaled(0.9, 1, 0.9, 0.85, 0.8) + "}\n    - {value: " + scaled(0.9, 1) + "}\n",
		"iswl": "interest_sensitive_whole_life:\n  surrender_charge_by_policy_year: " + scaled(1.09, 0.08, 0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01) + "\n",
		"term": "post_level_term:\n  deterioration_method: cohort\n  excess_lapse_reference: " + added(0.003, 0.03) + "\n",
	}
	control["ulsg"] = control["ul"]
	bases := map[string]string{"ul": "liability_assumptions_ul.yaml", "ulsg": "liability_assumptions_ulsg.yaml",
		"iswl": "liability_assumptions_iswl.yaml", "term": "liability_assumptions_term_plt.yaml"}
	sens := "format_version: 2\nsensitivities:\n  - name: every\n    lines:\n"
	for line, base := range bases {
		raw, _ := os.ReadFile(filepath.Join(e.td, base))
		_, name, _ := strings.Cut(string(raw), "\nbasis_name: ")
		name, _, _ = strings.Cut(name, "\n")
		os.WriteFile(filepath.Join(e.td, "control_"+line+".yaml"), []byte("extends: "+base+"\nbasis_name: "+name+"+every\n"+control[line]), 0o644)
		sens += "      " + line + ": control_" + line + ".yaml\n"
	}
	os.WriteFile(filepath.Join(e.td, "control_sens.yaml"), []byte(sens), 0o644)
	out := t.TempDir()
	for _, s := range []string{"sensitivities", "control_sens"} {
		if err := e.act112Run(filepath.Join(e.td, "e2e_projection.yaml"), "", filepath.Join(e.td, s+".yaml"), filepath.Join(out, s)); err != nil {
			t.Fatalf("the run of %s: %v", s, err)
		}
	}
	page, hand := filepath.Join(out, "sensitivities", "sensitivities", "every"), filepath.Join(out, "control_sens", "sensitivities", "every")
	// Every number the same: only the files naming the inputs (their
	// format versions, the overrides applied) differ.
	for _, l := range strings.Split(act112SameOutputs(t, page, hand), "\n") {
		if l != "" && !strings.HasSuffix(l, "aggregate_summary.csv") && !strings.HasSuffix(l, "load_report.csv") {
			t.Errorf("the scaled schedules do not run as the control: %s", l)
		}
	}
	for line := range bases {
		base, _ := os.ReadFile(filepath.Join(out, "sensitivities", line, "aggregate_cashflows.csv"))
		got, _ := os.ReadFile(filepath.Join(page, line, "aggregate_cashflows.csv"))
		if len(got) == 0 || string(base) == string(got) {
			t.Errorf("%s: the sensitivity runs as the base", line)
		}
	}
}

func act176List(xs []float64, f func(float64) float64) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strconv.FormatFloat(f(x), 'f', -1, 64)
	}
	return "[" + strings.Join(out, ", ") + "]"
}
