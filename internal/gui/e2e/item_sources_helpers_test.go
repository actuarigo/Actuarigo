//go:build e2e

package e2e

// The model and the moves the item-source tests share (walk findings 46,
// 48, 50, 57, 105, 109 and 117, and the every-field replay of a named
// item's sources, item_sources_replay_test.go): on a named item's page a
// number set from a table, an in-force column or Varies by rules is saved
// and reopens as chosen.

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// itemSrcProjection is the item-source tests' model: an endowment
// (commission and expense items), a fixed indexed annuity (commission and
// expense items, index and fixed strategies), two with a lifetime income
// rider set in its own file (a simple roll-up, and a multiple of the
// credited rate), a deferred annuity with an income rider, a preneed line
// with riders and treaties, term
// and whole life lines with their riders (term, accidental death,
// accelerated critical illness) and a deferred annuity with a funds
// withheld (modco) treaty. The sensitivity covers every line but the
// treaty-only deferred annuity (a sensitivity has no treaties).
// Each line reads its own copy of its in-force file and layout
// (itemSrcLines), with the source columns added.
const itemSrcProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: endowment, product: endowment, inforce: is_endowment.csv, inforce_layout: inforce/is_endowment.yaml, assumptions: liability_assumptions_endowment.yaml, reserve_method: pv_cash_flows}
  - {name: fia, product: fia, inforce: is_fia.csv, inforce_layout: inforce/is_fia.yaml, assumptions: liability_assumptions_fia.yaml, reserve_method: pv_cash_flows}
  - {name: fiag, product: fia, inforce: is_fiag.csv, inforce_layout: inforce/is_fiag.yaml, assumptions: fia_glwb.yaml, reserve_method: pv_cash_flows}
  - {name: fiagc, product: fia, inforce: is_fiagc.csv, inforce_layout: inforce/is_fiagc.yaml, assumptions: is_glwb_credited.yaml, reserve_method: pv_cash_flows}
  - {name: fdag, product: fda, inforce: is_fdag.csv, inforce_layout: inforce/is_fdag.yaml, assumptions: fda_glwb.yaml, reserve_method: pv_cash_flows}
  - {name: rpre, product: preneed, inforce: is_rpre.csv, inforce_layout: inforce/is_rpre.yaml, assumptions: riders_preneed.yaml, reinsurance: reinsurance_preneed.yaml, reserve_method: pv_cash_flows}
  - {name: rterm, product: term, inforce: is_rterm.csv, inforce_layout: inforce/is_rterm.yaml, assumptions: riders_term.yaml, reserve_method: pv_cash_flows}
  - {name: rwl, product: whole_life, inforce: is_rwl.csv, inforce_layout: inforce/is_rwl.yaml, assumptions: riders_wl.yaml, reserve_method: pv_cash_flows}
  - {name: fdare, product: fda, inforce: is_fdare.csv, inforce_layout: inforce/is_fdare.yaml, assumptions: liability_assumptions_fda.yaml, reinsurance: reinsurance_fda.yaml, reserve_method: pv_cash_flows}
