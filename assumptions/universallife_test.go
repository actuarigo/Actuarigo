package assumptions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const universalLifeYAML = `universal_life:
  crediting:
    guarantee_months: 12
    stub: {rate: 0.04}
    issue: {rate: 0.045}
    renewal: {rate: 0.035}
    floor: 0.02
  coi:
    table: coi.csv
    scalar:
      - {sex: female, value: 0.9}
      - {value: 1.0}
  nar_on: start_of_month
  nar_discount_rate: 0.03
  charges:
    premium_load_by_policy_year: [0.06, 0.04]
    policy_fee_monthly: 10
    per_1000_face_monthly_by_policy_year: [0.08, 0.08, 0]
    pct_of_av_annual: 0.0025
  surrender_charge_per_1000:
    table: sc.csv
  partial_withdrawal_by_policy_year: []
  premium_persistency_by_policy_year: [1, 0.9]
  premium_stop_age: 100
  corridor: gpt
`

// ulCommissionItems are the commission items on premium split at the
// target premium that writeULBasis adds to validYAML's list.
const ulCommissionItems = `    - {name: Commission up to target, charged_on: premium_up_to_target, rate_by_policy_year: [0.9, 0.05]}
    - {name: Commission in excess of target, charged_on: premium_excess_of_target, rate_by_policy_year: [0.03]}
`

// writeULBasis writes validYAML plus a universal_life block, with its COI,
// surrender charge and corridor tables beside it (the block names them
// relative to the YAML file), and the commission items split at target.
func writeULBasis(t *testing.T, ul string) string {
	t.Helper()
	return writeULBasisWith(t, ulCommissionItems, ul)
}

