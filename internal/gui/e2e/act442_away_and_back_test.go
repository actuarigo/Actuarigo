//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A choice beside an input that takes the input away, made and then changed
// back while a pick in the input is on its way: the pick was made before it, so
// it is not used, the page says so in its one line, and neither the page nor the
// file has it.
func TestLatePickAfterChoiceAwayAndBack(t *testing.T) {
	const ulsg, sg = "liability_assumptions_ulsg.yaml", "/product/ulsg/features/secondary_guarantees"
	seg := func(within, group string, picks ...string) func(*env) {
		return func(e *env) {
			for _, to := range picks {
				e.wait(`!!document.querySelector(` + jsString(within+` [role=radiogroup][aria-label="`+group+`"]`) + `)`)
				e.segIn(within, group, to)
				e.act442Dialogs()
			}
		}
	}
	turn := func(label string) func(*env) { // off, then on
		return func(e *env) {
			for i := 0; i < 2; i++ {
				e.js(`([...document.querySelectorAll("#main .switch input")].find((x) => x.getAttribute("aria-label") === `+jsString(label)+`).click(), true)`, nil)
				e.act442Dialogs()
			}
		}
	}
	index := func(picks ...string) func(*env) {
		return func(e *env) {
			for _, v := range picks {
				e.js(`(() => { const s = document.querySelector('#main select[aria-label="Index"]'); s.value = `+jsString(v)+`; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
			}
		}
	}
	on := func(label string) func(*testing.T, *env) {
		return func(_ *testing.T, e *env) {
			e.quietPage()
			e.js(`([...document.querySelectorAll("#main .switch input")].find((x) => x.getAttribute("aria-label") === `+jsString(label)+` && !x.checked)?.click(), true)`, nil)
		}
	}
	improvement := func(t *testing.T, e *env) {
		const file = "liability_assumptions.yaml"
		writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), e.act442Block(),
			"  improvement:\n    rate: 0.01\n    type: static\n    base_year: 2012\n    last_year: 2040\n", 1))
	}
	block := func(line string) func(*testing.T, *env) { return act429Block(line) }
	for _, c := range []struct {
		name, route, sel, kind string
		item                   string // the guarantee opened
		file, reach            func(t *testing.T, e *env)
		change                 func(e *env)
		unsaved                bool // (what the choices leave does not load yet)
	}{
		{name: "a block's section (form.js)", route: "/product/ul/lapse/dynamic", sel: `[data-dyn="sensitivity"]`, reach: on("Dynamic lapse"), change: turn("Dynamic lapse")},
		{name: "a field's section (form.js)", route: "/product/ul/loans", sel: `[data-key="policy_loans.credited_rate_on_collateral"]`, reach: on("Loans"), change: turn("Loans")},
		{name: "dividend method (form.js)", route: "/product/endowment/dividends", sel: `[id="field-dividends.dividend_scale_scalar"]`, reach: on("Dividends"),
			change: func(e *env) {
				seg("#main", "Declared as", "Reversionary bonus")(e)
				e.js(`[...document.querySelectorAll('#main [role=radiogroup][aria-label="Declared as"] label')][0].click()`, nil)
				e.act442Dialogs()
			}},
		{name: "treaty form, its fee (itempage.js)", route: "/product/preneed_re/reinsurance/1", sel: `#treaty-page [data-row="per_policy_annual"]`,
			change: seg("#treaty-page", "Form", "Modco", "YRT"), unsaved: true},
		{name: "treaty form, its rates (reinsurance.js)", route: "/product/preneed_re/reinsurance/1", sel: `#treaty-page [data-row="rates"]`,
			change: seg("#treaty-page", "Form", "Modco", "YRT"), unsaved: true},
		{name: "treaty form, the rates' scale (reinsurance.js)", route: "/product/preneed_re/reinsurance/1", sel: `#treaty-page [data-row="rates.scalar"]`,
			change: seg("#treaty-page", "Form", "Modco", "YRT"), unsaved: true},
		{name: "improvement, Improves by (mortality.js)", route: "/product/preneed/mortality", sel: `[data-improvement] [data-part="rate"]`, file: improvement,
			change: seg("#main", "Improvement", "None", "Static")},
		{name: "improvement, its base year (mortality.js)", route: "/product/preneed/mortality", sel: `[data-improvement] [data-part="base_year"]`, file: improvement,
			change: seg("#main", "Improvement", "None", "Static")},
		{name: "improvement runs (mortality.js)", route: "/product/preneed/mortality", sel: `[data-improvement] [data-part="last_year"]`, file: improvement,
			change: seg("#main", "Improvement runs", "Without end", "To a calendar year")},
		{name: "premium type (premiums.js)", route: "/product/term/premiums", sel: "[data-scheduled-premium]", kind: "table",
			reach: func(_ *testing.T, e *env) { act355Pages[4].reach(e) }, change: seg(premiumSource, "The premium comes from", "In-force file", "Share of face"), unsaved: true},
		{name: "rider income (incomeriders.js)", route: "/product/fia/riders/0", sel: `.kincome [data-row="withdrawal_pct_by_age"]`, file: act355Pages[1].setUp,
			change: seg("#main", "Withdrawal % of the base", "From a table", "By attained age"), unsaved: true},
		{name: "rider use (incomeriders.js)", route: "/product/fia/riders/0", sel: `.kincome [data-row="utilization_by_age"]`, file: act355Pages[1].setUp,
			change: seg("#main", "Share taking income", "By policy year", "By attained age"), unsaved: true},
		{name: "guarantee runs (guarantees.js)", route: sg, item: "nlg", sel: `[data-part="to_age"]`, change: seg(sgItem("nlg"), "Runs", "For life", "To age"), unsaved: true},
		{name: "guarantee runs, its row opened again (guarantees.js)", route: sg, item: "nlg", sel: `[data-part="to_age"]`, change: func(e *env) {
			e.clickSel(sgItem("nlg") + " .ihead")
			e.openGuarantee("nlg")
			seg(sgItem("nlg"), "Runs", "For life", "To age")(e)
		}, unsaved: true},
		{name: "guarantee minimum premium (guarantees.js)", route: sg, item: "min85", sel: `[data-part="minimum_premium_annual"]`, kind: "table",
			change: seg(sgItem("min85"), "Minimum premium", "An amount", "Per 1,000 of face"), unsaved: true},
		{name: "index, its dividend yield (indexstrategies.js)", route: "/product/iul/strategies/0", sel: `[data-row="index.dividend_yield"]`, change: index("__fixed_growth", "SP500")},
		{name: "face design, its schedule (facecash.js)", route: "/product/term/features/death_benefit", sel: `[id="field-death_benefit"] [data-part="face_by_policy_year"]`,
			file: block("death_benefit: {face_by_policy_year: [0.5]}"), change: seg(`[id="field-death_benefit"]`, "Face amount over time: design", "Level", "Set by policy year")},
		{name: "face design, its growth's end (facecash.js)", route: "/product/term/features/death_benefit", sel: `[id="field-death_benefit"] [data-part="to_policy_year"]`,
			file: block("death_benefit: {face_growth: {to_policy_year: {from_inforce: issue_age}}}"), kind: "table", change: seg(`[id="field-death_benefit"]`, "Face amount over time: design", "Level", "Grows at each policy's rate"), unsaved: true},
		{name: "cash value design (facecash.js)", route: "/product/term/features/cash_values", sel: `[id="field-cash_values"] [data-part="by_policy_year"]`,
			file: block("cash_values: {pct_of_face: {by_policy_year: [0.05]}}"), change: seg(`[id="field-cash_values"]`, "Cash value paid on lapse: design", "None", "Share of face by policy year")},
		{name: "varying stopped (varies.js)", route: "/product/fda/lapse", sel: act421Row("female"),
			reach: func(_ *testing.T, e *env) { e.act442VaryBySex() },
			change: func(e *env) {
				e.clickSel(act421Scale + " [data-varied-collapse]")
				e.act442Dialogs()
				e.act442VaryBySex()
			}},
	} {
		for _, kind := range []string{"table", "column"} {
			if c.kind != "" && kind != c.kind {
				continue
			}
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				e := newEnvWith(t, act355Projection)
				if c.file != nil {
					c.file(t, e)
				}
				e.open(c.route)
				if c.reach != nil {
					c.reach(t, e)
				}
				sel := c.sel
				if c.item != "" {
					e.wait(`!!document.querySelector(` + jsString(sgItem(c.item)) + `)`)
					e.openGuarantee(c.item)
					sel = sgItem(c.item) + " " + c.sel
				}
				e.act442Pick(kind, sel, act355BySex)
				c.change(e)
				e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
				e.act378Release()
				e.act421Landed()
				e.act442Lost("was not used")
				none := func(when string) {
					t.Helper()
					if got := e.act442Shown(sel); strings.Contains(got, "act442_late") {
						t.Errorf("%s: the pick is in its input: %q", when, got)
					} else if kind == "column" && c.name != "face design, its growth's end (facecash.js)" && got == "inforce issue_age" {
						t.Errorf("%s: the pick is in its input: %q", when, got)
					}
				}
				none("landed")
				if !c.unsaved {
					if strings.HasPrefix(c.name, "dividend method") || strings.HasPrefix(c.name, "varying") {
						e.act442Save() // (Blank values read as Default, and rows folded, once opened again.)
					} else {
						e.act442Same()
					}
					if c.reach == nil && c.item == "" {
						none("opened again")
					}
				}
				for _, f := range []string{ulsg, "liability_assumptions.yaml", "liability_assumptions_fda.yaml", "liability_assumptions_ul.yaml", "liability_assumptions_iul.yaml", "liability_assumptions_fia.yaml", "liability_assumptions_term.yaml", "liability_assumptions_endowment.yaml", "reinsurance_preneed.yaml"} {
					if text := e.readFile(f); regexp.MustCompile(`act442_late`).MatchString(text) || kind == "column" && strings.Contains(text, "from_inforce: issue_age") {
						t.Errorf("%s holds the pick", f)
					}
				}
				e.noErrors(c.name)
			})
		}
	}
}

