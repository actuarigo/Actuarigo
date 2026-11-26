package projection

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

const fiaHeader = "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,mva_reference_rate,strategies,strategy_values,strategy_current_rates,term_months_elapsed,cohort,strategy_term_returns_to_date\n"

func fiaLayout(t *testing.T) *InforceLayout {
	t.Helper()
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// The FIA fields: strategies and their values, current rates with blank
// entries, and the account value as their sum when left blank.
func TestFIAInforceFields(t *testing.T) {
	data := fiaHeader +
		"A,FIA7,M,60,2024-03-15,10,single,1,100000,,,,CAP|FIXED|TRIG,50000|30000|25000,0.09||,6,x,0.05||-0.02\n" +
		"B,FIA7,F,55,2025-06-01,5,single,1,50000,51000.005,,,FIXED,51000,,,x,\n"
	mps, err := ReadInforce(strings.NewReader(data), fiaLayout(t), ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	a := mps[0].FIA
	if strings.Join(a.Strategies, ",") != "CAP,FIXED,TRIG" || len(a.Values) != 3 || a.Values[2] != 25000 {
		t.Fatalf("A: %+v", a)
	}
	if mps[0].AccountValue.Value != 105000 {
		t.Fatalf("A: account value %v, want the sum 105000", mps[0].AccountValue.Value)
	}
	if len(a.CurrentRates) != 3 || *a.CurrentRates[0] != 0.09 || a.CurrentRates[1] != nil || a.CurrentRates[2] != nil {
		t.Fatalf("A: current rates %v", a.CurrentRates)
	}
	if a.TermMonthsElapsed == nil || *a.TermMonthsElapsed != 6 {
		t.Fatalf("A: term months elapsed %v", a.TermMonthsElapsed)
	}
	if len(a.ReturnsToDate) != 3 || *a.ReturnsToDate[0] != 0.05 || a.ReturnsToDate[1] != nil || *a.ReturnsToDate[2] != -0.02 {
		t.Fatalf("A: returns to date %v", a.ReturnsToDate)
	}
	if mps[1].AccountValue.Value != 51000.005 || mps[1].FIA.TermMonthsElapsed != nil || mps[1].FIA.CurrentRates != nil || mps[1].FIA.ReturnsToDate != nil {
		t.Fatalf("B: %+v", mps[1])
	}
}

func TestFIAInforceRejected(t *testing.T) {
	l := fiaLayout(t)
	toDate := func(av, strategies, values, rates, elapsed, toDate string) string {
		return fiaHeader + "A,FIA7,M,60,2024-03-15,10,single,1,100000," + av + ",,," + strategies + "," + values + "," + rates + "," + elapsed + ",x," + toDate + "\n"
	}
	row := func(av, strategies, values, rates, elapsed string) string {
		return toDate(av, strategies, values, rates, elapsed, "")
	}
	for data, want := range map[string]string{
		row("", "CAP|FIXED", "1000", "", ""):                  "1 strategy_values for 2 strategies",
		row("", "CAP|CAP", "1000|2000", "", ""):               "strategy CAP is listed twice",
		row("", "CAP", "-5", "", ""):                          "must not be negative",
		row("3000", "CAP|FIXED", "1000|1000", "", ""):         "sum to 2000, not the account_value 3000",
		row("", "CAP|FIXED", "1000|1000", "0.1", ""):          "1 strategy_current_rates for 2 strategies",
		row("", "CAP", "1000", "x", ""):                       "must be a list of numbers separated by |",
		row("", "CAP", "1000", "", "-1"):                      "term_months_elapsed = -1 must not be negative",
		row("", "CAP", "1|2|x", "", ""):                       "must be a list of numbers separated by |",
		toDate("", "CAP|FIXED", "1000|1000", "", "6", "0.05"): "1 strategy_term_returns_to_date for 2 strategies",
		toDate("", "CAP", "1000", "", "6", "y"):               "must be a list of numbers separated by |",
	} {
		if _, err := ReadInforce(strings.NewReader(data), l, ProductFIA); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err %v, want mention of %q", data, err, want)
		}
	}
	// The FIA fields are for product fia only.
	data := row("", "CAP", "1000", "", "")
	if _, err := ReadInforce(strings.NewReader(data), l, ProductFDA); err == nil || !strings.Contains(err.Error(), "product fda does not take strategies, strategy_values") {
		t.Errorf("fda: err %v", err)
	}
}

// fiaTestBasis is an FIA basis on a flat q and lapse rate with the given
// strategies, no surrender charge and a 4% discount rate.
func fiaTestBasis(t *testing.T, q, w float64, strategies ...assumptions.FIAStrategy) *assumptions.Basis {
	b := basisWith(flatTable(t, q))
	b.DiscountRate = 0.04
	if w > 0 {
		b.LapseByPolicyYear = assumptions.Flat([]float64{w})
	}
	b.FixedIndexedAnnuity = &assumptions.FixedIndexedAnnuity{
		ContractTerms: assumptions.ContractTerms{Scenario: 1, SurrenderCharge: assumptions.Flat([]float64{}), PartialWithdrawal: assumptions.Flat([]float64{})},
		Strategies:    strategies}
	return b
}

func fixedStrategy(name string, rate float64) assumptions.FIAStrategy {
	return assumptions.FIAStrategy{Name: name, Method: assumptions.FIAFixed,
		DeclaredRate: assumptions.Flat(assumptions.FIADeclaredRate{ByPolicyYear: []float64{rate}})}
}

func specifiedStrategy(name string, months int, credit float64, budget ...float64) assumptions.FIAStrategy {
	return assumptions.FIAStrategy{Name: name, Method: assumptions.FIASpecified, TermMonths: months,
		Credit: assumptions.Flat([]float64{credit}), OptionBudget: assumptions.Flat(budget)}
}

func fiaPoint(id string, dur int, names []string, values []float64) ModelPoint {
	mp := ModelPoint{ID: id, IssueAge: 60, PolicyCount: 10, PremiumMode: Single, PayYears: 1, ModalPremium: 1000, DurationMonths: dur,
		FIA: FIATerms{Strategies: names, Values: values}}
	for _, v := range values {
		mp.AccountValue.Value += v
	}
	return mp
}

func projectFIAPoint(t *testing.T, b *assumptions.Basis, mp ModelPoint, months int) Result {
	t.Helper()
	r, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Partial withdrawals come from every strategy in proportion to its value
// at τ; the index strategy earns nothing until its term ends, when it is
// credited the term rate.
func TestFIAProRataAndCredit(t *testing.T) {
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0.04), specifiedStrategy("SPEC", 12, 0.10))
	b.FixedIndexedAnnuity.PartialWithdrawal = assumptions.Flat([]float64{0.06})
	r := projectFIAPoint(t, b, fiaPoint("p", 18, []string{"FIX", "SPEC"}, []float64{600, 400}), 12)
	half := math.Pow(1.04, 1.0/24)
	pre := []float64{600 * half, 400}
	w := 1000 * 0.06 / 12
	wantFix := (pre[0] - w*pre[0]/(pre[0]+pre[1])) * half
	wantSpec := pre[1] - w*pre[1]/(pre[0]+pre[1])
	f := r.Flows.FIA
	if !near(f.Strategies[0].AV[0], 10*wantFix, 1e-9) || !near(f.Strategies[1].AV[0], 10*wantSpec, 1e-9) {
		t.Fatalf("month 0: AV %v and %v, want %v and %v", f.Strategies[0].AV[0], f.Strategies[1].AV[0], 10*wantFix, 10*wantSpec)
	}
	// Dur 18: the annual term ends with policy month 23, projection month 5.
	for m := range 12 {
		credit := f.Strategies[1].IndexCredit[m]
		if (m == 5) != (credit > 0) || f.Strategies[0].IndexCredit[m] != 0 {
			t.Fatalf("month %d: index credit %v (fixed %v)", m, credit, f.Strategies[0].IndexCredit[m])
		}
	}
	if spec := f.Strategies[1]; !near(spec.IndexCredit[5], spec.AV[5]/1.1*0.1, 1e-9) || spec.CreditedRate[5] != 0.10 || f.IndexCredits[5] != spec.IndexCredit[5] {
		t.Fatalf("credit %v on AV %v at rate %v", spec.IndexCredit[5], spec.AV[5], spec.CreditedRate[5])
	}
	if r.Flows.InterestCredited[5] <= f.IndexCredits[5] {
		t.Fatalf("interest credited %v must include the index credit %v and the fixed interest", r.Flows.InterestCredited[5], f.IndexCredits[5])
	}
}

