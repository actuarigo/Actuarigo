//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/goccy/go-yaml"
)

// AM6a: the starter example with one holding of each asset kind
// (testdata/examples_legacy/assets_coverage/), end to end in the GUI.

// newCoverageStarterEnv is a server on a copy of the coverage starter (its
// tables beside it, as its paths expect), its run file the starter's with
// the results in out. The mortgage loan and structured classes (AC1) and
// their holdings formats are taken out, and the CMBS, CLO and ABS files
// joined into one structured file with a structure column, for the test to
// load them again.
func newCoverageStarterEnv(t *testing.T) (*env, string, string) {
	t.Helper()
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "testdata", "examples_legacy", "assets_coverage")
	copyExcept(t, filepath.Join("../../..", "testdata", "examples_legacy", "assets_coverage"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	p := filepath.Join(model, "projection.yaml")
	raw, _ := os.ReadFile(p)
	var kept []string
	skip := false
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(l, "      - name: ") {
			skip = !strings.HasSuffix(l, "- name: Bonds")
		} else if !strings.HasPrefix(l, "       ") {
			skip = false
		}
		if !skip {
			kept = append(kept, l)
		}
	}
	os.WriteFile(p, []byte(strings.Join(kept, "\n")), 0o644)
	os.Remove(filepath.Join(model, "formats", "assets", "coverage_mortgages.yaml"))
	var structured []string
	for _, s := range []string{"cmbs", "clo", "abs"} {
		os.Remove(filepath.Join(model, "formats", "assets", "coverage_"+s+".yaml"))
		f := filepath.Join(model, "assets", s+".csv")
		b, _ := os.ReadFile(f)
		lines := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(structured) == 0 {
			structured = append(structured, "structure,"+lines[0])
		}
		structured = append(structured, s+","+lines[1])
		os.Remove(f)
	}
	os.WriteFile(filepath.Join(model, "assets", "structured.csv"), []byte(strings.Join(structured, "\n")+"\n"), 0o644)
	out := filepath.Join(dir, "out")
	run, _ := os.ReadFile(filepath.Join(model, "run.yaml"))
	run = []byte(strings.Replace(string(run), "out: ../../../output/starter_assets_coverage", "out: "+out, 1))
	runFile := filepath.Join(model, "e2e_run.yaml")
	os.WriteFile(runFile, run, 0o644)
	return startServer(t, bin, model, userDirs{config: filepath.Join(dir, "config"), home: dir}, nil, func(s *gui.Server) { s.OpenRunFile(runFile) }), model, out
}

