//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/chromedp/chromedp"
)

// The VP4 sweep: the walk a tester would make, from nothing to a number,
// on three models (VP4_sweep). Model 3's pages and
// dialogs are the screenshots (VP_SHOTS), each named after its mockup
// where it has one.

// newTwoEntitiesEnv is EB3's two-entity acceptance model
// (testdata/reporting/ebs_two_entities, laid over the EBS fixture's
// products and assets as reporting/aoc's twoEntities does) with no
// valuation in its list: the fixture's own valuation files are not
// copied, the model's valuations line goes. The run file names the
// fixture's financial statements, which a new valuation copies (open
// question 12).
func newTwoEntitiesEnv(t *testing.T, lifetime time.Duration) *env {
	t.Helper()
	return newModelEnvWithTimeout(t, lifetime, "e2e_run.yaml", "projection: reporting/ebs/projection.yaml\nnonforfeiture: none\nfinancials: reporting/ebs/financials.yaml\nout: out\n", func(td string) {
		dir := filepath.Join(td, "reporting", "ebs")
		for _, f := range []string{"reporting/setup.yaml", "reporting/sba_asset_rules.yaml", "expected.yaml"} {
			os.Remove(filepath.Join(dir, f))
		}
		own := filepath.Join(td, "reporting", "ebs_two_entities")
		_ = filepath.WalkDir(own, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(own, path)
			rel = filepath.ToSlash(rel)
			if rel == "README.md" || strings.HasPrefix(rel, "expected/") || strings.HasPrefix(rel, "reporting/") {
				return nil
			}
			raw, _ := os.ReadFile(path)
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
			return os.WriteFile(filepath.Join(dir, rel), raw, 0o644)
		})
		wl, _ := os.ReadFile(filepath.Join(td, "reporting", "ebs_two", "inforce", "wl.csv"))
		os.WriteFile(filepath.Join(dir, "inforce", "wl.csv"), wl, 0o644)
		proj := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(proj)
		text := string(raw)
		for _, r := range [][2]string{
			{"valuations: [{name: ebs, file: reporting/setup.yaml}]\n", ""},
			{"  - name: term\n", "  - name: fda_life\n    product: fda\n    inforce: inforce/fda_life.csv\n    inforce_layout: inforce/fda.yaml\n    assumptions: fda_life.yaml\n" +
				"  - name: fda_std\n    product: fda\n    inforce: inforce/fda_std.csv\n    inforce_layout: inforce/fda.yaml\n    assumptions: fda_life.yaml\n  - name: term\n"},
			{"asset_strategies:", "  - name: fw_8\n    assumptions: assets/assumptions.yaml\n    classes:\n      - {name: fw_8, file: assets/holdings_life.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}\nasset_strategies:"},
		} {
			if strings.Count(text, r[0]) != 1 {
				t.Fatalf("the EBS fixture's projection file has changed: %q", r[0])
			}
			text = strings.Replace(text, r[0], r[1], 1)
		}
		os.WriteFile(proj, []byte(text), 0o644)
	})
}

// sweepCheck is the series' fail list on the page open now: the UI02
// rule, D28's words, no engine key or file path; on a valuation's page
// its basis's line.
func sweepCheck(e *env, where string) {
	e.t.Helper()
	var onValuation bool
	e.js(`location.hash.startsWith("#/valuation/")`, &onValuation)
	if !onValuation {
		e.ruleCheck(where)
		reportingRuleCheckIn(e, where, "")
		return
	}
	valuationRuleCheck(e, where)
	var line bool
	e.js(`[...document.querySelectorAll("#main .note")].some((n) => n.checkVisibility() && n.textContent.trim().startsWith(`+strconv.Quote(yamlx.UnvettedNote)+`))`, &line)
	if !line {
		e.t.Errorf("%s: no unvetted line", where)
	}
}