// The option budget is paid at each term start, on the strategy's value
// then with the premium paid, and its PV is at τ; a term in progress at the
// projection start has had its budget spent.
func TestFIAOptionBudget(t *testing.T) {
	b := fiaTestBasis(t, 0, 0, specifiedStrategy("SPEC", 12, 0.05, 0.03, 0.02))
	r := projectFIAPoint(t, b, fiaPoint("in force", 6, []string{"SPEC"}, []float64{1000}), 36)
	f := r.Flows.FIA
	pv := 0.0
	for m := range 36 {
		want := 0.0
		if m == 6 || m == 18 || m == 30 { // policy months 12, 24, 36: policy years 2 to 4
			want = 0.02 * r.Flows.AccountValueBOM[m]
		}
		if !near(f.OptionBudget[m], want, 1e-9) || f.Strategies[0].OptionBudget[m] != f.OptionBudget[m] {
			t.Fatalf("month %d: option budget %v, want %v", m, f.OptionBudget[m], want)
		}
		pv += want * math.Pow(1.04, -(float64(m)+0.5)/12)
	}
	if !near(r.Summary.PVOptionBudget, pv, 1e-9) || f.PVOptionBudget != r.Summary.PVOptionBudget {
		t.Fatalf("PV option budget %v, want %v", r.Summary.PVOptionBudget, pv)
	}
	// A contract issued at the projection start pays its budget on the
	// premium in month 0, split equally over strategies valued at 0.
	b = fiaTestBasis(t, 0, 0, specifiedStrategy("A", 12, 0.05, 0.03), specifiedStrategy("B", 24, 0.05, 0.04))
	r = projectFIAPoint(t, b, fiaPoint("new", 0, []string{"A", "B"}, []float64{0, 0}), 13)
	f = r.Flows.FIA
	if !near(f.Strategies[0].OptionBudget[0], 0.03*500*10, 1e-9) || !near(f.Strategies[1].OptionBudget[0], 0.04*500*10, 1e-9) ||
		f.Strategies[0].Share != 0.5 || f.Strategies[1].OptionBudget[12] != 0 || f.Strategies[0].OptionBudget[12] == 0 {
		t.Fatalf("new contract option budgets %v, %v", f.Strategies[0].OptionBudget, f.Strategies[1].OptionBudget)
	}
}

