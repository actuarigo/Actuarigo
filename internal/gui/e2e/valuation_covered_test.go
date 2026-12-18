//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// coveredCounts reads entity's records table on Covered business: its
// headings, each line's words, why its counts are dashes, the lines
// beneath.
const coveredCounts = `((entity) => {
	const box = document.querySelector('[data-counts="' + entity + '"]');
	if (!box) return null;
	const foot = document.querySelector('[data-row="computed:records_by_method@' + entity + '"]');
	const why = document.querySelector("[data-counts-why]");
	return {
		Head: [...box.querySelectorAll("thead th")].map((x) => x.textContent),
		Lines: [...box.querySelectorAll("tbody tr")].map((r) => [...r.children].slice(1).map((x) => x.textContent)),
		Values: [...box.querySelectorAll("tbody tr")].map((r) => [...r.querySelectorAll("td.kr-number")].map((x) => x.getAttribute("data-value") || "")),
		Why: why ? why.textContent : "",
		Foot: [...document.querySelectorAll("[data-counts-foot]")].map((x) => x.textContent).join("|"),
		Small: foot ? foot.querySelector(".lbl small").textContent : "",
		Link: foot ? foot.querySelector("[data-counts-link]").getAttribute("href") : "",
	};
})`

type countsRead struct {
	Head, Values [][]string
	Lines        [][]string
	Why, Foot    string
	Small, Link  string
}

func (e *env) counts(entity string) countsRead {
	e.t.Helper()
	var out struct {
		Head   []string
		Lines  [][]string
		Values [][]string
		Why    string
		Foot   string
		Small  string
		Link   string
	}
	e.js(coveredCounts+`(`+jsString(entity)+`)`, &out)
	return countsRead{Head: [][]string{out.Head}, Lines: out.Lines, Values: out.Values, Why: out.Why, Foot: out.Foot, Small: out.Small, Link: out.Link}
}

