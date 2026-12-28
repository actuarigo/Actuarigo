//go:build e2e

package e2e

import (
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

// usResultsTable is a Results table as the page draws it: its heading,
// its columns, and each line's name, kind, label and cells (each cell's
// text, the value it holds, whether it is a reason or shaded).
type usResultsTable struct {
	Heading string
	Columns []string
	Line    string
	Lines   []struct {
		Name, Kind, Label string
		Cells             []struct {
			Text, Value   string
			Reason, Shade bool
		}
	}
}

// usResults are the page's tables by id, the note's lines and links, and
// the line on the investment strategies.
type usResults struct {
	Tables      map[string]usResultsTable
	Notes       []string
	Links       []string
	Alternative string
}

func (e *env) usResults() usResults {
	e.t.Helper()
	var r usResults
	e.js(`(() => { const out = {Tables: {}, Notes: [], Links: [], Alternative: (document.querySelector("[data-results-alternative]") || {}).textContent || ""};
		for (const t of document.querySelectorAll("[data-results-table]")) {
			const g = t.closest(".kgroup");
			out.Tables[t.dataset.resultsTable] = {Heading: (g.querySelector(".gh") || {}).textContent || "",
				Columns: [...t.querySelectorAll("thead th")].slice(1).map((x) => x.textContent),
				Line: (g.querySelector("[data-results-line]") || {}).textContent || "",
				Lines: [...t.querySelectorAll("tbody tr")].map((tr) => ({Name: tr.dataset.name || "", Kind: tr.dataset.line || "", Label: (tr.querySelector(".kr-label") || {}).textContent || "",
					Cells: [...tr.querySelectorAll("td")].slice(1).map((td) => ({Text: td.textContent, Value: td.dataset.value || "", Reason: td.classList.contains("kr-reason"), Shade: td.hasAttribute("data-sets")}))}))};
		}
		for (const p of document.querySelectorAll("[data-requirement]")) { out.Notes.push(p.textContent); const a = p.querySelector("a"); out.Links.push(a ? a.getAttribute("href") : ""); }
		return out; })()`, &r)
	return r
}

// usLine is a table's line named name.
func (e *env) usLine(r usResults, table, name string) []struct {
	Text, Value   string
	Reason, Shade bool
} {
	e.t.Helper()
	for _, l := range r.Tables[table].Lines {
		if l.Name == name {
			return l.Cells
		}
	}
	e.t.Fatalf("table %s has no line %s: %+v", table, name, r.Tables[table])
	return nil
}

// closeCSV are a close's CSV file's rows (its # lines left out).
func closeCSV(t *testing.T, path string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(strings.NewReader(string(raw)))
	r.Comment = '#'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// same reports whether a cell's value is the close's to the last digit.
func same(cell string, want float64) bool {
	v, err := strconv.ParseFloat(cell, 64)
	return err == nil && math.Abs(v-want) <= 1e-9*math.Max(1, math.Abs(want))
}

// usScalar is a node's scalar of the close (owner "" any).
func usScalar(t *testing.T, dir, node, name, owner string) float64 {
	t.Helper()
	for _, s := range groupsNode(t, dir, node).Scalars {
		if s.Name == name && (owner == "" || s.Owner == owner) {
			return s.Value
		}
	}
	t.Fatalf("%s has no %s", node, name)
	return 0
}

// usSave saves values on a_stat's page as the page saves them.
func (e *env) usSave(values map[string]any) {
	e.t.Helper()
	body, _ := json.Marshal(map[string]any{"values": values})
	var code int
	e.js(`(async () => (await fetch("/api/valuation?name=a_stat", {method: "POST", headers: {"Content-Type": "application/json", "X-Token": new URLSearchParams(location.search).get("t") || ""}, body: `+jsString(string(body))+`})).status)()`, &code)
	if code != 200 {
		e.t.Fatalf("saving %v: %d", values, code)
	}
}

// usRunResults runs a_stat's close from its Results page and waits for
// its tables.
func (e *env) usRunResults() {
	e.t.Helper()
	e.usRunResultsOf("a_stat")
}

// usRunResultsOf is usRunResults for the valuation named name.
func (e *env) usRunResultsOf(name string) {
	e.t.Helper()
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/" + name + "/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var previous int
	e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
	e.clickSel("#valuation-run")
	e.waitRun(`Number(document.getElementById("runpanel-bar")?.dataset.seq) > ` + strconv.Itoa(previous) +
		` && !!document.querySelector('#runpanel [data-state="done"]') && !!document.querySelector('[data-results-table="groups"]')`)
}

// UP3 §4.1, §4.2, §4.3, §4.5 and §4.6 on the two-entity fixture, entity
// a's first close (a 3-year horizon; the whole life group certified for
// the stochastic exclusion ratio test). Home's row shows a dash and
// Results EBS's never-run sentence; the close run from the page, every
// number on Results is the close's own (its balances, its nodes, its
// reserves by policy), the shaded cell of each group the greatest of its
// three, "Passed the test" and "Certified" where the fixture has them, and
// Home's row the statutory reserve. With the stochastic scenario file
// cleared (and the test not run), each stochastic reserve says "No
// scenario file" and the note says so once, linking to Scenarios and
// rates; with the Moody's series cleared, "No Moody's series", the note
// linking to Liabilities. No banned word in any of these states.
func TestUSStatResultsPage(t *testing.T) {
	td := ""
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(dir string) {
		td = dir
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
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="a_stat"]')`)
	var before string
	e.js(`(() => { const r = document.querySelector('[data-valuation="a_stat"]'); return r.querySelector("[data-headline]") ? "headline" : r.textContent; })()`, &before)
	if before == "headline" || !strings.Contains(before, "—") {
		t.Errorf("Home's row before a run: %q", before)
	}
	e.open("/valuation/a_stat/results")
	e.wait(`!!document.getElementById("results-empty")`)
	var empty string
	e.js(`document.getElementById("results-empty").textContent`, &empty)
	if empty != "This valuation has not been run yet. Run it to see its results." {
		t.Errorf("never run: %q", empty)
	}
	valuationRuleCheck(e, "Results, never run")

	e.usRunResults()
	cd := groupsClose(t, td)
	r := e.usResults()
	if len(r.Notes) != 0 {
		t.Errorf("the note after a run: %q", r.Notes)
	}
	res := r.Tables["reserve"]
	if res.Heading != "Statutory reserve, after reinsurance" || !slices.Equal(res.Columns, []string{"Block", "Legacy formula reserves", "VM-20", "Statutory reserve"}) {
		t.Errorf("the reserve's table: %q %q", res.Heading, res.Columns)
	}
	bal := map[string]float64{}
	for _, row := range closeCSV(t, filepath.Join(cd, "balances.run.csv"))[1:] {
		v, _ := strconv.ParseFloat(row[6], 64)
		bal[row[2]+"/"+row[4]] = v
	}
	for _, b := range []string{"a_term", "a_ulsg", "a_wl"} {
		cells := e.usLine(r, "reserve", b)
		for i, n := range []string{"legacy_reserve", "vm20_reserve", "reserve"} {
			want, ok := bal[b+"/"+n]
			if !ok {
				if cells[i].Value != "" || cells[i].Text != "—" {
					t.Errorf("%s %s: %+v, the close has none", b, n, cells[i])
				}
			} else if !same(cells[i].Value, want) {
				t.Errorf("%s %s: %+v, the close's %v", b, n, cells[i], want)
			}
		}
	}
	stat := usScalar(t, cd, "us_stat/reserve_entity/entity=a", "reserve_entity", "a")
	statPre := usScalar(t, cd, "us_stat/reserve_pre_entity/entity=a", "reserve_pre_entity", "a")
	for line, want := range map[string][]float64{
		"a":      {bal["a_term/legacy_reserve"], usScalar(t, cd, "us_stat/vm20.allocation", "vm20_reserve_entity", "a"), stat},
		"credit": {bal["a_term/legacy_credit"], bal["/vm20_credit"], statPre - stat},
		"before": {bal["a_term/legacy_reserve_pre"], bal["/vm20_reserve_pre"], statPre},
	} {
		cells := e.usLine(r, "reserve", line)
		for i, w := range want {
			if !same(cells[i].Value, w) {
				t.Errorf("%s, column %d: %+v, the close's %v", line, i, cells[i], w)
			}
		}
	}
	// VM-20 by group: the net premium reserve the close's reserves by
	// policy; the others its nodes; the shaded cell the greatest.
	rows := closeCSV(t, filepath.Join(cd, "vm20_reserves.csv"))
	gi, ni := slices.Index(rows[0], "group"), slices.Index(rows[0], "minimum_npr")
	npr := map[string]float64{}
	for _, row := range rows[1:] {
		v, _ := strconv.ParseFloat(row[ni], 64)
		npr[row[gi]] += v
	}
	for _, g := range []string{"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"} {
		cells := e.usLine(r, "groups", g)
		if !same(cells[0].Value, npr[g]) || !same(cells[3].Value, minimumOf(t, cd, g)) {
			t.Errorf("%s: %+v, the close's net premium reserve %v and VM-20 reserve %v", g, cells, npr[g], minimumOf(t, cd, g))
		}
		if g != "a_wl/all_other" && !same(cells[1].Value, usScalar(t, cd, "us_stat/vm20.dr_max/unit="+g, "vm20.dr_max", "")) {
			t.Errorf("%s: the deterministic reserve %+v", g, cells[1])
		}
		wantSR := map[string]string{"a_wl/all_other": "Certified"}[g]
		if wantSR == "" {
			wantSR = "Passed the test"
		}
		if !cells[2].Reason || cells[2].Text != wantSR {
			t.Errorf("%s: the stochastic reserve %+v, want %q", g, cells[2], wantSR)
		}
		greatest, shaded := 0.0, -1
		for i, c := range cells[:3] {
			if v, err := strconv.ParseFloat(c.Value, 64); err == nil {
				greatest = math.Max(greatest, v)
			}
			if c.Shade {
				if shaded >= 0 {
					t.Errorf("%s: two cells shaded", g)
				}
				shaded = i
			}
		}
		if shaded < 0 || !same(cells[shaded].Value, greatest) {
			t.Errorf("%s: the shaded cell %d is not the greatest: %+v", g, shaded, cells)
		}
	}
	if cells := e.usLine(r, "groups", "a_wl/all_other"); !cells[1].Reason || cells[1].Text != "Passed the test" {
		t.Errorf("the whole life group's deterministic reserve: %+v", cells[1])
	}
	if !strings.HasSuffix(r.Tables["groups"].Line, "The shaded one sets it.") {
		t.Errorf("the line beneath the groups: %q", r.Tables["groups"].Line)
	}
	for g, want := range map[string][2]string{"a_term/term": {"Passed", "Not available for term"}, "a_ulsg/ulsg": {"Passed", "Failed"}, "a_wl/all_other": {"Certified", "Passed"}} {
		if cells := e.usLine(r, "tests", g); cells[1].Text != want[0] || cells[2].Text != want[1] {
			t.Errorf("%s's tests: %+v, want %q", g, cells, want)
		}
	}
	if !strings.Contains(r.Alternative, "gave the larger deterministic reserve for") {
		t.Errorf("the strategies' line: %q", r.Alternative)
	}
	valuationRuleCheck(e, "Results, run")
	e.groupsShot("us_results")
	e.noErrors("Results, run")

	// Home: the statutory reserve after reinsurance.
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="a_stat"] [data-headline]')`)
	var head string
	e.js(`document.querySelector('[data-valuation="a_stat"] [data-headline]').textContent`, &head)
	num, ok := strings.CutPrefix(head, "Statutory reserve ")
	got, err := strconv.ParseFloat(strings.ReplaceAll(num, ",", ""), 64)
	if !ok || err != nil || math.Abs(got-stat) > 0.005 {
		t.Errorf("Home's headline %q, the close's statutory reserve %v", head, stat)
	}

	// §4.2: the stochastic scenario file cleared, the test not run.
	e.usSave(map[string]any{"block:us_stat.vm20.elections.run_set": "false", "market:shock_sets.vm20_stochastic": nil})
	e.usRunResults()
	r = e.usResults()
	// (The whole life group, certified, has none wanted.)
	for g, want := range map[string]string{"a_term/term": "No scenario file", "a_ulsg/ulsg": "No scenario file", "a_wl/all_other": "Certified"} {
		if cells := e.usLine(r, "groups", g); !cells[2].Reason || cells[2].Text != want {
			t.Errorf("%s's stochastic reserve, no scenario file: %+v, want %q", g, cells[2], want)
		}
	}
	for _, group := range []string{"a_term/term", "a_ulsg/ulsg"} {
		cells := e.usLine(r, "groups", group)
		if !same(cells[0].Value, npr[group]) || cells[3].Value != "" {
			t.Errorf("%s: the net premium reserve should still be %v when the VM-20 reserve is unavailable: %+v", group, npr[group], cells)
		}
		if tests := e.usLine(r, "tests", group); tests[1].Text != "Not run" {
			t.Errorf("%s's elected-off stochastic exclusion test: %+v", group, tests[1])
		}
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "Stochastic scenarios is blank") || r.Links[0] != "#/valuation/a_stat/scenarios" {
		t.Errorf("the note, no scenario file: %q %q", r.Notes, r.Links)
	}
	valuationRuleCheck(e, "Results, no scenario file")
	e.groupsShot("us_results_no_scenario_file")

	// Keep the artifacts an older close wrote and reread the same page.
	readback := filepath.Join(cd, period.CloseResultsFile)
	if err := os.Rename(readback, readback+".saved"); err != nil {
		t.Fatal(err)
	}
	e.open("/home")
	e.wait(`!!document.querySelector('[data-valuation="a_stat"]')`)
	e.open("/valuation/a_stat/results")
	e.wait(`!!document.querySelector('[data-results-table="tests"]')`)
	legacy := e.usResults()
	for g, want := range map[string][2]string{"a_term/term": {"Not run", "Not available for term"}, "a_ulsg/ulsg": {"Not run", "Failed"}, "a_wl/all_other": {"Certified", "Passed"}} {
		if cells := e.usLine(legacy, "tests", g); cells[1].Text != want[0] || cells[2].Text != want[1] {
			t.Errorf("the older close's %s tests: %+v, want %q", g, cells, want)
		}
	}
	if err := os.Rename(readback+".saved", readback); err != nil {
		t.Fatal(err)
	}

	// §4.3: the scenario file back, the Moody's series cleared.
	e.usSave(map[string]any{"block:us_stat.vm20.elections.run_set": nil,
		"market:shock_sets.vm20_stochastic":   filepath.Join(td, "reporting", "us_stat_two_entities", "goes", "2026-01-31", "goes_stochastic_20260131.csv"),
		"block:us_stat.vm20.npr_rates.series": nil})
	e.usRunResults()
	// The run panel finishes before the page's separate Results refresh.
	e.wait(`document.querySelector("[data-requirement]")?.textContent.includes("Moody's monthly average yields is blank")`)
	r = e.usResults()
	for _, g := range []string{"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"} {
		if cells := e.usLine(r, "groups", g); !cells[3].Reason || cells[3].Text != "No Moody's series" {
			t.Errorf("%s's VM-20 reserve, no Moody's series: %+v", g, cells[3])
		}
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "Moody's monthly average yields is blank") || r.Links[0] != "#/valuation/a_stat/liabilities" {
		t.Errorf("the note, no Moody's series: %q %q", r.Notes, r.Links)
	}
	valuationRuleCheck(e, "Results, no Moody's series")
	e.groupsShot("us_results_no_moodys_series")
	e.noErrors("Results, not calculated")
}

// UP3 §4.4: the all-products fixture with two refused legacy UL records, run
// from Results: the note carries each of the close's not-valued sentences
// once, each linking to Covered business; no banned word.
func TestUSStatResultsNotValued(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/us_stat_all_products/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n",
		func(td string) {
			addRefusedLegacyGuarantee(t, filepath.Join(td, "reporting", "us_stat_all_products"))
			file := filepath.Join(td, "us_stat", "fixture_uf1d.csv")
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			_, row, ok := strings.Cut(string(raw), "\n")
			if !ok || !strings.HasPrefix(row, "UL_DB_B_LEGACY,") {
				t.Fatal("the refused fixture no longer has the expected record")
			}
			if err := os.WriteFile(file, append(raw, strings.Replace(row, "UL_DB_B_LEGACY,", "UL_DB_B_LEGACY_SECOND,", 1)...), 0o644); err != nil {
				t.Fatal(err)
			}
		})
	dir := filepath.Join(e.td, "reporting", "us_stat_all_products")
	e.open("/valuation/us_stat_all/results")
	e.wait(`!!document.getElementById("results-empty")`)
	var made string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/valuation/close?name=us_stat_all", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({date: "2026-01-31"})});
		return r.ok ? "" : await r.text(); })()`, &made)
	if made != "" {
		t.Fatalf("the close: %s", made)
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/us_stat_all/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.waitRun(`!document.getElementById("results-empty") && !!document.querySelector('[data-results-table="groups"]')`)
	found, _ := filepath.Glob(filepath.Join(dir, "closes", "2026-01-31*", "requirements.yaml"))
	if len(found) != 1 {
		t.Fatalf("the close's requirements: %v", found)
	}
	raw, _ := os.ReadFile(found[0])
	var said []string
	for _, ln := range strings.Split(string(raw), "\n") {
		if s, ok := strings.CutPrefix(ln, "- "); ok && strings.Contains(s, " are not valued: ") {
			s = strings.Trim(s, `"`)
			if !slices.Contains(said, s) {
				said = append(said, s)
			}
		}
	}
	want := strings.Replace(strings.Replace(legacyGuaranteeRefusal, "1 universal life record", "2 universal life records", 1), " is not valued:", " are not valued:", 1)
	if !slices.Equal(said, []string{want}) {
		t.Fatalf("the close's refusals: got %q, want %q for the two legacy records", said, want)
	}
	r := e.usResults()
	for _, s := range said {
		n := 0
		for i, x := range r.Notes {
			if strings.HasPrefix(x, s) {
				n++
				if r.Links[i] != "#/valuation/us_stat_all/covered" {
					t.Errorf("%q links to %q", s, r.Links[i])
				}
			}
		}
		if n != 1 {
			t.Errorf("said %d times, want once: %q", n, s)
		}
	}
	if len(r.Notes) != len(said) {
		t.Errorf("the note's lines %q, the close's sentences %q", r.Notes, said)
	}
	valuationRuleCheck(e, "Results, records not valued")
	e.groupsShot("us_results_not_valued")
	e.clickSel(`[data-requirement] a[href="#/valuation/us_stat_all/covered"]`)
	e.wait(`!!document.querySelector('[data-counts="co"]')`)
	if counts := e.counts("co"); !strings.Contains(counts.Foot, want) {
		t.Errorf("the Covered business link should show the same exclusion, got %+v", counts)
	}
	e.noErrors("Results, records not valued")
}