func TestFIARejected(t *testing.T) {
	b := fiaTestBasis(t, 0, 0.05, fixedStrategy("FIX", 0.04), specifiedStrategy("SPEC", 24, 0.10))
	e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	elapsed := func(n int) *int { return &n }
	for _, c := range []struct {
		mp   ModelPoint
		want string
	}{
		{fiaPoint("a", 12, []string{"GOLD"}, []float64{1}), "strategy GOLD is not in the basis' fixed_indexed_annuity.strategies (FIX, SPEC)"},
		{func() ModelPoint {
			mp := fiaPoint("b", 30, []string{"SPEC"}, []float64{1})
			mp.FIA.TermMonthsElapsed = elapsed(17)
			return mp
		}(), "term_months_elapsed 17 must be at most"},
		{func() ModelPoint {
			mp := fiaPoint("c", 30, []string{"SPEC"}, []float64{1})
			mp.FIA.TermMonthsElapsed = elapsed(42)
			return mp
		}(), "term_months_elapsed 42 must be at most"},
		{func() ModelPoint {
			mp := fiaPoint("d", 30, []string{"SPEC"}, []float64{1})
			mp.PremiumMode = Annual
			return mp
		}(), "the product is single premium"},
	} {
		if _, err := e.Project(c.mp); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want mention of %q", c.mp.ID, err, c.want)
		}
	}
	b.DynamicLapse = assumptions.Flat(&assumptions.DynamicLapse{Market: scenarios.RateSource{Rate: 0.05}, Sensitivity: 10, Floor: 0.5, Cap: 3})
	e, _ = NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 12})
	if _, err := e.Project(fiaPoint("e", 12, []string{"SPEC"}, []float64{1})); err == nil || !strings.Contains(err.Error(), "holds no fixed strategy: add one") {
		t.Errorf("dynamic lapse without a fixed strategy: %v", err)
	}
	if _, err := e.Project(fiaPoint("f", 12, []string{"SPEC", "FIX"}, []float64{1, 0})); err != nil {
		t.Errorf("dynamic lapse with a fixed strategy at 0: %v", err)
	}
}

// Cells with the same strategies and shares merge in proportion to their
// account values, exactly; different shares or strategies do not.
func TestGroupFIA(t *testing.T) {
	b := fiaTestBasis(t, 0.01, 0.05, fixedStrategy("FIX", 0.04), specifiedStrategy("SPEC", 12, 0.08, 0.03))
	b.FixedIndexedAnnuity.PartialWithdrawal = assumptions.Flat([]float64{0.02})
	b.ExpensePerPolicyPA, b.ExpensePctAV = assumptions.Flat(40.0), assumptions.Flat(0.001)
	e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	two := []string{"FIX", "SPEC"}
	mps := []ModelPoint{
		fiaPoint("a", 18, two, []float64{300, 700}),
		fiaPoint("b", 18, two, []float64{600, 1400}),                     // same shares: merges with a
		fiaPoint("c", 18, two, []float64{700, 300}),                      // other shares
		fiaPoint("d", 18, []string{"SPEC", "FIX"}, []float64{1400, 600}), // other order
		fiaPoint("e", 18, []string{"SPEC"}, []float64{1000}),
		fiaPoint("f", 18, []string{"SPEC"}, []float64{2500}), // merges with e
	}
	mps[1].PolicyCount = 3
	if n := grouped(t, e, mps); n != 4 {
		t.Fatalf("%d model points, want 4", n)
	}
	// With a policy fee, nothing is proportional to the account value.
	b.FixedIndexedAnnuity.PolicyFee = assumptions.Flat(30.0)
	e, _ = NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 120})
	if n := grouped(t, e, mps); n != 6 {
		t.Fatalf("with a policy fee: %d model points, want 6", n)
	}
}

