//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// up2dRow is a row of a US statutory valuation's page as drawn: its
// field's value (a table by its name), its small print, its value on the
// right (a pointer's), its link.
const up2dRow = `((input) => {
	const r = document.querySelector('[data-row="' + input + '"]');
	if (!r) return null;
	const i = r.querySelector("input");
	const v = r.querySelector(".val");
	const s = r.querySelector(".lbl small");
	return { Field: i ? i.value : "", Val: v ? v.textContent : "", Small: s ? s.textContent : "", Href: r.getAttribute("href") || "" };
})`

type up2dRowRead struct{ Field, Val, Small, Href string }

func (e *env) up2dRow(input string) up2dRowRead {
	e.t.Helper()
	var r up2dRowRead
	e.js(up2dRow+`(`+jsString(input)+`)`, &r)
	return r
}

// closeInputs are the files a close of valuation dir's closes folder
// snapshotted (its inputs.csv), by path, with their sha256.
func closeInputs(t *testing.T, closes, date string) map[string]string {
	t.Helper()
	entries, _ := os.ReadDir(closes)
	for _, en := range entries {
		if !strings.HasPrefix(en.Name(), date) {
			continue
		}
		f, err := os.Open(filepath.Join(closes, en.Name(), "inputs.csv"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range rows[1:] {
			out[r[1]] = r[2]
		}
		return out
	}
	t.Fatalf("no close %s in %s", date, closes)
	return nil
}

// closeFile reports whether the close of date has the file name.
func closeFile(closes, date, name string) bool {
	entries, _ := os.ReadDir(closes)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), date) {
			if _, err := os.Stat(filepath.Join(closes, en.Name(), name)); err == nil {
				return true
			}
		}
	}
	return false
}

