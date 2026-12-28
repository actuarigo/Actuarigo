//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// The strategy page and a strategy sensitivity let a choice be undone: the
// spread method (ACT-177), a variant's kind (ACT-183), a later schedule's
// own mix (ACT-186) and Base on every field (ACT-185). Each case saves,
// reopens from disk and, where numbers could move, runs against a control.

// assetRun runs the coverage model (under the sensitivity sens, "" for none)
// and gives the files a strategy moves: the asset files and statements.
func assetRun(t *testing.T, model, sens string) map[string][]byte {
	t.Helper()
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = t.TempDir()
	if sens == "" {
		o.Sensitivities = ""
	} else {
		o.SensitivitiesRun = []string{sens}
	}
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the run (sensitivity %q): %v", sens, err)
	}
	out := map[string][]byte{}
	err = filepath.WalkDir(o.Out, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(o.Out, p)
		rel = filepath.ToSlash(rel)
		if sens != "" {
			var ok bool
			if _, rel, ok = strings.Cut(rel, sens+"/"); !ok {
				return nil
			}
		}
		if strings.Contains(rel, "/") {
			return nil // a line's own copy, which a sensitivity does not write
		}
		if n := rel; n == "asset_cashflows.csv" || n == "asset_trades.csv" || n == "asset_holdings_eoy.csv" || strings.HasPrefix(n, "balance_sheet") || strings.HasPrefix(n, "income_statement") {
			out[rel], err = os.ReadFile(p)
		}
		return err
	})
	if err != nil || len(out) < 3 {
		t.Fatalf("the run's asset files: %d, %v", len(out), err)
	}
	return out
}

// newVariant makes the sensitivity name with a variant of the projection's
// strategy: its file.
func newVariant(e *env, model, name string) string {
	e.t.Helper()
	var ok bool
	e.js(`(async () => { const { api } = await import("./api.js"); const p = `+jsString(filepath.Join(model, "sensitivities.yaml"))+`;
		const r = await api.createSensitivity({ name: `+jsString(name)+`, strategy: "none" }); if (!r.ok) return false;
		return (await api.sensStrategy({ path: p, name: `+jsString(name)+`, variant: true })).ok; })()`, &ok)
	if !ok {
		e.t.Fatal("no variant")
	}
	return filepath.Join(model, "sens", "strategy_"+name+".yaml")
}

// useStrategy makes text the strategy the coverage model runs.
func useStrategy(t *testing.T, model, text string) {
	t.Helper()
	writeTo(t, filepath.Join(model, "strategies", "coverage_fixed.yaml"), text)
}

// vm20Tables puts the VM-20 spread tables beside the model's strategies.
func vm20Tables(t *testing.T, model string) {
	t.Helper()
	for to, from := range map[string]string{"tables_f_g.csv": "../../../testdata/reporting/vm20/tables_f_g.csv", "tables_h_i.csv": "../../../testdata/reporting/vm20/tables_h_i.csv",
		"table_k.csv": "../../../tables/USA_Assets/vm20_table_k.csv"} {
		writeTo(t, filepath.Join(model, "strategies", to), readText(t, from))
	}
}

const spreadMethod = `[id="field-spreads.method"] select`

func (e *env) spreadShown(key string) string {
	var s string
	e.js(`document.querySelector('[id="field-spreads.`+key+`"]').querySelector("select, input").value`, &s)
	return s
}

func (e *env) openSpreads() {
	e.t.Helper()
	e.coldOpen("/strategy/coverage_fixed")
	e.wait(`!!document.querySelector("#advanced-toggle") && !!document.querySelector(` + jsString(spreadMethod) + `)`)
	e.clickSel("#advanced-toggle")
}

