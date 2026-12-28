package projection

import (
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Dynamic lapse: the FDA's surrender rate is the base rate times the lapse
// module's factor on the month's credited and market rates.
func TestFDADynamicLapse(t *testing.T) {
	const w, credited = 0.10, 0.03
	b := fdaTestBasis(t, 0.01, w, credited, nil, assumptions.AVMinimumCashValue{})
	b.AccountValue.InterestRates = testRates()
	d := &assumptions.DynamicLapse{Market: scenarios.RateSource{Tenor: "5y", Scalar: 1}, Sensitivity: 10, Floor: 0.5, Cap: 1.5}
	b.DynamicLapse = assumptions.Flat(d)
	r, err := Project(fdaPoint(30, 1000), b, Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	sawFloor, sawRise := false, false
	for m := 0; m < 120; m++ {
		market := 0.02 + 0.001*float64(min(m, 47)) // testRates' 5y rate
		factor := math.Min(1.5, math.Max(0.5, 1+10*(market-credited)))
		if !near(f.WxAnnual[m], w*factor, 1e-12) || f.WxBase[m] != w || !near(f.WxMonthly[m], assumptions.Monthly(w*factor), 1e-15) {
			t.Fatalf("month %d: w %v (base %v, monthly %v), want %v", m, f.WxAnnual[m], f.WxBase[m], f.WxMonthly[m], w*factor)
		}
		if want := (f.InForce[m] - f.Deaths[m]) * f.WxMonthly[m]; !near(f.Lapses[m], want, 1e-9) {
			t.Fatalf("month %d: lapses %v, want %v", m, f.Lapses[m], want)
		}
		sawFloor, sawRise = sawFloor || factor < 1, sawRise || factor > 1
	}
	if !sawFloor || !sawRise {
		t.Fatal("the scenario should take the market rate below and above the credited rate")
	}

	// A market rate equal to the credited rate leaves the projection as it
	// is without dynamic lapse.
	b.DynamicLapse = assumptions.Flat(&assumptions.DynamicLapse{Market: scenarios.RateSource{Rate: credited}, Sensitivity: 10, Floor: 0.5, Cap: 1.5})
	got, err := Project(fdaPoint(30, 1000), b, Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	b.DynamicLapse = assumptions.Varying[*assumptions.DynamicLapse]{}
	want, err := Project(fdaPoint(30, 1000), b, Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	if got.Summary.PV != want.Summary.PV || got.Flows.AccountValue[119] != want.Flows.AccountValue[119] {
		t.Fatalf("no gap: PV %+v, want %+v", got.Summary.PV, want.Summary.PV)
	}
}

// credited_rate holds for the rest of the guarantee period in progress, in
// place of the stub; then the renewal rate applies. It is held between the
// floor and ceiling.
func TestFDACreditedRateByPolicy(t *testing.T) {
	b := fdaTestBasis(t, 0, 0, 0.03, nil, assumptions.AVMinimumCashValue{})
	b.AccountValue.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 12, Floor: 0.01,
		Stub: scenarios.RateSource{Rate: 0.04}, Issue: scenarios.RateSource{Rate: 0.045}, Renewal: scenarios.RateSource{Rate: 0.03}})
	mp := fdaPoint(30, 1000) // 6 months into policy year 3
	rate := 0.052
	mp.AccountValue.CreditedRate = &rate
	r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < 24; m++ {
		want := 0.03
		if m < 6 {
			want = rate
		}
		if r.Flows.CreditedRate[m] != want {
			t.Fatalf("month %d: credited %v, want %v", m, r.Flows.CreditedRate[m], want)
		}
	}
	// A contract at the start of a period declares its rate for the whole
	// period.
	mp.DurationMonths = 24
	if r, err = Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24}); err != nil || r.Flows.CreditedRate[11] != rate || r.Flows.CreditedRate[12] != 0.03 {
		t.Fatalf("at a renewal: %v, %v", r.Flows.CreditedRate[11], err)
	}
	// One outside the floor and ceiling is held between them, and the
	// summary says so for the run's warning.
	for x, want := range map[float64]float64{0.005: 0.01, 1.25: DefaultCreditingCeiling} {
		mp.AccountValue.CreditedRate = &x
		r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24})
		if err != nil || r.Flows.CreditedRate[0] != want || r.Summary.RateClamped != mp.PolicyCount {
			t.Errorf("credited rate %v: credited %v, clamped %v (%v), want %v", x, r.Flows.CreditedRate[0], r.Summary.RateClamped, err, want)
		}
	}
	mp.AccountValue.CreditedRate = &rate
	if r, _ := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24}); r.Summary.RateClamped != 0 {
		t.Errorf("a credited rate within the floor and ceiling: clamped %v", r.Summary.RateClamped)
	}

	// Crediting rules vary by plan.
	b.AccountValue.Crediting = mustVarying(t, `
- {plan: MYGA5, value: {guarantee_months: 60, stub: {rate: 0.05}, issue: {rate: 0.05}, renewal: {rate: 0.02}, floor: 0.01}}
- {value: {guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.04}, renewal: {rate: 0.03}, floor: 0.01}}
`)
	mp = fdaPoint(30, 1000)
	mp.PlanCode = "MYGA5"
	if r, err = Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 60}); err != nil || r.Flows.CreditedRate[29] != 0.05 || r.Flows.CreditedRate[30] != 0.02 {
		t.Fatalf("MYGA5: %v, %v, %v", r.Flows.CreditedRate[29], r.Flows.CreditedRate[30], err)
	}
	mp.PlanCode = "SPDA"
	if r, err = Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 60}); err != nil || r.Flows.CreditedRate[5] != 0.04 || r.Flows.CreditedRate[6] != 0.03 {
		t.Fatalf("SPDA: %v, %v, %v", r.Flows.CreditedRate[5], r.Flows.CreditedRate[6], err)
	}
}

