//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The UP4 sweep: the walk a tester makes on a US statutory valuation, from
// nothing to a statutory reserve, with no file typed by hand
// (UP4_sweep). Model A's pages after its first run
// are the screenshots (UP_SHOTS), each named after its mockup where it has
// one.

// usWalkRun is the run file of the walk's models.
func usWalkRun(fixture string) string {
	return "projection: reporting/" + fixture + "/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"
}

// usModelSensitivities is model A's sensitivities file (the run's, beside
// the run file): entity a's prudent estimate, a/pe.yaml's entry, its
// paths made relative to this file.
const usModelSensitivities = `format_version: 2
sensitivities:
  - name: prudent_estimate
    lines:
      a_term: reporting/vm20/pe_term.yaml
      a_wl: sens/whole_life_lapse_down_20.yaml
`

// newUSModelA is model A: a copy of testdata/reporting/us_stat_two_entities
// with its two valuations, their files and every close removed (the
// products, structure, in-force files and assets left), and entity a's
// prudent estimate added to the model's sensitivities.
func newUSModelA(t *testing.T, lifetime time.Duration) *env {
	t.Helper()
	return newModelEnvWithTimeout(t, lifetime, "e2e_run.yaml", usWalkRun("us_stat_two_entities"), func(td string) {
		dir := filepath.Join(td, "reporting", "us_stat_two_entities")
		for _, d := range []string{"a", "b", "closes", "a/closes", "b/closes"} {
			os.RemoveAll(filepath.Join(dir, d))
		}
		usDropValuations(t, filepath.Join(dir, "projection.yaml"))
		if err := os.WriteFile(filepath.Join(td, "sensitivities.yaml"), []byte(usModelSensitivities), 0o644); err != nil {
			t.Fatal(err)
		}
	})
}

// usDropValuations takes a projection file's valuations list out.
func usDropValuations(t *testing.T, proj string) {
	t.Helper()
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^valuations:\n(  - .*\n)+`)
	if !re.Match(raw) {
		t.Fatalf("%s has no valuations list", proj)
	}
	if err := os.WriteFile(proj, re.ReplaceAll(raw, nil), 0o644); err != nil {
		t.Fatal(err)
	}
}

// usReferenceA is the fixture's own entity a valuation, unchanged but for
// its file: a_stat named by a/shortened.yaml (the fixture's 3-year copy of
// a/valuation.yaml, as its tests of several closes run), its first close
// made and run from Results. It gives Results as drawn and the close's
// folder.
func usReferenceA(t *testing.T) (usResults, string) {
	t.Helper()
	e := newModelEnv(t, "e2e_run.yaml", usWalkRun("us_stat_two_entities"), func(td string) {
		proj := filepath.Join(td, "reporting", "us_stat_two_entities", "projection.yaml")
		raw, _ := os.ReadFile(proj)
		const was = "{name: a_stat, file: a/valuation.yaml}"
		if !strings.Contains(string(raw), was) {
			t.Fatal("the fixture's projection file no longer names a/valuation.yaml")
		}
		os.WriteFile(proj, []byte(strings.Replace(string(raw), was, "{name: a_stat, file: a/shortened.yaml}", 1)), 0o644)
	})
	e.usRunResults()
	return e.usResults(), groupsClose(t, e.td)
}

// usWalkCheck is the series' fail list on the open page (sweepCheck: the
// UI02 rule, D28's and the overview's words, the basis's line on a
// valuation's page), and on an open dialog its words.
func usWalkCheck(e *env, where string) {
	e.t.Helper()
	// A product's reserve basis on Liabilities › Reserve basis is said in
	// the words of its own valuation basis file's label ("US statutory
	// (<the file's label>; unvetted)"), which may hold an abbreviation
	// the pages never use (the open questions list UP4, item 3): the user's words, not
	// the page's, so left out of the word check and logged.
	var own []string
	e.js(`[...document.querySelectorAll("#valuation-page [data-product] [data-state], #valuation-page [data-product] small")].filter((x) => /^US statutory \(.+; unvetted\)$/.test(x.textContent.trim()) && !x.hasAttribute("data-own-label")).map((x) => { x.dataset.ownLabel = x.style.display; x.style.display = "none"; return x.textContent; }).filter((x) => /\b(NPR|DR|SR|SERT|GOES)\b/.test(x))`, &own)
	for _, o := range own {
		e.t.Logf("%s: a product's own reserve basis label, left out of the word check: %q", where, o)
	}
	sweepCheck(e, where)
	e.js(`document.querySelectorAll("[data-own-label]").forEach((x) => { x.style.display = x.dataset.ownLabel; delete x.dataset.ownLabel; }), true`, nil)
	// Beyond the page's words (sweepCheck reads #main's text, placeholders
	// and values): every open dialog, drawer and menu (the New valuation
	// and New close dialogs, the table drawer, the source and scenario
	// file menus), and the title, aria-label and placeholder of everything
	// in them and in #main. A file's or folder's path the drawer lists (the
	// user's own names: the fixtures live under testdata/reporting) is left
	// out.
	var text string
	e.js(`(() => { const out = [];
		const open = [...document.querySelectorAll("dialog[open], [role=dialog], [role=menu], .kbrowser[data-browser=sheet], .kmenu, [data-menu]")].filter((x) => x.checkVisibility());
		for (const o of open) out.push(o.innerText);
		for (const root of [document.getElementById("main"), ...open]) {
			if (!root) continue;
			for (const x of [root, ...root.querySelectorAll("*")]) {
				if (!x.checkVisibility() && x.tagName !== "OPTION") continue;
				for (const a of ["title", "aria-label", "placeholder"]) if (x.getAttribute(a)) out.push(x.getAttribute(a));
			}
		}
		return out.join(" \n "); })()`, &text)
	text = regexp.MustCompile(`\S*[\\/]\S*|\S+\.(csv|ya?ml)\b`).ReplaceAllString(text, " ")
	// The unvetted sentence is prescribed wording (PB D6), said as written:
	// its "valuation reporting" is not D28's "reporting".
	text = strings.ReplaceAll(text, yamlx.UnvettedNote, "")
	for _, w := range upWords {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(w) + `\b`).MatchString(text) {
			e.t.Errorf("%s: %q in a dialog, drawer, menu or label", where, w)
		}
	}
	if regexp.MustCompile(`(?i)\bsubgroups?\b`).MatchString(text) {
		e.t.Errorf("%s: \"subgroup\" in a dialog, drawer, menu or label", where)
	}
	for _, w := range d28Words {
		if regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(w) + `\b`).MatchString(text) {
			e.t.Errorf("%s: %q in a dialog, drawer, menu or label", where, w)
		}
	}
}

// usNewValuation makes a US statutory valuation from Home's "New
// valuation": its name, the basis, the entities ticked (none: as the
// dialog opens), the first valuation date ("" as offered). It lands on
// Covered business.
func (e *env) usNewValuation(name string, entities []string, date string, shot string) {
	e.t.Helper()
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.pick(`dialog[aria-label="New valuation"]`, "US statutory")
	e.wait(`document.getElementById("new-valuation-name").placeholder === "US statutory"`)
	if entities != nil {
		e.wait(`!!document.querySelector('dialog input[data-entity]')`)
		e.js(`(() => { const want = `+jsList(entities)+`; for (const b of document.querySelectorAll('dialog input[data-entity]')) if (b.checked !== want.includes(b.dataset.entity) && !b.disabled) b.click(); return true; })()`, nil)
	}
	if name != "" {
		e.typeIn("#new-valuation-name", name)
	}
	if date == "" {
		date = "2026-01-31" // PJ1a: New valuation offers no date
	}
	e.typeIn("#new-valuation-date", date)
	usWalkCheck(e, "New valuation")
	if shot != "" {
		e.upShot(shot)
	}
	e.click("dialog", "Create")
	e.wait(`!document.querySelector("dialog[open]") && location.hash.endsWith("/covered") && !!document.querySelector("#valuation-page")`)
	e.noErrors("New valuation")
}

// jsList is a list of strings as JavaScript.
func jsList(xs []string) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = jsString(x)
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// usAt opens a section or subpage of valuation v and waits for its title.
func (e *env) usAt(v, path, title string) {
	e.t.Helper()
	e.open("/valuation/" + v + "/" + path)
	e.wait(usAtDrawn(v, path, title))
}

// usAtAfterRun is usAt for a page opened after the valuation's run: the
// page reads the close's results, so it waits on that request's answer
// (openAnswered, waitAnswered), not for a fixed time.
func (e *env) usAtAfterRun(v, path, title string) {
	e.t.Helper()
	e.openAnswered("/valuation/" + v + "/" + path)
	e.waitAnswered(usAtDrawn(v, path, title))
}

// usAtDrawn is true once valuation v's section or subpage path is drawn
// with its title.
func usAtDrawn(v, path, title string) string {
	return `location.hash === ` + jsString("#/valuation/"+v+"/"+path) + ` && document.getElementById("page-title").textContent === ` + jsString(title) + ` && !!document.querySelector("#valuation-page > .note")`
}

// usDrawerTable sets a table row of the open page (its source menu's
// Table…) to path: the drawer's own list where it holds the file (the
// model's tables of the row's shape), else its Browse.
func (e *env) usDrawerTable(input, path string) {
	e.t.Helper()
	e.openMenu(`[data-row="` + input + `"]`)
	usWalkCheck(e, input+": its source menu")
	e.clickSel(".kmenu button[data-value=drawer]")
	// The browser's first place: the model's tables of the row's shape
	// (it opens on This model when that place has none).
	e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]") && !!document.querySelector(".kbrowser [data-place=shaped]")`)
	e.clickSel(".kbrowser [data-place=shaped]")
	e.wait(`!!document.querySelector(".kbrowser [data-place=shaped].on") && !!document.querySelector(".kbrowser [data-col=table] button, .kbrowser [data-browser-empty]")`)
	usWalkCheck(e, input+": the table drawer")
	rel := filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(filepath.Dir(path))), filepath.Base(filepath.Dir(path)), filepath.Base(path)))
	sel := `.kbrowser [data-col=table] button[data-table$="` + rel + `"]`
	var listed bool
	e.js(`(async () => { for (const g of document.querySelectorAll(".kbrowser [data-col=group] button[data-group]")) { g.click(); await new Promise((r) => setTimeout(r, 30)); if (document.querySelector('`+sel+`')) return true; } return false; })()`, &listed)
	if listed {
		e.clickSel(sel)
		e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
		e.clickSel(".kbrowser [data-browser-use]")
		e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]")`)
	} else {
		e.clickSel(".kbrowser [data-browser-browse]")
		e.pickPath(path)
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	e.wait(`(document.querySelector('[data-row="` + input + `"] input')?.value || "").includes(` + jsString(name) + `)`)
}