// ACT-177: VM-20 benchmark spreads chosen and saved, the ordinary spreads
// can be chosen again: in the same session with their table back, and on a
// page opened afresh with the table chosen; VM-20's own settings leave the
// file, every other setting stays, and the run is the original's. The
// ordinary table, long-term table and months to grade are not kept once the
// page is left: the page names them, once, before the choice is made. Edit
// as text takes the original file without a complaint.
func TestStrategySpreadMethodBack(t *testing.T) {
	e, model := newStarterEnv(t, "assets_coverage")
	vm20Tables(t, model)
	file := filepath.Join(model, "strategies", "coverage_fixed.yaml")
	ordinary := assetRun(t, model, "")
	writeTo(t, filepath.Join(model, "assets", "spreads_long.csv"), "rating,years_to_maturity,value\nA,1,0.02\nA,30,0.03\nBBB,1,0.03\nBBB,30,0.04\n")
	writeTo(t, file, strings.Replace(readText(t, file), "spreads: {table: ../assets/spreads.csv}",
		"spreads: {table: ../assets/spreads.csv, long_term_table: ../assets/spreads_long.csv, grade_months: 24}", 1))
	original, was := readText(t, file), yamlOf(t, file)
	want := assetRun(t, model, "")
	if len(differing(ordinary, want)) == 0 {
		t.Error("the long-term spreads move nothing: the control proves nothing")
	}
	// The page's notes on going back: at most one.
	note := func() string {
		t.Helper()
		var notes []string
		e.js(`[...document.querySelectorAll("[data-method-note]")].map((n) => n.textContent)`, &notes)
		if len(notes) > 1 {
			t.Errorf("said %d times: %q", len(notes), notes)
		}
		return strings.Join(notes, "")
	}
	const lost = ": New money spread table, Long-term spread table and Months to grade."
	toVM20 := func() {
		t.Helper()
		e.typeIn(spreadMethod, "vm20")
		if n := note(); !strings.HasPrefix(n, "Once you save and leave this page") || !strings.HasSuffix(n, lost) {
			t.Errorf("before VM-20 is saved the page says %q", n)
		}
		for k, v := range map[string]string{"table": "tables_f_g.csv", "long_term_table": "tables_h_i.csv", "pbr_rating_table": "table_k.csv"} {
			e.typeIn(`[id="field-spreads.`+k+`"] input`, v)
		}
		e.switchSave()
		if m, _ := ownAt(t, file, "spreads.method"); m != "vm20" {
			t.Fatalf("VM-20 spreads saved as %v", m)
		}
	}
	e.openSpreads()
	if n := note(); n != "" {
		t.Errorf("on the ordinary spreads the page says %q", n)
	}
	toVM20()
	if len(differing(want, assetRun(t, model, ""))) == 0 {
		t.Error("VM-20 spreads move nothing: the control proves nothing")
	}
	// The same session: the ordinary table comes back with the method.
	e.typeIn(spreadMethod, "")
	e.wait(`document.querySelector('[id="field-spreads.table"] input').value.endsWith("spreads.csv")`)
	e.switchSave()
	if got := yamlOf(t, file); !reflect.DeepEqual(got, was) {
		t.Errorf("back in the session:\n%s", readText(t, file))
	}
	if d := differing(want, assetRun(t, model, "")); len(d) > 0 {
		t.Errorf("back in the session, the run differs in %v", d)
	}
	// Opened afresh on VM-20: the method is offered and the table chosen.
	e.openSpreads()
	toVM20()
	e = startStarter(t, model)
	e.openSpreads()
	if m := e.spreadShown("method"); m != "vm20" {
		t.Fatalf("reopened, the method shows %q", m)
	}
	if n := note(); !strings.HasPrefix(n, "This file does not keep") || !strings.HasSuffix(n, lost) {
		t.Errorf("reopened on VM-20 the page says %q", n)
	}
	e.typeIn(spreadMethod, "")
	// The three the page named are blank, as are VM-20's.
	for _, k := range []string{"table", "long_term_table", "grade_months", "pbr_rating_table"} {
		if p := e.spreadShown(k); p != "" {
			t.Errorf("after a fresh page spreads.%s shows %q", k, p)
		}
	}
	e.typeIn(`[id="field-spreads.table"] input`, "../assets/spreads.csv")
	e.typeIn(`[id="field-spreads.long_term_table"] input`, "../assets/spreads_long.csv")
	e.typeIn(`[id="field-spreads.grade_months"] input`, "24")
	e.switchSave()
	e.openSpreads()
	if m := e.spreadShown("method"); m != "" {
		t.Errorf("reopened, the method shows %q", m)
	}
	if got := yamlOf(t, file); !reflect.DeepEqual(got, was) {
		t.Errorf("back from a fresh page:\n%s", readText(t, file))
	}
	if d := differing(want, assetRun(t, model, "")); len(d) > 0 {
		t.Errorf("back from a fresh page, the run differs in %v", d)
	}
	// Edit as text.
	toVM20()
	e.advanced(true)
	e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Edit as text")`)
	e.click("body", "Edit as text")
	e.wait(`!!document.querySelector("dialog textarea")`)
	asJSON, _ := json.Marshal(original)
	e.js(`document.querySelector("dialog textarea").value = `+string(asJSON), nil)
	e.click("dialog", "Save text")
	e.wait(`!document.querySelector("dialog") && !!document.querySelector(".toast, .banner.bad")`)
	if bad := e.act(`!document.querySelector(".banner.bad")`); !bad {
		t.Error("Edit as text complains of the original file")
	}
	e.advanced(false)
	if readText(t, file) != original {
		t.Error("Edit as text did not put the original back")
	}
	var textErrors []string
	e.js(`(async () => { const { api } = await import("./api.js"); return (await api.saveFile(`+jsString(file)+`, `+string(asJSON)+`, "strategy")).errors; })()`, &textErrors)
	if len(textErrors) > 0 {
		t.Errorf("Edit as text says of the original file: %v", textErrors)
	}
	e.noErrors("the spread method back")
}

