//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// AC3b: a bond class's Principal, Coupon, Calls and Credit. The index has
// Calls and no Prepayments; every input is the standard source field with
// its five sources; the formula lines and read-backs say what the engine
// does with the file; the crumbs lead to the companion files; a call
// threshold of 0.02 varied by rating writes rules in the class file and the
// example still runs; a Schedule BA debt class draws the same sections with
// BA fixed. The UI02 rule holds on every page.

// bondRows are the rows each bond section has, by section: holdings fields
// (#inforce-<key>) and class file keys (#field-<key>).
var bondRows = map[string][]string{
	"principal": {"inforce-maturity_date", "inforce-sink_start_date", "inforce-sink_amount", "inforce-sink_frequency", "inforce-sink_basis", "inforce-original_par"},
	"coupon":    {"inforce-coupon_type", "inforce-coupon_rate", "inforce-frequency", "inforce-index", "inforce-spread", "inforce-cap", "inforce-floor"},
	"calls":     {"inforce-call_date", "inforce-call_price", "field-calls.threshold"},
	"credit":    {"field-defaults.rate", "inforce-default_rate"},
}

// bondLabels are each section's row labels, in order.
var bondLabels = map[string][]string{
	"principal": {"Maturity date", "Sinking fund start date", "Sink amount", "Sinks a year", "Amount is", "Original par", "Principal schedule"},
	"coupon":    {"Rate type", "Coupon rate", "Coupons a year", "Index tenor", "Spread", "Rate cap", "Rate floor"},
	"calls":     {"Call date", "Call price", "Call schedule", "Call threshold"},
}

// bondFormulas are the words each section's formula line says.
var bondFormulaKeys = map[string]string{"principal": "sink_formula", "coupon": "bond_coupon_formula", "calls": "call_formula", "credit": "credit_formula"}

var bondFormulas = map[string]string{
	"principal": "Sink dates run from the start date every 12 ÷ sinks a year months to the last before maturity; each repays the sink amount, capped at the par left; what is left is repaid at maturity.",
	"coupon":    "A floating bond's coupon resets each period to the scenario rate at its index tenor plus its spread, within its floor and cap.",
	"calls":     "On a coupon date on or after its call date, a bond is called when its clean value, its remaining flows on the scenario curve plus its spread, is more than the call price × par × (1 + threshold). A bond callable at any time is called on its next coupon date.",
}

func (e *env) bondPage(class, section string) {
	e.t.Helper()
	e.open("/asset/" + url.PathEscape(class) + "/" + section)
	e.wait(`location.hash.startsWith("#/asset/` + url.PathEscape(class) + `/` + section + `") && !!document.querySelector('.kpage[data-section="` + section + `"]') && !document.querySelector("[data-readback-for].pending, [data-formula-for].pending:not([hidden])")`)
	e.js(`new Promise((r) => setTimeout(r, 400))`, nil)
}

