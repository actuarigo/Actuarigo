//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// The sets' table and the valuation's file (ACT-434; the tests of the names
// refused on the page are from the 0.4.0 branch's fix of the same fault).
const (
	blockSets = `[data-table="block:us_stat.vm20.subgroups.blocks"]`
	usTwoFile = "reporting/us_stat_two_entities/a/valuation.yaml"

	setsKey  = "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n"
	groupKey = "    exclusion_groups:\n      - {name: ulsg_wl, blocks: [a_ulsg, a_wl]}\n    elections: {run_set: false}\n"
)

func setName(set string) string { return blockSets + ` tr[data-row="` + set + `"] input.ctext` }

// blockSetsEnv is the two-entity US statutory fixture at a 3-year horizon,
// its VM-20 sets and groups vm20 (the file's text).
func blockSetsEnv(t *testing.T, vm20 string) *env {
	return newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", "projection: reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		file := filepath.Join(td, usTwoFile)
		raw, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(raw), setsKey) || !strings.Contains(string(raw), "horizon_years: 60") {
			t.Fatalf("the fixture moved: %v", err)
		}
		os.WriteFile(file, []byte(strings.Replace(strings.Replace(string(raw), "horizon_years: 60", "horizon_years: 3", 1), setsKey, vm20, 1)), 0o644)
	})
}

// setLines are the sets on the page, each its name and the blocks ticked.
func (e *env) setLines() string {
	e.t.Helper()
	var s string
	e.js(`[...document.querySelectorAll('`+blockSets+` tbody tr[data-row]')].map((r) => r.querySelector("input.ctext").value + ": " + [...r.querySelectorAll("[data-block]")].filter((b) => b.querySelector("input").checked).map((b) => b.dataset.block).join(" ")).join("; ")`, &s)
	return s
}

// stochasticReserves are the close's stochastic reserve by group, once run.
func (e *env) stochasticReserves() string {
	e.t.Helper()
	groupsRun(e)
	dir := groupsClose(e.t, e.td)
	var out []string
	for _, g := range groupsInReserves(e.t, dir) {
		for _, s := range groupsNode(e.t, dir, "us_stat/vm20.sr_max/unit="+g).Scalars {
			out = append(out, fmt.Sprintf("%s: %.2f", g, s.Value))
		}
	}
	return strings.Join(out, "; ")
}

// ACT-434 A: a set added, given a name another set has: refused in words,
// the file byte for byte as it was after Save, the close's reserves the
// same. (Before, the page said Saved, the file lost its sets, and ulsg_wl's
// stochastic reserve fell from 354,100.36 to 345,252.54.)
func TestAddedSetNameInUse(t *testing.T) {
	e := blockSetsEnv(t, groupKey+setsKey)
	before := e.readFile(usTwoFile)
	e.open("/valuation/a_stat/liabilities/aggregation")
	e.wait(`!!document.querySelector('` + setName("ulsg_and_wl") + `')`)
	was := e.stochasticReserves()
	if !strings.Contains(was, "ulsg_wl: 354100.36") {
		t.Errorf("the reserves before: %s", was)
	}
	e.clickSel("#add-set")
	e.typeIn(blockSets+` tbody tr[data-row]:nth-child(2) input.ctext`, "ulsg_and_wl")
	var said string
	e.js(`document.querySelector('`+blockSets+` tbody tr[data-row]:nth-child(2) td small')?.textContent || ""`, &said)
	if said != "ulsg_and_wl is already in use. Type another name." {
		t.Errorf("the name refused says %q", said)
	}
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if after := e.readFile(usTwoFile); after != before {
		t.Errorf("the file after Save:\n%s", after)
	}
	if now := e.stochasticReserves(); now != was {
		t.Errorf("the reserves %s, before %s", now, was)
	}
	e.noErrors("a set added under a name in use")
}