// ACT-177 in a sensitivity: over a base on VM-20 spreads a variant takes the
// ordinary ones, and Base puts VM-20's back.
func TestStrategySpreadMethodVariant(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage")
	vm20Tables(t, model)
	file := filepath.Join(model, "strategies", "coverage_fixed.yaml")
	ordinary := assetRun(t, model, "")
	writeTo(t, file, strings.Replace(readText(t, file), "spreads: {table: ../assets/spreads.csv}",
		"spreads: {method: vm20, table: tables_f_g.csv, long_term_table: tables_h_i.csv, pbr_rating_table: table_k.csv}", 1))
	variant := newVariant(e, model, "v")
	const route = "/sensitivity/v/strategy/spreads"
	const method = "[id='field-spreads.method']"
	e.coldOpen(route)
	e.wait(`!!document.querySelector("` + method + `")`)
	e.segIn(method, "Spread method", "By rating and years to maturity")
	e.typeIn("[id='field-spreads.table'] input", "../assets/spreads.csv")
	e.switchSave()
	if d := differing(ordinary, assetRun(t, model, "v")); len(d) > 0 {
		t.Errorf("the variant on ordinary spreads differs from the ordinary run in %v:\n%s", d, readText(t, variant))
	}
	e.coldOpen(route)
	if s := e.segChosen(method, "Spread method"); s != "By rating and years to maturity" {
		t.Errorf("reopened on %q", s)
	}
	e.noErrors("a variant's spread method")
}

const holdStrategy = `format_version: 3
kind: none
templates:
  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}
  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}
spreads: {table: ../assets/spreads.csv}
cash: {rate: {tenor: 3m, scalar: 1.0, spread: -0.0025}, minimum_pct: 0.01}
`