`

// itemSrcLines are each line's in-force file and layout the copies are
// made from.
var itemSrcLines = map[string][2]string{
	"endowment": {"modelpoints_endowment.csv", "inforce/actuarigo_standard.yaml"},
	"fia":       {"modelpoints_fia.csv", "inforce/actuarigo_fia.yaml"},
	"fiag":      {"modelpoints_fia.csv", "inforce/actuarigo_fia.yaml"},
	"fiagc":     {"modelpoints_fia.csv", "inforce/actuarigo_fia.yaml"},
	"fdag":      {"modelpoints_fda_glwb.csv", "inforce/actuarigo_fda_glwb.yaml"},
	"rpre":      {"modelpoints.csv", "inforce/actuarigo_standard.yaml"},
	"rterm":     {"modelpoints_riders_term.csv", "inforce/actuarigo_riders.yaml"},
	"rwl":       {"modelpoints_riders_wl.csv", "inforce/actuarigo_riders.yaml"},
	"fdare":     {"modelpoints_fda.csv", "inforce/actuarigo_fda.yaml"},
}

// The source columns each copy adds, declared as attributes of its layout
// (an In-force column the source menu reads with no question asked): a
// rate, a whole number of years, a crediting term in months, and band, a
// code with four values (five rules: one per band and any other).
const (
	srcRate = "src_rate"
	srcYear = "src_year"
	srcTerm = "src_term"
	srcBand = "band"
	srcAge  = "src_age"
	srcAmt  = "src_amount"
)

// itemSrcBases are the lines' assumption files (a sensitivity's base).
var itemSrcBases = map[string]string{"endowment": "liability_assumptions_endowment.yaml", "fia": "liability_assumptions_fia.yaml", "fiag": "fia_glwb.yaml",
	"fiagc": "is_glwb_credited.yaml", "fdag": "fda_glwb.yaml", "rpre": "riders_preneed.yaml", "rterm": "riders_term.yaml", "rwl": "riders_wl.yaml"}

// itemSrcLineNames are the model's lines in order.
var itemSrcLineNames = []string{"endowment", "fia", "fiag", "fiagc", "fdag", "rpre", "rterm", "rwl"}

// itemSrcSens is the sensitivity over the three lines, each its own
// override file extending the line's base (nothing set).
const itemSrcSens = "is_sens"

// newItemSrcEnv is a fresh copy of the item-source model: the lines'
// in-force copies, the sensitivity, and the tables the tests pick (by sex
// and by band, of rates, years and terms).
func newItemSrcEnv(t *testing.T) *env {
	t.Helper()
	// A field's replay on a sensitivity over each form of its base takes
	// a few minutes: a browser lifetime to match.
	e := newEnvSetUpFor(t, itemSrcProjection, nil, nil, 12*time.Minute)
	for line, src := range itemSrcLines {
		e.itemSrcInforce(line, src[0], src[1])
	}
	// The cap strategy solved at renewal (its At renewal and Option
	// pricing fields drawn).
	fia := e.readFile("liability_assumptions_fia.yaml")
	const capped = "      cap_by_policy_year: [0.08, 0.07, 0.06]\n"
	if !strings.Contains(fia, capped) {
		t.Fatal("the FIA fixture has no SP500_CAP cap")
	}
	fia = strings.Replace(fia, capped, capped+"      renewal: {solve: cap, budget: specified, pricing: {volatility: 0.18, risk_free: {tenor: 3m}}}\n", 1)
	// The fixed indexed annuity's maintenance share of account value by
	// policy year (its Rate's list drawn).
	const avRate = "      charged_on: account_value\n      rate: 0.0010\n"
	if !strings.Contains(fia, avRate) {
		t.Fatal("the FIA fixture has no maintenance share of account value")
	}
	fia = strings.Replace(fia, avRate, "      charged_on: account_value\n      rate_by_policy_year: [0.0010, 0.0008]\n", 1)
	if err := os.WriteFile(filepath.Join(e.td, "liability_assumptions_fia.yaml"), []byte(fia), 0o644); err != nil {
		t.Fatal(err)
	}
	// An income rider whose roll-up is a multiple of the credited rate
	// (its Multiple of credited drawn).
	glwb := e.readFile("fia_glwb.yaml")
	const simple = "      roll_up: {rate: 0.07, type: simple, years: 10, until_first_withdrawal: true, from: issue}\n"
	if !strings.Contains(glwb, simple) {
		t.Fatal("the GLWB fixture has no simple roll-up")
	}
	glwb = strings.Replace(glwb, simple, "      roll_up: {type: credited_interest_multiple, multiplier: 1.2, years: 10, until_first_withdrawal: true, from: issue}\n", 1)
	if err := os.WriteFile(filepath.Join(e.td, "is_glwb_credited.yaml"), []byte(glwb), 0o644); err != nil {
		t.Fatal(err)
	}
	// The coinsurance and funds withheld treaties recaptured after year
	// 10, so their recapture fees are used, and in effect from the valuation date, so their ceding
	// commissions are.
	re := e.readFile("reinsurance_preneed.yaml")
	const allowance = "    allowance_pct_of_premium_by_policy_year: [0.60, 0.10]\n"
	if !strings.Contains(re, allowance) {
		t.Fatal("the treaty fixture has no coinsurance allowance")
	}
	re = strings.Replace(re, allowance, allowance+"    recapture_after_policy_year: 10\n    effective: valuation_date\n", 1)
	if err := os.WriteFile(filepath.Join(e.td, "reinsurance_preneed.yaml"), []byte(re), 0o644); err != nil {
		t.Fatal(err)
	}
	fda := e.readFile("reinsurance_fda.yaml")
	const modco = "    modco_rate: {tenor: 10y, scalar: 1.0, spread: -0.0050}\n"
	if !strings.Contains(fda, modco) {
		t.Fatal("the funds withheld treaty fixture has no modco rate")
	}
	fda = strings.Replace(fda, modco, modco+"    recapture_after_policy_year: 10\n    effective: valuation_date\n", 1)
	if err := os.WriteFile(filepath.Join(e.td, "reinsurance_fda.yaml"), []byte(fda), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range itemSrcTables {
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bases := itemSrcBases
	var lines strings.Builder
	for _, line := range itemSrcLineNames {
		rel := "sens/is_" + line + ".yaml"
		if err := os.WriteFile(filepath.Join(e.td, rel), []byte("format_version: 2\nextends: ../"+bases[line]+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&lines, "      %s: %s\n", line, rel)
	}
	sens := e.readFile("sensitivities.yaml")
	if err := os.WriteFile(filepath.Join(e.td, "sensitivities.yaml"), []byte(sens+"  - name: "+itemSrcSens+"\n    lines:\n"+lines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return e
}

// itemSrcTables are the tables the tests pick: by sex and by band, of
// rates, whole years and crediting terms.
var itemSrcTables = map[string]string{
	"is_rate_by_sex.csv":  "sex,value\nM,0.021\nF,0.032\n",
	"is_year_by_sex.csv":  "sex,value\nM,3\nF,4\n",
	"is_term_by_sex.csv":  "sex,value\nM,24\nF,36\n",
	"is_age_by_sex.csv":   "sex,value\nM,90\nF,95\n",
	"is_amt_by_sex.csv":   "sex,value\nM,5000\nF,6000\n",
	"is_rate_by_year.csv": "policy_year,rate\n1,0.021\n2,0.032\n3,0.035\n",
}

// itemSrcInforce writes the line's in-force copy (is_<line>.csv: the
// source columns added, each record's own values) and its layout's
// (inforce/is_<line>.yaml: the columns declared as attributes).
func (e *env) itemSrcInforce(line, csvName, layout string) {
	e.t.Helper()
	f, err := os.Open(filepath.Join(e.td, csvName))
	if err != nil {
		e.t.Fatal(err)
	}
	rows, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		e.t.Fatal(err)
	}
	bands := []string{"A", "B", "C", "D"}
	for i := range rows {
		if i == 0 {
			rows[i] = append(rows[i], srcRate, srcYear, srcTerm, srcBand, srcAge, srcAmt)
			continue
		}
		rows[i] = append(rows[i], fmt.Sprintf("0.0%d", 1+i%4), fmt.Sprint(2+i%3), fmt.Sprint(12*(1+i%3)), bands[i%4], fmt.Sprint(90+i%5), fmt.Sprint(5000+1000*(i%3)))
	}
	out, err := os.Create(filepath.Join(e.td, "is_"+line+".csv"))
	if err != nil {
		e.t.Fatal(err)
	}
	w := csv.NewWriter(out)
	w.WriteAll(rows)
	out.Close()
	raw, err := os.ReadFile(filepath.Join(e.td, layout))
	if err != nil {
		e.t.Fatal(err)
	}
	var decl string
	for _, c := range []string{srcRate, srcYear, srcTerm, srcBand, srcAge, srcAmt} {
		decl += fmt.Sprintf("  %s: {column: %s}\n", c, c)
	}
	text := string(raw)
	if strings.Contains(text, "\nattributes:\n") {
		text = strings.Replace(text, "\nattributes:\n", "\nattributes:\n"+decl, 1)
	} else {
		text = strings.Replace(text, "\nfields:\n", "\nattributes:\n"+decl+"\nfields:\n", 1)
	}
	if err := os.WriteFile(filepath.Join(e.td, "inforce", "is_"+line+".yaml"), []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// itemSrcValues are a source's numbers by kind of field: a rate, whole
// years, a crediting term in months (each valid for its kind), the column
// and the tables of that kind.
type itemSrcValues struct {
	column, table string
	vals          []string // three rules: female, male, any other; five: A, B, C, D, any other
}

var (
	srcOfRate = itemSrcValues{srcRate, "is_rate_by_sex.csv", []string{"0.011", "0.012", "0.013", "0.014", "0.015"}}
	srcOfYear = itemSrcValues{srcYear, "is_year_by_sex.csv", []string{"2", "3", "4", "5", "6"}}
	srcOfTerm = itemSrcValues{srcTerm, "is_term_by_sex.csv", []string{"24", "36", "48", "60", "72"}}
	srcOfAge  = itemSrcValues{srcAge, "is_age_by_sex.csv", []string{"86", "87", "88", "89", "91"}}
	srcOfAmt  = itemSrcValues{srcAmt, "is_amt_by_sex.csv", []string{"5001", "5002", "5003", "5004", "5005"}}
	srcOfList = itemSrcValues{srcRate, "is_rate_by_year.csv", []string{"0.011", "0.012", "0.013", "0.014", "0.015"}}
)

// fieldBox is a varied input's box in the row sel.
func fieldBox(sel string) string {
	return `document.querySelector(` + jsString(sel+" [data-varied]") + `)`
}

// srcPick picks entry value of the source menu of the field's head (the
// row sel's first source button).
func (e *env) srcPick(sel, value string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.clickSel(sel + " .src")
	item := `.kmenu button[data-value=` + jsString(value) + `]`
	e.wait(`!!document.querySelector(` + jsString(item) + `)`)
	e.clickSel(item)
}

// srcTable sets the field in row sel to the table at path (Table… › the
// drawer's Browse › the file).
func (e *env) srcTable(sel, path string) {
	e.t.Helper()
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.clickSel(sel + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value=drawer]")`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
	e.clickSel(".kbrowser [data-browser-browse]")
	e.pickPath(path)
	// The table is in the field once the server has answered (ACT-378).
	e.js(`import("./picker.js").then(async (m) => { while (m.tablePicking()) await m.tablePicking(); return true; })`, nil)
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
}

