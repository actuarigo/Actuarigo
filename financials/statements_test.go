package financials

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol*math.Max(1, math.Abs(b)) }

// sample builds a small aggregate by hand: 14 months from February 2026.
func sample() (*projection.Aggregate, []time.Time) {
	n := 14
	a := projection.NewAggregate(n)
	a.OpeningReserve = 1020
	starts := make([]time.Time, n)
	for t := 0; t < n; t++ {
		starts[t] = time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC).AddDate(0, t, 0)
		a.Premiums[t] = 50
		a.DeathBenefits[t] = 30 + float64(t)
		a.Surrenders[t] = 5
		a.Expenses[t] = 2
		a.Commissions[t] = 7
		a.Reserves[t] = 1020 + 11*float64(t+1)
	}
	return a, starts
}

func TestLoadShippedConfig(t *testing.T) {
	c, err := LoadConfig("../testdata/financials.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if c.NIER != 0.05 || c.InitialSurplus != 0 || len(c.Warnings) != 0 {
		t.Fatalf("unexpected config %+v", c)
	}
}

// The label block is no longer used: it is accepted for one release, with a
// warning.
func TestLabelIgnored(t *testing.T) {
	p := filepath.Join(t.TempDir(), "financials.yaml")
	body := "label:\n  product: \"Preneed\"\n  valuation_basis: \"x\"\n  regulatory_regime: \"y\"\nnier: 0.05\ninitial_surplus: 0\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) != 1 || !strings.Contains(c.Warnings[0], `"label" is no longer used`) {
		t.Fatalf("warnings %q", c.Warnings)
	}
}

func TestStatementIdentities(t *testing.T) {
	a, starts := sample()
	cfg := &Config{NIER: 0.05}
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, 300)
	m, m1 := math.Pow(1.05, 1.0/12)-1, math.Pow(1.05, 0.5/12)-1
	if s.OpeningAssets != 1320 || s.OpeningSurplus != 300 {
		t.Fatalf("opening assets %v surplus %v", s.OpeningAssets, s.OpeningSurplus)
	}
	prevSurplus, prevRes := s.OpeningSurplus, 1020.0
	for k := 0; k < s.Len(); k++ {
		// Investment income on reserves at the start of the month and on
		// the month's net cash flow from mid-month.
		flow := a.Premiums[k] - a.DeathBenefits[k] - a.Surrenders[k] - a.Expenses[k] - a.Commissions[k]
		if want := prevRes*m + flow*m1; !near(s.InvestmentIncome[k], want, 1e-12) {
			t.Fatalf("month %d: NII %v, want %v", k, s.InvestmentIncome[k], want)
		}
		// Assets = liabilities + surplus.
		if !near(s.Assets[k], s.Liabilities(k)+s.Surplus[k], 1e-12) {
			t.Fatalf("month %d: balance sheet does not balance", k)
		}
		// Change in surplus = pre-tax income.
		if !near(s.Surplus[k]-prevSurplus, s.PreTaxIncome[k], 1e-9) {
			t.Fatalf("month %d: surplus change %v, income %v", k, s.Surplus[k]-prevSurplus, s.PreTaxIncome[k])
		}
		// Pre-tax income is net of commissions as well as expenses.
		want := s.Premiums[k] + s.InvestmentIncome[k] - s.DeathBenefits[k] - s.Surrenders[k] - s.Expenses[k] - s.Commissions[k] - s.IncreaseInReserves[k]
		if s.Commissions[k] != 7 || !near(s.PreTaxIncome[k], want, 1e-12) {
			t.Fatalf("month %d: commissions %v, pre-tax income %v want %v", k, s.Commissions[k], s.PreTaxIncome[k], want)
		}
		// Increase in reserves is the change in liabilities.
		if !near(s.IncreaseInReserves[k], s.Liabilities(k)-prevRes, 1e-12) {
			t.Fatalf("month %d: increase in reserves", k)
		}
		prevSurplus, prevRes = s.Surplus[k], s.Liabilities(k)
	}
}

func TestAnnualRollup(t *testing.T) {
	a, starts := sample()
	s := mustBuild(t, projection.TotalGroup, a, starts, &Config{NIER: 0.04}, 0)
	years := s.Annual()
	if len(years) != 2 || years[0].Year != 2026 || years[0].Months != 11 || years[1].Months != 3 {
		t.Fatalf("years %+v", years)
	}
	if got := years[0].AsOf.Format("2006-01-02"); got != "2026-12-31" {
		t.Fatalf("2026 balance sheet date %s", got)
	}
	sum := 0.0
	for k := 0; k < 11; k++ {
		sum += s.PreTaxIncome[k]
	}
	if !near(years[0].PreTaxIncome, sum, 1e-12) || years[0].Commissions != 77 || years[0].Surplus != s.Surplus[10] || years[1].Assets != s.Assets[13] {
		t.Fatalf("annual totals do not match the months")
	}
}

