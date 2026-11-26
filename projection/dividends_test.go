package projection

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The participating identities: how a non-specialist checks the dividend
// mechanics. Each runs the frozen par fixture (testdata/
// liability_assumptions_wl_par.yaml, modelpoints_wl_par.csv).

func parBasis(t *testing.T) *assumptions.Basis {
	t.Helper()
	b, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parCells(t *testing.T) []ModelPoint {
	t.Helper()
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../testdata/modelpoints_wl_par.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, ProductWholeLife)
	if err != nil {
		t.Fatal(err)
	}
	return mps
}

func parEngine(t *testing.T, b *assumptions.Basis) *Engine {
	t.Helper()
	return parEngineFor(t, b, ProductWholeLife)
}

// parEngineFor is parEngine for a product: preneed for a record whose
// cover ends (a whole life record has no cover end).
func parEngineFor(t *testing.T, b *assumptions.Basis, product string) *Engine {
	t.Helper()
	e, err := NewEngine(b, Config{Product: product, HorizonMonths: 600, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	e.SetNonforfeitureBasis(risingNF{}) // cash values
	return e
}

func project(t *testing.T, e *Engine, mp ModelPoint) Result {
	t.Helper()
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func relNear(a, b, tol float64) bool { return math.Abs(a-b) <= tol*math.Max(1, math.Abs(b)) }

// pvAt discounts a column at the cash flow timing.
func pvAt(cf *CashFlows, col []float64) float64 {
	pv := 0.0
	for t, x := range col {
		pv += x * cf.Discount[t]
	}
	return pv
}

// withOption returns a cell with its dividend option, and no opening PUAs,
// accumulations or credit.
func withOption(mp ModelPoint, o DividendOption) ModelPoint {
	mp.Participating = ParTerms{DividendOption: o}
	return mp
}

// 1. A scale scalar of 0 gives the non-par basis' cash flows exactly, cell
// for cell.
func TestParScalarZeroIsNonPar(t *testing.T) {
	par := parBasis(t)
	par.Dividends.ScaleScalar = assumptions.Flat(0.0)
	nonpar, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ep, en := parEngine(t, par), parEngine(t, nonpar)
	for _, mp := range parCells(t) {
		for _, o := range []DividendOption{DividendCash, DividendPUA, DividendPremiumReduction, DividendAccumulate} {
			p := project(t, ep, withOption(mp, o))
			n := project(t, en, withOption(mp, ""))
			if p.Flows.Par == nil || n.Flows.Par != nil {
				t.Fatal("Par columns: want them on the par line only")
			}
			cols := func(c *CashFlows) [][]float64 {
				return [][]float64{c.InForce, c.Deaths, c.Lapses, c.Premiums, c.DeathBenefits, c.Surrenders, c.PartialWithdrawals,
					c.CashValue, c.CashValueInForce, c.Expenses, c.Commissions}
			}
			pc, nc := cols(&p.Flows), cols(&n.Flows)
			for i := range pc {
				for m := range pc[i] {
					if pc[i][m] != nc[i][m] {
						t.Fatalf("%s %s: column %d month %d: par %v, non-par %v", mp.ID, o, i, m+1, pc[i][m], nc[i][m])
					}
				}
			}
			for m := range p.Flows.InForce {
				if p.Flows.Net(m) != n.Flows.Net(m) || p.Flows.PVNet(m) != n.Flows.PVNet(m) {
					t.Fatalf("%s %s: net cash flow month %d differs", mp.ID, o, m+1)
				}
			}
			if p.PV != n.PV || p.Summary.OpeningCashValue != n.Summary.OpeningCashValue || p.Summary.PVDividendsPaid != 0 {
				t.Errorf("%s %s: PVs %+v, want %+v", mp.ID, o, p.PV, n.PV)
			}
		}
	}
}

// 2. Cash option: the PV of dividends paid is the PV of those declared.
func TestParCashPaysTheDeclaredDividends(t *testing.T) {
	e := parEngine(t, parBasis(t))
	for _, mp := range parCells(t) {
		r := project(t, e, withOption(mp, DividendCash))
		p := r.Flows.Par
		declared := pvAt(&r.Flows, p.Dividends)
		if declared <= 0 && mp.PlanCode != "PAR0" {
			t.Errorf("%s: no dividends declared", mp.ID)
		}
		if !relNear(r.Summary.PVDividendsPaid, declared, 1e-12) || !relNear(r.PV.CashDividends, declared, 1e-12) {
			t.Errorf("%s: PV paid %v, cash %v, declared %v", mp.ID, r.Summary.PVDividendsPaid, r.PV.CashDividends, declared)
		}
	}
}

// 3. Accumulate at the discount rate with no withdrawals: the PV of the
// accumulation payouts and cash dividends (a dividend declared at a
// maturity is paid in cash), and of the balance left at the horizon,
// equals the opening balance plus the PV of the dividends declared.
func TestParAccumulationAtTheDiscountRate(t *testing.T) {
	b := parBasis(t)
	b.Dividends.AccumulationRate = assumptions.Flat(assumptions.FlooredRate{Source: scenarios.RateSource{Rate: b.DiscountRate, Scalar: 1}})
	b.Dividends.AccumulationWithdrawal = assumptions.Flat([]float64{})
	e := parEngine(t, b)
	for _, mp := range parCells(t) {
		mp = withOption(mp, DividendAccumulate)
		mp.Participating.DividendAccumulations = 1234.5
		r := project(t, e, mp)
		p, n := r.Flows.Par, len(r.Flows.InForce)
		closing := p.Accumulations[n-1] * math.Pow(1+b.DiscountRate, -float64(n)/12)
		paid := pvAt(&r.Flows, p.AccumulationPayouts) + pvAt(&r.Flows, p.DividendsCash)
		lhs := paid + closing
		rhs := mp.PolicyCount*1234.5 + pvAt(&r.Flows, p.Dividends)
		if !relNear(lhs, rhs, 1e-10) {
			t.Errorf("%s: PV payouts + closing balance %v, opening + PV declared %v", mp.ID, lhs, rhs)
		}
		if !relNear(r.Summary.PVDividendsPaid, paid, 1e-12) {
			t.Errorf("%s: PV dividends paid %v", mp.ID, r.Summary.PVDividendsPaid)
		}
	}
}

// 4. PUAs with the cash value table the purchase table: at each
// anniversary the PUA cash value per policy jumps, beyond the change in its
// rate with age, by the dividend; and a policy's PUA face never falls.
func TestParPUACashValueBoughtIsTheDividend(t *testing.T) {
	b := parBasis(t)
	b.Dividends.PUACashValueRate = assumptions.Varying[*assumptions.AgeRates]{}
	e := parEngine(t, b)
	purchase := b.Dividends.PUAPurchaseRate.Values()[0]
	rate := func(age int) float64 {
		r, err := purchase.Rate(age)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, mp := range parCells(t) {
		r := project(t, e, withOption(mp, DividendPUA))
		p, c, dur0 := r.Flows.Par, &r.Flows, r.ModelPoint.DurationMonths
		// The PUA cash value per 1 s months from issue: interpolated within
		// the policy year.
		cvAt := func(s int) float64 {
			x, f := mp.IssueAge+s/12, float64(s%12)/12
			if f == 0 {
				return rate(x)
			}
			return (1-f)*rate(x) + f*rate(x+1)
		}
		perPolicy, jumps := 0.0, 0
		for m := range c.InForce[:len(c.InForce)-1] {
			s := dur0 + m + 1
			if s%12 == 0 && p.Dividends[m] > 0 && c.Expiries[m] == 0 { // at expiry the PUAs bought are paid out
				// The PUA cash value per policy before the dividend, at the
				// month-end rate.
				before := p.PUAFace[0] / c.InForce[0] * cvAt(s)
				if m > 0 {
					before = p.PUACashValue[m-1] / cvAt(s-1) * cvAt(s)
				}
				jump := p.PUACashValue[m] - before
				if survivors := c.InForce[m+1]; !relNear(survivors*jump, p.Dividends[m], 1e-10) {
					t.Errorf("%s month %d: PUA cash value bought %v, dividend %v", mp.ID, m+1, survivors*jump, p.Dividends[m])
				}
				jumps++
			}
			if p.PUACashValue[m] > 0 {
				face := p.PUACashValue[m] / cvAt(s)
				if face < perPolicy*(1-1e-12) {
					t.Errorf("%s month %d: PUA face per policy fell from %v to %v", mp.ID, m+1, perPolicy, face)
				}
				perPolicy = face
			}
		}
		if mp.PlanCode != "PAR0" && jumps == 0 {
			t.Errorf("%s: no PUAs bought", mp.ID)
		}
	}
}

// 5. Premium reduction with each dividend below the next year's premiums:
// PV net premiums + PV premium reductions = PV gross premiums, nothing is
// paid in cash, and commissions and expenses stay on the gross premium.
func TestParPremiumReductionNetsPremiums(t *testing.T) {
	nonpar, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ep, en := parEngine(t, parBasis(t)), parEngine(t, nonpar)
	tested := 0
	for _, mp := range parCells(t) {
		p := project(t, ep, withOption(mp, DividendPremiumReduction))
		// Annual premiums paid through the horizon, each above the dividend.
		if mp.PremiumMode != Annual || mp.PayYears*12 < p.ModelPoint.DurationMonths+600 || mp.PlanCode == "PAR0" {
			continue
		}
		tested++
		n := project(t, en, withOption(mp, ""))
		red := pvAt(&p.Flows, p.Flows.Par.PremiumReductions)
		if red <= 0 || !relNear(p.PV.Premiums+red, n.PV.Premiums, 1e-12) {
			t.Errorf("%s: PV net %v + PV reductions %v, PV gross %v", mp.ID, p.PV.Premiums, red, n.PV.Premiums)
		}
		for m := range p.Flows.InForce {
			if p.Flows.Par.DividendsCash[m] != 0 || p.Flows.Commissions[m] != n.Flows.Commissions[m] || p.Flows.Expenses[m] != n.Flows.Expenses[m] {
				t.Fatalf("%s month %d: cash %v, commissions %v (gross %v)", mp.ID, m+1, p.Flows.Par.DividendsCash[m], p.Flows.Commissions[m], n.Flows.Commissions[m])
			}
		}
	}
	if tested == 0 {
		t.Fatal("no cell tested")
	}
}

// Under lapse.on_due_date: before_premium the premium credit is released
// against the payers' premiums only: PV net premiums + PV premium reductions
// is still PV gross premiums (the payers'), and no month's net premium is
// negative.
func TestParPremiumReductionOnPayers(t *testing.T) {
	nonpar, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	par := parBasis(t)
	par.LapseBeforePremium, nonpar.LapseBeforePremium = true, true
	ep, en := parEngine(t, par), parEngine(t, nonpar)
	tested := 0
	for _, mp := range parCells(t) {
		if mp.Participating.DividendOption != DividendPremiumReduction {
			continue
		}
		tested++
		p, n := project(t, ep, mp), project(t, en, withOption(mp, ""))
		red := pvAt(&p.Flows, p.Flows.Par.PremiumReductions)
		if red <= 0 || !relNear(p.PV.Premiums+red, n.PV.Premiums, 1e-12) {
			t.Errorf("%s: PV net %v + PV reductions %v, PV gross %v", mp.ID, p.PV.Premiums, red, n.PV.Premiums)
		}
		for m, x := range p.Flows.Premiums {
			if x < -1e-9 {
				t.Fatalf("%s month %d: net premiums %v", mp.ID, m+1, x)
			}
		}
	}
	if tested == 0 {
		t.Fatal("no cell tested")
	}
}

// 6. Total death benefit = base death benefit + PUA face, every month.
func TestParDeathBenefitIncludesPUAFace(t *testing.T) {
	b := parBasis(t)
	b.Dividends.TerminalDividend = assumptions.Flat([]float64{})
	nonpar, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ep, en := parEngine(t, b), parEngine(t, nonpar)
	for _, mp := range parCells(t) {
		mp = withOption(mp, DividendPUA)
		mp.Participating.PUAFace = 2000
		p := project(t, ep, mp)
		mp.Participating = ParTerms{}
		n := project(t, en, mp)
		for m := range p.Flows.InForce {
			pua := p.Flows.Par.PUAFace[m] * p.Flows.QxMonthly[m]
			if !relNear(p.Flows.DeathBenefits[m], n.Flows.DeathBenefits[m]+pua, 1e-12) || !relNear(p.Flows.Par.PUADeathBenefits[m], pua, 1e-12) {
				t.Fatalf("%s month %d: death benefits %v, base %v + PUA %v", mp.ID, m+1, p.Flows.DeathBenefits[m], n.Flows.DeathBenefits[m], pua)
			}
		}
	}
}

// A dividend scale that stops before the projection does is an error, not
// a zero dividend.
func TestParScaleOutsideTheTable(t *testing.T) {
	b := parBasis(t)
	e := parEngine(t, b)
	mp := parCells(t)[0]
	mp.IssueAge = 17
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "no issue age 17") {
		t.Errorf("issue age 17: %v", err)
	}
	e, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 1200, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Project(parCells(t)[0]); err == nil || !strings.Contains(err.Error(), "no policy year") {
		t.Errorf("100 years: %v", err)
	}
}

// Par fields need a line with a dividends block, and a dividends block a
// whole_life or preneed line.
func TestParNeedsADividendsBlock(t *testing.T) {
	nonpar, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := parCells(t)[0]
	if _, err := parEngine(t, nonpar).Project(mp); err == nil || !strings.Contains(err.Error(), "need a line with a dividends block") {
		t.Errorf("par record on a non-par line: %v", err)
	}
	if err := CheckBasis(ProductTerm, parBasis(t)); err == nil || !strings.Contains(err.Error(), "does not use the dividends block") {
		t.Errorf("term with dividends: %v", err)
	}
	for _, p := range []string{ProductWholeLife, ProductPreneed} {
		if err := CheckBasis(p, parBasis(t)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	mp.Participating = ParTerms{PUAFace: 10}
	if err := mp.CheckProduct(ProductTerm); err == nil || !strings.Contains(err.Error(), "pua_face") {
		t.Errorf("term with pua_face: %v", err)
	}
}

// The cash_value reserve sees the PUA cash value and accumulations, at the
// valuation date and every month-end.
func TestParCashValueIncludesPUAsAndAccumulations(t *testing.T) {
	b := parBasis(t)
	nonpar, err := assumptions.LoadBasis("../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mp := withOption(parCells(t)[0], DividendAccumulate)
	mp.Participating.PUAFace, mp.Participating.DividendAccumulations = 3000, 500
	p := project(t, parEngine(t, b), mp)
	mp.Participating = ParTerms{}
	n := project(t, parEngine(t, nonpar), mp)
	// The PUA cash value rate at the valuation date, interpolated within
	// the policy year.
	rates, dur := b.Dividends.PUACashValueRate.Values()[0], p.ModelPoint.DurationMonths
	lo, _ := rates.Rate(mp.IssueAge + dur/12)
	hi, _ := rates.Rate(mp.IssueAge + dur/12 + 1)
	f := float64(dur%12) / 12
	cv := (1-f)*lo + f*hi
	want := n.Summary.OpeningCashValue + mp.PolicyCount*(3000*cv+500)
	if !relNear(p.Summary.OpeningCashValue, want, 1e-12) {
		t.Errorf("opening cash value %v, want %v", p.Summary.OpeningCashValue, want)
	}
	for m := range p.Flows.InForce {
		if p.Flows.CashValueInForce[m] <= n.Flows.CashValueInForce[m] {
			t.Fatalf("month %d: cash value in force %v, non-par %v", m+1, p.Flows.CashValueInForce[m], n.Flows.CashValueInForce[m])
		}
	}
}

// dividends.option is every policy's option: a line whose block says
// option o projects each record as if the record said o (its pua_face,
// accumulations and credit kept), whatever the record's own option.
func TestParProductOptionOverridesRecord(t *testing.T) {
	inforce := parEngine(t, parBasis(t))
	for _, o := range []DividendOption{DividendCash, DividendPUA, DividendPremiumReduction, DividendAccumulate} {
		b := parBasis(t)
		b.Dividends.Option = string(o)
		e := parEngine(t, b)
		for _, mp := range parCells(t) {
			want := mp
			want.Participating.DividendOption = o
			got, exp := project(t, e, mp), project(t, inforce, want)
			sameParResult(t, fmt.Sprintf("%s, option %s", mp.ID, o), got, exp)
			if got.ModelPoint.Participating.DividendOption != o {
				t.Errorf("%s: summary option %q, want %q", mp.ID, got.ModelPoint.Participating.DividendOption, o)
			}
		}
	}
}

// sameParResult fails unless two projections' columns, dividend columns,
// PVs, summaries and model points are equal.
func sameParResult(t *testing.T, what string, got, want Result) {
	t.Helper()
	sameProjection(t, what, got, want)
	sameParFlows(t, what, got, want)
	if !reflect.DeepEqual(got.Summary, want.Summary) || !reflect.DeepEqual(got.ModelPoint, want.ModelPoint) {
		t.Errorf("%s: summaries or model points differ", what)
	}
}

// option inforce reads each record's option, as with no option.
func TestParOptionInforceReadsTheRecord(t *testing.T) {
	b := parBasis(t)
	b.Dividends.Option = assumptions.DividendOptionInforce
	e, none := parEngine(t, b), parEngine(t, parBasis(t))
	for _, mp := range parCells(t) {
		sameParResult(t, mp.ID+", option inforce", project(t, e, mp), project(t, none, mp))
	}
}

// With a product option the layout does not read the records'
// dividend_option (InforceLayout.ForBasis): a code no option names reads.
func TestParProductOptionLayoutSkipsTheRecord(t *testing.T) {
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_par.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b := parBasis(t)
	if l.ForBasis(b) != l {
		t.Error("option inforce: want the layout as loaded")
	}
	b.Dividends.Option = "cash"
	csv := "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,dividend_option,pua_face,dividend_accumulations,premium_credit\n" +
		"P1,PARWL,M,40,2016-03-01,100000,0.00,50,annual,60,2100.00,N,,,N,,,,standard,nonsmoker,par,BONDS,,,\n"
	if _, err := ReadInforce(strings.NewReader(csv), l, ProductWholeLife); err == nil {
		t.Fatal("the layout as loaded: want the unknown option refused")
	}
	mps, err := ReadInforce(strings.NewReader(csv), l.ForBasis(b), ProductWholeLife)
	if err != nil {
		t.Fatal(err)
	}
	if len(mps) != 1 || mps[0].Participating.DividendOption != "" {
		t.Errorf("records %+v, want one with no option read", mps)
	}
}