// Every number of the crediting rules read per policy, from a table by sex or
// by rules on sex, credits each policy as the same numbers typed (ACT-443);
// from an in-force column, TestBlockLeafInventory and the browser's
// TestCreditingSourcesAreKept.
func TestFDACreditingNumbersPerPolicy(t *testing.T) {
	credited := func(rules string, sex assumptions.Sex) []float64 {
		t.Helper()
		b := fdaTestBasis(t, 0, 0, 0.03, nil, assumptions.AVMinimumCashValue{})
		b.AccountValue.InterestRates = testRates()
		b.AccountValue.Crediting = mustVarying(t, rules)
		mp := fdaPoint(30, 1000)
		mp.Sex = sex
		r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 40})
		if err != nil {
			t.Fatal(err)
		}
		return slices.Clone(r.Flows.CreditedRate)
	}
	const base = "{guarantee_months: 12, stub: {tenor: 3m, scalar: 1, spread: 0.001}, renewal: {tenor: 5y, scalar: 1, spread: -0.01}, floor: 0.001, ceiling: 0.2}"
	for _, c := range []struct{ old, key, male, female string }{
		{"spread: -0.01", "spread", "-0.002", "0.004"},
		{"scalar: 1, spread: -0.01", "scalar", "0.8", "1.4"},
		{"spread: 0.001", "spread", "0.002", "0.006"},
		{"guarantee_months: 12", "guarantee_months", "6", "24"},
		{"floor: 0.001", "floor", "0.03", "0.05"},
		{"ceiling: 0.2", "ceiling", "0.012", "0.015"},
	} {
		tail := ""
		if c.key == "scalar" {
			tail = ", spread: -0.01"
		}
		with := func(x string) string { return strings.Replace(base, c.old, c.key+": "+x+tail, 1) }
		table := writeTemp(t, "values.csv", "sex,value\nM,"+c.male+"\nF,"+c.female+"\n")
		male, female := credited("\n- {value: "+with(c.male)+"}\n", assumptions.Male), credited("\n- {value: "+with(c.female)+"}\n", assumptions.Female)
		if slices.Equal(male, female) {
			t.Fatalf("%s: %s and %s credit the same", c.old, c.male, c.female)
		}
		for source, rules := range map[string]string{
			"table": "\n- {value: " + with("{from_table: "+table+"}") + "}\n",
			"rules": "\n- {sex: male, value: " + with(c.male) + "}\n- {value: " + with(c.female) + "}\n",
		} {
			if got := credited(rules, assumptions.Male); !slices.Equal(got, male) {
				t.Errorf("%s from a %s, male: credited %v, typed %v", c.old, source, got, male)
			}
			if got := credited(rules, assumptions.Female); !slices.Equal(got, female) {
				t.Errorf("%s from a %s, female: credited %v, typed %v", c.old, source, got, female)
			}
		}
	}
}

// mustVarying loads a crediting rule list the way a liability file does.
func mustVarying(t *testing.T, rules string) assumptions.Varying[assumptions.AVCrediting] {
	t.Helper()
	body := `basis_name: t
discount_rate: 0.04
lapse_by_policy_year: []
paid_up_lapse_by_policy_year: []
rpu_election: 0
expenses: {items: []}
commissions: {items: []}
mortality: {table: ` + writeTemp(t, "q.csv", "attained_age,rate\n0,0\n") + `, scalar: 1, improvement: {rate: 0, type: static, base_year: 2000}}
account_value:
  crediting:` + strings.ReplaceAll(rules, "\n-", "\n    -") + `
  surrender_charge_by_policy_year: []
`
	b, err := assumptions.LoadBasisWith(writeTemp(t, "basis.yaml", body), assumptions.LoadOptions{InterestRates: testRates()})
	if err != nil {
		t.Fatal(err)
	}
	return b.AccountValue.Crediting
}

