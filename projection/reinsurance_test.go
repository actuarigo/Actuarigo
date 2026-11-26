package projection

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// testReserves is a reserve basis for the tests: 100 per policy in force at
// each month-end (and at the valuation date).
type testReserves struct{}

func (testReserves) Name() string { return "test" }
func (testReserves) PolicyReserves(s *Summary, cf *CashFlows) (float64, error) {
	for t := range cf.InForce {
		cf.Reserves[t] = 100 * (cf.InForce[t] - cf.Deaths[t] - cf.Lapses[t] - cf.Expiries[t])
	}
	return 100 * s.ModelPoint.PolicyCount, nil
}

func coinsurance(name string, share float64, allowance ...float64) *reinsurance.Treaty {
	return &reinsurance.Treaty{Name: name, Form: reinsurance.Coinsurance, QuotaShare: assumptions.Flat(share), Allowance: assumptions.Flat(allowance)}
}

func modco(name string, share float64, rate scenarios.RateSource) *reinsurance.Treaty {
	return &reinsurance.Treaty{Name: name, Form: reinsurance.Modco, QuotaShare: assumptions.Flat(share), Allowance: assumptions.Flat([]float64{}), ModcoRate: rate}
}

// yrtRateTable is a table of YRT rates per 1,000: 2 in policy year 1, 3 in
// year 2, 4 after, at every issue age.
func yrtRateTable(t *testing.T) *assumptions.SelectUltimateTable {
	t.Helper()
	var sb strings.Builder
	sb.WriteString(selectTestHeader)
	for a := 0; a <= 120; a++ {
		addSelectTestRates(&sb, a, "2", "3", "4")
	}
	tbl, err := assumptions.ReadCOITableCSV("yrt", strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	return tbl
}

func yrt(t *testing.T, name string, retention float64, nar reinsurance.NARBasis, fee float64) *reinsurance.Treaty {
	r := retention
	return &reinsurance.Treaty{Name: name, Form: reinsurance.YRT, ExcessOfRetention: &r, NARBasis: nar, NARBasisSet: true, PerPolicyAnnual: fee,
		Rates: assumptions.Flat(reinsurance.YRTRates{Table: yrtRateTable(t), Scalar: 1.5})}
}

// retainedYRT is a YRT treaty on the NAR the coinsurance leaves
// (applies_to_retained), so it stacks on coinsurance.
func retainedYRT(y *reinsurance.Treaty) *reinsurance.Treaty {
	y.AppliesToRetained = true
	return y
}

func treatyEngine(t *testing.T, b *assumptions.Basis, product string, months int, ts ...*reinsurance.Treaty) *Engine {
	t.Helper()
	e, err := NewEngine(b, Config{Product: product, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// bandUncheckedEngine is treatyEngine without the load-time band check
// (reinsurance.Treaties.CheckBands), so that the per-month layer check, the
// backstop behind it, can be tested on treaty sets the load refuses.
func bandUncheckedEngine(t *testing.T, b *assumptions.Basis, product string, months int, ts ...*reinsurance.Treaty) *Engine {
	t.Helper()
	e := treatyEngine(t, b, product, months)
	if err := e.useTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// bandRefused checks SetTreaties refuses the treaties at load with a band
// error saying each of says.
func bandRefused(t *testing.T, b *assumptions.Basis, product string, says []string, ts ...*reinsurance.Treaty) {
	t.Helper()
	e, err := NewEngine(b, Config{Product: product, HorizonMonths: 12})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	err = e.SetTreaties(&reinsurance.Treaties{Treaties: ts, SourceFile: "test.yaml"})
	var be *reinsurance.BandError
	if !errors.As(err, &be) {
		t.Fatalf("want a band error at load, got %v", err)
	}
	for _, s := range says {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q does not say %q", err, s)
		}
	}
}

func wlPoint() ModelPoint {
	return ModelPoint{ID: "wl", PlanCode: "WL", IssueAge: 50, Face: 200000, PolicyCount: 10, PremiumMode: Monthly, PayYears: 20, ModalPremium: 150, DurationMonths: 6}
}

func wlBasis(t *testing.T) *assumptions.Basis {
	b := basisWith(flatTable(t, 0.02))
	b.DiscountRate = 0.04
	b.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
	return b
}

// Coinsurance cedes share × each gross column, with allowances on the
// ceded premium by policy year, and share × the reserve.
func TestCoinsuranceFlows(t *testing.T) {
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 36, coinsurance("c", 0.3, 1.0, 0.1))
	if err := e.SetCashValueBasis(CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{0.05, 0.10}}}); err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(wlPoint())
	if err != nil {
		t.Fatal(err)
	}
	f, c := r.Flows, r.Flows.Ceded[0]
	for m := 0; m < 36; m++ {
		allow := 0.1
		if f.PolicyYear[m] == 1 {
			allow = 1.0
		}
		bom := 1000.0
		if m > 0 {
			bom = f.Reserves[m-1]
		}
		if c.Share[m] != 0.3 || c.Premiums[m] != 0.3*f.Premiums[m] || c.Allowances[m] != allow*(0.3*f.Premiums[m]) ||
			c.DeathBenefits[m] != 0.3*f.DeathBenefits[m] || c.Surrenders[m] != 0.3*f.Surrenders[m] ||
			c.ReserveEOM[m] != 0.3*f.Reserves[m] || c.ReserveBOM[m] != 0.3*bom || c.ModcoAdjustment[m] != 0 || c.YRTPremiums[m] != 0 {
			t.Fatalf("month %d: %+v", m, c)
		}
	}
	if r.PV.Surrenders == 0 {
		t.Fatal("no surrenders to cede")
	}
	if r.Summary.CededShareCoins != 0.3 || r.Summary.Treaties != "c" || r.Summary.CededShareYRT != 0 {
		t.Errorf("summary %+v", r.Summary)
	}
	// PVs: each ceded column at its gross column's τ; allowances at the
	// premiums'.
	var prem, allow, death float64
	for m := 0; m < 36; m++ {
		prem += c.Premiums[m] * f.Discount[m]
		allow += c.Allowances[m] * f.Discount[m]
		death += c.DeathBenefits[m] * f.Discount[m]
	}
	pv := r.Summary.PV
	if !near(pv.Ceded.Premiums, prem, 1e-9) || !near(pv.Ceded.Expenses, allow, 1e-9) || !near(pv.Ceded.DeathBenefits, death, 1e-9) {
		t.Errorf("ceded PVs %+v", pv.Ceded)
	}
	if !near(pv.Ceded.Premiums, 0.3*pv.Premiums, 1e-9) || !near(pv.Ceded.Surrenders, 0.3*pv.Surrenders, 1e-9) {
		t.Errorf("ceded PVs %+v, gross %+v", pv.Ceded, pv.FlowPVs)
	}
	if want := pv.OutgoLessPremiums() - pv.Ceded.OutgoLessPremiums(); !near(pv.NetOutgoLessPremiums(), want, 1e-9) {
		t.Errorf("net %v, want %v", pv.NetOutgoLessPremiums(), want)
	}
}

// Shares of 0 and 1: nothing ceded, and everything.
func TestShareZeroAndOne(t *testing.T) {
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("none", 0), coinsurance("all", 1, 0))
	r, err := e.Project(wlPoint())
	if err != nil {
		t.Fatal(err)
	}
	f, zero, all := r.Flows, r.Flows.Ceded[0], r.Flows.Ceded[1]
	for m := 0; m < 24; m++ {
		if zero.Premiums[m] != 0 || zero.DeathBenefits[m] != 0 || zero.ReserveEOM[m] != 0 || zero.NetEffect(m) != 0 {
			t.Fatalf("share 0, month %d: %+v", m, zero)
		}
		if all.Premiums[m] != f.Premiums[m] || all.DeathBenefits[m] != f.DeathBenefits[m] || all.ReserveEOM[m] != f.Reserves[m] {
			t.Fatalf("share 1, month %d", m)
		}
	}
	if r.Summary.Treaties != "all" {
		t.Errorf("treaties %q: a share of 0 does not cede", r.Summary.Treaties)
	}
}