// TestValuationSweep is the walk on model 3, from nothing to a number.
func TestValuationSweep(t *testing.T) {
	e := newTwoEntitiesEnv(t, valuationSweepBrowserLifetime)
	model := filepath.Join(e.td, "reporting", "ebs")

	// Home, no valuation: the bar, no section.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	var has bool
	e.js(`!!document.getElementById("home-valuations")`, &has)
	if has {
		t.Fatal("model 3 opens with a Valuations section")
	}
	sweepCheck(e, "Home, no valuation")
	e.vpShot("home_no_valuation")

	// New valuation for the first entity, every other box as it opens.
	e.clickSel("#home-new-valuation")
	e.wait(`document.querySelectorAll('dialog[aria-label="New valuation"] input[data-entity]').length === 2`)
	sweepCheck(e, "New valuation")
	e.vpShot("val_new_valuation")
	e.clickSel(`dialog input[data-entity="company_b"]`)
	e.typeIn("#new-valuation-name", "re")
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash === "#/valuation/re/covered" && !!document.querySelector("#valuation-page")`)
	e.noErrors("New valuation")
	sweepFill(e, sweepValuation{name: "re", entity: "Reinsurer A", sba: "deal_7", std: "general_re", sigma: "0.10", horizon: "30", ecr: "5000", shots: true})

	// Run from Home; Results: both blocks' technical provisions, the
	// scenario-based block's nine scenarios, as the close wrote them.
	e.sweepRunHome("re")
	reCloses := filepath.Join(model, "valuations", "re", "closes")
	first := e.sweepResults("re", reCloses, "2026-01-31", "deal_7", "general_re")
	e.vpShot("val_results")
	t.Logf("first close: %v", first)

	// The same close again, its nine scenarios written out as a file and
	// "From a scenario file" chosen: the same numbers. (No page writes the
	// nine out; the test writes the set the close built, from the run
	// store, as a user would keep a copy of a file.)
	given := writeBuiltScenarios(t, model, reCloses, "2026-01-31", filepath.Join(model, "scenario_files"))
	e.open("/valuation/re/scenarios")
	e.wait(`!!document.querySelector('[data-row="close:scenarios"]')`)
	e.clickSel(`label[for="vp-scenarios-file"]`)
	e.wait(`!!document.querySelector('[data-row="close:scenario_file"]')`)
	e.clickSel(`[data-row="close:scenario_file"]`)
	e.pickPath(given)
	e.wait(`/market_shocks\.csv/.test(document.querySelector('[data-row="close:scenario_file"]').textContent)`)
	sweepCheck(e, "Scenarios and rates, from a file")
	e.vpShot("ebs_scenarios_file")
	e.saved()
	e.open("/valuation/re/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	fromFile := e.sweepResults("re", reCloses, "2026-01-31", "deal_7", "general_re")
	var names []string
	e.js(`[...document.querySelectorAll("[data-results-scenarios] tbody tr")].map((r) => r.children[1].textContent)`, &names)
	if len(names) != 9 || !strings.HasPrefix(names[0], "scenario 1 of market_shocks.csv") {
		t.Errorf("the scenarios from the file are named %q", names)
	}
	e.vpShot("val_results_scenario_file")
	sameBalances(t, "the close from a scenario file", first, fromFile)
	// Back to the nine built from the curve, run again: the first numbers.
	e.open("/valuation/re/scenarios")
	e.wait(`!!document.querySelector('[data-row="close:scenario_file"]')`)
	e.clickSel(`label[for="vp-scenarios-built"]`)
	e.wait(`!document.querySelector('[data-row="close:scenario_file"]')`)
	e.saved()
	e.sweepRunHome("re")
	sameBalances(t, "the close built again", first, closeBalances(t, reCloses, "2026-01-31"))

	// A second valuation for the second entity, Assets and Reinvestment
	// copied from the first. The first's files and results stay as they
	// were, and its row up to date.
	reFiles := filesUnder(t, filepath.Join(model, "valuations"), "re")
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="re"]')`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] input[data-entity="company_b"]')`)
	var ticks struct {
		Re, Life bool
		Held     string
	}
	e.js(`(() => { const d = document.querySelector('dialog[aria-label="New valuation"]');
		return {Re: !!d.querySelector('input[data-entity="reinsurer_a"]'), Life: d.querySelector('input[data-entity="company_b"]').checked,
			Held: (d.querySelector('[data-held="reinsurer_a"]') || {}).textContent || ""}; })()`, &ticks)
	if ticks.Re || !ticks.Life || ticks.Held != "In re" {
		t.Errorf("the second valuation's dialog: %+v", ticks)
	}
	sweepCheck(e, "New valuation, the second")
	e.vpShot("val_new_valuation_second")
	e.typeIn("#new-valuation-name", "life")
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash === "#/valuation/life/covered" && !!document.querySelector("#valuation-page")`)
	sweepFill(e, sweepValuation{name: "life", entity: "Company B", sba: "annuity_life", std: "general_life", sigma: "0.08", horizon: "40", ecr: "3000", copyFrom: "re"})
	if rules, err := os.ReadFile(filepath.Join(model, "valuations", "life_sba_asset_rules.yaml")); err != nil || !strings.Contains(string(rules), "spreads") {
		t.Errorf("life's copied rules (%v):\n%s", err, rules)
	}
	homeStatus := func(v string) string {
		var s string
		e.js(`(document.querySelector('[data-valuation="`+v+`"] .hfresh') || {}).textContent || ""`, &s)
		return s
	}
	e.open("/home")
	e.wait(`document.querySelectorAll("#home-valuations [data-valuation]").length === 2`)
	if s := homeStatus("re"); !strings.HasPrefix(s, "Up to date · ran 20") {
		t.Errorf("re after life's edits: %q", s)
	}
	e.sweepRunHome("life")
	lifeCloses := filepath.Join(model, "valuations", "life", "closes")
	lifeFirst := e.sweepResults("life", lifeCloses, "2026-01-31", "annuity_life", "general_life")
	e.vpShot("val_results_second")
	t.Logf("life's first close: %v", lifeFirst)
	e.open("/home")
	e.wait(`document.querySelectorAll("#home-valuations [data-valuation]").length === 2`)
	if s := homeStatus("re"); !strings.HasPrefix(s, "Up to date · ran 20") {
		t.Errorf("re after life's run: %q", s)
	}
	if bar := e.barHasReporting(); bar != "" {
		t.Errorf("model 3's top bar with two valuations has %s", bar)
	}
	sweepCheck(e, "Home, two valuations")
	e.vpShot("val_home")
	sameFiles(t, "re's files after life's edits and run", reFiles, filesUnder(t, filepath.Join(model, "valuations"), "re"))
	// Editing one's inputs leaves the other up to date.
	e.open("/valuation/life/capital")
	e.wait(`!!document.querySelector('[data-row="setting:coc_rate"] input')`)
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.05")
	e.saved()
	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="life"] .hfresh')?.textContent === "Out of date · cost of capital rate changed"`)
	if s := homeStatus("re"); !strings.HasPrefix(s, "Up to date · ran 20") {
		t.Errorf("re after life's edit: %q", s)
	}
	sweepCheck(e, "Home, one valuation out of date")
	e.vpShot("val_home_one_out_of_date")
	e.open("/valuation/re/capital")
	e.wait(`!!document.querySelector('[data-row="setting:coc_rate"] input')`)
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.07")
	e.saved()
	e.open("/home")
	e.wait(`document.querySelector('[data-valuation="re"] .hfresh')?.textContent === "Out of date · cost of capital rate changed"`)
	if s := homeStatus("life"); s != "Out of date · cost of capital rate changed" {
		t.Errorf("life after re's edit: %q", s)
	}
	// Both run again on their own rows, each reporting its own.
	e.sweepRunHome("life")
	if s := homeStatus("re"); !strings.HasPrefix(s, "Out of date") {
		t.Errorf("re after life's run alone: %q", s)
	}
	e.sweepRunHome("re")
	e.sweepResults("re", reCloses, "2026-01-31", "deal_7", "general_re")
	e.sweepResults("life", lifeCloses, "2026-01-31", "annuity_life", "general_life")

	// New close on the first valuation: the carried values said as
	// carried, one curve replaced, run; Home shows the new date with the
	// previous one; the earlier close's results unchanged on disk.
	earlier := filesUnder(t, reCloses, "2026-01-31.tmp")
	earlierCurves := filesUnder(t, filepath.Join(model, "valuations", "re", "curves"), "2026-01-31")
	e.open("/valuation/re/methodology")
	e.wait(`!!document.getElementById("new-close")`)
	e.clickSel("#new-close")
	e.wait(`!!document.querySelector("dialog [data-close-input]")`)
	var newDate string
	e.js(`document.querySelector("dialog [data-close-input]").value`, &newDate)
	if newDate != "2026-03-31" {
		t.Errorf("New close offers %q", newDate)
	}
	sweepCheck(e, "New close")
	e.vpShot("val_new_close")
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && document.querySelector("[data-close-date]")?.textContent === "2026-03-31"`)
	e.open("/valuation/re/scenarios")
	e.wait(`/2026-03-31/.test((document.querySelector("[data-subtitle]") || {}).textContent || "")`)
	var carried []string
	e.js(`["sba_curve", "sa_curve", "rm_curve"].map((k) => document.querySelector('[data-row="setting:' + k + '"] .lbl small')?.textContent || "")`, &carried)
	for _, c := range carried {
		if !strings.Contains(c, "carried from 2026-01-31") {
			t.Errorf("a curve at the new close: %q", c)
		}
	}
	sweepCheck(e, "Scenarios and rates, a new close")
	e.vpShot("ebs_scenarios_new_close")
	e.open("/valuation/re/capital")
	e.wait(`/Modified ECR at 2026-03-31/.test(document.getElementById("valuation-page").textContent) && /Carried from 2026-01-31/.test(document.querySelector('[data-row="setting:ecr"]').textContent) && document.querySelector('input[aria-label="Modified ECR: Reinsurer A"]').value === "5000"`)
	sweepCheck(e, "Capital, a new close")
	e.vpShot("ebs_capital_new_close")
	// The risk-free curve replaced: its table page, every rate typed again.
	e.open("/valuation/re/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:sba_curve"] a[data-table-page]')`)
	e.clickSel(`[data-row="setting:sba_curve"] a[data-table-page]`)
	e.wait(`location.hash === "#/valuation/re/scenarios/table:sba_curve" && document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === 5`)
	for i, r := range []string{"0.026", "0.031", "0.036", "0.041", "0.046"} {
		e.typeIn("[data-table-page-of] input[data-row='"+fmt.Sprint(i)+"'][data-col='0']", r)
	}
	sweepCheck(e, "the risk-free curve's table page, a new close")
	e.vpShot("curve_table_new_close")
	e.saved()
	e.open("/valuation/re/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:sba_curve"] .lbl small')`)
	var replaced string
	e.js(`document.querySelector('[data-row="setting:sba_curve"] .lbl small').textContent`, &replaced)
	if strings.Contains(replaced, "carried") {
		t.Errorf("the replaced curve is still said as carried: %q", replaced)
	}
	e.sweepRunHome("re")
	var dates struct{ Date, Sub string }
	e.js(`(() => { const r = document.querySelector('[data-valuation="re"]'); return {Date: r.querySelector(".vdate")?.textContent || "", Sub: r.querySelector("[data-date-sub]")?.textContent || ""}; })()`, &dates)
	if dates.Date != "2026-03-31" || dates.Sub != "previous 2026-01-31" {
		t.Errorf("Home after the new close: %+v", dates)
	}
	sweepCheck(e, "Home after a new close")
	e.vpShot("val_home_new_close")
	second := e.sweepResults("re", reCloses, "2026-03-31", "deal_7", "general_re")
	e.vpShot("val_results_new_close")
	t.Logf("re's second close: %v", second)
	sameFiles(t, "the earlier close's results after the new close", earlier, filesUnder(t, reCloses, "2026-01-31.tmp"))
	sameFiles(t, "the earlier close's curves after the new close", earlierCurves, filesUnder(t, filepath.Join(model, "valuations", "re", "curves"), "2026-01-31"))
}

