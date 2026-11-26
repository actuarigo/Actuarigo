package financials

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// taxedConfig is the shipped NIER config with a 21% tax rate and the tax
// reserve at 92.81% of the reserve.
func taxedConfig(t *testing.T, path string) *Config {
	t.Helper()
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.TaxRate, cfg.TaxReserveFactor = 0.21, 0.9281
	return cfg
}

// Income tax on the NIER basis, each month by hand: the tax reserve is the
// factor times the reserves carried, taxable income is pre-tax income with
// the reserve increase restated on the tax reserve, the tax is the rate
// times it (negative on a loss), and surplus moves by net income. The
// pre-tax lines are those of the statement without tax.
func TestIncomeTax(t *testing.T) {
	cfg := taxedConfig(t, "../testdata/financials.yaml")
	a, starts := sample()
	a.DeathBenefits[5] += 400 // a loss month
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, 100)
	plain := *cfg
	plain.TaxRate = 0
	u := mustBuild(t, projection.TotalGroup, a, starts, &plain, 100)
	if !s.Taxed || u.Taxed || u.IncomeTax != nil {
		t.Fatalf("taxed %v, untaxed %v", s.Taxed, u.Taxed)
	}
	if !near(s.OpeningTaxReserves, 0.9281*1020, 1e-12) {
		t.Fatalf("opening tax reserve %v", s.OpeningTaxReserves)
	}
	loss := false
	before, surplus, paid := s.OpeningReserves, s.OpeningSurplus, 0.0
	for k := 0; k < s.Len(); k++ {
		if s.PreTaxIncome[k] != u.PreTaxIncome[k] || s.InvestmentIncome[k] != u.InvestmentIncome[k] || s.Reserves[k] != u.Reserves[k] {
			t.Fatalf("month %d: the tax moved a pre-tax line", k+1)
		}
		taxable := s.PreTaxIncome[k] + (s.Reserves[k] - before) - 0.9281*(s.Reserves[k]-before)
		if !near(s.TaxReserves[k], 0.9281*s.Reserves[k], 1e-12) || !near(s.TaxableIncome[k], taxable, 1e-9) ||
			!near(s.IncomeTax[k], 0.21*taxable, 1e-9) || !near(s.NetIncome[k], s.PreTaxIncome[k]-0.21*taxable, 1e-9) {
			t.Fatalf("month %d: tax reserve %v, taxable %v (want %v), tax %v, net income %v", k+1, s.TaxReserves[k], s.TaxableIncome[k], taxable, s.IncomeTax[k], s.NetIncome[k])
		}
		loss = loss || s.IncomeTax[k] < 0
		if !near(s.Surplus[k]-surplus, s.NetIncome[k], 1e-9) {
			t.Fatalf("month %d: surplus change %v, net income %v", k+1, s.Surplus[k]-surplus, s.NetIncome[k])
		}
		// The tax is paid from the assets: they trail the untaxed
		// statement's by the tax paid so far.
		paid += s.IncomeTax[k]
		if !near(u.Assets[k]-s.Assets[k], paid, 1e-9) {
			t.Fatalf("month %d: assets %v, untaxed %v, tax paid %v", k+1, s.Assets[k], u.Assets[k], paid)
		}
		before, surplus = s.Reserves[k], s.Surplus[k]
	}
	if !loss {
		t.Fatal("no month with a negative tax: the test has no loss")
	}
	// The years add the months, and carry the year-end tax reserve.
	tax := 0.0
	for _, y := range s.Annual() {
		tax += y.IncomeTax
		if !near(y.NetIncome, y.PreTaxIncome-y.IncomeTax, 1e-9) {
			t.Fatalf("%d: net income %v, pre-tax %v, tax %v", y.Year, y.NetIncome, y.PreTaxIncome, y.IncomeTax)
		}
	}
	if years := s.Annual(); !near(tax, paid, 1e-9) || years[len(years)-1].TaxReserves != s.TaxReserves[s.Len()-1] || s.OpeningYear().TaxReserves != s.OpeningTaxReserves {
		t.Fatalf("annual tax %v, monthly %v", tax, paid)
	}
}

// A factor of 1 (the blank) taxes pre-tax income itself; a rate of 0 (the
// blank) is the statement without the key, whatever the factor.
func TestIncomeTaxBlanks(t *testing.T) {
	cfg := taxedConfig(t, "../testdata/financials.yaml")
	a, starts := sample()
	cfg.TaxReserveFactor = 1
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, 0)
	for k := 0; k < s.Len(); k++ {
		if s.TaxableIncome[k] != s.PreTaxIncome[k] || s.TaxReserves[k] != s.Reserves[k] {
			t.Fatalf("month %d: taxable %v, pre-tax %v", k+1, s.TaxableIncome[k], s.PreTaxIncome[k])
		}
	}
	plain, err := LoadConfig("../testdata/financials.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want := mustBuild(t, projection.TotalGroup, a, starts, plain, 0)
	cfg.TaxRate, cfg.TaxReserveFactor = 0, 0.9281
	if got := mustBuild(t, projection.TotalGroup, a, starts, cfg, 0); !reflect.DeepEqual(got, want) {
		t.Fatal("a tax rate of 0 changed the statement")
	}
}

