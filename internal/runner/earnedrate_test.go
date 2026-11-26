package runner

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// earnedModel copies the earned rate fixture (testdata/earned_portfolio:
// an FIA and an IUL line reading the asset pool's earned rate, on the
// starter ALM pool) into a temporary folder, with edits (file name to its
// new text) laid over it, and returns the folder.
func earnedModel(t *testing.T, edits map[string]string) string {
	t.Helper()
	src, _ := filepath.Abs("../../testdata/earned_portfolio")
	tables, _ := filepath.Abs("../../tables")
	dir := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		raw = bytes.ReplaceAll(raw, []byte("../../tables/"), []byte(tables+"/"))
		dst := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(dst), 0o755)
		return os.WriteFile(dst, raw, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range edits {
		text = strings.ReplaceAll(text, "../../tables/", tables+"/")
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func earnedOptions(dir, out string) Options {
	return Options{Projection: filepath.Join(dir, "projection.yaml"), Reserves: "none", Nonforfeiture: "none",
		Financials: filepath.Join(dir, "financials.yaml"), Strategy: "starter_fixed", Workers: 1, Out: out}
}

// readFile is a file's text, the test failing when it does not read.
func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// fileText is the text of the file name in the fixture, with the
// replacements (old, new pairs) made, each of which must be found.
func fileText(t *testing.T, name string, pairs ...string) string {
	t.Helper()
	s := readFile(t, filepath.Join("../../testdata/earned_portfolio", name))
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(s, pairs[i]) {
			t.Fatalf("%s has no %q", name, pairs[i])
		}
		s = strings.ReplaceAll(s, pairs[i], pairs[i+1])
	}
	return s
}

// colValues is a CSV column's values as numbers, from the rows whose
// group is group (every row when the file has no group column).
func colValues(t *testing.T, path, group, name string) []float64 {
	t.Helper()
	rows := readCSV(t, path)
	c := column(t, rows, name)
	g := -1
	if len(rows[0]) > 0 && rows[0][0] == "group" {
		g = 0
	}
	var out []float64
	for _, r := range rows[1:] {
		if g >= 0 && r[g] != group {
			continue
		}
		x, err := strconv.ParseFloat(r[c], 64)
		if err != nil {
			t.Fatalf("%s: %s %q: %v", path, name, r[c], err)
		}
		out = append(out, x)
	}
	return out
}

func runLogged(t *testing.T, o Options) string {
	t.Helper()
	var log bytes.Buffer
	o.Log = &log
	if err := Run(context.Background(), o); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	return log.String()
}

// An FIA and an IUL line reading the asset pool's earned rate run against
// the starter ALM pool and settle. The rate a renewal or anniversary
// starting in month m reads is the pool's earned rate in month m − 1, as
// asset_cashflows.csv reports it, and in month 1 the pool's book yield.
func TestEarnedPortfolioStarter(t *testing.T) {
	dir := earnedModel(t, nil)
	o := earnedOptions(dir, t.TempDir())
	o.Detail = "JUST_ISSUED_M60,JUST_ISSUED_F40"
	log := runLogged(t, o)
	if !strings.Contains(log, "earned rate settled in ") {
		t.Fatalf("no settled line:\n%s", log)
	}
	if !strings.Contains(readFile(t, filepath.Join(o.Out, "run_inputs.csv")), "\nearned_rate,settled in ") {
		t.Error("run_inputs.csv records no earned rate passes")
	}
	earned := poolPath(t, filepath.Join(o.Out, "asset_cashflows.csv"), false) // month 0 first
	for _, c := range []struct {
		line, id string
		spread   float64
		floor    float64
	}{{"fia", "JUST_ISSUED_M60", 0.01, 0}, {"iul", "JUST_ISSUED_F40", 0.01, 0.02}} {
		declared := colValues(t, filepath.Join(o.Out, c.line, c.id+"_cashflows.csv"), "", "credited_rate_FIXED")
		// Issued on the valuation date: declared in month 1 on the book yield, then at month
		// 12 (its first anniversary) and 24 on the months before.
		for _, m := range []int{12, 24} {
			want := math.Max(c.floor, earned[m-1]-c.spread)
			if math.Abs(declared[m-1]-want) > 1e-6 {
				t.Errorf("%s: declared rate in month %d %v, want month %d's earned rate %v less %v = %v", c.line, m, declared[m-1], m-1, earned[m-1], c.spread, want)
			}
		}
		if declared[0] == declared[11] {
			t.Errorf("%s: the declared rate did not move at the anniversary", c.line)
		}
	}
	solved := colValues(t, filepath.Join(o.Out, "fia", "aggregate_cashflows.csv"), "ALL", "solved_rate_SP500_CAP")
	if solved[11] <= 0.01 || solved[11] >= 0.25 {
		t.Errorf("the cap solved at month 12 is %v", solved[11])
	}
}

// A one-bond pool at a known book yield with no trading earns its book
// yield every month: the run settles in two passes, and every solved cap
// and declared rate is the one C1b gives on an earned rate of {rate: <book
// yield>}.
func TestEarnedPortfolioOneBond(t *testing.T) {
	const coupon = 0.05
	by := math.Pow(1+coupon/12, 12) - 1
	edits := map[string]string{
		"assets/holdings.csv": "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate\n" +
			"B1,fixed,1000000,1000000,1000000,0.05,12,2040-01-31,,,AA,\n",
		"assets/bonds_assumptions.yaml": "format_version: 3\ninvestment_expense: 0\ndefaults: {rate: 0}\n",
		// No trading, and cash that goes negative borrowing at 0 (a pool with
		// negative cash and no borrowing_rate is an error when a line reads
		// its earned rate); negative cash is not in the crediting base.
		"strategies/hold.yaml": "format_version: 3\nkind: none\ncash: {rate: 0, borrowing_rate: 0}\n",
		"projection.yaml": fileText(t, "projection.yaml", "    file: strategies/starter_fixed.yaml\n",
			"    file: strategies/starter_fixed.yaml\n  - name: hold\n    file: strategies/hold.yaml\n"),
	}
	dir := earnedModel(t, edits)
	o := earnedOptions(dir, t.TempDir())
	o.Strategy = "hold"
	log := runLogged(t, o)
	if !strings.Contains(log, "earned rate settled in 2 passes; largest move in the last 0.0000% a year") {
		t.Fatalf("does not settle in 2 passes:\n%s", log)
	}
	earned := poolPath(t, filepath.Join(o.Out, "asset_cashflows.csv"), false)
	for m := 1; m < len(earned); m++ {
		if math.Abs(earned[m]-by) > 1e-6 {
			t.Fatalf("month %d earns %v, not the book yield %v", m, earned[m], by)
		}
	}

	// The same lines on the book yield as a rate.
	rate := fmt.Sprintf("{rate: %s}", strconv.FormatFloat(by, 'g', -1, 64))
	for name, edit := range map[string][]string{
		"fia.yaml": {"{earned_rate: portfolio, target_spread: 0.01}", "{earned_rate: " + rate + ", target_spread: 0.01}",
			"{earned_rate: portfolio, target_spread: 0.0225}", "{earned_rate: " + rate + ", target_spread: 0.0225}"},
		"iul.yaml": {"{earned_rate: portfolio, target_spread: 0.01}", "{earned_rate: " + rate + ", target_spread: 0.01}",
			"{earned_rate: portfolio, target_spread: 0.0}", "{earned_rate: " + rate + ", target_spread: 0.0}"},
	} {
		edits[name] = fileText(t, name, edit...)
	}
	ob := earnedOptions(earnedModel(t, edits), t.TempDir())
	ob.Strategy = "hold"
	if log := runLogged(t, ob); strings.Contains(log, "earned rate ") {
		t.Errorf("a run on rates logs earned rate passes:\n%s", log)
	}
	for _, c := range [][2]string{{"fia", "solved_rate_SP500_CAP"}, {"fia", "option_budget_SP500_CAP"}, {"iul", "solved_rate_SP500_CAP"},
		{"fia", "account_value_eom"}, {"iul", "account_value_eom"}} {
		a := colValues(t, filepath.Join(o.Out, c[0], "aggregate_cashflows.csv"), "ALL", c[1])
		b := colValues(t, filepath.Join(ob.Out, c[0], "aggregate_cashflows.csv"), "ALL", c[1])
		nonzero := false
		for i := range a {
			if math.Abs(a[i]-b[i]) > 1e-6*math.Max(1, math.Abs(b[i])) {
				t.Fatalf("%s %s month %d: %v on the portfolio, %v on the rate", c[0], c[1], i+1, a[i], b[i])
			}
			nonzero = nonzero || b[i] != 0
		}
		if !nonzero {
			t.Errorf("%s %s is never set", c[0], c[1])
		}
	}
}

// A pool buying new money as the scenario's rates rise: its earned rate
// rises, the solved caps follow, and the run settles within 5 passes.
func TestEarnedPortfolioRising(t *testing.T) {
	dir := earnedModel(t, map[string]string{
		"assets/interest_scenarios.csv": "scenario,time,3m,1y,5y,10y,30y\n" +
			"1,0,0.0400,0.0420,0.0450,0.0480,0.0500\n" +
			"1,24,0.0600,0.0620,0.0650,0.0680,0.0700\n" +
			"1,60,0.0900,0.0920,0.0950,0.0980,0.1000\n",
	})
	o := earnedOptions(dir, t.TempDir())
	log := runLogged(t, o)
	if !strings.Contains(log, "earned rate settled in ") {
		t.Fatalf("does not settle:\n%s", log)
	}
	earned := colValues(t, filepath.Join(o.Out, "asset_cashflows.csv"), "", "earned_rate")
	if !(earned[96] > earned[12]+0.01) {
		t.Errorf("the earned rate does not rise: month 12 %v, month 96 %v", earned[12], earned[96])
	}
	solved := colValues(t, filepath.Join(o.Out, "fia", "aggregate_cashflows.csv"), "ALL", "solved_rate_SP500_CAP")
	var caps []float64
	for _, x := range solved {
		if x != 0 {
			caps = append(caps, x)
		}
	}
	if len(caps) < 4 || !(caps[len(caps)-1] > caps[0]) {
		t.Errorf("the solved caps do not follow the earned rate up: %v", caps)
	}
}

// earned_rate: portfolio needs the projection's asset pool and statements
// earning its income: a load error otherwise, by Check and Run alike.
func TestEarnedPortfolioLoadErrors(t *testing.T) {
	noPool := fileText(t, "projection.yaml", "asset_portfolios:\n  - name: starter\n    assumptions: assets/portfolio_assumptions.yaml\n    classes:\n      - {name: starter, file: assets/holdings.csv, layout: formats/assets/starter_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}\n", "")
	for _, c := range []struct {
		edits      map[string]string
		financials string // "" for the fixture's
		strategy   string
		want       string
	}{
		{nil, "none", "starter_fixed", "earned_rate: portfolio reads the asset pool's earned rate, so give financials with investment_income: asset_portfolio"},
		{map[string]string{"financials.yaml": "format_version: 3\ninvestment_income: nier\nnier: 0.05\ninitial_surplus: 25000\n"}, "", "starter_fixed",
			"earned_rate: portfolio reads the asset pool's earned rate, but the financials' investment_income is nier"},
		// The statements' loader refuses the run before the line's check.
		{map[string]string{"projection.yaml": noPool}, "", "none", "investment income is asset_portfolio but this projection selects no portfolios"},
	} {
		dir := earnedModel(t, c.edits)
		o := earnedOptions(dir, t.TempDir())
		o.Strategy = c.strategy
		if c.financials != "" {
			o.Financials = c.financials
		}
		if err := Check(o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Check: want %q, got %v", c.want, err)
		}
		o.Log = &bytes.Buffer{}
		if err := Run(context.Background(), o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Run: want %q, got %v", c.want, err)
		}
	}
}

// Each scenario of a multi-scenario run, and each sensitivity, solves the
// earned rate on its own.
func TestEarnedPortfolioScenariosAndSensitivities(t *testing.T) {
	dir := earnedModel(t, map[string]string{
		"assets/interest_scenarios.csv": readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
			"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0200,0.0220,0.0250,0.0280,0.0300\n",
		"sens_financials.yaml": "extends: financials.yaml\ninitial_surplus: 50000\n",
		"sensitivities.yaml":   "format_version: 2\nsensitivities:\n  - name: more_surplus\n    financials: sens_financials.yaml\n",
	})
	o := earnedOptions(dir, t.TempDir())
	o.Scenarios = "1,2"
	o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
	log := runLogged(t, o)
	for _, want := range []string{"earned rate scenario 1: settled in ", "earned rate scenario 2: settled in ",
		"line        fia  on its own assumptions (" + filepath.Join(dir, "fia.yaml") + "): it reads the asset pool's earned rate"} {
		if !strings.Contains(log, want) {
			t.Errorf("log has no %q:\n%s", want, log)
		}
	}
	inputs := readFile(t, filepath.Join(o.Out, "run_inputs.csv"))
	for _, want := range []string{"\nearned_rate,\"scenario 1, settled in ", "\nearned_rate,\"scenario 2, settled in ",
		"\nearned_rate,\"sensitivity more_surplus, scenario 1, settled in ", "\nearned_rate,\"sensitivity more_surplus, scenario 2, settled in "} {
		if !strings.Contains(inputs, want) {
			t.Errorf("run_inputs.csv has no %q:\n%s", want, inputs)
		}
	}
	a := colValues(t, filepath.Join(o.Out, "scenario_1", "fia", "aggregate_cashflows.csv"), "ALL", "solved_rate_SP500_CAP")
	b := colValues(t, filepath.Join(o.Out, "scenario_2", "fia", "aggregate_cashflows.csv"), "ALL", "solved_rate_SP500_CAP")
	if a[11] == b[11] {
		t.Errorf("the scenarios solve the same cap: %v", a[11])
	}
}
