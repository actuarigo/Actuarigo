//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A valuation stands on its own (PF1d): on testdata/reporting/ebs_two's two
// entities, one valuation each, Company B's valuation is given no asset
// file, so Reinsurer A's deferred annuity, which credits off its assets'
// earned rate, cannot be prepared for it. Company B's Results page still
// runs its valuation and shows its technical provisions.
func TestValuationRunsBesideAnotherEntitysBrokenLine(t *testing.T) {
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
		os.WriteFile(model, []byte(strings.Replace(string(raw), "valuations: [{name: ebs, file: reporting/setup.yaml}]",
			"valuations: [{name: reinsurer_a_ebs, file: reporting/re.yaml}, {name: company_b_ebs, file: reporting/life.yaml}]", 1)), 0o644)
		life := filepath.Join(dir, "reporting/life.yaml")
		raw, _ = os.ReadFile(life)
		if !strings.Contains(string(raw), "financials: ../financials.yaml\n") {
			t.Fatal("the fixture's life.yaml no longer gives financials")
		}
		os.WriteFile(life, []byte(strings.Replace(string(raw), "financials: ../financials.yaml\n", "", 1)), 0o644)
	})
	dir := filepath.Join(e.td, "reporting/ebs")
	ebsFirstClose(t, dir, "company_b_ebs", "2026-01-31")
	e.open("/valuation/company_b_ebs/results")
	e.wait(`!!document.getElementById("valuation-run") && !document.getElementById("valuation-run").disabled`)
	e.clickSel("#valuation-run")
	e.wait(`!!document.querySelector('#runpanel [data-state="done"]') && !!document.querySelector(".kr-amounts")`)
	var p resultsPage
	e.js(readResults, &p)
	var shape []string
	for _, l := range p.Lines {
		shape = append(shape, strings.Join(l, "|"))
	}
	if len(p.Lines) != 2 || p.Lines[0][1] != "general" || !strings.Contains(shape[1], "company_b") {
		t.Fatalf("Company B's technical provisions:\n%s", strings.Join(shape, "\n"))
	}
	if p.Values[0][0] == "" {
		t.Errorf("no amount for the general block: %v", p.Values)
	}
	balances := closeBalances(t, filepath.Join(dir, "reporting/life_closes"), "2026-01-31")
	if balances["general/tp"] == "" {
		t.Errorf("the close's balances: %v", balances)
	}
	valuationRuleCheck(e, "Results beside another entity's broken line")
}