// An FIA reading only the index scenarios runs on them: it counts their
// scenarios, and the scenario picked moves its credits.
func TestFIAIndexScenarios(t *testing.T) {
	up, down := make([]float64, 25), make([]float64, 25)
	for m := range up {
		up[m], down[m] = 100*math.Pow(1.01, float64(m)), 100*math.Pow(0.99, float64(m))
	}
	l := writeIndex(t, up, down)
	cap := assumptions.FIAStrategy{Name: "EQ_CAP", Method: assumptions.FIACap, TermMonths: 12, IndexName: "EQ",
		Cap: assumptions.Flat([]float64{0.10}), Participation: assumptions.Flat([]float64{1}), Spread: assumptions.Flat([]float64{0})}
	b := fiaTestBasis(t, 0, 0, cap)
	b.FixedIndexedAnnuity.IndexLevels = l
	e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 24})
	if err != nil {
		t.Fatal(err)
	}
	if !e.UsesIndexScenarios() || e.UsesScenarios() || e.Scenarios() != 2 || e.Scenario() != 1 {
		t.Fatalf("index %v, interest %v, %d scenarios, scenario %d", e.UsesIndexScenarios(), e.UsesScenarios(), e.Scenarios(), e.Scenario())
	}
	mp := fiaPoint("p", 12, []string{"EQ_CAP"}, []float64{1000})
	rates := func(n int) float64 {
		t.Helper()
		if err := e.SetScenario(n); err != nil {
			t.Fatal(err)
		}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Flows.FIA.Strategies[0].TermReturn[11]; !near(got, math.Pow(map[int]float64{1: 1.01, 2: 0.99}[n], 12)-1, 1e-12) {
			t.Fatalf("scenario %d: term return %v", n, got)
		}
		return r.Flows.CreditedRate[11]
	}
	if r1, r2 := rates(1), rates(2); r1 != 0.10 || r2 != 0 {
		t.Fatalf("credited %v in scenario 1 (capped) and %v in scenario 2 (floored)", r1, r2)
	}
	if err := e.SetScenario(3); err == nil || !strings.Contains(err.Error(), "scenario 3 is not in") {
		t.Fatalf("scenario 3: %v", err)
	}
}

// neutralRider is a living benefit that does nothing: no withdrawal, no
// dynamic lapse, and it does not keep an exhausted contract in force. It
// counts the times it is told of exhaustion.
type neutralRider struct{ exhausted *int }

func (neutralRider) Name() string                     { return "neutral" }
func (neutralRider) KeepsInForce(GuaranteeState) bool { return false }

func (neutralRider) BenefitBase(int) float64                { return 1e6 }
func (neutralRider) GuaranteedWithdrawal(int) float64       { return 500 }
func (neutralRider) Utilization(int) float64                { return 0 }
func (neutralRider) LapseFactor(int, float64) float64       { return 1 }
func (neutralRider) Paying(int) bool                        { return false }
func (r neutralRider) OnExhaustion(int)                     { *r.exhausted++ }
func (neutralRider) Observe(int, float64, float64, float64) {}
func (neutralRider) Fee(int) float64                        { return 0 }

// The living benefit hook: nil (every product's default) and a rider that
// does nothing give the same projection, bit for bit.
func TestLivingBenefitNilChangesNothing(t *testing.T) {
	e := avEngine(t, 0.01, 0.05)
	c, b := avContract(), avBasis()
	b.PolicyFee = 300000 // so the account value is exhausted
	want, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	b.LivingBenefit = neutralRider{&n}
	got, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want.Flows.Total, got.Flows.Total) || !reflect.DeepEqual(want.Flows.Surrenders, got.Flows.Surrenders) ||
		!reflect.DeepEqual(want.Flows.ZeroAVLapses, got.Flows.ZeroAVLapses) || want.PV != got.PV {
		t.Fatal("a rider that does nothing changed the projection")
	}
	if n != 1 {
		t.Fatalf("OnExhaustion called %d times, want once", n)
	}
	// Utilized, the rider's withdrawal is taken at τ.
	b.LivingBenefit, b.PolicyFee = fullRider{}, 0
	r, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	if d := r.Flows.Total.PartialWithdrawals[0] - want.Flows.Total.PartialWithdrawals[0]; d < 500*r.Flows.InForce[0]*0.99 {
		t.Fatalf("rider withdrawal %v, want about 500 per policy", d)
	}
}

type fullRider struct{}

func (fullRider) Name() string                     { return "full" }
func (fullRider) KeepsInForce(GuaranteeState) bool { return false }

func (fullRider) BenefitBase(int) float64                { return 0 }
func (fullRider) GuaranteedWithdrawal(int) float64       { return 500 }
func (fullRider) Utilization(int) float64                { return 1 }
func (fullRider) LapseFactor(int, float64) float64       { return 1 }
func (fullRider) Paying(int) bool                        { return false }
func (fullRider) OnExhaustion(int)                       {}
func (fullRider) Observe(int, float64, float64, float64) {}
func (fullRider) Fee(int) float64                        { return 0 }

