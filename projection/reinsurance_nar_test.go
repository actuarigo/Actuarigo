package projection

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// endingNF is a nonforfeiture basis whose cash value per policy rises 10 a
// month and is 0 from the month-end cover ends (index end: the end of
// month end−1), as a level term cell's.
type endingNF struct{ end int }

func (endingNF) Label() ReserveLabel { return ReserveLabel{Product: "test"} }
func (f endingNF) PolicyValues(mp *ModelPoint, s *NonforfeitureSchedule) error {
	for i := range s.CashValue {
		s.CashValue[i] = 0
		if i < f.end {
			s.CashValue[i] = 10 * float64(i)
		}
	}
	return nil
}

// writeTreaties writes a treaty file and returns its path.
func writeTreaties(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "re.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// yrtTablePath is the test YRT rate table's absolute path.
func yrtTablePath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../testdata/yrt_rates_made_up.csv")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// quotaYRT is a YRT quota share of the NAR.
func quotaYRT(t *testing.T, share float64, nar reinsurance.NARBasis) *reinsurance.Treaty {
	y := yrt(t, "y", 0, nar, 0)
	y.ExcessOfRetention, y.QuotaShare = nil, assumptions.Flat(share)
	return y
}

// The YRT net amount at risk less the cash value deducts the cash value at
// the start of the month, the end of the month before's (the valuation
// date's in month 1), on every month. In a term cell's last month the
// month-end cash value is 0 but the one at its start is not: the NAR is
// the face less it, not the face.
func TestNARCashValueStartOfMonth(t *testing.T) {
	const months = 24
	e := treatyEngine(t, wlBasis(t), ProductTerm, months+6, quotaYRT(t, 0.75, reinsurance.NARLessCashValue))
	e.SetNonforfeitureBasis(endingNF{end: months - 6}) // cover ends at the end of month 24 from issue, month 18 of the projection
	mp := wlPoint()
	mp.Traditional.CoverageYears, mp.PayYears = 2, 2
	r := project(t, e, mp)
	f, c := r.Flows, r.Flows.Ceded[0]
	last := -1
	for m := range f.InForce {
		if f.InForce[m] == 0 {
			break
		}
		last = m
		bom := r.Summary.OpeningCashValue / mp.PolicyCount
		if m > 0 {
			bom = f.CashValue[m-1]
		}
		if f.CashValueBOM[m] != bom {
			t.Fatalf("month %d: cash value at the start %v, want the month before's %v", m+1, f.CashValueBOM[m], bom)
		}
		if want := f.InForce[m] * 0.75 * (f.DeathBenefit[m] - bom); !relNear(c.NAR[m], want, 1e-9) {
			t.Fatalf("month %d: NAR %v, want %v", m+1, c.NAR[m], want)
		}
	}
	// The last month of cover: 0 at its end, 170 at its start.
	if last != months-6-1 || f.CashValue[last] != 0 || f.CashValueBOM[last] != 170 {
		t.Fatalf("last month %d: cash value %v at the end, %v at the start", last+1, f.CashValue[last], f.CashValueBOM[last])
	}
	if want := 0.75 * (mp.Face - 170); !relNear(c.NAR[last]/f.InForce[last], want, 1e-9) {
		t.Errorf("last month: ceded NAR per policy %v, want %v (not 0.75 × the face, %v)", c.NAR[last]/f.InForce[last], want, 0.75*mp.Face)
	}
}

// An account value contract's cash value at the start of the month is the
// opening one in month 1, then the cash value at the month-end before (as
// the cash value in force reads it), before the month's premium.
func TestCashValueBOMAccountValue(t *testing.T) {
	e := treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 36, quotaYRT(t, 0.5, reinsurance.NARLessCashValue))
	mp := ulPoint(24, 8000)
	r := project(t, e, mp)
	f, c := r.Flows, r.Flows.Ceded[0]
	if want := r.Summary.OpeningCashValue / mp.PolicyCount; f.CashValueBOM[0] != want || want == f.CashValue[0] {
		t.Fatalf("month 1: cash value at the start %v, want the opening %v (at τ %v)", f.CashValueBOM[0], want, f.CashValue[0])
	}
	for m := 1; m < 36; m++ {
		if f.CashValueBOM[m] != f.CashValueEOM[m-1] || f.CashValueBOM[m] == f.CashValue[m] {
			t.Fatalf("month %d: cash value at the start %v, at the month-end before %v (at τ %v)", m+1, f.CashValueBOM[m], f.CashValueEOM[m-1], f.CashValue[m])
		}
	}
	for m := range f.InForce {
		if want := f.InForce[m] * 0.5 * math.Max(0, f.DeathBenefit[m]-f.CashValueBOM[m]); !relNear(c.NAR[m], want, 1e-9) {
			t.Fatalf("month %d: NAR %v, want %v", m+1, c.NAR[m], want)
		}
	}
}

