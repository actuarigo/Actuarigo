//go:build e2e

package e2e

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// changeLines are the Analysis of change's lines as the page draws them:
// "name|label|change|after".
const changeLines = `[...document.querySelectorAll("#valuation-change [data-change-view] tr[data-name]")].map((r) => [r.dataset.name, r.querySelector(".kr-label").firstChild.textContent, ...[...r.querySelectorAll("td.kr-number")].map((c) => c.textContent)].join("|"))`

// CL1b on the EBS fixture: the first close's sentence; a close run and
// signed off from Results, the next made: Run this close, and its Run;
// run: the steps from the earlier close as signed to this one, the
// economic step in two, the lapse cost's two lines, adding up, the
// close's movements.csv; a block chosen in the chooser, its own lines; on
// a narrow window the chooser a menu, a block chosen in it; a
// third close made on the second unsigned: the sentence, its link landing
// on Results with that close chosen; the second close chosen in the strip,
// its own change; the first chosen, its sentence.
func TestValuationChange(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	signOffFolder(t, e)
	e.open("/valuation/ebs/change")
	e.wait(`document.getElementById("change-empty")?.textContent === "This is the valuation's first close, so there is nothing to compare it with."`)
	var rail []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => (a.classList.contains("rule") ? "|" : "") + a.textContent.trim())`, &rail)
	if len(rail) < 3 || rail[0] != "Results" || rail[1] != "Analysis of change" || rail[2] != "|Covered business" {
		t.Errorf("the rail: %v", rail)
	}

	// Run the first close and sign it off on Results; make the next.
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run")`)
	e.clickSel("#valuation-run")
	e.waitRun(`/^2026-01-31\|Ran /.test(` + cells + `[0])`)
	e.afterRun(`!!document.getElementById("results-sign")`)
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	e.typeIn(`dialog[open] [data-sign-name]`, "Z. Tester")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].startsWith("2026-01-31|Signed off by Z. Tester")`)
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.typeIn(`dialog[open] [data-close-input]`, "2026-04-30")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.length === 2`)

	// The Analysis of change: not run since the earlier close was signed.
	e.open("/valuation/ebs/change")
	e.wait(`document.getElementById("change-empty")?.textContent.startsWith("Run this close to calculate the change.") && !!document.getElementById("change-run")`)
	e.wait(`document.getElementById("change-subtitle")?.textContent === "2026-01-31 to 2026-04-30" && ` + cells + `.length === 2`)
	e.vpShot("cl1b_run_first")
	e.clickSel("#change-run")
	e.waitRun(`!!document.querySelector("#valuation-change [data-change-view]")`)
	e.afterRun(`!!document.querySelector("#valuation-change [data-change-view]")`)
	var lines []string
	e.js(changeLines, &lines)
	var names, labels []string
	for _, l := range lines {
		p := strings.Split(l, "|")
		names, labels = append(names, p[0]), append(labels, p[1])
	}
	want := []string{"opening", "model_setup", "expected", "new_business", "experience_liability", "experience_asset", "non_economic", "economic_risk_free", "economic_spreads", "unwind", "other_endpoint", "closing"}
	if !slices.Equal(names, want) {
		t.Fatalf("the entity's lines: %v", lines)
	}
	if labels[0] != "2026-01-31 close, as signed off" || labels[7] != "Risk-free rate update" || labels[8] != "Spread update" || labels[9] != "Lapse cost: unwind" ||
		labels[10] != "Lapse cost: all other changes" || labels[11] != "2026-04-30 close" {
		t.Errorf("the entity's labels: %v", labels)
	}
	// The whole change and the unwind's amount after hold amounts (CL1b
	// 1), and the whole change is the sum of the lines above it to the
	// cent.
	money := func(x string) int64 {
		f, err := strconv.ParseFloat(strings.ReplaceAll(x, ",", ""), 64)
		if err != nil {
			t.Fatalf("not an amount: %q (%v)", x, lines)
		}
		return int64(math.Round(f * 100))
	}
	cellsOf := func(i int) []string { return strings.Split(lines[i], "|") }
	if after := cellsOf(9)[3]; after == "—" || after == "" {
		t.Errorf("the unwind's amount after: %q", after)
	}
	whole, sum := money(cellsOf(11)[2]), int64(0)
	for i := 1; i < 11; i++ {
		sum += money(cellsOf(i)[2])
	}
	if whole != sum {
		t.Errorf("the whole change %d cents, the lines add up to %d", whole, sum)
	}
	if whole != money(cellsOf(11)[3])-money(cellsOf(0)[3]) {
		t.Errorf("the whole change %v is not the closing less the opening", lines)
	}
	var foot struct{ Foot, File, View string }
	e.js(`(() => ({Foot: document.querySelector("[data-change-foot]").textContent, File: document.querySelector("[data-change-file]").textContent, View: document.querySelector("[data-change-view]").dataset.changeView}))()`, &foot)
	if foot.Foot != "The steps add up to the change in technical provisions." || foot.File != "movements.csv" || foot.View != "entity:reinsurer_a" {
		t.Errorf("the foot: %+v", foot)
	}
	// The file's link shows it in its folder (the system's file browser,
	// stood in for here) and the page stays on the Analysis of change.
	e.js(`(async () => { const {api} = await import('/api.js'); window.__revealed = ""; api.reveal = (p) => { window.__revealed = p; return Promise.resolve("ok"); }; return true; })()`, nil)
	e.clickSel("[data-change-file]")
	e.wait(`window.__revealed.endsWith("/movements.csv") && location.hash === "#/valuation/ebs/change"`)
	// The closing line is Results' total for the close.
	var closing, total string
	e.js(`document.querySelector('#valuation-change tr[data-name="closing"] td.kr-number:last-child').textContent`, &closing)
	e.js(`document.querySelector('.kr-period[data-close="2026-04-30"] [data-close-total]').textContent`, &total)
	if closing != total {
		t.Errorf("the closing line %q, the strip's total %q", closing, total)
	}
	e.vpShot("cl1b_entity")
	e.ruleCheck("the Analysis of change")

	// A block chosen: its own lines.
	e.clickSel(`[data-change-chooser] label[data-value="block:deal_7"]`)
	e.wait(`document.querySelector("[data-change-view]")?.dataset.changeView === "block:deal_7"`)
	e.js(changeLines, &lines)
	if len(lines) != len(want) || !strings.HasPrefix(lines[0], "opening|2026-01-31 close, as signed off||") {
		t.Fatalf("deal_7's lines: %v", lines)
	}
	e.vpShot("cl1b_block")
	e.clickSel(`[data-change-chooser] label[data-value="block:general"]`)
	e.wait(`document.querySelector("[data-change-view]")?.dataset.changeView === "block:general"`)
	e.js(changeLines, &lines)
	if len(lines) != len(want)-2 {
		t.Fatalf("general's lines (no lapse cost): %v", lines)
	}
	// Entries that do not fit on one line: the same choice as the kit's menu.
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(380, 900)); err != nil {
		t.Fatal(err)
	}
	e.open("/valuation/ebs/change")
	e.wait(`!!document.querySelector("#change-chooser select[data-change-chooser]")`)
	e.js(`(() => { const s = document.querySelector("#change-chooser select"); s.value = "block:deal_7"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`document.querySelector("[data-change-view]")?.dataset.changeView === "block:deal_7"`)
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1280, 900)); err != nil {
		t.Fatal(err)
	}

	// A third close on the second, unsigned: the sentence and its link.
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("results-new-close")`)
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.typeIn(`dialog[open] [data-close-input]`, "2026-07-31")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.length === 3`)
	e.open("/valuation/ebs/change")
	e.wait(`document.getElementById("change-empty")?.textContent.startsWith("The 2026-04-30 close is not signed off, so the change since then is not calculated.")`)
	e.vpShot("cl1b_unsigned")
	e.clickSel("[data-change-link]")
	e.wait(`location.hash === "#/valuation/ebs/results?close=2026-04-30" && document.querySelector(".kr-period.on strong")?.textContent === "2026-04-30"`)

	// The second close chosen in the strip: its own change.
	e.open("/valuation/ebs/change")
	e.wait(`!!document.getElementById("change-empty")`)
	e.clickSel(`.kr-period[data-close="2026-04-30"]`)
	e.wait(`location.hash === "#/valuation/ebs/change?close=2026-04-30" && document.querySelector(".kr-period.on strong")?.textContent === "2026-04-30" && !!document.querySelector("#valuation-change [data-change-view]")`)
	e.wait(`document.getElementById("change-subtitle")?.textContent === "2026-01-31 to 2026-04-30"`)
	// The first: its sentence.
	e.clickSel(`.kr-period[data-close="2026-01-31"]`)
	e.wait(`location.hash === "#/valuation/ebs/change?close=2026-01-31" && document.getElementById("change-empty")?.textContent === "This is the valuation's first close, so there is nothing to compare it with."`)
	e.vpShot("cl1b_first_close")

	// The general block moved to another owner in the live model (group
	// 225): the second close was valued with it under reinsurer_a, so its
	// chooser still offers it there, with the same lines.
	model := filepath.Join(e.td, "reporting/ebs")
	edit := func(file string, change func(string) string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(model, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(model, file), []byte(change(string(raw))), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("entities.yaml", func(raw string) string { return raw + "  - {name: reinsurer_b}\n" })
	edit("blocks.yaml", func(raw string) string {
		return strings.Replace(raw, "name: general, entity: reinsurer_a", "name: general, entity: reinsurer_b", 1)
	})
	e.open("/valuation/ebs/change?close=2026-04-30")
	e.wait(`!!document.querySelector('[data-change-chooser] label[data-value="block:general"]')`)
	e.clickSel(`[data-change-chooser] label[data-value="block:general"]`)
	e.wait(`document.querySelector("[data-change-view]")?.dataset.changeView === "block:general"`)
	e.js(changeLines, &lines)
	if len(lines) != len(want)-2 {
		t.Fatalf("general's lines after it moved to another owner: %v", lines)
	}
	e.noErrors("the Analysis of change")
}

// CL1b 3 on the US statutory fixture (entity a, a 3-year horizon, the
// whole life group certified): the first close run and signed off, a
// second close made with no market data of its own (its VM-20 scenario
// sets not built) and run: its movements.csv carries no statutory
// reserve, so the Analysis of change says so in one sentence, quiet, with
// no table, no chooser and no Run.
func TestValuationChangeUSStatNoReserve(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", usWalkRun("us_stat_two_entities"), func(dir string) {
		file := filepath.Join(dir, "reporting", "us_stat_two_entities", "a", "valuation.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(string(raw), "horizon_years: 60", "horizon_years: 3", 1)
		text = strings.Replace(text, "  vm20:\n", "  vm20:\n    elections: {set_certified: [a_wl/all_other]}\n", 1)
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.usRunResults()
	e.wait(`!!document.getElementById("results-sign")`)
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	e.typeIn(`dialog[open] [data-sign-name]`, "Z. Tester")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].includes("|Signed off by Z. Tester")`)
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.typeIn(`dialog[open] [data-close-input]`, "2027-01-31")
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && ` + cells + `.length === 2`)
	e.open("/valuation/a_stat/change")
	e.wait(`!!document.getElementById("change-run")`)
	e.clickSel("#change-run")
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	const sentence = "The steps of the change in statutory reserve were not calculated for this close."
	e.afterRun(`document.getElementById("change-empty")?.textContent === ` + jsString(sentence))
	e.wait(`document.getElementById("change-empty")?.textContent === ` + jsString(sentence))
	var page struct {
		Table, Chooser, Run, Muted bool
		Subtitle                   string
	}
	e.js(`(() => ({Table: !!document.querySelector("#valuation-change"), Chooser: !!document.getElementById("change-chooser"), Run: !!document.getElementById("change-run"),
		Muted: document.getElementById("change-empty").classList.contains("muted"), Subtitle: document.getElementById("change-subtitle")?.textContent || ""}))()`, &page)
	if page.Table || page.Chooser || page.Run || !page.Muted || !strings.HasSuffix(page.Subtitle, " to 2027-01-31") {
		t.Errorf("no statutory reserve in the close's movements: %+v", page)
	}
	e.ruleCheck("the Analysis of change with no statutory reserve")
	e.vpShot("cl1b_us_no_reserve")
	e.noErrors("the Analysis of change with no statutory reserve")
}
