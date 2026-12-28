//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ACT-487: with a yes/no left out of the file whose blank is not no for
// every product, its page (a product's own and a one-product sensitivity's)
// marks what the run uses. What it uses is found by running the file against
// the key typed both ways.
func TestYesNoAbsentShownAsRun(t *testing.T) {
	const (
		fdaContract = "account_value:\n  contract:\n    "
		fiaContract = "fixed_indexed_annuity:\n  contract:\n    "
		mvaTerms    = "market_rate: {rate: 0.05}, floor: -0.10, cap: 0.10}  # kept too\n"
		glwbTerms   = "withdrawal_pct_by_age: [{age: 50, value: 0.035}], utilization_by_policy_year: [0.0, 0.3, 0.6]}  # kept too\n"
	)
	mva := func(e *env) *env {
		e.wait(`!!document.querySelector("[id$='.market_value_adjustment'] [data-mva-edit], [data-part='renews']")`)
		e.js(`(() => { if (!document.querySelector("[data-part='renews']")) document.querySelector("[data-mva-edit]").click(); return true; })()`, nil)
		return e
	}
	for _, c := range []struct {
		name, line, base, section string
		key                       string // the yes/no's own key
		body                      string // the block, KEY where the yes/no goes
		row                       string
		open                      func(*env) *env
	}{
		{"FDA MVA", "fda", "liability_assumptions_fda.yaml", "features/mva", "renews",
			fdaContract + "market_value_adjustment: {period_months: 12, KEY" + mvaTerms, "[data-part='renews']", mva},
		{"FDA MVA, its period left out", "fda", "liability_assumptions_fda.yaml", "features/mva", "renews",
			fdaContract + "market_value_adjustment: {KEY" + mvaTerms, "[data-part='renews']", mva},
		{"FIA MVA", "fia", "liability_assumptions_fia.yaml", "features/mva", "renews",
			fiaContract + "market_value_adjustment: {period_months: 12, reference_rate: 0.03, KEY" + mvaTerms, "[data-part='renews']", mva},
		{"ISWL MVA", "iswl", "iswl_mva.yaml", "features/surrender", "renews",
			"interest_sensitive_whole_life:\n  accumulation_rate: {guarantee_months: 12}\n  market_value_adjustment: {KEY" + mvaTerms, "[data-part='renews']", mva},
		{"income rider roll-up", "fda", "liability_assumptions_fda.yaml", "riders/0", "until_first_withdrawal",
			fdaContract + "glwb: {roll_up: {KEYrate: 0.05, years: 10}, " + glwbTerms, "[data-row='roll_up.until_first_withdrawal']", nil},
		{"income rider step-ups", "fda", "liability_assumptions_fda.yaml", "riders/0", "ratchet_after_withdrawals",
			fdaContract + "glwb: {KEY" + glwbTerms, "[data-row='ratchet_after_withdrawals']", nil},
		{"critical illness rider", "rwl", "riders_wl.yaml", "riders/0", "residual_death_benefit",
			"riders:\n  - {name: CI_ACC, kind: accelerated_ci, KEYincidence: {table: riders/ci_incidence.csv}, premium_per_1000: {table: riders/ci_prem_per_1000.csv}, to_age: 75}  # kept too\n" +
				"  - {name: CI_CONT, kind: claim_cost}\n  - {name: CI_FULL, kind: claim_cost}\n",
			"[data-row='residual_death_benefit']", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			const product = "act487.yaml"
			var e *env
			own := func(proj, base string) string {
				return strings.NewReplacer("modelpoints_iswl.csv", "modelpoints_iswl_mva.csv", "assumptions: "+base+",", "assumptions: "+product+",").Replace(proj)
			}
			if c.line == "rwl" {
				e = newItemSrcEnv(t)
				e.writeTable("e2e_projection.yaml", own(e.readFile("e2e_projection.yaml"), c.base))
			} else {
				e = newEnvWith(t, own(e2eProjection, "liability_assumptions_"+c.line+".yaml"))
			}
			body := func(typed string) string { return "# Kept.\n" + strings.Replace(c.body, "KEY", typed, 1) }
			absent := e.over(product, c.base, body(""))
			// run is the line on a file, as the line's own (a product's) or as a
			// one-product sensitivity over it.
			run := func(file string, sens bool) map[string][]byte {
				if sens {
					return e.resetRun(c.line, filepath.Join(e.td, file), false)
				}
				out := map[string][]byte{}
				for name, text := range act258Numbers(t, e.moreRun(c.line, "assumptions: "+product+",", file)) {
					if name != "load_report.csv" { // names the file's keys, no result
						out[name] = []byte(text)
					}
				}
				return out
			}
			typed := map[bool]map[string]map[string][]byte{true: {}, false: {}}
			for _, v := range []string{"true", "false"} {
				file := e.over("act487_"+v+".yaml", c.base, body(c.key+": "+v+", "))
				typed[true][v], typed[false][v] = run(file, true), run(file, false)
			}
			for _, by := range typed {
				if len(differing(by["true"], by["false"])) == 0 {
					t.Fatalf("the run does not depend on %s: the case shows nothing", c.key)
				}
			}
			// runsAs is the typed value a file runs the same as.
			runsAs := func(file string) string {
				t.Helper()
				sens := strings.HasPrefix(file, "sens/")
				got := run(file, sens)
				for v, want := range typed[sens] {
					if len(differing(got, want)) == 0 {
						return v
					}
				}
				t.Fatalf("%s runs as neither %s: true nor false", file, c.key)
				return ""
			}
			// shown checks that the page marks what its file runs as. A choice
			// on Base says the base's in words.
			shown := func(where, file string) string {
				t.Helper()
				if c.open != nil {
					c.open(e)
				}
				e.wait(`!!document.querySelector("` + c.row + ` .seg")`)
				var marked string
				e.js(`[...document.querySelectorAll("`+c.row+` input:checked")].map((i) => { const l = i.nextElementSibling;
					return "segBase" in l.dataset ? ({ "Base · Yes": "true", "Base · No": "false" })[l.textContent] || l.textContent : i.value; }).join(",")`, &marked)
				runs := runsAs(file)
				t.Logf("%s: marked %q, runs %s: %s", where, marked, c.key, runs)
				if marked != runs {
					t.Errorf("%s: marked %q, but the run uses %s: %s", where, marked, c.key, runs)
				}
				return runs
			}
			writes := regexp.MustCompile(c.key + `: (true|false)`)
			// walk is the page at route over file: what it marks, an untouched
			// save, the choice that already runs picked, then the other one.
			walk := func(where, route, file string) {
				t.Helper()
				path := filepath.Join(e.td, file)
				before := readText(t, path)
				runs := shown(where, file)
				e.saveSens(where + ", untouched")
				if got := readText(t, path); got != before {
					t.Errorf("%s: an untouched save wrote:\n%s", where, got)
				}
				pick := func(v string) {
					t.Helper()
					e.clickSel(c.row + ` label[data-value='` + v + `']`)
				}
				// (On Base, picking the base's own answer makes it the
				// sensitivity's: no such click.)
				if !e.has(c.row + " [data-seg-base]") {
					pick(runs)
					e.saveSens(where + ", the choice that runs picked")
					if got := readText(t, path); got != before {
						t.Errorf("%s: picking the choice that already runs wrote:\n%s", where, got)
					}
				}
				other := map[string]string{"true": "false", "false": "true"}[runs]
				pick(other)
				e.saveSens(where + ", the other choice")
				if got := writes.FindAllString(readText(t, path), -1); len(got) != 1 || got[0] != c.key+": "+other {
					t.Errorf("%s: picking the other choice wrote %q, want %s: %s:\n%s", where, got, c.key, other, readText(t, path))
				}
				e.coldOpen(route)
				if got := shown(where+", reopened", file); got != other {
					t.Errorf("%s: the other choice saved runs as %s: %s, want %s", where, c.key, got, other)
				}
			}
			// The sensitivity first: its product's file still leaves the key out.
			sens := e.sensFile("absent", absent)
			e.openSens("absent", c.line, sens, c.section)
			walk("sensitivity", sensRoute("absent", c.line, c.section), "sens/absent.yaml")
			page := "/product/" + c.line + "/" + c.section
			e.coldOpen(page)
			walk("product", page, product)
			e.noErrors(c.name)
		})
	}
}