// keepingRider keeps an exhausted contract in force for life, as a GLWB
// does, and counts the times it is told of exhaustion.
type keepingRider struct{ neutralRider }

func (keepingRider) KeepsInForce(GuaranteeState) bool { return true }

// A rider that keeps the contract in force does so through the guarantee
// check: no contract lapses when the account value runs out, the account
// value stays 0, and the rider is told once, in the month it ran out.
func TestLivingBenefitKeepsInForceAtExhaustion(t *testing.T) {
	e := avEngine(t, 0.01, 0.05)
	c, b := avContract(), avBasis()
	b.PolicyFee = 300000
	n := 0
	b.LivingBenefit = keepingRider{neutralRider{&n}}
	r, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Flows
	for m := range f.InForce {
		if f.ZeroAVLapses[m] != 0 {
			t.Fatalf("month %d: %v lapsed with an exhausted account value", m, f.ZeroAVLapses[m])
		}
	}
	if last := len(f.InForce) - 1; f.InForce[last] <= 0 || f.Total.AVEnd[last] != 0 {
		t.Fatalf("in force %v with account value %v at the end", f.InForce[last], f.Total.AVEnd[last])
	}
	if n != 1 {
		t.Fatalf("OnExhaustion called %d times, want once", n)
	}
}

// The index return to date of a term in progress: a cap strategy six months
// into its term with 8% earned and a flat index credits min(cap, 8%); a
// −10% to date with the index up 10% since compounds to −1%, floored at 0.
// The monthly sum adds its capped sum to date to the rest of the term's.
// Later terms are unchanged, and so is a strategy with no return to date.
func TestFIAReturnToDate(t *testing.T) {
	flat := make([]float64, 37)
	rising := make([]float64, 37)
	for m := range flat {
		flat[m], rising[m] = 100, 100*math.Pow(1.1, min(float64(m), 6)/6)
	}
	capped := assumptions.FIAStrategy{Name: "CAP", Method: assumptions.FIACap, TermMonths: 12, IndexName: "EQ", IndexMeasure: assumptions.MeasurePointToPoint,
		Cap: assumptions.Flat([]float64{0.10}), Participation: assumptions.Flat([]float64{1}), Spread: assumptions.Flat([]float64{0})}
	sum := assumptions.FIAStrategy{Name: "SUM", Method: assumptions.FIAMonthlySum, TermMonths: 12, IndexName: "EQ", MonthlyCap: assumptions.Flat([]float64{0.02})}
	avg := capped
	avg.Name, avg.IndexMeasure = "AVG", assumptions.MeasureMonthlyAverage
	for _, c := range []struct {
		name    string
		levels  []float64
		toDate  []float64
		credits []float64 // CAP and SUM at projection month 5
	}{
		{"flat, 8% to date", flat, []float64{0.08, 0.015}, []float64{0.08, 0.015}},
		{"rising 10%, −10% to date", rising, []float64{-0.10, -0.05}, []float64{0, 6*(math.Pow(1.1, 1.0/6)-1) - 0.05}},
		{"none", flat, nil, []float64{0, 0}},
	} {
		b := fiaTestBasis(t, 0, 0, capped, sum)
		b.FixedIndexedAnnuity.IndexLevels = writeIndex(t, c.levels)
		mp := fiaPoint(c.name, 18, []string{"CAP", "SUM"}, []float64{1000, 1000})
		for i := range c.toDate {
			mp.FIA.ReturnsToDate = append(mp.FIA.ReturnsToDate, &c.toDate[i])
		}
		f := projectFIAPoint(t, b, mp, 36).Flows.FIA
		for k, want := range c.credits {
			s := f.Strategies[k]
			if !near(s.CreditedRate[5], want, 1e-12) || s.CreditedRate[17] != 0 {
				t.Errorf("%s: %s credited %v in month 5 (%v in month 17), want %v", c.name, s.Name, s.CreditedRate[5], s.CreditedRate[17], want)
			}
		}
		if c.name == "flat, 8% to date" && (!near(f.Strategies[0].TermReturn[5], 0.08, 1e-12) || !near(f.Strategies[1].TermReturn[5], 0.015, 1e-12)) {
			t.Errorf("term returns %v and %v, want the full term's: 0.08 and 0.015", f.Strategies[0].TermReturn[5], f.Strategies[1].TermReturn[5])
		}
		if c.name == "rising 10%, −10% to date" && !near(f.Strategies[0].TermReturn[5], 0.9*1.1-1, 1e-12) {
			t.Errorf("term return %v, want −1%%", f.Strategies[0].TermReturn[5])
		}
	}

	// Rejected: a strategy that reads no index or reads a specified return,
	// a monthly average, and a term with no months run.
	b := fiaTestBasis(t, 0, 0, capped, avg, fixedStrategy("FIX", 0.03), specifiedStrategy("SPEC", 12, 0.05),
		assumptions.FIAStrategy{Name: "STATIC", Method: assumptions.FIACap, TermMonths: 12, IndexReturns: assumptions.Flat([]float64{0.05}),
			Cap: assumptions.Flat([]float64{0.10}), Participation: assumptions.Flat([]float64{1}), Spread: assumptions.Flat([]float64{0})})
	b.FixedIndexedAnnuity.IndexLevels = writeIndex(t, flat)
	e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	x := 0.01
	for _, c := range []struct {
		strategy string
		dur      int
		want     string
	}{
		{"FIX", 18, "strategy_term_returns_to_date is given for FIX, a fixed strategy, which reads no index"},
		{"SPEC", 18, "strategy_term_returns_to_date is given for SPEC, a specified strategy, which reads no index"},
		{"STATIC", 18, "strategy_term_returns_to_date is given for STATIC, whose index return is specified by policy year"},
		{"AVG", 18, "strategy AVG: monthly_average does not take strategy_term_returns_to_date"},
		{"CAP", 24, "strategy_term_returns_to_date is given for CAP, but no months of its term have run"},
	} {
		mp := fiaPoint(c.strategy, c.dur, []string{c.strategy}, []float64{1000})
		mp.FIA.ReturnsToDate = []*float64{&x}
		if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want mention of %q", c.strategy, err, c.want)
		}
	}

	// Cells differing only in their returns to date do not merge.
	y := 0.02
	mps := []ModelPoint{fiaPoint("a", 18, []string{"CAP"}, []float64{1000}), fiaPoint("b", 18, []string{"CAP"}, []float64{2000}),
		fiaPoint("c", 18, []string{"CAP"}, []float64{3000})}
	mps[0].FIA.ReturnsToDate, mps[1].FIA.ReturnsToDate, mps[2].FIA.ReturnsToDate = []*float64{&x}, []*float64{&x}, []*float64{&y}
	if n := grouped(t, e, mps); n != 2 {
		t.Fatalf("%d model points, want 2", n)
	}
}