// Two treaties each take their share of the gross flows; their PVs add up.
func TestTwoTreatiesAddUp(t *testing.T) {
	both := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("a", 0.2, 0.5), coinsurance("b", 0.5, 0.3))
	one := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("a", 0.2, 0.5))
	two := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("b", 0.5, 0.3))
	rb, _ := both.Project(wlPoint())
	r1, _ := one.Project(wlPoint())
	r2, _ := two.Project(wlPoint())
	if !near(rb.PV.Ceded.Premiums, r1.PV.Ceded.Premiums+r2.PV.Ceded.Premiums, 1e-9) ||
		!near(rb.PV.Ceded.Expenses, r1.PV.Ceded.Expenses+r2.PV.Ceded.Expenses, 1e-9) || rb.Summary.CededShareCoins != 0.7 {
		t.Errorf("two treaties %+v, apart %+v + %+v", rb.PV.Ceded, r1.PV.Ceded, r2.PV.Ceded)
	}
	// Shares over 1 are an error: when the treaties load, and per policy
	// behind that.
	bandRefused(t, wlBasis(t), ProductWholeLife, []string{"the face from 0 up — 110% in total (a 60%, b 50%)"}, coinsurance("a", 0.6), coinsurance("b", 0.5))
	over := bandUncheckedEngine(t, wlBasis(t), ProductWholeLife, 24, coinsurance("a", 0.6), coinsurance("b", 0.5))
	if _, err := over.Project(wlPoint()); err == nil || !strings.Contains(err.Error(), "more than 1") {
		t.Errorf("shares over 1: %v", err)
	}
}