// The tax keys load, a blank is no tax and the reserve itself, and values
// that cannot be meant are refused.
func TestIncomeTaxConfig(t *testing.T) {
	base, _ := os.ReadFile("../testdata/financials.yaml")
	load := func(extra string) (*Config, error) {
		p := filepath.Join(t.TempDir(), "f.yaml")
		os.WriteFile(p, []byte(string(base)+extra), 0o644)
		return LoadConfig(p)
	}
	for extra, want := range map[string][2]float64{
		"":                                      {0, 1},
		"tax:\n":                                {0, 1},
		"tax: {rate: , tax_reserve_factor: }\n": {0, 1},
		"tax: {rate: 0.21}\n":                   {0.21, 1},
		"tax: {rate: 0.21, tax_reserve_factor: 0.9281}\n": {0.21, 0.9281},
		"tax: {tax_reserve_factor: 0.9281}\n":             {0, 0.9281},
	} {
		cfg, err := load(extra)
		if err != nil {
			t.Fatalf("%q: %v", extra, err)
		}
		if cfg.TaxRate != want[0] || cfg.TaxReserveFactor != want[1] {
			t.Fatalf("%q: rate %v, factor %v", extra, cfg.TaxRate, cfg.TaxReserveFactor)
		}
		if on := strings.Contains(cfg.TaxBasis(), "income tax 21.00%"); on != (want[0] != 0) || (!on && cfg.TaxBasis() != "") {
			t.Fatalf("%q: tax basis %q", extra, cfg.TaxBasis())
		}
	}
	for extra, want := range map[string]string{
		"tax: {rate: 21}\n":                  "tax.rate",
		"tax: {rate: -0.1}\n":                "tax.rate",
		"tax: {tax_reserve_factor: 92.81}\n": "tax.tax_reserve_factor",
		"tax: {rates: 0.21}\n":               "rates",
	} {
		if _, err := load(extra); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: err %v, want mention of %q", extra, err, want)
		}
	}
}

// With an asset portfolio the company's tax leaves the portfolio's cash at
// the end of each month, so the balance sheet's assets are still the
// portfolio, the tax is the rate times taxable income on the portfolio's
// own income and gains, and surplus moves by net income; with and without
// a strategy that trades. A sub-group pays tax on the earned rate's income.
func TestIncomeTaxAssetPortfolio(t *testing.T) {
	for _, kind := range []string{"", "_trading", "_mix"} {
		path := "../testdata/financials_assets" + kind + ".yaml"
		cfg := taxedConfig(t, path)
		a, starts := sample()
		a.OpeningReserve = 6e6
		for k := range a.Reserves {
			a.Reserves[k] = 6e6 - 20000*float64(k+1)
			a.DeathBenefits[k] += 60000
		}
		s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
		u := mustBuild(t, projection.TotalGroup, a, starts, must(LoadConfig(path)), cfg.InitialSurplus)
		p := s.Portfolio
		before, surplus, moved := s.OpeningReserves, s.OpeningSurplus, false
		for k := 0; k < s.Len(); k++ {
			taxable := s.PreTaxIncome[k] + (1-0.9281)*(s.Reserves[k]-before)
			if !near(s.IncomeTax[k], 0.21*taxable, 1e-9) || s.IncomeTax[k] == 0 {
				t.Fatalf("%s month %d: tax %v, want %v", kind, k+1, s.IncomeTax[k], 0.21*taxable)
			}
			if !near(s.Assets[k], p.TotalAssets(k), 1e-9) {
				t.Fatalf("%s month %d: assets %v, portfolio %v", kind, k+1, s.Assets[k], p.TotalAssets(k))
			}
			if !near(s.Surplus[k]-surplus, s.NetIncome[k], 1e-9) {
				t.Fatalf("%s month %d: surplus change %v, net income %v", kind, k+1, s.Surplus[k]-surplus, s.NetIncome[k])
			}
			// The portfolio's liability cash flow carries the tax paid.
			if !near(p.LiabilityCashFlow[k], u.Portfolio.LiabilityCashFlow[k]-s.IncomeTax[k], 1e-9) {
				t.Fatalf("%s month %d: liability cash flow %v, untaxed %v, tax %v", kind, k+1, p.LiabilityCashFlow[k], u.Portfolio.LiabilityCashFlow[k], s.IncomeTax[k])
			}
			moved = moved || (k > 0 && s.InvestmentIncome[k] != u.InvestmentIncome[k])
			before, surplus = s.Reserves[k], s.Surplus[k]
		}
		// A strategy reinvests the cash the tax leaves: the tax paid at the
		// end of month 1 moves the later months' income, never month 1's.
		if s.InvestmentIncome[0] != u.InvestmentIncome[0] || (kind != "" && !moved) {
			t.Fatalf("%s: the tax paid should leave month 1's income and move the later months' (moved %v)", kind, moved)
		}
		g := mustBuild(t, "P1", a, starts, cfg, 0)
		if g.Portfolio != nil || !near(g.IncomeTax[3], 0.21*g.TaxableIncome[3], 1e-12) || !near(g.Surplus[3]-g.Surplus[2], g.NetIncome[3], 1e-9) {
			t.Fatalf("%s: sub-group tax %v on %v", kind, g.IncomeTax[3], g.TaxableIncome[3])
		}
	}
}