// ACT-434 B: a set renamed to another's name is refused in words, both sets
// kept, on the page and in the file. A set added has a name of its own, and
// keeps the blocks ticked before it is named.
func TestBlockSetNames(t *testing.T) {
	e := blockSetsEnv(t, setsKey+"      - {name: term_only, blocks: [a_term]}\n")
	before := e.readFile(usTwoFile)
	at := func(step, want string) {
		t.Helper()
		if got := e.setLines(); got != want {
			t.Errorf("%s: %q, want %q", step, got, want)
		}
	}
	e.open("/valuation/a_stat/liabilities/aggregation")
	e.wait(`!!document.querySelector('` + setName("term_only") + `')`)
	e.typeIn(setName("term_only"), "ulsg_and_wl")
	at("another set's name", "ulsg_and_wl: a_ulsg a_wl; term_only: a_term")
	var said string
	e.js(`document.querySelector('`+blockSets+` tr[data-row="term_only"] td small')?.textContent || ""`, &said)
	if said != "ulsg_and_wl is already in use. Type another name." {
		t.Errorf("the name refused says %q", said)
	}
	e.save()
	if after := e.readFile(usTwoFile); after != before {
		t.Errorf("the file after Save:\n%s", after)
	}
	e.typeIn(setName("term_only"), "")
	at("the name cleared", "ulsg_and_wl: a_ulsg a_wl; term_only: a_term")
	e.typeIn(setName("term_only"), "terms")
	at("renamed", "ulsg_and_wl: a_ulsg a_wl; terms: a_term")
	e.typeIn(setName("ulsg_and_wl"), "term_only")
	at("a name left free taken", "term_only: a_ulsg a_wl; terms: a_term")
	e.clickSel("#add-set")
	at("added", "term_only: a_ulsg a_wl; terms: a_term; set: ")
	e.clickSel(blockSets + ` tr[data-row="set"] [data-block="a_wl"] input`)
	at("a block moved before it is named", "term_only: a_ulsg; terms: a_term; set: a_wl")
	e.typeIn(setName("set"), "wl_only")
	e.clickSel("#add-set")
	at("another added", "term_only: a_ulsg; terms: a_term; wl_only: a_wl; set: ")
	e.clickSel(blockSets + ` [data-row-menu="set"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu="row-menu"]')`)
	e.click(`.kmenu[data-menu="row-menu"]`, "Remove")
	const last = "term_only: a_ulsg; terms: a_term; wl_only: a_wl"
	at("and removed", last)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/home")
	e.open("/valuation/a_stat/liabilities/aggregation")
	e.wait(`!!document.querySelector('` + setName("wl_only") + `')`)
	got := map[string]bool{}
	for _, l := range strings.Split(e.setLines(), "; ") {
		got[l] = true
	}
	for _, l := range strings.Split(last, "; ") {
		if !got[l] || len(got) != 3 {
			t.Errorf("saved and opened again: %v, want %s", got, last)
		}
	}
	e.noErrors("block sets")
}

// Two sets' names swapped through a third, saved and opened again: each
// name has the other's blocks. A rename refused, a block ticked, saved: the
// set keeps its name with the tick, and the refusal is no longer said. A set
// with no block ticked says it is not saved.
func TestBlockSetsSwappedAndTicked(t *testing.T) {
	e := blockSetsEnv(t, "    subgroups:\n      - {name: one, blocks: [a_ulsg]}\n      - {name: two, blocks: [a_wl]}\n")
	saved := func(step, want string) {
		t.Helper()
		e.save()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
		var doc struct {
			US map[string]struct {
				Sets []struct {
					Name   string
					Blocks []string
				} `yaml:"subgroups"`
			} `yaml:"us_stat"`
		}
		if err := yaml.Unmarshal([]byte(e.readFile(usTwoFile)), &doc); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range doc.US["vm20"].Sets {
			got = append(got, s.Name+": "+strings.Join(s.Blocks, " "))
		}
		slices.Sort(got)
		if g := strings.Join(got, "; "); g != want {
			t.Errorf("%s, the file: %q, want %q", step, g, want)
		}
		e.open("/home")
		e.open("/valuation/a_stat/liabilities/aggregation")
		e.wait(`!!document.querySelector('` + setName("one") + `')`)
	}
	small := func(set string) (s string) {
		e.js(`document.querySelector('`+blockSets+` tr[data-row="`+set+`"] td small')?.textContent || ""`, &s)
		return s
	}
	e.open("/valuation/a_stat/liabilities/aggregation")
	e.wait(`!!document.querySelector('` + setName("one") + `')`)
	e.typeIn(setName("one"), "tmp")
	e.typeIn(setName("two"), "one")
	e.typeIn(setName("tmp"), "two")
	saved("swapped", "one: a_wl; two: a_ulsg")

	e.typeIn(setName("two"), "one")
	if s := small("two"); s != "one is already in use. Type another name." {
		t.Errorf("refused: %q", s)
	}
	e.clickSel(blockSets + ` tr[data-row="two"] [data-block="a_term"] input`)
	if s := small("two"); s != "" {
		t.Errorf("after a tick the row still says %q", s)
	}
	saved("refused, then ticked", "one: a_wl; two: a_ulsg a_term")

	e.clickSel("#add-set")
	if s := small("set"); s != "No block ticked, so it is not saved." {
		t.Errorf("a set with no block says %q", s)
	}
	e.noErrors("block sets swapped")
}

