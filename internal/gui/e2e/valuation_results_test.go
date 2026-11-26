//go:build e2e

package e2e

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
)

// vpResultsShot writes a Results capture under VP_SHOTS (VP3b's folder
// is the orchestrator's VP_SHOTS/VP3b when it names one).
func (e *env) vpResultsShot(name string) { e.vpShot(name) }

// ebsFirstClose makes the EBS fixture copy's first close, its curves file
// given, as the command line's period new does; not run.
func ebsFirstClose(t *testing.T, dir, name, date string) {
	t.Helper()
	model := filepath.Join(dir, "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model, session.Options("e2e", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.New(period.Model{Projection: model, Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}, date, "none"); err != nil {
		t.Fatal(err)
	}
}

// closeBalances are a run close's balances (balances.run.csv) by
// "<block>/<name>".
// (An open close's folder is "<date>.tmp"; a signed one's "<date>".)
func closeBalances(t *testing.T, closes, date string) map[string]string {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(closes, date+"*", "balances.run.csv"))
	if len(found) != 1 {
		t.Fatalf("the close's balances: %v", found)
	}
	f, err := os.Open(found[0])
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
		out[r[2]+"/"+r[4]] = r[6]
	}
	return out
}

// sameNumber reports whether two numbers' texts are the same value.
func sameNumber(a, b string) bool {
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	return err1 == nil && err2 == nil && x == y
}

// resultsPage is what Results shows: its line, the note's lines and
// links, the technical provisions table, the chosen block's scenarios and
// the run's lines.
type resultsPage struct {
	Status   string
	Empty    string
	Notes    int
	Missing  []string
	Links    []string
	Head     []string
	Lines    [][]string
	Values   [][]string
	Chooser  []string
	Chosen   string
	Heading  []string
	Scen     [][]string
	Binding  []string
	Line     string
	Holdings string
	ThisRun  []string
	Foot     []string
}

const readResults = `(() => {
	const q = (s) => document.querySelector(s), qa = (s) => [...document.querySelectorAll(s)];
	const t = (el) => (el ? el.textContent.trim() : "");
	return {
		Status: t(q("#valuation-status")), Empty: t(q("#results-empty")),
		Notes: qa("#main .note").filter((n) => n.checkVisibility()).length,
		Missing: qa("[data-requirement]").map(t), Links: qa("[data-requirement-link]").map((a) => a.getAttribute("href")),
		Head: qa(".kr-amounts thead th").map(t),
		Lines: qa(".kr-amounts tbody tr").map((r) => [...r.children].map(t)),
		Values: qa(".kr-amounts tbody tr").map((r) => [...r.querySelectorAll("td.kr-number")].map((c) => c.dataset.value || "")),
		Chooser: qa("[data-results-chooser] label").map(t), Chosen: (q("[data-results-chooser] input:checked") || {}).value || "",
		Heading: qa("#valuation-results .kgroup .gh").map(t),
		Scen: qa("[data-results-scenarios] tbody tr").map((r) => [...r.children].map(t).concat([r.querySelector("td.kr-number")?.dataset.value || ""])),
		Binding: qa("[data-results-scenarios] tr[data-binding=true]").map((r) => t(r.children[1])),
		Line: t(q("[data-results-line]")), Holdings: t(q("[data-holdings]")),
		ThisRun: qa("#results-this-run li").map(t),
		Foot: qa("#page-foot button").filter((b) => b.checkVisibility()).map(t),
	};
})()`