// sameBalances fails on any balance of b not the same number as a's.
func sameBalances(t *testing.T, where string, a, b map[string]string) {
	t.Helper()
	if len(a) != len(b) || len(a) == 0 {
		t.Errorf("%s: %d balances, %d before", where, len(b), len(a))
	}
	for k, v := range a {
		if !sameNumber(v, b[k]) {
			t.Errorf("%s: %s %s, %s before", where, k, b[k], v)
		}
	}
}

// writeBuiltScenarios writes the nine scenarios a run close built (its
// scenario set node's two files, kept in the model's run store) into dir
// as market_shocks.yaml and market_shocks.csv; it gives the .yaml's path.
func writeBuiltScenarios(t *testing.T, model, closes, date, dir string) string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(closes, date+"*", "results", "ebs__scenarios-market.shocks.scalars.yaml"))
	if len(found) != 1 {
		t.Fatalf("the close's scenario set: %v", found)
	}
	raw, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	var blobs []string
	for _, m := range regexp.MustCompile(`blob ([0-9a-f]{64})`).FindAllStringSubmatch(string(raw), -1) {
		blobs = append(blobs, m[1])
	}
	if len(blobs) != 2 {
		t.Fatalf("the close's scenario set's files:\n%s", raw)
	}
	st, err := store.Open(filepath.Join(model, "store"))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(dir, 0o755)
	for i, ext := range []string{".yaml", ".csv"} {
		rc, err := st.Open(store.Hash(blobs[i]))
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "market_shocks"+ext), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "market_shocks.yaml")
}

