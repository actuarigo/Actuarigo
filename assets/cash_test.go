package assets

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// loadWith loads the fixture with extra YAML appended (a key replaced when
// the extra sets it), from a copy in a temporary folder.
func loadWith(t *testing.T, extra string) *Config {
	t.Helper()
	c, err := loadWithErr(t, extra)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// loadWithErr is loadWith returning the load's error.
func loadWithErr(t *testing.T, extra string) (*Config, error) {
	t.Helper()
	dir := t.TempDir()
	td, err := filepath.Abs("../testdata/assets")
	if err != nil {
		t.Fatal(err)
	}
	// The bond fixture as the old single asset file gave it (written here
	// since that file is converted, TD1c; legacyPool converts it again).
	body := "format_version: 2\ninforce: asset_inforce.csv\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0.0010\n" +
		"defaults:\n  rate: 0.0020\n  method: haircut\ninterest_scenarios: interest_scenarios.yaml\nscenario: 1\nstrategy: none\n" +
		"opening_assets: {scale_to: liabilities_plus_surplus}\n"
	body = strings.Replace(body, "inforce: asset_inforce.csv", "inforce: "+filepath.Join(td, "asset_inforce.csv"), 1)
	body = strings.Replace(body, "interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+filepath.Join(td, "interest_scenarios.yaml"), 1)
	body = strings.Replace(body, "opening_assets: {scale_to: liabilities_plus_surplus}", "", 1) // the holdings as given
	for _, line := range strings.Split(extra, "\n") {
		if k, _, ok := strings.Cut(line, ":"); ok && !strings.HasPrefix(line, " ") {
			// drop the fixture's own top-level key of that name, and its block
			var keep []string
			skip := false
			for _, l := range strings.Split(body, "\n") {
				if strings.HasPrefix(l, k+":") {
					skip = true
					continue
				}
				if skip && strings.HasPrefix(l, " ") {
					continue
				}
				skip = false
				keep = append(keep, l)
			}
			body = strings.Join(keep, "\n")
		}
	}
	p := filepath.Join(dir, "assets.yaml")
	if err := os.WriteFile(p, []byte(body+"\n"+extra+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return legacyPool(p, LoadOptions{})
}

func same(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Float64bits(a[i]) != math.Float64bits(b[i]) {
			return false
		}
	}
	return true
}

func TestCashWithoutRateIsUnchanged(t *testing.T) {
	liab := make([]float64, 130)
	for k := range liab {
		liab[k] = 500 - 30*float64(k)
	}
	base := project(t, load(t), liab)
	r := project(t, loadWith(t, "cash: {minimum: 0}"), liab)
	for name, pair := range map[string][2][]float64{
		"cash": {base.Cash, r.Cash}, "nii": {base.NetInvestmentIncome, r.NetInvestmentIncome}, "book": {base.BookValue, r.BookValue},
		"mv": {base.MarketValue, r.MarketValue},
	} {
		if !same(pair[0], pair[1]) {
			t.Fatalf("%s moved with a cash block that has no rate", name)
		}
	}
	for k := range r.CashInterest {
		if r.CashInterest[k] != 0 || r.BorrowingCost[k] != 0 {
			t.Fatalf("month %d: cash interest %v, borrowing %v", k+1, r.CashInterest[k], r.BorrowingCost[k])
		}
	}
}

func TestCashFixedRate(t *testing.T) {
	c := loadWith(t, "cash: {rate: 0.03}")
	if c.Cash.BorrowingRate == nil || !near(c.Cash.BorrowingRate.Rate, 0.05, 1e-15) {
		t.Fatalf("default borrowing rate %+v, want rate + 0.02", c.Cash.BorrowingRate)
	}
	r := project(t, c, nil)
	j := math.Pow(1.03, 1.0/12) - 1
	if !near(r.CashInterest[0], 1000*j, 1e-12) {
		t.Fatalf("month 1 cash interest %v, want %v", r.CashInterest[0], 1000*j)
	}
	if !near(r.CashInterest[5], r.Cash[4]*j, 1e-12) {
		t.Fatalf("month 6 cash interest %v on %v", r.CashInterest[5], r.Cash[4])
	}
	base := project(t, load(t), nil)
	for k := 0; k < r.Len(); k++ {
		if !near(r.NetInvestmentIncome[k], base.NetInvestmentIncome[k]+r.CashInterest[k], 1e-12) {
			t.Fatalf("month %d: NII %v, want the bonds' %v + cash interest %v", k+1, r.NetInvestmentIncome[k], base.NetInvestmentIncome[k], r.CashInterest[k])
		}
		if want := r.TotalAssets(k-1) + r.NetInvestmentIncome[k]; !near(r.TotalAssets(k), want, 1e-12) {
			t.Fatalf("month %d: assets do not roll forward", k+1)
		}
	}
	// Cash counts in the earned rate's base once it earns.
	if want := r.NetInvestmentIncome[0] / r.TotalAssets(-1); !near(r.EarnedRate(0), want, 1e-12) {
		t.Fatalf("earned rate %v, want %v", r.EarnedRate(0), want)
	}
}

func TestCashRateSource(t *testing.T) {
	c := loadWith(t, "cash: {rate: {tenor: 3m, scalar: 1.0, spread: -0.0025}}")
	r := project(t, c, nil)
	// The 3m rate is 4% at the valuation date and 4.5% from month 12.
	if want := 1000 * (math.Pow(1.0375, 1.0/12) - 1); !near(r.CashInterest[0], want, 1e-12) {
		t.Fatalf("month 1 cash interest %v, want %v", r.CashInterest[0], want)
	}
	if want := r.Cash[11] * (math.Pow(1.0425, 1.0/12) - 1); !near(r.CashInterest[12], want, 1e-12) {
		t.Fatalf("month 13 cash interest %v, want %v", r.CashInterest[12], want)
	}
}

func TestCashBorrowing(t *testing.T) {
	c := loadWith(t, "cash: {rate: 0.03, borrowing_rate: 0.06}")
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 3, OpeningCash: -1e6})
	if err != nil {
		t.Fatal(err)
	}
	if want := 1e6 * (math.Pow(1.06, 1.0/12) - 1); !near(r.BorrowingCost[0], want, 1e-12) || r.CashInterest[0] != 0 {
		t.Fatalf("month 1 borrowing cost %v, want %v (interest %v)", r.BorrowingCost[0], want, r.CashInterest[0])
	}
	if !near(r.NetInvestmentIncome[0], r.InterestIncome[0]+r.Amortization[0]-r.InvestmentExpenses[0]-r.DefaultLosses[0]-r.BorrowingCost[0], 1e-12) {
		t.Fatalf("borrowing cost is not in net investment income")
	}
}

func TestCashLoadErrors(t *testing.T) {
	for extra, want := range map[string]string{
		"cash: {rate: 5}":                          "looks wrong",
		"cash: {rate: {tenor: 7y}}":                "not in the interest rate scenarios",
		"cash: {rate: {scalar: 1}}":                "give a rate",
		"cash: {minimum: -1}":                      "cash.minimum = -1 must not be negative",
		"cash: {rate: 0.03, interest: 1}":          "interest",
		"cash: {rate: {rate: 0.03, spread: 0.01}}": "scalar and spread",
	} {
		dir := t.TempDir()
		td, _ := filepath.Abs("../testdata/assets")
		body := "inforce: " + filepath.Join(td, "asset_inforce.csv") + "\nvaluation_date: \"2026-01-31\"\ninvestment_expense: 0.001\n" +
			"defaults: {rate: 0.002, method: haircut}\nstrategy: none\ninterest_scenarios: " + filepath.Join(td, "interest_scenarios.yaml") + "\n" + extra + "\n"
		p := filepath.Join(dir, "a.yaml")
		os.WriteFile(p, []byte(body), 0o644)
		if _, err := legacyPool(p, LoadOptions{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", extra, err, want)
		}
	}
}
