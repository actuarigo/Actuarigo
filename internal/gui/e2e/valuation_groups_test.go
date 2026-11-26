//go:build e2e

package e2e

import (
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// groupsClose is the a_stat close's folder after a run (its results and
// vm20_reserves.csv).
func groupsClose(t *testing.T, td string) string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(td, "reporting", "us_stat_two_entities", "a", "closes", "*", "vm20_reserves.csv"))
	if len(found) != 1 {
		t.Fatalf("the close's VM-20 reserves: %v", found)
	}
	return filepath.Dir(found[0])
}

// groupsNode is a node of the close's results.
func groupsNode(t *testing.T, dir, node string) *rungraph.NodeOutput {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(dir, period.ResultsFolder), node)
	if err != nil {
		t.Fatalf("%s: %v", node, err)
	}
	return o
}

// groupsInReserves are the groups vm20_reserves.csv's records are in.
func groupsInReserves(t *testing.T, dir string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "vm20_reserves.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	for _, ln := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(ln, "#") {
			body = append(body, ln)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(strings.Join(body, "\n"))).ReadAll()
	if err != nil || len(rows) < 2 {
		t.Fatalf("vm20_reserves.csv: %v", err)
	}
	col := slices.Index(rows[0], "group")
	var out []string
	for _, r := range rows[1:] {
		if !slices.Contains(out, r[col]) {
			out = append(out, r[col])
		}
	}
	slices.Sort(out)
	return out
}

// groupsRun runs a_stat's close from its Results page and waits for it.
func groupsRun(e *env) {
	e.t.Helper()
	e.js(`document.querySelectorAll('#runpanel [data-state="done"]').forEach((x) => x.removeAttribute("data-state")), true`, nil)
	e.js(`(async () => { const { api } = await import("./api.js"); await api.runValuation("a_stat"); (await import("./shell.js")).runPanel.follow(); return true; })()`, nil)
	// A close run takes longer than e.wait's 20 s under a loaded suite:
	// up to three minutes.
	var done bool
	e.js(`(async () => { for (let i = 0; i < 1800; i++) { if (document.querySelector('#runpanel [data-state="done"]')) return true; await new Promise((r) => setTimeout(r, 100)); } return false; })()`, &done)
	if !done {
		e.t.Fatal("the close's run did not finish in three minutes")
	}
}

// minimumOf is a group's VM-20 minimum reserve in the close.
func minimumOf(t *testing.T, dir, group string) float64 {
	t.Helper()
	for _, s := range groupsNode(t, dir, "us_stat/vm20.minimum").Scalars {
		if s.Owner == group {
			return s.Value
		}
	}
	t.Fatalf("no minimum reserve for %s", group)
	return 0
}

// groupsShot is upShot with the run panel's bar out of the picture.
func (e *env) groupsShot(name string) {
	e.js(`(() => { const p = document.getElementById("runpanel"); if (p) p.style.visibility = "hidden"; return true; })()`, nil)
	e.upShot(name)
	e.js(`(() => { const p = document.getElementById("runpanel"); if (p) p.style.visibility = ""; return true; })()`, nil)
}

// groupsTableRows are the groups' table's lines.
const groupsTable = `[data-table="block:us_stat.vm20.exclusion_groups.blocks"]`

func (e *env) groupsRows() []string {
	var out []string
	e.js(`[...document.querySelectorAll('`+groupsTable+` tbody tr[data-row]')].map((r) => r.dataset.row)`, &out)
	return out
}