// Results (VP3b) on the EBS fixture: never run, one sentence, no table,
// New close… and Run in the footer; run, the technical provisions by
// block with the entity's total, equal to the close's own balances, the
// standard block's lapse cost a dash; the scenario-based block's nine
// scenarios by the run's names, the binding one marked, the count's
// line and what was left out; the run's lines under This run; one note.
// New close… from the footer opens its dialog. A blank modified ECR: the
// risk margin's cells dashes, never zero, and the note's line linking to
// Capital, which the link opens.
func TestValuationResults(t *testing.T) {
	e := newReportingFixtureEnv(t, "ebs")
	dir := filepath.Join(e.td, "reporting/ebs")
	var p resultsPage
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("results-empty")`)
	e.js(readResults, &p)
	if p.Empty != "This valuation has not been run yet. Run it to see its results." || len(p.Head) != 0 || p.Status != "Valuation date 2026-01-31 · not run" {
		t.Fatalf("never run: %+v", p)
	}
	if strings.Join(p.Foot, "|") != "New close…|Run" {
		t.Fatalf("the footer never run: %v", p.Foot)
	}
	valuationRuleCheck(e, "Results never run")
	e.vpResultsShot("val_results_never_run")

	ebsFirstClose(t, dir, "ebs", "2026-01-31")
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="done"]') && !!document.querySelector(".kr-amounts")`)
	e.js(readResults, &p)
	if len(p.Head) != 7 || strings.Join(p.Head[1:], "|") != "Block|Method|Best estimate liability|Lapse cost|Risk margin|Technical provisions" {
		t.Fatalf("the table's headings: %q", p.Head)
	}
	if !strings.HasPrefix(p.Status, "Valuation date 2026-01-31 · ran 20") || !strings.HasSuffix(p.Status, " · up to date") {
		t.Fatalf("the line under the title: %q", p.Status)
	}
	bal := closeBalances(t, filepath.Join(dir, "reporting/periods"), "2026-01-31")
	if len(p.Lines) != 3 || p.Lines[0][1] != "deal_7" || p.Lines[0][2] != "Scenario-based" || p.Lines[1][1] != "general" || p.Lines[1][2] != "Standard" || p.Lines[2][1] != "reinsurer_a" {
		t.Fatalf("the table's lines: %q", p.Lines)
	}
	for i, name := range []string{"bel", "lapc", "rm", "tp"} {
		if !sameNumber(p.Values[0][i], bal["deal_7/"+name]) {
			t.Errorf("deal_7 %s: %q, the close's %q", name, p.Values[0][i], bal["deal_7/"+name])
		}
	}
	if p.Lines[1][4] != "—" || p.Values[1][1] != "" || !sameNumber(p.Values[1][0], bal["general/bel"]) {
		t.Errorf("the standard block: %q %q", p.Lines[1], p.Values[1])
	}
	if p.Notes != 1 || len(p.Missing) != 0 {
		t.Errorf("one note, nothing missing: %d %q", p.Notes, p.Missing)
	}
	if len(p.Scen) != 9 || len(p.Binding) != 1 || !strings.Contains(p.Binding[0], "binding") || p.Line != "The best estimate liability is the greatest of the nine." {
		t.Fatalf("the scenarios: %q binding %q line %q", p.Scen, p.Binding, p.Line)
	}
	if p.Scen[0][1] != "(a) base" || p.Holdings != "1 holding and 25,000,000.00 of market value left out as not eligible" || len(p.Chooser) != 1 || p.Chooser[0] != "deal_7" {
		t.Fatalf("the scenarios' names, holdings and chooser: %q %q %q", p.Scen[0], p.Holdings, p.Chooser)
	}
	for _, r := range p.Scen {
		if r[len(r)-1] == bal["deal_7/bel"] && !strings.Contains(r[1], "binding") {
			t.Errorf("the scenario at the best estimate liability is not the binding one: %q", r)
		}
	}
	if len(p.ThisRun) == 0 || !strings.Contains(strings.Join(p.ThisRun, "\n"), "still in force at the horizon") || strings.Contains(strings.Join(p.ThisRun, "\n"), yamlx.UnvettedNote) {
		t.Errorf("This run: %q", p.ThisRun)
	}
	if strings.Join(p.Foot, "|") != "New close…|Run" {
		t.Errorf("the footer: %v", p.Foot)
	}
	if len(p.Heading) != 2 || p.Heading[0] != "Technical provisions" || p.Heading[1] != "Scenario-based approach · deal_7" {
		t.Errorf("the groups: %q", p.Heading)
	}
	valuationRuleCheck(e, "Results after a run")
	e.vpResultsShot("val_results")

	// New close… from the footer: the dialog; Cancel leaves the close.
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.click("dialog[open]", "Cancel")
	e.wait(`!document.querySelector("dialog[open]")`)

	// A blank modified ECR: the risk margin not calculated; dashes, the
	// note's line linking to Capital.
	setupFile := filepath.Join(dir, "reporting/setup.yaml")
	raw, _ := os.ReadFile(setupFile)
	blank := strings.Replace(string(raw), "    ecr: {entities: {reinsurer_a: 5000}}\n", "", 1)
	if blank == string(raw) {
		t.Fatal("the fixture's ECR line moved")
	}
	os.WriteFile(setupFile, []byte(blank), 0o644)
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-done-note]') && !!document.querySelector("[data-requirement]")`)
	e.js(readResults, &p)
	if p.Notes != 1 || len(p.Missing) == 0 || len(p.Links) == 0 || p.Links[0] != "#/valuation/ebs/capital" {
		t.Fatalf("the note: %d %q %q", p.Notes, p.Missing, p.Links)
	}
	if p.Lines[0][5] != "—" || p.Lines[2][5] != "—" || p.Values[0][2] != "" {
		t.Errorf("the risk margin's cells: %q %q", p.Lines, p.Values)
	}
	valuationRuleCheck(e, "Results with a blank input")
	e.vpResultsShot("val_results_blank_input")
	e.clickSel("[data-requirement-link]")
	e.wait(`location.hash === "#/valuation/ebs/capital" && document.getElementById("page-title").textContent === "Capital"`)

	// New close… from the footer, made: Results is the new close's, not
	// run, the earlier close's figures not shown as its own.
	e.open("/valuation/ebs/results")
	e.wait(`!!document.getElementById("results-new-close")`)
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	var date string
	e.js(`document.querySelector("dialog[open] [data-close-input]").value`, &date)
	e.click("dialog[open]", "Create close")
	e.wait(`(document.getElementById("results-empty")?.textContent || "") === ` + jsString("The "+date+" close has not been run yet. Run it to see its results."))
	e.js(readResults, &p)
	if len(p.Lines) != 0 || p.Status != "Valuation date "+date+" · not run" {
		t.Fatalf("the new close: %+v", p)
	}
	e.noErrors("Results")
}