// waitRun is wait for a run's end: a close's run can take longer than a
// wait's 20 s when the suite loads the machine, so it first waits up to
// 3 minutes for the run panel to end (done or red), then waits for expr.
func (e *env) waitRun(expr string) {
	e.t.Helper()
	end := `!!document.querySelector('#runpanel [data-state="done"], #runpanel .rpbad') && (` + expr + `)`
	_ = chromedp.Run(e.ctx, chromedp.Poll(`(() => { try { return !!(`+end+`) || !!document.querySelector("#runpanel .rpbad"); } catch (err) { return false; } })()`, nil, chromedp.WithPollingTimeout(3*time.Minute)))
	e.wait(expr)
}

// afterRun polls expr for up to 3 minutes, as waitRun does, for what follows
// a run's end (Home's row status, Results) and can take longer than a
// wait's 20 s when the suite loads the machine. It checks nothing itself:
// the caller's wait or read that follows does.
func (e *env) afterRun(expr string) {
	e.t.Helper()
	_ = chromedp.Run(e.ctx, chromedp.Poll(`(() => { try { return !!(`+expr+`); } catch (err) { return false; } })()`, nil, chromedp.WithPollingTimeout(3*time.Minute)))
}

// sweepRunHome runs a valuation from its row on Home and waits for the run
// to finish and the row to say it is up to date.
func (e *env) sweepRunHome(v string) {
	e.t.Helper()
	e.open("/home")
	row := `document.querySelector('[data-valuation="` + v + `"]')`
	e.wait(`!!` + row + ` && !` + row + `.querySelector("[data-run-valuation]").disabled`)
	var previous int
	e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
	e.clickSel(`[data-valuation="` + v + `"] [data-run-valuation]`)
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]') && Number(document.getElementById("runpanel-bar").dataset.seq) > ` + strconv.Itoa(previous))
	upToDate := `(` + row + `.querySelector(".hfresh")?.textContent || "").startsWith("Up to date · ran 20")`
	e.afterRun(upToDate + ` || !!document.querySelector("#runpanel .rpbad")`)
	e.wait(upToDate)
	var bad bool
	e.js(`!!document.querySelector("#runpanel .rpbad")`, &bad)
	if bad {
		e.t.Fatalf("%s's run ended red", v)
	}
}