// usScenarioFile picks a scenario file on a row of the open Scenarios and
// rates (the row's menu, Choose a file…), or same, the row's "Same file
// as …" choice.
func (e *env) usScenarioFile(input, path string, same bool) {
	e.t.Helper()
	e.clickSel(`[data-row="` + input + `"]`)
	e.wait(`!!document.querySelector('[data-menu="dated-file"]')`)
	usWalkCheck(e, input+": its scenario file menu")
	if same {
		e.clickSel(`[data-menu="dated-file"] button[data-value^="same:"]`)
	} else {
		e.clickSel(`[data-menu="dated-file"] button[data-value=pick]`)
		e.pickPath(path)
	}
	e.wait(`document.querySelector('[data-row="` + input + `"]').textContent.includes(` + jsString(filepath.Base(path)) + `)`)
}

const (
	usSeries   = "block:us_stat.vm20.npr_rates.series"
	usSeed     = "block:us_stat.vm20.npr_rates.seed"
	usPE       = "block:us_stat.vm20.prudent_estimate"
	usSets     = "block:us_stat.vm20.subgroups.blocks"
	usTableA   = "close_table:replace.defaults.baseline_table"
	usTableFG  = "close_table:replace.defaults.current_spread_table"
	usTableHI  = "close_table:replace.defaults.long_term_spread_table"
	usExc      = "market:shock_sets.vm20_exclusion"
	usDet      = "market:shock_sets.vm20_deterministic"
	usSto      = "market:shock_sets.vm20_stochastic"
	usElection = "setting:elections=vm20_early@"
)

// usWalk is what the walk enters on one valuation: its name, its entity,
// its blocks, the date of the close's published files, the sets of blocks
// aggregated (none: left alone), the prudent estimate ("" left at None);
// shots takes each page's screenshot.
type usWalk struct {
	name, entity, date, pe string
	blocks                 []string
	sets                   map[string][]string
	shots                  bool
	tables                 []usWalkTable
}

type usWalkTable struct {
	section, title, row, file string
}

var usWalkTables = [3]usWalkTable{
	{"assets", "Assets", usTableA, "table_a.csv"},
	{"reinvestment", "Reinvestment", usTableFG, "tables_f_g.csv"},
	{"reinvestment", "Reinvestment", usTableHI, "tables_h_i.csv"},
}

