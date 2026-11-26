package runner

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// fdaEarnedModel is the earned rate fixture (earnedModel) with an FDA line
// added, fda, on testdata's FDA basis with the crediting block replaced by
// crediting, its in-force policy counts multiplied by scale, and edits
// laid over the fixture.
func fdaEarnedModel(t *testing.T, crediting string, scale float64, edits map[string]string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	raw := []byte(readFile(t, filepath.Join(td, "liability_assumptions_fda.yaml")))
	// The projection names the scenarios (scenarios:), not the basis.
	raw = []byte(strings.Replace(strings.Replace(string(raw), "  interest_scenarios: interest_scenarios.yaml\n", "", 1), "  scenario: 1\n", "", 1))
	start, end := strings.Index(string(raw), "  crediting:"), strings.Index(string(raw), "  contract:")
	basis := writeFDABasis(t, raw, start, end, crediting)
	rows := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(td, "modelpoints_fda.csv"))), "\n")
	count := column(t, [][]string{strings.Split(rows[0], ",")}, "policy_count")
	for i := 1; i < len(rows); i++ {
		f := strings.Split(rows[i], ",")
		n, err := strconv.ParseFloat(f[count], 64)
		if err != nil {
			t.Fatal(err)
		}
		f[count] = strconv.FormatFloat(n*scale, 'f', -1, 64)
		rows[i] = strings.Join(f, ",")
	}
	if edits == nil {
		edits = map[string]string{}
	}
	edits["fda_inforce.csv"] = strings.Join(rows, "\n") + "\n"
	if _, ok := edits["projection.yaml"]; !ok {
		edits["projection.yaml"] = readFile(t, "../../testdata/earned_portfolio/projection.yaml")
	}
	edits["projection.yaml"] = strings.Replace(edits["projection.yaml"], "\nasset_portfolios:", `
  - name: fda
    product: fda
    inforce: fda_inforce.csv
    inforce_layout: `+filepath.Join(td, "inforce/actuarigo_fda.yaml")+`
    assumptions: `+basis+`
    reserves: reserves.yaml

asset_portfolios:`, 1)
	return earnedModel(t, edits)
}

// poolPath is the earned rate path crediting reads, recomputed from
// asset_cashflows.csv's columns (time index t, month 0 first; path[0] is
// left 0, the book yield): month t's net (net investment income plus
// realised gains) or gross (interest income, amortisation, cash interest
// less borrowing cost) income over month t−1's book value, accrued
// interest and positive cash, annualised.
func poolPath(t *testing.T, assetsCSV string, gross bool) []float64 {
	t.Helper()
	col := func(name string) []float64 { return colValues(t, assetsCSV, "", name) }
	book, acc, cash := col("book_value_eom"), col("accrued_eom"), col("cash_eom")
	var num []float64
	if gross {
		ii, am, ci, bc := col("interest_income"), col("amortization"), col("cash_interest"), col("borrowing_cost")
		for i := range ii {
			num = append(num, ii[i]+am[i]+ci[i]-bc[i])
		}
	} else {
		nii, g := col("net_investment_income"), col("realised_gains")
		for i := range nii {
			num = append(num, nii[i]+g[i])
		}
	}
	out := make([]float64, len(num))
	for i := 1; i < len(num); i++ {
		if base := book[i-1] + acc[i-1] + max(cash[i-1], 0); base > 0 {
			out[i] = math.Pow(1+num[i]/base, 12) - 1
		}
	}
	return out
}

// creditedAtResets checks the FDA policy's credited rate at each reset
// (policy month a multiple of 12, durStart months into the policy at the
// start) against scalar × the pool's earned rate path + spread, between
// floor and ceiling, to the loop's tolerance: path[t] for a reset at time index t, with path[0] the
// pool's book yield and path[t] the pool's earned rate in month t
// (poolPath, net). It returns the resets' credited rates.
func creditedAtResets(t *testing.T, out, assetsCSV, id string, durStart int, spread, floor, ceiling float64) []float64 {
	t.Helper()
	earned := poolPath(t, assetsCSV, false)
	credited := colValues(t, filepath.Join(out, id+"_cashflows.csv"), "", "credited_rate")
	var got []float64
	for ti := range credited {
		if (durStart+ti)%12 != 0 || ti == 0 || ti >= len(earned) {
			continue
		}
		want := math.Min(ceiling, math.Max(floor, earned[ti]+spread))
		if math.Abs(credited[ti]-want) > earnedTolerance { // the settled pass reads the pass before's path
			t.Errorf("%s: credited %v at time index %d, want the pool's month %d earned rate %v + %v = %v", id, credited[ti], ti, ti, earned[ti], spread, want)
		}
		got = append(got, credited[ti])
	}
	if len(got) == 0 {
		t.Fatalf("%s: no reset checked", id)
	}
	return got
}