// sweepResults opens a valuation's Results after a run and checks it
// against the close's own balances: the scenario-based block sba and the
// standard block std, each with its technical provisions, sba's nine
// scenarios with the binding one marked. It gives the close's balances.
func (e *env) sweepResults(v, closes, date, sba, std string) map[string]string {
	e.t.Helper()
	e.open("/valuation/" + v + "/results")
	e.afterRun(`!!document.querySelector(".kr-amounts") && (document.querySelector("#valuation-status")?.textContent || "").trim().endsWith(" · up to date")`)
	e.wait(`!!document.querySelector(".kr-amounts")`)
	var p resultsPage
	e.js(readResults, &p)
	bal := closeBalances(e.t, closes, date)
	if !strings.HasPrefix(p.Status, "Valuation date "+date+" · ran 20") || !strings.HasSuffix(p.Status, " · up to date") {
		e.t.Errorf("%s's Results line: %q", v, p.Status)
	}
	found := map[string]bool{}
	for i, l := range p.Lines {
		if len(l) < 2 || (l[1] != sba && l[1] != std) {
			continue
		}
		found[l[1]] = true
		vals := p.Values[i]
		if len(vals) < 4 || !sameNumber(vals[3], bal[l[1]+"/tp"]) || !sameNumber(vals[0], bal[l[1]+"/bel"]) {
			e.t.Errorf("%s's Results for %s: %q, the close's tp %q bel %q", v, l[1], vals, bal[l[1]+"/tp"], bal[l[1]+"/bel"])
		}
	}
	if !found[sba] || !found[std] {
		e.t.Errorf("%s's Results lines: %q", v, p.Lines)
	}
	if len(p.Scen) != 9 || len(p.Binding) != 1 || p.Chosen != sba {
		e.t.Errorf("%s's scenarios for %s: %d rows, binding %q, chosen %q", v, sba, len(p.Scen), p.Binding, p.Chosen)
	}
	if p.Notes != 1 {
		e.t.Errorf("%s's Results: %d notes", v, p.Notes)
	}
	sweepCheck(e, v+"'s Results")
	return bal
}

// saved clicks Save and waits for nothing to be left unsaved.
func (e *env) saved() {
	e.t.Helper()
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
}