// The formal statements show the tax rows only with a tax rate: the tax
// and net income after the pre-tax gain, and the tax in the changes in
// capital and surplus, which still end at the surplus.
func TestIncomeTaxRows(t *testing.T) {
	a, starts := sample()
	keys := []string{"income_tax", "net_income", "memo_taxable", "cs_tax", "memo_tax_res"}
	plain := mustBuild(t, projection.TotalGroup, a, starts, must(LoadConfig("../testdata/financials.yaml")), 100)
	s := mustBuild(t, projection.TotalGroup, a, starts, taxedConfig(t, "../testdata/financials.yaml"), 100)
	for _, rows := range [][]Row{IncomeStatementRows(), BalanceSheetRows()} {
		for _, l := range Present(rows, plain, columns(plain)) {
			for _, k := range keys {
				if l.Key == k {
					t.Fatalf("row %s shown without a tax rate", k)
				}
			}
		}
	}
	income := Present(IncomeStatementRows(), s, columns(s))
	balance := Present(BalanceSheetRows(), s, columns(s))
	years := s.Annual()
	for c, col := range columns(s) {
		if col.Opening {
			continue
		}
		y := col.Year
		if net := lineOf(income, "net_income"); net == nil || !near(net.Amounts[c], y.NetIncome, 1e-9) || !near(lineOf(income, "income_tax").Amounts[c], y.IncomeTax, 1e-12) {
			t.Fatalf("%d: net income row %v, want %v", y.Year, net, y.NetIncome)
		}
		if end := lineOf(balance, "cs_end"); !near(end.Amounts[c], y.Surplus, 1e-9) || !near(lineOf(balance, "memo_tax_res").Amounts[c], y.TaxReserves, 1e-12) {
			t.Fatalf("%d: capital and surplus at the end %v, surplus %v", y.Year, end.Amounts[c], y.Surplus)
		}
	}
	if len(years) == 0 {
		t.Fatal("no years")
	}
}

// With segments each pays the tax on its own blocks' taxable income and
// its own investment income, so the summed portfolio is still the balance
// sheet's assets: one pooled segment of every line is the projection
// without structure, and two segments of half the liabilities each on half
// the surplus tie to the company statement too.
func TestIncomeTaxSegments(t *testing.T) {
	path := "../testdata/financials_assets_trading.yaml"
	build := func(split bool) *Statement {
		cfg := taxedConfig(t, path)
		cfg.Assets.ScaleTo = "liabilities_plus_surplus"
		a, starts := sample()
		half, _ := sample()
		for _, x := range []*projection.Aggregate{a, half} {
			x.OpeningReserve = 6e6
			for k := range x.Reserves {
				x.Reserves[k] = 6e6 - 20000*float64(k+1)
				x.DeathBenefits[k] += 60000
			}
		}
		if split {
			a.Merge(half)
			other, _ := sample()
			*other = *half
			cfg.InitialSurplusByEntity = map[string]float64{"one": cfg.InitialSurplus / 2, "two": cfg.InitialSurplus / 2}
			cfg.Segments = []Segment{{Name: "one", Assets: cfg.Assets, Liabilities: half, Surplus: true, SurplusAmount: cfg.InitialSurplus / 2},
				{Name: "two", Assets: cfg.Assets, Liabilities: other, Surplus: true, SurplusAmount: cfg.InitialSurplus / 2}}
		} else {
			cfg.Segments = []Segment{{Name: "all", Assets: cfg.Assets, Liabilities: a, Surplus: true}}
		}
		return mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
	}
	for _, split := range []bool{false, true} {
		s := build(split)
		surplus := s.OpeningSurplus
		for k := 0; k < s.Len(); k++ {
			if s.IncomeTax[k] == 0 || !near(s.Assets[k], s.Portfolio.TotalAssets(k), 1e-9) || !near(s.Surplus[k]-surplus, s.NetIncome[k], 1e-9) {
				t.Fatalf("split %v month %d: tax %v, assets %v, portfolio %v, surplus change %v, net income %v", split, k+1,
					s.IncomeTax[k], s.Assets[k], s.Portfolio.TotalAssets(k), s.Surplus[k]-surplus, s.NetIncome[k])
			}
			surplus = s.Surplus[k]
		}
	}
}