const fdaEarnedCrediting = "  crediting:\n    stub: {rate: 0.04}\n    renewal: {earned_rate: portfolio, spread: -0.01}\n    guarantee_months: 12\n    floor: 0.0\n    ceiling: 0.20\n"

// SP7_M60_A is issued 2023-03-15 and the fixture values at 2026-01-31:
// its policy year 4 starts at time index 1, so 35 policy months completed
// at the start.
const sp7Dur = 35

// A crediting earned_rate on asset_portfolio financials reads the company
// pool's earned rate, solved in the loop (audit E2): with scale_to: none,
// the FDA ×1 and ×20 credit different rates, each the pool's of its run.
func TestEarnedMethodReadsPool(t *testing.T) {
	fin := "format_version: 3\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: none}\ninitial_surplus: 25000\n"
	var rates [2][]float64
	for i, scale := range []float64{1, 20} {
		dir := fdaEarnedModel(t, fdaEarnedCrediting, scale, map[string]string{"financials.yaml": fin})
		o := earnedOptions(dir, t.TempDir())
		o.Detail = "SP7_M60_A"
		log := runLogged(t, o)
		if !strings.Contains(log, "earned rate settled in ") {
			t.Fatalf("no settled line:\n%s", log)
		}
		rates[i] = creditedAtResets(t, filepath.Join(o.Out, "fda"), filepath.Join(o.Out, "asset_cashflows.csv"), "SP7_M60_A", sp7Dur, -0.01, 0, 0.20)
	}
	same := true
	for k := range rates[0] {
		same = same && rates[0][k] == rates[1][k]
	}
	if same {
		t.Errorf("the FDA ×1 and ×20 credit the same rates %v: crediting does not follow the pool", rates[0])
	}
}

// A multi-scenario run projects an FDA on an earned renewal in each scenario,
// each crediting its own scenario's pool path (audit E3, F1).
func TestEarnedMethodEachScenario(t *testing.T) {
	dir := fdaEarnedModel(t, fdaEarnedCrediting, 1, map[string]string{
		"assets/interest_scenarios.csv": readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
			"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0100,0.0120,0.0150,0.0180,0.0200\n",
	})
	o := earnedOptions(dir, t.TempDir())
	o.Scenarios = "1,2"
	o.Detail = "SP7_M60_A"
	log := runLogged(t, o)
	if strings.Contains(log, "reads none") && strings.Contains(log[strings.Index(log, "reads none")-200:strings.Index(log, "reads none")], "fda") {
		t.Errorf("the FDA line is projected once:\n%s", log)
	}
	var rates [2][]float64
	for i, sc := range []string{"1", "2"} {
		scDir := filepath.Join(o.Out, "scenario_"+sc)
		rates[i] = creditedAtResets(t, filepath.Join(scDir, "fda"), filepath.Join(scDir, "asset_cashflows.csv"), "SP7_M60_A", sp7Dur, -0.01, 0, 0.20)
	}
	if rates[0][len(rates[0])-1] == rates[1][len(rates[1])-1] {
		t.Errorf("the scenarios credit the same rate: %v", rates[0])
	}
}