// usFill fills a new US statutory valuation's sections as the walk does,
// Save on each: Covered business (the entity ticked, the election left
// off); Methodology (a 3-year horizon); Liabilities (the Moody's series
// through the drawer, the starting year and rates typed, the prudent
// estimate picked); Stochastic reserve aggregation (the sets); Assets and
// Reinvestment (the three NAIC tables of the date); Scenarios and rates
// (the two scenario files, the first serving two rows).
func usFill(e *env, model string, w usWalk) {
	e.t.Helper()
	v := w.name
	shot := func(name string) {
		if w.shots {
			e.groupsShot(name)
		}
	}
	// Covered business: the entity ticked, its election off.
	e.usAt(v, "covered", "Covered business")
	e.wait(`!!document.querySelector('[data-row="` + usElection + w.entity + `"] input[type=checkbox]')`)
	var cov struct {
		Ticked   []string
		Election bool
	}
	e.js(`(() => ({Ticked: [...document.querySelectorAll('[data-table="file:entities"] input[type=checkbox]')].filter((b) => b.checked).map((b) => b.closest("tr").dataset.row || ""),
		Election: document.querySelector('[data-row="`+usElection+w.entity+`"] input[type=checkbox]').checked}))()`, &cov)
	if cov.Election {
		e.t.Errorf("%s: the VM-20 election is on as the page opens", v)
	}
	e.t.Logf("%s: entities ticked %q", v, cov.Ticked)
	usWalkCheck(e, v+": Covered business")
	e.saved()
	// Methodology: the horizon.
	e.usAt(v, "methodology", "Methodology")
	e.wait(`document.querySelector("[data-close-date]")?.textContent === "2026-01-31"`)
	e.typeIn(`[data-row="file:horizon_years"] input`, "3")
	usWalkCheck(e, v+": Methodology")
	e.saved()
	// Liabilities: the series, the starting rates, the prudent estimate.
	e.usAt(v, "liabilities", "Liabilities")
	e.wait(`!!document.querySelector('[data-row="` + usPE + `"] select')`)
	e.usDrawerTable(usSeries, filepath.Join(model, "..", "..", "us_stat", "moodys_june30.csv"))
	for cell, val := range map[string]string{"year": "2020", "le10": "0.035", "10to20": "0.035", "gt20": "0.0325"} {
		e.typeIn(`[data-row="`+usSeed+`"] input[data-cell="`+cell+`"]`, val)
	}
	if w.pe != "" {
		e.js(`(() => { const s = document.querySelector('[data-row="`+usPE+`"] select'); s.value = `+jsString(w.pe)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
		e.wait(`!!document.querySelector('[data-sensitivity-open="` + w.pe + `"]')`)
	}
	e.saved()
	// Read back as saved: the page opened again.
	e.usAt(v, "liabilities", "Liabilities")
	e.wait(`!!document.querySelector('[data-row="` + usPE + `"] select')`)
	var back struct {
		Series, PE string
		Cells      []string
	}
	e.js(`(() => ({Series: document.querySelector('[data-row="`+usSeries+`"] input').value, PE: document.querySelector('[data-row="`+usPE+`"] select').value,
		Cells: ["year", "le10", "10to20", "gt20"].map((c) => document.querySelector('[data-row="`+usSeed+`"] input[data-cell="' + c + '"]').value)}))()`, &back)
	if !strings.Contains(back.Series, "moodys_june30") || back.PE != w.pe || strings.Join(back.Cells, " ") != "2020 0.035 0.035 0.0325" {
		raw, _ := os.ReadFile(filepath.Join(model, "valuations", v+".yaml"))
		e.t.Fatalf("%s's Liabilities as saved: %+v; its file:\n%s", v, back, raw)
	}
	usWalkCheck(e, v+": Liabilities")
	// Stochastic reserve aggregation: the sets of blocks.
	e.usAt(v, "liabilities/aggregation", "Stochastic reserve aggregation")
	for name, blocks := range w.sets {
		e.clickSel("#add-set")
		e.wait(`!!document.querySelector('[data-table="` + usSets + `"] tr[data-row="new-0"] input.ctext')`)
		e.typeIn(`[data-table="`+usSets+`"] tr[data-row="new-0"] input.ctext`, name)
		e.wait(`!!document.querySelector('[data-table="` + usSets + `"] tr[data-row="` + name + `"]')`)
		for _, b := range blocks {
			e.clickSel(`[data-table="` + usSets + `"] tr[data-row="` + name + `"] [data-block="` + b + `"] input`)
		}
	}
	e.saved()
	usWalkCheck(e, v+": Stochastic reserve aggregation")
	// Each table is saved separately in the order of this walk.
	naic := filepath.Join(model, "naic", w.date)
	tables := w.tables
	if len(tables) == 0 {
		tables = usWalkTables[:]
	}
	currentSaved, heldLong := false, false
	for _, table := range tables {
		e.usAt(v, table.section, table.title)
		path := filepath.Join(naic, table.file)
		if table.row == usTableHI && !currentSaved {
			// The Needs row is read only until current spreads are saved.
			// Exercise the same browser save endpoint used by the page.
			const needs = `[data-row="` + usTableHI + `"] [data-needs]`
			e.wait(`!!document.querySelector('` + needs + `')`)
			e.usPost(v, map[string]any{table.row: path})
			e.usAt(v, table.section, table.title)
			e.wait(`document.querySelector('` + needs + `')?.textContent.includes("current spreads are blank")`)
			heldLong = true
		} else {
			e.usDrawerTable(table.row, path)
			e.saved()
		}
		if table.row == usTableFG {
			currentSaved = true
			if heldLong {
				e.wait(`document.querySelector('[data-row="` + usTableHI + `"] input')?.value === "#tables_h_i"`)
			}
		}
		usWalkCheck(e, v+": "+table.title)
	}
	// Scenarios and rates: the exclusion test file on two rows, the
	// stochastic file.
	e.usScenarios(v, model, w.date)
	shot("")
}

// usScenarios brings the date's two scenario files on the open
// valuation's Scenarios and rates, the first serving two rows, and saves.
func (e *env) usScenarios(v, model, date string) {
	e.t.Helper()
	goes := filepath.Join(model, "goes", date)
	day := strings.ReplaceAll(date, "-", "")
	e.usAt(v, "scenarios", "Scenarios and rates")
	e.wait(`!!document.querySelector('[data-row="` + usSto + `"]')`)
	e.usScenarioFile(usExc, filepath.Join(goes, "goes_exclusion_test_"+day+".csv"), false)
	e.usScenarioFile(usDet, filepath.Join(goes, "goes_exclusion_test_"+day+".csv"), true)
	e.usScenarioFile(usSto, filepath.Join(goes, "goes_stochastic_"+day+".csv"), false)
	e.saved()
	usWalkCheck(e, v+": Scenarios and rates")
}

// usRun runs valuation v from its Results page and waits for its tables.
func (e *env) usRun(v string) {
	e.t.Helper()
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/" + v + "/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.js(`document.querySelectorAll('#runpanel [data-state="done"]').forEach((x) => x.removeAttribute("data-state")), true`, nil)
	e.clickSel("#valuation-run")
	e.waitRun(`!document.getElementById("results-empty") && !!document.querySelector('[data-results-table="reserve"]')`)
	var bad bool
	e.js(`!!document.querySelector("#runpanel .rpbad")`, &bad)
	if bad {
		e.t.Fatalf("%s's run ended red", v)
	}
}

// sameResults fails on any table, line or cell of got not as want: the
// same words, the same values, the same reasons and shading.
func sameResults(t *testing.T, where string, want, got usResults) {
	t.Helper()
	if len(want.Tables) == 0 {
		t.Fatalf("%s: the reference has no tables", where)
	}
	for id, wt := range want.Tables {
		gt, ok := got.Tables[id]
		if !ok {
			t.Errorf("%s: no table %s", where, id)
			continue
		}
		if wt.Heading != gt.Heading || !slices.Equal(wt.Columns, gt.Columns) || wt.Line != gt.Line || len(wt.Lines) != len(gt.Lines) {
			t.Errorf("%s: table %s: %q %q %d lines, the reference's %q %q %d lines", where, id, gt.Heading, gt.Columns, len(gt.Lines), wt.Heading, wt.Columns, len(wt.Lines))
			continue
		}
		for i, wl := range wt.Lines {
			gl := gt.Lines[i]
			if wl.Name != gl.Name || wl.Kind != gl.Kind || wl.Label != gl.Label || len(wl.Cells) != len(gl.Cells) {
				t.Errorf("%s: %s line %d: %+v, the reference's %+v", where, id, i, gl, wl)
				continue
			}
			for j, wc := range wl.Cells {
				gc := gl.Cells[j]
				if wc.Text != gc.Text || wc.Reason != gc.Reason || wc.Shade != gc.Shade || (wc.Value != gc.Value && !sameNumber(wc.Value, gc.Value)) {
					t.Errorf("%s: %s %s, column %d: %+v, the reference's %+v", where, id, wl.Name, j, gc, wc)
				}
			}
		}
	}
	if !slices.Equal(want.Notes, got.Notes) || want.Alternative != got.Alternative {
		t.Errorf("%s: note %q, line %q; the reference's %q, %q", where, got.Notes, got.Alternative, want.Notes, want.Alternative)
	}
}

// usFirstCloseA performs the from-scratch first close in UP4 §1.A and
// compares the page and the close balances with the fixture.
func usFirstCloseA(t *testing.T, ref usResults, refClose string, tables []usWalkTable, lifetime time.Duration) (*env, string, usResults) {
	t.Helper()
	e := newUSModelA(t, lifetime)
	model := filepath.Join(e.td, "reporting", "us_stat_two_entities")

	// §1.1: Home › New valuation.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	usWalkCheck(e, "Home, no valuation")
	e.usNewValuation("a_walk", []string{"a"}, "2026-01-31", "us_new_valuation")
	e.noErrors("model A's new valuation")
	usFill(e, model, usWalk{name: "a_walk", entity: "a", date: "2026-01-31", pe: "prudent_estimate",
		blocks: []string{"a_term", "a_ulsg", "a_wl"}, sets: map[string][]string{"ulsg_and_wl": {"a_ulsg", "a_wl"}}, tables: tables})

	// §1.7: Run; Results equals the fixture's first close of entity a.
	e.usRun("a_walk")
	got := e.usResults()
	sameResults(t, "a_walk's first close", ref, got)
	if t.Failed() {
		raw, _ := os.ReadFile(filepath.Join(model, "valuations", "a_walk.yaml"))
		t.Logf("a_walk's file:\n%s", raw)
	}
	vals := filepath.Join(model, "valuations")
	aCloses := filepath.Join(vals, "a_walk", "closes")
	sameCloseBalances(t, "a_walk's first close", refClose, usCloseDir(t, aCloses, "2026-01-31"))
	usWalkCheck(e, "a_walk's Results")

	return e, model, got
}

// TestUSStatSweep is UP4 §1.A: model A from nothing to the statutory
// reserve of entity a's first close, then a second close, then entity b's
// valuation.
func TestUSStatSweep(t *testing.T) {
	ref, refClose := usReferenceA(t)
	t.Logf("the reference close: %s", refClose)
	e, model, got := usFirstCloseA(t, ref, refClose, nil, valuationSweepBrowserLifetime)
	vals := filepath.Join(model, "valuations")
	aCloses := filepath.Join(vals, "a_walk", "closes")
	e.groupsShot("us_results")
	e.noErrors("a_walk's Results")
	usAfterFirstRun(e, "a_walk")

	// §1.8: New close… for 2027-01-31: the tables carried, the scenario
	// files blank; the new date's files brought; Run.
	first := filesUnder(t, aCloses, "2026-01-31.tmp")
	e.usAt("a_walk", "methodology", "Methodology")
	e.wait(`!!document.getElementById("new-close")`)
	e.clickSel("#new-close")
	e.wait(`!!document.querySelector("dialog [data-close-input]")`)
	e.typeIn(`dialog [data-close-input]`, "2027-01-31")
	e.wait(`document.querySelector("dialog [data-close-problem]").textContent === ""`)
	usWalkCheck(e, "New close")
	e.upShot("us_new_close")
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Create close").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && document.querySelector("[data-close-date]")?.textContent === "2027-01-31"`)
	for _, at := range []struct{ sec, title, input, table string }{
		{"assets", "Assets", usTableA, "#table_a"}, {"reinvestment", "Reinvestment", usTableFG, "#tables_f_g"}, {"reinvestment", "Reinvestment", usTableHI, "#tables_h_i"},
	} {
		e.usAt("a_walk", at.sec, at.title)
		e.wait(`/at 2027-01-31/.test(document.getElementById("valuation-page").innerText) && !!document.querySelector('[data-row="` + at.input + `"] input')`)
		if r := e.up2dRow(at.input); r.Field != at.table {
			t.Errorf("%s at the new close: %+v, want %s carried", at.input, r, at.table)
		}
		usWalkCheck(e, at.title+", a new close")
	}
	e.usAt("a_walk", "scenarios", "Scenarios and rates")
	e.wait(`!!document.querySelector('[data-row="` + usSto + `"]') && /2027-01-31/.test(document.querySelector("[data-subtitle]").textContent)`)
	rows, _ := e.usScenarioRows()
	for _, in := range []string{usExc, usDet, usSto} {
		if !strings.Contains(rows[in], "Blank: ") || strings.Contains(rows[in], ".csv") {
			t.Errorf("%s at the new close: %q, want blank", in, rows[in])
		}
	}
	if !strings.Contains(rows[usSto], "The last close's files were for 2026-01-31.") {
		t.Errorf("the stochastic row at the new close: %q", rows[usSto])
	}
	usWalkCheck(e, "Scenarios and rates, a new close")
	e.usScenarios("a_walk", model, "2027-01-31")
	e.usRun("a_walk")
	var status string
	e.js(`(document.querySelector("#valuation-status")?.textContent || "").trim()`, &status)
	if !strings.HasPrefix(status, "Valuation date 2027-01-31 · ran 20") || !strings.HasSuffix(status, " · up to date") {
		t.Errorf("a_walk's Results after the new close: %q", status)
	}
	second := e.usResults()
	if len(second.Tables["reserve"].Lines) != len(got.Tables["reserve"].Lines) {
		t.Errorf("the second close's reserve lines: %+v", second.Tables["reserve"])
	}
	usWalkCheck(e, "a_walk's Results, a new close")
	sameFiles(t, "the first close after the second", first, filesUnder(t, aCloses, "2026-01-31.tmp"))
	if ins := closeInputs(t, aCloses, "2027-01-31"); !usInputsName(ins, "naic/2026-01-31/table_a.csv") || !usInputsName(ins, "goes_stochastic_20270131.csv") {
		t.Errorf("the second close's inputs: %v", ins)
	}

	// §1.9: a second valuation for entity b: entity a shows where it is
	// held and cannot be in both; run it. Neither valuation's status or
	// results changes when the other is run.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.pick(`dialog[aria-label="New valuation"]`, "US statutory")
	e.wait(`!!document.querySelector('dialog [data-held="a"]') && document.getElementById("new-valuation-name").placeholder === "US statutory"`)
	var held struct {
		A, B bool
		Held string
	}
	e.js(`(() => { const d = document.querySelector('dialog[aria-label="New valuation"]');
		return {A: !!d.querySelector('input[data-entity="a"]'), B: d.querySelector('input[data-entity="b"]').checked, Held: d.querySelector('[data-held="a"]').textContent}; })()`, &held)
	if held.A || !held.B || held.Held != "In a_walk" {
		t.Errorf("the second valuation's dialog: %+v", held)
	}
	usWalkCheck(e, "New valuation, the second")
	e.upShot("us_new_valuation_second")
	e.typeIn("#new-valuation-name", "b_walk")
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`!document.querySelector("dialog[open]") && location.hash === "#/valuation/b_walk/covered" && !!document.querySelector("#valuation-page")`)
	var cov string
	e.js(`document.getElementById("valuation-page").innerText`, &cov)
	if !strings.Contains(cov, "In a_walk") || strings.Contains(cov, "Company A · ") || !strings.Contains(cov, "Company B · elections") {
		t.Errorf("b_walk's Covered business with entity a held elsewhere:\n%s", cov)
	}
	usWalkCheck(e, "b_walk: Covered business, entity a held by a_walk")
	e.upShot("us_covered_held")
	usFill(e, model, usWalk{name: "b_walk", entity: "b", date: "2026-01-31", blocks: []string{"b_term"}})
	homeStatus := func(v string) string {
		var s string
		e.js(`(document.querySelector('[data-valuation="`+v+`"] .hfresh') || {}).textContent || ""`, &s)
		return s
	}
	aFiles := filesUnder(t, vals, "a_walk")
	e.open("/home")
	e.wait(`document.querySelectorAll("#home-valuations [data-valuation]").length === 2`)
	aStatus := homeStatus("a_walk")
	if !strings.HasPrefix(aStatus, "Up to date · ran 20") {
		t.Errorf("a_walk on Home after b_walk's edits: %q", aStatus)
	}
	e.sweepRunHome("b_walk")
	if s := homeStatus("a_walk"); s != aStatus {
		t.Errorf("a_walk on Home after b_walk's run: %q, before %q", s, aStatus)
	}
	sameFiles(t, "a_walk's files after b_walk's run", aFiles, filesUnder(t, vals, "a_walk"))
	usWalkCheck(e, "Home, two valuations")
	bFiles := filesUnder(t, vals, "b_walk")
	bStatus := homeStatus("b_walk")
	requirements := filepath.Join(usCloseDir(t, filepath.Join(vals, "a_walk", "closes"), "2027-01-31"), "requirements.yaml")
	previous, err := os.Stat(requirements)
	if err != nil {
		t.Fatal(err)
	}
	e.sweepRunHome("a_walk")
	if complete, err := os.Stat(requirements); err != nil || !complete.ModTime().After(previous.ModTime()) {
		t.Fatalf("the rerun reported Done before writing the close’s requirements: %v", err)
	}
	if s := homeStatus("b_walk"); s != bStatus {
		t.Errorf("b_walk on Home after a_walk's run: %q, before %q", s, bStatus)
	}
	sameFiles(t, "b_walk's files after a_walk's run", bFiles, filesUnder(t, vals, "b_walk"))
	e.open("/valuation/b_walk/results")
	e.wait(`!!document.querySelector('[data-results-table="reserve"]')`)
	b := e.usResults()
	if lines := b.Tables["reserve"].Lines; len(lines) == 0 || lines[0].Name != "b_term" {
		t.Errorf("b_walk's Results: %+v", b.Tables["reserve"])
	}
	usWalkCheck(e, "b_walk's Results")
	e.noErrors("model A's two valuations")

}