// An exclusion test group of two reserving categories (the VM-20 fixture's
// term and whole life blocks, the stochastic exclusion test not run): none
// of its figures is shaded and the line says why; the groups of one category
// have one shaded.
func TestUSStatResultsPageTwoCategories(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/vm20/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(dir string) {
		file := filepath.Join(dir, "reporting", "vm20", "valuation.yaml")
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw) + "    exclusion_groups: [{name: pair, blocks: [tb, wb]}]\n    elections: {run_set: false}\nat_close:\n  2026-01-31: {market: ../market/goes_sets.yaml}\n"
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	e.usRunResultsOf("us_stat")
	r := e.usResults()
	shaded := func(group string) (n int) {
		for _, c := range e.usLine(r, "groups", group) {
			if c.Shade {
				n++
			}
		}
		return n
	}
	for group, want := range map[string]int{"pair": 0, "ub/ulsg": 1, "ub/all_other": 1} {
		if n := shaded(group); n != want {
			t.Errorf("%s: %d cells shaded, want %d", group, n, want)
		}
	}
	if c := e.usLine(r, "groups", "pair")[3]; c.Text != "348,551.21" {
		t.Errorf("pair's reserve: %+v", c)
	}
	if line := r.Tables["groups"].Line; !strings.HasSuffix(line, "is tested category by category and its reserve is their sum, so it can differ from the greatest of the figures shown and none is shaded. For the other groups, the shaded one sets it.") {
		t.Errorf("the line beneath the groups: %q", line)
	}
	e.groupsShot("us_results_two_categories")
	e.noErrors("Results, a group of two categories")
}
