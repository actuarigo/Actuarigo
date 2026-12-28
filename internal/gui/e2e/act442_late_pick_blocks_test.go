//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// act442Pick picks a table from outside the model, or a column, in the row
// sel, its answer held.
func (e *env) act442Pick(kind, sel, text string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.act421Hold()
	if kind == "table" {
		picked := filepath.Join(filepath.Dir(e.td), "act442_late.csv")
		writeTo(e.t, picked, text)
		e.act355Pick(sel, picked)
		e.wait(`!document.querySelector("dialog[open]")`)
	} else {
		e.srcPick(sel, "inforce:issue_age")
		e.js(`(async () => { for (let i = 0; i < 20; i++) { const b = [...document.querySelectorAll("dialog[open] .dfoot button")].find((x) => x.textContent === "Change it for every product"); if (b) { b.click(); return true; } await new Promise((r) => setTimeout(r, 50)); } return true; })()`, nil)
	}
	e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
}

func readTable(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// act442Same saves the page, unless it is saved, and fails unless it then
// shows, and shows opened again, what it showed before.
func (e *env) act442Same() {
	e.t.Helper()
	shown := strings.Join(e.act421Page(), "\n")
	if !e.has("#unsaved.hidden") {
		var ok bool
		if e.js(saveClick, &ok); !ok {
			e.t.Fatalf("not saved: %s", e.banners())
		}
	}
	e.reload()
	e.wait(`!!document.querySelector("#main .kpage")`)
	e.quietPage()
	if got := strings.Join(e.act421Page(), "\n"); got != shown {
		e.t.Errorf("the page showed\n%s\nthe file holds\n%s", shown, got)
	}
	e.noErrors("a late pick in a block")
}

func (e *env) act442Lost(why string) {
	e.t.Helper()
	if notes := e.act421Notes(); len(notes) != 1 || !strings.Contains(notes[0], why) {
		e.t.Errorf("the page's notes are %q, want one that says %q", notes, why)
	}
}

// The improvement's other rows: a table or a column picked for one lands
// beside a type chosen meanwhile; its row gone, it is not used, and that is
// said.
func TestImprovementRowPickKeepsType(t *testing.T) {
	const file = "liability_assumptions.yaml"
	for _, kind := range []string{"table", "column"} {
		for _, part := range []string{"base_year", "last_year"} {
			for _, to := range []string{"static", "generational", "without end"} {
				if part == "base_year" && to == "without end" {
					continue
				}
				t.Run(kind+"/"+part+"/"+to, func(t *testing.T) {
					e := newEnv(t)
					from := map[string]string{"static": "generational"}[to]
					if from == "" {
						from = "static"
					}
					writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), e.act442Block(),
						"  improvement:\n    rate: 0.01\n    type: "+from+"\n    base_year: 2012\n    last_year: 2040\n", 1))
					e.open("/product/preneed/mortality")
					e.act442Pick(kind, `[data-improvement] [data-part="`+part+`"]`, "sex,value\nM,2030\nF,2035\n")
					if to == "without end" {
						e.segIn("#main", "Improvement runs", "Without end")
					} else {
						e.segIn("#main", "Improvement", strings.ToUpper(to[:1])+to[1:])
						e.wait(act442Improvement + ` === "` + to + `"`)
					}
					e.act378Release()
					e.act421Landed()
					want := map[string]string{"table": "from_table: tables/act442_late.csv", "column": "from_inforce: issue_age"}[kind]
					if to == "without end" {
						e.act442Lost("was not used")
						e.act442Same()
						if got := e.act442Block(); strings.Contains(got, "last_year") {
							t.Errorf("the year taken away is back:\n%s", got)
						}
						return
					}
					var kindNow string
					e.js(act442Improvement, &kindNow)
					if kindNow != to {
						t.Errorf("the page shows %s, want %s", kindNow, to)
					}
					e.act442Same()
					if got := e.act442Block(); !strings.Contains(got, "type: "+to) || !regexp.MustCompile(part+`: \{`+want).MatchString(got) {
						t.Errorf("the file holds, want %s and %s from %s:\n%s", to, part, want, got)
					}
				})
			}
		}
	}
}

