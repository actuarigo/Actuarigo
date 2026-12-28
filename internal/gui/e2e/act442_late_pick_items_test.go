//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const act442Overtaken = "was not used: another choice was made there since"

// act442Shown is the source and text of the first input in sel ("" for none).
func (e *env) act442Shown(sel string) string {
	e.t.Helper()
	var s string
	e.js(`(() => { const n = document.querySelector(`+jsString(sel)+`)?.querySelector(".num"); return n ? n.dataset.source + " " + (n.querySelector("input")?.value ?? n.querySelector(".txt")?.textContent ?? "") : ""; })()`, &s)
	return s
}

// act442Save saves the page and opens it again.
func (e *env) act442Save() {
	e.t.Helper()
	var ok bool
	if e.js(saveClick, &ok); !ok {
		e.t.Fatalf("not saved: %s", e.banners())
	}
	e.reload()
	e.wait(`!!document.querySelector("#main .kpage")`)
	e.quietPage()
}

// A pick for one of two guarantees alike, its row closed, moved, opened again,
// or the item copied or removed while the pick is on its way: it is in that
// guarantee, on the page and in the file, and in no other; removed, the pick is
// not used and that is said.
func TestLatePickStaysWithItsItem(t *testing.T) {
	const file = "liability_assumptions_ulsg.yaml"
	head := func(n string) func(*env) { return func(e *env) { e.clickSel(sgItem(n) + " .ihead") } }
	press := func(b string) func(*env) {
		return func(e *env) {
			e.js(`([...document.querySelectorAll(`+jsString(sgItem("nlg")+" .ihead button")+`)].find((x) => x.textContent === `+jsString(b)+`).click(), true)`, nil)
			if b == "Remove" {
				e.wait(`!!document.querySelector("dialog[open] .dfoot .primary")`)
				e.clickSel("dialog[open] .dfoot .primary")
				e.wait(`!document.querySelector("dialog[open]")`)
			}
		}
	}
	for _, kind := range []string{"table", "column"} {
		for _, c := range []struct {
			name string
			do   []func(*env)
			gone bool
		}{
			{"closed", []func(*env){head("nlg")}, false},
			{"closed and opened", []func(*env){head("nlg"), head("nlg")}, false},
			{"the other opened", []func(*env){head("nlg2")}, false},
			{"closed, the other opened", []func(*env){head("nlg"), head("nlg2")}, false},
			{"copied", []func(*env){press("Duplicate")}, false},
			{"moved down", []func(*env){press("↓")}, false},
			{"removed", []func(*env){press("Remove"), head("nlg2")}, true},
		} {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				e := newEnv(t)
				// (Its twin, nlg2, after it.)
				src := e.readFile(file)
				from := strings.Index(src, "    - name: nlg\n")
				to := from + strings.Index(src[from:], "catch_up: allowed\n") + len("catch_up: allowed\n")
				writeTo(t, filepath.Join(e.td, file), src[:to]+strings.Replace(src[from:to], "nlg", "nlg2", 1)+src[to:])
				e.open("/product/ulsg/features/secondary_guarantees")
				e.wait(`!!document.querySelector(` + jsString(sgItem("nlg2")) + `)`)
				e.openGuarantee("nlg")
				e.act442Pick(kind, sgItem("nlg")+` [data-part="to_age"]`, "sex,value\nM,95\nF,90\n")
				for _, do := range c.do {
					do(e)
				}
				e.act378Release()
				e.act421Landed()
				want := map[string]string{"table": "table tables/act442_late.csv", "column": "inforce issue_age"}[kind]
				check := func(when string) {
					t.Helper()
					if !c.gone {
						e.openGuarantee("nlg")
						if got := e.act442Shown(sgItem("nlg") + ` [data-part="to_age"]`); got != want {
							t.Errorf("%s: the guarantee shows %q, want %q", when, got, want)
						}
					}
					e.openGuarantee("nlg2")
					if got := e.act442Shown(sgItem("nlg2") + ` [data-part="to_age"]`); got != "value 100" {
						t.Errorf("%s: the other guarantee shows %q", when, got)
					}
				}
				if c.gone {
					e.act442Lost("nlg was removed")
				} else if notes := e.act421Notes(); len(notes) > 0 {
					t.Errorf("the page says %q", notes)
				}
				// (Open since the pick, the row shows it with nothing more done.)
				if c.name == "closed and opened" || c.name == "the other opened" {
					if got := e.act442Shown(sgItem("nlg") + ` [data-part="to_age"]`); got != want {
						t.Errorf("landed: the open row shows %q, want %q", got, want)
					}
				}
				check("landed")
				e.act442Save()
				check("opened again")
				e.noErrors("a late pick in a list's item")
			})
		}
	}
}