// ACT-183: a variant switched to Hold to maturity saves, the settings that
// kind does not take left out: the variant's own over a base that holds to
// maturity, and the base's over one that invests (its costs of what it buys
// as a block). What the loader takes under every kind stays, and the run
// still uses it: the variant's own borrowing rate is charged. The run is that of a strategy written to hold, an unrelated
// setting stays, and Base puts the base back.
func TestStrategyVariantToHold(t *testing.T) {
	const route = "/sensitivity/v/strategy/kind"
	const kind = "[id='field-kind']"
	pickKind := func(e *env, label string) {
		e.t.Helper()
		e.coldOpen(route)
		e.wait(`!!document.querySelector("` + kind + `")`)
		e.segIn(kind, "Kind of strategy", label)
	}
	t.Run("own settings", func(t *testing.T) {
		e, model := sn3aEnv(t, "assets_coverage")
		useStrategy(t, model, holdStrategy)
		// (A strategy that invests needs a sale priority of its own here.)
		variant := newVariant(e, model, "v")
		untouched := readText(t, variant)
		want := assetRun(t, model, "v")
		writeTo(t, filepath.Join(model, "sens", "long.csv"), "rating,years_to_maturity,value\nA,1,0.02\nA,30,0.03\nBBB,1,0.03\nBBB,30,0.04\n")
		const others = "templates:\n  - {name: corp_a_10y, term_years: 9, frequency: 2, rating: A}\n  - {name: corp_bbb_5y, term_years: 4, frequency: 2, rating: BBB}\n" +
			"spreads: {long_term_table: long.csv, grade_months: 24}\ntransaction_costs_bps: 7\n"
		const kept = others + "cash: {minimum_pct: 0.02, borrowing_rate: 0.08, borrowing_limit_pct: 0.5}\n"
		writeTo(t, variant, untouched+"kind: invest_new_money\nweights: {corp_a_10y: 0.6, corp_bbb_5y: 0.4}\nshortfall: borrow\nbeyond_limit: sell_shortest\nfirst_trade: valuation\nmin_trade: 500\n"+
			kept+"bought_assets: {sale_priority: 1, investment_expense: 0.002}\n")
		if len(differing(want, assetRun(t, model, "v"))) == 0 {
			t.Error("investing moves nothing: the control proves nothing")
		}
		pickKind(e, "Hold to maturity")
		e.switchSave()
		saved, held := readText(t, variant), assetRun(t, model, "v")
		// The control, written by hand: the variant's own settings less the
		// ones the kind refuses, each key as it was.
		got := yamlOf(t, variant)
		delete(got, "kind") // the base's own
		writeTo(t, variant, untouched+kept)
		if was := yamlOf(t, variant); !reflect.DeepEqual(got, was) {
			t.Errorf("held to maturity keeps %v, want %v:\n%s", got, was, saved)
		}
		if d := differing(assetRun(t, model, "v"), held); len(d) > 0 {
			t.Errorf("held to maturity differs from the control in %v", d)
		}
		// Its own borrowing rate is charged: on the base's the run moves.
		writeTo(t, variant, untouched+strings.Replace(kept, "borrowing_rate: 0.08, ", "", 1))
		if len(differing(assetRun(t, model, "v"), held)) == 0 {
			t.Error("the borrowing rate moves nothing: the control proves nothing")
		}
		writeTo(t, variant, saved)
		e.coldOpen(route)
		if s := e.segChosen(kind, "Kind of strategy"); !strings.Contains(s, "Hold to maturity") {
			t.Errorf("reopened on %q", s)
		}
		e.noErrors("a variant to hold, its own settings")
	})
	t.Run("the base's settings", func(t *testing.T) {
		e, model := sn3aEnv(t, "assets_coverage")
		base := assetRun(t, model, "")
		variant := newVariant(e, model, "v")
		writeTo(t, variant, readText(t, variant)+"min_trade: 5000\n")
		pickKind(e, "Hold to maturity")
		// Back before saving: the variant's own setting returns.
		e.segIn(kind, "Kind of strategy", "Invest new money by weight")
		e.switchSave()
		if x, _ := ownAt(t, variant, "min_trade"); fmt.Sprint(x) != "5000" {
			t.Errorf("min_trade after there and back: %v", x)
		}
		if _, ok := ownAt(t, variant, "weights"); ok {
			t.Errorf("weights after there and back:\n%s", readText(t, variant))
		}
		e.segIn(kind, "Kind of strategy", "Hold to maturity")
		e.switchSave()
		if v, ok := ownAt(t, variant, "bought_assets"); !ok || v != nil {
			t.Errorf("bought_assets is %v, want removed whole:\n%s", v, readText(t, variant))
		}
		held := assetRun(t, model, "v")
		// The control: a strategy written on its own, holding to maturity.
		writeTo(t, filepath.Join(model, "sens", "control.yaml"), strings.Replace(holdStrategy, "table: ../assets", "table: ../assets", 1))
		sens := filepath.Join(model, "sensitivities.yaml")
		saved := readText(t, sens)
		writeTo(t, sens, strings.Replace(saved, "strategy: sens/strategy_v.yaml", "strategy: sens/control.yaml", 1))
		if d := differing(assetRun(t, model, "v"), held); len(d) > 0 {
			t.Errorf("held to maturity differs from the control in %v", d)
		}
		writeTo(t, sens, saved)
		if len(differing(base, held)) == 0 {
			t.Error("holding moves nothing: the control proves nothing")
		}
		// Reopened, then Base: nothing of the switch is left.
		e.coldOpen(route)
		if s := e.segChosen(kind, "Kind of strategy"); s != "Hold to maturity" {
			t.Errorf("reopened on %q", s)
		}
		e.clickSel("#reset-base")
		e.switchSave()
		if got := yamlOf(t, variant); len(got) != 2 {
			t.Errorf("Reset to Base left:\n%s", readText(t, variant))
		}
		if d := differing(base, assetRun(t, model, "v")); len(d) > 0 {
			t.Errorf("on Base the run differs from the base in %v", d)
		}
		e.noErrors("a variant to hold, the base's settings")
	})
}