// The FDA's market value adjustment is the cash value module's
// MarketValueAdjusted on the amount above the free withdrawal, with the
// surrender charge (MVAOnChargeable), comparing the fixed account's
// declared rate with the market rate.
func TestFDAMarketValueAdjustment(t *testing.T) {
	sc := []float64{0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01}
	b := fdaTestBasis(t, 0.01, 0.05, 0.04, sc, assumptions.AVMinimumCashValue{PremiumPct: 0.875, Rate: 0.01})
	b.AccountValue.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 84, Stub: rate(0.04), Issue: rate(0.04), Renewal: rate(0.04)})
	b.AccountValue.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{PeriodMonths: 84, Market: rate(0.05)})
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	mp := fdaPoint(30, 1000)
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	mva := MarketValueAdjusted{SurrenderCharge: sc, Composition: MVAOnChargeable, PeriodMonths: 84, Credited: fdaAccount, Market: rate(0.05)}
	direct, err := e.ProjectCashValue(CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: mp,
		AccountValues: map[string]float64{fdaAccount: 1000}, DBOption: DBLevel}, InitialPremium: 1000},
		AccountValueBasis{Accounts: []Account{{Name: fdaAccount, Kind: FixedAccount, PremiumAllocation: 1,
			Crediting: CreditingRate{GuaranteeMonths: 84, Stub: rate(0.04), Issue: rate(0.04), Renewal: rate(0.04)}}}, Timing: 0.5},
		CashValueBasis{Paid: GreatestOf{Of: []CashValue{mva, GuaranteedMinimum{Label: fdaMinimum, PremiumPct: 0.875, Rate: 0.01}}}})
	if err != nil {
		t.Fatal(err)
	}
	sawMVA := false
	for m := 0; m < 120; m++ {
		if !near(r.Flows.CashValue[m], direct.Paid[m], 1e-9) {
			t.Fatalf("month %d: cash value %v, want %v", m, r.Flows.CashValue[m], direct.Paid[m])
		}
		sv := direct.AccountValue.Flows.Total.AVAtTiming[m] * (1 - assumptions.EndingVector(sc).At(direct.AccountValue.Flows.PolicyYear[m]))
		sawMVA = sawMVA || direct.Paid[m] < sv-1e-6
	}
	if !sawMVA {
		t.Fatal("a crediting rate below the market rate should take the cash value below the surrender value")
	}

	// In force mid-period, the record's credited_rate is I: with no free
	// withdrawal or minimum, CV = AV × (1 − SC + MVA), and the surrender
	// value AV × (1 − SC).
	b.AccountValue.MinimumCashValue = assumptions.MinimumCashValueTerms{}
	cr := 0.03
	mp.AccountValue.CreditedRate = &cr
	withMVA, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	b.AccountValue.MVA = assumptions.Varying[*assumptions.AVMarketValueAdjustment]{}
	without, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	adj := math.Pow(1.03/1.05, (84-30-0.5)/12) - 1
	if want := without.Flows.CashValue[0] * (1 + adj/(1-0.05)); !near(withMVA.Flows.CashValue[0], want, 1e-9) {
		t.Errorf("in force, credited_rate 0.03: CV %v, want %v", withMVA.Flows.CashValue[0], want)
	}
}

// flatRates is an interest rate scenario whose 5y rate is first in month
// 0 and then from month 1 on.
func flatRates(first, then float64) *scenarios.InterestRates {
	r := &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "5y", Months: 60}}}
	s := scenarios.Scenario{Number: 1, Rates: [][]float64{{first}}}
	for t := 1; t < 200; t++ {
		s.Rates = append(s.Rates, []float64{then})
	}
	r.Scenarios = []scenarios.Scenario{s}
	return r
}