// Results of a valuation of two entities (testdata/reporting/ebs_two's
// both.yaml): each entity's blocks and total grouped under its name.
func TestValuationResultsTwoEntities(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ebs/projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: out\n", func(td string) {
		dir := filepath.Join(td, "reporting/ebs")
		repo, _ := filepath.Abs("../../..")
		two := filepath.Join(repo, "testdata/reporting/ebs_two")
		_ = filepath.WalkDir(two, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(two, path)
			raw, _ := os.ReadFile(path)
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755)
			return os.WriteFile(filepath.Join(dir, rel), raw, 0o644)
		})
		model := filepath.Join(dir, "projection.yaml")
		raw, _ := os.ReadFile(model)
		os.WriteFile(model, []byte(strings.Replace(string(raw), "valuations: [{name: ebs, file: reporting/setup.yaml}]", "valuations: [{name: both, file: reporting/both.yaml}]", 1)), 0o644)
	})
	dir := filepath.Join(e.td, "reporting/ebs")
	ebsFirstClose(t, dir, "both", "2026-01-31")
	e.open("/valuation/both/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="done"]') && !!document.querySelector(".kr-amounts")`)
	var p resultsPage
	e.js(readResults, &p)
	var shape []string
	for _, l := range p.Lines {
		shape = append(shape, strings.Join(l, "|"))
	}
	got := strings.Join(shape, "\n")
	if len(p.Lines) != 6 || p.Lines[0][0] != "reinsurer_a" || p.Lines[1][1] != "deal_7" || p.Lines[2][1] != "Total" || p.Lines[3][0] != "company_b" || p.Lines[4][1] != "general" || p.Lines[5][1] != "Total" {
		t.Fatalf("grouped by entity:\n%s", got)
	}
	valuationRuleCheck(e, "Results of two entities")
	e.vpResultsShot("val_results_two_entities")
}