// srcColumn sets the field in row sel to the in-force column col.
func (e *env) srcColumn(sel, col string) {
	e.t.Helper()
	e.srcPick(sel, "inforce:"+col)
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
}

// isVector reports whether the field in row sel is a list by policy year:
// varied by a field, its lists are a table (By policy year · varies by …).
func isVector(sel string) bool { return strings.Contains(sel, `_by_policy_year"]`) }

// srcValueFirst puts the field in row sel on one value (v) when it is not:
// Varies by… starts from one value.
func (e *env) srcValueFirst(sel, v string) {
	e.t.Helper()
	var view string
	e.js(fieldBox(sel)+`?.dataset.view || ""`, &view)
	var src string
	e.js(fieldBox(sel)+`?.querySelector(".src")?.textContent || ""`, &src)
	if view == "one" && strings.HasPrefix(src, "Value") {
		return
	}
	e.srcPick(sel, "value")
	e.keepFirstBranch()
	// (On a sensitivity whose base is blank or a column, the first Value
	// opens the field on that, the second gives a box to type in. A
	// column's choice for its blank cells is no such box.)
	const box = ` [data-varied] input:not([readonly]):not([type="radio"])`
	for i := 0; i < 2 && !e.has(sel+box); i++ {
		e.srcPick(sel, "value")
	}
	e.wait(`!!document.querySelector(` + jsString(sel+box) + `)`)
	// (A sensitivity's Value is drawn as one value once its box is left: in
	// the box first, as a user is, or there is nothing to leave.)
	e.js(`(document.querySelector(`+jsString(sel+" [data-varied] input")+`)?.focus(), true)`, nil)
	e.typeIn(sel+" [data-varied] input", v)
	e.js(`(document.querySelector(`+jsString(sel+" [data-varied] input")+`)?.blur(), true)`, nil)
	e.wait(fieldBox(sel) + `?.dataset.view === "one"`)
}

