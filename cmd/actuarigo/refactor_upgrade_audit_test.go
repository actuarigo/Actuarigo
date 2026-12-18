//go:build audit

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditUpgradeScenariosHonorsInheritedFinancials(t *testing.T) {
	dir := t.TempDir()
	interest, err := filepath.Abs("../../testdata/assets/interest_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "base"), 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"projection.yaml":      "valuation_date: 2026-01-31\nhorizon_years: 1\ntime_step: monthly\n",
		"financials.yaml":      "extends: base/financials.yaml\ninitial_surplus: 100\n",
		"base/financials.yaml": "format_version: 2\ninvestment_income: asset_portfolio\nassets: pool.yaml\ninitial_surplus: 0\n",
		"base/pool.yaml":       "format_version: 2\ninforce: holdings.csv\nvaluation_date: 2026-01-31\ninvestment_expense: 0.001\ndefaults: {rate: 0.002, method: haircut}\ninterest_scenarios: " + filepath.ToSlash(interest) + "\nscenario: 1\nstrategy: none\n",
		"base/holdings.csv":    "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread\nB1,fixed,1000000,980000,990000,0.05,2,2031-08-31,,\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	proj := filepath.Join(dir, "projection.yaml")
	if err := upgradeScenarios([]string{"-financials", filepath.Join(dir, "financials.yaml"), proj}); err != nil {
		t.Fatal(err)
	}
	// The inherited financials sets one asset pool. Its only scenario is 1, so
	// the upgrade must write the interest file and scenario 1 to the projection,
	// and erase the two scenario settings in that pool.
	p, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	a, err := os.ReadFile(filepath.Join(dir, "base", "pool.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(p), "scenarios:") || !strings.Contains(string(p), filepath.Base(interest)) || !strings.Contains(string(p), "run: 1") || strings.Contains(string(a), "interest_scenarios:") || strings.Contains(string(a), "scenario:") {
		t.Fatalf("upgrade should move the inherited asset file's scenario into the projection. Projection:\n%s\nPool:\n%s", p, a)
	}
}