// writeULBasisWith is writeULBasis with the given commission items added.
func writeULBasisWith(t *testing.T, items, ul string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		// Select period 2; ultimate rates for attained ages 37 to 39. COI
		// rates are per 1,000, so above 1.
		"coi.csv":      "# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n35,1,1.5\n35,2,2.0\n35,3,3.0\n36,1,1.6\n36,2,2.1\n36,3,4.0\n37,1,1.7\n37,2,2.2\n37,3,12.5\n",
		"sc.csv":       "issue_age,policy_year,rate\n35,1,30\n35,2,20\n35,3,10\n36,1,31\n36,2,21\n36,3,11\n",
		"corridor.csv": "attained_age,rate\n40,2.5\n41,2.4\n",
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
	if err := os.WriteFile(p, []byte(strings.Replace(strings.Replace(validYAML, "TABLE", table, 1), "      from_policy_year: 2\n", "      from_policy_year: 2\n"+items, 1)+ul), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadUniversalLife(t *testing.T) {
	b, err := LoadBasis(writeULBasis(t, universalLifeYAML))
	if err != nil {
		t.Fatal(err)
	}
	u := b.UniversalLife
	if u == nil || b.AccountValue != nil || u.Scenario != 1 || u.InterestRates != nil || valueOf(u.NARDiscountRate) != 0.03 ||
		valueOf(u.PremiumStopAge) != 100 || valueOf(u.MaturityAge) != 0 || u.Corridor.Kind != CorridorGPT || b.ReadsScenario() {
		t.Fatalf("universal life %+v", u)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 36})
	if err != nil {
		t.Fatal(err)
	}
	p := pb.UniversalLife
	if p == nil || p.Crediting.Issue.Rate != 0.045 || p.Crediting.Floor != 0.02 || p.COIScalar != 0.9 || p.PolicyFeeMonthly != 10 || p.PctOfAVAnnual != 0.0025 ||
		!slices.Equal(p.PremiumLoad, []float64{0.06, 0.04}) || !slices.Equal(p.Per1000FaceMonthly, []float64{0.08, 0.08, 0}) ||
		len(p.PartialWithdrawal) != 0 || !slices.Equal(p.PremiumPersistency, []float64{1, 0.9}) ||
		!slices.Equal(pb.CommissionItems[2].ByYear, RepeatingVector{0.9, 0.05}) || !slices.Equal(pb.CommissionItems[3].ByYear, RepeatingVector{0.03}) {
		t.Fatalf("policy universal life %+v", p)
	}
	if pb, _ := b.For(Policy{Sex: Male, IssueAge: 36}); pb.UniversalLife.COIScalar != 1 {
		t.Fatalf("male COI scalar %v, want 1", pb.UniversalLife.COIScalar)
	}

	// COI rates: select by issue age and policy year, then ultimate by
	// attained age (the ultimate column of issue age x is for age x + 2);
	// per 1,000, so above 1.
	coi := p.COITable
	for _, c := range []struct {
		age, year int
		want      float64
	}{{36, 1, 1.6}, {36, 2, 2.1}, {36, 3, 4.0}, {35, 3, 3.0}, {35, 4, 4.0}, {35, 5, 12.5}, {35, 20, 12.5}} {
		if got := coi.Qx(c.age, c.year); got != c.want {
			t.Errorf("COI(%d, year %d) = %v, want %v", c.age, c.year, got, c.want)
		}
	}
	// Maturity: the age after the COI table's last (39), unless set.
	if coi.LastAge() != 39 || p.MaturityAge() != 40 {
		t.Fatalf("COI table last age %d, maturity %d; want 39 and 40", coi.LastAge(), p.MaturityAge())
	}
	b, err = LoadBasis(writeULBasis(t, strings.Replace(universalLifeYAML, "  corridor: gpt\n", "  corridor: corridor.csv\n  maturity_age: 121\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if pb, _ := b.For(Policy{IssueAge: 35}); pb.UniversalLife.MaturityAge() != 121 {
		t.Fatalf("maturity %d, want 121", pb.UniversalLife.MaturityAge())
	}
	if c := b.UniversalLife.Corridor; c.Kind != CorridorTable || c.StartAge != 40 || !slices.Equal(c.Factors, []float64{2.5, 2.4}) {
		t.Fatalf("corridor %+v", c)
	}
	b, err = LoadBasis(writeULBasis(t, strings.Replace(universalLifeYAML, "corridor: gpt", "corridor: None", 1)))
	if err != nil || b.UniversalLife.Corridor.Kind != CorridorNone {
		t.Fatalf("corridor none: %v", err)
	}
}

// The surrender charge per 1,000 is by issue age and policy year, 0 after
// the last year; an issue age outside the table is reported.
func TestSurrenderChargeTable(t *testing.T) {
	b, err := LoadBasis(writeULBasis(t, universalLifeYAML))
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := b.For(Policy{IssueAge: 36})
	sc := pb.UniversalLife.SurrenderCharge
	for _, c := range []struct {
		age, year int
		want      float64
		ok        bool
	}{{35, 1, 30, true}, {36, 3, 11, true}, {36, 4, 0, true}, {35, 0, 0, true}, {34, 1, 0, false}, {37, 1, 0, false}} {
		if got, ok := sc.Per1000(c.age, c.year); got != c.want || ok != c.ok {
			t.Errorf("Per1000(%d, year %d) = %v, %v; want %v, %v", c.age, c.year, got, ok, c.want, c.ok)
		}
	}
	if sc.MaxIssueAge() != 36 {
		t.Fatalf("max issue age %d, want 36", sc.MaxIssueAge())
	}
}

// Withdrawals and the share of the planned premium paid left out load as
// their blank meaning (SPEC_E1b, PP_1): no withdrawals ([]), every planned
// premium paid ([1]).
func TestUniversalLifeExperienceLeftOutIsNone(t *testing.T) {
	for _, c := range []struct {
		key, line string
		got       func(*PolicyUniversalLife) []float64
		want      []float64
	}{
		{"partial_withdrawal_by_policy_year", "  partial_withdrawal_by_policy_year: []\n", func(p *PolicyUniversalLife) []float64 { return p.PartialWithdrawal }, []float64{}},
		{"premium_persistency_by_policy_year", "  premium_persistency_by_policy_year: [1, 0.9]\n", func(p *PolicyUniversalLife) []float64 { return p.PremiumPersistency }, []float64{1}},
	} {
		body := strings.Replace(universalLifeYAML, c.line, "", 1)
		if body == universalLifeYAML {
			t.Fatalf("%s: line not removed", c.key)
		}
		b, err := LoadBasis(writeULBasis(t, body))
		if err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
		pb, err := b.For(Policy{Sex: Female, IssueAge: 36})
		if err != nil {
			t.Fatal(err)
		}
		if got := c.got(pb.UniversalLife); got == nil || !slices.Equal(got, c.want) {
			t.Errorf("%s left out: %v, want %v", c.key, got, c.want)
		}
	}
}

// The share of the planned premium paid (PP_1): left out, empty for every
// policy, or empty in one rule, every premium is paid (1 in every policy
// year; an empty share is every premium paid, as projection's premiumShare
// reads it); an explicit [0] is none paid.
func TestPremiumPersistencyBlankIsEveryPremiumPaid(t *testing.T) {
	const line = "  premium_persistency_by_policy_year: [1, 0.9]\n"
	if !strings.Contains(universalLifeYAML, line) {
		t.Fatal("the fixture's persistency line is not there")
	}
	paid := func(xs []float64, year int) float64 { return RepeatingVector(xs).AtOr(year, 1) }
	for _, c := range []struct {
		name, line string
		sex        Sex
		want       float64
	}{
		{"left out", "", Female, 1},
		{"empty", "  premium_persistency_by_policy_year: []\n", Female, 1},
		{"zero", "  premium_persistency_by_policy_year: [0]\n", Female, 0},
		{"one", "  premium_persistency_by_policy_year: [1]\n", Female, 1},
		{"empty rule", "  premium_persistency_by_policy_year:\n    - {sex: female, value: []}\n    - {value: [0.5]}\n", Female, 1},
		{"other rule", "  premium_persistency_by_policy_year:\n    - {sex: female, value: []}\n    - {value: [0.5]}\n", Male, 0.5},
	} {
		b, err := LoadBasis(writeULBasis(t, strings.Replace(universalLifeYAML, line, c.line, 1)))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		pb, err := b.For(Policy{Sex: c.sex, IssueAge: 36})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for _, y := range []int{1, 2, 10, 80} {
			if got := paid(pb.UniversalLife.PremiumPersistency, y); got != c.want {
				t.Errorf("%s: policy year %d pays %v, want %v", c.name, y, got, c.want)
			}
		}
	}
	// The GUI's read through the loader: the same blank meaning.
	for raw, want := range map[string][]float64{"": {1}, "premium_persistency_by_policy_year: []\n": {1}, "premium_persistency_by_policy_year: [0]\n": {0}} {
		v, err := ReadPremiumPersistency([]byte(raw))
		if err != nil || !slices.Equal(v.Values()[0], want) || paid(v.Values()[0], 1) != paid(want, 1) {
			t.Errorf("ReadPremiumPersistency(%q): %v %v, want %v", raw, v.Values(), err, want)
		}
	}
}

func TestLoadUniversalLifeRejectsBadBlocks(t *testing.T) {
	ul := universalLifeYAML
	for name, c := range map[string]struct{ body, want string }{
		"no crediting":  {strings.Replace(ul, "  crediting:\n", "  x_crediting:\n", 1), "x_crediting"},
		"persistency":   {strings.Replace(ul, "[1, 0.9]", "[1.1]", 1), "premium_persistency_by_policy_year[0] = 1.1 is outside [0, 1]"},
		"load":          {strings.Replace(ul, "[0.06, 0.04]", "[-0.06]", 1), "charges.premium_load_by_policy_year[0] = -0.06"},
		"fee":           {strings.Replace(ul, "policy_fee_monthly: 10", "policy_fee_monthly: -1", 1), "charges.policy_fee_monthly = -1 must not be negative"},
		"m&e":           {strings.Replace(ul, "pct_of_av_annual: 0.0025", "pct_of_av_annual: 1.5", 1), "charges.pct_of_av_annual = 1.5 is outside [0, 1]"},
		"nar rate":      {strings.Replace(ul, "nar_discount_rate: 0.03", "nar_discount_rate: -1", 1), "nar_discount_rate = -1 must be greater than -1"},
		"bonus":         {strings.Replace(ul, "  partial_withdrawal_by_policy_year: []\n", "  partial_withdrawal_by_policy_year: []\n  account_value_bonus_pct_by_policy_year: [0, -0.01]\n", 1), "account_value_bonus_pct_by_policy_year[1] = -0.01 is outside [0, 1]"},
		"stop age":      {strings.Replace(ul, "premium_stop_age: 100", "premium_stop_age: -1", 1), "premium_stop_age = -1"},
		"crediting key": {strings.Replace(ul, "guarantee_months: 12", "guarantee_months: 0", 1), "universal_life.crediting.guarantee_months = 0"},
		"no scenarios":  {strings.Replace(ul, "{rate: 0.035}", "{tenor: 5y}", 1), "universal_life.crediting.renewal reads a tenor, so give projection.scenarios.interest"},
		"unknown tenor": {strings.Replace(ul, "{rate: 0.035}", "{tenor: 7y}", 1), "universal_life.crediting.renewal: tenor 7y is not in"},
		"coi file":      {strings.Replace(ul, "table: coi.csv", "table: nope.csv", 1), "nope.csv cannot be found"},
		"sc file":       {strings.Replace(ul, "table: sc.csv", "table: nope.csv", 1), "nope.csv cannot be found"},
		"corridor file": {strings.Replace(ul, "corridor: gpt", "corridor: invalid_corridor.csv", 1), "corridor table"},
		"commission":    {ul, "commissions.items[2].rate_by_policy_year[0] = 90 is outside [0, 2]"},
	} {
		basis := writeULBasis(t, c.body)
		if name == "commission" {
			basis = writeULBasisWith(t, strings.Replace(ulCommissionItems, "[0.9, 0.05]", "[90]", 1), c.body)
		}
		if name == "corridor file" {
			invalid := filepath.Join(filepath.Dir(basis), "invalid_corridor.csv")
			if err := os.WriteFile(invalid, []byte("attained_age,rate\n40,0.5\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var opts LoadOptions
		if name == "unknown tenor" { // the projection's file
			opts = scenarioOptions(t, "interest_scenarios.yaml", "")
		}
		if _, err := LoadBasisWith(basis, opts); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// A COI table takes rates per 1,000 (to 1,000) and says it is a COI table
// when a rate is bad; a mortality table still takes q from 0 to 1.
func TestCOITableRates(t *testing.T) {
	if _, err := ReadCOITableCSV("c.csv", strings.NewReader("attained_age,rate\n30,999\n31,1000\n")); err != nil {
		t.Fatal(err)
	}
	_, err := ReadCOITableCSV("c.csv", strings.NewReader("attained_age,rate\n30,1000.5\n"))
	if err == nil || !strings.Contains(err.Error(), "COI rate table c.csv line 2 col 2: bad rate") {
		t.Fatalf("err %v, want a COI rate table error", err)
	}
	_, err = ReadSelectUltimateCSV("m.csv", strings.NewReader("attained_age,rate\n30,1.5\n"))
	if err == nil || err.Error() != `m.csv line 2 col 2: bad rate "1.5"` {
		t.Fatalf("mortality err %v", err)
	}
}

// A universal life basis is an account value contract for the premium
// block (a % of account value premium), but takes its premium load from
// universal_life, not a front-end load; dynamic lapse reads its scenario
// file.
func TestUniversalLifePremiumAndDynamicLapse(t *testing.T) {
	if _, err := loadFixture(t, writeULBasis(t, universalLifeYAML+"premium: {type: fixed_pct, pct_of: account_value, pct_by_policy_year: [0.01], bonus_by_policy_year: [0.01]}\n")); err != nil {
		t.Fatal(err)
	}
	_, err := loadFixture(t, writeULBasis(t, universalLifeYAML+"premium: {front_end_load_by_policy_year: [0.05]}\n"))
	if err == nil || !strings.Contains(err.Error(), "universal_life.charges.premium_load_by_policy_year") {
		t.Fatalf("err %v, want the front-end load rejected", err)
	}
	dyn := "dynamic_lapse: {market_rate: {tenor: 5y}, sensitivity: 1, floor: 0.5, cap: 2}\n"
	_, err = loadFixture(t, writeULBasis(t, universalLifeYAML+dyn))
	if err == nil || !strings.Contains(err.Error(), "lapse.dynamic.market_rate reads a tenor, so give projection.scenarios.interest") {
		t.Fatalf("err %v, want projection.scenarios.interest asked for", err)
	}
	b, err := LoadBasisWith(writeULBasis(t, universalLifeYAML+dyn), scenarioOptions(t, "interest_scenarios.yaml", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !b.ReadsScenario() {
		t.Fatal("a dynamic lapse market rate with a tenor reads the scenario")
	}
}

// Surrender charge and corridor tables (standard tables, TB5): rows in
// range, each index value once, the old layouts refused.
func TestAgeRowTables(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "s.csv")
	for _, c := range []struct{ body, want string }{
		{"issue_age,policy_year,rate\n35,1,10\n35,1,10\n", "issue_age 35, policy_year 1 is given twice (lines 2 and 3)"},
		{"issue_age,policy_year,rate\n35,1,1001\n", "line 2: rate 1001 is outside the table's bounds (from 0 to 1000)"},
		{"issue_age,policy_year,rate\n35,1,x\n", `rate "x" is not a number`},
		{"issue_age,policy_year,rate\n", "need a header and at least one row"},
		{"issue_age,1,2\n35,10,5\n", "uses the old layout: give its rows as issue_age, policy_year and rate columns"},
	} {
		os.WriteFile(p, []byte(c.body), 0o644)
		if _, err := LoadSurrenderChargeCSV(p); err == nil ||
			!strings.Contains(err.Error(), "surrender charge per 1,000 table "+p) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: error %v, want %q", c.body, err, c.want)
		}
	}
	os.WriteFile(p, []byte("attained_age,rate\n40,0.9\n"), 0o644)
	if _, err := LoadCorridorCSV(p); err == nil || !strings.Contains(err.Error(), "(at least 1)") {
		t.Errorf("corridor factor below 1: %v", err)
	}
	os.WriteFile(p, []byte("age,factor\n40,2\n"), 0o644)
	if _, err := LoadCorridorCSV(p); err == nil || !strings.Contains(err.Error(), "uses the old layout: give its rows as attained_age and rate columns") {
		t.Errorf("corridor in the old layout: %v", err)
	}
}

// Hooks: the keys of features not yet exposed are errors that say so.
func TestUniversalLifeHookKeys(t *testing.T) {
	for key, want := range map[string]string{
		"policy_loans": "universal_life.policy_loans: policy loans are the policy_loans block at the top level of the file",
	} {
		body := strings.Replace(universalLifeYAML, "universal_life:\n", "universal_life:\n  "+key+": {}\n", 1)
		if _, err := LoadBasis(writeULBasis(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", key, err, want)
		}
	}
	b, err := LoadBasis(writeULBasis(t, universalLifeYAML))
	if err != nil || len(b.UniversalLife.SecondaryGuarantees) != 0 {
		t.Fatalf("a loaded basis has no secondary guarantee: %v", err)
	}
}

const sgYAML = `  secondary_guarantees:
    - name: sg_shadow
      kind: shadow_account
      to_age: 121
      credited_rate_by_policy_year: [0.055]
      interest_bonus_from_year: 11
      interest_bonus: 0.005
      premium_load_by_policy_year: [0.10, 0.05]
      per_1000_face_monthly_by_policy_year: [0.05]
      policy_fee_monthly: 7.50
      coi: {table: coi.csv, scalar: 1.1}
      catch_up: allowed
    - name: sg_min
      kind: cumulative_premium
      to_policy_year: 20
      minimum_premium_annual: {table: minprem.csv}
      accrual: annual
      interest_rate: 0.02
      withdrawals_reduce_premiums_paid: false
      catch_up: not_allowed
    - name: sg_spec
      kind: specified_premium
      lifetime: true
      specified_premium_annual:
        - {sex: female, value: 3000}
        - {value: 4200}
    - name: sg_age
      kind: shadow_account
      to_policy_year: 5
      credited_rate_by_policy_year: {rate: 0.04}
      coi_by_attained_age: {start_age: 30, rates: [1, 2, 3]}
  test_frequency: annual
  lapse_when_guaranteed_zero_av_by_policy_year: [0.01, 0.005]
  lapse_scalar_while_guaranteed: 0.5
`

func writeSGBasis(t *testing.T, sg string) string {
	t.Helper()
	p := writeULBasis(t, universalLifeYAML+sg)
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "minprem.csv"), []byte("issue_age,policy_year,rate\n35,1,10\n35,2,12\n36,1,11\n36,2,13\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadSecondaryGuarantees(t *testing.T) {
	b, err := LoadBasis(writeSGBasis(t, sgYAML))
	if err != nil {
		t.Fatal(err)
	}
	u := b.UniversalLife
	if len(u.SecondaryGuarantees) != 4 || u.SGTestFrequency != SGTestAnnual || !u.HasZeroAVLapse {
		t.Fatalf("universal life %+v", u)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 36})
	if err != nil {
		t.Fatal(err)
	}
	ul := pb.UniversalLife
	sh, mn, sp, ag := ul.SecondaryGuarantees[0], ul.SecondaryGuarantees[1], ul.SecondaryGuarantees[2], ul.SecondaryGuarantees[3]
	if sh.Kind != SGShadowAccount || sh.ToAge != 121 || !sh.CatchUp || sh.InterestBonusFromYear != 11 || sh.InterestBonus != 0.005 ||
		!slices.Equal(sh.CreditedRate.ByPolicyYear, []float64{0.055}) || sh.CreditedRate.Source != nil || !slices.Equal(sh.PremiumLoad, []float64{0.10, 0.05}) ||
		sh.PolicyFeeMonthly != 7.5 || sh.PctOfAVAnnual != 0 || !sh.HasCOITable || sh.COITable == nil || sh.COIScalar != 1.1 {
		t.Fatalf("shadow %+v", sh)
	}
	if mn.Kind != SGCumulativePremium || mn.ToPolicyYear != 20 || mn.CatchUp || mn.Accrual != SGAccrueAnnual || mn.InterestRate != 0.02 || mn.WithdrawalsReducePremiumsPaid {
		t.Fatalf("cumulative %+v", mn)
	}
	if p, err := mn.MinimumPremium.For(36, 5, 100000); err != nil || p != 1300 {
		t.Fatalf("minimum premium %v, %v", p, err)
	}
	if !sp.Lifetime || !sp.HasSpecifiedPremium || sp.SpecifiedPremium != 3000 || !sp.WithdrawalsReducePremiumsPaid {
		t.Fatalf("specified %+v", sp)
	}
	if ag.CreditedRate.Source == nil || ag.CreditedRate.Source.Rate != 0.04 || ag.HasCOITable || ag.COIByAge.StartAge != 30 || len(ag.COIByAge.Rates) != 3 {
		t.Fatalf("by age %+v", ag)
	}
	if !slices.Equal(ul.LapseWhenGuaranteedZeroAV, []float64{0.01, 0.005}) || ul.LapseScalarWhileGuaranteed != 0.5 {
		t.Fatalf("lapse inputs %v %v", ul.LapseWhenGuaranteedZeroAV, ul.LapseScalarWhileGuaranteed)
	}

	// No guarantees: scalar 1, no override.
	b, _ = LoadBasis(writeULBasis(t, universalLifeYAML))
	pb, _ = b.For(Policy{Sex: Male, IssueAge: 35})
	if pb.UniversalLife.LapseScalarWhileGuaranteed != 1 || pb.UniversalLife.LapseWhenGuaranteedZeroAV != nil {
		t.Fatalf("no guarantees: %+v", pb.UniversalLife)
	}
}

func TestSecondaryGuaranteeErrors(t *testing.T) {
	g := func(body string) string { return "  secondary_guarantees:\n" + body }
	for name, c := range map[string]struct{ body, want string }{
		"bad kind":      {g("    - {name: a, kind: rider, lifetime: true}\n"), "kind \"rider\" must be"},
		"two durations": {g("    - {name: a, kind: specified_premium, lifetime: true, to_age: 90}\n"), "exactly one of"},
		"name with a hyphen": {g("    - {name: a-b, kind: specified_premium, lifetime: true}\n"),
			`universal_life.secondary_guarantees[0]: name "a-b" must be letters, digits and _ only (it names output columns)`},
		"duplicate":      {g("    - {name: a, kind: specified_premium, lifetime: true}\n    - {name: a, kind: specified_premium, lifetime: true}\n"), "universal_life.secondary_guarantees[1]: name a is used twice"},
		"wrong kind key": {g("    - {name: a, kind: specified_premium, lifetime: true, accrual: annual}\n"), "(a).accrual applies to kind: cumulative_premium only; this one is kind: specified_premium"},
		"two cois":       {g("    - {name: a, kind: shadow_account, lifetime: true, credited_rate_by_policy_year: [0.04], coi_by_attained_age: {start_age: 0, rates: [1]}, coi: {table: coi.csv, scalar: 1}}\n"), "exactly one of coi"},
		"bad catch up":   {g("    - {name: a, kind: specified_premium, lifetime: true, catch_up: window}\n"), "allowed or not_allowed"},
		"tenor no file":  {g("    - {name: a, kind: shadow_account, lifetime: true, credited_rate_by_policy_year: {tenor: 10y}, coi_by_attained_age: {start_age: 0, rates: [1]}}\n"), "so give projection.scenarios.interest"},
		"unknown key":    {g("    - {name: a, kind: specified_premium, lifetime: true, window: 2}\n"), "window"},
		"bonus alone":    {g("    - {name: a, kind: shadow_account, lifetime: true, credited_rate_by_policy_year: [0.04], coi_by_attained_age: {start_age: 0, rates: [1]}, interest_bonus: 0.01}\n"), "needs interest_bonus_from_year"},
		"lapse no sg":    {"  lapse_scalar_while_guaranteed: 0.5\n", "the block has none"},
		"bad frequency":  {g("    - {name: a, kind: specified_premium, lifetime: true}\n") + "  test_frequency: weekly\n", "monthly or annual"},
	} {
		if _, err := loadFixture(t, writeSGBasis(t, c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// The keys of the review fixes: loans on each guarantee with a policy_loans
// block, zero_av_charges and deficit_interest_rate, and the shadow account
// conventions (the load split at target, negative_balance_rate, coi_on).
func TestSecondaryGuaranteeConventionKeys(t *testing.T) {
	const loans = "policy_loans:\n  charged_rate: 0.06\n  credited_rate_on_collateral: 0.04\n"
	shadow := `  secondary_guarantees:
    - name: sh
      kind: shadow_account
      lifetime: true
      credited_rate_by_policy_year: [0.04]
      premium_load_up_to_target_by_policy_year: [0.3, 0.1]
      premium_load_excess_by_policy_year: [0.05]
      negative_balance_rate: 0.08
      coi_on: Shadow_Value_Floored
      coi_by_attained_age: {start_age: 0, rates: [1]}
      loans: subtract
    - {name: min, kind: specified_premium, lifetime: true, loans: void}
    - {name: ign, kind: specified_premium, lifetime: true, loans: ignore}
  zero_av_charges: deficit
  deficit_interest_rate: 0.03
`
	b, err := LoadBasis(writeSGBasis(t, shadow+loans))
	if err != nil {
		t.Fatal(err)
	}
	u := b.UniversalLife
	sh := u.SecondaryGuarantees[0]
	if sh.Loans != SGLoansSubtract || u.SecondaryGuarantees[1].Loans != SGLoansVoid || u.SecondaryGuarantees[2].Loans != SGLoansIgnore ||
		!sh.HasLoadSplit || !sh.HasNegativeBalanceRate || sh.NegativeBalanceRate != 0.08 || sh.COIOn != SGCOIOnShadowFloored ||
		u.ZeroAVCharges != SGDeficit || valueOf(u.DeficitInterestRate) != 0.03 {
		t.Fatalf("keys %+v; %v %v", sh, u.ZeroAVCharges, valueOf(u.DeficitInterestRate))
	}
	pb, err := b.For(Policy{Sex: Male, IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	if g := pb.UniversalLife.SecondaryGuarantees[0]; !slices.Equal(g.PremiumLoadUpToTarget, []float64{0.3, 0.1}) || !slices.Equal(g.PremiumLoadExcess, []float64{0.05}) {
		t.Fatalf("load split %v %v", g.PremiumLoadUpToTarget, g.PremiumLoadExcess)
	}
	// premium_load_by_policy_year: [] beside the split is none, as the key
	// left out.
	b, err = LoadBasis(writeSGBasis(t, strings.Replace(shadow, "      premium_load_excess_by_policy_year: [0.05]\n",
		"      premium_load_excess_by_policy_year: [0.05]\n      premium_load_by_policy_year: []\n", 1)+loans))
	if err != nil || !b.UniversalLife.SecondaryGuarantees[0].HasLoadSplit {
		t.Fatalf("split beside []: %v", err)
	}
	// Defaults: today's behavior.
	b, err = LoadBasis(writeSGBasis(t, sgYAML))
	if err != nil {
		t.Fatal(err)
	}
	if u := b.UniversalLife; u.ZeroAVCharges != SGWaive || u.SecondaryGuarantees[0].COIOn != SGCOIOnShadow || u.SecondaryGuarantees[0].HasLoadSplit ||
		u.SecondaryGuarantees[0].HasNegativeBalanceRate || u.SecondaryGuarantees[0].Loans != "" {
		t.Fatalf("defaults %+v", u)
	}

	g := func(body string) string { return "  secondary_guarantees:\n" + body }
	spec := "    - {name: a, kind: specified_premium, lifetime: true}\n"
	sha := "    - {name: a, kind: shadow_account, lifetime: true, credited_rate_by_policy_year: [0.04], coi_by_attained_age: {start_age: 0, rates: [1]}, "
	for name, c := range map[string]struct{ body, want string }{
		"loans no block":  {g("    - {name: a, kind: specified_premium, lifetime: true, loans: void}\n"), "universal_life.secondary_guarantees[0] (a).loans applies with a policy_loans block; the basis has none"},
		"loans bad":       {g("    - {name: a, kind: specified_premium, lifetime: true, loans: net}\n") + loans, `loans "net" must be subtract, void or ignore`},
		"charges bad":     {g(spec) + "  zero_av_charges: forgive\n", `zero_av_charges "forgive" must be waive or deficit`},
		"rate no deficit": {g(spec) + "  deficit_interest_rate: 0.02\n", "universal_life.deficit_interest_rate applies with universal_life.zero_av_charges: deficit"},
		"rate waive":      {g(spec) + "  zero_av_charges: waive\n  deficit_interest_rate: 0.02\n", "applies with universal_life.zero_av_charges: deficit"},
		"charges no sg":   {"  zero_av_charges: deficit\n", "zero_av_charges applies to secondary guarantees; the block has none"},
		"split one":       {g(sha + "premium_load_up_to_target_by_policy_year: [0.3]}\n"), "give both or neither"},
		"split and load": {g(sha + "premium_load_up_to_target_by_policy_year: [0.3], premium_load_excess_by_policy_year: [0], premium_load_by_policy_year: [0.1]}\n"),
			"universal_life.secondary_guarantees[0] (a): give premium_load_by_policy_year or the load split at target (premium_load_up_to_target_by_policy_year and premium_load_excess_by_policy_year), not both"},
		"split wrong kind": {g("    - {name: a, kind: specified_premium, lifetime: true, premium_load_excess_by_policy_year: [0]}\n"), "(a).premium_load_excess_by_policy_year applies to kind: shadow_account only; this one is kind: specified_premium"},
		"coi_on bad":       {g(sha + "coi_on: face}\n"), `coi_on "face" must be shadow_value or shadow_value_floored`},
		"negative rate":    {g(sha + "negative_balance_rate: -1}\n"), "negative_balance_rate = -1 must be greater than -1"},
	} {
		if _, err := LoadBasis(writeSGBasis(t, c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// The account value bonus by policy year: none when left out or [], else
// the rates resolved per policy.
func TestUniversalLifeAVBonus(t *testing.T) {
	for body, want := range map[string][]float64{
		universalLifeYAML: nil,
		strings.Replace(universalLifeYAML, "  partial_withdrawal_by_policy_year: []\n", "  partial_withdrawal_by_policy_year: []\n  account_value_bonus_pct_by_policy_year: []\n", 1):             nil,
		strings.Replace(universalLifeYAML, "  partial_withdrawal_by_policy_year: []\n", "  partial_withdrawal_by_policy_year: []\n  account_value_bonus_pct_by_policy_year: [0, 0, 0.0025]\n", 1): {0, 0, 0.0025},
	} {
		b, err := LoadBasis(writeULBasis(t, body))
		if err != nil {
			t.Fatal(err)
		}
		pb, err := b.For(Policy{Sex: Female, IssueAge: 36})
		if err != nil {
			t.Fatal(err)
		}
		if got := pb.UniversalLife.AVBonus; len(got) != len(want) || (want != nil && got[2] != want[2]) {
			t.Errorf("bonus %v, want %v", got, want)
		}
	}
}

// A shadow account's coi.rate_basis (SPEC_D3a): absent, "" (the policy's,
// in the projection); given, its value; anything else, an error.
func TestSecondaryGuaranteeCOIRateBasis(t *testing.T) {
	b, err := LoadBasis(writeSGBasis(t, sgYAML))
	if err != nil {
		t.Fatal(err)
	}
	if got := b.UniversalLife.SecondaryGuarantees[0].COIRateBasis; got != "" {
		t.Fatalf("absent: %q, want \"\"", got)
	}
	given := strings.Replace(sgYAML, "coi: {table: coi.csv, scalar: 1.1}", "coi: {table: coi.csv, scalar: 1.1, rate_basis: monthly_per_1000}", 1)
	if b, err = LoadBasis(writeSGBasis(t, given)); err != nil {
		t.Fatal(err)
	}
	if got := b.UniversalLife.SecondaryGuarantees[0].COIRateBasis; got != COIMonthlyPer1000 {
		t.Fatalf("given: %q", got)
	}
	bad := strings.Replace(sgYAML, "coi: {table: coi.csv, scalar: 1.1}", "coi: {table: coi.csv, scalar: 1.1, rate_basis: weekly}", 1)
	if _, err := LoadBasis(writeSGBasis(t, bad)); err == nil || !strings.Contains(err.Error(), "coi.rate_basis") {
		t.Fatalf("bad value: %v", err)
	}
}

// valueOf is a number assumption's value for a policy with no attributes
// (0 when it does not resolve): a flat value as the file gives it.
func valueOf(v Varying[float64]) float64 {
	x, _ := v.For(Policy{})
	return x
}

// A guarantee's own openings (EM_3): opening_value on a shadow account,
// premiums_paid and minimum_due on a premium guarantee, each any number
// per policy; a blank cell read with no default, or the key left out, is
// not given (the record's, else rebuilt), even in the record's check; a
// key of another kind is an error.
func TestSecondaryGuaranteeOpenings(t *testing.T) {
	body := `  secondary_guarantees:
    - {name: sh, kind: shadow_account, lifetime: true, credited_rate_by_policy_year: [0.04], coi_by_attained_age: {start_age: 0, rates: [1]}, opening_value: {from_inforce: sh_open}}
    - {name: mp, kind: cumulative_premium, lifetime: true, premiums_paid: 1000, minimum_due: [{plan: A, value: 800}, {value: 900}]}
    - {name: sp, kind: specified_premium, lifetime: true}
`
	b, err := LoadBasis(writeSGBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	gs := b.UniversalLife.SecondaryGuarantees
	open := func(p Policy) [5]*float64 {
		var out [5]*float64
		at := []*Varying[float64]{&gs[0].OpeningValue, &gs[1].PremiumsPaid, &gs[1].MinimumDue, &gs[2].PremiumsPaid, &gs[2].MinimumDue}
		for i, v := range at {
			x, err := v.Given(p)
			if err != nil {
				t.Fatalf("opening %d: %v", i, err)
			}
			out[i] = x
		}
		return out
	}
	got := open(Policy{IssueAge: 40, PlanCode: "A", Attrs: map[string]string{"sh_open": "-125.5"}})
	if got[0] == nil || *got[0] != -125.5 || got[1] == nil || *got[1] != 1000 || got[2] == nil || *got[2] != 800 || got[3] != nil || got[4] != nil {
		t.Errorf("openings %v", got)
	}
	blank := Policy{IssueAge: 40, PlanCode: "B", Attrs: map[string]string{"sh_open": ""}}
	if got := open(blank); got[0] != nil || *got[2] != 900 {
		t.Errorf("a blank cell: %v", got)
	}
	if err := gs[0].OpeningValue.checkPolicy(blank); err != nil {
		t.Errorf("the record's check refuses a blank opening: %v", err)
	}
	if _, err := gs[0].OpeningValue.Given(Policy{IssueAge: 40, Attrs: map[string]string{"sh_open": "x"}}); err == nil {
		t.Error("a cell not a number reads")
	}
	for name, c := range map[string]struct{ body, want string }{
		"opening on a premium guarantee":    {"  secondary_guarantees:\n    - {name: a, kind: specified_premium, lifetime: true, opening_value: 10}\n", "(a).opening_value applies to kind: shadow_account only"},
		"premiums paid on a shadow account": {"  secondary_guarantees:\n    - {name: a, kind: shadow_account, lifetime: true, credited_rate_by_policy_year: [0.04], coi_by_attained_age: {start_age: 0, rates: [1]}, premiums_paid: 10}\n", "(a).premiums_paid applies to kind"},
	} {
		if _, err := LoadBasis(writeSGBasis(t, c.body)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

func TestHeldCOITableKeepsDefaultMaturity(t *testing.T) {
	table, err := ReadCOITableCSV("held COI", strings.NewReader(`# actuarigo table: 1
# past last column: hold
issue_age,policy_year,rate
40,1,2
40,2,3
41,1,3
41,2,4
`))
	if err != nil {
		t.Fatal(err)
	}
	// The last tabulated attained age is 41 + 2 - 1 = 42, so the
	// default maturity is 43. Holding the last column still keeps the
	// year-2 charge of 3 per 1,000 for a life issued at 40.
	pol := &PolicyUniversalLife{COITable: table}
	if got := pol.MaturityAge(); got != 43 {
		t.Errorf("default maturity = %d, want 43", got)
	}
	if got := table.Qx(40, 20); got != 3 {
		t.Errorf("held COI at issue age 40, year 20 = %g, want 3", got)
	}
	maxCOI, err := ReadCOITableCSV("maximum COI", strings.NewReader("attained_age,rate\n40,4\n41,4\n42,5\n"))
	if err != nil {
		t.Fatal(err)
	}
	ul := &UniversalLife{GuaranteedCOITable: Flat(maxCOI)}
	if err := ul.resolveGuaranteed(Policy{IssueAge: 40}, pol); err != nil {
		t.Errorf("guaranteed COI covers the original maturity: %v", err)
	}
}