// UP2a §3.1 and §3.3, on the two-entity fixture: entity a's VM-20
// election is a switch; on and saved, the valuation's file holds it; off
// and saved, the key is gone. The VM-22 row is dimmed, its words "Not
// available in this version", and has no control. Never run, the records
// table is dashes and says why in one line.
func TestUSStatCoveredBusiness(t *testing.T) {
	e := newReportingFixtureEnv(t, "us_stat_two_entities")
	file := filepath.Join(e.td, "reporting", "us_stat_two_entities", "a", "valuation.yaml")
	read := func() string { raw, _ := os.ReadFile(file); return string(raw) }
	const vm20 = `[data-row="setting:elections=vm20_early@a"]`
	const vm22 = `[data-row="setting:elections=vm22_early@a"]`
	e.open("/valuation/a_stat/covered")
	e.wait(`!!document.querySelector('` + vm20 + ` input[type=checkbox]') && !!document.querySelector('[data-counts="a"]')`)
	var vm22Row struct {
		Dim      bool
		Controls int
		Text     string
	}
	e.js(`(() => { const r = document.querySelector('`+vm22+`'); return { Dim: r.classList.contains("dim"), Controls: r.querySelectorAll("input, button, select, [role=radio]").length, Text: r.textContent }; })()`, &vm22Row)
	if !vm22Row.Dim || vm22Row.Controls != 0 || !strings.Contains(vm22Row.Text, "Not available in this version") {
		t.Errorf("the VM-22 row: %+v", vm22Row)
	}
	// Never run: dashes, and the one line why.
	c := e.counts("a")
	if strings.Join(c.Head[0], "|") != "|Block|On legacy formula reserves|On VM-20|Not valued" {
		t.Errorf("the table's headings: %q", c.Head)
	}
	var align []string
	e.js(`[...document.querySelectorAll('[data-counts="a"] thead th')].slice(1).map((th) => getComputedStyle(th).textAlign)`, &align)
	if strings.Join(align, "|") != "left|right|right|right" {
		t.Errorf("the count headings align %q", align)
	}
	if len(c.Lines) != 4 || c.Lines[0][0] != "a_term" || c.Lines[3][0] != "Company A" {
		t.Fatalf("the table's lines: %q", c.Lines)
	}
	for _, l := range c.Lines {
		for _, x := range l[1:] {
			if x != "—" {
				t.Errorf("never run, a count: %q", l)
			}
		}
	}
	if c.Why != "Counts appear after the valuation is run." || c.Small != "Counts of records at 2026-01-31, not amounts. Nothing is entered here." || c.Link != "#/structure/entities" {
		t.Errorf("never run: why %q, small %q, link %q", c.Why, c.Small, c.Link)
	}
	if !strings.HasPrefix(c.Foot, "The reserve method follows each record's product and issue date, and the elections above.") || strings.Contains(c.Foot, "Not valued:") {
		t.Errorf("the line beneath: %q", c.Foot)
	}
	valuationRuleCheck(e, "Covered business")
	e.upShot("us_covered")
	e.noErrors("Covered business")

	// On, saved: the file holds the election.
	e.clickSel(vm20 + ` input[type=checkbox]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(read(), "vm20_early") {
		t.Fatalf("on, the file reads:\n%s", read())
	}
	e.open("/valuation/a_stat/covered")
	e.wait(`document.querySelector('` + vm20 + ` input[type=checkbox]').checked === true`)
	// Off, saved: the key is gone.
	e.clickSel(vm20 + ` input[type=checkbox]`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if strings.Contains(read(), "elections") {
		t.Fatalf("off, the file reads:\n%s", read())
	}
	e.open("/valuation/a_stat/covered")
	e.wait(`document.querySelector('` + vm20 + ` input[type=checkbox]').checked === false`)
	e.noErrors("Covered business, saved")
}

// UP2a §3.2: the all-products fixture with a refused legacy UL record, run:
// the table's counts are the close's own (records: in its requirements),
// the entity's total the close's; each sentence the close says of records
// not valued appears once; no banned word.
func TestUSStatCoveredCounts(t *testing.T) {
	var info []string
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/us_stat_all_products/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n",
		func(td string) { addRefusedLegacyGuarantee(t, filepath.Join(td, "reporting", "us_stat_all_products")) })
	dir := filepath.Join(e.td, "reporting", "us_stat_all_products")
	e.open("/valuation/us_stat_all/covered")
	e.wait(`!!document.querySelector('[data-counts="co"]')`)
	// The first close made and run, as Methodology's New close… and Run do.
	var made string
	e.js(`(async () => { const t = new URLSearchParams(location.search).get("t") || "";
		const r = await fetch("/api/valuation/close?name=us_stat_all", {method: "POST", headers: {"X-Token": t, "Content-Type": "application/json"}, body: JSON.stringify({date: "2026-01-31"})});
		return r.ok ? "" : await r.text(); })()`, &made)
	if made != "" {
		t.Fatalf("the close: %s", made)
	}
	e.open("/valuation/us_stat_all/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.waitRun(`!!document.querySelector('#runpanel [data-state="done"]') && !document.getElementById("results-empty")`)
	var panel string
	e.js(`document.getElementById("runpanel").innerText`, &panel)
	e.clickSel(`#rail a[href="#/valuation/us_stat_all/covered"]`)
	e.wait(`!!document.querySelector('[data-counts="co"] tbody [data-value]')`)
	c := e.counts("co")
	if c.Why != "" {
		var files []string
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if strings.Contains(p, "closes") && !strings.Contains(p, "results/") {
				files = append(files, p)
			}
			return nil
		})
		t.Fatalf("after the run, the counts say %q; the run: %s; %q", c.Why, panel, files)
	}

	var req struct {
		Information []string `yaml:"information"`
		Records     []struct {
			Entity    string `yaml:"entity"`
			Block     string `yaml:"block"`
			Method    string `yaml:"method"`
			Valued    int    `yaml:"valued"`
			NotValued []struct {
				Count int `yaml:"count"`
			} `yaml:"not_valued"`
		} `yaml:"records"`
	}
	raw, err := os.ReadFile(filepath.Join(dir, "closes", "2026-01-31.tmp", "requirements.yaml"))
	if err != nil {
		raw, err = os.ReadFile(filepath.Join(dir, "closes", "2026-01-31", "requirements.yaml"))
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &req); err != nil {
		t.Fatal(err)
	}
	want := map[string][3]int{}
	var total [3]int
	for _, r := range req.Records {
		w := want[r.Block]
		i := map[string]int{"legacy formula reserves": 0, "VM-20": 1}[r.Method]
		if r.Method != "legacy formula reserves" && r.Method != "VM-20" && r.Valued > 0 {
			t.Errorf("block %s: %d valued under %q, which the table has no column for", r.Block, r.Valued, r.Method)
		}
		w[i] += r.Valued
		total[i] += r.Valued
		for _, n := range r.NotValued {
			w[2] += n.Count
			total[2] += n.Count
		}
		want[r.Block] = w
	}
	if total[2] != 1 || want["ul"][2] != 1 {
		t.Fatalf("the close should count one record not valued in the UL block: %v", want)
	}
	if len(c.Lines) != len(want)+1 {
		t.Errorf("the table's lines %q, the close's blocks %v", c.Lines, want)
	}
	for i, l := range c.Lines {
		w := total
		if i < len(c.Lines)-1 {
			w = want[l[0]]
		}
		for j := range 3 {
			got := c.Values[i][j]
			if (w[j] == 0 && got != "") || (w[j] != 0 && got != strconv.Itoa(w[j])) {
				t.Errorf("%s, column %d: %q, the close's %d", l[0], j+1, got, w[j])
			}
		}
	}
	// Each sentence the close says of records not valued appears once.
	text := ""
	e.js(`document.querySelector("#valuation-page").innerText`, &text)
	for _, s := range req.Information {
		if !strings.Contains(s, "not valued") {
			continue
		}
		info = append(info, s)
		if n := strings.Count(text, s); n != 1 {
			t.Errorf("said %d times, want once: %q", n, s)
		}
	}
	if !slices.Equal(info, []string{legacyGuaranteeRefusal}) || !strings.Contains(c.Foot, "Not valued:") {
		t.Errorf("the not valued sentences: %q, the foot %q", info, c.Foot)
	}
	valuationRuleCheck(e, "Covered business, run")
	e.js(`(() => { document.querySelector('[data-row="computed:records_by_method@co"]').scrollIntoView({block: "start"}); return true; })()`, nil)
	e.upShot("us_covered_run")
	e.noErrors("Covered business, run")
}

