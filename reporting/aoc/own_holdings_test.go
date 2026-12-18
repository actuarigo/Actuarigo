package aoc

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// A Bermuda valuation must be able to close and explain the quarter even
// if a separate US entity's holdings are stale.
func TestEBSCloseReadsOnlyOwnHoldings(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	dir, m := twoEntities(t)
	lightOwnHoldingsValuation(t, dir)
	edit(t, filepath.Join(dir, "entities.yaml"), "label: Company B", "label: US Company B")
	foreign := filepath.Join(dir, "assets/holdings_life.csv")
	edit(t, foreign, "2031-01-31", "2025-12-31")

	f := twoFolder(t, m, "reinsurer_a_ebs")
	jan, res := twoClose(t, f, m, "2026-01-31", "")
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("opening close: open %v, failed %v", res.Open, res.Failed)
	}
	assertOwnHoldings := func(p *period.Period) {
		t.Helper()
		if !slices.Equal(p.Meta.Entities, []string{"reinsurer_a"}) {
			t.Errorf("close %s records entities %v, want only Bermuda", p.Date, p.Meta.Entities)
		}
		inputs, err := p.Inputs()
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range inputs {
			if in.File == foreign {
				t.Errorf("close %s captured another entity's holdings: %s", p.Date, in.File)
			}
		}
	}
	assertOwnHoldings(jan)
	t.Log("opening close ignored the US holding")
	signClose(t, f, jan)
	apr, res := twoClose(t, f, m, "2026-04-30", "2026-01-31")
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("next close: open %v, failed %v", res.Open, res.Failed)
	}
	assertOwnHoldings(apr)
	movements := ebsRead(t, filepath.Join(apr.Dir, period.MovementsFile))
	if !strings.Contains(movements, "reinsurer_a") || !strings.Contains(movements, Expected) || strings.Contains(movements, "company_b") {
		t.Fatalf("expected Bermuda-only analysis of change, got:\n%s", movements)
	}
}

// A shared file may contain two companies' holdings. The segment column
// identifies the other company's rows before the close reads their terms.
func TestEBSCloseSkipsForeignSharedHoldingsRows(t *testing.T) {
	dir, m := twoEntities(t)
	lightOwnHoldingsValuation(t, dir)
	proj := ebsRead(t, m.Projection)
	const otherPortfolio = "  - name: fw_8\n    assumptions: assets/assumptions.yaml\n    classes:\n      - {name: fw_8, file: assets/holdings_life.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}\n"
	if !strings.Contains(proj, otherPortfolio) {
		t.Fatal("fixture no longer declares the second portfolio")
	}
	write(t, m.Projection, strings.Replace(proj, otherPortfolio, "", 1))
	segments := filepath.Join(dir, "segments.yaml")
	edit(t, segments, "portfolios: [fw_7]", "portfolios: [fw_7], where: {segment: bermuda}")
	edit(t, segments, "portfolios: [fw_8]", "portfolios: [fw_7], where: {segment: us}")
	format := filepath.Join(dir, "assets/layout.yaml")
	write(t, format, ebsRead(t, format)+"  segment: {column: segment}\n")
	holding := filepath.Join(dir, "assets/holdings.csv")
	rows := strings.Split(strings.TrimSpace(ebsRead(t, holding)), "\n")
	rows[0] += ",segment"
	for i := range rows[1:] {
		rows[i+1] += ",bermuda"
	}
	otherRows := strings.Split(strings.TrimSpace(ebsRead(t, filepath.Join(dir, "assets/holdings_life.csv"))), "\n")
	rows = append(rows, strings.Replace(otherRows[1], "2031-01-31", "2025-12-31", 1)+",us")
	write(t, holding, strings.Join(rows, "\n")+"\n")

	f := twoFolder(t, m, "reinsurer_a_ebs")
	_, res := twoClose(t, f, m, "2026-01-31", "")
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("shared holdings close: open %v, failed %v", res.Open, res.Failed)
	}
}

// The regressions exercise file selection and the held portfolio roll, not
// the scenario-based solve. A short standard-approach valuation suffices.
func lightOwnHoldingsValuation(t *testing.T, dir string) {
	t.Helper()
	val := filepath.Join(dir, "reporting/re.yaml")
	edit(t, val, "horizon_years: 30", "horizon_years: 5")
	edit(t, val, "bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: {default: standard}")
}