// On Every product one income rider merges into each product's own, so a
// yes/no it leaves out is each product's: the page marks neither answer until
// one is picked, and the one picked is written and runs.
func TestEveryProductIncomeRiderMarksNoYesNo(t *testing.T) {
	const terms = "withdrawal_pct_by_age: [{age: 50, value: 0.035}]"
	e := newItemSrcEnv(t)
	file := e.sensFile("every", "")
	before := "format_version: 2\naccount_value:\n  contract:\n    glwb: {" + terms + "}  # kept\n"
	writeTo(t, file, before)
	keys := []string{"roll_up.until_first_withdrawal", "ratchet_after_withdrawals"}
	marked := func(key string) string {
		t.Helper()
		e.wait(`!!document.querySelector("[data-row='` + key + `'] .seg")`)
		var s string
		e.js(`[...document.querySelectorAll("[data-row='`+key+`'] input:checked")].map((i) => i.value).join(",")`, &s)
		return s
	}
	e.openSens("every", "", file, "riders/0")
	for _, k := range keys {
		if m := marked(k); m != "" {
			t.Errorf("%s left out is marked %q: it is each product's own", k, m)
		}
	}
	e.saveSens("untouched")
	if got := readText(t, file); got != before {
		t.Errorf("an untouched save wrote:\n%s", got)
	}
	own := e.resetRun("fdag", file, true)
	for _, k := range keys { // the product's own are both false (fda_glwb.yaml)
		e.clickSel("[data-row='" + k + "'] label[data-value='true']")
	}
	e.saveSens("both picked")
	got := readText(t, file)
	if !strings.Contains(got, "until_first_withdrawal: true") || !strings.Contains(got, "ratchet_after_withdrawals: true") {
		t.Fatalf("the answers picked were not written:\n%s", got)
	}
	e.coldOpen(sensRoute("every", "", "riders/0"))
	for _, k := range keys {
		if m := marked(k); m != "true" {
			t.Errorf("%s: true reopens marked %q", k, m)
		}
	}
	if len(differing(own, e.resetRun("fdag", file, true))) == 0 {
		t.Error("the answers picked run as the product's own")
	}
	e.noErrors("every product's income rider")
}