func TestAssetClassBonds(t *testing.T) {
	e, model := newClassesEnv(t)

	// The index: Calls, no Prepayments.
	e.bondPage("Bonds", "principal")
	idx := e.railNames()
	if got := strings.Join(idx, "|"); got != "Holdings|Current balances|Classification|Principal|Coupon|Calls|Credit|Investment expenses" {
		t.Errorf("the bond index %q", got)
	}

	for _, sec := range []string{"principal", "coupon", "calls", "credit"} {
		e.bondPage("Bonds", sec)
		e.fullShot("ac3b_bonds_" + sec)
		// Every row offers the five sources.
		for _, id := range bondRows[sec] {
			sel := `[id="` + id + `"]`
			if got := e.sourcesAt(sel); !slices.Equal(got, allSources) {
				t.Errorf("%s: %s offers %v", sec, id, got)
			}
		}
		var page struct {
			Labels  []string `json:"labels"`
			Formula string   `json:"formula"`
			Read    string   `json:"read"`
			Groups  []string `json:"groups"`
		}
		e.js(`(() => ({ labels: [...document.querySelectorAll("#main .row .lbl > .fname, #main .row .lbl > span:first-child")].map((x) => x.textContent),
			formula: ((document.querySelector('[data-formula-for="class:`+bondFormulaKeys[sec]+`"]')) || {}).textContent || "",
			read: [...document.querySelectorAll("#main [data-readback-for]")].map((x) => x.textContent).join(" "),
			groups: [...document.querySelectorAll("#main .kgroup .gh, #main .gh")].map((x) => x.textContent) }))()`, &page)
		for _, l := range bondLabels[sec] {
			if !slices.Contains(page.Labels, l) {
				t.Errorf("%s: no row %q in %v", sec, l, page.Labels)
			}
		}
		if want := bondFormulas[sec]; want != "" && page.Formula != want {
			t.Errorf("%s: formula %q, want %q", sec, page.Formula, want)
		}
		if strings.Contains(page.Formula, "**") {
			t.Errorf("%s: formula markup shows", sec)
		}
		e.ruleCheck("bonds " + sec)
		if page.Read == "" {
			t.Errorf("%s: no read-back", sec)
		}
	}

	// The read-backs count the example's four bonds.
	for sec, want := range map[string]string{
		"principal": "1 bond sinks, 1 has a schedule from the file; sinks repay $0 of par in year 1.",
		"coupon":    "",
		"calls":     "1 bond is callable, 0 take their prices from the call schedule; the earliest call date is 2030-01-31.",
	} {
		e.bondPage("Bonds", sec)
		var got string
		e.js(`document.querySelector('[data-readback-for="class:`+map[string]string{"principal": "bond_principal", "coupon": "coupon", "calls": "calls"}[sec]+`"]').textContent`, &got)
		if want == "" && !strings.Contains(got, "4 bonds are fixed") && !strings.Contains(got, "are fixed") || want != "" && got != want {
			t.Errorf("%s read-back %q, want %q", sec, got, want)
		}
	}

	// Each crumb leads to its companion file's page under Holdings.
	e.bondPage("Bonds", "principal")
	var crumb string
	e.js(`document.querySelector('[data-crumb="holdings/principal_schedule"]').getAttribute("href")`, &crumb)
	if crumb != "#/asset/Bonds/holdings/principal_schedule" {
		t.Errorf("the principal schedule crumb leads to %q", crumb)
	}
	e.bondPage("Bonds", "calls")
	e.js(`document.querySelector('[data-crumb="holdings/call_schedule"]').getAttribute("href")`, &crumb)
	if crumb != "#/asset/Bonds/holdings/call_schedule" {
		t.Errorf("the call schedule crumb leads to %q", crumb)
	}

	// The call threshold, 0.02 by rating: rules in the class file; the
	// example still runs.
	e.bondPage("Bonds", "calls")
	e.varyByKit(`[id="field-calls.threshold"]`, "rating")
	var rows []string
	e.js(`[...document.querySelectorAll('[id="field-calls.threshold"] [data-branch]')].map((r) => r.dataset.branch)`, &rows)
	if !slices.Contains(rows, "BBB") {
		t.Fatalf("calls.threshold varied by rating: rows %v", rows)
	}
	e.typeIn(`[id="field-calls.threshold"] [data-branch="BBB"] input`, "0.02")
	var saved bool
	e.js(saveClick, &saved)
	cls, _ := os.ReadFile(filepath.Join(model, "assets", "bonds_assumptions.yaml"))
	if !saved || !regexp.MustCompile(`(?m)^calls:\n  threshold:\n(.*\n)*?\s*- \{rating: BBB, value: 0.02\}`).Match(cls) {
		t.Errorf("saved %v; the class file's call threshold:\n%s", saved, cls)
	}
	run := filepath.Join(model, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Out = filepath.Join(t.TempDir(), "out")
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the example after the call threshold by rating: %v", err)
	}

	// Holdings' read-back says make-whole spreads are read and not
	// modelled when the format maps them.
	csv := filepath.Join(model, "assets", "bonds.csv")
	data, _ := os.ReadFile(csv)
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	for i := range lines {
		if i == 0 {
			lines[i] += ",make_whole_spread"
		} else {
			lines[i] += ","
		}
	}
	os.WriteFile(csv, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	format := filepath.Join(model, "formats", "assets", "coverage_bonds.yaml")
	f, _ := os.ReadFile(format)
	os.WriteFile(format, []byte(strings.Replace(string(f), "  call_price: {column: call_price}\n", "  call_price: {column: call_price}\n  make_whole_spread: {column: make_whole_spread}\n", 1)), 0o644)
	// The files changed outside the page: Re-read file in the footer reads
	// them again.
	e.open("/asset/Bonds/holdings")
	e.wait(`!!document.getElementById("reread-file")`)
	e.clickSel("#reread-file")
	e.wait(`!!document.querySelector("#holdings-page [data-group='Read-back'] .readback") && /make-whole/.test(document.querySelector("#holdings-page [data-group='Read-back'] .readback").textContent)`)
	var rb string
	e.js(`document.querySelector("#holdings-page [data-group='Read-back'] .readback").textContent`, &rb)
	if !strings.Contains(rb, "make-whole spreads are read and not modelled.") {
		nf, _ := os.ReadFile(format)
		t.Errorf("the Holdings read-back %q; format:\n%s", rb, nf)
	}

	// Amount is: its choices in words; the sink amount's unit follows it.
	e.bondPage("Bonds", "principal")
	var unit string
	e.js(`document.querySelector("#inforce-sink_amount .unit").textContent`, &unit)
	if unit != "$" {
		t.Errorf("the sink amount's unit %q, want $", unit)
	}
	e.openMenu("#inforce-sink_basis")
	e.clickSel(`.kmenu button[data-value="value"]`)
	e.wait(`!!document.querySelector('#inforce-sink_basis .num[data-source="value"] select')`)
	var opts []string
	e.js(`[...document.querySelectorAll('#inforce-sink_basis select option')].filter((o) => o.value).map((o) => o.textContent)`, &opts)
	if strings.Join(opts, "|") != "An amount of par|A share of original par" {
		t.Errorf("Amount is offers %v", opts)
	}
	e.js(`(() => { const s = document.querySelector('#inforce-sink_basis select'); s.value = "original_par_share"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector("#inforce-sink_amount .unit") && document.querySelector("#inforce-sink_amount .unit").textContent === "share"`)
	raw, _ := os.ReadFile(filepath.Join(model, "formats", "assets", "coverage_bonds.yaml"))
	if !regexp.MustCompile(`sink_basis:\s*\{?\s*value:\s*"?original_par_share`).Match(raw) {
		t.Fatalf("the format after Amount is:\n%s", raw)
	}

	// Back to Default: the example's bonds are bullets again.
	e.openMenu("#inforce-sink_basis")
	e.clickSel(`.kmenu button[data-value="default"]`)
	e.wait(`!!document.querySelector('#inforce-sink_basis .num[data-source="default"]')`)

	// A Schedule BA debt class made with New asset class: the same
	// sections and rows, BA fixed; a blank call threshold's Default shows
	// 0.01.
	e.open("/assets/classes")
	var r struct {
		OK     bool     `json:"ok"`
		Errors []string `json:"errors"`
	}
	e.js(`(async () => { const { api } = await import("./api.js");
		return await api.changeAssetClasses({ action: "create", name: "BA debt", type: "schedule_ba", portfolio: "coverage", start: "blank", file: `+jsString(csv)+` }); })()`, &r)
	if !r.OK {
		t.Fatalf("the Schedule BA class: %v", r.Errors)
	}
	e.bondPage("BA debt", "principal")
	if got := strings.Join(e.railNames(), "|"); got != "Holdings|Current balances|Classification|Principal|Coupon|Calls|Credit|Investment expenses" {
		t.Errorf("the Schedule BA index %q", got)
	}
	for _, sec := range []string{"principal", "coupon", "calls", "credit"} {
		e.bondPage("BA debt", sec)
		for _, id := range bondRows[sec] {
			if !e.has(`[id="` + id + `"]`) {
				t.Errorf("BA debt %s: no row %s", sec, id)
			}
		}
		e.ruleCheck("BA debt " + sec)
	}
	e.bondPage("BA debt", "calls")
	var thr string
	e.js(`(() => { const n = document.querySelector('[id="field-calls.threshold"] .num'); const i = n.querySelector("input"); return n.dataset.source + " " + n.textContent + " " + (i ? i.placeholder + " " + i.value : ""); })()`, &thr)
	if !strings.HasPrefix(thr, "default") || !strings.Contains(thr, "0.01") {
		t.Errorf("a blank call threshold reads %q, want Default 0.01", thr)
	}
	e.bondPage("BA debt", "classification")
	e.wait(`!!document.getElementById("inforce-statement_schedule")`)
	var ba string
	e.js(`document.querySelector("#inforce-statement_schedule [data-readonly-value]").textContent`, &ba)
	if ba != "BA · set by the class type" {
		t.Errorf("Schedule BA's statement schedule %q", ba)
	}
	e.noErrors("bond class pages")
}