// The shared allocation checks: a record's allocation needs one
// non-negative share per strategy summing to 1, and a default by name maps
// onto the record's strategies in its order, ignoring names it does not
// hold and failing on a strategy it does not name.
func TestAllocationChecks(t *testing.T) {
	names := []string{"FIX", "CAP"}
	if err := checkAllocation("P1", names, nil); err != nil {
		t.Fatal(err)
	}
	if err := checkAllocation("P1", names, []float64{0.25, 0.75}); err != nil {
		t.Fatal(err)
	}
	for alloc, want := range map[*[]float64]string{
		{1}:           "P1: 1 strategy_premium_allocation shares for 2 strategies",
		{0.5, 0.6}:    "P1: strategy_premium_allocation sums to 1.1, not 1",
		{-0.5, 1.5}:   "strategy_premium_allocation for FIX",
		{0.5, 0.5, 0}: "P1: 3 strategy_premium_allocation shares for 2 strategies",
	} {
		if err := checkAllocation("P1", names, *alloc); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: got %v, want %q", *alloc, err, want)
		}
	}
	def := []assumptions.StrategyShare{{Name: "OTHER", Share: 0.2}, {Name: "CAP", Share: 0.5}, {Name: "FIX", Share: 0.3}}
	got, err := mapAllocation("P1", "fixed_indexed_annuity", names, def)
	if err != nil || len(got) != 2 || got[0] != 0.3 || got[1] != 0.5 {
		t.Fatalf("got %v, %v", got, err)
	}
	_, err = mapAllocation("P1", "fixed_indexed_annuity", []string{"FIX", "BIN"}, def)
	if err == nil || !strings.Contains(err.Error(), "P1: strategy BIN is not in fixed_indexed_annuity.default_premium_allocation") {
		t.Fatalf("got %v", err)
	}
}