// typeCurve makes a curve's table on the open Scenarios and rates page:
// Table… › New table…, its tenors and rates typed in (the table page has
// typed cells and no paste, open question 24).
func (e *env) typeCurve(v, key string, rates [][2]string) {
	e.t.Helper()
	e.openMenu(`[data-row="setting:` + key + `"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-new]")`)
	e.clickSel(".kbrowser [data-browser-new]")
	e.wait(`location.hash === "#/valuation/` + v + `/scenarios/table:` + key + `?new=1" && !!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	e.typeIn("select[data-shape-rows]", "tenor")
	// Keep the sweep’s original curve reading rule.
	e.typeIn("select[data-shape-between]", "interpolate")
	for range rates[1:] {
		e.clickSel("[data-row-add]")
	}
	for i, tr := range rates {
		n := fmt.Sprint(i)
		e.typeIn("[data-table-page-of] input[data-index-cell][data-row='"+n+"']", tr[0])
		e.typeIn("[data-table-page-of] input[data-row='"+n+"'][data-col='0']", tr[1])
	}
}

// sweepValuation is what the walk enters for one valuation: its name, its
// legal entity's label, its scenario-based and standard blocks, sigma,
// horizon, the modified ECR; copyFrom names the valuation Assets and
// Reinvestment are copied from ("" types them); shots takes each page's
// screenshot.
type sweepValuation struct {
	name, entity, sba, std, sigma, horizon, ecr, copyFrom string
	shots                                                 bool
}

// sweepFill fills a new valuation's sections from nothing, as the walk
// does: Covered business, Methodology, one block scenario-based and one
// standard on Liabilities, sigma on the lapse cost subpage, Assets left at
// its defaults (or copied), a spread table and grade-in on Reinvestment
// (or copied), the three curves on Scenarios and rates, the cost of
// capital rate and modified ECR on Capital; Save on each.
func sweepFill(e *env, s sweepValuation) {
	e.t.Helper()
	v := s.name
	shot := func(name string) {
		if s.shots {
			e.vpShot(name)
		}
	}
	at := func(section, title string) {
		e.open("/valuation/" + v + "/" + section)
		e.wait(`document.getElementById("page-title").textContent === ` + jsString(title) + ` && !!document.querySelector("#valuation-page")`)
	}
	// Covered business: the entity ticked, its two blocks beneath it.
	at("covered", "Covered business")
	e.wait(`document.querySelectorAll('[data-table="file:entities"] tr[data-read-only]').length === 2`)
	sweepCheck(e, v+": Covered business")
	shot("covered_business")
	e.save()
	// Methodology: the horizon.
	at("methodology", "Methodology")
	e.wait(`document.querySelector("[data-close-date]")?.textContent === "2026-01-31"`)
	e.typeIn(`[data-row="file:horizon_years"] input`, s.horizon)
	sweepCheck(e, v+": Methodology")
	shot("methodology")
	e.saved()
	// Liabilities: one block on the scenario-based approach, one on the
	// standard.
	at("liabilities", "Liabilities")
	e.wait(`!!document.querySelector('[data-table="setting:bel_method"] tr[data-row="` + s.sba + `"]')`)
	e.pick(`[data-table="setting:bel_method"] tr[data-row="`+s.sba+`"]`, "Scenario-based")
	e.pick(`[data-table="setting:bel_method"] tr[data-row="`+s.std+`"]`, "Standard")
	e.saved()
	e.wait(`document.querySelector('[data-sub="lapse_cost"] .val')?.textContent === "1 block"`)
	sweepCheck(e, v+": Liabilities")
	shot("liabilities")
	// Lapse cost: sigma.
	e.clickSel(`[data-sub="lapse_cost"]`)
	e.wait(`location.hash === "#/valuation/` + v + `/liabilities/lapse_cost" && !!document.querySelector('input[aria-label="Sigma: ` + s.sba + `"]')`)
	e.typeIn(`input[aria-label="Sigma: `+s.sba+`"]`, s.sigma)
	e.saved()
	sweepCheck(e, v+": Lapse cost")
	shot("lapse_cost")
	// Assets at its defaults (or copied), and its subpage; Save.
	at("assets", "Assets")
	if s.copyFrom != "" {
		e.sweepCopy(s.copyFrom, "copy_from_another_valuation")
	}
	sweepCheck(e, v+": Assets")
	shot("ebs_assets")
	e.save()
	e.clickSel(`[data-sub="costs"]`)
	e.wait(`document.getElementById("page-title").textContent === "Default and downgrade costs"`)
	sweepCheck(e, v+": Default and downgrade costs")
	shot("default_and_downgrade_costs")
	// Reinvestment: the current and long-term spread tables and the
	// grade-in period (or copied).
	at("reinvestment", "Reinvestment")
	if s.copyFrom != "" {
		e.sweepCopy(s.copyFrom, "")
		e.wait(`/spreads/.test(document.querySelector('[data-row="rules:replace.spreads.table"] input')?.value || "")`)
	} else {
		spreads := filepath.Join(e.td, "reporting", "ebs", "assets", "spreads.csv")
		for _, key := range []string{"rules:replace.spreads.table", "rules:replace.spreads.long_term_table"} {
			e.openMenu(`[data-row="` + key + `"]`)
			e.clickSel(".kmenu button[data-value=drawer]")
			e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
			e.clickSel(".kbrowser [data-browser-browse]")
			e.pickPath(spreads)
			e.wait(`/spreads/.test(document.querySelector('[data-row="` + key + `"] input')?.value || "")`)
		}
		e.wait(`!!document.querySelector('[data-row="rules:replace.spreads.grade_months"] input')`)
		e.typeIn(`[data-row="rules:replace.spreads.grade_months"] input`, "120")
		e.saved()
	}
	sweepCheck(e, v+": Reinvestment")
	shot("ebs_reinvestment")
	e.wait(`!!document.querySelector('[data-row="rules:replace.spreads.table"] a.chev')`)
	e.clickSel(`[data-row="rules:replace.spreads.table"] a.chev`)
	e.wait(`location.hash.endsWith("/reinvestment/table:replace.spreads.table") && document.getElementById("page-title").textContent === "Current spreads" && !!document.querySelector("[data-shape-between]")`)
	sweepCheck(e, v+": Current spreads")
	shot("ebs_current_spreads")
	at("reinvestment", "Reinvestment")
	e.clickSel(`[data-sub="strategy"]`)
	e.wait(`document.getElementById("page-title").textContent === "Reinvestment strategy"`)
	sweepCheck(e, v+": Reinvestment strategy")
	shot("reinvestment_strategy")
	// Scenarios and rates: the three curves, typed.
	for _, c := range []struct {
		key   string
		rates [][2]string
	}{
		{"sba_curve", [][2]string{{"3m", "0.025"}, {"1y", "0.03"}, {"5y", "0.035"}, {"10y", "0.04"}, {"30y", "0.045"}}},
		{"sa_curve", [][2]string{{"1y", "0.035"}, {"10y", "0.04"}, {"30y", "0.045"}}},
		{"rm_curve", [][2]string{{"3m", "0.025"}, {"1y", "0.03"}, {"5y", "0.035"}, {"10y", "0.04"}, {"30y", "0.045"}}},
	} {
		at("scenarios", "Scenarios and rates")
		e.typeCurve(v, c.key, c.rates)
		if c.key == "sba_curve" {
			sweepCheck(e, v+": the risk-free curve's table page")
			shot("curve_table")
		}
		e.saved()
	}
	at("scenarios", "Scenarios and rates")
	e.wait(`document.querySelector('[data-row="setting:rm_curve"] input')?.value !== ""`)
	sweepCheck(e, v+": Scenarios and rates")
	shot("ebs_scenarios")
	// Capital.
	at("capital", "Capital")
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.06")
	e.typeIn(`input[aria-label="Modified ECR: `+s.entity+`"]`, s.ecr)
	e.saved()
	sweepCheck(e, v+": Capital")
	shot("ebs_capital")
	e.noErrors(v + "'s sections")
}

// sweepCopy is the footer's "Copy from another valuation…" on the open
// section, copying from the valuation from; shot names its screenshot
// ("" none).
func (e *env) sweepCopy(from, shot string) {
	e.t.Helper()
	e.wait(`!!document.getElementById("valuation-copy")`)
	e.clickSel(`#valuation-copy`)
	e.wait(`!!document.querySelector("dialog [data-copy-from]")`)
	e.act(`(() => { const s = document.querySelector("dialog [data-copy-from] select") || document.querySelector("dialog select"); if (!s) return true; const o = [...s.options].find((o) => o.value === ` + jsString(from) + `); if (o) { s.value = o.value; s.dispatchEvent(new Event("change")); } return true; })()`)
	sweepCheck(e, "Copy from another valuation")
	if shot != "" {
		e.vpShot(shot)
	}
	e.act(`(() => { [...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Copy").click(); return true; })()`)
	e.wait(`!document.querySelector("dialog[open]")`)
}

// filesUnder are the bytes of a valuation's files under dir: its file
// <name>.yaml, its rules <name>_sba_asset_rules.yaml and its folder
// <name>/ (closes, curves), by path relative to dir.
func filesUnder(t *testing.T, dir, name string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	for _, f := range []string{name + ".yaml", name + "_sba_asset_rules.yaml"} {
		if raw, err := os.ReadFile(filepath.Join(dir, f)); err == nil {
			out[f] = raw
		}
	}
	filepath.WalkDir(filepath.Join(dir, name), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = raw
		return nil
	})
	return out
}