// usCloseDir is the folder of the close of date in closes.
func usCloseDir(t *testing.T, closes, date string) string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(closes, date+"*", "balances.run.csv"))
	if len(found) != 1 {
		t.Fatalf("the close %s in %s: %v", date, closes, found)
	}
	return filepath.Dir(found[0])
}

// sameCloseBalances fails on any balance of close b not the same number
// as close a's: every number the close wrote.
func sameCloseBalances(t *testing.T, where, a, b string) {
	t.Helper()
	ra, rb := closeCSV(t, filepath.Join(a, "balances.run.csv")), closeCSV(t, filepath.Join(b, "balances.run.csv"))
	if len(ra) != len(rb) || len(ra) < 2 {
		t.Fatalf("%s: %d balances, the reference %d", where, len(rb), len(ra))
	}
	for i := range ra {
		if len(ra[i]) != len(rb[i]) {
			t.Errorf("%s: balance %d: %q, the reference's %q", where, i, rb[i], ra[i])
			continue
		}
		for j := range ra[i] {
			if ra[i][j] != rb[i][j] && !sameNumber(ra[i][j], rb[i][j]) {
				t.Errorf("%s: balance %d: %q, the reference's %q", where, i, rb[i], ra[i])
				break
			}
		}
	}
}

// usInputsName reports whether a close's inputs name a file ending in
// suffix.
func usInputsName(inputs map[string]string, suffix string) bool {
	for p := range inputs {
		if strings.HasSuffix(filepath.ToSlash(p), suffix) {
			return true
		}
	}
	return false
}