const laterMixStrategy = `format_version: 3
kind: target_mix
templates:
  - {name: corp_a_10y,  term_years: 10, frequency: 2, rating: A}
  - {name: corp_bbb_5y, term_years: 5,  frequency: 2, rating: BBB}
weights_by_projection_year:
  - {from_year: 1, weights: {corp_a_10y: 0.6, corp_bbb_5y: 0.4}}
  - {from_year: 5, weights: {corp_a_10y: 0.5, corp_bbb_5y: 0.5}}
shortfall: sell_shortest
buckets:
  - {name: a, ratings: [AAA, AA, A], templates: [corp_a_10y]}
  - {name: b, ratings: [BBB], templates: [corp_bbb_5y]}
targets_by_projection_year:
  - {from_year: 1, targets: {a: 0.6, b: 0.4}}
  - {from_year: 5, targets: {a: 0.5, b: 0.5}}
tolerance: 0.05
spreads: {table: ../assets/spreads.csv}
cash: {rate: {tenor: 3m, scalar: 1.0, spread: -0.0025}, minimum_pct: 0.01}
bought_assets: {sale_priority: 1}
`

// ACT-186: Change the mix later shows Shares alone and Change the targets
// later Targets alone; each saves, reopens and moves the run.
func TestStrategyLaterSchedulesOwnMix(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage")
	useStrategy(t, model, laterMixStrategy)
	variant := newVariant(e, model, "v")
	last := assetRun(t, model, "v")
	for _, c := range []struct {
		section, list, own string
		names              [2]string
	}{{"buys", "weights_by_projection_year", "weights", [2]string{"corp_a_10y", "corp_bbb_5y"}}, {"mix", "targets_by_projection_year", "targets", [2]string{"a", "b"}}} {
		e.coldOpen("/sensitivity/v/strategy/" + c.section)
		list := "[data-item-groups='" + c.list + "']"
		e.wait(`!!document.querySelector("` + list + `")`)
		var rows []string
		e.js(`[...document.querySelectorAll("`+list+` .kgroup [data-row=weights], `+list+` .kgroup [data-row=targets]")].map((r) => r.dataset.row)`, &rows)
		if strings.Join(rows, ",") != c.own+","+c.own {
			t.Fatalf("%s draws %v, want %s for each of its two years", c.list, rows, c.own)
		}
		for i, v := range []string{"0.3", "0.7"} {
			cell := list + ` > .kgroup:nth-of-type(2) [data-row=` + c.own + `] [data-part='` + c.names[i] + `']`
			e.sensPick(cell, "value")
			e.typeIn(cell+" .num input", v)
		}
		e.switchSave()
		own, _ := ownAt(t, variant, c.list)
		steps, _ := own.([]any)
		if len(steps) != 2 || !reflect.DeepEqual(steps[1].(map[string]any)[c.own], map[string]any{c.names[0]: 0.3, c.names[1]: 0.7}) {
			t.Fatalf("%s saved as %v", c.list, own)
		}
		now := assetRun(t, model, "v")
		if len(differing(last, now)) == 0 {
			t.Errorf("%s moves nothing", c.list)
		}
		last = now
		e.coldOpen("/sensitivity/v/strategy/" + c.section)
		var shown string
		e.js(`document.querySelector("`+list+` > .kgroup:nth-of-type(2) [data-part='`+c.names[0]+`'] .num input").value`, &shown)
		if shown != "0.3" {
			t.Errorf("%s reopened as %q", c.list, shown)
		}
	}
	e.noErrors("a strategy's later schedules")
}