func TestZeroNIERAndNoReserves(t *testing.T) {
	a, starts := sample()
	for k := range a.Reserves {
		a.Reserves[k] = 0
	}
	a.OpeningReserve = 0
	s := mustBuild(t, "X", a, starts, &Config{NIER: 0}, 0)
	for k := 0; k < s.Len(); k++ {
		if s.InvestmentIncome[k] != 0 || !near(s.PreTaxIncome[k], 50-a.DeathBenefits[k]-5-2-7, 1e-12) {
			t.Fatalf("month %d: cash-basis income expected", k)
		}
	}
}

func TestConfigValidation(t *testing.T) {
	base, _ := os.ReadFile("../testdata/financials.yaml")
	cases := map[string]struct{ from, to, want string }{
		"typo":    {"nier:", "neir:", "neir"},
		"percent": {"nier: 0.05", "nier: 5", "looks wrong"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "f.yaml")
			os.WriteFile(p, []byte(strings.Replace(string(base), c.from, c.to, 1)), 0o644)
			if _, err := LoadConfig(p); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want mention of %q", err, c.want)
			}
		})
	}
}

// ACT-75: a blank initial surplus is 0, the key absent or empty, an
// entity's amount blank or a map naming no entity; the run's statements
// are the same as with initial_surplus: 0.
func TestBlankInitialSurplusIsZero(t *testing.T) {
	base, _ := os.ReadFile("../testdata/financials.yaml")
	load := func(line string) (*Config, error) {
		p := filepath.Join(t.TempDir(), "f.yaml")
		os.WriteFile(p, []byte(strings.Replace(string(base), "initial_surplus: 0", line, 1)), 0o644)
		return LoadConfig(p)
	}
	for _, line := range []string{"", "initial_surplus:", "initial_surplus: ~", "initial_surplus: {}"} {
		c, err := load(line)
		if err != nil || c.InitialSurplus != 0 || c.InitialSurplusByEntity != nil {
			t.Errorf("%q: %v %v", line, err, c)
		}
	}
	c, err := load("initial_surplus: {cedant: , re_bm: 250}")
	if err != nil || c.InitialSurplus != 250 || len(c.InitialSurplusByEntity) != 2 || c.InitialSurplusByEntity["cedant"] != 0 {
		t.Errorf("an entity's blank amount: %v %+v", err, c)
	}
}

// initial_surplus per entity (VB01_12e): a map of entity names to numbers,
// its total the amounts' sum; the scalar form leaves the map nil.
func TestInitialSurplusByEntity(t *testing.T) {
	base, _ := os.ReadFile("../testdata/financials.yaml")
	load := func(v string) (*Config, error) {
		p := filepath.Join(t.TempDir(), "f.yaml")
		os.WriteFile(p, []byte(strings.Replace(string(base), "initial_surplus: 0", "initial_surplus: "+v, 1)), 0o644)
		return LoadConfig(p)
	}
	c, err := load("{cedant: 1000.5, re_bm: 250}")
	if err != nil {
		t.Fatal(err)
	}
	if c.InitialSurplus != 1250.5 || len(c.InitialSurplusByEntity) != 2 || c.InitialSurplusByEntity["re_bm"] != 250 {
		t.Errorf("per entity: %v %v", c.InitialSurplus, c.InitialSurplusByEntity)
	}
	if c, err = load("300"); err != nil || c.InitialSurplus != 300 || c.InitialSurplusByEntity != nil {
		t.Errorf("scalar: %v %v %v", c, err, c.InitialSurplusByEntity)
	}
	for _, bad := range []string{"{cedant: x}", "[1, 2]"} {
		if _, err := load(bad); err == nil || !strings.Contains(err.Error(), "initial_surplus") {
			t.Errorf("%s: err %v", bad, err)
		}
	}
}