// sameFiles fails on any file added, removed or changed between a and b.
func sameFiles(t *testing.T, where string, a, b map[string][]byte) {
	t.Helper()
	if len(a) == 0 {
		t.Errorf("%s: no files", where)
	}
	for k, v := range a {
		w, ok := b[k]
		if !ok {
			t.Errorf("%s: %s is gone", where, k)
		} else if !bytes.Equal(v, w) {
			t.Errorf("%s: %s changed", where, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			t.Errorf("%s: %s is new", where, k)
		}
	}
}

// barHasReporting reports what of the old Reporting menu the top bar
// still shows ("" for none).
func (e *env) barHasReporting() string {
	e.t.Helper()
	e.wait(`!!document.querySelector(".menubar [data-menu='liabilities']")`)
	var s string
	e.js(`(() => { const b = document.querySelector(".menubar"); const n = document.querySelectorAll('[data-menu="reporting"], .menubar a[href^="#/reporting"], .menubar a[href^="#/period/"]').length; return /reporting/i.test(b.textContent) || n ? "a Reporting menu" : ""; })()`, &s)
	return s
}

// Model 1, the shipped starter with no valuation: Home has no Valuations
// section and has the "New valuation" bar; the top bar has no Reporting.
func TestValuationSweepStarter(t *testing.T) {
	e, _ := newStarterEnv(t, "preneed")
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation") && !!document.getElementById("home-new-projection")`)
	var has bool
	e.js(`!!document.getElementById("home-valuations")`, &has)
	if has {
		t.Error("the starter shows a Valuations section")
	}
	if bar := e.barHasReporting(); bar != "" {
		t.Errorf("the starter's top bar has Reporting: %q", bar)
	}
	sweepCheck(e, "the starter's Home")
	e.noErrors("the starter's Home")
}

// Model 2, the EBS fixture: its close (made as the command line makes it,
// with its curves file) run from Results; Results equals the fixture's
// expected values (testdata/reporting/ebs/expected.yaml); every section
// keeps the series' rules.
func TestValuationSweepEBS(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting", "ebs")
	e.open("/home")
	if bar := e.barHasReporting(); bar != "" {
		t.Errorf("the EBS fixture's top bar has Reporting: %q", bar)
	}
	ebsFirstClose(t, dir, "ebs", "2026-01-31")
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]') && !!document.querySelector(".kr-amounts")`)
	var p resultsPage
	e.js(readResults, &p)
	raw, err := os.ReadFile(filepath.Join(dir, "expected.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	exp := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if k, v, ok := strings.Cut(line, ": "); ok && !strings.HasPrefix(k, "#") {
			exp[k] = strings.TrimSpace(v)
		}
	}
	deal := -1
	for i, l := range p.Lines {
		if len(l) > 1 && l[1] == "deal_7" {
			deal = i
		}
	}
	if deal < 0 || !sameNumber(p.Values[deal][0], exp["bel_deal_7"]) || !sameNumber(p.Values[deal][1], exp["lapc_deal_7"]) {
		t.Errorf("deal_7 on Results against expected.yaml (bel %s, lapse cost %s): %q", exp["bel_deal_7"], exp["lapc_deal_7"], p.Values)
	}
	if fmt.Sprint(len(p.Scen)) != exp["scenario_count"] || len(p.Binding) != 1 {
		t.Errorf("the scenarios: %d (expected %s), binding %q", len(p.Scen), exp["scenario_count"], p.Binding)
	}
	for _, r := range p.Scen {
		binding := strings.Contains(r[1], "binding")
		if binding != (r[0] == exp["binding"]) {
			t.Errorf("scenario %s: binding %v, expected scenario %s", r[0], binding, exp["binding"])
		}
		if binding && !sameNumber(r[len(r)-1], exp["bel_deal_7"]) {
			t.Errorf("the binding scenario's value %s, expected %s", r[len(r)-1], exp["bel_deal_7"])
		}
	}
	if exp["excluded_assets"] != "25000000" || p.Holdings != "1 holding and 25,000,000.00 of market value left out as not eligible" {
		t.Errorf("what was left out: %q (expected %s)", p.Holdings, exp["excluded_assets"])
	}
	sweepCheck(e, "the EBS fixture's Results")
	for _, s := range valuationSections {
		e.open("/valuation/ebs/" + s.id)
		e.wait(`document.getElementById("page-title").textContent === ` + jsString(s.title) + ` && !!document.querySelector("#valuation-page > .note")`)
		sweepCheck(e, "the EBS fixture's "+s.title)
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="ebs"] [data-headline]')`)
	sweepCheck(e, "the EBS fixture's Home")
	e.noErrors("the EBS fixture")
}

