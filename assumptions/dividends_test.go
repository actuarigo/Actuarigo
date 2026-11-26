package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const dividendsYAML = `dividends:
  scale:
    table:
      - {plan: P2, value: scale2.csv}
      - {value: scale.csv}
  pua_purchase_rate: {table: purchase.csv}
  accumulation_rate: 0.03
`

// writeParBasis writes validYAML plus a dividends block, with its tables
// beside it.
func writeParBasis(t *testing.T, div string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"scale.csv":    "issue_age,policy_year,rate\n35,1,0\n35,2,2.5\n35,3,3.0\n36,1,0\n36,2,2.6\n36,3,3.1\n",
		"scale2.csv":   "issue_age,policy_year,rate\n35,1,1\n35,2,2\n36,1,1\n36,2,2\n",
		"pua.csv":      "issue_age,policy_year,rate\n35,1,0\n35,2,4.5\n35,3,5.0\n36,1,0\n36,2,4.6\n36,3,5.1\n",
		"purchase.csv": "attained_age,rate\n35,0.25\n36,0.26\n37,0.27\n",
		"cv.csv":       "attained_age,rate\n35,0.2\n36,0.21\n37,0.22\n",
		"zero.csv":     "attained_age,rate\n35,0.25\n36,0\n",
		"per1000.csv":  "attained_age,rate\n35,250\n36,260\n",
		"byage.csv":    "attained_age,rate\n35,4.0\n36,4.5\n",
		"np.csv":       "issue_age,rate\n35,4.0\n36,4.5\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	table, err := filepath.Abs("../testdata/tables/2015_preneed_basic_male_alb.csv")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(p, []byte(strings.Replace(validYAML, "TABLE", table, 1)+div), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadDividends(t *testing.T) {
	// The scale table varies by plan.
	b, err := LoadBasis(writeParBasis(t, dividendsYAML))
	if err != nil {
		t.Fatal(err)
	}
	d := b.Dividends
	if d == nil || !flatIs(d.FirstDividendYear, 2) || !flatIs(d.TerminalFromYear, 1) || d.Scenario != 1 || d.InterestRates != nil ||
		d.PUAScale != nil || len(d.PUACashValueRate.Values()) != 0 || oneRate(d.AccumulationRate).Source.Rate != 0.03 || oneRate(d.AccumulationRate).Source.ReadsScenario() || b.ReadsScenario() {
		t.Fatalf("dividends %+v", d)
	}
	pb, err := b.For(Policy{IssueAge: 35, PlanCode: "P1"})
	if err != nil {
		t.Fatal(err)
	}
	pd := pb.Dividends
	// The defaults: scalar 1, the scale for PUAs, the purchase rates for
	// PUA cash values, no withdrawals or terminal dividends.
	if pd.ScaleScalar != 1 || pd.PUAScale != pd.Scale || pd.PUACashValueRate != pd.PUAPurchaseRate ||
		len(pd.AccumulationWithdrawal) != 0 || len(pd.TerminalDividend) != 0 || pd.TerminalScalar != 1 {
		t.Fatalf("policy dividends %+v", pd)
	}
	// The switches' defaults: the behaviour before each existed.
	if d.CreditOnExit != "refund" || d.ReductionWithoutPremiums != "hold" || d.AnniversaryExits || d.PostMortem != "none" ||
		d.PUAScaleBy != "issue_age_duration" || d.PUAScaleByAge != nil || d.PUAPurchaseAge != "next" || d.TerminalOnMaturity {
		t.Fatalf("switch defaults %+v", d)
	}
	if r, err := pd.Scale.Per1000(36, 3); err != nil || r != 3.1 {
		t.Errorf("scale(36, 3) = %v, %v", r, err)
	}
	if _, err := pd.Scale.Per1000(36, 4); err == nil || !strings.Contains(err.Error(), "no policy year 4") {
		t.Errorf("scale(36, 4): %v", err)
	}
	if _, err := pd.Scale.Per1000(37, 1); err == nil || !strings.Contains(err.Error(), "no issue age 37") {
		t.Errorf("scale(37, 1): %v", err)
	}
	if r, err := pd.PUAPurchaseRate.Rate(37); err != nil || r != 0.27 {
		t.Errorf("purchase(37) = %v, %v", r, err)
	}
	if _, err := pd.PUAPurchaseRate.Rate(38); err == nil || !strings.Contains(err.Error(), "no attained age 38") {
		t.Errorf("purchase(38): %v", err)
	}
	if pb2, _ := b.For(Policy{IssueAge: 35, PlanCode: "P2"}); pb2.Dividends.Scale == pd.Scale {
		t.Error("plan P2 should take scale2.csv")
	}

	// Every optional key.
	b, err = LoadBasis(writeParBasis(t, `dividends:
  method: scale
  scale: {table: scale.csv}
  pua_scale: {table: pua.csv}
  dividend_scale_scalar: [{sex: female, value: 0.8}, {value: 0.9}]
  first_dividend_year: 1
  dividends_on_paid_up: "no"
  pua_purchase_rate: {table: purchase.csv}
  pua_cash_value_rate: {table: cv.csv}
  accumulation_rate: {rate: 0.025}
  accumulation_withdrawal_by_policy_year: [0, 0.05]
  terminal_dividend_per_1000_by_policy_year: [0, 0, 10]
  terminal_dividend_from_year: 3
  terminal_dividend_scalar: [{plan: P2, value: 0.5}, {value: 0.7}]
  terminal_dividend_on_maturity: true
  premium_credit_on_exit: Forfeit
  premium_reduction_without_premiums: cash
  anniversary_exits_get_dividend: "true"
  post_mortem_dividend: pro_rata
  pua_purchase_age: last
`))
	if err != nil {
		t.Fatal(err)
	}
	pb, err = b.For(Policy{Sex: Female, IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	pd = pb.Dividends
	if pd.ScaleScalar != 0.8 || pd.FirstDividendYear != 1 || pd.TerminalFromYear != 3 || pd.PUAScale == pd.Scale ||
		pd.PUACashValueRate == pd.PUAPurchaseRate || pd.AccumulationRate.Rate != 0.025 || len(pd.AccumulationWithdrawal) != 2 || len(pd.TerminalDividend) != 3 ||
		pd.TerminalScalar != 0.7 || !pd.TerminalOnMaturity || pd.CreditOnExit != "forfeit" || pd.ReductionWithoutPremiums != "cash" ||
		!pd.AnniversaryExits || pd.PostMortem != "pro_rata" || pd.PUAPurchaseAge != "last" {
		t.Fatalf("policy dividends %+v", pd)
	}
	// The PUA scale by attained age, and a cash value table by policy with
	// a blank rule taking the purchase table.
	b, err = LoadBasis(writeParBasis(t, dividendsYAML+`  pua_scale_by: attained_age
  pua_scale: {table: byage.csv}
  pua_cash_value_rate:
    table:
      - {plan: P2, value: ""}
      - {value: cv.csv}
`))
	if err != nil {
		t.Fatal(err)
	}
	p1, _ := b.For(Policy{IssueAge: 35, PlanCode: "P1"})
	p2, _ := b.For(Policy{IssueAge: 35, PlanCode: "P2"})
	if r, err := p1.Dividends.PUAScaleByAge.Rate(36); err != nil || r != 4.5 || p1.Dividends.PUAScale != nil {
		t.Errorf("PUA scale by age(36) = %v, %v; by duration %v", r, err, p1.Dividends.PUAScale)
	}
	if p2.Dividends.PUACashValueRate != p2.Dividends.PUAPurchaseRate || p1.Dividends.PUACashValueRate == p1.Dividends.PUAPurchaseRate {
		t.Error("the cash value table by plan: P2 should take the purchase table, P1 cv.csv")
	}
	// Blank optional tables, as the GUI writes them, take the defaults.
	b, err = LoadBasis(writeParBasis(t, dividendsYAML[:len(dividendsYAML)-1]+"\n  pua_scale: {table: \"\"}\n  pua_cash_value_rate: {table: \"\"}\n  interest_scenarios: \"\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err = b.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	if b.Dividends.PUAScale != nil || pb.Dividends.PUACashValueRate != pb.Dividends.PUAPurchaseRate || b.Dividends.InterestRates != nil {
		t.Errorf("blank tables: %+v", b.Dividends)
	}
}

func TestLoadDividendsRejectsBadBlocks(t *testing.T) {
	cases := map[string]struct{ body, wantErr string }{
		"contribution":       {dividendsYAML + "  method: contribution\n", "contribution (three-factor) dividend method is not yet supported"},
		"unknown method":     {dividendsYAML + "  method: formula\n", `method "formula" must be scale`},
		"zero purchase rate": {strings.Replace(dividendsYAML, "purchase.csv", "zero.csv", 1), "line 3: rate 0 is outside the table's bounds (above 0, from 0 to 1)"},
		"per 1,000 purchase": {strings.Replace(dividendsYAML, "purchase.csv", "per1000.csv", 1), "rate 250 is outside the table's bounds"},
		"negative scalar":    {dividendsYAML + "  dividend_scale_scalar: -1\n", "dividend_scale_scalar = -1 must not be negative"},
		"first year 0":       {dividendsYAML + "  first_dividend_year: 0\n", "first_dividend_year = 0 must be at least 1"},
		"withdrawal above 1": {dividendsYAML + "  accumulation_withdrawal_by_policy_year: [1.5]\n", "outside [0, 1]"},
		"tenor, no file":     {strings.Replace(dividendsYAML, "accumulation_rate: 0.03", "accumulation_rate: {tenor: 5y}", 1), "the deprecated dividends.interest_scenarios"},
		"rate typo":          {strings.Replace(dividendsYAML, "accumulation_rate: 0.03", "accumulation_rate: {rte: 0.03}", 1), "rte"},
		"paid-up not a bool": {dividendsYAML + "  dividends_on_paid_up: maybe\n", "must be true or false"},
		"typo key":           {dividendsYAML + "  first_dividend_yr: 2\n", "first_dividend_yr"},
		"rate at -1":         {strings.Replace(dividendsYAML, "accumulation_rate: 0.03", "accumulation_rate: -1", 1), "greater than -1"},
		"credit on exit":     {dividendsYAML + "  premium_credit_on_exit: keep\n", `premium_credit_on_exit "keep" must be refund, next_anniversary or forfeit`},
		"no premiums":        {dividendsYAML + "  premium_reduction_without_premiums: accumulate\n", "must be hold, cash or pua"},
		"post mortem":        {dividendsYAML + "  post_mortem_dividend: half\n", "must be none, full or pro_rata"},
		"pua scale by":       {dividendsYAML + "  pua_scale_by: duration\n", "must be issue_age_duration or attained_age"},
		"by age, no table":   {dividendsYAML + "  pua_scale_by: attained_age\n", "pua_scale_by attained_age needs dividends.pua_scale.table"},
		"purchase age":       {dividendsYAML + "  pua_purchase_age: now\n", "must be next or last"},
		"exits not a bool":   {dividendsYAML + "  anniversary_exits_get_dividend: sometimes\n", "must be true or false"},
		"maturity not bool":  {dividendsYAML + "  terminal_dividend_on_maturity: 2\n", "must be true or false"},
		"terminal scalar":    {dividendsYAML + "  terminal_dividend_scalar: -0.5\n", "terminal_dividend_scalar = -0.5 must not be negative"},
		"option":             {dividendsYAML + "  option: bonus\n", `option "bonus" must be inforce, pua, cash, accumulate or premium_reduction`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadBasis(writeParBasis(t, c.body))
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Errorf("error %v, want %q", err, c.wantErr)
			}
		})
	}
}

// A dividend accumulation rate on a scenario tenor makes the line read the
// interest rate scenarios, like a crediting rate.
func TestDividendsAccumulationOnAScenario(t *testing.T) {
	scen, err := filepath.Abs("../testdata/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(writeParBasis(t, strings.Replace(dividendsYAML, "accumulation_rate: 0.03",
		"accumulation_rate: {tenor: 5y, scalar: 0.9, spread: -0.005}\n  interest_scenarios: "+scen+"\n  scenario: 2", 1)))
	if err != nil {
		t.Fatal(err)
	}
	rates, n := b.InterestScenarios()
	if rates == nil || n != 2 || !b.ReadsScenario() || oneRate(b.Dividends.AccumulationRate).Source.Tenor != "5y" || oneRate(b.Dividends.AccumulationRate).Source.Scalar != 0.9 {
		t.Fatalf("scenarios %v %d, rate %+v", rates, n, b.Dividends.AccumulationRate)
	}
}

// option is every policy's dividend option, or inforce (the default): each
// record's. Under reversionary bonuses it is a scale key, refused.
func TestLoadDividendsOption(t *testing.T) {
	for body, want := range map[string]string{dividendsYAML: DividendOptionInforce, dividendsYAML + "  option: inforce\n": DividendOptionInforce,
		dividendsYAML + "  option: cash\n": "cash", dividendsYAML + "  option: Premium_Reduction\n": "premium_reduction"} {
		b, err := LoadBasis(writeParBasis(t, body))
		if err != nil {
			t.Fatal(err)
		}
		if b.Dividends.Option != want {
			t.Errorf("%q: option %q, want %q", body, b.Dividends.Option, want)
		}
	}
	bonus := "dividends:\n  method: reversionary_bonus\n  option: cash\n  bonus: {kind: simple, rate_by_policy_year: [0.02], cash_value_rate: {table: purchase.csv}}\n"
	if _, err := LoadBasis(writeParBasis(t, bonus)); err == nil || !strings.Contains(err.Error(), "dividends.option applies to method: scale only") {
		t.Errorf("option under reversionary_bonus: error %v, want it refused", err)
	}
}