func TestAssetPortfolioStatements(t *testing.T) {
	cfg, err := loadAssets("../testdata/financials_assets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InvestmentIncome != IncomeAssetPortfolio || cfg.Assets == nil || len(cfg.Assets.Bonds) != 4 {
		t.Fatalf("unexpected config %+v", cfg)
	}
	a, starts := sample()
	a.OpeningReserve = 2.5e6
	for k := range a.Reserves {
		a.Reserves[k] = 2.5e6 + 1000*float64(k+1)
	}
	if err := cfg.CheckValuationDate(starts[0].AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
	p := s.Portfolio
	if p == nil {
		t.Fatal("no portfolio on the ALL statements")
	}
	// Opening cash is the plug to opening reserves + surplus.
	if !near(p.TotalAssets(-1), s.OpeningAssets, 1e-12) || !near(p.OpeningCash, 2.6e6-p.InvestedAssets(-1), 1e-12) {
		t.Fatalf("opening assets %v, portfolio %v, cash %v", s.OpeningAssets, p.TotalAssets(-1), p.OpeningCash)
	}
	prevSurplus := s.OpeningSurplus
	for k := 0; k < s.Len(); k++ {
		if s.InvestmentIncome[k] != p.NetInvestmentIncome[k] || s.InvestmentExpenses[k] != p.InvestmentExpenses[k] || s.DefaultLosses[k] != p.DefaultLosses[k] {
			t.Fatalf("month %d: income %v, portfolio %v", k+1, s.InvestmentIncome[k], p.NetInvestmentIncome[k])
		}
		// The balance sheet's assets are the portfolio: bonds + accrued + cash.
		if !near(s.Assets[k], p.TotalAssets(k), 1e-12) {
			t.Fatalf("month %d: assets %v, portfolio %v", k+1, s.Assets[k], p.TotalAssets(k))
		}
		if !near(s.Surplus[k]-prevSurplus, s.PreTaxIncome[k], 1e-9) {
			t.Fatalf("month %d: surplus change %v, income %v", k+1, s.Surplus[k]-prevSurplus, s.PreTaxIncome[k])
		}
		prevSurplus = s.Surplus[k]
	}

	// Other groups earn the portfolio's rate on their reserves.
	g := mustBuild(t, "P1", a, starts, cfg, 0)
	if g.Portfolio != nil {
		t.Fatal("portfolio attached to a sub-group")
	}
	prevRes := a.OpeningReserve
	for k := 0; k < g.Len(); k++ {
		if want := prevRes * p.EarnedRate(k); !near(g.InvestmentIncome[k], want, 1e-12) {
			t.Fatalf("month %d: group income %v, want %v", k+1, g.InvestmentIncome[k], want)
		}
		prevRes = a.Reserves[k]
	}

	if err := cfg.CheckValuationDate(starts[0]); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatalf("valuation date mismatch: got %v", err)
	}
	// Build on the wrong valuation date (CheckValuationDate skipped) returns
	// the error, naming the file, for the total and for a sub-group (each on
	// a fresh config: the standalone projection is cached by horizon).
	late := make([]time.Time, len(starts))
	for k := range starts {
		late[k] = starts[k].AddDate(0, 1, 0)
	}
	for _, group := range []string{projection.TotalGroup, "P1"} {
		if cfg, err = loadAssets("../testdata/financials_assets.yaml"); err != nil {
			t.Fatal(err)
		}
		surplus := 0.0
		if group == projection.TotalGroup {
			surplus = cfg.InitialSurplus
		}
		s, err := Build(group, a, late, cfg, surplus, 0.5)
		if err == nil || s != nil || !strings.Contains(err.Error(), cfg.SourceFile) {
			t.Fatalf("%s on the wrong valuation date: statement %v, error %v", group, s != nil, err)
		}
	}
}