// Month 0 reads the pool's book yield: a policy whose guarantee period
// renews at the valuation date (SP7_M60_A issued 2025-02-15: 12 policy
// months completed) sets its renewal rate from path[0], the book yield,
// not month 0's own earned rate.
func TestEarnedMethodMonthZeroBookYield(t *testing.T) {
	dir := fdaEarnedModel(t, fdaEarnedCrediting, 1, nil)
	inforce := filepath.Join(dir, "fda_inforce.csv")
	if text := readFile(t, inforce); !strings.Contains(text, "SP7_M60_A,SPDA7,M,60,2023-03-15,") {
		t.Fatal("test setup: SP7_M60_A's issue date")
	} else if err := os.WriteFile(inforce, []byte(strings.Replace(text, "SP7_M60_A,SPDA7,M,60,2023-03-15,", "SP7_M60_A,SPDA7,M,60,2025-02-15,", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	o := earnedOptions(dir, t.TempDir())
	o.Detail = "SP7_M60_A"
	runLogged(t, o)
	credited := colValues(t, filepath.Join(o.Out, "fda", "SP7_M60_A_cashflows.csv"), "", "credited_rate")
	by := bookYieldOf(t, dir)
	if want := by - 0.01; math.Abs(credited[0]-want) > 1e-6 { // the log rounds to 4 decimals of a percent
		t.Errorf("month 0 credits %v, want the book yield %v − 1%% = %v", credited[0], by, want)
	}
}

// bookYieldOf is the fixture pool's book yield at the valuation date, as
// the run log's first earned rate pass reports it (to 4 decimals of a
// percent), read again from a run of the fixture as given.
func bookYieldOf(t *testing.T, dir string) float64 {
	t.Helper()
	o := earnedOptions(dir, "")
	log := runLogged(t, o)
	const key = "the pool's book yield "
	i := strings.Index(log, key)
	if i < 0 {
		t.Fatalf("no book yield in the log:\n%s", log)
	}
	s := log[i+len(key):]
	s = s[:strings.Index(s, "%")]
	x, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return x / 100
}

// fixedDeclared is the FIA's fixed strategy declared rate by month, from
// JUST_ISSUED_M60's detail.
func fixedDeclared(t *testing.T, out string) []float64 {
	t.Helper()
	return colValues(t, filepath.Join(out, "fia", "JUST_ISSUED_M60_cashflows.csv"), "", "credited_rate_FIXED")
}

// income: gross on the FIA's fixed strategy reads the pool's gross path:
// its declared rate exceeds the net's by the deductions (expenses, defaults,
// transaction costs, realised G/L) over the base.
func TestEarnedIncomeGrossFIA(t *testing.T) {
	gross := fiaRun(t, map[string]string{"fia.yaml": fileText(t, "fia.yaml",
		"declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}",
		"declared_rate_by_policy_year: {earned_rate: {income: gross}, target_spread: 0.01}")})
	net := fiaRun(t, nil)
	g, n := fixedDeclared(t, gross), fixedDeclared(t, net)
	gp, np := poolPath(t, filepath.Join(gross, "asset_cashflows.csv"), true), poolPath(t, filepath.Join(net, "asset_cashflows.csv"), false)
	for _, m := range []int{12, 24} {
		if math.Abs(g[m-1]-(gp[m-1]-0.01)) > earnedTolerance {
			t.Errorf("gross: declared %v in month %d, want the gross path %v − 1%%", g[m-1], m, gp[m-1])
		}
		if !(g[m-1] > n[m-1]+0.0005) {
			t.Errorf("month %d: declared on gross %v does not exceed net %v by the deductions (net path %v)", m, g[m-1], n[m-1], np[m-1])
		}
	}
}

// fiaRun runs the earned rate fixture (FIA and IUL only) with edits and
// the FIA's detail, and returns the output folder.
func fiaRun(t *testing.T, edits map[string]string) string {
	t.Helper()
	o := earnedOptions(earnedModel(t, edits), t.TempDir())
	o.Detail = "JUST_ISSUED_M60"
	runLogged(t, o)
	return o.Out
}

// Metamorphic: earned_rate: portfolio equals {income: net},
// {portfolio: ALL} and both, for a strategy and for a crediting renewal,
// to the last digit.
func TestEarnedKeysAbsentSame(t *testing.T) {
	base := fiaRun(t, nil)
	word := func(s string) map[string]string {
		return map[string]string{"fia.yaml": fileText(t, "fia.yaml", "{earned_rate: portfolio,", "{earned_rate: "+s+",")}
	}
	for _, s := range []string{"{income: net}", "{portfolio: ALL}", "{portfolio: ALL, income: net}"} {
		if a, b := readFile(t, filepath.Join(base, "fia", "aggregate_cashflows.csv")), readFile(t, filepath.Join(fiaRun(t, word(s)), "fia", "aggregate_cashflows.csv")); a != b {
			t.Errorf("earned_rate: %s differs from portfolio", s)
		}
	}
	runFDA := func(crediting string) string {
		o := earnedOptions(fdaEarnedModel(t, crediting, 1, nil), t.TempDir())
		runLogged(t, o)
		return readFile(t, filepath.Join(o.Out, "fda", "aggregate_cashflows.csv"))
	}
	absent := runFDA(fdaEarnedCrediting)
	for _, keys := range []string{"{income: net}", "{portfolio: ALL}", "{portfolio: ALL, income: net}"} {
		if absent != runFDA(strings.Replace(fdaEarnedCrediting, "earned_rate: portfolio,", "earned_rate: "+keys+",", 1)) {
			t.Errorf("a crediting earned_rate: %s differs from portfolio", keys)
		}
	}
}

// income on NIER financials is a load error: the NIER is one rate. An
// income other than net or gross is a load error too, in both forms.
func TestEarnedIncomeErrors(t *testing.T) {
	raw, _ := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	start, end := strings.Index(string(raw), "  crediting:"), strings.Index(string(raw), "  contract:")
	for _, c := range []struct{ earned, want string }{
		{"{income: gross}", "crediting earned_rate income gross: the financials' investment_income is nier"},
		{"{income: bogus}", "income"},
	} {
		path := writeFDABasis(t, raw, start, end, "  crediting: {guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: "+c.earned+"}, floor: 0.01}\n")
		o := Options{Projection: writeProjection(t, "fda", path), Reserves: "none", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml"}
		if err := Check(o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.earned, err)
		}
	}
	dir := earnedModel(t, map[string]string{"fia.yaml": fileText(t, "fia.yaml",
		"declared_rate_by_policy_year: {earned_rate: portfolio,", "declared_rate_by_policy_year: {earned_rate: {income: bogus},")})
	if err := Check(earnedOptions(dir, "")); err == nil || !strings.Contains(err.Error(), "income") {
		t.Errorf("earned_rate {income: bogus}: err = %v", err)
	}
	dir = earnedModel(t, map[string]string{"fia.yaml": fileText(t, "fia.yaml",
		"declared_rate_by_policy_year: {earned_rate: portfolio,", "declared_rate_by_policy_year: {earned_rate: {income: net, spread: 0.01},")})
	if err := Check(earnedOptions(dir, "")); err == nil || !strings.Contains(err.Error(), "takes portfolio and income, not spread") {
		t.Errorf("earned_rate {income: net, spread}: err = %v", err)
	}
}

// A pool with no strategy (no cash rate, so no borrowing rate): on a
// 10-year horizon its cash goes negative, an error when a line reads the
// earned rate and a warning (run log, run_inputs.csv) when none does; on a
// 30-year horizon its bonds run off and the base reaches 0 with the FIA's
// policies in force, an error naming the line and the month (audit E4).
func TestEarnedPoolErrors(t *testing.T) {
	horizon := func(y string) map[string]string {
		return map[string]string{"projection.yaml": fileText(t, "projection.yaml", "horizon_years: 10", "horizon_years: "+y)}
	}
	run := func(edits map[string]string) (string, error) {
		o := earnedOptions(earnedModel(t, edits), t.TempDir())
		o.Strategy = "none"
		var log bytes.Buffer
		o.Log = &log
		err := Run(context.Background(), o)
		return o.Out, err
	}
	if _, err := run(horizon("10")); err == nil || !strings.Contains(err.Error(), "cash is negative (") || !strings.Contains(err.Error(), "at the end of projection month 1,") ||
		!strings.Contains(err.Error(), "a line reads the pool's earned rate: give cash.borrowing_rate") {
		t.Errorf("negative cash, a line reading: err = %v", err)
	}
	if _, err := run(horizon("30")); err == nil || !strings.Contains(err.Error(), "line fia reads the asset pool's earned rate, and the pool's base") ||
		!strings.Contains(err.Error(), "is 0.00 at the start of projection month") {
		t.Errorf("base 0: err = %v", err)
	}
	onRates := horizon("10")
	onRates["fia.yaml"] = fileText(t, "fia.yaml", "earned_rate: portfolio,", "earned_rate: 0.05,")
	onRates["iul.yaml"] = fileText(t, "iul.yaml", "earned_rate: portfolio,", "earned_rate: 0.05,")
	out, err := run(onRates)
	if err != nil {
		t.Fatalf("negative cash, no line reading: %v", err)
	}
	if inputs := readFile(t, filepath.Join(out, "run_inputs.csv")); !strings.Contains(inputs, "warning,\"the asset pool's cash is negative (") {
		t.Errorf("run_inputs.csv has no negative cash warning:\n%s", inputs)
	}
}

// An earned rate's portfolio other than ALL is a load error, in both
// forms; ALL is the keys left out (TestEarnedKeysAbsentSame).
func TestEarnedPortfolioOther(t *testing.T) {
	const want = "earned rate portfolio OTHER: only ALL in this release; tagged portfolios come later"
	dir := earnedModel(t, map[string]string{"fia.yaml": fileText(t, "fia.yaml",
		"declared_rate_by_policy_year: {earned_rate: portfolio,", "declared_rate_by_policy_year: {earned_rate: {portfolio: OTHER},")})
	if err := Check(earnedOptions(dir, "")); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("earned_rate: err = %v", err)
	}
	dir = fdaEarnedModel(t, strings.Replace(fdaEarnedCrediting, "earned_rate: portfolio,", "earned_rate: {portfolio: OTHER},", 1), 1, nil)
	if err := Check(earnedOptions(dir, "")); err == nil || !strings.Contains(err.Error(), "renewal.earned_rate.portfolio: "+want) {
		t.Errorf("a crediting earned_rate: err = %v", err)
	}
}

// A new-business FDA on an earned renewal with issue: {rate: 0.03} credits
// 3% for its first 12 months (issued in month 13), then the pool's earned
// path; without issue (the renewal's source) it credits the earned path
// from issue.
func TestEarnedIssueNewBusiness(t *testing.T) {
	monthly := func(crediting string) []float64 {
		// scale_to: none: a new business line's own statements open with no liabilities to scale to
		dir := fdaEarnedModel(t, crediting, 1, map[string]string{"financials.yaml": "format_version: 3\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: none}\ninitial_surplus: 25000\n"})
		os.WriteFile(filepath.Join(dir, "cells.csv"), []byte("plan_code,sex,issue_age,premium_mode,pay_years,modal_premium,cohort,weight\nSPDA7,M,60,single,1,100000.00,,1\n"), 0o644)
		os.WriteFile(filepath.Join(dir, "plan.yaml"), []byte("cells: cells.csv\nissues: [{from: 2027-02, to: 2027-02, policies_per_month: 10}]\n"), 0o644)
		p := filepath.Join(dir, "projection.yaml")
		text := strings.Replace(readFile(t, p), "    reserves: reserves.yaml\n\nasset_portfolios:", "    reserves: reserves.yaml\n    new_business: plan.yaml\n\nasset_portfolios:", 1)
		os.WriteFile(p, []byte(text), 0o644)
		o := earnedOptions(dir, t.TempDir())
		runLogged(t, o)
		agg := filepath.Join(o.Out, "fda_nb", "aggregate_cashflows.csv")
		ic, av := colValues(t, agg, "ALL", "interest_credited"), colValues(t, agg, "ALL", "account_value_bom")
		out := make([]float64, len(ic))
		for i := range ic {
			if av[i] > 0 {
				out[i] = math.Pow(1+ic[i]/av[i], 12) - 1
			}
		}
		return out
	}
	with := monthly(strings.Replace(fdaEarnedCrediting, "    floor: 0.0\n", "    issue: {rate: 0.03}\n    floor: 0.0\n", 1))
	without := monthly(fdaEarnedCrediting)
	// Interest credited over the account value at the start of the month,
	// annualised: the credited rate to within the month's exits (month 13,
	// the issue month, opens with no account value).
	for m := 14; m <= 24; m++ {
		if math.Abs(with[m-1]-0.03) > 1e-4 {
			t.Errorf("with issue: month %d credits %v, want 3%%", m, with[m-1])
		}
		if math.Abs(without[m-1]-0.03) < 0.005 {
			t.Errorf("without issue: month %d credits %v, near the issue rate", m, without[m-1])
		}
	}
	if math.Abs(with[24]-without[24]) > earnedTolerance {
		t.Errorf("month 25: with issue %v, without %v: the earned rate after the first period differs", with[24], without[24])
	}
}

// earnedBasis is testdata's basis name with its crediting block (the key
// block, two spaces in, to the next key of the same block) replaced by
// block, the block's own scenario keys dropped (the projection names the
// scenarios) and its relative paths made absolute; written to a temporary
// file.
func earnedBasis(t *testing.T, name, key, block string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	s := readFile(t, filepath.Join(td, name))
	start := strings.Index(s, "\n  "+key+":\n")
	if start < 0 {
		t.Fatalf("%s has no %s", name, key)
	}
	end := start + 1
	for {
		nl := strings.Index(s[end:], "\n")
		end += nl + 1
		if !strings.HasPrefix(s[end:], "   ") { // the next key of the block
			break
		}
	}
	s = s[:start+1] + block + s[end:]
	s = regexp.MustCompile(`(?m)^  (interest_scenarios|scenario):.*\n`).ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "../tables/", filepath.Join(td, "..", "tables")+"/")
	s = regexp.MustCompile(`(table: )([a-z_/0-9]+\.csv)`).ReplaceAllString(s, "${1}"+td+"/$2")
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Done when (SPEC_1): an FDA, a UL and an ISWL line on an earned renewal and
// the FIA and IUL fixture lines run together against the starter ALM pool
// in a multi-scenario run, settle in each scenario, and each line is
// projected in each scenario on its own scenario's pool path (the FDA's
// resets checked against the path; every line's results differ between
// the scenarios).
func TestEarnedAllProductsScenarios(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	earned := "    guarantee_months: 12\n    stub: {rate: 0.04}\n    renewal: {earned_rate: portfolio, spread: -0.01}\n    floor: 0.0\n"
	ul := earnedBasis(t, "liability_assumptions_ul.yaml", "crediting", "  crediting:\n"+earned)
	iswl := earnedBasis(t, "liability_assumptions_iswl.yaml", "accumulation_rate", "  accumulation_rate:\n"+strings.Replace(earned, "floor: 0.0", "floor: 0.015", 1)) // the floor is the guaranteed rate
	lines := ""
	for _, l := range [][4]string{{"ul", "ul", "modelpoints_ul.csv", "actuarigo_ul.yaml"}, {"iswl", "iswl", "modelpoints_iswl.csv", "actuarigo_iswl.yaml"}} {
		basis := ul
		if l[0] == "iswl" {
			basis = iswl
		}
		lines += "  - name: " + l[0] + "\n    product: " + l[1] + "\n    inforce: " + filepath.Join(td, l[2]) + "\n    inforce_layout: " + filepath.Join(td, "inforce", l[3]) + "\n    assumptions: " + basis + "\n"
	}
	proj := strings.Replace(readFile(t, "../../testdata/earned_portfolio/projection.yaml"), "\nasset_portfolios:", "\n"+lines+"\nasset_portfolios:", 1)
	dir := fdaEarnedModel(t, fdaEarnedCrediting, 1, map[string]string{
		"projection.yaml": proj,
		// scale_to: none: the lines without a reserve basis here have no opening liabilities of their own to scale to
		"financials.yaml": "format_version: 3\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: none}\ninitial_surplus: 25000\n",
		"assets/interest_scenarios.csv": readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
			"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0100,0.0120,0.0150,0.0180,0.0200\n",
	})
	o := earnedOptions(dir, t.TempDir())
	o.Scenarios = "1,2"
	o.Detail = "SP7_M60_A"
	log := runLogged(t, o)
	for _, want := range []string{"earned rate scenario 1: settled in ", "earned rate scenario 2: settled in "} {
		if !strings.Contains(log, want) {
			t.Errorf("log has no %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "reads none") {
		t.Errorf("a line is projected once:\n%s", log)
	}
	for _, sc := range []string{"1", "2"} {
		scDir := filepath.Join(o.Out, "scenario_"+sc)
		creditedAtResets(t, filepath.Join(scDir, "fda"), filepath.Join(scDir, "asset_cashflows.csv"), "SP7_M60_A", sp7Dur, -0.01, 0, 0.20)
	}
	for _, line := range []string{"fda", "ul", "iswl", "fia", "iul"} {
		a := readFile(t, filepath.Join(o.Out, "scenario_1", line, "aggregate_cashflows.csv"))
		b := readFile(t, filepath.Join(o.Out, "scenario_2", line, "aggregate_cashflows.csv"))
		if a == b {
			t.Errorf("%s: the same results in both scenarios", line)
		}
	}
}

// The FIA's fixed strategy declared rate on the solved pool path stops at
// its ceiling, 20% by default: a pool of one bond at a 30% coupon with
// cash earning 3% (borrowing at 4%) and no trading, solved in the loop,
// earns about 34% a year, and every declared rate on it less the 1% target
// spread is held at 0.20; with ceiling: 0.50 the same run declares the
// pool's rate less 1%. (A pool running off towards 0 with earning cash
// cannot earn above its bonds' yield and the cash rate on the base, which
// holds positive cash: its rate does not spike, and a base reaching 0 is
// an error, TestEarnedPoolErrors.)
func TestEarnedCeilingOnPool(t *testing.T) {
	edits := func(ceiling string) map[string]string {
		fia := readFile(t, "../../testdata/earned_portfolio/fia.yaml")
		if ceiling != "" {
			fia = strings.Replace(fia, "      declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}\n",
				"      declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}\n      ceiling: "+ceiling+"\n", 1)
		}
		return map[string]string{
			"fia.yaml": fia,
			"assets/holdings.csv": "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n" +
				"B1,fixed,1000000,1000000,1000000,0.30,12,2040-01-31,,,AA,\n",
			"assets/bonds_assumptions.yaml": "format_version: 3\ninvestment_expense: 0\ndefaults: {rate: 0}\n",
			"strategies/hold.yaml":              "format_version: 3\nkind: none\ncash: {rate: 0.03, borrowing_rate: 0.04}\n",
			"projection.yaml": fileText(t, "projection.yaml", "    file: strategies/starter_fixed.yaml\n",
				"    file: strategies/starter_fixed.yaml\n  - name: hold\n    file: strategies/hold.yaml\n"),
		}
	}
	run := func(ceiling string) (declared, path []float64) {
		o := earnedOptions(earnedModel(t, edits(ceiling)), t.TempDir())
		o.Strategy = "hold"
		o.Detail = "JUST_ISSUED_M60"
		if log := runLogged(t, o); !strings.Contains(log, "earned rate settled in ") {
			t.Fatalf("does not settle:\n%s", log)
		}
		return fixedDeclared(t, o.Out), poolPath(t, filepath.Join(o.Out, "asset_cashflows.csv"), false)
	}
	capped, path := run("")
	open, openPath := run("0.50")
	// JUST_ISSUED_M60's anniversaries (as TestEarnedPortfolioStarter):
	// declared at time index m−1 on path[m−1]. The pool's rate falls as
	// premiums reach cash at 3%, so the first two years are above 21%.
	for _, m := range []int{12, 24} {
		i := m - 1
		if !(path[i]-0.01 > 0.21) {
			t.Fatalf("month %d: the pool's rate %v less 1%% does not pass the ceiling", m, path[i])
		}
		if capped[i] != 0.20 {
			t.Errorf("month %d: declared %v on the pool's %v, want the default ceiling 0.20", m, capped[i], path[i])
		}
		if want := openPath[i] - 0.01; math.Abs(open[i]-want) > earnedTolerance {
			t.Errorf("ceiling 0.50, month %d: declared %v, want the pool's %v less 1%%", m, open[i], openPath[i])
		}
	}
}
