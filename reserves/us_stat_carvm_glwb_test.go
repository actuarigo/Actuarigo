package reserves

import (
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// UC2d: a GLWB rider's income streams under CARVM. Every expected value is
// typed here from the method's description (us_stat_carvm_glwb.go), never
// read from the code under test.

const (
	glwbIC    = 0.04 // the surrender (withdrawal) rate
	glwbPlanA = 0.03 // the Plan A rate (deaths and the life annuity part)
)

// glwbQ is a valuation table by policy year from issue: n years, the last
// one's rate of death 1.
func glwbQ(n int, q0, growth float64) []float64 {
	q := make([]float64, n)
	for y := range q {
		q[y] = math.Min(1, q0*math.Pow(growth, float64(y)))
	}
	q[n-1] = 1
	return q
}

// glwbRider is a single-life rider: withdrawal pct by attained age, the
// given roll-up and fee, no ratchet.
func glwbRider(pct []assumptions.Step, ru assumptions.GLWBRollUp, fee float64) *assumptions.GLWB {
	return &assumptions.GLWB{RollUp: ru, Ratchet: assumptions.RatchetNone, Efficiency: 1, FeePct: fee, ByPolicyYear: true,
		UtilizationByPolicyYear: assumptions.Flat([]float64{0}), WithdrawalPct: assumptions.Flat(pct)}
}

// glwbPolicy is a CARVM set-up of a fixed deferred annuity with rider g,
// valued at policy month dur after issue at issueAge on table q: 1% declared
// and floor, a one-year guarantee period, no policy fee, no surrender
// charge, no annuitization basis.
func glwbPolicy(t *testing.T, g *assumptions.GLWB, gt projection.GLWBTerms, issueAge, dur int, av float64, horizon int, q []float64) *carvmPolicy {
	t.Helper()
	mp := &projection.ModelPoint{ID: "G", IssueAge: issueAge, DurationMonths: dur, PaidMonths: dur}
	mp.AccountValue.Value = av
	mp.AccountValue.GLWB = gt
	pg, err := g.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	terms := &assumptions.PolicyAccountValue{AccountValue: &assumptions.AccountValue{}, GLWB: pg}
	streams, err := newCARVMStreams(terms, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &carvmPolicy{band: &carvmBand{horizonYears: horizon, planA: usStatRate{kind: rateFixed, rate: glwbPlanA}}, mp: mp, q: q,
		guaranteeMonths: 12, floor: 0.01, iC: glwbIC, iA: glwbPlanA, table: &usStatBand{name: "test"}, streams: streams}
}

func glwbValue(t *testing.T, p *carvmPolicy, k int, av float64) carvmValue {
	t.Helper()
	v, err := p.value(k, av, 0, 0.01)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// lifeAnnuityImmediate is Σ_{i≥1} amount × ᵢp × v^i on the table from
// policy year y.
func lifeAnnuityImmediate(amount float64, q []float64, y int, i float64) float64 {
	s, surv := 0.0, 1.0
	for n := 1; y+n-1 < len(q); n++ {
		surv *= 1 - q[y+n-1]
		s += amount * surv * math.Pow(1+i, -float64(n))
	}
	return s
}

// 1. Fund 0 at the valuation date, withdrawing 5000 a year, no death
// benefit: the reserve is the amount times the life annuity-immediate at
// the Plan A rate; the same with the payments past a short horizon valued
// at its end.
func TestCARVMGLWBExhaustedClosedForm(t *testing.T) {
	q := glwbQ(50, 0.005, 1.09)
	amount := 5000.0
	gt := projection.GLWBTerms{WithdrawalsStarted: true, GuaranteedAmount: &amount}
	g := glwbRider([]assumptions.Step{{At: 0, Value: 0.05}}, assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue}, 0)
	want := lifeAnnuityImmediate(amount, q, 10, glwbPlanA)
	for _, h := range []int{60, 10} {
		v := glwbValue(t, glwbPolicy(t, g, gt, 60, 120, 0, h, q), 120, 0)
		rel(t, "exhausted GLWB reserve", v.reserve, want, 1e-12)
		checkBinding(t, "exhausted GLWB", v.binding, v.years, projection.CARVMIncome, 10)
	}
}

// typedFee is the rider's fee typed again: 1% a year of a base B a twelfth a
// month; on the free withdrawal path the base falls pro rata with each
// anniversary's free withdrawal.
type typedFee struct {
	noExtraStreams
	b, bw, share float64
}

func (f *typedFee) fundCharge(*carvmPolicy) carvmFundCharge { return f }

func (f *typedFee) charge(_ *carvmPolicy, k, mm int, _, _ float64) (float64, float64) {
	if mm == k {
		f.bw = f.b
	}
	if mm%12 == 0 && mm > k {
		f.bw *= 1 - f.share
	}
	return 0.01 * f.b / 12, 0.01 * f.bw / 12
}

// 2. A guaranteed amount below the free withdrawal and a fund that never
// runs out: the income streams do not bind, and the reserve is the same
// contract's with no rider and the same fee.
func TestCARVMGLWBIncomeBelowFreeWithdrawal(t *testing.T) {
	q := glwbQ(55, 0.003, 1.08)
	g := glwbRider([]assumptions.Step{{At: 0, Value: 0.04}}, assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue}, 0.01)
	p := glwbPolicy(t, g, projection.GLWBTerms{}, 60, 0, 100000, 30, q)
	// A 5% guaranteed rate above the 4% valuation rate: a late stream
	// binds, so the fee along the way counts.
	p.charges, p.pwShare, p.floor = []float64{0.07, 0.06, 0.05, 0.04, 0.03}, 0.10, 0.05
	value := func(p *carvmPolicy) carvmValue {
		v, err := p.value(0, 100000, 0, 0.05)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	got := value(p)
	if got.binding == projection.CARVMIncome {
		t.Fatalf("an income stream binds: %+v", got)
	}
	o := glwbPolicy(t, g, projection.GLWBTerms{}, 60, 0, 100000, 30, q)
	o.charges, o.pwShare, o.floor = p.charges, p.pwShare, p.floor
	o.streams = &typedFee{b: 100000, share: 0.10}
	want := value(o)
	if want.binding == projection.CARVMCashValue {
		t.Fatalf("the cash value binds: the test reads no fee")
	}
	rel(t, "GLWB reserve against the fee alone", got.reserve, want.reserve, 1e-12)
	checkBinding(t, "GLWB against the fee alone", got.binding, got.years, want.binding, want.years)
}

// typedStreams enumerates, on a fund rolling at 1% a year with no fee and
// no surrender charge, the cash value, every surrender at an anniversary and
// every income stream "start at anniversary j0 (amount[j0]), then for life"
// of a valuation at an anniversary, h anniversaries on, table q from policy
// year y0, the valuation point (j0 = 0) included: the owner is eligible
// from issue. started: the one stream from the valuation point (amount[0]).
// It returns the greatest value and its kind and anniversary.
func typedStreams(av float64, amount func(j0 int) float64, started bool, q []float64, y0, h int) (best float64, income bool, at int) {
	growth := math.Pow(math.Pow(1.01, 1.0/12), 12)
	vC, vA := 1/(1+glwbIC), 1/(1+glwbPlanA)
	surv := func(j int) float64 { // to anniversary j
		s := 1.0
		for n := 1; n <= j; n++ {
			if y0+n-1 >= len(q) {
				return 0
			}
			s *= 1 - q[y0+n-1]
		}
		return s
	}
	qAt := func(j int) float64 {
		if y0+j-1 >= len(q) {
			return 1
		}
		return q[y0+j-1]
	}
	best = av
	deaths := 0.0
	for j := 1; j <= h; j++ {
		fund := av * math.Pow(growth, float64(j))
		deaths += surv(j-1) * qAt(j) * fund * math.Pow(vA, float64(j))
		if x := deaths + surv(j)*fund*math.Pow(vC, float64(j)); x > best {
			best, income, at = x, false, j
		}
	}
	last := h - 1
	if started {
		last = 0
	}
	for j0 := 0; j0 <= last; j0++ {
		a := amount(j0)
		pv, fund := 0.0, av
		for j := 1; j <= h; j++ {
			fund *= growth
			pv += surv(j-1) * qAt(j) * fund * math.Pow(vA, float64(j))
			if j <= j0 {
				continue
			}
			w := math.Min(a, fund)
			pv += surv(j) * (w*math.Pow(vC, float64(j)) + (a-w)*math.Pow(vA, float64(j)))
			fund -= w
		}
		if pv > best {
			best, income, at = pv, true, j0
		}
	}
	return best, income, at
}

// richRider: 8% compound for ten years from issue, until the first
// withdrawal; 4.5% below 65, 6% from 65.
func richRider() *assumptions.GLWB {
	return glwbRider([]assumptions.Step{{At: 0, Value: 0.045}, {At: 65, Value: 0.06}},
		assumptions.GLWBRollUp{Rate: 0.08, Type: assumptions.RollUpCompound, Years: 10, From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}, 0)
}

func pctAt(age int) float64 {
	if age >= 65 {
		return 0.06
	}
	return 0.045
}

// 3. A rich roll-up on a low guaranteed rate: an income stream binds, at the
// anniversary the enumeration here says.
func TestCARVMGLWBRichRollUpBinds(t *testing.T) {
	q := glwbQ(60, 0.004, 1.08)
	av := 100000.0
	v := glwbValue(t, glwbPolicy(t, richRider(), projection.GLWBTerms{}, 55, 0, av, 70, q), 0, av)
	want, income, at := typedStreams(av, func(j0 int) float64 { return pctAt(55+j0) * av * math.Pow(1.08, float64(min(j0, 10))) }, false, q, 0, 70)
	if !income {
		t.Fatalf("the enumeration has no income stream binding")
	}
	rel(t, "rich roll-up reserve", v.reserve, want, 1e-9)
	checkBinding(t, "rich roll-up", v.binding, v.years, projection.CARVMIncome, float64(at))
}

// 4. A record already withdrawing against the same record not yet: the one
// stream from the valuation point, against the best start.
func TestCARVMGLWBStartedAgainstNot(t *testing.T) {
	q := glwbQ(60, 0.004, 1.08)
	av, base := 100000.0, 215000.0
	started := glwbValue(t, glwbPolicy(t, richRider(), projection.GLWBTerms{WithdrawalsStarted: true, BenefitBase: &base}, 55, 120, av, 50, q), 120, av)
	want, income, at := typedStreams(av, func(int) float64 { return 0.06 * base }, true, q, 10, 50)
	if !income || at != 0 {
		t.Fatalf("the enumeration: income %v at %d", income, at)
	}
	rel(t, "started reserve", started.reserve, want, 1e-9)
	checkBinding(t, "started", started.binding, started.years, projection.CARVMIncome, 10)

	// Not yet withdrawing: the base rolls once more at the tenth
	// anniversary (the valuation point), then stops.
	not := glwbValue(t, glwbPolicy(t, richRider(), projection.GLWBTerms{BenefitBase: &base}, 55, 120, av, 50, q), 120, av)
	want, income, at = typedStreams(av, func(int) float64 { return 0.06 * base * 1.08 }, false, q, 10, 50)
	rel(t, "not started reserve", not.reserve, want, 1e-9)
	wantBinding := projection.CARVMSurrender
	if income {
		wantBinding = projection.CARVMIncome
	}
	checkBinding(t, "not started", not.binding, not.years, wantBinding, float64(10+at))
}

// 5. The same on an indexed contract: fund 0, withdrawing, on one held cap
// strategy: the amount times the life annuity.
func TestCARVMGLWBIndexedClosedForm(t *testing.T) {
	q := glwbQ(50, 0.005, 1.09)
	amount := 5000.0
	g := glwbRider([]assumptions.Step{{At: 0, Value: 0.05}}, assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue}, 0)
	p := glwbPolicy(t, g, projection.GLWBTerms{WithdrawalsStarted: true, GuaranteedAmount: &amount}, 60, 120, 0, 3, q)
	p.mp.FIA.Strategies = []string{"CAP"}
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	v, err := p.indexedValue(120, 0, 0, 0, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
	if err != nil {
		t.Fatal(err)
	}
	rel(t, "indexed exhausted GLWB reserve", v.reserve, lifeAnnuityImmediate(amount, q, 10, glwbPlanA), 1e-12)
	checkBinding(t, "indexed exhausted GLWB", v.binding, v.years, projection.CARVMIncome, 10)
}

func TestCARVMGLWBMonthEndState(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	exp := assumptionsWith(t, "  contract:\n", "  contract:\n    glwb: {ratchet: none, withdrawal_pct_by_age: [{age: 0, value: 0.04}], utilization_by_age: [{age: 0, value: 1}]}\n")
	mp := d1MP()
	base := 160000.0
	mp.AccountValue.Value, mp.AccountValue.GLWB.BenefitBase = 1, &base
	r := mustCarvmRun(t, basis, exp, mp, 12)
	if r.Flows.AccountValue[0] != 0 || r.Flows.GLWB.Utilization[0] != 1 {
		t.Fatal("the first withdrawal must exhaust the account")
	}
	p := carvmPolicyOf(t, basis, &r)
	const amount, first = 6400.0, 11.0 / 12
	want := math.Pow((1-p.q[0])/(1+p.iA), first) * (amount*first + lifeAnnuityImmediate(amount, p.q, 1, p.iA))
	rel(t, "month-end from projected exhausted rider", r.Flows.Reserves[0]/inForceAtEnd(&r.Flows, 0), want, 1e-12)
}

func TestCARVMGLWBCreditedRollUp(t *testing.T) {
	q := glwbQ(50, 0.005, 1.09)
	gt := projection.GLWBTerms{}
	rollUp := assumptions.GLWBRollUp{Type: assumptions.RollUpCreditedInterest, Multiplier: 1, Years: 1, From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}
	pct := []assumptions.Step{{At: 0, Value: 0.15}}
	credited := glwbRider(pct, rollUp, .01)
	value := func(g *assumptions.GLWB) carvmValue {
		t.Helper()
		p := glwbPolicy(t, g, gt, 60, 0, 100000, 20, q)
		p.floor = .01
		v, err := p.value(0, 100000, 0, .05)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	rollUp.Rate, rollUp.Type = .05, assumptions.RollUpCompound
	want := value(glwbRider(pct, rollUp, .01))
	got := value(credited)
	rel(t, "5% credited roll-up against fixed", got.reserve, want.reserve, 1e-12)
	checkBinding(t, "credited", got.binding, got.years, projection.CARVMIncome, want.years)

	rollUp.Rate = 0
	none := value(glwbRider(pct, rollUp, .01))
	if got.reserve <= none.reserve {
		t.Fatalf("credited roll-up did not increase the income reserve: %.9f vs %.9f", got.reserve, none.reserve)
	}

	pg, err := credited.For(assumptions.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	cap := capStrategy()
	cap.IndexFixedGrowth = new(float64)
	fia := &assumptions.PolicyFIA{FixedIndexedAnnuity: &assumptions.FixedIndexedAnnuity{}, GLWB: pg, Strategies: []assumptions.PolicyFIAStrategy{*cap}}
	mp := &projection.ModelPoint{FIA: projection.FIATerms{Strategies: []string{cap.Name}}}
	pb := &assumptions.PolicyBasis{FixedIndexedAnnuity: fia}
	upb := &usStatPolicyBasis{band: &usStatBand{carvm: &carvmBand{}}}
	err = (usStatIndexedCARVM{}).recordRefusal(mp, pb, upb)
	if r, ok := err.(*Refusal); !ok || r.Method != "AG 35 CARVM reserve" || !strings.Contains(r.Feature, "roll-up") {
		t.Fatalf("indexed credited roll-up preflight: %v, want an AG 35 roll-up refusal", err)
	}
}

func TestCARVMGLWBChargeParts(t *testing.T) {
	const pct = .12
	for _, onAV := range []bool{false, true} {
		g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{}, pct)
		g.FeeOnAV, g.FeeAnnual, g.FeeYears = onAV, true, 1
		q := glwbQ(50, .005, 1.09)
		p := glwbPolicy(t, g, projection.GLWBTerms{}, 60, 0, 100, 3, q)
		charge := p.streamsHook().fundCharge(p).(*glwbStreams)
		part := partStreams(p.streamsHook(), .4).(*glwbPart)
		for _, m := range []int{0, 11, 23} {
			a, aw := 40.0, 32.0
			if onAV {
				a, aw = 0, 0 // the indexed outcome may be positive even then
			}
			fixedA, fixedW, rateA, rateW := part.chargeParts(p, 0, m, a, aw)
			wantFixed, wantRate := 0.0, 0.0
			if m == 11 {
				if onAV {
					wantRate = pct
				} else {
					wantFixed = 100 * g.FeePct * .4
				}
			}
			if fixedA != wantFixed || fixedW != wantFixed || rateA != wantRate || rateW != wantRate {
				t.Fatalf("month %d, on AV %t: got fixed %g, %g and rates %g, %g, want fixed %g and rate %g", m, onAV, fixedA, fixedW, rateA, rateW, wantFixed, wantRate)
			}
		}
		legacyA, legacyW := charge.charge(p, 0, 11, 80, 40)
		wantA, wantW := 100*pct, 100*pct
		if onAV {
			wantA, wantW = 80*pct, 40*pct
		}
		if legacyA != wantA || legacyW != wantW {
			t.Fatalf("legacy dollar charges (%t on AV): got %g, %g, want %g, %g", onAV, legacyA, legacyW, wantA, wantW)
		}
	}
}

// The indexed fund takes a GLWB fee on the benefit base: on a constant base
// (no roll-up, no ratchet, no income worth taking) it is the same as a policy
// fee of the fee on the base.
func TestCARVMGLWBIndexedFee(t *testing.T) {
	q := glwbQ(50, 0.005, 1.09)
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	value := func(p *carvmPolicy) carvmValue {
		t.Helper()
		p.band.horizonYears, p.charges = 5, []float64{0.05, 0.04, 0.03}
		p.mp.FIA.Strategies = []string{"CAP"}
		v, err := p.indexedValue(0, 100, 0, 95, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	g := glwbRider([]assumptions.Step{{At: 0, Value: 0}}, assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue}, 0.012)
	got := value(glwbPolicy(t, g, projection.GLWBTerms{}, 60, 0, 100, 5, q))
	o := glwbPolicy(t, g, projection.GLWBTerms{}, 60, 0, 100, 5, q)
	o.streams, o.fee = nil, 0.012*100
	want := value(o)
	rel(t, "indexed reserve with a GLWB fee", got.reserve, want.reserve, 1e-12)
	noFee := value(glwbPolicy(t, glwbRider([]assumptions.Step{{At: 0, Value: 0}}, assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue}, 0), projection.GLWBTerms{}, 60, 0, 100, 5, q))
	if !(got.reserve < noFee.reserve) {
		t.Errorf("the fee should lower the reserve: %v with, %v without", got.reserve, noFee.reserve)
	}
}

// A record whose cell has started (glwb_utilization_reached) but carries no
// withdrawing pool holds only policies not yet withdrawing: the utilization
// is the cell's history (as the projection reads it), so the reserve is the
// record's without it. A carried pool splits the record
// (TestCARVMGLWBSeededPool).
func TestCARVMGLWBUtilizationWithoutPool(t *testing.T) {
	const av, base, u = 100000.0, 200000.0, 0.3
	base0 := base
	g := richRider()
	q := glwbQ(50, 0.005, 1.09)
	with := projection.GLWBTerms{BenefitBase: &base0, WithdrawalsStarted: true}
	without := projection.GLWBTerms{BenefitBase: &base0}
	mixed := without
	mixed.Utilized = u
	for _, indexed := range []bool{false, true} {
		value := func(gt projection.GLWBTerms) carvmValue {
			p := glwbPolicy(t, g, gt, 55, 120, av, 20, q)
			if !indexed {
				return glwbValue(t, p, 120, av)
			}
			p.mp.FIA.Strategies = []string{"CAP"}
			v, err := p.valueGLWB(120, glwbPoint{av: av, cash: av}, func(part *carvmPolicy, point glwbPoint) (carvmValue, error) {
				return part.indexedStreams(120, point.av, point.mcv, point.cash, capStrategy(), ag35Term{IndexTerms: projection.IndexTerms{Months: 12}}, 0, nil, &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32})
			})
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
		a, b := value(without), value(with)
		if a.reserve == b.reserve {
			t.Fatal("the two contract states must produce different reserves")
		}
		rel(t, "reserve with utilization and no withdrawing pool", value(mixed).reserve, a.reserve, 1e-12)
	}
}

func TestCARVMGLWBSeededPool(t *testing.T) {
	const av, base, wAV, wBase, wAmount = 100000.0, 200000.0, 50000.0, 130000.0, 7200.0
	rider, q := richRider(), glwbQ(50, 0.005, 1.09)
	base0, baseW, amount := base, wBase, wAmount
	pending := projection.GLWBTerms{BenefitBase: &base0}
	mixed := pending
	mixed.Utilized = .3
	mixed.Withdrawing = &projection.GLWBPoolTerms{Policies: 3, Values: []float64{wAV}, Base: wBase, Amount: wAmount}
	active := projection.GLWBTerms{BenefitBase: &baseW, WithdrawalsStarted: true, GuaranteedAmount: &amount}
	m := glwbPolicy(t, rider, mixed, 55, 120, av, 20, q)
	m.mp.PolicyCount = 7
	a := glwbValue(t, glwbPolicy(t, rider, pending, 55, 120, av, 20, q), 120, av)
	b := glwbValue(t, glwbPolicy(t, rider, active, 55, 120, wAV, 20, q), 120, wAV)
	rel(t, "seeded withdrawing pool's own state", glwbValue(t, m, 120, .7*av+.3*wAV).reserve, .7*a.reserve+.3*b.reserve, 1e-12)
}

// A GLWB record the streams cannot value is a record not valued, read
// before projecting when it names a design the contract does not have.
// A plain or partly withdrawing record is
// valued.
func TestCARVMGLWBRecordRefusal(t *testing.T) {
	basis := carvmBasisFile(t, "{fixed: 0.0425}", "{fixed: 0.05}", "issue_year", "")
	rb, err := NewStatutory(basis, false)
	if err != nil {
		t.Fatal(err)
	}
	fda := rb.ForProduct(projection.ProductFDA)
	rider := "{roll_up: {rate: 0.07, type: compound, years: 10, from: issue}, ratchet: none, withdrawal_pct_by_age: [{age: 55, value: 0.05}], utilization_by_age: [{age: 0, value: 0.0}]"
	one := assumptionsWith(t, "  contract:\n", "  contract:\n    glwb: "+rider+"}\n")
	designs := assumptionsWith(t, "  contract:\n", "  contract:\n    glwb:\n      - "+rider+", name: INC}\n")
	policy := func(exp *assumptions.Basis, mp projection.ModelPoint) func() (*assumptions.PolicyBasis, bool) {
		return func() (*assumptions.PolicyBasis, bool) {
			pb, err := exp.For(mp.Policy())
			return &pb, err == nil
		}
	}
	plain := d1MP()
	if r := fda.RecordRefusal(&plain, policy(one, plain)); r != nil {
		t.Errorf("a GLWB record refused: %v", r)
	}
	part := d1MP()
	part.AccountValue.GLWB.Utilized = 0.3
	if r := fda.RecordRefusal(&part, policy(one, part)); r != nil {
		t.Errorf("a partly started GLWB record refused: %v", r)
	}
	unknown := d1MP()
	unknown.AccountValue.GLWB.Rider = "OTHER"
	held := d1MP()
	held.AccountValue.GLWB.Rider = "INC"
	if r := fda.RecordRefusal(&held, policy(designs, held)); r != nil {
		t.Errorf("a record holding a listed design refused: %v", r)
	}
	for _, c := range []struct {
		name string
		mp   projection.ModelPoint
		exp  *assumptions.Basis
	}{{"unknown design", unknown, designs}} {
		r := fda.RecordRefusal(&c.mp, policy(c.exp, c.mp))
		if r == nil || r.Method != "CARVM reserve" || !strings.Contains(r.Feature, "GLWB") {
			t.Fatalf("%s: %+v, want a CARVM refusal", c.name, r)
		}
		if msg := r.Error(); strings.Contains(msg, "d1") || strings.Contains(msg, "glwb") || strings.Contains(msg, "account_value") || strings.Contains(r.Feature, "_") {
			t.Errorf("%s: the refusal names a record or a key: %q (%s)", c.name, msg, r.Feature)
		}
	}
}

// 5 (continued). Indexed, withdrawing against not yet: the same fund and
// base, the withdrawing record's one stream from the valuation point; with
// no fund and a richer base later, the record not yet withdrawing waits.
func TestCARVMGLWBIndexedStartedAgainstNot(t *testing.T) {
	q := glwbQ(50, 0.005, 1.09)
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	base := 100000.0
	value := func(gt projection.GLWBTerms) carvmValue {
		t.Helper()
		g := glwbRider([]assumptions.Step{{At: 0, Value: 0.05}}, assumptions.GLWBRollUp{Rate: 0.08, Type: assumptions.RollUpCompound, Years: 20, From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}, 0)
		p := glwbPolicy(t, g, gt, 60, 120, 0, 3, q)
		p.mp.FIA.Strategies = []string{"CAP"}
		v, err := p.indexedValue(120, 0, 0, 0, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	started := value(projection.GLWBTerms{WithdrawalsStarted: true, BenefitBase: &base})
	rel(t, "indexed withdrawing", started.reserve, lifeAnnuityImmediate(0.05*base, q, 10, glwbPlanA), 1e-12)
	not := value(projection.GLWBTerms{BenefitBase: &base})
	// Not yet: the base rolls 8% at each anniversary (to the twentieth);
	// the grid (three years) can start at the eleventh or the twelfth,
	// paying 5% of the base then from the next anniversary for life, at no
	// fund.
	w1 := (1 - q[10]) * lifeAnnuityImmediate(0.05*base*1.08*1.08, q, 11, glwbPlanA) / (1 + glwbPlanA)
	w2 := (1 - q[10]) * (1 - q[11]) * lifeAnnuityImmediate(0.05*base*1.08*1.08*1.08, q, 12, glwbPlanA) / math.Pow(1+glwbPlanA, 2)
	want, at := w1, 11.0
	if w2 > w1 {
		want, at = w2, 12
	}
	rel(t, "indexed not yet withdrawing", not.reserve, want, 1e-12)
	if !(not.reserve > started.reserve) {
		t.Errorf("waiting on an 8%% roll-up should be worth more: %v against %v", not.reserve, started.reserve)
	}
	checkBinding(t, "indexed not yet withdrawing", not.binding, not.years, projection.CARVMIncome, at)
}

// An indexed contract valued strategy by strategy: two halves of the same
// strategy, each at its share of the fund, the policy fee and the rider (its
// income and fee), add to the whole.
func TestCARVMGLWBIndexedStrategyShares(t *testing.T) {
	q := glwbQ(50, 0.005, 1.09)
	pricing := &ag35Pricing{riskFree: .04, volatility: .2, gridPoints: 64, integrationPoints: 32}
	base := 120.0
	g := glwbRider([]assumptions.Step{{At: 0, Value: 0.05}}, assumptions.GLWBRollUp{Rate: 0.06, Type: assumptions.RollUpCompound, Years: 20, From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}, 0.012)
	for _, gt := range []projection.GLWBTerms{{BenefitBase: &base}, {WithdrawalsStarted: true, BenefitBase: &base}} {
		p := glwbPolicy(t, g, gt, 60, 120, 100, 5, q)
		p.charges, p.fee = []float64{0.05, 0.04, 0.03}, 0.6
		p.mp.FIA.Strategies = []string{"CAP"}
		whole, err := p.indexedValue(120, 100, 0, 95, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
		if err != nil {
			t.Fatal(err)
		}
		sum := 0.0
		for _, w := range []float64{0.3, 0.7} {
			part := *p
			part.fee = p.fee * w
			part.streams = partStreams(p.streamsHook(), w)
			v, err := part.indexedValue(120, 100*w, 0, 95*w, capStrategy(), projection.IndexTerms{Months: 12}, 0, nil, pricing)
			if err != nil {
				t.Fatal(err)
			}
			sum += v.reserve
		}
		rel(t, "strategy shares added", sum, whole.reserve, 1e-12)
	}
}

// A strategy with no funds adds no reserve when strategies are valued separately.
func TestCARVMGLWBUnfundedStrategy(t *testing.T) {
	amount := 5000.0
	pricing := &ag35Pricing{riskFree: .04, gridPoints: 64, integrationPoints: 32}
	q := glwbQ(70, .001, 1.05)
	gt := projection.GLWBTerms{WithdrawalsStarted: true, GuaranteedAmount: &amount}
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{}, 0)
	for _, name := range []string{"different indices", "different terms"} {
		t.Run(name, func(t *testing.T) {
			a, b := capStrategy(), parStrategy(.6)
			a.IndexName, b.IndexName = "SPX", "NDX"
			if name == "different terms" {
				b.IndexName, b.TermMonths = a.IndexName, 24
			}
			strats := []*assumptions.PolicyFIAStrategy{a, b}
			sum, cf := strategiesContract(strats, []float64{1, 0})
			sum.ModelPoint.DurationMonths = 120
			fund := newStrategiesFund(strats, sum, cf, pricing)
			if fund.exact {
				t.Fatal("the strategies must be valued independently")
			}

			p := glwbPolicy(t, g, gt, 60, 120, 1, 30, q)
			p.mp.FIA = sum.ModelPoint.FIA
			got, err := fund.value(p, 0, 1, 0, 1)
			if err != nil {
				t.Fatal(err)
			}
			one := glwbPolicy(t, g, gt, 60, 120, 1, 30, q)
			one.mp.FIA.Strategies = []string{a.Name}
			want, err := one.indexedStreams(120, 1, 0, 1, a, ag35Term{IndexTerms: projection.IndexTerms{Months: 12}}, 0, nil, pricing)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Fatalf("with unfunded strategy: %+v, funded strategy alone: %+v", got, want)
			}
		})
	}
}

func TestCARVMGLWBUnfundedStrategyHasNoCharge(t *testing.T) {
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{}, .012)
	for _, feeOnAV := range []bool{false, true} {
		g.FeeOnAV = feeOnAV
		p := glwbPolicy(t, g, projection.GLWBTerms{}, 60, 120, 1, 10, glwbQ(50, .005, 1.09))
		if charge := partStreams(p.streamsHook(), 0).fundCharge(p); charge != nil {
			t.Errorf("unfunded strategy retains a rider fund charge (fee on AV: %v)", feeOnAV)
		}
	}
}

func TestCARVMGLWBIndexedExhaustedClosedForm(t *testing.T) {
	amount := 5000.0
	pricing := &ag35Pricing{riskFree: .04, gridPoints: 64, integrationPoints: 32}
	q := glwbQ(50, .005, 1.09)
	gt := projection.GLWBTerms{WithdrawalsStarted: true, GuaranteedAmount: &amount}
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{}, 0)
	want := lifeAnnuityImmediate(amount, q, 10, glwbPlanA)
	strats := []*assumptions.PolicyFIAStrategy{capStrategy(), parStrategy(.6), parStrategy(.5)}
	for i, index := range []string{"SPX", "NDX", "RUT"} {
		strats[i].IndexName = index
	}
	strats[2].FIAStrategy.Name = "PAR_RUT"
	for n := 1; n <= len(strats); n++ {
		sum, cf := strategiesContract(strats[:n], make([]float64, n))
		for i := range cf.FIA.Strategies {
			cf.FIA.Strategies[i].AV = make([]float64, 12)
		}
		sum.ModelPoint.DurationMonths = 120
		fund := newStrategiesFund(strats[:n], sum, cf, pricing)
		p := glwbPolicy(t, g, gt, 60, 120, 0, 10, q)
		p.mp.FIA = sum.ModelPoint.FIA
		open, err := fund.value(p, 0, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "exhausted opening indexed GLWB reserve", open.reserve, want, 1e-12)
		checkBinding(t, "exhausted opening indexed GLWB", open.binding, open.years, projection.CARVMIncome, 10)
		future, err := fund.value(p, 12, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "exhausted later indexed GLWB reserve", future.reserve, lifeAnnuityImmediate(amount, q, 11, glwbPlanA), 1e-12)
		if n != 2 {
			continue
		}
		// A complete allocation may include a zero share. A basis default
		// mapped to the held strategies may sum to less than one.
		for _, allocation := range [][]float64{{1, 0}, {.25, 0}, {0, 0}} {
			sum.ModelPoint.FIA.PremiumAllocation = allocation
			open, err := fund.value(p, 0, 0, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			rel(t, "exhausted indexed GLWB with opening premium allocation", open.reserve, want, 1e-12)
		}
		// A separate withdrawing pool derives shares from its own funds.
		p.streams.(*glwbStreams).strategyValues = []float64{0, 0}
		pool, err := fund.value(p, 0, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel(t, "exhausted indexed GLWB with pool shares", pool.reserve, want, 1e-12)
	}
}

func TestCARVMGLWBIndexedFundedStrategies(t *testing.T) {
	amount := 5000.0
	pricing := &ag35Pricing{riskFree: .04, gridPoints: 64, integrationPoints: 32}
	q := glwbQ(50, .005, 1.09)
	gt := projection.GLWBTerms{WithdrawalsStarted: true, GuaranteedAmount: &amount}
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, assumptions.GLWBRollUp{}, .012)
	a, b := capStrategy(), parStrategy(.6)
	a.IndexName, b.IndexName = "SPX", "NDX"
	strats := []*assumptions.PolicyFIAStrategy{a, b}
	sum, cf := strategiesContract(strats, []float64{25000, 75000})
	sum.ModelPoint.DurationMonths = 120
	fund := newStrategiesFund(strats, sum, cf, pricing)
	p := glwbPolicy(t, g, gt, 60, 120, 100000, 10, q)
	p.mp.FIA = sum.ModelPoint.FIA
	got, err := fund.value(p, 0, 100000, 0, 90000)
	if err != nil {
		t.Fatal(err)
	}
	// Capture the same two funded strategies on the pre-fix branch.
	want := carvmValue{reserve: 97673.60976153144, binding: projection.CARVMSurrender, years: 11}
	if got != want {
		t.Errorf("funded strategies: got %+v, want %+v", got, want)
	}
}

// A credited-interest roll-up valued midyear: the first anniversary takes
// the policy year's months before the valuation date too, at the declared
// rate in the guarantee period in progress and at the floor before it. A
// three-month guarantee period from month 6: months 0–6 at the 1% floor,
// 6–9 at the declared 5%, 9–12 at the floor.
func TestCARVMGLWBMidyearRollUpBoundary(t *testing.T) {
	ru := assumptions.GLWBRollUp{Type: assumptions.RollUpCreditedInterest, Multiplier: 1, Years: 1, From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}
	g := glwbRider([]assumptions.Step{{At: 0, Value: .05}}, ru, 0)
	p := glwbPolicy(t, g, projection.GLWBTerms{}, 60, 6, 100000, 20, glwbQ(50, .005, 1.09))
	p.guaranteeMonths = 3
	s := p.streamsHook().(*glwbStreams)
	s.init(p)
	s.guaranteedRate = .05
	want := math.Pow(1.05, 3.0/12)*math.Pow(1.01, 9.0/12) - 1
	rel(t, "midyear roll-up across a guarantee period boundary", s.rollUpCredit(p, 6, 12, 100000), want, 1e-12)
	// Past the first anniversary only the months after k count.
	rel(t, "second anniversary", s.rollUpCredit(p, 6, 24, 100000), math.Pow(1.01, 1)-1, 1e-12)
}