// ACT-434 C: Combine groups… refuses a name in use, saying so, and leaves
// the group that has it, the file and the close's reserves as they are.
func TestCombineGroupsNameInUse(t *testing.T) {
	e := blockSetsEnv(t, groupKey)
	before := e.readFile(usTwoFile)
	e.open("/valuation/a_stat/liabilities/exclusion_groups")
	e.wait(`!!document.querySelector("#combine-groups")`)
	was := e.stochasticReserves()
	combine := func(name string) (said string) {
		t.Helper()
		e.clickSel("#combine-groups")
		e.wait(`!!document.querySelector("dialog [data-combine-name]")`)
		e.typeIn("dialog [data-combine-name]", name)
		e.clickSel(`dialog input[data-block="a_term"]`)
		e.click("dialog", "Combine")
		e.js(`document.querySelector("dialog [data-name-taken]")?.textContent || ""`, &said)
		e.click("dialog", "Cancel")
		e.wait(`!document.querySelector("dialog[open]")`)
		return said
	}
	// The named group, and a blank one's own name.
	for _, name := range []string{"ulsg_wl", "a_term/term"} {
		if said := combine(name); said != name+" is already in use. Type another name." {
			t.Errorf("%s says %q", name, said)
		}
	}
	// Taken apart and not saved, the group's name is still the file's, with
	// its elections: another group does not take it until the save.
	e.menuPick(groupsTable+` [data-row-menu="ulsg_wl"]`, "Take apart")
	if said := combine("ulsg_wl"); said != "ulsg_wl is already in use. Type another name." {
		t.Errorf("a group taken apart: its name says %q", said)
	}
	e.open("/home")
	e.wait(`!!document.querySelector("dialog")`)
	e.js(`[...document.querySelectorAll("dialog button")].find((b) => /Leave|Discard/.test(b.textContent)).click(), true`, nil)
	e.wait(`!document.querySelector("dialog")`)
	e.open("/valuation/a_stat/liabilities/exclusion_groups")
	e.wait(`!!document.querySelector("#combine-groups")`)
	if got := strings.Join(e.groupsRows(), " "); got != "ulsg_wl a_term/term" {
		t.Errorf("the groups after a name refused: %q", got)
	}
	e.save()
	if after := e.readFile(usTwoFile); after != before {
		t.Errorf("the file after Save:\n%s", after)
	}
	if now := e.stochasticReserves(); now != was {
		t.Errorf("the reserves %s, before %s", now, was)
	}
	e.noErrors("combine groups")
}

// ACT-434, the server's guard from the page: a set added on a page opened
// before the file got a set of the name is refused at Save in words, the
// file left as it is and the page's edit kept.
func TestSetNameTakenSinceOpened(t *testing.T) {
	e := blockSetsEnv(t, "    subgroups:\n      - {name: term_only, blocks: [a_term]}\n")
	e.open("/valuation/a_stat/liabilities/aggregation")
	e.wait(`!!document.querySelector('` + setName("term_only") + `')`)
	e.clickSel("#add-set")
	e.typeIn(setName("set"), "ulsg_and_wl")
	e.clickSel(blockSets + ` tr[data-row="ulsg_and_wl"] [data-block="a_wl"] input`)
	other := strings.Replace(e.readFile(usTwoFile), "    subgroups:\n", setsKey, 1)
	os.WriteFile(filepath.Join(e.td, usTwoFile), []byte(other), 0o644)
	e.save()
	if said := e.banners(); !strings.Contains(said, "ulsg_and_wl is already in use. Type another name.") {
		t.Errorf("Save says %q", said)
	}
	if after := e.readFile(usTwoFile); after != other {
		t.Errorf("the file after a refused Save:\n%s", after)
	}
	if got := e.setLines(); got != "term_only: a_term; ulsg_and_wl: a_wl" {
		t.Errorf("the page after a refused Save: %q", got)
	}
}