// After recapture the share is 0: nothing is ceded and the reserve credit
// falls away, with no reserve transfer.
func TestRecaptureYear(t *testing.T) {
	c := coinsurance("c", 0.5, 0.1)
	c.RecaptureAfterPolicyYear = 2
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 36, c)
	r, err := e.Project(wlPoint()) // 6 months in force: policy year 2 ends at month 17
	if err != nil {
		t.Fatal(err)
	}
	f, cf := r.Flows, r.Flows.Ceded[0]
	for m := 0; m < 36; m++ {
		want := 0.5
		if f.PolicyYear[m] > 2 {
			want = 0
		}
		eom := want * f.Reserves[m]
		if m == 17 { // the last ceded month: the ceded reserve is paid back
			eom = 0
		}
		if cf.Share[m] != want || cf.Premiums[m] != want*f.Premiums[m] || cf.ReserveEOM[m] != eom {
			t.Fatalf("month %d (policy year %d): share %v", m, f.PolicyYear[m], cf.Share[m])
		}
		if pay := cf.RecapturePayment[m]; (m == 17) != (pay != 0) {
			t.Errorf("month %d: recapture payment %v", m, pay)
		}
	}
	// Coinsurance recapture at the end of month 17: the reinsurer pays the
	// ceded reserve, and the reserve credit falls away against it.
	if f.PolicyYear[17] != 2 || f.PolicyYear[18] != 3 || cf.RecapturePayment[17] != 0.5*f.Reserves[17] || f.Reserves[17] == 0 || cf.ReserveBOM[18] != 0 {
		t.Errorf("recapture at the end of month 17: payment %v, ceded reserve %v, next BOM %v", cf.RecapturePayment[17], 0.5*f.Reserves[17], cf.ReserveBOM[18])
	}
	if !cf.SettlesRecapture || cf.NetEffect(17) != -cf.Premiums[17]+cf.Allowances[17]+cf.CededBenefits(17)+cf.RecapturePayment[17] {
		t.Errorf("the recapture payment is not in the net effect")
	}
}