// UP2c §4 on the two-entity fixture (entity a's valuation at a 3-year
// horizon, so each run is short): the groups' table lists the fixture's
// groups; a test certified for one group is saved alone and the close
// says that group certified; two blocks combined are one group in the
// close and taken apart again; the fixture's aggregation set removed;
// the stochastic exclusion ratio test not run (each group not certified
// has its stochastic reserve calculated); an amount for a group raises its
// stochastic reserve by it.
func TestUSStatGroupsPages(t *testing.T) {
	file := ""
	e := newModelEnvWithTimeout(t, valuationSweepBrowserLifetime, "e2e_run.yaml", "projection: reporting/us_stat_two_entities/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		file = filepath.Join(td, "reporting", "us_stat_two_entities", "a", "valuation.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(strings.Replace(string(raw), "horizon_years: 60", "horizon_years: 3", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	openGroups := func() {
		e.open("/valuation/a_stat/liabilities/exclusion_groups")
		e.wait(`document.getElementById("page-title").textContent === "Exclusion test groups" && !!document.querySelector('` + groupsTable + `')`)
	}
	openGroups()
	if got := e.groupsRows(); !slices.Equal(got, []string{"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"}) {
		t.Fatalf("the groups' table: %v", got)
	}
	var introduction string
	e.js(`document.querySelector("#valuation-page > [data-subtitle]:first-child")?.textContent || ""`, &introduction)
	if want := "Nothing needs entering here. Left alone, each reserving category in each block is tested on its own and both tests run."; introduction != want {
		t.Errorf("the line beneath the subpage's title is %q, want %q", introduction, want)
	}
	foot := "A group that passes a test, or is certified as passing it, has no reserve of that kind calculated. A group that fails has the deterministic or stochastic reserve calculated."
	var said string
	e.js(`document.querySelector("[data-sub-foot]")?.textContent || ""`, &said)
	if said != foot {
		t.Errorf("the line beneath the groups: %q", said)
	}
	var cells []string
	e.js(`[...document.querySelectorAll('`+groupsTable+` tbody tr[data-row]')].map((r) => [...r.querySelectorAll("td")].slice(0, 2).map((c) => c.textContent.trim()).join(" | ") + " | " + [...r.querySelectorAll("[data-fixed]")].map((c) => c.textContent).join(", "))`, &cells)
	if want := []string{"a_term | a_term · Term | Not available for term, None", "a_ulsg | a_ulsg · ULSG | ", "a_wl | a_wl · All Other | None"}; !slices.Equal(cells, want) {
		t.Errorf("the groups' lines: %q, want %q", cells, want)
	}
	valuationRuleCheck(e, "exclusion test groups")
	e.groupsShot("us_test_groups")

	// §4.1: certify one test for one group, save: the file holds it and
	// nothing else; the close says the group certified.
	before, _ := os.ReadFile(file)
	e.clickSel(groupsTable + ` tr[data-row="a_wl/all_other"] [data-seg="Stochastic exclusion ratio test: a_wl"] label[data-value="marked"]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	after, _ := os.ReadFile(file)
	var added []string
	for _, l := range strings.Split(string(after), "\n") {
		if !slices.Contains(strings.Split(string(before), "\n"), l) {
			added = append(added, strings.TrimSpace(l))
		}
	}
	if !slices.Equal(added, []string{"elections:", "set_certified:", "- a_wl/all_other"}) || len(strings.Split(string(after), "\n")) != len(strings.Split(string(before), "\n"))+3 {
		t.Fatalf("the file after certifying: %q\n%s", added, after)
	}
	groupsRun(e)
	dir := groupsClose(t, e.td)
	if notes := strings.Join(groupsNode(t, dir, "us_stat/vm20.set_ok/unit=a_wl/all_other").Notes, " "); !strings.Contains(notes, "certified as passing the stochastic exclusion test") {
		t.Errorf("a_wl's stochastic exclusion test in the close: %s", notes)
	}
	if notes := strings.Join(groupsNode(t, dir, "us_stat/vm20.set_ok/unit=a_term/term").Notes, " "); strings.Contains(notes, "certified") {
		t.Errorf("a_term's stochastic exclusion test in the close: %s", notes)
	}

	// §4.2: combine two blocks, save, run: one group where there were
	// two; taken apart again.
	openGroups()
	e.clickSel("#combine-groups")
	e.wait(`!!document.querySelector('dialog[aria-label="Combine groups"] [data-combine-name]')`)
	e.typeIn(`dialog [data-combine-name]`, "ulsg_wl")
	e.clickSel(`dialog input[aria-label="Blocks: a_ulsg"]`)
	e.clickSel(`dialog input[aria-label="Blocks: a_wl"]`)
	e.groupsShot("us_combine_groups")
	e.click("dialog", "Combine")
	e.wait(`!document.querySelector("dialog") && !!document.querySelector('` + groupsTable + ` tr[data-row="ulsg_wl"]')`)
	if got := e.groupsRows(); !slices.Equal(got, []string{"a_term/term", "ulsg_wl"}) {
		t.Errorf("the groups' table with a group combined: %v", got)
	}
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && document.querySelector('` + groupsTable + ` tr[data-row="ulsg_wl"] td:nth-child(2)')?.textContent === "a_ulsg · ULSG, a_wl · All Other"`)
	groupsRun(e)
	if got := groupsInReserves(t, groupsClose(t, e.td)); !slices.Equal(got, []string{"a_term/term", "ulsg_wl"}) {
		t.Errorf("the close's groups with two blocks combined: %v", got)
	}
	openGroups()
	e.clickSel(groupsTable + ` [data-row-menu="ulsg_wl"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu="row-menu"]')`)
	e.act(`(() => { const b = [...document.querySelectorAll('.kmenu[data-menu="row-menu"] button')].find((b) => b.textContent.trim() === "Take apart"); if (!b) return false; b.click(); return true; })()`)
	e.wait(`!document.querySelector('` + groupsTable + ` tr[data-row="ulsg_wl"]')`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && document.querySelectorAll('` + groupsTable + ` tbody tr[data-row]').length === 3`)
	if raw, _ := os.ReadFile(file); strings.Contains(string(raw), "exclusion_groups") || strings.Contains(string(raw), "ulsg_wl") {
		t.Errorf("the file after taking the group apart:\n%s", raw)
	}

	// §4.3: the fixture's aggregation set shows; removed and saved, the
	// key is gone.
	e.open("/valuation/a_stat/liabilities/aggregation")
	sets := `[data-table="block:us_stat.vm20.subgroups.blocks"]`
	e.wait(`document.querySelector('` + sets + ` tr[data-row="ulsg_and_wl"] input.ctext')?.value === "ulsg_and_wl"`)
	var ticked []string
	e.js(`[...document.querySelectorAll('`+sets+` tr[data-row="ulsg_and_wl"] [data-block]')].filter((l) => l.querySelector("input").checked).map((l) => l.dataset.block)`, &ticked)
	if !slices.Equal(ticked, []string{"a_ulsg", "a_wl"}) {
		t.Errorf("the set's blocks: %v", ticked)
	}
	valuationRuleCheck(e, "stochastic reserve aggregation")
	e.groupsShot("us_aggregation")
	e.clickSel(sets + ` [data-row-menu="ulsg_and_wl"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu="row-menu"]')`)
	e.act(`(() => { const b = [...document.querySelectorAll('.kmenu[data-menu="row-menu"] button')].find((b) => b.textContent.trim() === "Remove"); if (!b) return false; b.click(); return true; })()`)
	e.wait(`!document.querySelector('` + sets + ` tr[data-row="ulsg_and_wl"]') && !!document.querySelector("[data-sub-empty]")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if raw, _ := os.ReadFile(file); strings.Contains(string(raw), "subgroups") {
		t.Errorf("the file after removing the set:\n%s", raw)
	}

	// §4.5: the stochastic exclusion ratio test not run: each group not
	// certified as passing it has its stochastic reserve calculated (and
	// its deterministic reserve); the certified one has neither.
	openGroups()
	e.clickSel(`[data-row="block:us_stat.vm20.elections.run_set"] label[data-value="false"]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), "run_set: false") {
		t.Fatalf("the file after not running the test:\n%s", raw)
	}
	groupsRun(e)
	dir = groupsClose(t, e.td)
	for _, g := range []string{"a_term/term", "a_ulsg/ulsg"} {
		for _, step := range []string{"sr_max", "dr_max"} {
			if o := groupsNode(t, dir, "us_stat/vm20."+step+"/unit="+g); len(o.Scalars) == 0 {
				t.Errorf("%s's %s with the test not run: %+v", g, step, o)
			}
		}
	}
	if o := groupsNode(t, dir, "us_stat/vm20.sr_max/unit=a_wl/all_other"); len(o.Scalars) != 0 {
		t.Errorf("the certified group's stochastic reserve with the test not run: %+v", o.Scalars)
	}
	sr := groupsNode(t, dir, "us_stat/vm20.sr_max/unit=a_term/term").Scalars[0].Value
	was := minimumOf(t, dir, "a_term/term")
	if math.Abs(was-sr) > 1e-6 {
		t.Fatalf("a_term's reserve %v is not its stochastic reserve %v", was, sr)
	}

	// §4.4: an amount typed, saved, read back; the group's stochastic
	// reserve rises by it.
	e.open("/valuation/a_stat/liabilities/amounts")
	amount := `input[aria-label="Additional amount for the stochastic reserve: a_term"]`
	e.wait(`!!document.querySelector('` + amount + `')`)
	e.typeIn(amount, "1000000")
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	e.open("/valuation/a_stat/liabilities/amounts")
	e.wait(`document.querySelector('` + amount + `')?.value === "1000000"`)
	valuationRuleCheck(e, "amounts by group")
	e.groupsShot("us_amounts")
	groupsRun(e)
	now := minimumOf(t, groupsClose(t, e.td), "a_term/term")
	if math.Abs(now-was-1e6) > 1e-6 {
		t.Errorf("a_term's stochastic reserve %v, before the amount %v: risen by %v, not 1000000", now, was, now-was)
	}
	openGroups()
	e.groupsShot("us_test_groups_not_run")

	// Blocks of two legal entities: once a block is ticked in Combine
	// groups…, only its entity's blocks may be ticked beside it (a group
	// lies within one entity), so no save meets a group across two. The
	// valuation made to cover both (b_stat taken off the model's list).
	proj := filepath.Join(e.td, "reporting", "us_stat_two_entities", "projection.yaml")
	raw, _ := os.ReadFile(proj)
	os.WriteFile(proj, []byte(strings.Replace(string(raw), "  - {name: b_stat, file: b/valuation.yaml}\n", "", 1)), 0o644)
	raw, _ = os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(raw), "entities: [a]", "entities: [a, b]", 1)), 0o644)
	e.open("/home") // left, so the valuation's page is read again
	e.wait(`!!document.getElementById("home-new-valuation")`)
	openGroups()
	e.wait(`!!document.querySelector('` + groupsTable + ` tr[data-row="b_term/term"]')`)
	e.clickSel("#combine-groups")
	e.wait(`!!document.querySelector('dialog [data-combine-name]')`)
	var offered []string
	e.clickSel(`dialog input[aria-label="Blocks: a_term"]`)
	e.js(`[...document.querySelectorAll("dialog input[data-block]")].filter((x) => !x.disabled).map((x) => x.dataset.block)`, &offered)
	if !slices.Equal(offered, []string{"a_term", "a_ulsg", "a_wl"}) {
		t.Errorf("offered beside a_term: %v", offered)
	}
	e.clickSel(`dialog input[aria-label="Blocks: a_term"]`)
	e.clickSel(`dialog input[aria-label="Blocks: b_term"]`)
	e.js(`[...document.querySelectorAll("dialog input[data-block]")].filter((x) => !x.disabled).map((x) => x.dataset.block)`, &offered)
	if !slices.Equal(offered, []string{"b_term"}) {
		t.Errorf("offered beside b_term: %v", offered)
	}
	e.click("dialog", "Cancel")
	e.noErrors("the groups' subpages")
}