// A new valuation with every input left blank (model 3, both entities,
// the dialog as it opens): every page and subpage saves, Run finishes,
// not red; Results shows the one note naming what was not calculated,
// each reason linking to its page.
func TestValuationSweepBlank(t *testing.T) {
	e := newTwoEntitiesEnv(t, defaultBrowserLifetime)
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`document.querySelectorAll('dialog[aria-label="New valuation"] input[data-entity]').length === 2`)
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash.startsWith("#/valuation/") && location.hash.endsWith("/covered") && !!document.querySelector("#valuation-page")`)
	var v string
	e.js(`location.hash.split("/")[2]`, &v)
	for _, s := range valuationSections {
		e.open("/valuation/" + v + "/" + s.id)
		e.wait(`document.getElementById("page-title").textContent === ` + jsString(s.title) + ` && !!document.querySelector("#valuation-page > .note")`)
		e.save()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		var bad bool
		e.js(`!!document.querySelector(".banner.bad, .toast.bad, #valuation-refused")`, &bad)
		if bad {
			t.Errorf("blank %s did not save", s.title)
		}
		sweepCheck(e, "blank "+s.title)
		var subs []string
		e.js(`[...document.querySelectorAll("#valuation-page [data-sub]")].map((a) => a.dataset.sub).filter((s) => !s.includes(":"))`, &subs)
		for _, sub := range subs {
			e.open("/valuation/" + v + "/" + s.id + "/" + sub)
			e.wait(`location.hash === ` + jsString("#/valuation/"+v+"/"+s.id+"/"+sub) + ` && !!document.querySelector("#valuation-page > .note")`)
			e.save()
			sweepCheck(e, "blank "+s.title+" › "+sub)
		}
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="` + v + `"] [data-run-valuation]')`)
	e.clickSel(`[data-valuation="` + v + `"] [data-run-valuation]`)
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	var end struct {
		Text string
		Red  bool
	}
	e.js(`(() => ({Text: document.querySelector('#runpanel [data-state="done"]').textContent, Red: !!document.querySelector("#runpanel .rpbad")}))()`, &end)
	if end.Red || !strings.Contains(end.Text, "not calculated") {
		t.Errorf("the blank valuation's run: %+v", end)
	}
	sweepCheck(e, "Home after a blank valuation's run")
	e.vpShot("val_home_blank_run")
	e.open("/valuation/" + v + "/results")
	e.wait(`!!document.querySelector("[data-requirement]")`)
	var p resultsPage
	e.js(readResults, &p)
	if p.Notes != 1 || len(p.Missing) == 0 || len(p.Links) == 0 {
		t.Fatalf("the blank valuation's Results: %d notes, %q, links %q", p.Notes, p.Missing, p.Links)
	}
	for _, l := range p.Links {
		if !strings.HasPrefix(l, "#/valuation/"+v+"/") {
			t.Errorf("a reason's link: %q", l)
		}
	}
	t.Logf("not calculated: %q %q", p.Missing, p.Links)
	sweepCheck(e, "the blank valuation's Results")
	e.vpShot("val_results_blank")
	e.clickSel("[data-requirement-link]")
	e.wait(`location.hash === ` + jsString(p.Links[0]) + ` && !!document.querySelector("#valuation-page")`)
	e.noErrors("a blank valuation")
}