// usSubpages are a US statutory valuation's subpages, by section.
var usSubpages = []struct{ sec, id, title string }{
	{"liabilities", "legacy_products", "Reserve basis"}, {"liabilities", "exclusion_groups", "Exclusion test groups"},
	{"liabilities", "aggregation", "Stochastic reserve aggregation"}, {"liabilities", "amounts", "Amounts by group"},
}

// usPlaced checks the open section or subpage (sec, sub "" for none) of
// valuation v against the server's placement (GET /api/valuation): each
// group's heading and each row's label and small print (a line's words)
// are on the page; with blank, each row's blank's words are said: on a
// two-way choice drawn on its own, as the choice drawn as chosen; else in
// the page's words (a box's placeholder or title among them), each part of
// a blank of several ("Year blank: …. A rate blank: 0") by its meaning.
// Rows drawn only while another input holds a value are passed over while
// it does not. It gives what is missing, by input.
func (e *env) usPlaced(v, sec, sub string, blank bool) map[string]string {
	e.t.Helper()
	var got struct {
		Missing map[string]string
	}
	e.js(`(async () => {
		const res = await fetch("/api/valuation?name=`+v+`", {headers: {"X-Token": new URLSearchParams(location.search).get("t") || ""}});
		const page = await res.json();
		const sec = page.sections.find((s) => s.id === `+jsString(sec)+`);
		const sub = `+jsString(sub)+`;
		const groups = sub ? sec.subs.find((x) => x.id === sub).groups : sec.groups;
		const root = document.querySelector("#valuation-page");
		const said = [root.innerText, ...[...root.querySelectorAll("input, select, [title]")].map((i) => (i.placeholder || "") + " " + (i.title || "") + " " + (i.selectedOptions?.[0]?.textContent || ""))].join(" \n ").toLowerCase();
		const meaning = (b) => String(b).split(/\.\s+/).map((p) => p.replace(/\.$/, "").trim()).filter(Boolean).map((p) => { const i = p.lastIndexOf(": "); return (i >= 0 && /blank$/i.test(p.slice(0, i)) ? p.slice(i + 2) : p).toLowerCase(); });
		const out = {};
		const miss = (r, w) => { out[r.input] = (out[r.input] ? out[r.input] + "; " : "") + w; };
		for (const g of groups) {
			if (g.rows.some((r) => !r.show_when) && g.heading && !root.innerText.includes(g.heading)) miss({input: "group " + g.heading}, "its heading");
			for (const r of g.rows) {
				if (r.show_when || r.kind === "entities") continue;
				// (A subpage's row heading its section, drawn there: Reserve basis.)
				const lead = sub && sec.groups.some((sg) => sg.rows.some((x) => x.input === "sub:" + sub && x.label === r.label));
				const want = lead ? [] : r.kind === "line" ? [r.note] : [r.label, r.small || ""];
				for (const w of want) if (w && !root.innerText.includes(w)) miss(r, w);
				if (!`+map[bool]string{true: "true", false: "false"}[blank]+`) continue;
				const el = document.querySelector('[data-row="' + r.input + '"]');
				const seg = el && el.querySelector(":scope > .seg");
				if (r.input.startsWith("block:us_stat.vm20.index_funds.")) {
					// The empty selection and the explanation play distinct roles on this row.
					const select = el?.querySelector("select");
					const on = seg?.querySelector("input:checked");
					const label = on ? seg.querySelector('label[for="' + on.id + '"]')?.textContent : select?.selectedOptions[0]?.textContent;
					if ((on || select)?.value !== "" || label !== "None") miss(r, "the blank None selection");
					const hint = el?.querySelector(".lbl small");
					const blank = "Products crediting on this index are not valued under VM-20";
					if (r.blank !== blank || !hint?.checkVisibility() || hint.textContent !== "With no column selected, products crediting on this index are not valued under VM-20.") miss(r, "the blank index explanation");
					continue;
				}
				if (!r.blank || r.blank === "read only") continue;
				if (seg) {
					const on = seg.querySelector("input:checked");
					const label = on ? (seg.querySelector('label[for="' + on.id + '"]') || {}).textContent || "" : "";
					if (label.toLowerCase() !== r.blank.toLowerCase()) miss(r, "blank " + JSON.stringify(r.blank) + ", chosen " + JSON.stringify(label));
					continue;
				}
				for (const m of meaning(r.blank)) if (!said.includes(m)) miss(r, "blank " + JSON.stringify(r.blank));
			}
		}
		return {Missing: out}; })()`, &got)
	return got.Missing
}

