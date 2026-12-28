//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-168 (K17): a strategy variant's Costs of what it buys (Default rate,
// Investment expense) vary by holding, as the loader reads bought_assets
// (assets/strategyfile.go applyBought): the Varies by… list is the holding
// fields with the values the strategy's purchases have, never a policy's
// (Sex, Plan, …); a field picked opens its rows, each on Base; the saved
// rules reach the run.

// act168PolicyDims are the policy fields the strategy's costs never vary by.
var act168PolicyDims = []string{"sex", "plan", "uw_class", "smoker", "cohort", "issue_age"}

// act168Model copies the coverage example under dir with its strategy's
// bought-asset default rate one value (0.002), as the walk had it; the
// model folder.
func act168Model(t *testing.T, dir string) string {
	t.Helper()
	model := filepath.Join(dir, "testdata", "examples_legacy", "assets_coverage")
	copyExcept(t, filepath.Join("../../..", "testdata", "examples_legacy", "assets_coverage"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	sf := filepath.Join(model, "strategies", "coverage_fixed.yaml")
	raw, _ := os.ReadFile(sf)
	i, j := strings.Index(string(raw), "  defaults:\n"), strings.Index(string(raw), "  # The portfolio gives")
	if i < 0 || j < i {
		t.Fatalf("strategy:\n%s", raw)
	}
	os.WriteFile(sf, []byte(string(raw[:i])+"  defaults:\n    rate: 0.002\n"+string(raw[j:])), 0o644)
	run, _ := os.ReadFile(filepath.Join(model, "run.yaml"))
	run = []byte(strings.Replace(string(run), "out: ../../../output/starter_assets_coverage", "out: "+filepath.Join(dir, "out"), 1))
	os.WriteFile(filepath.Join(model, "e2e_run.yaml"), run, 0o644)
	return model
}

// act168Run runs the model's e2e_run.yaml (with the sensitivities sens)
// into a folder of its own, which it gives.
func act168Run(t *testing.T, model string, sens ...string) string {
	t.Helper()
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	var log bytes.Buffer
	o.Out, o.SensitivitiesRun, o.Log = t.TempDir(), sens, &log
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("run: %v\n%s", err, log.String())
	}
	return o.Out
}

// act168Outputs are the results a bought bond's costs move.
var act168Outputs = []string{"asset_cashflows.csv", "asset_holdings_eoy.csv", "income_statement_annual.csv", "balance_sheet_annual.csv", "aggregate_cashflows.csv"}

// differingOutputs lists the act168Outputs that differ between two result folders.
func differingOutputs(t *testing.T, a, b string) []string {
	t.Helper()
	var out []string
	for _, f := range act168Outputs {
		x, errA := os.ReadFile(filepath.Join(a, f))
		y, errB := os.ReadFile(filepath.Join(b, f))
		if errA != nil || errB != nil {
			t.Fatalf("%s: %v, %v", f, errA, errB)
		}
		if !bytes.Equal(x, y) {
			out = append(out, f)
		}
	}
	return out
}

// varyByItems are the open Varies by… list's entries: value (or label for
// a heading), and whether disabled.
func (e *env) varyByItems() (items map[string]bool, labels []string) {
	e.t.Helper()
	var got []struct {
		V, L string
		D    bool
	}
	e.js(`[...document.querySelectorAll(".kmenu[data-menu=varies-by] button, .kmenu[data-menu=varies-by] .kmhead, .kmenu button[data-value^='dim:'], .kmenu button[data-value=more]")].map((b) => ({ V: b.dataset ? b.dataset.value || "" : "", L: b.textContent, D: !!b.disabled }))`, &got)
	items = map[string]bool{}
	for _, g := range got {
		items[g.V] = g.D
		labels = append(labels, g.L)
	}
	return items, labels
}

func TestStrategyCostsVaryByHoldingFields(t *testing.T) {
	for _, c := range []struct{ key, base, typed string }{
		{"bought_assets.investment_expense", "0.001", "0.003"},
		{"bought_assets.defaults.rate", "0.002", "0.004"},
	} {
		t.Run(c.key, func(t *testing.T) {
			parallel(t)
			dir := t.TempDir()
			model := act168Model(t, dir)
			e := startStarter(t, model)
			run := filepath.Join(model, "e2e_run.yaml")
			raw, _ := os.ReadFile(run)
			os.WriteFile(run, append(raw, []byte("sensitivities: sensitivities.yaml\n")...), 0o644)
			e.open("/sensitivities/all")
			for _, r := range []string{`{name: "v", strategy_variant: true}`, `{name: "other", all_portfolios: true}`} {
				var ok bool
				e.js(`(async () => { const { api } = await import("./api.js"); const r = await api.createSensitivity(`+r+`); return r.ok; })()`, &ok)
				if !ok {
					t.Fatalf("create %s failed", r)
				}
			}
			variant := filepath.Join(model, "sens", "strategy_v.yaml")
			baseFile := filepath.Join(model, "strategies", "coverage_fixed.yaml")
			sensFile := filepath.Join(model, "sensitivities.yaml")
			// An unrelated setting of the variant's own, kept by every save.
			v0, _ := os.ReadFile(variant)
			os.WriteFile(variant, append(v0, []byte("min_trade: 2000\n")...), 0o644)
			v0, _ = os.ReadFile(variant)
			base0, _ := os.ReadFile(baseFile)
			sens0, _ := os.ReadFile(sensFile)
			unrelated := func(when string) {
				t.Helper()
				if b, _ := os.ReadFile(baseFile); !bytes.Equal(b, base0) {
					t.Errorf("%s: the base strategy changed:\n%s", when, b)
				}
				if s, _ := os.ReadFile(sensFile); !bytes.Equal(s, sens0) {
					t.Errorf("%s: the sensitivities file changed:\n%s", when, s)
				}
				if !strings.Contains(sensKeys(t, variant), "min_trade: 2000") {
					t.Errorf("%s: the variant lost its own min_trade:\n%s", when, sensKeys(t, variant))
				}
			}
			sel := "[id='field-" + c.key + "']"
			open := func(e *env) {
				e.open("/sensitivity/v/strategy/costs")
				e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
			}
			open(e)
			if src, text := e.srcShown(sel); src != "Base" || text != c.base {
				t.Fatalf("opens as %s %q, not Base %s", src, text, c.base)
			}

			// Varies by…: the holding fields with the purchases' values;
			// no policy field.
			e.sensPick(sel, "more:Varies by…")
			e.wait(`!!document.querySelector(".kmenu button[data-value='dim:rating']")`)
			items, labels := e.varyByItems()
			e.screenshot("act168_" + c.key + "_varies_by")
			for _, d := range act168PolicyDims {
				if _, ok := items["dim:"+d]; ok {
					t.Errorf("Varies by offers the policy field %s: %q", d, labels)
				}
			}
			if dis, ok := items["dim:rating"]; !ok || dis {
				t.Errorf("Rating not offered: %q", labels)
			}
			// The fields with one value for what the strategy buys are
			// listed grayed, with why (a grayed entry has no value).
			for _, g := range []string{"Kindone value only (bonds)", "Sectorone value only (other)", "Portfolioone value only (reinvestment)", "Statement scheduleone value only (D)"} {
				if !slices.Contains(labels, g) {
					t.Errorf("%q is not listed: %q", g, labels)
				}
			}
			if _, ok := items[""]; !ok {
				t.Errorf("no grayed entry: %q", labels)
			}
			var menu string
			e.js(`document.querySelector(".kmenu").textContent`, &menu)
			if !strings.Contains(strings.Join(labels, "|"), "Rating2 values · A, BBB") || !strings.Contains(menu, "Holdings fields") || strings.Contains(menu, "In-force") || strings.Contains(menu, "band") {
				t.Errorf("Varies by list %q (%q)", labels, menu)
			}

			// A Sex rule sent all the same is refused and the file left
			// as it was: no success for a choice the run cannot use.
			var forged struct {
				Saved  bool
				Errors []string
			}
			e.js(`(async () => { const { api } = await import("./api.js");
				const d = await api.doc("strategy", `+jsString(variant)+`, "", true);
				const values = { ...d.values, `+jsString(c.key)+`: [{ when: { sex: "male" }, value: 0.009 }, { when: {}, value: `+c.base+` }] };
				const r = await api.saveDoc({ kind: "strategy", path: `+jsString(variant)+`, values, extends: `+jsString(baseFile)+`, overrides: [`+jsString(c.key)+`], operators: {} }).catch((x) => ({ saved: false, errors: [String(x.message || x)] }));
				return { Saved: !!r.saved, Errors: r.errors || [] }; })()`, &forged)
			if forged.Saved || !strings.Contains(strings.Join(forged.Errors, " "), "sex is a policy field") {
				t.Errorf("a Sex rule sent to the save: %+v", forged)
			}
			if v, _ := os.ReadFile(variant); !bytes.Equal(v, v0) {
				t.Errorf("the refused Sex rule changed the variant:\n%s", v)
			}

			// Rating: a row per rating the strategy buys, each on Base.
			e.clickSel(".kmenu button[data-value='dim:rating']")
			e.wait(`!!document.querySelector(` + jsString(sel+` [data-branch="BBB"]`) + `)`)
			var rows []string
			e.js(`[...document.querySelectorAll(`+jsString(sel+" [data-branch], "+sel+" [data-branch-rest]")+`)].map((r) => (r.dataset.branch || "rest") + ":" + r.querySelector(".num").dataset.sens)`, &rows)
			if strings.Join(rows, "|") != "A:base|BBB:base|rest:base" {
				t.Errorf("rows %v", rows)
			}
			if v, _ := os.ReadFile(variant); !bytes.Equal(v, v0) {
				t.Errorf("opening the rows wrote the variant:\n%s", v)
			}
			a := sel + ` [data-branch="A"]`
			e.sensPick(a, "value")
			e.wait(`!!document.querySelector(` + jsString(a+" input:not([readonly])") + `)`)
			e.typeIn(a+" input", c.typed)
			e.wait(`document.querySelector(` + jsString(a+" input") + `).value === "` + c.typed + `"`)
			e.screenshot("act168_" + c.key + "_rating_rows")
			var saved bool
			e.js(saveClick, &saved)
			if !saved {
				t.Fatal("not saved")
			}
			want := "bought_assets:|"
			if c.key == "bought_assets.defaults.rate" {
				want += "defaults:|rate:|"
			} else {
				want += "investment_expense:|"
			}
			// (The rows left on Base are the strategy's, not copied: ACT-461.)
			want += "- {rating: A, value: " + c.typed + "}|- {rating: BBB, from_base: true}|- {from_base: true}"
			if got := sensKeys(t, variant); !strings.Contains(got, want) {
				t.Errorf("the variant:\n%s\nwant %s", got, want)
			}
			unrelated("rating saved")

			// Reopened cold: the rules and their values.
			e2 := startStarter(t, model)
			open(e2)
			if src, text := e2.srcShown(sel); src != "Varies by" || text != "Rating · 3 rules" {
				t.Errorf("reopened as %s %q", src, text)
			}
			if !e2.has(a) {
				e2.clickSel(sel + " [data-varied-toggle]")
			}
			e2.wait(`!!document.querySelector(` + jsString(a) + `)`)
			var shown []string
			e2.js(`[...document.querySelectorAll(`+jsString(sel+" [data-branch], "+sel+" [data-branch-rest]")+`)].map((r) => (r.dataset.branch || "rest") + "=" + ((r.querySelector("input") || {}).value || r.querySelector(".txt")?.textContent || "").split(" ")[0])`, &shown)
			if strings.Join(shown, "|") != "A="+c.typed+"|BBB="+c.base+"|rest="+c.base {
				t.Errorf("reopened rows %v", shown)
			}
			e2.screenshot("act168_" + c.key + "_reopened")

			// The run: the sensitivity's results are those of a model
			// whose own strategy gives the same rules and min_trade (set by
			// hand), and differ from those of one giving min_trade alone.
			out := act168Run(t, model, "v")
			control := func(edit func(string) string) string {
				t.Helper()
				ctl := act168Model(t, t.TempDir())
				cf := filepath.Join(ctl, "strategies", "coverage_fixed.yaml")
				ct, _ := os.ReadFile(cf)
				if !strings.Contains(string(ct), "min_trade: 1000\n") {
					t.Fatalf("control strategy:\n%s", ct)
				}
				os.WriteFile(cf, []byte(edit(strings.Replace(string(ct), "min_trade: 1000\n", "min_trade: 2000\n", 1))), 0o644)
				return act168Run(t, ctl)
			}
			minTradeOnly := control(func(x string) string { return x })
			rules := "\n      - {rating: A, value: " + c.typed + "}\n      - {rating: BBB, value: " + c.base + "}\n      - {value: " + c.base + "}\n"
			old := "  investment_expense: 0.0010\n"
			repl := "  investment_expense:" + strings.Replace(rules, "      ", "    ", -1)
			if c.key == "bought_assets.defaults.rate" {
				old, repl = "    rate: 0.002\n", "    rate:"+rules
			}
			withRules := control(func(x string) string {
				if !strings.Contains(x, old) {
					t.Fatalf("control strategy:\n%s", x)
				}
				return strings.Replace(x, old, repl, 1)
			})
			if d := differingOutputs(t, filepath.Join(out, "sensitivities", "v"), withRules); len(d) > 0 {
				t.Errorf("the sensitivity's results differ from the hand-set control: %v", d)
			}
			if d := differingOutputs(t, filepath.Join(out, "sensitivities", "v"), minTradeOnly); len(d) == 0 {
				t.Error("the sensitivity's results are those without the rules: the rules did not reach the run")
			}

			// Reset to Base: the key leaves the variant, which follows the
			// base again; its own setting stays.
			e2.srcPick(sel, "base")
			e2.dialogNext("Back to the base?")
			e2.js(saveClick, &saved)
			if got := sensKeys(t, variant); strings.Contains(got, "bought_assets") || !saved {
				t.Errorf("Reset to Base left (saved %v):\n%s", saved, got)
			}
			unrelated("reset to Base")
			e3 := startStarter(t, model)
			open(e3)
			if src, text := e3.srcShown(sel); src != "Base" || text != c.base {
				t.Errorf("after Reset to Base reopened as %s %q", src, text)
			}
			if d := differingOutputs(t, filepath.Join(act168Run(t, model, "v"), "sensitivities", "v"), minTradeOnly); len(d) > 0 {
				t.Errorf("after Reset to Base the sensitivity's results differ from the control with min_trade alone: %v", d)
			}
			e.noErrors("ACT-168 " + c.key)
			e2.noErrors("ACT-168 reopened " + c.key)
		})
	}
}

// The shipped Default rate by rating: Varies by… opens its Rating rows and
// + Another field offers no policy field. A variant written by hand with a
// Sex rule reads as it is, and Save and check says why it does not load,
// leaving the file as it was.
func TestStrategyCostsRatingRulesAndHandWrittenSex(t *testing.T) {
	e, model := sn3aEnv(t, "assets_coverage", `{name: "v", strategy_variant: true}`)
	variant := filepath.Join(model, "sens", "strategy_v.yaml")
	sel := "[id='field-bought_assets.defaults.rate']"
	e.open("/sensitivity/v/strategy/costs")
	e.wait(`!!document.querySelector(` + jsString(sel+" .src") + `)`)
	e.sensPick(sel, "more:Varies by…")
	e.wait(`!!document.querySelector(` + jsString(sel+` [data-branch="BB"]`) + `)`)
	e.clickSel(sel + " [data-varied-another]")
	e.wait(`!!document.querySelector(".kmenu button[data-value=more]")`)
	items, labels := e.varyByItems()
	for _, d := range act168PolicyDims {
		if _, ok := items["dim:"+d]; ok {
			t.Errorf("+ Another field offers the policy field %s: %q", d, labels)
		}
	}
	if _, ok := items["dim:rating"]; ok {
		t.Errorf("+ Another field offers Rating again: %q", labels)
	}
	e.screenshot("act168_another_field")
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)

	hand := "format_version: 3\nextends: ../strategies/coverage_fixed.yaml\nmin_trade: 2000\nbought_assets:\n  investment_expense:\n    - {sex: male, value: 0.002}\n    - {value: 0.001}\n"
	os.WriteFile(variant, []byte(hand), 0o644)
	e2 := startStarter(t, model)
	ie := "[id='field-bought_assets.investment_expense']"
	e2.open("/sensitivity/v/strategy/costs")
	e2.wait(`!!document.querySelector(` + jsString(ie+" .src") + `)`)
	if src, text := e2.srcShown(ie); src != "Varies by" || text != "Sex · 2 rules" {
		t.Errorf("the hand-written rule reads as %s %q", src, text)
	}
	var saved bool
	e2.js(saveClick, &saved)
	var banner string
	e2.wait(`!!document.querySelector(".banner.bad")`)
	e2.js(`document.querySelector(".banner.bad").textContent`, &banner)
	if !strings.Contains(banner, "sex is a policy field; holding rules match kind, rating, sector") {
		t.Errorf("Save and check says %q", banner)
	}
	if got, _ := os.ReadFile(variant); string(got) != hand {
		t.Errorf("the hand-written variant changed:\n%s", got)
	}
	e2.screenshot("act168_hand_written_sex")
}