// mvaRatio is a new FDA's cash value over its account value at τ in each
// month (1 + the MVA, with no surrender charge, free withdrawal or
// minimum), and the projection: a new issue crediting issue in its first
// 5-year guarantee period and renewal (a tenor) after, with an MVA over the
// same period on the 5y rate plus 0.5%.
func mvaRatio(t *testing.T, rates *scenarios.InterestRates, issue float64, f assumptions.MVAFormula, months int, w float64) ([]float64, *Result) {
	t.Helper()
	b := fdaTestBasis(t, 0, w, issue, nil, assumptions.AVMinimumCashValue{})
	b.AccountValue.InterestRates = rates
	b.AccountValue.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: months, Stub: rate(issue), Issue: rate(issue),
		Renewal: scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: -0.01}})
	run := func(m *assumptions.AVMarketValueAdjustment) *Result {
		b.AccountValue.MVA = assumptions.Varying[*assumptions.AVMarketValueAdjustment]{}
		if m != nil {
			b.AccountValue.MVA = assumptions.Flat(m)
		}
		r, err := Project(fdaPoint(0, 0), b, Config{Product: ProductFDA, HorizonMonths: 150})
		if err != nil {
			t.Fatal(err)
		}
		return &r
	}
	with := run(&assumptions.AVMarketValueAdjustment{PeriodMonths: months, Renews: true, Formula: f, Market: scenarios.RateSource{Tenor: "5y", Scalar: 1, Spread: 0.005}})
	without := run(nil)
	out := make([]float64, 150)
	for m := range out {
		out[m] = with.Flows.CashValue[m] / without.Flows.CashValue[m]
	}
	return out, with
}

// The closed forms: a new issue crediting 4.5% for 5 years, its MVA on the
// 5y rate (4.5%) plus 0.005 over the same period. The spread is on the
// market rate only, so the MVA does not start at 0.
func TestFDAMVAClosedForm(t *testing.T) {
	// Rates unchanged: month 1's MVA is (1.045 / 1.05)^(59.5 / 12) − 1 = −2.34%.
	ratio, _ := mvaRatio(t, flatRates(0.045, 0.045), 0.045, assumptions.MVAStandard, 60, 0)
	want := math.Pow(1.045/1.05, 59.5/12) - 1
	if !near(ratio[0]-1, want, 1e-12) || math.Round((ratio[0]-1)*1e4) != -234 {
		t.Errorf("month 1: MVA %v, want %v (−2.34%%)", ratio[0]-1, want)
	}
	// Rates rise to 7% from month 2: month 13's is (1.045 / 1.075)^(47.5 / 12) − 1;
	// at month 61 a renewal declares 7% − 1%, the new period's I.
	ratio, _ = mvaRatio(t, flatRates(0.045, 0.07), 0.045, assumptions.MVAStandard, 60, 0)
	if want := math.Pow(1.045/1.075, 47.5/12) - 1; !near(ratio[12]-1, want, 1e-12) {
		t.Errorf("month 13: MVA %v, want %v", ratio[12]-1, want)
	}
	if want := math.Pow(1.06/1.075, 59.5/12) - 1; !near(ratio[60]-1, want, 1e-12) {
		t.Errorf("month 61, renewed: MVA %v, want %v", ratio[60]-1, want)
	}
	// Linear: (crediting − market) × years left; the spread does not cancel.
	ratio, _ = mvaRatio(t, flatRates(0.045, 0.045), 0.045, assumptions.MVALinear, 60, 0)
	if want := (0.045 - 0.05) * 59.5 / 12; !near(ratio[0]-1, want, 1e-12) {
		t.Errorf("linear month 1: MVA %v, want %v", ratio[0]-1, want)
	}
	// A large negative linear MVA with no floor: the cash value is 0, never
	// below, and so are the surrenders paid.
	_, r := mvaRatio(t, flatRates(0.045, 0.20), 0.045, assumptions.MVALinear, 120, 0.05)
	if r.Flows.CashValue[2] != 0 || r.Flows.CashValueEOM[2] != 0 {
		t.Errorf("rates at 20%%: month 3 cash value %v, at the month-end %v, want 0", r.Flows.CashValue[2], r.Flows.CashValueEOM[2])
	}
	for m, x := range r.Flows.Surrenders {
		if x < 0 {
			t.Fatalf("month %d: surrenders %v", m+1, x)
		}
	}
}

// A new sale (issued on the valuation date) needs a premium.
func TestFDAZeroPremiumNewSale(t *testing.T) {
	mp := fdaPoint(0, 0)
	mp.ModalPremium = 0
	if _, err := Project(mp, fdaTestBasis(t, 0, 0, 0.04, nil, assumptions.AVMinimumCashValue{}), Config{Product: ProductFDA, HorizonMonths: 12}); err == nil ||
		!strings.Contains(err.Error(), "a new sale (a new business cell, or an undated record at duration 0) needs a modal_premium above 0") {
		t.Errorf("zero premium new sale: %v", err)
	}
}