// usPlacedCheck requires every declared row and blank to be visible.
func (e *env) usPlacedCheck(v, sec, sub, where string, blank bool) {
	e.t.Helper()
	missing := e.usPlaced(v, sec, sub, blank)
	for in, m := range missing {
		e.t.Errorf("%s: not on the page: %s: %s", where, in, m)
	}
}

// TestUSStatSweepBlank is UP4 §2 and §3.2 on model A: a new US statutory
// valuation with every input left blank: every page and subpage saves and
// has every row of the placement table with its label, small print and
// blank's words; Run finishes, not red; Results shows the legacy formula
// reserves, dashes with reasons for VM-20, and one note naming what was
// not calculated, each line linking to its page. Nothing is red, nothing
// marked required.
func TestUSStatSweepBlank(t *testing.T) {
	e := newUSModelA(t, defaultBrowserLifetime)
	e.usNewValuation("", nil, "", "")
	var v string
	e.js(`location.hash.split("/")[2]`, &v)
	for _, s := range usStatSections {
		e.usAt(v, s.id, s.title)
		e.saved()
		var bad bool
		e.js(`!!document.querySelector(".banner.bad, .toast.bad, #valuation-refused")`, &bad)
		if bad {
			t.Errorf("blank %s did not save", s.title)
		}
		usWalkCheck(e, "blank "+s.title)
		e.usPlacedCheck(v, s.id, "", "blank "+s.title, true)
		if s.id == "liabilities" {
			// Main's former usKnownGaps contained this one row.
			e.wait(`document.querySelector('[data-row="` + usPE + `"] select')?.selectedOptions[0]?.textContent === "No margins: each product's own assumptions"`)
		}
		for _, sub := range usSubpages {
			if sub.sec != s.id {
				continue
			}
			e.usAt(v, s.id+"/"+sub.id, sub.title)
			e.saved()
			usWalkCheck(e, "blank "+sub.title)
			e.usPlacedCheck(v, s.id, sub.id, "blank "+sub.title, true)
		}
	}
	e.noErrors("a blank valuation's pages")

	// Run from Home: it finishes, not red.
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="` + v + `"] [data-run-valuation]')`)
	e.clickSel(`[data-valuation="` + v + `"] [data-run-valuation]`)
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]')`)
	var end struct {
		Text string
		Red  bool
	}
	e.js(`(() => ({Text: document.querySelector('#runpanel [data-state="done"]').textContent, Red: !!document.querySelector("#runpanel .rpbad")}))()`, &end)
	if end.Red {
		t.Errorf("the blank valuation's run: %+v", end)
	}
	t.Logf("the blank valuation's run: %q", end.Text)
	usWalkCheck(e, "Home after a blank valuation's run")
	// Results: the legacy formula reserves, VM-20 dashes with reasons, one
	// note naming what was not calculated, each line linking to its page.
	e.open("/valuation/" + v + "/results")
	e.afterRun(`!!document.querySelector('[data-results-table="reserve"]')`)
	e.wait(`!!document.querySelector('[data-results-table="reserve"]')`)
	r := e.usResults()
	tables := e.usTables()
	legacy := 0
	for _, tb := range tables {
		for _, l := range tb.Lines {
			switch {
			case tb.ID == "reserve" && l.Kind == "block":
				if l.Cells[0].Value != "" {
					legacy++
				}
				if c := l.Cells[1]; c.Value != "" {
					t.Errorf("%s's VM-20 reserve with every input blank: %+v", l.Name, c)
				}
			case tb.ID == "groups" && l.Kind != "total":
				for _, c := range l.Cells {
					if c.Value != "" || !c.Reason {
						t.Errorf("a VM-20 cell of %s with every input blank: %+v", l.Name, c)
					}
				}
			}
		}
	}
	if legacy == 0 {
		t.Errorf("the blank valuation's Results show no legacy formula reserve")
	}
	var notes int
	e.js(`new Set([...document.querySelectorAll("[data-requirement]")].map((p) => p.parentElement)).size`, &notes)
	if notes != 1 || len(r.Notes) == 0 {
		t.Errorf("the blank valuation's Results: %d notes, lines %q", notes, r.Notes)
	}
	for i, l := range r.Links {
		if !strings.HasPrefix(l, "#/valuation/"+v+"/") {
			t.Errorf("the note's line %q links to %q", r.Notes[i], l)
		}
	}
	t.Logf("not calculated: %q %q", r.Notes, r.Links)
	if !slices.ContainsFunc(r.Notes, func(n string) bool { return strings.HasPrefix(n, "Moody's monthly average yields is blank") }) ||
		!slices.Contains(r.Links, "#/valuation/"+v+"/liabilities") {
		t.Errorf("the note does not name the Moody's series, linking to Liabilities: %q %q", r.Notes, r.Links)
	}
	for _, label := range []string{"Exclusion test scenarios", "Deterministic reserve scenario", "Stochastic scenarios"} {
		index := slices.IndexFunc(r.Notes, func(n string) bool { return strings.HasPrefix(n, label+" is blank") })
		if index < 0 || r.Links[index] != "#/valuation/"+v+"/scenarios" {
			t.Errorf("missing Results note or link for %s: %q %q", label, r.Notes, r.Links)
		}
	}
	for _, line := range r.Tables["groups"].Lines {
		if line.Kind != "total" && (len(line.Cells) < 3 || line.Cells[2].Text != "No scenario file") {
			t.Errorf("the stochastic reserve should say No scenario file: %+v", line)
		}
	}

	usWalkCheck(e, "the blank valuation's Results")
	e.upShot("us_results_blank")
	e.open("/valuation/" + v + "/reinvestment")
	e.wait(`!!document.querySelector('[data-row="close_table:replace.defaults.long_term_spread_table"]')`)
	var blanks int
	e.js(`document.getElementById("valuation-page").innerText.split("Each block's own spreads; the default cost's spread part is zero").length - 1`, &blanks)
	if blanks != 2 {
		t.Errorf("the two blank spread fields say their full meaning %d times", blanks)
	}
	e.upShot("us_reinvestment_blank")
	usHeldSpreads(e, v)
	e.noErrors("a blank valuation's Results")
}

// usTable is a Results table as drawn, with its id: a valuation of
// several entities draws each table once per entity.
type usTable struct {
	ID string
	usResultsTable
}