// Varies by… chosen in an input while a table or a column picked there is on
// its way: the value varies, as chosen last, its rows as set; the pick is not
// used, and that is said.
func TestLatePickYieldsToVariesBy(t *testing.T) {
	const byYear = "policy_year,rate\n1,0.02\n2,0.03\n"
	mortality := strings.TrimSpace(readTable(t, "../../../tables/USA_Mortality/2015_vbt_anb.csv")) + "\n\n"
	for _, c := range []struct {
		name, route, sel, file, table string
		setUp                         func(t *testing.T, e *env)
		tableOnly                     bool
	}{
		{name: "lapse scale", route: "/product/fda/lapse", sel: act421Scale, file: "liability_assumptions_fda.yaml", table: act355BySex},
		{name: "commission's last year", route: "/product/endowment/commissions/0", sel: `.kcostitem [data-row="to_policy_year"]`, file: "liability_assumptions_endowment.yaml", table: act355BySex},
		{name: "income rider by age", route: "/product/fia/riders/0", sel: `.kincome [data-row="withdrawal_pct_by_age"]`, file: "liability_assumptions_fia.yaml", table: act355Pages[1].table, setUp: act355Pages[1].setUp},
		{name: "treaty YRT rates", route: "/product/preneed_re/reinsurance/1", sel: `#treaty-page [data-row="rates"]`, file: "reinsurance_preneed.yaml", table: act355BySex},
		{name: "guaranteed minimum rate", route: "/product/fda/crediting", sel: `[data-part="floor"]`, file: "liability_assumptions_fda.yaml", table: act355BySex},
		{name: "loan rate", route: "/product/act355_loans/loans", sel: "[data-loan-rate]", file: "wl_loans.yaml", table: act355BySex, setUp: act355Pages[0].setUp, tableOnly: true},
		{name: "scheduled premium", route: "/product/term/premiums", sel: "[data-scheduled-premium]", file: "liability_assumptions_term.yaml", table: byYear, tableOnly: true, setUp: func(t *testing.T, e *env) {
			const file = "liability_assumptions_term.yaml"
			writeTo(t, filepath.Join(e.td, file), regexp.MustCompile(`(?m)^premium:.*\n(?:[ \t#].*\n)*`).ReplaceAllString(e.readFile(file), "")+"\npremium: {type: fixed_pct, pct_of: face, pct_by_policy_year: [0.02]}\n")
		}},
		{name: "mortality table", route: "/product/term/mortality", sel: `[data-table-std="mortality.table"]`, file: "liability_assumptions_term.yaml", table: mortality, tableOnly: true},
	} {
		for _, kind := range []string{"table", "column"} {
			if kind == "column" && c.tableOnly {
				continue
			}
			t.Run(c.name+"/"+kind, func(t *testing.T) {
				e := newEnvWith(t, act355Projection)
				if c.setUp != nil {
					c.setUp(t, e)
				}
				e.open(c.route)
				e.act442Pick(kind, c.sel, c.table)
				e.srcPick(c.sel, "more:Varies by…")
				e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
				e.clickSel(`.kmenu button[data-value="dim:sex"]`)
				e.quietPage()
				e.act378Release()
				e.act421Landed()
				e.act442Lost(act442Overtaken)
				if got := strings.Join(e.act421Page(), "\n"); strings.Contains(got, "act442_late") || strings.Contains(got, "[inforce] issue_age") {
					t.Errorf("the pick is on the page:\n%s", got)
				}
				e.act442Save()
				if got := strings.Join(e.act421Page(), "\n"); strings.Contains(got, "act442_late") || strings.Contains(got, "[inforce] issue_age") {
					t.Errorf("the pick is on the page opened again:\n%s", got)
				}
				if got := e.readFile(c.file); strings.Contains(got, "act442_late") || strings.Contains(got, "from_inforce: issue_age") || !regexp.MustCompile(`sex: (female|\[?F)`).MatchString(got) {
					t.Errorf("the file holds:\n%s", got)
				}
				e.noErrors("Varies by over a late pick")
			})
		}
	}
}