func sha(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// UP2d §4.1 and §4.4, on the two-entity fixture (entity a at a 3-year
// horizon, as its tests of several closes run): Assets and Reinvestment
// show the first close's three NAIC tables as the standard table field,
// the pointer to the spreads, Table K's line, the starting asset split
// (a_term holds both reserve methods; entity b's valuation draws none),
// the company strategy linking to Structure › Entities. The first close
// run; New close… for 2027-01-31: the new close shows the same three
// tables; a different Table A picked in the drawer and saved; the new
// close run. Each close holds the fixture's tables of its date (the new
// one its own Table A and the carried Tables F to I), and the first
// close's tables are still the valuation's standing ones.
func TestUP2dTablesOfTheClose(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/us_stat_two_entities/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		f := filepath.Join(td, "reporting", "us_stat_two_entities", "a", "valuation.yaml")
		raw, _ := os.ReadFile(f)
		os.WriteFile(f, bytes.Replace(raw, []byte("horizon_years: 60"), []byte("horizon_years: 3"), 1), 0o644)
	})
	dir := filepath.Join(e.td, "reporting", "us_stat_two_entities")
	const (
		tableA = "close_table:replace.defaults.baseline_table"
		tableF = "close_table:replace.defaults.current_spread_table"
		tableH = "close_table:replace.defaults.long_term_spread_table"
	)
	e.open("/valuation/a_stat/assets")
	e.wait(`!!document.querySelector('[data-row="` + tableA + `"] input')`)
	if r := e.up2dRow(tableA); r.Field != "#table_a" || r.Small != "Published each quarter" {
		t.Errorf("Table A: %+v", r)
	}
	if r := e.up2dRow("see:" + tableF); r.Val != "#tables_f_g · #tables_h_i" || !strings.Contains(r.Small, "Tables F and G and Tables H and I") || !strings.HasSuffix(r.Href, "/valuation/a_stat/reinvestment") {
		t.Errorf("the spreads the default cost reads: %+v", r)
	}
	var text string
	e.js(`document.querySelector("#valuation-page").innerText`, &text)
	for _, want := range []string{"Default costs at 2026-01-31", "The maximum net spread adjustment factors (Table K) are the program's.", "Starting assets", "Split between reserve methods"} {
		if !strings.Contains(text, want) {
			t.Errorf("Assets has no %q:\n%s", want, text)
		}
	}
	valuationRuleCheck(e, "US statutory Assets")
	e.upShot("us_assets")
	e.noErrors("Assets")
	// Typed shares: the two shares drawn.
	e.pick(`[data-row="block:us_stat.asset_split.driver"]`, "Typed shares")
	e.wait(`!!document.querySelector('[data-row="block:us_stat.asset_split.shares.vm20"]')`)
	e.upShot("us_assets_shares")
	e.pick(`[data-row="block:us_stat.asset_split.driver"]`, "By present value of liabilities")
	e.wait(`!!document.querySelector('[data-row="see:market:curves.asset_split"]') && !document.querySelector('[data-row="block:us_stat.asset_split.shares.vm20"]')`)
	if r := e.up2dRow("see:market:curves.asset_split"); r.Val != "None yet" || !strings.HasSuffix(r.Href, "/valuation/a_stat/scenarios") || !strings.Contains(r.Small, "falls back to statutory reserve") {
		t.Errorf("the curve's pointer: %+v", r)
	}
	e.js(`(() => { document.getElementById("valuation-reset")?.click(); return true; })()`, nil)
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)

	e.open("/valuation/a_stat/reinvestment")
	e.wait(`!!document.querySelector('[data-row="` + tableH + `"] input')`)
	if f, h := e.up2dRow(tableF), e.up2dRow(tableH); f.Field != "#tables_f_g" || h.Field != "#tables_h_i" {
		t.Errorf("the spreads: %+v %+v", f, h)
	}
	if r := e.up2dRow("text:company_strategy"); r.Val != "Each block's own" || r.Href != "#/structure/entities" {
		t.Errorf("the company strategy: %+v", r)
	}
	e.js(`document.querySelector("#valuation-page").innerText`, &text)
	for _, want := range []string{"Spreads at 2026-01-31", "Alternative investment strategy", "Run both and hold the larger", "The prescribed alternative buys public non-callable corporate bonds, half A and half AA, at the company strategy's weighted average life"} {
		if !strings.Contains(text, want) {
			t.Errorf("Reinvestment has no %q:\n%s", want, text)
		}
	}
	valuationRuleCheck(e, "US statutory Reinvestment")
	e.upShot("us_reinvestment")
	e.noErrors("Reinvestment")
	// The alternative strategy's choice saved and read back.
	const alt = `[data-row="block:us_stat.vm20.elections.alt_strategy_demonstrated"]`
	e.pick(alt, "Demonstrated: the company's strategy only")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if val, _ := os.ReadFile(filepath.Join(dir, "a", "valuation.yaml")); !bytes.Contains(val, []byte("alt_strategy_demonstrated: true")) {
		t.Errorf("Demonstrated saved, the valuation's file:\n%s", val)
	}
	e.open("/valuation/a_stat/reinvestment")
	e.wait(`[...document.querySelectorAll('` + alt + ` .seg input:checked')].map((i) => i.closest(".seg").querySelector('label[for="' + i.id + '"]')?.textContent).join() === "Demonstrated: the company's strategy only"`)
	e.pick(alt, "Run both and hold the larger")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	// A table's page opens within the valuation's page, on its shape.
	e.clickSel(`[data-row="` + tableF + `"] a.chev`)
	e.wait(`/\/reinvestment\/table:replace\.defaults\.current_spread_table$/.test(location.hash) && !!document.querySelector("[data-table-page-of]")`)
	e.upShot("us_reinvestment_table")
	e.noErrors("a table of the close's page")

	// Entity b: one reserve method in its block, no asset split.
	e.open("/valuation/b_stat/assets")
	e.wait(`!!document.querySelector('[data-row="` + tableA + `"] input')`)
	e.js(`document.querySelector("#valuation-page").innerText`, &text)
	if strings.Contains(text, "Starting assets") || strings.Contains(text, "Split between reserve methods") {
		t.Errorf("entity b's Assets draws the starting asset split:\n%s", text)
	}

	// The first close, made and run.
	var made string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/valuation/close?name=a_stat", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({date: "2026-01-31"})});
		return r.ok ? "" : await r.text(); })()`, &made)
	if made != "" {
		t.Fatalf("the first close: %s", made)
	}
	e.open("/valuation/a_stat/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.waitRun(`!document.getElementById("results-empty")`)

	// New close… for the next date.
	e.open("/valuation/a_stat/methodology")
	e.wait(`!!document.getElementById("new-close")`)
	e.clickSel(`#new-close`)
	e.wait(`!!document.querySelector("dialog [data-close-input]")`)
	e.typeIn(`dialog [data-close-input]`, "2027-01-31")
	e.wait(`document.querySelector("dialog [data-close-problem]").textContent === ""`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && document.querySelector("[data-close-date]").textContent === "2027-01-31"`)
	e.open("/valuation/a_stat/assets")
	e.wait(`!!document.querySelector('[data-row="` + tableA + `"] input')`)
	e.js(`document.querySelector("#valuation-page").innerText`, &text)
	if r := e.up2dRow(tableA); r.Field != "#table_a" || !strings.Contains(text, "Default costs at 2027-01-31") {
		t.Errorf("the new close's Table A: %+v\n%s", r, text)
	}
	e.open("/valuation/a_stat/reinvestment")
	e.wait(`!!document.querySelector('[data-row="` + tableH + `"] input')`)
	if f, h := e.up2dRow(tableF), e.up2dRow(tableH); f.Field != "#tables_f_g" || h.Field != "#tables_h_i" {
		t.Errorf("the new close's spreads: %+v %+v", f, h)
	}

	// A different Table A on the new close: the 2027 table, picked in the
	// drawer among the model's tables of its kind.
	e.open("/valuation/a_stat/assets")
	e.wait(`!!document.querySelector('[data-row="` + tableA + `"] input')`)
	e.openMenu(`[data-row="` + tableA + `"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`document.querySelectorAll(".kdrawer .kdlist button").length > 0`)
	var heading string
	e.js(`document.querySelector(".kdrawer [data-drawer-heading]").textContent`, &heading)
	if heading != "Tables of this kind in the model" {
		t.Errorf("the drawer's heading %q", heading)
	}
	var picked bool
	e.js(`(() => { const b = [...document.querySelectorAll(".kdrawer .kdlist button")].find((b) => b.textContent.startsWith("table_a.csv") && b.textContent.includes("2027-01-31")); if (!b) return false; b.click(); return true; })()`, &picked)
	if !picked {
		var items []string
		e.js(`[...document.querySelectorAll(".kdrawer .kdlist button")].map((b) => b.textContent)`, &items)
		t.Fatalf("no 2027 Table A in the drawer: %q", items)
	}
	e.wait(`!document.querySelector(".kdrawer [data-drawer-use]").disabled`)
	e.clickSel(".kdrawer [data-drawer-use]")
	e.wait(`!document.querySelector(".kdrawer") && !document.getElementById("unsaved").classList.contains("hidden")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.noErrors("Table A saved")
	val, _ := os.ReadFile(filepath.Join(dir, "a", "valuation.yaml"))
	own := filepath.Join(dir, "a", "a_stat", "asset_rules", "2027-01-31.yaml")
	rules, err := os.ReadFile(own)
	if err != nil || !bytes.Contains(val, []byte("asset_rules: a_stat/asset_rules/2027-01-31.yaml")) || !bytes.Contains(rules, []byte("baseline_table: ../../../naic/2027-01-31/table_a.csv")) || !bytes.Contains(rules, []byte("current_spread_table: ../../../naic/2026-01-31/tables_f_g.csv")) {
		t.Fatalf("the valuation's file:\n%s\nthe close's rules (%v):\n%s", val, err, rules)
	}
	if standing, _ := os.ReadFile(filepath.Join(dir, "a", "asset_rules.yaml")); !bytes.Contains(standing, []byte("baseline_table: ../naic/2026-01-31/table_a.csv")) {
		t.Errorf("the standing asset rules changed:\n%s", standing)
	}

	// The new close's scenario files (a new close starts with none, UP2e):
	// the fixture's for its date, picked on Scenarios and rates, saved on
	// their own.
	goes := filepath.Join(dir, "goes", "2027-01-31")
	e.open("/valuation/a_stat/scenarios")
	e.wait(`!!document.querySelector('[data-row="market:shock_sets.vm20_stochastic"]') && /2027-01-31/.test(document.querySelector("[data-subtitle]").textContent)`)
	for in, file := range map[string]string{"market:shock_sets.vm20_exclusion": "goes_exclusion_test_20270131.csv",
		"market:shock_sets.vm20_deterministic": "goes_exclusion_test_20270131.csv", "market:shock_sets.vm20_stochastic": "goes_stochastic_20270131.csv"} {
		e.clickSel(`[data-row="` + in + `"]`)
		e.wait(`!!document.querySelector('[data-menu="dated-file"] button[data-value=pick]')`)
		e.clickSel(`[data-menu="dated-file"] button[data-value=pick]`)
		e.pickPath(filepath.Join(goes, file))
		e.wait(`document.querySelector('[data-row="` + in + `"]').textContent.includes(` + jsString(file) + `)`)
	}
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if val, _ := os.ReadFile(filepath.Join(dir, "a", "valuation.yaml")); !bytes.Contains(val, []byte("asset_rules: a_stat/asset_rules/2027-01-31.yaml")) {
		t.Fatalf("the scenario files' save lost the close's asset rules:\n%s", val)
	}

	// The new close run; each close holds the fixture's tables of its date.
	e.open("/valuation/a_stat/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	closes := filepath.Join(dir, "a", "closes")
	// (The run panel still shows the first close's run: the new close's
	// run is waited on by its own files, its inputs taken again and its
	// requirements written.)
	e.clickSel("#valuation-run")
	e.waitRun(`!document.getElementById("results-empty")`)
	for deadline := time.Now().Add(3 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
		in := closeInputs(t, closes, "2027-01-31")
		if _, taken := in[own]; taken && closeFile(closes, "2027-01-31", "requirements.yaml") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the new close's run did not take its own rules: %v", in)
		}
	}
	n26, n27 := filepath.Join(dir, "naic", "2026-01-31"), filepath.Join(dir, "naic", "2027-01-31")
	for date, want := range map[string][]string{
		"2026-01-31": {filepath.Join(n26, "table_a.csv"), filepath.Join(n26, "tables_f_g.csv"), filepath.Join(n26, "tables_h_i.csv")},
		"2027-01-31": {filepath.Join(n27, "table_a.csv"), filepath.Join(n26, "tables_f_g.csv"), filepath.Join(n26, "tables_h_i.csv")},
	} {
		in := closeInputs(t, closes, date)
		for _, f := range want {
			if in[f] != sha(t, f) {
				t.Errorf("the %s close holds %s as %q, the fixture's is %s", date, f, in[f], sha(t, f))
			}
		}
		other := map[string]string{"2026-01-31": filepath.Join(n27, "table_a.csv"), "2027-01-31": filepath.Join(n26, "table_a.csv")}[date]
		if _, held := in[other]; held {
			t.Errorf("the %s close holds %s too", date, other)
		}
	}
	// Both closes' VM-20 results computed, and each the engine's on the
	// fixture's files for its date: a reference chain of the same two
	// closes made by the engine in a folder of its own. The new close's
	// deterministic reserve moves with its own Table A: the reference's
	// rerun on the 2026 Table A gives another.
	gui := map[string]float64{}
	for _, date := range []string{"2026-01-31", "2027-01-31"} {
		gui[date] = up2dReserve(t, closeDir(t, closes, date))
	}
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	setup.Periods = filepath.Join(t.TempDir(), "closes")
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	ref := map[string]*period.Period{}
	for _, c := range []struct{ date, prior string }{{"2026-01-31", "none"}, {"2027-01-31", "2026-01-31"}} {
		p, err := f.New(period.Model{Projection: proj}, c.date, c.prior)
		if err != nil {
			t.Fatal(err)
		}
		if r, err := p.Run(context.Background()); err != nil || len(r.Failed) > 0 {
			t.Fatalf("the reference %s close: %v %v", c.date, err, r.Failed)
		}
		ref[c.date] = p
		if got := up2dReserve(t, p.Dir); got != gui[c.date] {
			t.Errorf("the %s close's deterministic reserve %v, the engine's on the fixture's files for the date %v", c.date, gui[c.date], got)
		}
	}
	rules, _ = os.ReadFile(own)
	if err := os.WriteFile(own, bytes.Replace(rules, []byte("naic/2027-01-31/table_a.csv"), []byte("naic/2026-01-31/table_a.csv"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	p := ref["2027-01-31"]
	if err := p.Refresh(nil); err != nil {
		t.Fatal(err)
	}
	if r, err := p.Run(context.Background()); err != nil || len(r.Failed) > 0 {
		t.Fatalf("the reference 2027-01-31 close on the 2026 Table A: %v %v", err, r.Failed)
	}
	other := up2dReserve(t, p.Dir)
	t.Logf("deterministic reserve, a_term term: 2026-01-31 %v; 2027-01-31 %v, on the 2026 Table A %v", gui["2026-01-31"], gui["2027-01-31"], other)
	if other == gui["2027-01-31"] {
		t.Errorf("the 2027-01-31 close's deterministic reserve %v does not move with its Table A (on the 2026 table %v)", gui["2027-01-31"], other)
	}
	e.open("/valuation/a_stat/results")
	e.wait(`!document.getElementById("results-empty")`)
	e.noErrors("the new close run")
}

// up2dDR is the VM-20 deterministic reserve of a_term's term group, the
// company strategy's (vm20.dr).
const up2dDR = "us_stat/vm20.dr/unit=a_term/term"

// up2dReserve is a close's deterministic reserve of a_term's term group,
// computed (its scalars summed).
func up2dReserve(t *testing.T, closeDir string) float64 {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(closeDir, period.ResultsFolder), up2dDR)
	if err != nil || o.NotComputed != "" || len(o.Scalars) == 0 {
		t.Fatalf("%s in %s: not computed: %+v %v", up2dDR, closeDir, o, err)
	}
	sum := 0.0
	for _, sc := range o.Scalars {
		sum += sc.Value
	}
	return sum
}

// closeDir is the folder of the close of date in closes.
func closeDir(t *testing.T, closes, date string) string {
	t.Helper()
	entries, _ := os.ReadDir(closes)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), date) {
			return filepath.Join(closes, en.Name())
		}
	}
	t.Fatalf("no close %s in %s", date, closes)
	return ""
}