// A participating policy's NAR compares like with like: the death benefit
// with the PUA face (no accumulations, no terminal or post-mortem
// dividends) less the cash value with the PUA cash value (no
// accumulations). Per policy at the start
// of the month: PUA face = PUAFace / in force, and the base and PUA cash
// value = the month before's cash value less its accumulations per policy.
func TestNARParScope(t *testing.T) {
	b := parBasis(t)
	e := parEngine(t, b)
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{quotaYRT(t, 0.5, reinsurance.NARLessCashValue)}, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	checked, withAcc := 0, 0
	var cells []ModelPoint
	for _, mp := range parCells(t) {
		acc := mp
		acc.Participating.DividendOption = DividendAccumulate
		cells = append(cells, mp, acc)
	}
	for _, mp := range cells {
		r := project(t, e, mp)
		f, p, c := r.Flows, r.Flows.Par, r.Flows.Ceded[0]
		for m := 1; m < len(f.InForce) && f.InForce[m] > 0; m++ {
			if !relNear(f.Deaths[m]*p.DeathBenefitPerPolicy[m], p.PUADeathBenefits[m], 1e-9) {
				t.Fatalf("%s month %d: deaths × PUA face %v, PUA death benefits %v", mp.ID, m+1, f.Deaths[m]*p.DeathBenefitPerPolicy[m], p.PUADeathBenefits[m])
			}
			acc := p.Accumulations[m-1] / f.InForce[m] // per policy at the start
			cv := f.CashValue[m-1] - acc
			db := f.DeathBenefit[m] + p.PUAFace[m]/f.InForce[m]
			if !relNear(f.CashValueBOM[m], cv, 1e-9) || !relNear(c.NAR[m], f.InForce[m]*0.5*math.Max(0, db-cv), 1e-9) {
				t.Fatalf("%s month %d: cash value at the start %v (want %v), NAR %v (want %v)", mp.ID, m+1, f.CashValueBOM[m], cv,
					c.NAR[m], f.InForce[m]*0.5*math.Max(0, db-cv))
			}
			checked++
			if acc > 0 {
				withAcc++
			}
		}
	}
	if checked < 100 || withAcc == 0 {
		t.Fatalf("%d months checked, %d with accumulations", checked, withAcc)
	}
}

// A reversionary bonus policy's NAR adds the attached bonus (graded as it
// is paid) and the interim bonus to the death benefit: per original policy
// dying, what PUADeathBenefits and InterimBonuses pay.
func TestNARBonusScope(t *testing.T) {
	b := endowBasis(t, "bonus_endowment_uk.yaml")
	e := engineFor(t, b, ProductEndowment)
	checked, interim := 0, 0
	for _, mp := range bonusCells(t, "modelpoints_bonus_endowment.csv", ProductEndowment) {
		f := project(t, e, mp).Flows
		p := f.Par
		for m := 0; m < len(f.InForce) && f.InForce[m] > 0; m++ {
			if f.Deaths[m] == 0 {
				continue
			}
			if want := p.PUADeathBenefits[m] + p.InterimBonuses[m]; !relNear(f.Deaths[m]*p.DeathBenefitPerPolicy[m], want, 1e-12) {
				t.Fatalf("%s month %d: deaths × %v, want %v", mp.ID, m+1, p.DeathBenefitPerPolicy[m], want)
			}
			checked++
			if p.InterimBonuses[m] > 0 {
				interim++
			}
		}
	}
	if checked < 100 || interim == 0 {
		t.Fatalf("%d months checked, %d with an interim bonus", checked, interim)
	}
}

// negativeReserves is a reserve basis of −100 per policy in force: a
// pv_cash_flows reserve when future premiums exceed future outgo.
type negativeReserves struct{}

func (negativeReserves) Name() string { return "negative" }
func (negativeReserves) PolicyReserves(s *Summary, cf *CashFlows) (float64, error) {
	for t := range cf.InForce {
		cf.Reserves[t] = -100 * (cf.InForce[t] - cf.Deaths[t] - cf.Lapses[t] - cf.Expiries[t])
	}
	return -100 * s.ModelPoint.PolicyCount, nil
}