// usTables are the open Results page's tables in their order.
func (e *env) usTables() []usTable {
	e.t.Helper()
	var out []usTable
	e.js(`[...document.querySelectorAll("[data-results-table]")].map((t) => { const g = t.closest(".kgroup");
		return {ID: t.dataset.resultsTable, Heading: (g.querySelector(".gh") || {}).textContent || "",
			Columns: [...t.querySelectorAll("thead th")].slice(1).map((x) => x.textContent),
			Line: (g.querySelector("[data-results-line]") || {}).textContent || "",
			Lines: [...t.querySelectorAll("tbody tr")].map((tr) => ({Name: tr.dataset.name || "", Kind: tr.dataset.line || "", Label: (tr.querySelector(".kr-label") || {}).textContent || "",
				Cells: [...tr.querySelectorAll("td")].slice(1).map((td) => ({Text: td.textContent, Value: td.dataset.value || "", Reason: td.classList.contains("kr-reason"), Shade: td.hasAttribute("data-sets")}))}))}; })`, &out)
	return out
}

// TestUSStatSweepAllProducts is UP4 §1.B: testdata/reporting/
// us_stat_all_products from nothing (its valuation and its file taken
// out), with nothing entered beyond what the run needs (the Moody's series
// and starting rates, the scenario files): every section and subpage
// opens; the run finishes; Covered business, opened again, counts every
// block's records; Results shows a reserve for every block.
// uf4SaveIndexMarket exercises both close inputs on the all-products walk.
func (e *env) uf4SaveIndexMarket(valuation string) {
	e.t.Helper()
	const fund = `[data-row="block:us_stat.vm20.index_funds.SP500"] select`
	const risk = `[data-row="close_option_pricing:risk_free"] input`
	const vol = `[data-row="close_option_pricing:indices.SP500"] input[data-cell="volatility"]`
	const yield = `[data-row="close_option_pricing:indices.SP500"] input[data-cell="dividend_yield"]`
	e.wait(`!!document.querySelector('` + fund + ` option[value="Large Cap"]') && !!document.querySelector('` + vol + `')`)
	_, groups := e.usScenarioRows()
	if !slices.Contains(groups, "Indices") || !slices.Contains(groups, "Option pricing at 2026-01-31") {
		e.t.Fatalf("Scenarios and rates groups: %v", groups)
	}
	e.js(`(() => { const s = document.querySelector('`+fund+`'); s.value = "Large Cap"; s.dispatchEvent(new Event("change", {bubbles: true})); return true; })()`, nil)
	e.typeIn(risk, "0.035")
	e.typeIn(vol, "0.18")
	e.typeIn(yield, "0.01")
	e.saved()
	e.usAt(valuation, "scenarios", "Scenarios and rates")
	e.wait(`document.querySelector('` + fund + `')?.value === "Large Cap" &&
		document.querySelector('` + risk + `')?.value === "0.035" &&
		document.querySelector('` + vol + `')?.value === "0.18" &&
		document.querySelector('` + yield + `')?.value === "0.01"`)
	usWalkCheck(e, "named IUL Scenarios and rates")
}

func TestUSStatSweepAllProducts(t *testing.T) {
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", usWalkRun("us_stat_all_products"), func(td string) {
		dir := filepath.Join(td, "reporting", "us_stat_all_products")
		os.Remove(filepath.Join(dir, "valuation.yaml"))
		os.RemoveAll(filepath.Join(dir, "closes"))
		proj := filepath.Join(dir, "projection.yaml")
		usDropValuations(t, proj)
		raw, err := os.ReadFile(proj)
		if err != nil {
			t.Fatal(err)
		}
		configured := strings.NewReplacer(
			"run: 1}", "index: uf4/index.yaml, run: 1}",
			"assumptions: ../../us_stat/fixture_iul_assumptions.yaml", "assumptions: uf4/iul_named.yaml",
		).Replace(string(raw))
		if err := os.WriteFile(proj, []byte(configured), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	model := filepath.Join(e.td, "reporting", "us_stat_all_products")
	e.usNewValuation("all", nil, "", "")
	const v = "all"
	for _, s := range usStatSections {
		e.usAt(v, s.id, s.title)
		usWalkCheck(e, "all products: "+s.title)
		e.usPlacedCheck(v, s.id, "", "all products: "+s.title, false)
		for _, sub := range usSubpages {
			if sub.sec == s.id {
				e.usAt(v, s.id+"/"+sub.id, sub.title)
				if sub.id == "legacy_products" {
					usHeldOwnLabels(e)
				}
				usWalkCheck(e, "all products: "+sub.title)
				e.usPlacedCheck(v, s.id, sub.id, "all products: "+sub.title, false)
			}
		}
	}
	// Use the stock all-products fixture's valuation horizon and inputs
	// when building the equivalent close through the browser.
	reference := filepath.Join(model, "..", "us_stat_two_entities")
	const closeDate = "2026-01-31"
	e.usAt(v, "methodology", "Methodology")
	e.typeIn(`[data-row="file:horizon_years"] input`, "3")
	e.saved()
	e.usAt(v, "liabilities", "Liabilities")
	e.wait(`!!document.querySelector('[data-row="` + usPE + `"] select')`)
	e.usDrawerTable(usSeries, filepath.Join(model, "..", "..", "us_stat", "moodys_june30.csv"))
	for cell, val := range map[string]string{"year": "2020", "le10": "0.035", "10to20": "0.035", "gt20": "0.0325"} {
		e.typeIn(`[data-row="`+usSeed+`"] input[data-cell="`+cell+`"]`, val)
	}
	e.saved()
	for _, table := range usWalkTables {
		e.usAt(v, table.section, table.title)
		e.usDrawerTable(table.row, filepath.Join(reference, "naic", closeDate, table.file))
		e.saved()
	}
	e.usAt(v, "scenarios", "Scenarios and rates")
	e.wait(`!!document.querySelector('[data-row="close_option_pricing:indices.SP500"]')`)
	e.usPlacedCheck(v, "scenarios", "", "named IUL Scenarios and rates before inputs", true)
	e.usScenarios(v, reference, closeDate)
	e.uf4SaveIndexMarket(v)
	e.usRun(v)
	usWalkCheck(e, "all products: Results")
	e.wait(`!document.getElementById("valuation-page").innerText.includes("the net premium reserve for indexed universal life uses the floor with no option cost")`)

	var blocks []string
	raw, _ := os.ReadFile(filepath.Join(model, "blocks.yaml"))
	for _, m := range regexp.MustCompile(`\{name: (\w+),`).FindAllStringSubmatch(string(raw), -1) {
		blocks = append(blocks, m[1])
	}
	if len(blocks) < 5 {
		t.Fatalf("the model's blocks: %v", blocks)
	}
	got := map[string]string{}
	for _, tb := range e.usTables() {
		if tb.ID != "reserve" {
			continue
		}
		for _, l := range tb.Lines {
			if l.Kind == "block" {
				got[l.Name] = l.Cells[2].Value
			}
		}
	}
	for _, b := range blocks {
		if got[b] == "" {
			t.Errorf("all products' Results: no statutory reserve for block %s: %v", b, got)
		}
	}
	// Covered business, opened again after the run: every block's records
	// counted.
	e.open("/home")
	e.usAtAfterRun(v, "covered", "Covered business")
	e.wait(`!!document.querySelector('[data-counts="co"]')`)
	c := e.counts("co")
	if c.Why != "" || len(c.Lines) != len(blocks)+1 {
		t.Errorf("all products' counts: why %q, lines %q, the model's blocks %v", c.Why, c.Lines, blocks)
	}
	for i, l := range c.Lines {
		if !slices.ContainsFunc(c.Values[i], func(x string) bool { return x != "" }) {
			t.Errorf("all products' counts: no record counted for %q", l)
		}
	}
	usWalkCheck(e, "all products: Covered business, run")
	e.noErrors("all products")
}

// usAfterFirstRun is the walk's look at every page and subpage of
// valuation v after its first run (§3.2 and §4.1): each has every row of
// the placement table with its label and small print and keeps the
// series' rules, each is captured (UP_SHOTS), named after its mockup where
// it has one. Covered business is opened again after the run, so its
// counts are the close's (the open questions list UP2a item 1).
func usAfterFirstRun(e *env, v string) {
	e.t.Helper()
	shots := map[string]string{"covered": "us_covered", "methodology": "us_methodology", "liabilities": "us_liabilities", "assets": "us_assets",
		"reinvestment": "us_reinvestment", "scenarios": "us_scenarios", "liabilities/legacy_products": "us_reserve_basis",
		"liabilities/exclusion_groups": "us_test_groups", "liabilities/aggregation": "us_aggregation", "liabilities/amounts": "us_amounts"}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="` + v + `"] [data-headline]')`)
	usWalkCheck(e, "Home after "+v+"'s run")
	e.groupsShot("us_home")
	for _, s := range usStatSections {
		e.usAt(v, s.id, s.title)
		if s.id == "covered" {
			e.wait(`!document.querySelector("[data-counts-why]") && !!document.querySelector('[data-counts] td.kr-number[data-value]')`)
		}
		usWalkCheck(e, v+" after its run: "+s.title)
		e.usPlacedCheck(v, s.id, "", v+" after its run: "+s.title, false)
		e.groupsShot(shots[s.id])
		for _, sub := range usSubpages {
			if sub.sec != s.id {
				continue
			}
			e.usAt(v, s.id+"/"+sub.id, sub.title)
			usWalkCheck(e, v+" after its run: "+sub.title)
			e.usPlacedCheck(v, s.id, sub.id, v+" after its run: "+sub.title, false)
			e.groupsShot(shots[s.id+"/"+sub.id])
		}
	}
	// The tables' pages, within the valuation's page.
	for _, tp := range []struct{ sec, title, input, shot string }{
		{"liabilities", "Liabilities", usSeries, "us_moodys_table"}, {"assets", "Assets", usTableA, "us_table_a"},
		{"reinvestment", "Reinvestment", usTableFG, "us_tables_f_g"}, {"reinvestment", "Reinvestment", usTableHI, "us_tables_h_i"},
	} {
		e.usAt(v, tp.sec, tp.title)
		e.wait(`!!document.querySelector('[data-row="` + tp.input + `"] a.chev')`)
		e.clickSel(`[data-row="` + tp.input + `"] a.chev`)
		e.wait(`location.hash.includes("/table:") && !!document.querySelector("[data-table-page-of]")`)
		usWalkCheck(e, v+" after its run: "+tp.shot)
		e.groupsShot(tp.shot)
	}
	// The prudent estimate picked on Liabilities: its sensitivity's page,
	// and the product page its mortality grading is set on (UP1b).
	e.usAt(v, "liabilities", "Liabilities")
	e.wait(`!!document.querySelector('[data-row="` + usPE + `"] [data-sensitivity-open]')`)
	e.clickSel(`[data-row="` + usPE + `"] [data-sensitivity-open]`)
	e.wait(`location.hash === "#/sensitivity/prudent_estimate" && !!document.querySelector("#main h1, #page-title")`)
	e.ruleCheck("the prudent estimate's sensitivity")
	e.groupsShot("us_pe_sensitivity")
	e.open(sensRoute("prudent_estimate", "a_term", "mortality"))
	e.wait(`!!document.querySelector("#main .kgroup")`)
	e.groupsShot("us_pe_mortality")
	e.noErrors(v + "'s pages after its run")
}