// addThroughWizard adds a file of record to the coverage portfolio from
// Holdings › Add, through a new format set up in the wizard from the
// file itself, and waits for it on the card.
func (e *env) addThroughWizard(record, file string) {
	e.t.Helper()
	e.open("/assets/holdings?portfolio=coverage")
	e.clickSel(`[data-add="coverage"][data-add-record="` + record + `"]`)
	e.pickPath(file)
	e.wait(`!!document.getElementById("add-format")`)
	e.js(`(() => { const s = document.getElementById("add-format"); s.value = "new"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.dialogNext("Its format")
	e.wait(`location.hash.startsWith("#/assets/formats/new?record=` + record + `") && !!document.querySelector('#step-2 [data-record-fixed="` + record + `"]') && !!document.getElementById("w-name")`)
	e.js(`(async () => { `+wizJS+`
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		await settled();
		await until(() => !q("#w-save").disabled, "save");
		await click("#w-save");
		return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/assets/holdings") && !!document.querySelector('#holdings-coverage [data-record="` + record + `"]')`)
}

// The coverage starter in the GUI: its mortgage loan file and its
// structured file loaded through the holdings wizard (the penalties file
// through the starter's own format), the yellow line's banner for the BBB
// CLO, a run, and the new asset columns in the outputs.
func TestStarterAssetsCoverage(t *testing.T) {
	e, model, out := newCoverageStarterEnv(t)
	assets := filepath.Join(model, "assets")
	e.open("/assets/holdings?portfolio=coverage")
	e.wait(`!!document.querySelector('#holdings-coverage [data-record="bond_holdings"]')`)

	e.addThroughWizard("mortgage_holdings", filepath.Join(assets, "mortgages.csv"))
	e.clickSel(`[data-add="coverage"][data-add-record="mortgage_penalties"]`)
	e.pickPath(filepath.Join(assets, "mortgage_penalties.csv"))
	e.wait(`!!document.getElementById("add-format")`)
	var pick string
	e.js(`document.getElementById("add-format").value`, &pick)
	if !strings.HasSuffix(pick, "coverage_mortgage_penalties.yaml") {
		t.Errorf("the penalties file is offered %q first", pick)
	}
	e.dialogNext("Its format")
	e.wait(`!!document.querySelector('#holdings-coverage [data-record="mortgage_penalties"]')`)
	e.addThroughWizard("structured_holdings", filepath.Join(assets, "structured.csv"))
	for _, f := range []string{"mortgages.yaml", "structured.yaml"} {
		if _, err := os.Stat(filepath.Join(model, "formats", "assets", f)); err != nil {
			t.Errorf("the wizard's format %s: %v", f, err)
		}
	}
	// Each file added is a class of its own, the penalties beside the
	// loans (AC1). The class pages that set a class's assumptions file
	// come with AC2a: the loans take the example's file here.
	var m struct {
		Portfolios []map[string]any `yaml:"asset_portfolios"`
	}
	proj := filepath.Join(model, "projection.yaml")
	raw, _ := os.ReadFile(proj)
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil || yaml.Unmarshal(raw, &m) != nil || len(m.Portfolios) != 1 {
		t.Fatalf("the model: %v", err)
	}
	classes, _ := m.Portfolios[0]["classes"].([]any)
	var names []string
	for _, c := range classes {
		k := c.(map[string]any)
		names = append(names, k["name"].(string))
		if k["file"] == "assets/mortgages.csv" {
			k["assumptions"] = "assets/mortgage_assumptions.yaml"
			if cs, _ := k["companions"].([]any); len(cs) != 1 {
				t.Errorf("the loans' companions %v", k["companions"])
			}
		}
	}
	if strings.Join(names, " ") != "Bonds mortgages structured" {
		t.Errorf("the classes %v", names)
	}
	doc["asset_portfolios"] = m.Portfolios
	out2, _ := yaml.Marshal(doc)
	os.WriteFile(proj, out2, 0o644)

	// The yellow line: the BBB CLO, on the card and in the table.
	e.wait(`!!document.querySelector('[data-yellow-line="coverage"]')`)
	var note string
	e.js(`document.querySelector('[data-yellow-line="coverage"]').textContent`, &note)
	if !strings.Contains(note, "1 structured holding") || !strings.Contains(note, "rated below A") {
		t.Errorf("the banner: %q", note)
	}
	rows := e.tableRows("coverage")
	for _, id := range []string{"B_BULLET", "B_SINKER", "B_SCHEDULE", "B_CALLABLE", "LOAN_OFFICE", "LOAN_FLOAT", "CMBS_AA", "CLO_BBB", "ABS_AUTO"} {
		if rows[id] == nil {
			t.Errorf("the holdings table has no %s: %v", id, rows)
		}
	}
	e.screenshot("am6a_holdings")
	if e.t.Failed() {
		return
	}

	// The run, and the new columns in asset_cashflows.csv's first rows.
	e.runFromPage(out)
	e.clickSel("#runpanel-results")
	e.wait(`!!document.querySelector(".outgroup") && [...document.querySelectorAll("#main a")].some((a) => a.firstChild && a.firstChild.textContent === "asset_cashflows.csv")`)
	e.js(`([...document.querySelectorAll("#main a")].find((a) => a.firstChild && a.firstChild.textContent === "asset_cashflows.csv").click(), true)`, nil)
	e.wait(`!!document.querySelector('[data-file="asset_cashflows.csv"] table tr')`)
	var head []string
	e.js(`[...document.querySelector('[data-file="asset_cashflows.csv"] table tr').children].map((c) => c.textContent)`, &head)
	for _, c := range []string{"scheduled_principal", "prepayment", "called_principal", "prepayment_penalties", "call_gains", "extended_principal", "extended_balance_eom"} {
		if !strings.Contains(strings.Join(head, ","), c) {
			t.Errorf("asset_cashflows.csv has no %s column: %v", c, head)
		}
	}
	e.noErrors("coverage starter")
}