// Two tables picked in one input, the first answered last: the second, the
// later choice, is on the page and in the file.
func TestLaterPickWins(t *testing.T) {
	for _, c := range []struct{ name, route, sel, file string }{
		{"lapse scale", "/product/fda/lapse", act421Scale, "liability_assumptions_fda.yaml"},
		{"guaranteed minimum rate", "/product/fda/crediting", `[data-part="floor"]`, "liability_assumptions_fda.yaml"},
		{"treaty YRT rates", "/product/preneed_re/reinsurance/1", `#treaty-page [data-row="rates"]`, "reinsurance_preneed.yaml"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.open(c.route)
			e.wait(`!!document.querySelector(` + jsString(c.sel+" .src") + `)`)
			e.act421Hold()
			// (window.__second lets the second answer alone.)
			e.js(`(() => { const f = window.fetch; let n = 0, first; window.__first = () => first(); window.fetch = async (...a) => { if (a[0] === "/api/tables/pick" && ++n === 1) await new Promise((r) => { first = r; }); return f(...a); }; return true; })()`, nil)
			for i, text := range []string{"sex,value\nM,0.01\nF,0.012\n", "sex,value\nM,0.011\nF,0.013\n"} {
				picked := filepath.Join(filepath.Dir(e.td), []string{"act442_first.csv", "act442_second.csv"}[i])
				writeTo(t, picked, text)
				e.act355Pick(c.sel, picked)
				e.wait(`!document.querySelector("dialog[open]")`)
			}
			e.act378Release()
			e.js(`(window.__first(), true)`, nil)
			e.act421Landed()
			if got := e.act442Shown(c.sel); got != "table tables/act442_second.csv" {
				t.Errorf("the page shows %q", got)
			}
			if notes := e.act421Notes(); len(notes) > 0 {
				t.Errorf("the page says %q", notes)
			}
			e.act442Save()
			if got := e.act442Shown(c.sel); got != "table tables/act442_second.csv" || strings.Contains(e.readFile(c.file), "act442_first") {
				t.Errorf("opened again, the page shows %q", got)
			}
			e.noErrors("two picks in one input")
		})
	}
}

// Base chosen on a sensitivity's page while a table picked there is on its way
// is kept.
func TestLatePickYieldsToBase(t *testing.T) {
	e := newEnv(t)
	writeTo(t, filepath.Join(e.td, "sens", "act421.yaml"), "format_version: 2\nextends: ../"+act421File+"\nbasis_name: act421\nlapse: {scalar: 1.25}\n")
	writeTo(t, filepath.Join(e.td, "sensitivities.yaml"), "format_version: 2\nsensitivities:\n  - name: act421\n    lines:\n      fda: sens/act421.yaml\n")
	e.open(sensRoute("act421", "fda", "lapse"))
	e.act442Pick("table", act421Scale, act355BySex)
	e.srcPick(act421Scale, "base")
	e.click("dialog[open] .dfoot", "Use the base")
	e.act378Release()
	e.act421Landed()
	e.act442Lost(act442Overtaken)
	if got := e.act442Shown(act421Scale); !strings.HasPrefix(got, "base") {
		t.Errorf("the page shows %q", got)
	}
	e.act442Save()
	if got := e.readFile("sens/act421.yaml"); strings.Contains(got, "scalar") {
		t.Errorf("the sensitivity holds:\n%s", got)
	}
}

// The premium's column is written to the file format as it is picked: a Save
// pressed meanwhile waits for it.
func TestSaveWaitsForPremiumColumn(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/premiums")
	e.wait(`!!document.querySelector("[data-scheduled-premium] .src")`)
	e.act421HoldPath("/api/layouts/save")
	e.srcPick("[data-scheduled-premium]", "inforce:issue_age")
	e.wait(`!!document.querySelector("dialog[open] .dfoot .primary")`)
	for i := 0; i < 3 && e.has("dialog[open] .dfoot .primary"); i++ {
		e.clickSel("dialog[open] .dfoot .primary")
		e.js(`new Promise((r) => setTimeout(() => r(true), 300))`, nil)
	}
	e.wait(`window.__held > 0`)
	var pending bool
	if e.js(`import("./picker.js").then((m) => !!m.pickPending())`, &pending); !pending {
		t.Error("the page does not wait for the column")
	}
	e.js(`window.__let()`, nil)
	e.act421Landed()
	if got := e.act442Shown("[data-scheduled-premium]"); got != "inforce issue_age" {
		t.Errorf("the page shows %q", got)
	}
	e.noErrors("a late premium column")
}

// A number typed as the choice beside it is changed is no pick: nothing is said
// of one, and the next pick saves.
func TestTypedThenChoiceSaysNothing(t *testing.T) {
	const growth = `[data-row="index.fixed_growth"]`
	index := func(v string) string {
		return `(() => { const s = document.querySelector('#main select[aria-label="Index"]'); s.value = ` + jsString(v) + `; s.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`
	}
	e := newEnv(t)
	e.open("/product/iul/strategies/0")
	e.wait(`!!document.querySelector('#main select[aria-label="Index"]')`)
	e.js(index("__fixed_growth"), nil)
	e.wait(`!!document.querySelector('` + growth + ` input')`)
	e.js(`(() => { const i = document.querySelector('`+growth+` input'); i.focus(); i.value = "0.04"; i.dispatchEvent(new Event("input", { bubbles: true })); return `+index("NDX")+`; })()`, nil)
	e.js(`new Promise((r) => setTimeout(() => r(true), 700))`, nil)
	if notes := e.act421Notes(); len(notes) > 0 {
		t.Errorf("the page says %q", notes)
	}
	e.act442Pick("table", `[data-row="index.dividend_yield"]`, act355BySex)
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.act378Release()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if got := e.readFile("liability_assumptions_iul.yaml"); !strings.Contains(got, "act442_late.csv") {
		t.Error("the next pick is not saved")
	}
}