// A section switched off while a pick in it is on its way stays off, and that
// is said.
func TestLatePickKeepsSectionOff(t *testing.T) {
	for _, kind := range []string{"table", "column"} {
		for _, c := range []struct{ name, route, sel, label string }{
			{"block", "/product/ul/lapse/dynamic", `[data-dyn="sensitivity"]`, "Dynamic lapse"},
			{"maximum", "/product/ul/charges", `[data-key="universal_life.charges.premium_load_excess_by_policy_year"] .num[data-field="Guaranteed maximum"]`, "Load up to target and above target separately"},
			{"field", "/product/ul/loans", `[data-key="policy_loans.credited_rate_on_collateral"]`, "Loans"},
		} {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				e := newEnv(t)
				e.open(c.route)
				e.quietPage()
				on := `[...document.querySelectorAll("#main .switch input")].find((x) => x.getAttribute("aria-label") === ` + jsString(c.label) + `)`
				e.js(`(`+on+`.checked || `+on+`.click(), true)`, nil)
				e.act442Pick(kind, c.sel, act355BySex)
				e.js(`(`+on+`.click(), true)`, nil)
				e.js(`(async () => { for (let i = 0; i < 10; i++) { const b = document.querySelector("dialog[open] .dfoot .primary"); if (b) { b.click(); return true; } await new Promise((r) => setTimeout(r, 50)); } return true; })()`, nil)
				e.wait(`!` + on + `.checked`)
				e.act378Release()
				e.act421Landed()
				e.act442Lost("was turned off")
				var back bool
				if e.js(on+`.checked`, &back); back {
					t.Error("the section is on again")
				}
				e.act442Same()
			})
		}
	}
}

// The guarantees' openings are drawn again as the in-force format is read
// again: a table picked before is in the row shown.
func TestLatePickInRedrawnGuaranteeRow(t *testing.T) {
	const row = `[data-sg-balance="min85:minimum_due"]`
	e := newEnv(t)
	e.open("/product/ulsg/features")
	e.act442Pick("table", row, act355BySex)
	e.js(`(window.__was = document.querySelector('`+row+` .num'), [...document.querySelectorAll("#main [role=radiogroup]")].find((g) => /amounts in the file are$/.test(g.getAttribute("aria-label"))).querySelectorAll("label")[1].click(), true)`, nil)
	e.wait(`!window.__was.isConnected`)
	e.act378Release()
	e.act421Landed()
	if got := strings.Join(e.act421Page(), "\n"); !strings.Contains(got, "tables/act442_late.csv") {
		t.Errorf("the table picked is not on the page:\n%s", got)
	}
	e.act442Same()
}