// An FIA's premium allocation (SPEC_8 A2): a new single premium sale with
// strategy_premium_allocation 0.1|0.4|0.5 puts 10k, 40k and 50k of a 100k
// premium into its three strategies in month 1, to the cent; the record's
// allocation wins over the basis' default; the default applies to a record
// whose values are all 0 and gives none, and the values' shares to a record
// with values; a default that does not name one of the record's strategies,
// and an allocation of the wrong length or sum, are errors naming the
// record.
func TestFIAPremiumAllocation(t *testing.T) {
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0), specifiedStrategy("CAP", 12, 0.08), specifiedStrategy("TRIG", 12, 0.05))
	sale := func() ModelPoint {
		mp := fiaPoint("NEW", 0, []string{"FIX", "CAP", "TRIG"}, []float64{0, 0, 0})
		mp.PolicyCount, mp.ModalPremium = 1, 100000
		return mp
	}
	month1 := func(t *testing.T, mp ModelPoint, want ...float64) {
		t.Helper()
		r := projectFIAPoint(t, b, mp, 24)
		for i, s := range r.Flows.FIA.Strategies {
			if math.Abs(s.AV[0]-want[i]) >= 0.005 {
				t.Errorf("%s: month 1 value %v, want %v", s.Name, s.AV[0], want[i])
			}
		}
	}
	mp := sale()
	mp.FIA.PremiumAllocation = []float64{0.1, 0.4, 0.5}
	month1(t, mp, 10000, 40000, 50000)
	month1(t, sale(), 100000.0/3, 100000.0/3, 100000.0/3) // no allocation, no default: equal shares

	b.FixedIndexedAnnuity.DefaultPremiumAllocation = []assumptions.StrategyShare{{Name: "FIX", Share: 0.2}, {Name: "CAP", Share: 0.3}, {Name: "TRIG", Share: 0.5}}
	month1(t, mp, 10000, 40000, 50000) // the record's allocation wins
	month1(t, sale(), 20000, 30000, 50000)
	held := fiaPoint("HELD", 0, []string{"FIX", "CAP", "TRIG"}, []float64{0, 50000, 50000})
	held.PolicyCount, held.ModalPremium = 1, 100000 // a new sale needs a premium
	month1(t, held, 0, 100000, 100000)              // values given: their shares, not the default

	b.FixedIndexedAnnuity.DefaultPremiumAllocation = []assumptions.StrategyShare{{Name: "FIX", Share: 0.5}, {Name: "CAP", Share: 0.5}}
	if _, err := Project(sale(), b, Config{Product: ProductFIA, HorizonMonths: 24}); err == nil ||
		!strings.Contains(err.Error(), "NEW: strategy TRIG is not in fixed_indexed_annuity.default_premium_allocation (it names FIX, CAP)") {
		t.Errorf("default missing a strategy: %v", err)
	}
	if err := ptrTo(sale()).checkBasis(ProductFIA, b); err == nil || !strings.Contains(err.Error(), "NEW: strategy TRIG is not in") {
		t.Errorf("as read: %v", err)
	}
	for alloc, want := range map[*[]float64]string{
		{0.5, 0.5}:      "NEW: 2 strategy_premium_allocation shares for 3 strategies",
		{0.1, 0.4, 0.4}: "NEW: strategy_premium_allocation sums to 0.9",
	} {
		mp := sale()
		mp.FIA.PremiumAllocation = *alloc
		if _, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: 24}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v, want %q", *alloc, err, want)
		}
	}
}

// A new sale (issued on the valuation date) needs a premium, as on FDA
// (checkPremiumType); with one it projects.
func TestFIAZeroPremiumNewSale(t *testing.T) {
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0.04))
	mp := fiaPoint("NEW", 0, []string{"FIX"}, []float64{0})
	mp.ModalPremium = 0
	if _, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: 12}); err == nil ||
		!strings.Contains(err.Error(), "NEW: a new sale (a new business cell, or an undated record at duration 0) needs a modal_premium above 0") {
		t.Errorf("zero premium new sale: %v", err)
	}
	mp.ModalPremium = 1000
	if r := projectFIAPoint(t, b, mp, 12); r.Flows.Premiums[0] != 10000 {
		t.Errorf("new sale with a premium: premiums month 1 %v, want 10000", r.Flows.Premiums[0])
	}
}

// The fixed account guarantees 3% even when its declared rate is higher.
// At the start of month 1 the adjustment has exactly five years left.
func TestFIAMarketValueAdjustment(t *testing.T) {
	fixed := fixedStrategy("FIX", 0.06)
	fixed.Floor = 0.03
	otherFixed := fixedStrategy("OTHER", 0.03)
	otherFixed.Floor = 0.01
	b := fiaTestBasis(t, 0, 0.20, fixed, otherFixed, specifiedStrategy("INDEX", 12, 0.10))
	fia := b.FixedIndexedAnnuity
	fia.SurrenderCharge = assumptions.Flat([]float64{0.08, 0.08, 0.08, 0.08, 0.08, 0.08})
	fia.PartialWithdrawal = assumptions.Flat([]float64{0.12})
	fia.FreeWithdrawal = assumptions.Flat(0.10)
	fia.FreeWithdrawalPartialOnly = true
	// The policy has only the index strategy, but the contract has a fixed account.
	mp := fiaPoint("p", 12, []string{"INDEX"}, []float64{1000})
	without := projectFIAPoint(t, b, mp, 12)
	mva := assumptions.AVMarketValueAdjustment{PeriodMonths: 72, Market: scenarios.RateSource{Rate: 0.04, Scalar: 1}}
	fia.MVA = assumptions.Flat(&mva)
	with := projectFIAPoint(t, b, mp, 12)
	adjustment := math.Pow(1.03/1.04, 5) - 1
	openingDifference := mp.PolicyCount * mp.AccountValue.Value * adjustment
	if got := with.Summary.OpeningCashValue - without.Summary.OpeningCashValue; !near(got, openingDifference, 1e-9) {
		t.Fatalf("opening surrender difference %v, want %v", got, openingDifference)
	}
	// At the midpoint the full surrender reads the account value after the
	// withdrawal. The monthly 1% withdrawal exceeds its 10% / 12 allowance.
	adjustment = math.Pow(1.03/1.04, 5-0.5/12) - 1
	withdrawalDifference := 10 * (10 - 100.0/12) * adjustment
	if got := with.Flows.PartialWithdrawals[0] - without.Flows.PartialWithdrawals[0]; !near(got, withdrawalDifference, 1e-9) {
		t.Fatalf("withdrawal difference %v, want %v", got, withdrawalDifference)
	}
	surrenderers := 10 * (1 - math.Pow(0.80, 1.0/12))
	want := withdrawalDifference + surrenderers*990*adjustment
	if got := with.Flows.Surrenders[0] - without.Flows.Surrenders[0]; !near(got, want, 1e-9) || !near(with.Flows.MVA[0], want, 1e-9) {
		t.Fatalf("surrender and withdrawal difference %v, MVA %v, want %v", got, with.Flows.MVA[0], want)
	}
	mva.Market.Rate = 0.03
	equal := projectFIAPoint(t, b, mp, 12)
	if !sameFIAProjection(equal, without) {
		t.Fatal("equal market and reference rates changed the projection")
	}
}