// Under death_benefit_less_reserve a negative reserve deducts nothing: the
// ceded NAR never exceeds the death benefit.
func TestNARLessReserveFloored(t *testing.T) {
	y := yrt(t, "y", 50000, reinsurance.NARLessReserve, 0)
	y.RetentionBasis, y.RetentionBasisSet = reinsurance.RetentionConstant, true
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, y)
	e.SetReserveBasis(negativeReserves{})
	r := project(t, e, wlPoint())
	f, c := r.Flows, r.Flows.Ceded[0]
	for m := 0; m < 24; m++ {
		if want := f.InForce[m] * (f.DeathBenefit[m] - 50000); !relNear(c.NAR[m], want, 1e-9) {
			t.Fatalf("month %d: NAR %v, want %v (the death benefit less the retention)", m+1, c.NAR[m], want)
		}
	}
}

// The retention defaults: a YRT excess of retention with no retention_basis
// is held constant on a face that varies (it stops ceding once the face is
// below the retention) and kept proportional on a level face; an explicit
// proportional keeps its share fixed at the start.
func TestRetentionDefaultOnAFaceThatVaries(t *testing.T) {
	const R = 100000
	mp := wlPoint() // 200,000, falling to 160,000, 120,000 and 80,000
	mp.DurationMonths = 0
	mp.Traditional.FacePattern = &FacePattern{ByPolicyYear: assumptions.RepeatingVector{1, 0.8, 0.6, 0.4}}
	f := project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 48, yrt(t, "y", R, reinsurance.NARDeathBenefit, 0)), mp).Flows
	for m := 0; m < 48; m++ {
		want := math.Max(0, f.DeathBenefit[m]-R)
		if !relNear(f.Ceded[0].NAR[m], f.InForce[m]*want, 1e-9) {
			t.Fatalf("month %d: face %v, NAR %v, want %v", m+1, f.DeathBenefit[m], f.Ceded[0].NAR[m], f.InForce[m]*want)
		}
	}
	if f.Ceded[0].NAR[47] != 0 || f.Ceded[0].YRTPremiums[47] != 0 {
		t.Errorf("face 80,000 under the retention: NAR %v, premium %v", f.Ceded[0].NAR[47], f.Ceded[0].YRTPremiums[47])
	}
	// proportional, given: (200,000 − R) / 200,000 of the face, in every year.
	y := yrt(t, "y", R, reinsurance.NARDeathBenefit, 0)
	y.RetentionBasis, y.RetentionBasisSet = reinsurance.RetentionProportional, true
	f = project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 48, y), mp).Flows
	if !relNear(f.Ceded[0].NAR[47], f.InForce[47]*0.5*f.DeathBenefit[47], 1e-9) {
		t.Errorf("proportional: NAR %v at face %v", f.Ceded[0].NAR[47], f.DeathBenefit[47])
	}
	// A level face keeps the proportional default (the share of the face).
	f = project(t, treatyEngine(t, wlBasis(t), ProductWholeLife, 12, yrt(t, "y", R, reinsurance.NARDeathBenefit, 0)), wlPoint()).Flows
	if f.Ceded[0].Share[0] != 0.5 {
		t.Errorf("level face: share %v, want 0.5", f.Ceded[0].Share[0])
	}
}

