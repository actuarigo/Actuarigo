//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A part of a sensitivity's loan rate runs as its page shows it (ACT-384):
// Spread and the scale on Default run at 0 and 1 over a product that sets
// them, a scenario rate over a product's fixed one loads, on one product
// and on every product; and a file saved before the fix, holding the tenor
// alone, shows the product's spread, which it runs, and is not rewritten.
func TestSensRatePartRunsAsShown(t *testing.T) {
	line := func(name, file string) string {
		return "  - {name: " + name + ", product: whole_life, inforce: modelpoints_wl_loans.csv, inforce_layout: inforce/actuarigo_loans.yaml, assumptions: " + file + "}\n"
	}
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nscenarios: {interest: interest_scenarios_3.yaml, run: 1}\nlines_of_business:\n"+
		line("variable", "act384_variable.yaml")+line("fixed", "act384_fixed.yaml"))
	write := func(name, s string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.td, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	product := func(name, rate string) {
		write(name, "format_version: 2\nextends: liability_assumptions_wl.yaml\nbasis_name: loans\npolicy_loans:\n  charged_rate: "+rate+"\n")
	}
	product("act384_variable.yaml", "{tenor: 5y, scalar: 0.9, spread: 0.02}")
	product("act384_fixed.yaml", "{rate: 0.037}")
	files := map[string]string{ // each sensitivity's line and file
		"spread": "variable: sens/act384_spread.yaml", "scale": "variable: sens/act384_scale.yaml",
		"scenario": "fixed: sens/act384_scenario.yaml", "before": "variable: sens/act384_before.yaml",
	}
	list := ""
	for _, name := range []string{"spread", "scale", "scenario", "before"} {
		l, file, _ := strings.Cut(files[name], ": ")
		write(file, "format_version: 2\nextends: ../act384_"+l+".yaml\nbasis_name: "+name+"\n")
		list += "  - {name: " + name + ", lines: {" + files[name] + "}}\n"
	}
	before := e.readFile("sens/act384_before.yaml") + "policy_loans:\n  charged_rate: {tenor: 5y}\n"
	write("sens/act384_before.yaml", before)
	write("sens/act384_every.yaml", "format_version: 2\npolicy_loans:\n  charged_rate: {tenor: 5y}\n")
	list += "  - {name: every, all_lines: sens/act384_every.yaml}\n"
	// (The same file, never saved again: its scale and spread are each
	// product's own, as its page says.)
	write("sens/act384_every_before.yaml", e.readFile("sens/act384_every.yaml"))
	// The controls state the rate each page shows, over a product with none.
	for name, rate := range map[string]string{"spread": "{tenor: 5y, scalar: 0.9}", "scale": "{tenor: 5y, spread: 0.02}", "scenario": "{tenor: 5y}"} {
		write("sens/act384_control_"+name+".yaml", "format_version: 2\nextends: ../liability_assumptions_wl.yaml\nbasis_name: control\npolicy_loans:\n  charged_rate: "+rate+"\n")
	}
	write("sensitivities.yaml", "format_version: 2\nsensitivities:\n"+list)

	rate := `[data-rate="policy_loans.charged_rate"]`
	part := func(p string) string { return rate + ` [data-rate-part=` + p + `]` }
	page := func(sens, l string) {
		t.Helper()
		e.open("/sensitivities/all") // leave and come back
		e.open("/sensitivity/" + sens + "/product/" + l + "/loans")
		e.wait(`!!document.querySelector("[data-loans]")`)
	}
	shows := func(when, p, wantSource, want string) {
		t.Helper()
		e.wait(`!!document.querySelector('` + part(p) + `')`)
		var got []string
		e.js(`(() => { const n = document.querySelector('`+part(p)+` .num'), i = n.querySelector("input"); return [n.querySelector(".src").textContent.replace(" ▾", "").trim(), n.dataset.source, i ? i.value || i.placeholder : n.textContent]; })()`, &got)
		if src, text := got[0], strings.Join(got, "|"); src != wantSource || !strings.Contains(text, want) {
			t.Errorf("%s: %s shows %q %q, want %q %q", when, p, src, text, wantSource, want)
		}
	}
	save := func(file string) {
		t.Helper()
		if msg := e.saveDocument(filepath.Join(e.td, file)); msg != "" {
			t.Errorf("save %s: %s", file, msg)
		}
	}
	e.open("/sensitivities/all")
	e.reload() // the sensitivities, read fresh

	for sens, p := range map[string]string{"spread": "spread", "scale": "scalar"} {
		page(sens, "variable")
		if got := e.sourcesAt(part(p)); !slices.Equal(got, allSources) {
			t.Errorf("%s offers %v", p, got)
		}
		if e.has(`.kmenu button[data-value=base]`) {
			t.Errorf("%s offers Base", p)
		}
		blank := map[string]string{"spread": "0", "scalar": "1"}[p]
		e.srcPick(part(p), "default")
		shows("picked", p, "Default", blank)
		save("sens/act384_" + sens + ".yaml")
		page(sens, "variable")
		shows("reopened", p, "Default", blank)
	}

	page("scenario", "fixed")
	e.segIn(part("source"), "Loan rate charged: source", "From the scenarios")
	e.wait(`!!document.querySelector('` + part("tenor") + `')`)
	e.js(`(() => { const s = document.querySelector('`+part("tenor")+` select'); s.value = "5y"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	save("sens/act384_scenario.yaml")
	page("scenario", "fixed")
	shows("reopened", "spread", "Default", "0")

	// Every product: a scenario rate, its spread on Default, over one
	// product's spread and another's fixed rate.
	everyPage := func() {
		t.Helper()
		e.open("/sensitivities/all")
		e.open("/sensitivity/every/products/loans")
		e.wait(`!!document.querySelector("[data-loans]")`)
	}
	noted := func(when string, want bool) {
		t.Helper()
		var text string
		e.js(`(() => { const n = document.getElementById("sens-note"); return n.classList.contains("hidden") ? "" : n.textContent; })()`, &text)
		if strings.Contains(text, "a setting on Base is each product's own") != want {
			t.Errorf("%s: the note says %q", when, text)
		}
	}
	everyPage()
	shows("every product", "spread", "Base", "each product's own")
	shows("every product", "scalar", "Base", "each product's own")
	noted("every product, saved before the fix", true)
	e.typeIn(part("spread")+` input`, "0.01")
	save("sens/act384_every.yaml")
	noted("every product, the rate changed", false)
	e.srcPick(part("spread"), "default")
	save("sens/act384_every.yaml")
	everyPage()
	shows("every product reopened", "spread", "Default", "0")
	shows("every product reopened", "scalar", "Default", "1")
	noted("every product reopened", false)

	page("before", "variable")
	shows("saved before the fix", "spread", "Value", "0.02")
	shows("saved before the fix", "scalar", "Value", "0.9")
	if got := e.readFile("sens/act384_before.yaml"); got != before {
		t.Errorf("opening the page rewrote the file:\n%s", got)
	}

	// The run: each file's line as its control's, the earlier file's as the
	// product's own.
	controls := ""
	for _, name := range []string{"spread", "scale", "scenario"} {
		l, _, _ := strings.Cut(files[name], ": ")
		controls += "  - {name: control_" + name + ", lines: {" + l + ": sens/act384_control_" + name + ".yaml}}\n"
	}
	controls += "  - {name: control_scenario_only, lines: {variable: sens/act384_control_scenario.yaml}}\n"
	write("act384_all.yaml", e.readFile("sensitivities.yaml")+controls)
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	o := rf.Options(run)
	o.Nonforfeiture = filepath.Join(e.td, "nonforfeiture", "preneed_us_snfl.yaml")
	o.Out, o.Sensitivities, o.Financials = t.TempDir(), filepath.Join(e.td, "act384_all.yaml"), "none"
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the sensitivities do not run: %v", err)
	}
	flows := func(dir ...string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(append(append([]string{o.Out}, dir...), "aggregate_cashflows.csv")...))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, name := range []string{"spread", "scale", "scenario"} {
		l, file, _ := strings.Cut(files[name], ": ")
		control := flows("sensitivities", "control_"+name, l)
		if control == flows(l) {
			t.Fatalf("the %s control runs as the product does: it proves nothing", name)
		}
		if flows("sensitivities", name, l) != control {
			t.Errorf("%s does not run as its page shows:\n%s", name, e.readFile(file))
		}
	}
	if flows("sensitivities", "before", "variable") != flows("variable") {
		t.Error("the file saved before the fix does not run at the product's spread, which its page shows")
	}
	if flows("sensitivities", "every", "variable") != flows("sensitivities", "control_scenario_only", "variable") ||
		flows("sensitivities", "every", "fixed") != flows("sensitivities", "control_scenario", "fixed") {
		t.Errorf("the every-product file does not run as its page shows:\n%s", e.readFile("sens/act384_every.yaml"))
	}
	// (On the product with a scenario rate: over a fixed one it is refused.)
	write("act384_before_all.yaml", "format_version: 2\nsensitivities:\n  - {name: every_before, all_lines: sens/act384_every_before.yaml}\n")
	o.Out, o.Lines, o.Sensitivities = t.TempDir(), "variable", filepath.Join(e.td, "act384_before_all.yaml")
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("the every-product file saved before the fix does not run: %v", err)
	}
	if flows("sensitivities", "every_before", "variable") != flows("variable") {
		t.Error("the every-product file saved before the fix does not run at each product's own scale and spread, which its page shows")
	}
	e.noErrors("a sensitivity's loan rate")
}