// YRT cedes the net amount at risk above the retention: ceded death
// benefits = deaths × ceded NAR per policy, and a premium on the ceded NAR
// in force at the start of the month.
func TestYRTFlows(t *testing.T) {
	b := wlBasis(t)
	e := treatyEngine(t, b, ProductWholeLife, 30, yrt(t, "y", 50000, reinsurance.NARDeathBenefit, 24))
	r, err := e.Project(wlPoint())
	if err != nil {
		t.Fatal(err)
	}
	f, y := r.Flows, r.Flows.Ceded[0]
	share := 150000.0 / 200000
	for m := 0; m < 30; m++ {
		nar := share * f.DeathBenefit[m]
		rate := 4.0
		switch f.PolicyYear[m] {
		case 1:
			rate = 2
		case 2:
			rate = 3
		}
		prem := f.InForce[m] * (nar*rate*1.5/1000 + 24) / 12
		if y.Share[m] != share || !near(y.NAR[m], f.InForce[m]*nar, 1e-9) || !near(y.DeathBenefits[m], f.Deaths[m]*nar, 1e-9) ||
			!near(y.YRTPremiums[m], prem, 1e-9) || y.Premiums[m] != 0 || y.Surrenders[m] != 0 || y.ReserveEOM[m] != 0 || y.Allowances[m] != 0 {
			t.Fatalf("month %d: %+v", m, y)
		}
	}
	if r.Summary.CededShareYRT != share || r.Summary.CededShareCoins != 0 {
		t.Errorf("summary %+v", r.Summary)
	}
	if r.PV.YRTPremiums <= 0 || r.PV.ModcoAdjustment != 0 || r.PV.ReinsurancePremiums() != r.PV.YRTPremiums {
		t.Errorf("PVs %+v", r.PV)
	}
	// A face under the retention cedes nothing and pays no fee.
	small := wlPoint()
	small.Face = 40000
	r, _ = e.Project(small)
	if r.PV.YRTPremiums != 0 || r.PV.Ceded.DeathBenefits != 0 || r.Summary.Treaties != "" {
		t.Errorf("face under the retention: %+v", r.PV)
	}
}

// The YRT net amount at risk less the cash value is floored at 0.
func TestYRTNARFloor(t *testing.T) {
	b := wlBasis(t)
	e := treatyEngine(t, b, ProductWholeLife, 24, yrt(t, "y", 0, reinsurance.NARLessCashValue, 0))
	// A cash value above the death benefit in every month.
	cvb := CashValueBasis{Paid: PctOfFace{ByPolicyYear: []float64{1.2}}}
	if err := e.SetCashValueBasis(cvb); err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(wlPoint())
	if err != nil {
		t.Fatal(err)
	}
	for m := 0; m < 24; m++ {
		if r.Flows.CashValue[m] <= r.Flows.DeathBenefit[m] {
			t.Fatalf("month %d: cash value %v not above the death benefit %v", m, r.Flows.CashValue[m], r.Flows.DeathBenefit[m])
		}
		if r.Flows.Ceded[0].NAR[m] != 0 || r.Flows.Ceded[0].DeathBenefits[m] != 0 || r.Flows.Ceded[0].YRTPremiums[m] != 0 {
			t.Fatalf("month %d: NAR %v", m, r.Flows.Ceded[0].NAR[m])
		}
	}
}

