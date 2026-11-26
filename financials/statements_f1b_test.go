package financials

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestLineFolderTotalF1b: a line folder's ALL (Config.LineFolder) earns
// what the company file gives the line's row, the line's reserves at the
// start of each month times the stand-alone portfolio's earned rate:
// month 1 earns OpeningReserve × EarnedRate(0) and month k+1 earns
// Reserves[k−1] × EarnedRate(k). It carries no holdings, no opening-cash
// note and no opening-asset scaling: only the company's ALL projects the
// portfolio.
func TestLineFolderTotalF1b(t *testing.T) {
	cfg, err := LoadConfig("../testdata/financials_assets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	a, starts := sample()
	// Opening liabilities far from the holdings: the company's ALL scales
	// them (opening_assets.scale_to) and notes it.
	a.OpeningReserve = 1e7
	for k := range a.Reserves {
		a.Reserves[k] = 1e7 + 1000*float64(k+1)
	}
	company := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
	if company.Portfolio == nil || len(company.Notes) == 0 {
		t.Fatalf("company ALL: portfolio %v, notes %q", company.Portfolio != nil, company.Notes)
	}
	row := mustBuild(t, "fda", a, starts, cfg, 0)
	line := cfg.ForLineFolder()
	if cfg.LineFolder || !line.LineFolder {
		t.Fatal("ForLineFolder must copy the config")
	}
	s := mustBuild(t, projection.TotalGroup, a, starts, line, 0)
	if s.Portfolio != nil || len(s.Notes) != 0 || s.OpeningAssetScale != 0 {
		t.Fatalf("line folder ALL: portfolio %v, notes %q, scale %v", s.Portfolio != nil, s.Notes, s.OpeningAssetScale)
	}
	alone, err := cfg.standalone(starts[0].AddDate(0, 0, -1), a.Len())
	if err != nil {
		t.Fatal(err)
	}
	prev := a.OpeningReserve
	for k := 0; k < s.Len(); k++ {
		if want := prev * alone.EarnedRate(k); s.InvestmentIncome[k] != want || s.InvestmentIncome[k] != row.InvestmentIncome[k] {
			t.Fatalf("month %d: line folder ALL earns %v, want %v (the line's row %v)", k+1, s.InvestmentIncome[k], want, row.InvestmentIncome[k])
		}
		if s.Assets[k] != row.Assets[k] || s.InvestmentExpenses[k] != 0 || s.DefaultLosses[k] != 0 {
			t.Fatalf("month %d: assets %v, the line's row %v; expenses %v, defaults %v", k+1, s.Assets[k], row.Assets[k], s.InvestmentExpenses[k], s.DefaultLosses[k])
		}
		prev = a.Reserves[k]
	}
}