func TestFIAMarketValueAdjustmentExemptsGuaranteedWithdrawals(t *testing.T) {
	fixed := fixedStrategy("FIX", 0.03)
	fixed.Floor = 0.03
	b := fiaTestBasis(t, 0, 0, fixed)
	fia := b.FixedIndexedAnnuity
	fia.GLWB = &assumptions.GLWB{Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
		ByPolicyYear: true, UtilisationByPolicyYear: assumptions.Flat([]float64{0}),
		WithdrawalPct: assumptions.Flat([]assumptions.Step{{At: 0, Value: 0.05}})}
	mp := fiaPoint("rider", 12, []string{"FIX"}, []float64{10000})
	base := 20000.0
	mp.AccountValue.GLWB.BenefitBase, mp.AccountValue.GLWB.WithdrawalsStarted = &base, true
	mva := assumptions.AVMarketValueAdjustment{PeriodMonths: 72, Market: scenarios.RateSource{Rate: 0.06, Scalar: 1}}
	for _, scheduled := range []float64{0, 0.12} {
		fia.PartialWithdrawal = assumptions.Flat([]float64{scheduled})
		fia.MVA = assumptions.Flat[*assumptions.AVMarketValueAdjustment](nil)
		without := projectFIAPoint(t, b, mp, 12).Flows
		fia.MVA = assumptions.Flat(&mva)
		with := projectFIAPoint(t, b, mp, 12).Flows
		guaranteed := mp.PolicyCount * base * 0.05 / 12
		discretionary := mp.PolicyCount * mp.AccountValue.Value * scheduled / 12
		factor := math.Pow(1.03/1.06, 5-0.5/12) - 1
		if got, want := with.PartialWithdrawals[0], guaranteed+discretionary*(1+factor); !near(got, want, 1e-9) {
			t.Errorf("scheduled %.2f: paid %.8f, want %.8f", scheduled, got, want)
		}
		if got := with.GLWB.Withdrawals[0]; !near(got, guaranteed, 1e-9) {
			t.Errorf("scheduled %.2f: rider withdrawal %.8f, want %.8f", scheduled, got, guaranteed)
		}
		if with.AccountValue[0] != without.AccountValue[0] {
			t.Errorf("scheduled %.2f: the MVA changed the account debit", scheduled)
		}
	}
}

// An explicit reference can be zero, even with no fixed account. Without
// an explicit reference or a fixed account, the adjustment is zero.
func TestFIAOptionalMVAReferenceRate(t *testing.T) {
	mva := assumptions.AVMarketValueAdjustment{PeriodMonths: 72, Market: scenarios.RateSource{Rate: 0.04, Scalar: 1}}
	b := fiaTestBasis(t, 0, 0, specifiedStrategy("INDEX", 12, 0.10))
	fia := b.FixedIndexedAnnuity
	mp := fiaPoint("p", 12, []string{"INDEX"}, []float64{1000})
	without := projectFIAPoint(t, b, mp, 12)
	fia.MVA = assumptions.Flat(&mva)
	blank := projectFIAPoint(t, b, mp, 12)
	if !sameFIAProjection(blank, without) {
		t.Fatal("the absence of a reference rate changed the projection")
	}
	zero := 0.0
	mva.ReferenceRate = &zero
	with := projectFIAPoint(t, b, mp, 12)
	if want := 10000 * math.Pow(1/1.04, 5); !near(with.Summary.OpeningCashValue, want, 1e-9) {
		t.Fatalf("opening cash value %v, want %v", with.Summary.OpeningCashValue, want)
	}
}

func sameFIAProjection(a, b Result) bool {
	return reflect.DeepEqual(floatColumns(&a.Flows), floatColumns(&b.Flows)) &&
		reflect.DeepEqual(a.Flows.FIA, b.Flows.FIA) && a.PV == b.PV &&
		a.Summary.OpeningCashValue == b.Summary.OpeningCashValue
}