// Modco cedes as coinsurance does, and the reinsurer pays the cedant the
// modco adjustment: ceded reserve EOM − BOM − BOM × the monthly modco rate.
func TestModcoFlatRate(t *testing.T) {
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, modco("m", 0.4, scenarios.RateSource{Rate: 0.06}))
	r, err := e.Project(wlPoint())
	if err != nil {
		t.Fatal(err)
	}
	f, m := r.Flows, r.Flows.Ceded[0]
	i := math.Pow(1.06, 1.0/12) - 1
	pv := 0.0
	for t0 := 0; t0 < 24; t0++ {
		want := m.ReserveEOM[t0] - m.ReserveBOM[t0] - m.ReserveBOM[t0]*i
		if !near(m.ModcoAdjustment[t0], want, 1e-9) || m.ReserveEOM[t0] != 0.4*f.Reserves[t0] {
			t.Fatalf("month %d: adjustment %v, want %v", t0, m.ModcoAdjustment[t0], want)
		}
		pv += want * f.DiscountEOM[t0]
	}
	if !near(r.PV.ModcoAdjustment, pv, 1e-9) || r.PV.ReinsurancePremiums() != -r.PV.ModcoAdjustment {
		t.Errorf("PV modco %v, want %v", r.PV.ModcoAdjustment, pv)
	}
}

// A modco rate read from the scenario follows the scenario the run reads.
func TestModcoScenarioRate(t *testing.T) {
	b := fdaTestBasis(t, 0.01, 0.05, 0.04, nil, assumptions.AVMinimumCashValue{})
	b.AccountValue.InterestRates = &scenarios.InterestRates{Tenors: []scenarios.Tenor{{Label: "10y", Months: 120}},
		Scenarios: []scenarios.Scenario{{Number: 1, Rates: [][]float64{{0.03}}}, {Number: 2, Rates: [][]float64{{0.05}, {0.07}}}}, LayoutFile: "rates.yaml"}
	src := scenarios.RateSource{Tenor: "10y", Scalar: 1, Spread: 0.01}
	e := treatyEngine(t, b, ProductFDA, 24, modco("m", 0.8, src))
	for _, sc := range []struct {
		n     int
		rates []float64 // month 0, month 1 and later
	}{{1, []float64{0.04, 0.04}}, {2, []float64{0.06, 0.08}}} {
		if err := e.SetScenario(sc.n); err != nil {
			t.Fatal(err)
		}
		r, err := e.Project(fdaPoint(0, 1000))
		if err != nil {
			t.Fatal(err)
		}
		m := r.Flows.Ceded[0]
		for t0 := 0; t0 < 24; t0++ {
			i := math.Pow(1+sc.rates[min(t0, 1)], 1.0/12) - 1
			if want := m.ReserveEOM[t0] - m.ReserveBOM[t0] - m.ReserveBOM[t0]*i; !near(m.ModcoAdjustment[t0], want, 1e-9) {
				t.Fatalf("scenario %d month %d: %v, want %v", sc.n, t0, m.ModcoAdjustment[t0], want)
			}
		}
	}
	// With no scenario file, a tenor modco rate is an error.
	e2, _ := NewEngine(fdaTestBasis(t, 0.01, 0.05, 0.04, nil, assumptions.AVMinimumCashValue{}), Config{Product: ProductFDA, HorizonMonths: 12})
	if err := e2.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{modco("m", 0.8, src)}}); err == nil || !strings.Contains(err.Error(), "projection.scenarios.interest") {
		t.Errorf("no scenarios: %v", err)
	}
}