// A choice made while a pick in a row it takes away is on its way: the pick is
// not used, that is said, and the file has only what the choice takes. One that
// keeps the row keeps the pick beside it.
func TestLatePickKeepsChoiceBeside(t *testing.T) {
	for _, kind := range []string{"table", "column"} {
		for _, c := range []struct {
			name, route, sel string
			change           func(e *env)
			lost             bool
			has              string // on the page then
		}{
			{"treaty fee, form changed", "/product/preneed_re/reinsurance/1", `#treaty-page [data-row="per_policy_annual"]`,
				func(e *env) { e.segIn("#treaty-page", "Form", "Modco") }, true, "Modco"},
			{"treaty rates' scale, form changed", "/product/preneed_re/reinsurance/1", `#treaty-page [data-row="rates.scalar"]`,
				func(e *env) { e.segIn("#treaty-page", "Form", "Modco") }, true, "Modco"},
			{"dividend scale multiple, method changed", "/product/endowment/dividends", `[id="field-dividends.dividend_scale_scalar"]`,
				func(e *env) { e.segIn("#main", "Declared as", "Reversionary bonus") }, true, "Reversionary bonus"},
			{"dividend yield, index changed", "/product/iul/strategies/0", `[data-row="index.dividend_yield"]`,
				func(e *env) {
					e.js(`(() => { const s = document.querySelector('#main select[aria-label="Index"]'); s.value = "NDX"; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
				}, false, "NDX"},
		} {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				e := newEnv(t)
				e.open(c.route)
				if strings.HasPrefix(c.name, "dividend scale") {
					e.js(`([...document.querySelectorAll("#main .switch input")].find((x) => x.getAttribute("aria-label") === "Dividends" && !x.checked)?.click(), true)`, nil)
				}
				e.act442Pick(kind, c.sel, act355BySex)
				c.change(e)
				e.act378Release()
				e.act421Landed()
				if c.lost {
					e.act442Lost("was not used")
				} else if got := strings.Join(e.act421Page(), "\n"); !strings.Contains(got, "act442_late.csv") && !strings.Contains(got, "[inforce] issue_age") {
					t.Errorf("the pick is not on the page:\n%s", got)
				}
				chosen := func(when string) {
					t.Helper()
					var on bool
					e.js(`[...document.querySelectorAll("#main [role=radiogroup] input:checked, #main select")].some((x) => (x.matches("select") ? x.value : (x.closest("label") || document.querySelector('label[for="' + x.id + '"]'))?.textContent) === `+jsString(c.has)+`)`, &on)
					if !on {
						t.Errorf("%s: the page no longer has %s chosen", when, c.has)
					}
				}
				chosen("landed")
				if strings.HasPrefix(c.name, "treaty") { // (A modco treaty needs its interest before it saves.)
					return
				}
				e.act442Same()
				chosen("opened again")
			})
		}
	}
}

// A YRT treaty's Scale typed while its rate table is being copied stays.
func TestLateTreatyRatesKeepScale(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed_re/reinsurance/1")
	e.act442Pick("table", `#treaty-page [data-row="rates"]`, strings.TrimSpace(readTable(t, "../../../tables/USA_Mortality/2015_vbt_anb.csv"))+"\n\n")
	e.typeIn(`#treaty-page [data-row="rates.scalar"] input`, "0.875")
	e.act378Release()
	e.act421Landed()
	got := strings.Join(e.act421Page(), "\n")
	if !strings.Contains(got, "act442_late.csv") || !strings.Contains(got, "0.875") {
		t.Errorf("the page shows\n%s", got)
	}
}

// A value varied by sex, put back to one value while a pick in a row is on its
// way, stays one value.
func TestLatePickKeepsStoppedVarying(t *testing.T) {
	for _, kind := range []string{"table", "column"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			e.act421Open()
			e.act421Pick(kind, "female") // (act421Open holds its answer)
			e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
			e.clickSel(act421Scale + " [data-varied-collapse]")
			e.wait(`!!document.querySelector("dialog[open] .dfoot .primary") || !!document.querySelector('` + act421Scale + ` [data-view="one"]')`)
			e.js(`(document.querySelector("dialog[open] .dfoot .primary")?.click(), true)`, nil)
			e.wait(`!document.querySelector('` + act421Row("female") + `')`)
			e.act378Release()
			e.act421Landed()
			e.act442Lost("was not used")
			e.act442Same()
			if got := e.act421Saved(); strings.Contains(got, "sex") || strings.Contains(got, "from_") {
				t.Errorf("the value varies again: %s", got)
			}
		})
	}
}

// The projection's fixed rate read from a table picked before Portfolio was
// chosen is not written, though A fixed rate is chosen again since.
func TestLateRateTableKeepsAssetSelection(t *testing.T) {
	for _, back := range []bool{false, true} {
		t.Run(map[bool]string{false: "portfolio", true: "portfolio and back"}[back], func(t *testing.T) {
			e := newEnv(t)
			picked := filepath.Join(filepath.Dir(e.td), "act442_late.csv")
			writeTo(t, picked, "projection_year,value\n1,0.05\n2,0.04\n")
			e.projectionSection("", "assets")
			e.clickSel(`[data-income="nier"]`)
			e.wait(`!!document.querySelector("#field-nier .src")`)
			e.act421Hold()
			e.act378PickIn("#field-nier", picked)
			e.wait(`import("./picker.js").then((m) => !!m.pickPending())`)
			e.clickSel(`[data-income="asset_portfolio"]`)
			e.wait(`!document.querySelector("#field-nier")`)
			if back {
				e.clickSel(`[data-income="nier"]`)
				e.wait(`!!document.querySelector("#field-nier .src")`)
			}
			e.act378Release()
			e.act421Landed()
			var shown string
			e.js(`document.querySelector("#field-nier .num input")?.value || ""`, &shown)
			if strings.Contains(shown, "act442_late") {
				t.Errorf("the rate shows %q", shown)
			}
			e.act442Lost("was not used")
			if back { // (Blank, the statements need a rate.)
				e.typeIn("#field-nier .num input", "0.0475")
			}
			var ok bool
			if e.js(saveClick, &ok); !ok {
				t.Fatalf("not saved: %s", e.banners())
			}
			fin := e.readFile("financials.yaml")
			if strings.Contains(fin, "act442_late") || strings.Contains(fin, "investment_income: asset_portfolio") == back {
				t.Errorf("the page shows %q, the file holds\n%s", shown, fin)
			}
		})
	}
}

// A sales mix changed while the parent's sales in the unit just chosen are
// being read stays.
func TestLateRecentSalesKeepMix(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.act421HoldPath("/api/newsales/recent")
	e.setSeg("Amounts are in", "Premium")
	e.wait(`window.__held > 0`)
	e.js(`(document.querySelector('#ns-mix a[href$="exceptions"]').click(), true)`, nil)
	e.wait(`!!document.querySelector("#add-exception")`)
	e.clickSel("#add-exception")
	const exception = `!!document.querySelector('#main [aria-label="Remove exception 1"]')`
	e.wait(exception)
	e.js(`window.__let()`, nil)
	e.quietPage()
	var kept bool
	if e.js(exception, &kept); !kept {
		t.Error("the exception added is gone")
	}
}

// A valuation's rows are saved one by one: a cost table that lands after
// another method was chosen leaves the method as chosen.
func TestLateCostTableKeepsMethod(t *testing.T) {
	const method, el = `[data-row="rules:replace.defaults.method"]`, `[data-row="rules:replace.defaults.expected_loss_table"]`
	e := newReportingFixtureEnv(t, "ebs")
	e.open("/valuation/ebs/assets/costs")
	e.wait(`!!document.querySelector('` + method + `')`)
	e.segIn(method, "Method", "BMA tables, method 1.B")
	e.act442Pick("table", el, act355BySex)
	e.segIn(method, "Method", "One rate for each rating")
	e.wait(`!document.querySelector('` + el + `')`)
	e.act378Release()
	e.act421Landed()
	chosen := func(when string) {
		t.Helper()
		var got string
		e.js(`document.querySelector('`+method+`').querySelector("input:checked, [aria-checked=true]")?.getAttribute("aria-label") || [...document.querySelectorAll('`+method+` label')].find((l) => l.control?.checked)?.textContent || ""`, &got)
		if got != "One rate for each rating" {
			t.Errorf("%s: the method is %q", when, got)
		}
	}
	chosen("landed")
	if !e.has("#unsaved.hidden") {
		var ok bool
		if e.js(saveClick, &ok); !ok {
			t.Fatalf("not saved: %s", e.banners())
		}
	}
	e.reload()
	e.wait(`!!document.querySelector('` + method + `')`)
	chosen("opened again")
	e.noErrors("a late cost table")
}

// An in-force field's table is written to the file format as it lands: a row
// drawn again meanwhile, as a choice beside it was made, shows it.
func TestLateFormatTableIsShown(t *testing.T) {
	for _, c := range []struct {
		name, route, field string
		change             func(e *env)
	}{
		{"paying years, premium bonus switched", "/product/ul/premiums", "Years in the in-force file", func(e *env) {
			e.js(`([...document.querySelectorAll("#main .switch input")].find((x) => x.getAttribute("aria-label") === "Premium bonus").click(), true)`, nil)
			e.js(`(async () => { for (let i = 0; i < 10; i++) { const b = document.querySelector("dialog[open] .dfoot .primary"); if (b) { b.click(); return true; } await new Promise((r) => setTimeout(r, 50)); } return true; })()`, nil)
		}},
		{"specified premium, another field put to Default", "/product/ulsg/features", "Specified premium", func(e *env) {
			e.srcPick(`[data-inforce="sg_status"]`, "default")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.open(c.route)
			row := `#main .num[data-field="` + c.field + `"]`
			e.wait(`!!document.querySelector('` + row + ` .src')`)
			e.js(`(document.querySelector('`+row+`').closest(".row").dataset.act442 = "", true)`, nil)
			e.act442Pick("table", "[data-act442]", act355BySex)
			c.change(e)
			e.act378Release()
			e.act421Landed()
			const table = `?.dataset.source === "table"`
			e.wait(`document.querySelector('` + row + `')` + table)
			// (The format is written by the pick; the change beside it is left.)
			e.js(`import("./shell.js").then((m) => { m.shell.setDirty(false); return true; })`, nil)
			e.open("/home")
			e.open(c.route)
			e.wait(`document.querySelector('` + row + `')` + table)
			e.noErrors("a late table for the file format")
		})
	}
}

// An input with two forms, the other one chosen while a pick in the first is on
// its way, keeps the form chosen, on the page and in the file.
func TestLatePickKeepsFormChosen(t *testing.T) {
	for _, c := range []struct {
		name, route, file, sel, group, to, kind, gone string
		item                                          string // the guarantee opened
	}{
		{"rider income by age", "/product/fia/riders/0", "liability_assumptions_fia.yaml", `.kincome [data-row="withdrawal_pct_by_age"]`, "Withdrawal % of the base", "From a table", "column", "withdrawal_pct_by_age", ""},
		{"rider use by age", "/product/fia/riders/0", "liability_assumptions_fia.yaml", `.kincome [data-row="utilization_by_age"]`, "Share taking income", "By policy year", "table", "act442_late", ""},
		{"guarantee to age", "/product/ulsg/features/secondary_guarantees", "liability_assumptions_ulsg.yaml", `[data-part="to_age"]`, "Runs", "For life", "column", "to_age: {", "nlg"},
		{"guarantee to age, table", "/product/ulsg/features/secondary_guarantees", "liability_assumptions_ulsg.yaml", `[data-part="to_age"]`, "Runs", "For life", "table", "act442_late", "nlg"},
		{"guarantee premiums by table", "/product/ulsg/features/secondary_guarantees", "liability_assumptions_ulsg.yaml", `[data-part="minimum_premium_annual"]`, "Minimum premium", "An amount", "table", "act442_late", "min85"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			if strings.HasPrefix(c.name, "rider") {
				act355Pages[1].setUp(t, e)
			}
			before := e.readFile(c.file)
			e.open(c.route)
			within := "#main"
			if c.item != "" {
				e.wait(`!!document.querySelector(` + jsString(sgItem(c.item)) + `)`)
				e.openGuarantee(c.item)
				within = sgItem(c.item)
			}
			e.act442Pick(c.kind, strings.TrimPrefix(within+" ", "#main ")+c.sel, act355BySex)
			e.segIn(within, c.group, c.to)
			e.act378Release()
			e.act421Landed()
			e.act442Lost("was not used")
			var on []string
			e.js(`[...document.querySelectorAll(`+jsString(within+` [role=radiogroup][aria-label="`+c.group+`"] input`)+`)].filter((x) => x.checked).map((x) => (x.closest("label") || document.querySelector('label[for="' + x.id + '"]'))?.textContent || "")`, &on)
			// (With no table yet, the choice reads By attained age over the
			// table's row.)
			if c.to == "From a table" && e.has(`.kincome [data-row="withdrawal_pct_table"]`) {
				on = []string{c.to}
			}
			if len(on) != 1 || !strings.HasPrefix(on[0], c.to) {
				t.Errorf("%s is no longer chosen: %q", c.to, on)
			}
			var ok bool
			if e.js(saveClick, &ok); !ok {
				t.Errorf("not saved: %s", e.banners())
			}
			if got := e.readFile(c.file); strings.Count(got, c.gone) > strings.Count(before, c.gone) || c.kind == "column" && strings.Contains(got, "from_inforce: issue_age") {
				t.Errorf("the pick is in the file:\n%s", got)
			}
			e.reload()
			e.wait(`!!document.querySelector("#main .kpage")`)
			e.quietPage()
			if c.item != "" {
				e.openGuarantee(c.item)
			}
			if got := strings.Join(e.act421Page(), "\n"); strings.Contains(got, "act442_late") || strings.Contains(got, "[inforce] issue_age") {
				t.Errorf("the pick is on the page opened again:\n%s", got)
			}
			e.noErrors("a form chosen while a pick was read")
		})
	}
}

// The choices inside a shadow account: a pick in the inputs one takes away is
// not used, on the page and in the file.
func TestLatePickKeepsShadowAccountChoice(t *testing.T) {
	const file = "liability_assumptions_ulsg.yaml"
	nlg := sgItem("nlg")
	flip := func(label string) func(e *env) {
		return func(e *env) {
			e.js(`([...document.querySelectorAll(`+jsString(nlg+" .switch input")+`)].find((x) => x.getAttribute("aria-label") === `+jsString(label)+`).click(), true)`, nil)
		}
	}
	for _, c := range []struct {
		name, sel, kind string
		change          func(e *env)
	}{
		{"credited rate, a scenario rate", ` [data-part="credited_rate_by_policy_year"]`, "table", func(e *env) { e.segIn(nlg, "Credited rate", "A scenario rate") }},
		{"interest bonus off", ` .sg-std[data-part="interest_bonus"]`, "table", flip("Interest bonus")},
		{"interest bonus off", ` .sg-std[data-part="interest_bonus"]`, "column", flip("Interest bonus")},
		{"load split at the target", ` [data-group-row="premium_load"]`, "table", flip("Premium load split at the target premium")},
	} {
		t.Run(c.name+"/"+c.kind, func(t *testing.T) {
			e := newEnv(t)
			writeTo(t, filepath.Join(e.td, file), regexp.MustCompile(`(?m)^      credited_rate_by_policy_year:\n(        - .*\n)+`).ReplaceAllString(e.readFile(file), "      credited_rate_by_policy_year: [0.05]\n"))
			// (A load has a table to pick once it is read from one.)
			writeTo(t, filepath.Join(e.td, "act442_load.csv"), "policy_year,rate\n1,0.1\n2,0.05\n")
			writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "premium_load_by_policy_year: [0.10, 0.05]", "premium_load_by_policy_year: {from_table: act442_load.csv}", 1))
			e.open("/product/ulsg/features/secondary_guarantees")
			e.wait(`!!document.querySelector(` + jsString(nlg) + `)`)
			e.openGuarantee("nlg")
			e.act442Pick(c.kind, nlg+c.sel, act355BySex)
			c.change(e)
			e.act378Release()
			e.act421Landed()
			e.act442Lost("was not used")
			var ok bool
			if e.js(saveClick, &ok); !ok {
				t.Errorf("not saved: %s", e.banners())
			}
			if got := e.readFile(file); strings.Contains(got, "act442_late") || strings.Contains(got, "from_inforce: issue_age") {
				t.Errorf("the pick is in the file:\n%s", got)
			}
			e.noErrors("a shadow account's choice")
		})
	}
}