// keepFirstBranch answers Value's question from rules by policy (which
// branch to keep for every policy): the first; nothing when not asked.
func (e *env) keepFirstBranch() {
	e.t.Helper()
	e.js(`(async () => { for (let i = 0; i < 10; i++) { const k = document.querySelector("dialog [data-keep-branch]"); if (k) { document.querySelector("dialog .dfoot .primary").click(); return true; } await new Promise(r => setTimeout(r, 50)); } return false; })()`, nil)
}

// srcRules varies the field in row sel by dim (sex: female, male and any
// other, three rules; band: A to D and any other, five), typing vals in
// that order; a row on Base (a sensitivity's) is put on Value first. A
// list by policy year varied by a field is a list per value (a rule
// each), each the one value first typed.
func (e *env) srcRules(sel, dim string, vals []string) {
	e.t.Helper()
	// Varied already (or a sensitivity's base varied): one value first,
	// else Varies by… opens the rules editor or the base's rows.
	for i := 0; i < 3; i++ {
		var view string
		e.js(fieldBox(sel)+`?.dataset.view || ""`, &view)
		_, text := e.srcShown(sel)
		if view != "expanded" && view != "collapsed" && view != "rules" && view != "pivot" && !(view == "sens" && (strings.Contains(text, "rule") || strings.Contains(text, "varies by"))) {
			break
		}
		e.srcPick(sel, "value")
		e.keepFirstBranch()
	}
	// Varying a fixed strategy or cumulative utilization directly from a column or a table
	// starts each branch on an empty list. The loader requires a
	// nonempty schedule in every branch. Seed the pivot before splitting it.
	if strings.Contains(sel, `[data-row="declared_rate_by_policy_year"]`) || strings.Contains(sel, `[data-row="utilization_by_policy_year"]`) {
		e.srcValueFirst(sel, vals[0])
		e.typeIn(sel+" [data-varied] input", vals[0])
	}
	e.srcPick(sel, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:` + dim + `"]')`)
	e.clickSel(`.kmenu button[data-value="dim:` + dim + `"]`)
	e.wait(fieldBox(sel) + `?.dataset.view === "pivot" || ` + fieldBox(sel) + `?.dataset.view === "expanded"`)
	var view string
	if e.js(fieldBox(sel)+`.dataset.view`, &view); view == "pivot" {
		return
	}
	keys := map[string][]string{"sex": {"female", "male"}, srcBand: {"A", "B", "C", "D"}}[dim]
	rows := make([]string, 0, len(keys)+1)
	for _, k := range keys {
		rows = append(rows, sel+` [data-branch="`+k+`"]`)
	}
	rows = append(rows, sel+` [data-branch-rest]`)
	for i, r := range rows {
		for j := 0; j < 2 && !e.has(r+" input:not([readonly])"); j++ {
			e.sensPick(r, "value")
		}
		e.wait(`!!document.querySelector(` + jsString(r+" input:not([readonly])") + `)`)
		e.typeIn(r+" input", vals[i])
	}
}

// srcShown is how the field in row sel reads: its head's source and text.
func (e *env) srcShown(sel string) (src, text string) {
	e.t.Helper()
	var got [2]string
	e.js(`(() => { const b = `+fieldBox(sel)+`; if (!b) return ["", ""]; const h = b.querySelector(".num") || b;
		return [(h.querySelector(".src") || {}).textContent || "", ((h.querySelector(".txt") || h.querySelector("input") || {}).textContent || (h.querySelector("input") || {}).value || "").trim()]; })()`, &got)
	return strings.TrimSuffix(strings.TrimSpace(got[0]), " ▾"), got[1]
}

// srcWant is what the field shows once reopened after a source was saved:
// "" when it shows it.
func (e *env) srcWant(sel, source string, v itemSrcValues) string {
	e.t.Helper()
	src, text := e.srcShown(sel)
	ok := false
	switch source {
	case "table":
		ok = src == "Table" && strings.Contains(text, v.table)
	case "column":
		ok = src == "In-force" && strings.Contains(text, v.column)
	case "rules3":
		ok = src == "Varies by" && strings.Contains(text, "Sex") && strings.Contains(text, "3 rules") ||
			isVector(sel) && src == "Table" && strings.Contains(text, "varies by sex")
	case "rules5":
		ok = src == "Varies by" && strings.Contains(text, "5 rules") ||
			isVector(sel) && src == "Table" && strings.Contains(text, "varies by band")
	}
	if ok {
		return ""
	}
	return fmt.Sprintf("reopened as %s %q", src, text)
}

// srcSet sets the field in row sel from source (table, column, rules3,
// rules5) with v's numbers.
func (e *env) srcSet(sel, source string, v itemSrcValues) {
	e.t.Helper()
	switch source {
	case "table":
		e.srcTable(sel, filepath.Join(e.td, v.table))
	case "column":
		e.srcColumn(sel, v.column)
	case "rules3":
		e.srcRules(sel, "sex", v.vals[:3])
	case "rules5":
		e.srcRules(sel, srcBand, v.vals)
	}
}