// The review's T2 case: YRT over a retention of 200,000 on the NAR a 40%
// coinsurance leaves, 500,000 face, no retention_basis given: the cedant
// keeps the retention (500,000 × 0.6 − 100,000 YRT), not 120,000 (the
// proportional share, (500,000 − 200,000) / 500,000 of its 300,000). The
// default is set when the file loads.
func TestRetentionDefaultBesideCoinsurance(t *testing.T) {
	ts, err := reinsurance.Load(writeTreaties(t, "treaties:\n"+
		"  - {name: c, form: coinsurance, quota_share: 0.4, allowance_pct_of_premium_by_policy_year: []}\n"+
		"  - {name: y, form: yrt, excess_of_retention: 200000, applies_to_retained: true, rates: {table: "+yrtTablePath(t)+", scalar: 1}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 12, ts.Treaties...)
	mp := wlPoint()
	mp.Face = 500000
	f := project(t, e, mp).Flows
	for m := 0; m < 12; m++ {
		yrtNAR := f.Ceded[1].NAR[m] / f.InForce[m]
		kept := f.DeathBenefit[m] - 0.4*f.DeathBenefit[m] - yrtNAR
		if !relNear(yrtNAR, 100000, 1e-9) || !relNear(kept, 200000, 1e-9) {
			t.Fatalf("month %d: YRT NAR %v, kept %v", m+1, yrtNAR, kept)
		}
	}
}

// netOfLoanReserves is a reserve basis that values the policy loans, as
// pv_cash_flows does: 100 per policy in force at the month-end less the
// loan balance, so negative once the balance passes 100.
type netOfLoanReserves struct{}

func (netOfLoanReserves) Name() string      { return "net of loans" }
func (netOfLoanReserves) ValuesLoans() bool { return true }
func (netOfLoanReserves) PolicyReserves(s *Summary, cf *CashFlows) (float64, error) {
	for t := range cf.InForce {
		cf.Reserves[t] = 100*(cf.InForce[t]-cf.Deaths[t]-cf.Lapses[t]-cf.Expiries[t]) - cf.Loans.BalanceEOM[t]
	}
	return 100*s.ModelPoint.PolicyCount - cf.Loans.OpeningBalance, nil
}

// On a line whose reserve values the policy loans (net of them), the
// coinsurance reserve credit is the share of the PV, at the line's discount
// rate and the cash flow timing, of the gross flows it cedes (benefits less
// premiums), as the benefits it cedes are gross of the loan: not the
// reserve method's value, here one that goes negative with the loan.
func TestCoinsuranceCreditGrossOfLoans(t *testing.T) {
	e := tradLoanEngine(t, 60, []float64{0, 0.1}, 0.06, 0.9)
	e.SetReserveBasis(netOfLoanReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("c", 0.4)}, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	mp := multiPay()
	mp.PolicyCount, mp.DurationMonths, mp.Loans.Balance = 100, 12, 50
	r := projectTrad(t, e, mp)
	f, c := r.Flows, r.Flows.Ceded[0]
	if !f.Loans.InReserve {
		t.Fatal("the reserve does not value the loans")
	}
	v := math.Pow(1.05, -1.0/12) // tradLoanEngine's discount rate
	negative, pv := 0, 0.0       // pv at the end of month m: the gross flows ceded from month m+1 on
	for m := len(f.InForce) - 1; m >= 0; m-- {
		if !relNear(c.ReserveEOM[m], 0.4*pv, 1e-9) {
			t.Fatalf("month %d: ceded reserve %v, want 0.4 × %v", m+1, c.ReserveEOM[m], pv)
		}
		pv = (f.DeathBenefits[m]+f.Surrenders[m]-f.Premiums[m])*math.Sqrt(v) + v*pv
		if !relNear(c.ReserveBOM[m], 0.4*pv, 1e-9) {
			t.Fatalf("month %d: ceded reserve at the start %v, want 0.4 × %v", m+1, c.ReserveBOM[m], pv)
		}
		if f.Reserves[m] < 0 {
			negative++
		}
	}
	if negative == 0 {
		t.Fatal("the reserve net of the loans is never negative, so the test tests nothing")
	}
}

// A modco rate on a tenor reads the projection's interest rate scenarios on
// a line no block of which reads them (here whole life): the line then
// reads the scenarios, and each scenario moves the modco adjustment.
func TestModcoTenorOnAnyLine(t *testing.T) {
	rates, err := scenarios.LoadInterestRates("../testdata/interest_scenarios_3.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b := wlBasis(t)
	src := scenarios.RateSource{Tenor: "10y", Scalar: 1}
	if r, _ := b.InterestScenarios(); r != nil {
		t.Fatal("the whole life basis reads scenarios of its own")
	}
	e, _ := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24})
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{modco("m", 0.5, src)}, SourceFile: "re.yaml"}); err == nil ||
		!strings.Contains(err.Error(), "treaty m") || !strings.Contains(err.Error(), "projection.scenarios.interest") {
		t.Fatalf("no projection scenarios: %v", err)
	}
	b.ProjectionInterestRates = &rates
	e, _ = NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24})
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{modco("m", 0.5, src)}, SourceFile: "re.yaml"}); err != nil {
		t.Fatal(err)
	}
	if !e.UsesScenarios() || e.Scenarios() != 3 || e.Scenario() != 1 || e.ScenarioFile() != rates.LayoutFile {
		t.Fatalf("uses %v, %d scenarios, scenario %d, file %s", e.UsesScenarios(), e.Scenarios(), e.Scenario(), e.ScenarioFile())
	}
	adjustment := map[int]float64{}
	for _, n := range []int{1, 2, 3} {
		if err := e.SetScenario(n); err != nil {
			t.Fatal(err)
		}
		adjustment[n] = project(t, e, wlPoint()).Flows.Ceded[0].ModcoAdjustment[20]
	}
	if adjustment[1] == adjustment[2] || adjustment[2] == adjustment[3] {
		t.Errorf("the modco adjustment does not move with the scenario: %v", adjustment)
	}
	// Without a modco rate on a tenor the line reads no scenarios.
	e, _ = NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 24})
	if e.UsesScenarios() {
		t.Error("a line with no treaty reads the projection's scenarios")
	}
}