// usHeldOwnLabels holds the open questions list UP4 item 3 on the open Reserve basis
// subpage of us_stat_all_products: two products' reserve bases are said
// in their own files' labels, which hold "NPR". Logged while they are;
// once no product's line holds the word, this fails, to be taken out.
func usHeldOwnLabels(e *env) {
	e.t.Helper()
	e.wait(`document.querySelectorAll("#valuation-page [data-product]").length > 0`)
	var n int
	e.js(`[...document.querySelectorAll("#valuation-page [data-product]")].filter((x) => /\bNPR\b/.test(x.textContent)).length`, &n)
	if n > 0 {
		e.t.Logf("known (the open questions list UP4 item 3): %d products' reserve bases said in their files' own labels, holding \"NPR\"", n)
	} else {
		e.t.Errorf("no product's reserve basis holds \"NPR\" now: take out the known gap (the open questions list UP4 item 3) and usWalkCheck's own-label exception")
	}
}

// usPost saves values on valuation v as its page saves them
// (POST /api/valuation).
func (e *env) usPost(v string, values map[string]any) {
	e.t.Helper()
	body, _ := json.Marshal(map[string]any{"values": values})
	var code int
	e.js(`(async () => (await fetch("/api/valuation?name=`+v+`", {method: "POST", headers: {"Content-Type": "application/json", "X-Token": new URLSearchParams(location.search).get("t") || ""}, body: `+jsString(string(body))+`})).status)()`, &code)
	if code != 200 {
		e.t.Fatalf("saving %v on %s: %d", values, v, code)
	}
}

// usHeldSpreads checks the open questions list UP4 item 4 (fixed) on model A's
// valuation v (its current close 2026-01-31, no table yet): Tables H and
// I saved first, then Tables F and G, each as the page saves it. Both are
// kept in the reinvestment spreads of the close's asset rules
// (spreads.table and spreads.long_term_table) and Reinvestment shows both.
func usHeldSpreads(e *env, v string) {
	e.t.Helper()
	model := filepath.Join(e.td, "reporting", "us_stat_two_entities")
	naic := filepath.Join(model, "naic", "2026-01-31")
	e.usPost(v, map[string]any{usTableHI: filepath.Join(naic, "tables_h_i.csv")})
	e.usPost(v, map[string]any{usTableFG: filepath.Join(naic, "tables_f_g.csv")})
	raw, err := os.ReadFile(filepath.Join(model, "valuations", v, "asset_rules", "2026-01-31.yaml"))
	if err != nil {
		e.t.Fatalf("the close's asset rules after the two saves: %v", err)
	}
	var rules struct {
		Replace struct {
			Defaults map[string]any `yaml:"defaults"`
			Spreads  map[string]any `yaml:"spreads"`
		} `yaml:"replace"`
	}
	if err := yaml.Unmarshal(raw, &rules); err != nil {
		e.t.Fatal(err)
	}
	if rules.Replace.Defaults["long_term_spread_table"] == nil || rules.Replace.Spreads["table"] == nil {
		e.t.Fatalf("the two saves did not take:\n%s", raw)
	}
	e.open("/home")
	e.usAt(v, "reinvestment", "Reinvestment")
	e.wait(`!!document.querySelector('[data-row="` + usTableHI + `"] input')`)
	if r := e.up2dRow(usTableHI); r.Field != "#tables_h_i" {
		e.t.Errorf("Reinvestment after the two saves shows Tables H and I as %+v", r)
	}
	if rules.Replace.Spreads["long_term_table"] == nil || rules.Replace.Spreads["long_term_table"] != rules.Replace.Defaults["long_term_spread_table"] {
		e.t.Errorf("Tables H and I saved before F and G are not in the reinvestment spreads, though Reinvestment shows them:\n%s", raw)
	}
}