// ACT-185: every field of a strategy variant offers Base, and Base takes
// its key out of the file, alone; the last one back leaves the base's run.
func TestStrategyVariantBaseOffered(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage")
	base := assetRun(t, model, "")
	variant := newVariant(e, model, "v")
	writeTo(t, variant, readText(t, variant)+"min_trade: 5000\nshortfall: sell_pro_rata\nfirst_trade: valuation\ntransaction_costs_bps: 7\ncash: {minimum_pct: 0.02}\nbought_assets: {investment_expense: 0.002}\n")
	if len(differing(base, assetRun(t, model, "v"))) == 0 {
		t.Error("the variant moves nothing: the control proves nothing")
	}
	// Every source field and pick of every section offers Base.
	for _, sec := range []string{"kind", "buys", "cash", "short", "file", "trading", "spreads", "costs"} {
		e.coldOpen("/sensitivity/v/strategy/" + sec)
		var missing []string
		e.js(`(async () => {
			const out = [], name = (el) => (el.closest("[data-row],[id^=field-],.row") || el).textContent.trim().slice(0, 60);
			for (const src of document.querySelectorAll(".kpage .num .src")) {
				src.click();
				let m = null;
				for (let i = 0; i < 50 && !m; i++) { await new Promise((r) => setTimeout(r, 10)); m = document.querySelector(".kmenu"); }
				if (!m || !m.querySelector("button[data-value=base]")) out.push(name(src));
				document.body.dispatchEvent(new MouseEvent("mousedown", { bubbles: true }));
			}
			for (const g of document.querySelectorAll(".kpage .field [role=radiogroup], .kpage .row [role=radiogroup]")) if (!/^Base/.test(g.textContent)) out.push(name(g));
			for (const s of document.querySelectorAll(".kpage select[data-sens-choice]")) if (!/^Base/.test(s.options[0].textContent)) out.push(name(s));
			return out;
		})()`, &missing)
		if len(missing) > 0 {
			t.Errorf("%s: no Base on %v", sec, missing)
		}
	}
	// Back to Base, a field at a time.
	for _, f := range []struct{ section, key, how string }{{"trading", "min_trade", "menu"}, {"trading", "transaction_costs_bps", "menu"}, {"cash", "cash.minimum_pct", "menu"},
		{"costs", "bought_assets.investment_expense", "menu"}, {"short", "shortfall", "pick"}, {"trading", "first_trade", "pick"}} {
		e.coldOpen("/sensitivity/v/strategy/" + f.section)
		sel := "[id='field-" + f.key + "']"
		e.wait(`!!document.querySelector("` + sel + `")`)
		if f.how == "menu" {
			e.sensPick(sel, "base")
			e.wait(`!!document.querySelector("dialog .dfoot .primary")`)
			e.clickSel("dialog .dfoot .primary")
		} else if !e.act(`(() => { const s = document.querySelector("` + sel + ` select"); if (s) { s.selectedIndex = 0; s.dispatchEvent(new Event("change")); return true; }
			const l = [...document.querySelectorAll("` + sel + ` label")].find((x) => /^Base/.test(x.textContent)); if (!l) return false; l.click(); return true; })()`) {
			t.Fatalf("no Base on %s", f.key)
		}
		e.switchSave()
		if v, ok := ownAt(t, variant, f.key); ok {
			t.Errorf("Base left %s: %v", f.key, v)
		}
	}
	if got := yamlOf(t, variant); len(got) != 2 {
		t.Errorf("every field on Base leaves:\n%s", readText(t, variant))
	}
	if d := differing(base, assetRun(t, model, "v")); len(d) > 0 {
		t.Errorf("on Base the run differs from the base in %v", d)
	}
	e.noErrors("Base on a strategy variant")
}
