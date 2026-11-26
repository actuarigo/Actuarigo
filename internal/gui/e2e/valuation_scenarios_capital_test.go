//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// valuationMarket is the EBS fixture copy's current curves file for the
// close of date, as the valuation's file names it ("" for none).
func valuationMarket(t *testing.T, td, date string) (string, string) {
	t.Helper()
	setup, err := reporting.LoadSetup(filepath.Join(td, "reporting", "ebs", "reporting", "setup.yaml"), "ebs")
	if err != nil {
		t.Fatal(err)
	}
	return setup.Market(date)
}

// Scenarios and rates and Capital (VP2d) on the EBS fixture's valuation:
// both pages beside their mockups; the nine scenarios switched to a
// scenario file (the model's scenario import) and back, each saved where
// the close reads it; a curve typed into its table page and saved, the
// close's curves file naming it; a new close shows the first's values as
// carried; the UI02 rule and D28's words on each page.
func TestValuationScenariosCapital(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting", "ebs")
	e.open("/valuation/ebs/scenarios")
	e.wait(`document.getElementById("page-title").textContent === "Scenarios and rates" && !!document.querySelector('[data-row="close:scenarios"]')`)
	var page struct {
		Subtitle string
		Groups   []string
		Rows     []string
		Notes    int
	}
	read := func() {
		e.js(`(() => ({Subtitle: (document.querySelector("[data-subtitle]") || {}).textContent || "",
			Groups: [...document.querySelectorAll("#valuation-page .kgroup .gh")].map((g) => g.textContent),
			Rows: [...document.querySelectorAll("#valuation-page [data-row]")].map((r) => r.dataset.row),
			Notes: document.querySelectorAll("#valuation-page .formula").length}))()`, &page)
	}
	read()
	if page.Subtitle != "The scenarios and curves for the current close, 2026-01-31. A new close gets its own." {
		t.Errorf("the subtitle %q", page.Subtitle)
	}
	if strings.Join(page.Groups, "|") != "Scenario-based approach scenarios|Curves at 2026-01-31" {
		t.Errorf("the groups %v", page.Groups)
	}
	if strings.Join(page.Rows, "|") != "close:scenarios|setting:sba_curve|setting:sa_curve|setting:rm_curve" || page.Notes != 2 {
		t.Errorf("the rows %v, lines %d", page.Rows, page.Notes)
	}
	valuationRuleCheck(e, "Scenarios and rates")
	e.vpShot("ebs_scenarios_no_curves_file")
	e.noErrors("Scenarios and rates")

	// From a scenario file: the model's scenario import picks it; what it
	// holds is the server's small print.
	e.clickSel(`label[for="vp-scenarios-file"]`)
	e.wait(`!!document.querySelector('[data-row="close:scenario_file"]')`)
	e.clickSel(`[data-row="close:scenario_file"]`)
	file := filepath.Join(dir, "assets", "interest_scenarios.yaml")
	e.pickPath(file)
	e.wait(`/interest_scenarios\.csv/.test(document.querySelector('[data-row="close:scenario_file"]').textContent) && /scenario/.test(document.querySelector('[data-row="close:scenario_file"] small').textContent)`)
	valuationRuleCheck(e, "Scenarios and rates, from a file")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.vpShot("ebs_scenarios_file_no_curves_file")
	market, from := valuationMarket(t, e.td, "2026-01-31")
	if from != "2026-01-31" {
		t.Fatalf("the close's curves file %q from %q", market, from)
	}
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if set, ok := snap.ShockSet("bma_sba"); !ok || set.File != file {
		t.Fatalf("the close's scenario file: %+v %v", set, ok)
	}
	// And back to built.
	e.clickSel(`label[for="vp-scenarios-built"]`)
	e.wait(`!document.querySelector('[data-row="close:scenario_file"]')`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if snap, err = scenarios.LoadSnapshot(market); err != nil {
		t.Fatal(err)
	}
	if _, ok := snap.ShockSet("bma_sba"); ok {
		t.Fatal("built again, the close still names a scenario file")
	}

	// A curve: Table… › New table…, typed in, saved.
	e.openMenu(`[data-row="setting:sba_curve"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kdrawer [data-drawer-new]")`)
	e.clickSel(".kdrawer [data-drawer-new]")
	e.wait(`location.hash === "#/valuation/ebs/scenarios/table:sba_curve?new=1" && !!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	e.typeIn("select[data-shape-rows]", "tenor")
	e.clickSel("[data-row-add]")
	e.clickSel("[data-row-add]")
	for i, tr := range [][2]string{{"1y", "0.03"}, {"5y", "0.035"}, {"10y", "0.04"}} {
		n := string(rune('0' + i))
		e.typeIn("[data-table-page-of] input[data-index-cell][data-row='"+n+"']", tr[0])
		e.typeIn("[data-table-page-of] input[data-row='"+n+"'][data-col='0']", tr[1])
	}
	var rb string
	e.js(`document.querySelector("[data-table-readback]").textContent`, &rb)
	if !strings.Contains(rb, "Rows: tenor 1y–10y") || strings.Contains(rb, "left out") {
		t.Errorf("the read-back %q", rb)
	}
	valuationRuleCheck(e, "the risk-free curve's table page")
	e.vpShot("ebs_curve_table")
	e.save()
	e.wait(`location.hash === "#/valuation/ebs/scenarios/table:sba_curve" && document.getElementById("unsaved").classList.contains("hidden")`)
	csv := filepath.Join(dir, "reporting", "ebs", "curves", "2026-01-31", "risk_free.csv")
	if raw, err := os.ReadFile(csv); err != nil || tableBody(t, raw) != "tenor,rate\n1y,0.03\n5y,0.035\n10y,0.04\n" {
		t.Fatalf("the table written (%v):\n%s", err, raw)
	}
	if snap, err = scenarios.LoadSnapshot(market); err != nil {
		t.Fatal(err)
	}
	// (The risk margin curve shared its name, rf: the risk-free curve takes
	// its own, as no earlier close reads a curves file.)
	if c, err := snap.Curve("risk_free"); err != nil || len(c.Tenors) != 3 {
		t.Fatalf("the close's risk-free curve: %+v %v", c, err)
	} else {
		spots, err := scenarios.AnnualSpots(c.Tenors, c.Values, c.Rates)
		if err != nil || math.Abs(spots[36]-scenarios.Compounded(c.Rates.Compounding, 0.0325)) > 1e-12 {
			t.Fatalf("the saved curve should interpolate at 3 years, got %v", err)
		}
	}
	e.open("/valuation/ebs/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:sba_curve"] input')`)
	var curve struct{ Value, Small string }
	e.js(`(() => { const r = document.querySelector('[data-row="setting:sba_curve"]'); return {Value: r.querySelector("input").value, Small: r.querySelector(".lbl small").textContent}; })()`, &curve)
	if curve.Value != "#risk_free" || curve.Small != "Spot rates · 3 tenors · the base scenario follows its forward rates" {
		t.Errorf("the risk-free curve's row: %+v", curve)
	}

	// Capital: the cost of capital rate's blank in words, the risk margin
	// curve read only, leading to Scenarios and rates, the modified ECR.
	e.open("/valuation/ebs/capital")
	e.wait(`document.getElementById("page-title").textContent === "Capital" && !!document.querySelector('[data-row="see:rm_curve"]')`)
	var capital struct {
		Subtitle, CocSmall, See, SeeHref string
		Lines                            int
	}
	e.js(`(() => ({Subtitle: document.querySelector("[data-subtitle]").textContent,
		CocSmall: document.querySelector('[data-row="setting:coc_rate"] .lbl small').textContent,
		See: document.querySelector('[data-row="see:rm_curve"]').textContent, SeeHref: document.querySelector('[data-row="see:rm_curve"]').getAttribute("href"),
		Lines: document.querySelectorAll('[data-row="setting:ecr"] tbody tr').length}))()`, &capital)
	if capital.Subtitle != "What the risk margin is calculated from. The program does not calculate the BSCR." || capital.CocSmall != "Blank: 0, so the risk margin is zero" ||
		!strings.Contains(capital.See, "Set in Scenarios and rates") || capital.SeeHref != "#/valuation/ebs/scenarios" || capital.Lines != 1 {
		t.Errorf("Capital: %+v", capital)
	}
	valuationRuleCheck(e, "Capital")
	e.vpShot("ebs_capital_after_a_table")
	e.noErrors("Capital")

	// A new close starts with the last close's values, said as carried.
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	model := period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml")}
	if _, err := f.New(model, "2026-01-31", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.New(model, "2026-02-28", "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	// (The page read again: another page first.)
	e.open("/")
	e.open("/valuation/ebs/scenarios")
	e.wait(`/2026-02-28/.test((document.querySelector("[data-subtitle]") || {}).textContent || "") && /carried from 2026-01-31/.test(document.querySelector('[data-row="setting:sba_curve"] .lbl small').textContent)`)
	valuationRuleCheck(e, "Scenarios and rates, a new close")
	e.vpShot("ebs_scenarios_new_close")
	e.open("/valuation/ebs/capital")
	e.wait(`/Modified ECR at 2026-02-28/.test(document.getElementById("valuation-page").textContent) && /Carried from 2026-01-31/.test(document.querySelector('[data-row="setting:ecr"]').textContent)`)
	e.vpShot("ebs_capital_new_close")
	e.noErrors("a new close")
}

// Scenarios and rates and Capital on a valuation whose close names its
// curves file (the fixture's, its curves given by their rates): each curve
// shown as its value, by its name and tenors, Capital's pointer naming the
// risk margin curve; such a curve's table page reads it, to be saved as a
// table; a table that is no curve (a percent typed for a decimal) refused
// in plain words naming the row, the rest of the save written; the UI02
// rule and D28's words on each page. The mockups' screenshots.
func TestValuationScenariosCapitalFilled(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ebs/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		setup := filepath.Join(td, "reporting", "ebs", "reporting", "setup.yaml")
		raw, _ := os.ReadFile(setup)
		os.WriteFile(setup, []byte(strings.Replace(string(raw), "    ecr: {entities: {reinsurer_a: 5000}}\n", "    ecr: {entities: {reinsurer_a: 5000}}\n    market: market.yaml\n", 1)), 0o644)
		os.WriteFile(filepath.Join(td, "reporting", "ebs", "reporting", "percent.csv"), []byte("tenor,rate\n1y,3\n10y,4\n"), 0o644)
		os.WriteFile(filepath.Join(td, "reporting", "ebs", "reporting", "gone.csv"), []byte("tenor,rate\n1y,0.03\n"), 0o644)
	})
	dir := filepath.Join(e.td, "reporting", "ebs", "reporting")
	e.open("/valuation/ebs/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:sba_curve"] input')`)
	var rows struct{ Values, Smalls []string }
	e.js(`(() => { const rs = ["sba_curve", "sa_curve", "rm_curve"].map((k) => document.querySelector('[data-row="setting:' + k + '"]'));
		return {Values: rs.map((r) => r.querySelector("input").value), Smalls: rs.map((r) => r.querySelector(".lbl small").textContent)}; })()`, &rows)
	if strings.Join(rows.Values, "|") != "#rf|#sa|#rf" || !strings.HasPrefix(rows.Smalls[0], "Spot rates · 5 tenors") || !strings.HasPrefix(rows.Smalls[1], "Spot rates · 240 tenors") {
		t.Fatalf("the curves: %+v", rows)
	}
	valuationRuleCheck(e, "Scenarios and rates, a close's curves file")
	e.vpShot("ebs_scenarios")
	// From a file, not saved: the mockup.
	e.clickSel(`label[for="vp-scenarios-file"]`)
	e.wait(`!!document.querySelector('[data-row="close:scenario_file"]')`)
	e.clickSel(`[data-row="close:scenario_file"]`)
	e.pickPath(filepath.Join(e.td, "reporting", "ebs", "assets", "interest_scenarios.yaml"))
	e.wait(`/interest_scenarios\.csv/.test(document.querySelector('[data-row="close:scenario_file"]').textContent)`)
	e.vpShot("ebs_scenarios_file")
	e.clickSel(`#valuation-reset`)
	e.wait(`!document.querySelector('[data-row="close:scenario_file"]')`)
	// The risk-free curve's table page: read from the curves file.
	e.clickSel(`[data-row="setting:sba_curve"] a[data-table-page]`)
	e.wait(`location.hash === "#/valuation/ebs/scenarios/table:sba_curve" && document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === 5`)
	var page struct{ Used, Store string }
	e.js(`(() => ({Used: document.querySelector("[data-used-by]").textContent, Store: document.querySelector("[data-table-store]").dataset.tableStore}))()`, &page)
	if !strings.Contains(page.Used, "Given as rates in the close's curves file") || page.Store != "new" {
		t.Errorf("the carried curve's table page: %+v", page)
	}
	valuationRuleCheck(e, "the risk-free curve's table page, given as rates")
	e.vpShot("ebs_curve_table_rates")
	e.open("/valuation/ebs/capital")
	e.wait(`/#rf/.test(document.querySelector('[data-row="see:rm_curve"]').textContent)`)
	valuationRuleCheck(e, "Capital, a close's curves file")
	e.vpShot("ebs_capital")
	// A percent typed for a decimal: that row refused, the rest saved.
	e.open("/")
	e.open("/valuation/ebs/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:sba_curve"] input')`)
	e.openMenu(`[data-row="setting:sba_curve"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kdrawer [data-drawer-browse]")`)
	e.clickSel(".kdrawer [data-drawer-browse]")
	e.pickPath(filepath.Join(dir, "percent.csv"))
	e.wait(`document.querySelector('[data-row="setting:sba_curve"] input').value === "#percent"`)
	e.clickSel(`label[for="vp-scenarios-file"]`)
	e.clickSel(`label[for="vp-scenarios-built"]`)
	e.save()
	// Said in the page's one quiet note, never in red (only a file that
	// cannot be found or read is).
	e.wait(`!!document.querySelector("#valuation-page > .note #valuation-refused")`)
	var banner string
	var red, notes int
	e.js(`document.getElementById("valuation-refused").textContent`, &banner)
	e.js(`document.querySelectorAll(".banner.bad, [data-file-error]").length`, &red)
	e.js(`document.querySelectorAll("#valuation-page > .note").length`, &notes)
	if !strings.HasPrefix(banner, "Not saved: Risk-free curve: a rate of 3 in this table looks like a percent; rates are decimals, 0.03 for 3% (percent.csv).") || strings.Contains(banner, dir) || red != 0 || notes != 1 {
		t.Errorf("the refusal: %q, red %d, notes %d", banner, red, notes)
	}
	valuationRuleCheck(e, "Scenarios and rates, a table refused")
	// A table that cannot be found: the page's one red.
	e.openMenu(`[data-row="setting:sba_curve"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kdrawer [data-drawer-browse]")`)
	e.clickSel(".kdrawer [data-drawer-browse]")
	e.pickPath(filepath.Join(dir, "gone.csv"))
	e.wait(`document.querySelector('[data-row="setting:sba_curve"] input').value === "#gone"`)
	os.Remove(filepath.Join(dir, "gone.csv"))
	e.save()
	e.wait(`!!document.querySelector('[data-file-error][data-red-line="setting:sba_curve"]')`)
	var gone string
	e.js(`document.querySelector('[data-file-error][data-red-line="setting:sba_curve"]').textContent`, &gone)
	if gone != "Risk-free curve: gone.csv cannot be found." {
		t.Errorf("a table that cannot be found: %q", gone)
	}
	valuationRuleCheck(e, "a table that cannot be found")
	e.vpShot("ebs_curve_not_found")
	e.clickSel(`#valuation-reset`)
	e.wait(`!document.querySelector("[data-red-line]") && !document.getElementById("valuation-refused")`)
	e.openMenu(`[data-row="setting:sba_curve"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kdrawer [data-drawer-browse]")`)
	e.clickSel(".kdrawer [data-drawer-browse]")
	e.pickPath(filepath.Join(dir, "percent.csv"))
	e.wait(`document.querySelector('[data-row="setting:sba_curve"] input').value === "#percent"`)
	e.save()
	e.wait(`!!document.getElementById("valuation-refused")`)
	var kept string
	e.js(`document.querySelector('[data-row="setting:sba_curve"] input').value`, &kept)
	if kept != "#percent" {
		t.Errorf("the refused table is not kept on the page: %q", kept)
	}
	e.vpShot("ebs_curve_refused")
	if raw, _ := os.ReadFile(filepath.Join(dir, "setup.yaml")); !strings.Contains(string(raw), "sba_curve: rf") {
		t.Errorf("the setting changed:\n%s", raw)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "market.yaml")); strings.Contains(string(raw), "percent") {
		t.Errorf("the refused table reached the curves file:\n%s", raw)
	}
	e.noErrors("Scenarios and rates, refused")

	// Unsaved edits, then New close (VP2b): the question comes first;
	// saved, the edit lands in the close it was made on, and the new close
	// says it carries it.
	e.clickSel(`#valuation-reset`)
	e.open("/valuation/ebs/capital")
	e.wait(`!!document.querySelector('input[aria-label="Modified ECR: reinsurer_a"]')`)
	e.typeIn(`input[aria-label="Modified ECR: reinsurer_a"]`, "6100")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.clickSel(`#rail a[href$="/methodology"]`)
	e.wait(`!!document.getElementById("new-close")`)
	e.clickSel(`#new-close`)
	e.wait(`!!document.querySelector("dialog[open]") && document.querySelector("dialog").textContent.includes("You have changes that are not saved.")`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Save").click()`, nil)
	e.wait(`!!document.querySelector("dialog [data-close-input]") && document.getElementById("unsaved").classList.contains("hidden")`)
	e.typeIn(`dialog [data-close-input]`, "2026-02-28")
	e.wait(`document.querySelector("dialog [data-close-problem]").textContent === ""`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && document.querySelector("[data-close-date]").textContent === "2026-02-28"`)
	setupNow, err := reporting.LoadSetup(filepath.Join(dir, "setup.yaml"), "ebs")
	if err != nil {
		t.Fatal(err)
	}
	if ecr := fmt.Sprint(setupNow.AtClose["2026-01-31"]["ecr"]); !strings.Contains(ecr, "6100") || setupNow.AtClose["2026-02-28"]["ecr"] != nil {
		t.Errorf("the saved edit's close: 2026-01-31 %v, 2026-02-28 %v", setupNow.AtClose["2026-01-31"], setupNow.AtClose["2026-02-28"])
	}
	e.open("/valuation/ebs/capital")
	e.wait(`document.querySelector('input[aria-label="Modified ECR: reinsurer_a"]').value === "6100" && /Carried from 2026-01-31/.test(document.querySelector('[data-row="setting:ecr"]').textContent)`)
	e.open("/valuation/ebs/scenarios")
	e.wait(`/carried from 2026-01-31/.test(document.querySelector('[data-row="setting:sba_curve"] .lbl small').textContent) && /2026-02-28/.test(document.querySelector("[data-subtitle]").textContent)`)
	e.vpShot("ebs_scenarios_after_new_close")
	e.noErrors("New close from Capital")
}

// Capital on a valuation of two legal entities lists each with its
// modified ECR.
func TestValuationCapitalTwoEntities(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ebs/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, "reporting", "ebs")
		os.WriteFile(filepath.Join(dir, "entities.yaml"), []byte("format_version: 1\nentities:\n  - {name: reinsurer_a, label: Reinsurer A}\n  - {name: reinsurer_b, label: Reinsurer B}\n"), 0o644)
		raw, _ := os.ReadFile(filepath.Join(dir, "blocks.yaml"))
		os.WriteFile(filepath.Join(dir, "blocks.yaml"), []byte(strings.Replace(string(raw), "{name: general, entity: reinsurer_a", "{name: general, entity: reinsurer_b", 1)), 0o644)
	})
	e.open("/valuation/ebs/capital")
	e.wait(`document.querySelectorAll('[data-row="setting:ecr"] tbody tr').length >= 1`)
	var names []string
	e.js(`[...document.querySelectorAll('[data-row="setting:ecr"] tbody tr')].map((tr) => tr.querySelector("td").textContent)`, &names)
	if len(names) != 2 || !strings.Contains(names[0], "Reinsurer A") || !strings.Contains(names[1], "Reinsurer B") {
		t.Fatalf("the modified ECR's lines: %v", names)
	}
	valuationRuleCheck(e, "Capital, two entities")
	e.vpShot("ebs_capital_two_entities")
	e.noErrors("Capital, two entities")
}

// e2eCloseRun refreshes and runs the EBS fixture copy's close of date and
// answers its balances (block, name, value), sorted.
func e2eCloseRun(t *testing.T, dir, date string) string {
	t.Helper()
	proj := filepath.Join(dir, "projection.yaml")
	set, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.Get(date)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Refresh(nil); err != nil {
		t.Fatal(err)
	}
	r, err := p.Run(context.Background())
	if err != nil || len(r.Failed) > 0 {
		t.Fatalf("run %s: %v %v", date, err, r.Failed)
	}
	raw, _ := os.ReadFile(filepath.Join(p.Dir, "balances.run.csv"))
	var rows []string
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		x := strings.Split(l, ",")
		rows = append(rows, x[2]+","+x[4]+","+x[6])
	}
	sort.Strings(rows)
	return strings.Join(rows, "\n")
}

// ebsRunFile is the run file over the EBS fixture's model.
const ebsRunFile = "projection: reporting/ebs/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n"

// rfTableFixture names the fixture's curves file at its first close and
// gives the risk-free curve (rf) as a table of the user's, rf_first.csv.
func rfTableFixture(td string) {
	r := filepath.Join(td, "reporting", "ebs", "reporting")
	raw, _ := os.ReadFile(filepath.Join(r, "setup.yaml"))
	os.WriteFile(filepath.Join(r, "setup.yaml"), []byte(strings.Replace(string(raw), "    ecr: {entities: {reinsurer_a: 5000}}\n", "    ecr: {entities: {reinsurer_a: 5000}}\n    market: market.yaml\n", 1)), 0o644)
	raw, _ = os.ReadFile(filepath.Join(r, "market.yaml"))
	os.WriteFile(filepath.Join(r, "market.yaml"), []byte(strings.Replace(string(raw), "  - {name: rf, source: synthetic fixture, values: {3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}}\n", "  - {name: rf, file: rf_first.csv}\n", 1)), 0o644)
	os.WriteFile(filepath.Join(r, "rf_first.csv"), []byte("tenor,rate\n3m,0.025\n1y,0.03\n5y,0.035\n10y,0.04\n30y,0.045\n"), 0o644)
}

// A curve's table edit dropped by "Leave the table?" is dropped: the next
// Save, of another input on another section, writes that input alone (no
// table, no curve setting, the curves file as it was).
func TestValuationTableLeaveDropped(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", ebsRunFile, rfTableFixture)
	dir := filepath.Join(e.td, "reporting", "ebs")
	r := filepath.Join(dir, "reporting")
	read := func(name string) string { raw, _ := os.ReadFile(filepath.Join(r, name)); return string(raw) }
	marketBefore, csvBefore := read("market.yaml"), read("rf_first.csv")
	e.open("/valuation/ebs/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:sba_curve"] a[data-table-page]')`)
	e.clickSel(`[data-row="setting:sba_curve"] a[data-table-page]`)
	e.wait(`location.hash === "#/valuation/ebs/scenarios/table:sba_curve" && document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === 5`)
	e.typeIn("[data-table-page-of] input[data-row='2'][data-col='0']", "0.036")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.js(`(location.hash = "#/valuation/ebs/capital", true)`, nil)
	e.wait(`!!document.querySelector("dialog") && document.querySelector("dialog").textContent.includes("Leave the table?")`)
	e.js(`([...document.querySelectorAll("dialog button")].find(b => b.textContent === "Leave").click(), true)`, nil)
	e.wait(`!document.querySelector("dialog") && document.getElementById("page-title").textContent === "Capital"`)
	var unsaved bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	if unsaved {
		t.Error("the dropped table still marks the page unsaved")
	}
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.06")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	setup := read("setup.yaml")
	if !strings.Contains(setup, "coc_rate: 0.06") || strings.Contains(setup, "risk_free") {
		t.Errorf("the valuation's file:\n%s", setup)
	}
	if read("market.yaml") != marketBefore || read("rf_first.csv") != csvBefore {
		t.Errorf("the curves file or its table was written:\n%s", read("market.yaml"))
	}
	if _, err := os.Stat(filepath.Join(r, "ebs", "curves")); err == nil {
		t.Error("a table of the close's was written")
	}
	e.noErrors("a table page left")
}

// The answer to question 26, in the browser: at a new close, the carried
// risk-free curve's table page says it saves a table of this close's; a
// rate edited and saved there is written as a new table in the close's own
// folder, the curve pointing at it; the earlier close's table is as it was
// and its close, run again, gives the same numbers.
func TestValuationCarriedTableEdited(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", ebsRunFile, rfTableFixture)
	dir := filepath.Join(e.td, "reporting", "ebs")
	proj := filepath.Join(dir, "projection.yaml")
	set, _ := projection.LoadSettings(proj)
	setup, err := period.LoadValuation(set, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, proj, period.Options{Version: "test", Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	model := period.Model{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml")}
	if _, err := f.New(model, "2026-01-31", ""); err != nil {
		t.Fatal(err)
	}
	before := e2eCloseRun(t, dir, "2026-01-31")
	if _, err := f.New(model, "2026-02-28", "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	firstCSV := filepath.Join(dir, "reporting", "rf_first.csv")
	firstText, _ := os.ReadFile(firstCSV)
	e.open("/valuation/ebs/scenarios")
	e.wait(`/carried from 2026-01-31/.test((document.querySelector('[data-row="setting:sba_curve"] .lbl small') || {}).textContent || "")`)
	e.clickSel(`[data-row="setting:sba_curve"] a[data-table-page]`)
	e.wait(`location.hash === "#/valuation/ebs/scenarios/table:sba_curve" && document.querySelectorAll("[data-table-page-of] [data-index-cell]").length === 5`)
	var used string
	e.js(`document.querySelector("[data-used-by]").textContent`, &used)
	if !strings.HasPrefix(used, "Carried from 2026-01-31; saved here, it becomes a table of this close's") {
		t.Errorf("the carried table's page says %q", used)
	}
	valuationRuleCheck(e, "a carried curve's table page")
	e.typeIn("[data-table-page-of] input[data-row='2'][data-col='0']", "0.036")
	e.vpShot("ebs_curve_table_carried")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	copyCSV := filepath.Join(dir, "reporting", "ebs", "curves", "2026-02-28", "risk_free.csv")
	if raw, err := os.ReadFile(copyCSV); err != nil || !strings.Contains(string(raw), "5y,0.036") {
		t.Fatalf("the second close's own table (%v):\n%s", err, raw)
	}
	if raw, _ := os.ReadFile(firstCSV); !bytes.Equal(raw, firstText) {
		t.Fatalf("the first close's table was written:\n%s", raw)
	}
	if after := e2eCloseRun(t, dir, "2026-01-31"); after != before {
		t.Fatalf("the first close's numbers moved:\n%s\n--\n%s", before, after)
	}
	e.open("/")
	e.open("/valuation/ebs/scenarios")
	e.wait(`document.querySelector('[data-row="setting:sba_curve"] input').value === "#risk_free" && !/carried/.test(document.querySelector('[data-row="setting:sba_curve"] .lbl small').textContent)`)
	e.noErrors("a carried curve edited")
}

// A scenario file that cannot be read keeps the user's choice: "From a
// scenario file" stays chosen and the file's row stays, with the one red
// line about the file; nothing is saved for it.
func TestValuationScenarioFileUnreadable(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ebs/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		os.WriteFile(filepath.Join(td, "reporting", "ebs", "assets", "broken_scenarios.yaml"), []byte("format_version: 1\nlayout: interest\npath: missing.csv\n"), 0o644)
	})
	dir := filepath.Join(e.td, "reporting", "ebs")
	setupBefore, _ := os.ReadFile(filepath.Join(dir, "reporting", "setup.yaml"))
	e.open("/valuation/ebs/scenarios")
	e.wait(`!!document.querySelector('[data-row="close:scenarios"]')`)
	e.clickSel(`label[for="vp-scenarios-file"]`)
	e.wait(`!!document.querySelector('[data-row="close:scenario_file"]')`)
	e.clickSel(`[data-row="close:scenario_file"]`)
	e.pickPath(filepath.Join(dir, "assets", "broken_scenarios.yaml"))
	e.wait(`document.querySelectorAll("[data-file-error]").length === 1`)
	e.save()
	e.wait(`document.getElementById("vp-scenarios-file").checked && !!document.querySelector('[data-row="close:scenario_file"]') && document.querySelectorAll("[data-file-error]").length === 1`)
	var red string
	e.js(`document.querySelector("[data-file-error]").textContent`, &red)
	if red != "broken_scenarios.yaml cannot be read as interest rate scenarios." {
		t.Errorf("the red line: %q", red)
	}
	valuationRuleCheck(e, "a scenario file that cannot be read")
	e.vpShot("ebs_scenarios_file_unreadable")
	if raw, _ := os.ReadFile(filepath.Join(dir, "reporting", "setup.yaml")); !bytes.Equal(raw, setupBefore) {
		t.Errorf("the valuation's file was written:\n%s", raw)
	}
}