// act442VaryBySex varies the FDA's lapse Scale by sex.
func (e *env) act442VaryBySex() {
	e.t.Helper()
	e.srcPick(act421Scale, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
	e.clickSel(`.kmenu button[data-value="dim:sex"]`)
	e.wait(`!!document.querySelector('` + act421Row("female") + `')`)
}

// Crediting's renewal rate, in the rules editor and on the product page: a
// spread picked, then the rate changed away and back before the pick lands,
// is not used, and the page says so.
func TestLateCreditingPickAwayAndBack(t *testing.T) {
	const rules = `{guarantee_months: 12, stub: {tenor: 5y, spread: -0.01}, issue: {tenor: 10y, spread: -0.01}, renewal: {tenor: 5y, spread: {from_table: ck_rate.csv}}, floor: 0.001}`
	t.Run("rules editor", func(t *testing.T) {
		e := act443RulesEnv(t, rules)
		leaf := act443Leaf("Renewal rate: spread")
		e.act421Hold()
		e.srcPick(leaf, "inforce:ck_new")
		e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
		e.segIn(".kcrediting [data-crediting]", "Renewal rate", "Declared")
		e.segIn(".kcrediting [data-crediting]", "Renewal rate", "Scenario")
		e.act378Release()
		e.act421Landed()
		e.act442Lost("was not used")
		e.act443Men()
		if strings.Contains(e.readFile(act443Lines[0].file), "from_inforce: ck_new") {
			t.Error("the pick is in the file")
		}
	})
	for _, kind := range []string{"table", "column"} {
		t.Run("rows/"+kind, func(t *testing.T) {
			e := act443Env(t, act443Lines[0], strings.Replace(rules, "{from_table: ck_rate.csv}", "-0.01", 1))
			e.open("/product/fda/crediting")
			sel := `[data-spread-of="renewal"]`
			e.act442Pick(kind, sel, act355BySex)
			var words []string
			e.js(`[...document.querySelectorAll('#main [role=radiogroup][aria-label="Renewal rate is"] label')].map((x) => x.textContent)`, &words)
			for _, to := range []string{words[0], ""} {
				if to == "" {
					for _, w := range words {
						if strings.Contains(w, "cenario") {
							to = w
						}
					}
				}
				e.segIn("#main", "Renewal rate is", to)
			}
			e.act378Release()
			e.act421Landed()
			e.act442Lost("was not used")
			if got := e.act442Shown(sel); strings.HasPrefix(got, "table") || strings.HasPrefix(got, "inforce") {
				t.Errorf("the row shows %q", got)
			}
		})
	}
}