// UP2a §3.4: an EBS valuation's Covered business is unchanged: its legal
// entities alone, no election and no records table.
func TestEBSCoveredBusinessUnchanged(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	e.open("/valuation/ebs/covered")
	e.wait(`document.querySelectorAll('[data-table="file:entities"] tr[data-read-only]').length === 2`)
	var got struct {
		Rows   []string
		Counts int
		Text   string
	}
	e.js(`(() => ({ Rows: [...document.querySelectorAll("#valuation-page .row[data-row]")].map((r) => r.getAttribute("data-row")),
		Counts: document.querySelectorAll("[data-counts], [data-counts-foot]").length, Text: document.querySelector("#valuation-page").innerText }))()`, &got)
	if strings.Join(got.Rows, "|") != "file:entities" || got.Counts != 0 || strings.Contains(got.Text, "elections") || strings.Contains(got.Text, "reserve method") {
		t.Errorf("EBS's Covered business: rows %q, counts %d\n%s", got.Rows, got.Counts, got.Text)
	}
	e.noErrors("EBS Covered business")
}

const legacyGuaranteeRefusal = "1 universal life record issued 2015-03-01 is not valued: Actuarigo has no AG 38 Step 2 for universal life with a secondary guarantee with a specified amount plus fund death benefit."

// addRefusedLegacyGuarantee puts UL_DB_B_LEGACY in the all-products UL
// block's scratch copy with a secondary guarantee. The legacy §7 term
// stream cannot value its specified amount plus fund death benefit.
func addRefusedLegacyGuarantee(t *testing.T, dir string) {
	t.Helper()
	edit := func(file, old, new string) {
		t.Helper()
		path := filepath.Join(dir, file)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body := string(data)
		if !strings.Contains(body, old) {
			t.Fatalf("%s has no %q", file, old)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(body, old, new, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("projection.yaml", "asset_portfolios:\n",
		"  - {name: r_ul_db_b, product: ul, inforce: ../../us_stat/fixture_uf1d.csv, inforce_layout: ../../inforce/actuarigo_ul.yaml, assumptions: ulsg.yaml, reserve_method: us_stat, statutory_basis: ../../us_stat/fixture_basis.yaml}\nasset_portfolios:\n")
	edit("blocks.yaml", "lines: [ulsg, ul]}", "lines: [ulsg, ul, r_ul_db_b]}")
}

// A single valuation covering both entities shows each entity its own
// record counts and sentences, and all three of its Results tables.
func TestUSStatResultsAndCountsBothEntities(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", func(dir string) {
		root := filepath.Join(dir, "reporting", "us_stat_two_entities")
		edit := func(path string, change func(string) string) {
			t.Helper()
			file := filepath.Join(root, path)
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(change(string(raw))), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		edit("projection.yaml", func(text string) string {
			return strings.Replace(text, "  - {name: b_stat, file: b/valuation.yaml}\n", "", 1)
		})
		edit("a/valuation.yaml", func(text string) string {
			text = strings.Replace(text, "horizon_years: 60", "horizon_years: 3", 1)
			return strings.Replace(text, "entities: [a]", "entities: [a, b]", 1)
		})
	})

	e.usRunResults()
	const headings = `[...document.querySelectorAll("[data-results-table]")].map(t =>
		[t.dataset.entity, t.dataset.resultsTable, t.closest(".kgroup").querySelector(".gh").textContent].join(":"))`
	var tables []string
	e.js(headings, &tables)
	want := []string{
		"a:reserve:Statutory reserve, after reinsurance · Company A",
		"b:reserve:Statutory reserve, after reinsurance · Company B",
		"a:groups:VM-20 by group · Company A",
		"a:tests:Exclusion tests · Company A",
		"b:groups:VM-20 by group · Company B",
		"b:tests:Exclusion tests · Company B",
	}
	if strings.Join(tables, "|") != strings.Join(want, "|") {
		t.Errorf("the Results tables: %q, want %q", tables, want)
	}
	for entity, want := range map[string]string{"a": "a_term/term|a_ulsg/ulsg|a_wl/all_other", "b": "b_term/term"} {
		for _, table := range []string{"groups", "tests"} {
			sel := jsString(`[data-entity="` + entity + `"][data-results-table="` + table + `"] [data-line="block"]`)
			var groups []string
			e.js(`[...document.querySelectorAll(`+sel+`)].map(row => row.dataset.name)`, &groups)
			if strings.Join(groups, "|") != want {
				t.Errorf("%s's %s groups: %q, want %q", entity, table, groups, want)
			}
		}
	}
	valuationRuleCheck(e, "Results, both entities")
	e.groupsShot("us_results_both_entities")
	e.js(`document.querySelector('[data-results-table="groups"][data-entity="a"]').scrollIntoView({block: "start"}), true`, nil)
	e.groupsShot("us_results_groups_both_entities")

	// Run the rejection case separately. An invalid input can fail its
	// block, so its exclusion group need not appear in the partial close.
	for entity, count := range map[string]int{"a": 1, "b": 2} {
		path := filepath.Join(e.td, "reporting", "us_stat_two_entities", "inforce", entity+"_term.csv")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.TrimSuffix(string(raw), "\n")
		row := strings.Split(strings.Split(text, "\n")[1], ",")
		// The same rejected row yields the same reason in both entities.
		row[0], row[3] = "rejected", "bad age"
		text += strings.Repeat("\n"+strings.Join(row, ","), count) + "\n"
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The rejected record fails its calculations (IV1a, D1: a present
	// input refused), so this close ends failed, not done.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.open("/valuation/a_stat/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	var previous int
	e.js(`Number(document.getElementById("runpanel-bar")?.dataset.seq || "0")`, &previous)
	e.clickSel("#valuation-run")
	e.waitRun(`Number(document.getElementById("runpanel-bar")?.dataset.seq) > ` + strconv.Itoa(previous) +
		` && !!document.querySelector('#runpanel [data-state="failed"]') && !!document.querySelector('[data-results-table="groups"]')`)
	// The failed run's panel is red (IV1a, an owner question): hidden
	// here so the rule check reads the page.
	e.clickSel("#runpanel-close")

	e.clickSel(`#rail a[href="#/valuation/a_stat/covered"]`)
	e.wait(`!!document.querySelector('[data-counts="b"] tbody [data-value]')`)
	for entity, want := range map[string]struct{ count, sentence string }{
		"a": {"1", "1 record was rejected by the in-force reader"},
		"b": {"2", "2 records were rejected by the in-force reader"},
	} {
		c := e.counts(entity)
		total := c.Lines[len(c.Lines)-1]
		var sentences []string
		sel := jsString(`[data-counts="` + entity + `"]`)
		e.js(`[...document.querySelector(`+sel+`).closest(".kgroup").querySelectorAll("[data-not-valued]")].map(x => x.textContent)`, &sentences)
		if total[len(total)-1] != want.count || len(sentences) != 1 || !strings.HasPrefix(sentences[0], want.sentence) {
			t.Errorf("%s: total %q, sentences %q", entity, total, sentences)
		}
	}
	valuationRuleCheck(e, "Covered business, both entities")
	e.js(`document.querySelector('[data-row="computed:records_by_method@a"]').scrollIntoView({block: "start"}), true`, nil)
	e.groupsShot("us_covered_both_entities")
	e.noErrors("Results and Covered business, both entities")
}
