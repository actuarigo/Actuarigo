//go:build e2e

package e2e

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/actuarigo/actuarigo/reporting"
)

// blockReserve is the close's reserve of a block, in the balances its run
// wrote.
func blockReserve(t *testing.T, dir, block string) float64 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "balances.run.csv"))
	if err != nil {
		t.Fatal(err)
	}
	cr := csv.NewReader(strings.NewReader(string(raw)))
	cr.Comment, cr.FieldsPerRecord = '#', -1
	rows, err := cr.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows { // basis, entity, block, unit, name, kind, value
		if len(r) > 6 && r[2] == block && r[4] == "reserve" {
			x, err := strconv.ParseFloat(r[6], 64)
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
	}
	t.Fatalf("no reserve of block %s", block)
	return 0
}

// ACT-441: a file with two exclusion test groups of one name (v0.3.0's
// pages could write one) is put right in the app. Home and the page say
// once why the valuation does not run; the run refuses; both groups are
// there, the second under a name of its own; nothing is written until it is
// renamed and saved; the valuation then closes with the groups tested
// apart: a_ulsg 1,750,599.61, not the 1,910,609.61 of the two as one.
func TestTwoGroupsOfOneNamePutRight(t *testing.T) {
	const groups = "    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n"
	const why = `Exclusion test groups: group name "b1" is used twice. Give each group its own name. The valuation does not run until then.`
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", "projection: reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		file := filepath.Join(td, usTwoFile)
		raw, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(raw), setsKey) {
			t.Fatalf("the fixture moved: %v", err)
		}
		os.WriteFile(file, []byte(strings.Replace(string(raw), setsKey, groups+setsKey, 1)), 0o644)
	})
	before := e.readFile(usTwoFile)
	text := func(sel string) (s string) {
		t.Helper()
		e.js(`[...document.querySelectorAll('`+sel+`')].map((x) => x.textContent.trim()).join(" | ")`, &s)
		return s
	}
	e.open("/home")
	e.wait(`!!document.querySelector("[data-valuation-error]")`)
	if got := text("[data-valuation-error]"); !strings.Contains(got, why) {
		t.Errorf("Home says %q", got)
	}

	const table = `[data-table="block:us_stat.vm20.exclusion_groups.blocks"]`
	e.open("/valuation/a_stat/liabilities/exclusion_groups")
	e.wait(`!!document.querySelector('` + table + ` tr[data-row="b1_2"]')`)
	if got, want := text("[data-shared-note]"), why+" Shown here as “b1_2”. Save writes it so."; got != want {
		t.Errorf("the page says %q, want %q", got, want)
	}
	if red := text("#main [data-file-error], #main .errtext, #banners .banner.bad"); strings.Trim(red, " |") != "" {
		t.Errorf("in red: %q", red)
	}
	for row, block := range map[string]string{"b1": "a_wl", "b1_2": "a_ulsg"} {
		if got := text(table + ` tr[data-row="` + row + `"]`); !strings.Contains(got, block) {
			t.Errorf("group %s: %q, want its block %s", row, got, block)
		}
	}
	// The run refuses the file, and says which.
	var refused string
	e.js(`(async () => { const { api } = await import("./api.js"); try { await api.runValuation("a_stat"); } catch (err) { return String(err.message || err); }
		for (let i = 0; i < 300; i++) { const st = await api.runStatus(); if (!st.running) return st.error || ""; await new Promise((r) => setTimeout(r, 100)); } return "still running"; })()`, &refused)
	if !strings.Contains(refused, `group name "b1" is used twice`) || !strings.Contains(refused, "valuation.yaml") {
		t.Errorf("the run says %q", refused)
	}
	if e.readFile(usTwoFile) != before {
		t.Error("the file was written before a save")
	}

	e.open("/valuation/a_stat/liabilities/exclusion_groups")
	rename := func(name string) {
		t.Helper()
		e.menuPick(table+` tr[data-row="b1_2"] button`, "Rename…")
		e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
		e.typeIn(`dialog input[aria-label="Name"]`, name)
		e.js(`[...document.querySelectorAll("dialog button")].find((b) => b.textContent.trim() === "Rename").click(), true`, nil)
	}
	rename("b1") // the other's name: refused, the dialog stays
	e.wait(`[...document.querySelectorAll(".toast")].some((x) => x.textContent.includes("b1 is already in use. Type another name."))`)
	e.js(`[...document.querySelectorAll("dialog button")].find((b) => b.textContent.trim() === "Cancel").click(), true`, nil)
	rename("b2")
	e.wait(`!!document.querySelector('` + table + ` tr[data-row="b2"]') && !document.querySelector('` + table + ` tr[data-row="b1_2"]')`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.querySelector("[data-shared-note]")`)
	groupsRun(e)
	if got := blockReserve(t, groupsClose(t, e.td), "a_ulsg"); got < 1750599.605 || got > 1750599.615 {
		t.Errorf("a_ulsg's reserve %.2f, want 1750599.61", got)
	}
	e.noErrors("two groups of one name put right")
}

// A group's amounts given twice, and a block twice in a set, are put right
// by a Save with nothing else changed: the page opens, not in red, says both
// amounts, and the file then loads.
func TestAmountsAndBlockTwicePutRight(t *testing.T) {
	e := blockSetsEnv(t, "    subgroups: [{name: p, blocks: [a_wl, a_ulsg, a_wl]}]\n    amounts: [{group: a_term/term, pimr: 1}, {group: a_term/term, pimr: 2}]\n")
	const file = "reporting/us_stat_two_entities/a/valuation.yaml"
	before := e.readFile(file)
	e.open("/valuation/a_stat/liabilities/amounts")
	e.wait(`!!document.querySelector("[data-shared-note]")`)
	var said, red string
	e.js(`document.querySelector("[data-shared-note]").textContent`, &said)
	const want = `Stochastic reserve aggregation: group "p" lists block a_wl twice. List each block once. Amounts by group: group "a_term/term" is given twice. Give each group's amounts once. The valuation does not run until then. Each block of “p” is shown here once. The first amounts for “a_term/term” are shown here; the second are Allocated PIMR 2. Save writes it so.`
	if said != want {
		t.Errorf("the page says %q, want %q", said, want)
	}
	e.js(`[...document.querySelectorAll("#main [data-file-error], #main .errtext, #banners .banner.bad")].map((x) => x.textContent.trim()).join("")`, &red)
	if red != "" {
		t.Errorf("in red: %q", red)
	}
	if e.readFile(file) != before {
		t.Error("the file was written before a save")
	}
	e.save()
	e.wait(`!document.querySelector("[data-shared-note]")`)
	setup, err := reporting.LoadSetup(filepath.Join(e.td, file), "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	c := setup.USStat.Chapters["vm20"]
	if c.Amounts["a_term/term"].PIMR != 1 || len(c.Subgroups) != 1 || strings.Join(c.Subgroups[0].Blocks, " ") != "a_wl a_ulsg" {
		t.Errorf("saved: %+v", c)
	}
	e.noErrors("amounts and a block twice put right")
}

// A set refused for a name in use is said by the name as typed, though a
// legal entity of the model has it too (entity b, Company B).
func TestSetNameInUseAsTyped(t *testing.T) {
	e := blockSetsEnv(t, "    subgroups:\n      - {name: b, blocks: [a_ulsg, a_wl]}\n")
	e.open("/valuation/a_stat/liabilities/aggregation")
	e.wait(`!!document.querySelector('` + setName("b") + `')`)
	// Another page adds the name this one does not know of: the server's
	// refusal, in the banner.
	var said string
	e.js(`(async () => { const { api } = await import("./api.js"); try { await api.saveValuation("a_stat", { values: {}, members: { "block:us_stat.vm20.subgroups.blocks": { b: ["a_term"] } }, known: {} }); } catch (err) { return String(err.message || err); } return "saved"; })()`, &said)
	if !strings.Contains(said, "b is already in use. Type another name.") || strings.Contains(said, "Company B") {
		t.Errorf("the refusal says %q", said)
	}
	e.clickSel("#add-set")
	e.typeIn(setName("set"), "b")
	var beneath string
	e.js(`document.querySelector('`+blockSets+` tr[data-row="set"] td small')?.textContent || ""`, &beneath)
	if beneath != "b is already in use. Type another name." {
		t.Errorf("beneath the name: %q", beneath)
	}
}

// ACT-441: a valuation reading the entities of an earlier one whose file has
// two groups of one name: Home and its page say so in one muted line with
// the way to the earlier one's page, and its page opens; its run is refused.
// The earlier one saved in the app, this one closes.
func TestLaterValuationOfOneToPutRight(t *testing.T) {
	const groups = "    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n"
	const said = "This valuation reads the legal entities of a_stat, whose file needs a correction. It does not run until that is made. Open a_stat"
	e := blockSetsEnv(t, groups+setsKey)
	const bFile = "reporting/us_stat_two_entities/b/valuation.yaml"
	if raw := e.readFile(bFile); !strings.Contains(raw, "horizon_years: 50") {
		t.Fatal("the fixture moved")
	} else {
		os.WriteFile(filepath.Join(e.td, bFile), []byte(strings.Replace(raw, "horizon_years: 50", "horizon_years: 3", 1)), 0o644)
	}
	text := func(sel string) (s string) {
		t.Helper()
		e.js(`[...document.querySelectorAll('`+sel+`')].map((x) => x.textContent.trim()).filter(Boolean).join(" | ")`, &s)
		return s
	}
	const red = "#main [data-file-error], #main .errtext, #banners .banner.bad"
	run := func() (s string) {
		t.Helper()
		e.js(`(async () => { const { api } = await import("./api.js"); try { await api.runValuation("b_stat"); } catch (err) { return String(err.message || err); }
			for (let i = 0; i < 1200; i++) { const st = await api.runStatus(); if (!st.running) return st.error || "ran"; await new Promise((r) => setTimeout(r, 100)); } return "still running"; })()`, &s)
		return s
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="b_stat"] [data-shared-in]')`)
	if got := text(`[data-valuation="b_stat"] [data-shared-in]`); got != said {
		t.Errorf("Home says %q", got)
	}
	if r := text(red); r != "" {
		t.Errorf("Home, in red: %q", r)
	}
	e.open("/valuation/b_stat/liabilities")
	e.wait(`!!document.querySelector("[data-shared-in] a")`)
	if got := text("[data-shared-in]"); got != said {
		t.Errorf("its page says %q", got)
	}
	if r := text(red); r != "" {
		t.Errorf("its page, in red: %q", r)
	}
	if got := run(); !strings.Contains(got, `group name "b1" is used twice`) {
		t.Errorf("its run says %q", got)
	}
	// What is typed on it is saved all the same: the fault is a_stat's.
	const horizon = `[data-row="file:horizon_years"] input`
	e.open("/valuation/b_stat/methodology")
	e.wait(`!!document.querySelector('` + horizon + `')`)
	e.typeIn(horizon, "4")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if raw := e.readFile(bFile); !strings.Contains(raw, "horizon_years: 4") {
		t.Error("b_stat's page did not save beside a_stat's file")
	}
	e.typeIn(horizon, "3")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.wait(`!!document.querySelector("[data-shared-in] a")`)
	e.clickSel("[data-shared-in] a")
	e.wait(`location.hash.startsWith("#/valuation/a_stat")`)
	e.open("/valuation/a_stat/liabilities/aggregation")
	e.wait(`!!document.querySelector('` + setName("ulsg_and_wl") + `')`)
	e.typeIn(setName("ulsg_and_wl"), "pool") // any save writes the names shown
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.querySelector("[data-shared-note]")`)
	e.open("/valuation/b_stat/liabilities")
	e.wait(`!!document.querySelector("[data-subtitle], .krow")`)
	if got := text("[data-shared-in]"); got != "" {
		t.Errorf("after a_stat is put right its page says %q", got)
	}
	if got := run(); got != "ran" {
		t.Errorf("then its run says %q", got)
	}
	if found, _ := filepath.Glob(filepath.Join(e.td, "reporting/us_stat_two_entities/b/closes/*/balances.run.csv")); len(found) != 1 {
		t.Errorf("b_stat's close: %v", found)
	}
	e.noErrors("a later valuation of one put right")
}

// The page's rule for two names one group could not both have
// (valuation_groups.js sameNames) is the server's (gui.SameGroupName), name
// pair by name pair, so that the two cannot drift.
func TestSameGroupNameOnBothSides(t *testing.T) {
	names := []string{"b1", "B1", " b1 ", "b2", "b/1", "b-1", "b__1", "b=1", "B/1", "b//1", "b_1", "b--1", "b____1", "a_wl/all_other", "a_wl__all_other", "a_wl-all_other", "x=y/z", "x-y__z", "x-y-z", "b1_2", "é", "É", "b.1"}
	raw, _ := json.Marshal(names)
	e := blockSetsEnv(t, setsKey)
	e.open("/home")
	var page [][]bool
	e.js(`(async () => { const { sameNames } = await import("./pages/valuation_groups.js"); const names = `+string(raw)+`; return names.map((a) => names.map((b) => sameNames.some((as) => as(a) === as(b)))); })()`, &page)
	same := 0
	for i, a := range names {
		for j, b := range names {
			if want := gui.SameGroupName(a, b); page[i][j] != want {
				t.Errorf("%q and %q: the page says %v, the server %v", a, b, page[i][j], want)
			} else if want && i != j {
				same++
			}
		}
	}
	if same < 10 {
		t.Errorf("%d pairs are the same name: the table no longer tries the rule", same)
	}
}

// The only block of the first of two groups of one name removed in Structure:
// the save dialog says that its namesake stays without what was given for the
// one removed, by name, and the file is saved so.
func TestRemoveBlockOfANamesake(t *testing.T) {
	e := blockSetsEnv(t, "    exclusion_groups: [{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]\n    elections: {set_certified: [b1]}\n    amounts: [{group: b1, pimr: 7}]\n"+setsKey)
	e.open("/structure/entities")
	e.menuPick(`[data-row-menu="block:a_wl"]`, "Remove")
	e.wait(`!!document.querySelector("dialog[open]") || !document.querySelector('[data-block-name="a_wl"]')`)
	e.js(`(() => { const b = [...document.querySelectorAll("dialog[open] button")].find((x) => x.textContent.trim().startsWith("Remove")); if (b) b.click(); return true; })()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && !document.querySelector('[data-block-name="a_wl"]')`)
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(`!!document.getElementById("structure-save-also")`)
	var also string
	e.js(`document.getElementById("structure-save-also").textContent`, &also)
	const want = "Exclusion test group “b1” goes with block a_wl. The other group named “b1” stays, without what was given for the one removed: certified for the stochastic exclusion test, Allocated PIMR 7."
	if strings.Count(also, want) != 1 {
		t.Errorf("the dialog says %q, want %q in it", also, want)
	}
	e.click("dialog .dfoot", "Save")
	e.wait(quiet + ` && document.getElementById("unsaved").classList.contains("hidden")`)
	setup, err := reporting.LoadSetup(filepath.Join(e.td, usTwoFile), "a_stat")
	if err != nil {
		t.Fatal(err)
	}
	if c := setup.USStat.Chapters["vm20"]; len(c.ExclusionGroups) != 1 || strings.Join(c.ExclusionGroups[0].Blocks, " ") != "a_ulsg" || len(c.Amounts)+len(c.SetCertified) != 0 {
		t.Errorf("saved: %+v", c)
	}
	e.noErrors("a namesake's block removed")
}