// The treaties are checked against the product.
func TestCheckTreaties(t *testing.T) {
	ts := func(tr ...*reinsurance.Treaty) *reinsurance.Treaties { return &reinsurance.Treaties{Treaties: tr} }
	if err := CheckTreaties(ProductSPIA, ts(yrt(t, "y", 0, reinsurance.NARDeathBenefit, 0))); err == nil || !strings.Contains(err.Error(), "product spia does not take yrt reinsurance") {
		t.Errorf("spia yrt: %v", err)
	}
	ex := coinsurance("c", 0)
	r := 1000.0
	ex.ExcessOfRetention = &r
	if err := CheckTreaties(ProductFDA, ts(ex)); err == nil || !strings.Contains(err.Error(), "excess_of_retention") {
		t.Errorf("fda excess: %v", err)
	}
	if err := CheckTreatySet("", ProductWholeLife, ts(yrt(t, "y", 0, reinsurance.NARLessAccountValue, 0))); err == nil || !strings.Contains(err.Error(), "account value") {
		t.Errorf("wl NAR less AV: %v", err)
	}
	// An excess of retention is held on the specified face of UL, IUL and
	// ISWL; not on an annuity, whose death benefit is its account value.
	for _, p := range []string{ProductUL, ProductIUL, ProductISWL} {
		if err := CheckTreaties(p, ts(yrt(t, "y", 0, reinsurance.NARLessAccountValue, 0))); err != nil {
			t.Errorf("%s excess: %v", p, err)
		}
	}
	if err := CheckTreaties(ProductFIA, ts(ex)); err == nil || !strings.Contains(err.Error(), "excess_of_retention") {
		t.Errorf("fia excess: %v", err)
	}
	if err := CheckTreaties(ProductPreneed, ts(ex, yrt(t, "y", 0, reinsurance.NARLessCashValue, 0))); err != nil {
		t.Errorf("preneed: %v", err)
	}
}

// A line without treaties has no ceded flows, and every gross number is
// bit-identical to a line with treaties.
func TestNoTreatiesLeavesGrossUnchanged(t *testing.T) {
	b := wlBasis(t)
	plain, err := NewEngine(b, Config{Product: ProductWholeLife, HorizonMonths: 60})
	if err != nil {
		t.Fatal(err)
	}
	plain.SetReserveBasis(testReserves{})
	ceded := treatyEngine(t, b, ProductWholeLife, 60, coinsurance("c", 0.5, 0.2), retainedYRT(yrt(t, "y", 50000, reinsurance.NARDeathBenefit, 10)))
	rp, err := plain.Project(wlPoint())
	if err != nil {
		t.Fatal(err)
	}
	rc, err := ceded.Project(wlPoint())
	if err != nil {
		t.Fatal(err)
	}
	if rp.Flows.Ceded != nil || plain.NewCashFlows().Ceded != nil {
		t.Fatal("no treaties: Ceded must be nil")
	}
	if rp.PV.Ceded != (FlowPVs{}) || rp.PV.YRTPremiums != 0 || rp.PV.ModcoAdjustment != 0 || rp.Summary.Treaties != "" {
		t.Fatalf("no treaties: ceded PVs %+v", rp.PV)
	}
	if rp.PV.FlowPVs != rc.PV.FlowPVs || rp.Summary.OpeningReserve != rc.Summary.OpeningReserve {
		t.Fatalf("gross PVs differ: %+v vs %+v", rp.PV.FlowPVs, rc.PV.FlowPVs)
	}
	gross := rc.Flows
	gross.Ceded = nil
	if !reflect.DeepEqual(rp.Flows, gross) {
		t.Fatal("gross flows differ")
	}
}