// mustBuild is Build, failing the test on an error.
func mustBuild(t *testing.T, group string, a *projection.Aggregate, starts []time.Time, cfg *Config, surplus float64) *Statement {
	t.Helper()
	s, err := Build(group, a, starts, cfg, surplus, 0.5)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// assetFixtures are the asset fixtures' financials files (testdata/financials_assets*.yaml) and
// the pool each is run on, as actuarigo upgrade converted the old single asset file it named
// (TD1c): its portfolio (testdata/assets/<portfolio>.csv through the built-in columns, its
// portfolio and class assumptions beside it), its strategy (testdata/strategies/) and the
// interest rate scenario file the model names (testdata/asset_models/).
var assetFixtures = map[string][3]string{
	"financials_assets.yaml":          {"asset_inforce", "assets", "interest_scenarios.yaml"},
	"financials_assets_trading.yaml":  {"asset_inforce_rated", "assets_trading", "interest_scenarios_trading.yaml"},
	"financials_assets_mix.yaml":      {"asset_inforce_rated", "assets_mix", "interest_scenarios_trading.yaml"},
	"financials_assets_external.yaml": {"asset_inforce_external", "assets_external", "interest_scenarios_trading.yaml"},
}

// loadAssets loads a financials file as a run of its asset fixture's model does: on the pool
// assetFixtures names for it (any other file loads alone, LoadConfig).
func loadAssets(path string) (*Config, error) {
	fx, ok := assetFixtures[filepath.Base(path)]
	if !ok {
		return LoadConfig(path)
	}
	td := filepath.Join(filepath.Dir(path), "assets")
	rates, err := scenarios.LoadInterestRates(filepath.Join(td, fx[2]))
	if err != nil {
		return nil, err
	}
	class := assets.ClassSpec{Name: fx[0], Holdings: assets.FileRef{File: filepath.Join(td, fx[0]+".csv"), Layout: assets.BuiltinLegacyHoldings},
		Assumptions: filepath.Join(td, fx[0]+"_class_assumptions.yaml")}
	if fx[0] == "asset_inforce_external" {
		class.Cashflows = []assets.FileRef{{File: filepath.Join(td, "external_cashflows.csv"), Layout: assets.BuiltinLegacyCashflows}}
	}
	val, _ := time.Parse(time.DateOnly, "2026-01-31")
	pool := &assets.PoolSpec{Source: path, ValuationDate: val,
		Portfolios: []assets.PortfolioSpec{{Name: fx[0], Assumptions: filepath.Join(td, fx[0]+"_assumptions.yaml"), Classes: []assets.ClassSpec{class}}},
		Strategy:   &assets.StrategyRef{Name: fx[1], File: filepath.Join(filepath.Dir(path), "strategies", fx[1]+".yaml")}}
	return LoadConfigWith(path, assets.LoadOptions{InterestRates: &rates, Pool: pool})
}

// TestTradingPortfolioStatements: with a strategy that trades, the balance
// sheet's assets are still the portfolio (bonds, accrued interest, cash),
// with realized gains an income line of their own.
func TestTradingPortfolioStatements(t *testing.T) {
	for _, kind := range []string{"trading", "mix"} {
		cfg, err := loadAssets("../testdata/financials_assets_" + kind + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		a, starts := sample()
		a.OpeningReserve = 6e6
		for k := range a.Reserves {
			a.Reserves[k] = 6e6 - 20000*float64(k+1)
			a.DeathBenefits[k] += 60000 // outgo, so the strategy sells
		}
		s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
		p := s.Portfolio
		gains, trades := 0.0, len(p.Trades)
		prevSurplus := s.OpeningSurplus
		for k := 0; k < s.Len(); k++ {
			if s.InvestmentIncome[k] != p.NetInvestmentIncome[k] || s.RealizedGains[k] != p.RealizedGains[k] {
				t.Fatalf("%s month %d: income %v, gains %v", kind, k+1, s.InvestmentIncome[k], s.RealizedGains[k])
			}
			gains += math.Abs(s.RealizedGains[k])
			if !near(s.Assets[k], p.TotalAssets(k), 1e-9) {
				t.Fatalf("%s month %d: assets %v, portfolio %v", kind, k+1, s.Assets[k], p.TotalAssets(k))
			}
			book, ai, cash, borrow, _, ok := s.AssetLines(k)
			if !ok || !near(book+ai+cash-borrow, s.Assets[k], 1e-9) || cash*borrow != 0 {
				t.Fatalf("%s month %d: asset lines %v %v %v %v, assets %v", kind, k+1, book, ai, cash, borrow, s.Assets[k])
			}
			if !near(s.Surplus[k]-prevSurplus, s.PreTaxIncome[k], 1e-9) {
				t.Fatalf("%s month %d: surplus change %v, income %v", kind, k+1, s.Surplus[k]-prevSurplus, s.PreTaxIncome[k])
			}
			prevSurplus = s.Surplus[k]
		}
		if trades == 0 || gains == 0 {
			t.Fatalf("%s: %d trades, gains %v: the test does not trade", kind, trades, gains)
		}
		if _, _, _, _, _, ok := mustBuild(t, "P1", a, starts, cfg, 0).AssetLines(0); ok {
			t.Fatalf("%s: asset lines on a sub-group", kind)
		}
	}
}

func TestInvestmentIncomeSwitchValidation(t *testing.T) {
	base, _ := os.ReadFile("../testdata/financials_assets.yaml")
	nier, _ := os.ReadFile("../testdata/financials.yaml")
	// The fixture as it named the old single asset file, before actuarigo upgrade converted it (TD1c).
	legacy := []byte("format_version: 2\n\ninvestment_income: asset_portfolio\nassets: assets/assets.yaml\ninitial_surplus: 100000\n")
	cases := map[string]struct {
		base           []byte
		from, to, want string
	}{
		"unknown basis":    {base, "asset_portfolio", "bonds", "must be nier or asset_portfolio"},
		"nier with assets": {base, "initial_surplus", "nier: 0.05\ninitial_surplus", `"nier" is for`},
		// The old single asset file is no longer read (TD1c): assets: is an
		// unknown key, at any format version and on either basis.
		"assets with nier":   {nier, "initial_surplus", "assets: x.yaml\ninitial_surplus", `unknown field "assets"`},
		"assets on the pool": {legacy, "format_version: 2", "format_version: 2", `unknown field "assets"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			os.Symlink(filepath.Join(must(os.Getwd()), "../testdata/assets"), filepath.Join(dir, "assets"))
			p := filepath.Join(dir, "f.yaml")
			os.WriteFile(p, []byte(strings.Replace(string(c.base), c.from, c.to, 1)), 0o644)
			if _, err := LoadConfig(p); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err %v, want mention of %q", err, c.want)
			}
		})
	}
	// On the pool (no assets:): loaded alone it has none, for a run with
	// no portfolio selected it is an error.
	pool := filepath.Join(t.TempDir(), "pool.yaml")
	os.WriteFile(pool, []byte("format_version: 3\ninvestment_income: asset_portfolio\ninitial_surplus: 1\nopening_assets: {scale_to: liabilities}\n"), 0o644)
	if c, err := LoadConfig(pool); err != nil || c.Assets != nil || c.ScaleTo != assets.ScaleLiabilities {
		t.Fatalf("loaded alone: %v", err)
	}
	if _, err := LoadConfigWith(pool, assets.LoadOptions{Pool: &assets.PoolSpec{}}); err == nil || !strings.Contains(err.Error(), "this projection selects no portfolios") {
		t.Fatalf("no portfolio selected: %v", err)
	}
	// Without the key, statements keep the NIER basis.
	c, err := LoadConfig("../testdata/financials.yaml")
	if err != nil || c.InvestmentIncome != IncomeNIER || c.Assets != nil {
		t.Fatalf("default basis: %+v, %v", c, err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// A financials file can extend another and change one thing.
func TestLoadConfigExtends(t *testing.T) {
	base, _ := filepath.Abs("../testdata/financials.yaml")
	child := filepath.Join(t.TempDir(), "nier_down.yaml")
	os.WriteFile(child, []byte("extends: "+base+"\nnier: 0.04\n"), 0o644)
	c, err := LoadConfig(child)
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	if c.NIER != 0.04 || c.InitialSurplus != b.InitialSurplus || len(c.SourceFiles) != 2 || c.SourceSHA256 == b.SourceSHA256 {
		t.Errorf("got %+v", c)
	}
}

// A sensitivity's override adds to the base's earned rate (SN3a §4):
// {plus: -0.01} on nier.
func TestLoadConfigNIEROperator(t *testing.T) {
	base, _ := filepath.Abs("../testdata/financials.yaml")
	b, err := LoadConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(t.TempDir(), "nier_down.yaml")
	os.WriteFile(child, []byte("extends: "+base+"\nnier: {plus: -0.01}\n"), 0o644)
	c, err := LoadConfig(child)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(c.NIER-(b.NIER-0.01)) > 1e-12 {
		t.Errorf("nier %v, base %v", c.NIER, b.NIER)
	}
}

// On a reinsured group the statements are net: premiums less ceded and YRT
// premiums, benefits less recoveries, allowances and the modco adjustment
// as income, and the reserves carried net of the coinsurance credit, which
// investment income is earned on. The balance sheet still balances and the
// change in surplus is pre-tax income.
func TestStatementNetOfReinsurance(t *testing.T) {
	a, starts := sample()
	a.ByTreaty = []*projection.TreatyAggregate{{Name: "c"}} // marks the group reinsured
	a.OpeningReserveCredit = 300
	for k := range a.InForce {
		a.CededPremiums[k] = 15
		a.YRTPremiums[k] = 1.5
		a.Allowances[k] = 2
		a.CededDeathBenefits[k] = 9
		a.CededSurrenders[k] = 1
		a.ModcoAdjustment[k] = 0.25
		a.ReserveCredit[k] = 300 + 3*float64(k+1)
	}
	cfg := &Config{NIER: 0.05}
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, 100)
	m, m1 := math.Pow(1.05, 1.0/12)-1, math.Pow(1.05, 0.5/12)-1
	if s.OpeningReserves != 720 || s.OpeningAssets != 820 || s.OpeningGrossReserves != 1020 || !s.Reinsured {
		t.Fatalf("opening reserves %v, assets %v", s.OpeningReserves, s.OpeningAssets)
	}
	prevSurplus, prevRes := s.OpeningSurplus, 720.0
	for k := 0; k < s.Len(); k++ {
		carried := a.Reserves[k] - a.ReserveCredit[k]
		if s.Reserves[k] != carried || s.GrossReserves[k] != a.Reserves[k] || s.ReserveCredit[k] != a.ReserveCredit[k] {
			t.Fatalf("month %d: reserves %v, want %v", k, s.Reserves[k], carried)
		}
		// net of reinsurance; the modco adjustment is paid at the month-end
		flow := a.Premiums[k] - a.DeathBenefits[k] - a.Surrenders[k] - a.Expenses[k] - a.Commissions[k] - 15 + 2 + 9 + 1 - 1.5
		if want := prevRes*m + flow*m1; !near(s.InvestmentIncome[k], want, 1e-12) {
			t.Fatalf("month %d: NII %v on the net reserve, want %v", k, s.InvestmentIncome[k], want)
		}
		if s.NetPremiums[k] != 50-15-1.5 || s.NetBenefits[k] != a.DeathBenefits[k]+5-10 {
			t.Fatalf("month %d: net premiums %v, net benefits %v", k, s.NetPremiums[k], s.NetBenefits[k])
		}
		want := s.NetPremiums[k] + s.InvestmentIncome[k] - s.NetBenefits[k] - 2 + 2 - 7 + 0.25 - (carried - prevRes)
		if !near(s.PreTaxIncome[k], want, 1e-9) {
			t.Fatalf("month %d: pre-tax %v, want %v", k, s.PreTaxIncome[k], want)
		}
		if !near(s.Assets[k], s.Liabilities(k)+s.Surplus[k], 1e-12) || !near(s.Surplus[k]-prevSurplus, s.PreTaxIncome[k], 1e-9) {
			t.Fatalf("month %d: balance sheet", k)
		}
		prevSurplus, prevRes = s.Surplus[k], carried
	}
	y := s.Annual()[0]
	if y.CededPremiums != 15*float64(y.Months) || y.Allowances != 2*float64(y.Months) || y.GrossReserves != a.Reserves[y.Months-1] {
		t.Errorf("annual %+v", y)
	}
}

// An anchored line's aggregate: the reserve path scaled per group to the
// ledger (internal/runner/anchor.go). The statements use the scaled
// reserves throughout, and still balance: assets = reserves + surplus every
// month, and the change in surplus is pre-tax income.
func TestStatementsOnAnchoredReserves(t *testing.T) {
	a, starts := sample()
	const factor = 1.0375
	anchored, _ := sample()
	anchored.OpeningReserve *= factor
	for k := range anchored.Reserves {
		anchored.Reserves[k] *= factor
	}
	cfg := &Config{NIER: 0.05}
	plain, s := mustBuild(t, "A1", a, starts, cfg, 0), mustBuild(t, "A1", anchored, starts, cfg, 0)
	m, m1 := math.Pow(1.05, 1.0/12)-1, math.Pow(1.05, 0.5/12)-1
	if s.OpeningReserves != 1020*factor || s.OpeningAssets != s.OpeningReserves {
		t.Fatalf("opening reserves %v, assets %v", s.OpeningReserves, s.OpeningAssets)
	}
	prevSurplus, prevRes := s.OpeningSurplus, s.OpeningReserves
	for k := 0; k < s.Len(); k++ {
		if !near(s.Reserves[k], plain.Reserves[k]*factor, 1e-12) || !near(s.IncreaseInReserves[k], plain.IncreaseInReserves[k]*factor, 1e-12) {
			t.Fatalf("month %d: reserves %v, increase %v; want the unanchored × %v", k, s.Reserves[k], s.IncreaseInReserves[k], factor)
		}
		flow := a.Premiums[k] - a.DeathBenefits[k] - a.Surrenders[k] - a.Expenses[k] - a.Commissions[k]
		if !near(s.InvestmentIncome[k], prevRes*m+flow*m1, 1e-12) {
			t.Fatalf("month %d: NII %v on the anchored reserve %v", k, s.InvestmentIncome[k], prevRes)
		}
		if !near(s.Assets[k], s.Liabilities(k)+s.Surplus[k], 1e-12) || !near(s.Surplus[k]-prevSurplus, s.PreTaxIncome[k], 1e-9) {
			t.Fatalf("month %d: the anchored statements do not balance", k)
		}
		if s.Premiums[k] != plain.Premiums[k] || s.DeathBenefits[k] != plain.DeathBenefits[k] {
			t.Fatalf("month %d: anchoring moved a cash flow", k)
		}
		prevSurplus, prevRes = s.Surplus[k], s.Reserves[k]
	}
}

// withLoans adds a loan book to sample's aggregate: an opening balance of
// 200 (inReserve of it on a line whose reserve values the loans), new loans
// of 10 a month, interest at 0.5% a month, netting of 3 a month, in month
// 3 a write-off of 2 (the same share of it in the reserve) and, in month 5,
// 4 converted to paid-up units.
func withLoans(a *projection.Aggregate, inReserve float64) {
	n := a.Len()
	f := func() []float64 { return make([]float64, n) }
	l := &projection.LoanAggregate{BalanceBOM: f(), NewLoans: f(), InterestAccrued: f(), Netting: f(), WriteOff: f(), OverloanLapses: f(),
		CollateralValue: f(), CollateralInterest: f(), BalanceEOM: f(), PaidUpConversion: f(), BalanceInReserve: f(), WriteOffInReserve: f(),
		OpeningBalance: 200, OpeningInReserve: inReserve}
	b, share := 200.0, inReserve/200
	for t := range n {
		l.BalanceBOM[t] = b
		l.NewLoans[t], l.InterestAccrued[t], l.Netting[t] = 10, 0.005*b, 3
		if t == 2 {
			l.WriteOff[t], l.WriteOffInReserve[t] = 2, share*2
		}
		if t == 4 {
			l.PaidUpConversion[t] = 4
		}
		b += l.NewLoans[t] + l.InterestAccrued[t] - l.Netting[t] - l.WriteOff[t] - l.PaidUpConversion[t]
		l.BalanceEOM[t], l.BalanceInReserve[t] = b, share*b
	}
	a.Loans = l
}

// Policy loans: both treatments give the same surplus, month by month; the
// change in surplus is pre-tax income under each; liability_offset carries
// the reserves less the balance (but for the part a reserve already nets),
// and asset the gross reserves with the balance as an asset earning the
// interest accrued. A write-off is a loss line of its own under either, so
// both give the same income.
func TestStatementLoans(t *testing.T) {
	for _, inReserve := range []float64{0, 50} {
		var sts [2]*Statement
		for i, treatment := range LoanTreatments {
			a, starts := sample()
			withLoans(a, inReserve)
			cfg := &Config{InvestmentIncome: IncomeNIER, NIER: 0.05, PolicyLoans: treatment}
			s := mustBuild(t, projection.TotalGroup, a, starts, cfg, 100)
			sts[i] = s
			surplus := s.OpeningSurplus
			for m := range s.Len() {
				if !near(s.Surplus[m]-surplus, s.PreTaxIncome[m], 1e-12) {
					t.Fatalf("%s month %d: surplus change %v, income %v", treatment, m+1, s.Surplus[m]-surplus, s.PreTaxIncome[m])
				}
				surplus = s.Surplus[m]
				l := a.Loans
				// Under liability_offset, the part a reserve values is
				// released inside the increase in reserves.
				wo := l.WriteOff[m]
				if treatment != LoansAsset {
					wo -= l.WriteOffInReserve[m]
				}
				if s.LoanWriteOffs[m] != wo {
					t.Fatalf("%s month %d: write-offs %v, want %v", treatment, m+1, s.LoanWriteOffs[m], wo)
				}
				switch treatment {
				case LoansAsset:
					if s.PolicyLoans[m] != l.BalanceEOM[m] || s.PolicyLoanInterest[m] != l.InterestAccrued[m] ||
						!near(s.Reserves[m], a.Reserves[m]+l.BalanceInReserve[m], 1e-12) {
						t.Fatalf("asset month %d: loans %v interest %v reserves %v", m+1, s.PolicyLoans[m], s.PolicyLoanInterest[m], s.Reserves[m])
					}
				default:
					if !near(s.Reserves[m], a.Reserves[m]-(l.BalanceEOM[m]-l.BalanceInReserve[m]), 1e-12) ||
						s.PolicyLoanCashFlows[m] != l.Netting[m]-l.NewLoans[m] {
						t.Fatalf("offset month %d: reserves %v, loan cash %v", m+1, s.Reserves[m], s.PolicyLoanCashFlows[m])
					}
				}
			}
		}
		for m := range sts[0].Len() {
			if !near(sts[0].Surplus[m], sts[1].Surplus[m], 1e-12) || !near(sts[0].InvestmentIncome[m], sts[1].InvestmentIncome[m], 1e-12) ||
				!near(sts[0].PreTaxIncome[m], sts[1].PreTaxIncome[m], 1e-12) {
				t.Fatalf("in reserve %v, month %d: surplus %v vs %v", inReserve, m+1, sts[0].Surplus[m], sts[1].Surplus[m])
			}
		}
	}
}

// A write-off a pv_cash_flows reserve values (WriteOffInReserve the whole
// write-off) is released inside the increase in reserves under
// liability_offset: the increase is the change in the reserves carried, no
// loan write-off is shown, and pre-tax income is as with it shown.
func TestStatementWriteOffInReserve(t *testing.T) {
	cfg := &Config{InvestmentIncome: IncomeNIER, NIER: 0.05, PolicyLoans: LoansLiabilityOffset}
	a, starts := sample()
	withLoans(a, 200)
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, 100)
	b, starts := sample()
	withLoans(b, 200)
	b.Loans.WriteOffInReserve = make([]float64, b.Len())
	shown := mustBuild(t, projection.TotalGroup, b, starts, cfg, 100)
	const m = 2 // the write-off's month
	if a.Loans.WriteOffInReserve[m] != 2 || a.Loans.WriteOff[m] != 2 {
		t.Fatalf("fixture: write-off %v, in reserve %v", a.Loans.WriteOff[m], a.Loans.WriteOffInReserve[m])
	}
	if !near(s.IncreaseInReserves[m], s.Reserves[m]-s.Reserves[m-1], 1e-12) || s.LoanWriteOffs[m] != 0 {
		t.Errorf("increase in reserves %v, change in reserves carried %v, write-offs %v", s.IncreaseInReserves[m], s.Reserves[m]-s.Reserves[m-1], s.LoanWriteOffs[m])
	}
	if shown.LoanWriteOffs[m] != 2 || !near(shown.IncreaseInReserves[m], s.IncreaseInReserves[m]-2, 1e-12) {
		t.Errorf("shown: write-offs %v, increase in reserves %v", shown.LoanWriteOffs[m], shown.IncreaseInReserves[m])
	}
	for k := range s.Len() {
		if !near(s.PreTaxIncome[k], shown.PreTaxIncome[k], 1e-12) || s.Surplus[k] != shown.Surplus[k] || s.Reserves[k] != shown.Reserves[k] || s.Assets[k] != shown.Assets[k] {
			t.Fatalf("month %d: pre-tax income %v vs %v, surplus %v vs %v", k+1, s.PreTaxIncome[k], shown.PreTaxIncome[k], s.Surplus[k], shown.Surplus[k])
		}
	}
}

func TestPolicyLoansConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "financials.yaml")
	for body, want := range map[string]string{
		"nier: 0.05\ninitial_surplus: 0\n":                      LoansLiabilityOffset,
		"nier: 0.05\ninitial_surplus: 0\npolicy_loans: asset\n": LoansAsset,
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		c, err := LoadConfig(p)
		if err != nil || c.PolicyLoans != want {
			t.Fatalf("%q: %v %v", body, c, err)
		}
	}
	if err := os.WriteFile(p, []byte("nier: 0.05\ninitial_surplus: 0\npolicy_loans: netted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(p); err == nil || !strings.Contains(err.Error(), `policy_loans "netted" must be liability_offset or asset`) {
		t.Fatalf("got %v", err)
	}
	if err := (&Config{InvestmentIncome: IncomeAssetPortfolio}).CheckLoans(); err == nil || !strings.Contains(err.Error(), "not yet supported with investment_income: asset_portfolio") {
		t.Fatalf("asset portfolio: %v", err)
	}
}

func TestOpeningCashChecks(t *testing.T) {
	cfg, err := loadAssets("../testdata/financials_assets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Assets.ScaleTo = assets.ScaleNone // the holdings as given
	a, starts := sample()
	// Bonds (book + accrued about 2.54m) above the liabilities + surplus,
	// and no cash rate: negative opening cash would cost nothing.
	a.OpeningReserve = 1e6
	if _, err := Build(projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus, 0.5); err == nil ||
		!strings.Contains(err.Error(), "opening cash is -") || !strings.Contains(err.Error(), "cash.borrowing_rate") || !strings.Contains(err.Error(), "opening_assets.scale_to") {
		t.Fatalf("negative opening cash with no borrowing rate: %v", err)
	}
	// Positive and large: built, with a note.
	a.OpeningReserve = 1e7
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
	if len(s.Notes) != 1 || !strings.Contains(s.Notes[0], "opening cash is") {
		t.Fatalf("notes %q", s.Notes)
	}
	// Within 5% of the liabilities: no note.
	a.OpeningReserve = s.Portfolio.InvestedAssets(-1) - cfg.InitialSurplus + 1000
	if s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus); len(s.Notes) != 0 {
		t.Fatalf("notes %q", s.Notes)
	}
}

func TestOpeningAssetScaling(t *testing.T) {
	cfg, err := loadAssets("../testdata/financials_assets.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Assets.ScaleTo != assets.ScaleLiabilitiesPlusSurplus {
		t.Fatalf("fixture scale_to %q", cfg.Assets.ScaleTo)
	}
	opening := 0.0
	for i := range cfg.Assets.Bonds {
		opening += cfg.Assets.Bonds[i].BookValue + cfg.Assets.Bonds[i].AccruedInterest()
	}
	a, starts := sample()
	// Liabilities + surplus = 0.625 of the holdings' book value + accrued.
	a.OpeningReserve = 0.625*opening - cfg.InitialSurplus
	s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus)
	p := s.Portfolio
	if !near(s.OpeningAssetScale, 0.625, 1e-14) || p.OpeningCash != 0 || !near(p.InvestedAssets(-1), 0.625*opening, 1e-14) {
		t.Fatalf("scale %v, opening cash %v, invested %v", s.OpeningAssetScale, p.OpeningCash, p.InvestedAssets(-1))
	}
	if len(s.Notes) != 1 || !strings.Contains(s.Notes[0], "scaled by 0.6250000000") {
		t.Fatalf("notes %q", s.Notes)
	}
	// Strategy none and no cash rate: year-1 income is the unscaled
	// holdings' × 0.625.
	unscaled, err := assets.Project(cfg.Assets, assets.Options{ValuationDate: starts[0].AddDate(0, 0, -1), Months: 12, Unscaled: true})
	if err != nil {
		t.Fatal(err)
	}
	for k := 0; k < 12; k++ {
		if !near(p.NetInvestmentIncome[k], 0.625*unscaled.NetInvestmentIncome[k], 1e-12) || !near(p.Coupons[k], 0.625*unscaled.Coupons[k], 1e-12) {
			t.Fatalf("month %d: income %v, unscaled × 0.625 %v", k+1, p.NetInvestmentIncome[k], 0.625*unscaled.NetInvestmentIncome[k])
		}
	}
	// scale_to: none is the holdings as given.
	cfg.Assets.ScaleTo = assets.ScaleNone
	a.OpeningReserve = opening
	if s := mustBuild(t, projection.TotalGroup, a, starts, cfg, cfg.InitialSurplus); s.OpeningAssetScale != 0 || s.Portfolio.InvestedAssets(-1) != opening {
		t.Fatalf("none: scale %v, invested %v", s.OpeningAssetScale, s.Portfolio.InvestedAssets(-1))
	}
	// Projected without the statements, a scaled config is refused.
	cfg.Assets.ScaleTo = assets.ScaleLiabilities
	if _, err := assets.Project(cfg.Assets, assets.Options{ValuationDate: starts[0].AddDate(0, 0, -1), Months: 12}); err == nil || !strings.Contains(err.Error(), "needs a financials run") {
		t.Fatalf("standalone with scale_to: %v", err)
	}
}