// The FDA in-force field credited_rate is read when mapped, blank is nil,
// and it is only for account value products; mva_reference_rate is
// retired: a layout that maps it is an error.
func TestFDARateFields(t *testing.T) {
	layout := writeTemp(t, "layout.yaml", `name: t
file: {type: delimited, delimiter: ",", header: true}
fields:
  id: {column: id}
  plan_code: {value: SPDA}
  sex: {value: M}
  issue_date: {column: date, date_format: YYYY-MM-DD}
  issue_age: {value: 60}
  policy_count: {value: 1}
  premium_mode: {value: single}
  pay_years: {value: 1}
  modal_premium: {value: 1000}
  face: {value: 0}
  account_value: {value: 1000}
  credited_rate: {column: rate}
`)
	mps := readFile(t, ProductFDA, layout, writeTemp(t, "mp.csv", "id,date,rate,ref\nA,2020-01-01,0.045,0.03\nB,2020-01-01,,\n"))
	if a := mps[0]; a.AccountValue.CreditedRate == nil || *a.AccountValue.CreditedRate != 0.045 {
		t.Fatalf("A: %+v", a)
	}
	if b := mps[1]; b.AccountValue.CreditedRate != nil {
		t.Fatalf("B: %+v", b)
	}
	raw, _ := os.ReadFile(layout)
	retired := strings.Replace(string(raw), "  credited_rate: {column: rate}\n", "  credited_rate: {column: rate}\n  mva_reference_rate: {column: ref}\n", 1)
	if _, err := LoadInforceLayout(writeTemp(t, "retired.yaml", retired)); err == nil || !strings.Contains(err.Error(), MVAReferenceRateRetired) {
		t.Errorf("a layout mapping mva_reference_rate: %v", err)
	}
	// Contracts with different rates are not grouped together.
	b := fdaTestBasis(t, 0, 0, 0.03, nil, assumptions.AVMinimumCashValue{})
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	k1, _ := e.keyOf(&mps[0])
	k2, _ := e.keyOf(&mps[1])
	if k1 == k2 {
		t.Fatal("contracts with and without a credited rate share a group")
	}
	// A life contract takes neither.
	mp := ModelPoint{ID: "L", IssueAge: 40, PolicyCount: 1, Face: 1000, PremiumMode: Single, PayYears: 1, ModalPremium: 100, AccountValue: AccountValueTerms{CreditedRate: mps[0].AccountValue.CreditedRate}}
	if err := mp.CheckProduct(ProductWholeLife); err == nil || !strings.Contains(err.Error(), "product whole_life does not take credited_rate") {
		t.Fatalf("life contract with a credited rate: %v", err)
	}
}

// A deferred annuity's MVA takes the basis' formula and limit, on the
// amount above the free withdrawal.
func TestDeferredMVAFormulaAndLimit(t *testing.T) {
	for _, f := range []assumptions.MVAFormula{assumptions.MVAStandard, assumptions.MVALinear} {
		cvb := deferredCashValues(&assumptions.PolicyContractTerms{ContractTerms: &assumptions.ContractTerms{}}, []float64{0.05}, 0.10,
			&assumptions.AVMarketValueAdjustment{PeriodMonths: 60, Formula: f, LimitToSurrenderCharge: true})
		m, ok := cvb.Paid.(MarketValueAdjusted)
		want := MVAStandard
		if f == assumptions.MVALinear {
			want = MVALinear
		}
		if !ok || m.Formula != want || !m.LimitToSurrenderCharge || m.Composition != MVAOnChargeable || m.FreeWithdrawal != 0.10 {
			t.Errorf("formula %s: cash value %+v", f, cvb.Paid)
		}
	}
}

// A blank adjustment period follows the contract's crediting guarantee.
func TestFDAMVABlankPeriod(t *testing.T) {
	b := fdaTestBasis(t, 0, 0.05, 0.03, []float64{0.08}, assumptions.AVMinimumCashValue{})
	b.AccountValue.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 60, Stub: rate(0.03), Issue: rate(0.03), Renewal: rate(0.03)})
	mp := fdaPoint(12, 1000)
	project := func(months int) Result {
		b.AccountValue.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{PeriodMonths: months, Market: rate(0.04)})
		r, err := Project(mp, b, Config{Product: ProductFDA, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	blank, explicit := project(0), project(60)
	if explicit.Flows.MVA[0] >= 0 || !slices.Equal(blank.Flows.MVA, explicit.Flows.MVA) || blank.Summary.OpeningCashValue != explicit.Summary.OpeningCashValue {
		t.Fatalf("blank period MVA %v, explicit period %v", blank.Flows.MVA, explicit.Flows.MVA)
	}
}