// A grouped and a seriatim run of reinsured records agree, ceded flows
// included.
func TestGroupReinsured(t *testing.T) {
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 120, coinsurance("c", 0.5, 0.2), retainedYRT(yrt(t, "y", 50000, reinsurance.NARDeathBenefit, 10)))
	var mps []ModelPoint
	for i := 0; i < 12; i++ {
		mp := wlPoint()
		mp.ID = "p" + strconv.Itoa(i)
		mp.Face = []float64{100000, 200000, 40000}[i%3]
		mp.PolicyCount = float64(1 + i)
		mps = append(mps, mp)
	}
	if n := grouped(t, e, mps); n != 3 {
		t.Fatalf("%d model points, want 3", n)
	}
	ctx := context.Background()
	want, _ := e.Run(ctx, NewSliceSource(mps), RunOptions{})
	src, _ := e.Group(NewSliceSource(mps), nil, nil)
	got, _ := e.Run(ctx, src, RunOptions{})
	w, g := want.Groups[TotalGroup], got.Groups[TotalGroup]
	rel := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(a)) }
	if !rel(g.PV.Ceded.Premiums, w.PV.Ceded.Premiums) || !rel(g.PV.Ceded.DeathBenefits, w.PV.Ceded.DeathBenefits) || !rel(g.PV.YRTPremiums, w.PV.YRTPremiums) {
		t.Fatalf("grouped ceded PVs %+v, seriatim %+v", g.PV, w.PV)
	}
	for m := 0; m < g.Len(); m++ {
		if !rel(g.CededPremiums[m], w.CededPremiums[m]) || !rel(g.YRTPremiums[m], w.YRTPremiums[m]) || !rel(g.CededReserves[m], w.CededReserves[m]) ||
			!rel(g.ByTreaty[1].NAR[m], w.ByTreaty[1].NAR[m]) || !rel(g.ReserveCredit[m], w.ReserveCredit[m]) {
			t.Fatalf("month %d differs", m)
		}
	}
	if len(g.ByTreaty) != 2 || g.ByTreaty[0].Name != "c" || !rel(g.OpeningCededReserve, w.OpeningCededReserve) || g.OpeningCededReserve == 0 {
		t.Fatalf("by treaty %d, opening %v", len(g.ByTreaty), g.OpeningCededReserve)
	}
}

// A policy already past its recapture year at the projection start is not
// ceded: the summary's treaties and shares are those at the start, as its
// flows are.
func TestSummaryShareAfterRecapture(t *testing.T) {
	c := coinsurance("c", 0.5, 0.1)
	c.RecaptureAfterPolicyYear = 2
	y := retainedYRT(yrt(t, "y", 50000, reinsurance.NARDeathBenefit, 10))
	y.RecaptureAfterPolicyYear = 2
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 24, c, y)
	mp := wlPoint()
	mp.DurationMonths = 30 // policy year 3
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	if r.Summary.Treaties != "" || r.Summary.CededShareCoins != 0 || r.Summary.CededShareYRT != 0 {
		t.Errorf("recaptured before the start: treaties %q, shares %v and %v", r.Summary.Treaties, r.Summary.CededShareCoins, r.Summary.CededShareYRT)
	}
	if r.PV.Ceded != (FlowPVs{}) || r.PV.YRTPremiums != 0 {
		t.Errorf("recaptured before the start: ceded PVs %+v", r.PV)
	}
	// In its recapture year at the start, it is ceded.
	mp.DurationMonths = 18
	if r, _ = e.Project(mp); r.Summary.Treaties != "c;y" || r.Summary.CededShareCoins != 0.5 || r.Summary.CededShareYRT != 0.375 { // 75% of the retained 50%
		t.Errorf("policy year 2: treaties %q, shares %v and %v", r.Summary.Treaties, r.Summary.CededShareCoins, r.Summary.CededShareYRT)
	}
}

// Coinsurance and modco need a reserve basis, set before the treaties; YRT
// does not.
func TestTreatiesNeedReserves(t *testing.T) {
	for _, tr := range []*reinsurance.Treaty{coinsurance("c", 0.5), modco("m", 0.5, scenarios.RateSource{Rate: 0.04})} {
		e, err := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		err = e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{tr}, SourceFile: "re.yaml"})
		if err == nil || !strings.Contains(err.Error(), "treaty "+tr.Name+": "+string(tr.Form)+" cedes a share of the gross reserve, but the line holds no reserves") {
			t.Errorf("%s without reserves: %v", tr.Form, err)
		}
		if e.Treaties() != nil {
			t.Errorf("%s: treaties set despite the error", tr.Form)
		}
	}
	e, _ := NewEngine(wlBasis(t), Config{Product: ProductWholeLife, HorizonMonths: 12})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{yrt(t, "y", 0, reinsurance.NARDeathBenefit, 0)}}); err != nil {
		t.Errorf("yrt without reserves: %v", err)
	}
}
