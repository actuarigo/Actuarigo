package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// modcoRun runs the FDA line fda_re on testdata's three-scenario basis,
// with basis laid over it when not "" (its keys replace the file's), and
// on the modco treaty modcoRate, over every scenario of the interest rate
// scenarios at scen (testdata's three when ""), into a new folder; it
// returns the folder and the run's error.
func modcoRun(t *testing.T, modcoRate, basis, scen string) (string, error) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	re := write("re.yaml", "treaties:\n  - {name: modco_spda_80, form: modco, quota_share: 0.80, allowance_pct_of_premium_by_policy_year: [0.02], modco_rate: "+modcoRate+"}\n")
	assumptions := td + "/fda_three_scenarios.yaml"
	if basis != "" {
		assumptions = write("fda.yaml", "extends: "+assumptions+"\n"+basis)
	}
	if scen == "" {
		scen = td + "/interest_scenarios_3.yaml"
	}
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nscenarios: {interest: "+scen+", run: 1}\n"+
		"lines_of_business:\n  - {name: fda_re, product: fda, inforce: "+td+"/modelpoints_fda.csv, inforce_layout: "+td+"/inforce/actuarigo_fda.yaml"+
		", assumptions: "+assumptions+", reserve_method: pv_cash_flows, reinsurance: "+re+"}\n")
	out := filepath.Join(dir, "out")
	err := Run(context.Background(), Options{Projection: withPVReserves(t, proj), Scenarios: "all",
		Nonforfeiture: "none", Financials: "none", Out: out, Workers: 2})
	return out, err
}

// IV1e (IV_source_minus_one row 25): a modco rate built from the 5-year
// scenario rate plus a spread that gives -1, or -1.5, in some months is
// refused before any record is projected (it ran, and published NaN at
// -1.5), with how it was built, the scenario, the first month and the
// count and first few of the others; -0.9999 runs (D9).
func TestModcoBuiltRateMinusOneRefused(t *testing.T) {
	// Scenario 3 falls from 5% to 3% at month 13 (time 12), for the
	// projection's 48 last months: 0.03 × 1 - 1.03 is -1 there, and
	// 0.03 × 50 - 3 is -1.5 (0.05 × 50 - 3 = -0.5 before, and in scenarios
	// 1 and 2).
	for _, c := range []struct{ scalar, spread float64 }{{1, -1.03}, {50, -3}} {
		r := 0.03*c.scalar + c.spread
		out, err := modcoRun(t, fmt.Sprintf("{tenor: 5y, scalar: %v, spread: %v}", c.scalar, c.spread), "", "")
		want := fmt.Sprintf("re.yaml: treaty modco_spda_80: modco_rate: scenario 3, month 13: the annual rate must be finite and greater than minus 100 percent: "+
			"the 5y scenario rate 0.03 × scalar %v + spread %v = %v; so too in 47 more months of the scenario: month 14 (0.03 × %v + %v = %v), "+
			"month 15 (0.03 × %v + %v = %v), month 16 (0.03 × %v + %v = %v), and 44 more", c.scalar, c.spread, r, c.scalar, c.spread, r, c.scalar, c.spread, r, c.scalar, c.spread, r)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%v: err = %v\nwant %q", c, err, want)
		}
		if strings.Contains(err.Error(), "scenario 1,") || strings.Contains(err.Error(), "scenario 2,") {
			t.Errorf("%v: only scenario 3 fails: %v", c, err)
		}
		if _, serr := os.Stat(out); !os.IsNotExist(serr) {
			t.Errorf("%v: the run wrote %s before refusing (%v)", c, out, serr)
		}
	}
	if _, err := modcoRun(t, "{tenor: 5y, scalar: 1, spread: -1.0299}", "", ""); err != nil {
		t.Errorf("0.03 - 1.0299 = -0.9999: %v", err)
	}
}

// Two rate sources failing in different scenarios (the treaty's modco
// rate in scenario 3, the crediting renewal rate in scenario 2): one error
// listing both.
func TestBuiltRatesMinusOneListedTogether(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rates.csv"), []byte("scenario,time,5y,10y\n1,0,0.25,0.25\n2,0,0.25,0.25\n2,12,0.25,-0.5\n3,0,0.25,0.25\n3,12,-0.5,0.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	layout := filepath.Join(dir, "rates.yaml")
	if err := os.WriteFile(layout, []byte("file: {path: rates.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 5y, column: 5y}\n  - {tenor: 10y, column: 10y}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := modcoRun(t, "{tenor: 5y, scalar: 1, spread: -0.5}", "account_value:\n  crediting:\n    renewal: {tenor: 10y, scalar: 1, spread: -0.5}\n", layout)
	for _, want := range []string{
		"fda.yaml: account_value.crediting.renewal: scenario 2, month 13: the annual rate must be finite and greater than minus 100 percent: the 10y scenario rate -0.5 × scalar 1 + spread -0.5 = -1; so too in 47 more months",
		"re.yaml: treaty modco_spda_80: modco_rate: scenario 3, month 13: the annual rate must be finite and greater than minus 100 percent: the 5y scenario rate -0.5 × scalar 1 + spread -0.5 = -1; so too in 47 more months",
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v\nwant %q", err, want)
		}
	}
	if err != nil && len(regexp.MustCompile(`scenario \d+, month`).FindAllString(err.Error(), -1)) != 2 {
		t.Errorf("two failures, each once: %v", err)
	}
}

// IV1e: a crediting rate off the portfolio's earned rate (on NIER
// financials, 5%) driven to -1 or below is refused where it is used,
// naming the record, the scenario and the month (it was floored); the
// issue rate left out is the renewal rate, so it fails first; -0.9999 runs.
func TestEarnedCreditingMinusOneRefusedInRun(t *testing.T) {
	raw, _ := os.ReadFile("../../testdata/liability_assumptions_fda.yaml")
	start, end := strings.Index(string(raw), "  crediting:"), strings.Index(string(raw), "  contract:")
	run := func(spread string) error {
		path := writeFDABasis(t, raw, start, end, "  crediting: {guarantee_months: 12, stub: {rate: 0.04}, renewal: {earned_rate: portfolio, spread: "+spread+"}, floor: 0.01}\n")
		return Run(context.Background(), Options{Projection: writeProjection(t, "fda", path), Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Workers: 1})
	}
	err := run("-1.06")
	if err == nil || !regexp.MustCompile(`[A-Z0-9_]+: account [^:]+: (issue|renewal): scenario 1, month \d+: the portfolio's earned rate 0.05 × scalar 1 \+ spread -1.06 = -1.01 must be greater than -1`).MatchString(err.Error()) {
		t.Errorf("spread -1.06: %v", err)
	}
	if err := run("-1.0499"); err != nil {
		t.Errorf("spread -1.0499: %v", err)
	}
}

// IV1e: an FIA fixed strategy's declared rate off the asset pool's earned
// rate (less a target spread of 1.5) at or below -1 is refused where it
// is used, naming the record and the month (it was floored).
func TestEarnedDeclaredRateMinusOneRefusedInRun(t *testing.T) {
	dir := earnedModel(t, map[string]string{"fia.yaml": fileText(t, "fia.yaml",
		"declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}", "declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 1.5}")})
	err := Run(context.Background(), earnedOptions(dir, ""))
	if err == nil || !regexp.MustCompile(`month \d+: the portfolio's earned rate [-0-9.e]+ × scalar 1 \+ spread -1.5 = [-0-9.e]+ must be greater than -1`).MatchString(err.Error()) {
		t.Errorf("target spread 1.5: %v", err)
	}
}
