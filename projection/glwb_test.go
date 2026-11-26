package projection

import (
	"context"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// glwbLine loads a GLWB test line: its basis, model points and engine.
func glwbLine(t *testing.T, product string, months int, edit func(g *assumptions.GLWB)) (*Engine, []ModelPoint) {
	t.Helper()
	path, layout, data := "../testdata/fia_glwb.yaml", "../testdata/inforce/actuarigo_fia_glwb.yaml", "../testdata/modelpoints_fia_glwb.csv"
	if product == ProductFDA {
		path, layout, data = "../testdata/fda_glwb.yaml", "../testdata/inforce/actuarigo_fda_glwb.yaml", "../testdata/modelpoints_fda_glwb.csv"
	}
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	var terms *assumptions.ContractTerms
	if product == ProductFDA {
		terms = &b.AccountValue.ContractTerms
	} else {
		terms = &b.FixedIndexedAnnuity.ContractTerms
	}
	if edit == nil {
		terms.GLWB = nil
	} else {
		g := *terms.GLWB
		edit(&g)
		terms.GLWB = &g
	}
	l, err := LoadInforceLayout(layout)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := ReadInforce(f, l, product)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, Config{Product: product, HorizonMonths: months, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	return e, mps
}

// noUtilisation has no contract withdrawing and no dynamic lapse.
func noUtilisation(fee float64) func(g *assumptions.GLWB) {
	return func(g *assumptions.GLWB) {
		g.ByPolicyYear, g.UtilisationByPolicyYear = true, assumptions.Flat([]float64{0})
		g.LapseFactor, g.FeePct = nil, fee
	}
}

// notStarted leaves the record's benefit base but not its started
// withdrawals, which would withdraw whatever the utilisation.
func notStarted(mp ModelPoint) ModelPoint {
	mp.AccountValue.GLWB.WithdrawalsStarted, mp.AccountValue.GLWB.StartAge = false, nil
	return mp
}

// feeRider charges given fees by projection month and does nothing else:
// the GLWB's fees without the GLWB.
type feeRider struct {
	start int
	fees  []float64
}

func (feeRider) Name() string                           { return "fees only" }
func (feeRider) KeepsInForce(GuaranteeState) bool       { return false }
func (feeRider) Observe(int, float64, float64, float64) {}
func (feeRider) BenefitBase(int) float64                { return 0 }
func (feeRider) GuaranteedWithdrawal(int) float64       { return 0 }
func (feeRider) Utilization(int) float64                { return 0 }
func (r feeRider) Fee(m int) float64                    { return r.fees[m-r.start] }
func (feeRider) LapseFactor(int, float64) float64       { return 1 }
func (feeRider) Paying(int) bool                        { return false }
func (feeRider) OnExhaustion(int)                       {}
func (r feeRider) clone(fees []float64) feeRider {
	return feeRider{r.start, append([]float64(nil), fees...)}
}
func flowsEqual(a, b *AccountValueFlows) bool {
	return reflect.DeepEqual(a.Total, b.Total) && reflect.DeepEqual(a.InForce, b.InForce) && reflect.DeepEqual(a.Deaths, b.Deaths) && reflect.DeepEqual(a.Surrenders, b.Surrenders) && reflect.DeepEqual(a.ZeroAVLapses, b.ZeroAVLapses) && reflect.DeepEqual(a.GuaranteedZeroAV, b.GuaranteedZeroAV)
}

// Identity 1: with nobody withdrawing, the rider changes the projection
// only through its fee: the same projection with a rider that charges just
// those fees is the same bit for bit, through to exhaustion (every
// contract then lapses, none withdrawing), and the company pays nothing.
func TestGLWBIdentityNoUtilisationOnlyTheFee(t *testing.T) {
	e := avEngine(t, 0.01, 0.05)
	c, b := avContract(), avBasis()
	b.PolicyFee = 30000 // so the account value is exhausted
	g := &assumptions.PolicyGLWB{GLWB: &assumptions.GLWB{RollUp: assumptions.GLWBRollUp{Rate: 0.06, Type: assumptions.RollUpCompound, Years: 10, From: assumptions.RollUpFromIssue},
		Ratchet: assumptions.RatchetAnnual, RatchetAfterWithdrawals: true, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata, FeePct: 0.01},
		WithdrawalPct: []assumptions.Step{{At: 0, Value: 0.05}}, UtilisationByAge: []assumptions.Step{{At: 0, Value: 0}}}
	lb, err := newGLWB(&c.ModelPoint, g, &assumptions.ContractTerms{}, "account_value", &b, e.n)
	if err != nil {
		t.Fatal(err)
	}
	b.LivingBenefit = lb
	with, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	r := lb.(*GLWB)
	if r.flows.ExhaustedMonth == 0 {
		t.Fatal("the account value was never exhausted")
	}
	b.LivingBenefit = feeRider{start: c.DurationMonths}.clone(r.fees)
	fees, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	if !flowsEqual(&with.Flows, &fees.Flows) || with.PV != fees.PV {
		t.Fatal("with no utilisation the rider changed more than its fee")
	}
	b.LivingBenefit = nil
	none, err := e.ProjectAccountValue(c, b)
	if err != nil {
		t.Fatal(err)
	}
	if none.PV.Fees >= with.PV.Fees {
		t.Fatalf("PV of fees %v with the rider, %v without", with.PV.Fees, none.PV.Fees)
	}
	for m, p := range r.pay {
		if p != 0 {
			t.Fatalf("month %d: paid %v with nobody withdrawing", m, p)
		}
	}
}

// Identity 2: with no fee and nobody withdrawing, the rider changes
// nothing: every column of every record, FIA and FDA, is bit for bit the
// line's without it; so too with every benefit-base feature of income FIAs
// set (a base bonus, a credited interest roll-up stacked on a rate, the
// income increase, income start conditions and an annual fee).
func TestGLWBIdentityNoFeeNoUtilisation(t *testing.T) {
	every := func(g *assumptions.GLWB) {
		noUtilisation(0)(g)
		g.BaseBonus, g.BaseBonusMonths = 0.35, 18
		g.RollUp = assumptions.GLWBRollUp{Rate: 0.02, Type: assumptions.RollUpCreditedInterest, Multiplier: 1.5, Years: 10, From: assumptions.RollUpFromIssue,
			UntilFirstWithdrawal: true}
		g.IncomeIncrease, g.IncomeAfterYears, g.IncomeMinAge, g.FeeAnnual = assumptions.IncomeIncreaseCredited, 10, 60, true
	}
	for _, c := range []struct {
		product string
		edit    func(*assumptions.GLWB)
	}{{ProductFIA, noUtilisation(0)}, {ProductFDA, noUtilisation(0)}, {ProductFIA, every}, {ProductFDA, every}} {
		product := c.product
		with, mps := glwbLine(t, product, 600, c.edit)
		without, _ := glwbLine(t, product, 600, nil)
		for _, mp := range mps {
			mp = notStarted(mp)
			a, err := with.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			if a.Flows.GLWB == nil {
				t.Fatalf("%s %s: no GLWB results", product, mp.ID)
			}
			mp.AccountValue.GLWB = GLWBTerms{}
			b, err := without.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			a.Flows.GLWB = nil
			a.Flows.written &^= grpAnnuity                                // the rider marks its payments' column, all 0 here
			a.Summary.ModelPoint.AccountValue.GLWB = GLWBTerms{}          // the record's own fields
			a.Summary.Deferred.Terms, b.Summary.Deferred.Terms = nil, nil // the contract terms, which hold the rider
			if a.Flows.cvs != nil && b.Flows.cvs != nil {
				a.Flows.cvs.flows.written = b.Flows.cvs.flows.written       // and the guarantee's columns of the account value buffer
				a.Flows.cvs.flows.steps, b.Flows.cvs.flows.steps = nil, nil // working space: the rider's step
			}
			if !reflect.DeepEqual(a.Flows, b.Flows) || !reflect.DeepEqual(a.Summary, b.Summary) {
				va, vb := reflect.ValueOf(a.Flows), reflect.ValueOf(b.Flows)
				for i := range va.NumField() {
					if va.Type().Field(i).IsExported() && !reflect.DeepEqual(va.Field(i).Interface(), vb.Field(i).Interface()) {
						t.Logf("%s %s: %s differs", product, mp.ID, va.Type().Field(i).Name)
					}
				}
				t.Errorf("%s %s: a rider with no fee and no utilisation changed the projection", product, mp.ID)
			}
		}
	}
}

// Identity 3: a cell whose account value is never exhausted gets nothing
// through AnnuityPayments; one that is, nothing before the month it runs
// out. Over ten years most cells keep their account value.
func TestGLWBIdentityNoPaymentsBeforeExhaustion(t *testing.T) {
	never := 0
	for _, product := range []string{ProductFIA, ProductFDA} {
		e, mps := glwbLine(t, product, 120, func(*assumptions.GLWB) {})
		for _, mp := range mps {
			r, err := e.Project(mp)
			if err != nil {
				t.Fatal(err)
			}
			g := r.Flows.GLWB
			// A record withdrawing at a zero account value at the valuation
			// date is paid from month 1.
			fromStart := mp.AccountValue.GLWB.WithdrawalsStarted && mp.AccountValue.Value == 0
			if g.ExhaustedMonth == 0 && !fromStart {
				never++
			}
			for m, p := range r.Flows.AnnuityPayments {
				if !fromStart && (g.ExhaustedMonth == 0 || m < g.ExhaustedMonth-1) && p != 0 {
					t.Errorf("%s %s: annuity payment %v in month %d, before any exhaustion (month %d)", product, mp.ID, p, m+1, g.ExhaustedMonth)
				}
				if p != g.Payments[m] {
					t.Errorf("%s %s: annuity payments and glwb payments differ in month %d", product, mp.ID, m+1)
				}
			}
		}
	}
	if never == 0 {
		t.Fatal("no test cell keeps its account value")
	}
}

// Identity 4: a cell whose account value runs out in month m keeps the
// withdrawing share u of the contracts left then (a partially utilised
// cell's withdrawing pool runs out alone, and the rest keep their value:
// nobody lapses); pays in month m what the
// account value could not of the month's guaranteed withdrawal, and from
// m + 1 the guaranteed amount × efficiency for life; the PV of the
// payments from m + 1 is an immediate life annuity on those kept at the
// line's mortality, in closed form from the monthly q.
func TestGLWBIdentityLifetimePayments(t *testing.T) {
	for _, c := range []struct {
		product, id string
		started     bool
		value, base float64 // per policy; 0 keeps the record's
	}{
		{ProductFIA, "EXHAUST_M75", true, 0, 0},
		{ProductFIA, "MONEYNESS_M70", false, 5000, 180000}, // u = 0.5 at exhaustion
		{ProductFDA, "EXHAUST_M78", true, 0, 0},
	} {
		e, mps := glwbLine(t, c.product, 600, func(*assumptions.GLWB) {})
		var mp ModelPoint
		for _, x := range mps {
			if x.ID == c.id {
				mp = x
			}
		}
		if c.value > 0 {
			k := c.value / mp.AccountValue.Value
			mp.AccountValue.Value = c.value
			for i := range mp.FIA.Values {
				mp.FIA.Values[i] *= k
			}
			mp.AccountValue.GLWB.BenefitBase = &c.base
		}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		f, g := &r.Flows, r.Flows.GLWB
		m := g.ExhaustedMonth - 1
		if m < 0 {
			t.Fatalf("%s: never exhausted", c.id)
		}
		u := g.KeptShare
		if c.started != (u == 1) || u <= 0 {
			t.Fatalf("%s: kept share %v at exhaustion", c.id, u)
		}
		if !c.started {
			// Two pools (glwbpools.go): only the withdrawing pool runs out;
			// nobody lapses with nothing, and the share kept at a zero account
			// value is the withdrawing pool's share of those left.
			left := f.InForce[m] - f.Deaths[m] - f.Lapses[m] - f.Annuitizations[m]
			if math.Abs(f.InForce[m+1]-left) > 1e-12*left || math.Abs(u-g.ZeroAV[m]/left) > 1e-12 || u >= 1 {
				t.Fatalf("%s: %v in force after exhaustion, %v left; kept share %v, %v at a zero account value", c.id, f.InForce[m+1], left, u, g.ZeroAV[m])
			}
			continue
		}
		// Month m's decrements: deaths, surrenders at the month's rate, then
		// annuitizations; the withdrawing share of those left stays.
		surrenders := (f.InForce[m] - f.Deaths[m]) * f.WxMonthly[m]
		if want := u * (f.InForce[m] - f.Deaths[m] - surrenders - f.Annuitizations[m]); math.Abs(f.InForce[m+1]-want) > 1e-9*want {
			t.Fatalf("%s: %v in force after exhaustion, want the withdrawing share %v of those left: %v", c.id, f.InForce[m+1], u, want)
		}
		exhaustionPay := g.GuaranteedAmount[m] * efficiency(e) / 12
		// The FIA control stops rolling up when withdrawals start. FDA's
		// EXHAUST_M78 instead has 110,000 opening base, 5.5% income, 90%
		// efficiency and 5% compound growth at months 12, 24, ..., 60.
		// Derive FDA's amount independently rather than freezing its
		// observed guarantee at exhaustion.
		payAt := func(month int) float64 {
			if c.product == ProductFDA {
				return 110000 * 0.055 * 0.9 / 12 * math.Pow(1.05, float64(min((month+1)/12, 5)))
			}
			return exhaustionPay
		}
		pay := payAt(m)
		if c.product == ProductFDA {
			if want := pay * 12 / 0.9; math.Abs(g.GuaranteedAmount[m]-want) > 1e-9*want {
				t.Fatalf("%s: guarantee at exhaustion %v, contract %v", c.id, g.GuaranteedAmount[m], want)
			}
		}
		v := math.Pow(1+e.basis.DiscountRate, -1.0/12)
		// In month m the company pays what the account value could not of
		// that month's guaranteed withdrawal: with what the account paid,
		// the guaranteed amount on the contracts in force at the start of
		// the month (to the month's own excess reduction, a part in a
		// thousand at most here; check/independent_glwb.py checks it
		// exactly).
		if owed := f.InForce[m] * u * pay; f.AnnuityPayments[m] <= 0 || math.Abs(f.AnnuityPayments[m]+g.Withdrawals[m]-owed) > 1e-3*owed {
			t.Fatalf("%s: month %d paid %v and withdrew %v, want %v together", c.id, m+1, f.AnnuityPayments[m], g.Withdrawals[m], owed)
		}
		lives, pv := f.InForce[m+1], f.AnnuityPayments[m]*math.Pow(1+e.basis.DiscountRate, -(float64(m)+e.tau)/12)
		for t2 := m + 1; t2 < len(f.InForce); t2++ {
			pay := payAt(t2)
			if math.Abs(f.InForce[t2]-lives) > 1e-9*lives {
				t.Fatalf("%s: month %d in force %v, want %v from mortality alone", c.id, t2+1, f.InForce[t2], lives)
			}
			if math.Abs(f.AnnuityPayments[t2]-lives*pay) > 1e-9*lives*pay {
				t.Fatalf("%s: month %d paid %v, want %v", c.id, t2+1, f.AnnuityPayments[t2], lives*pay)
			}
			pv += lives * pay * math.Pow(v, float64(t2)+e.tau)
			lives *= 1 - f.QxMonthly[t2]
		}
		if math.Abs(g.PVPayments-pv) > 1e-9*pv || math.Abs(r.Summary.PV.AnnuityPayments-pv) > 1e-9*pv {
			t.Fatalf("%s: PV of payments %v (summary %v), closed form %v", c.id, g.PVPayments, r.Summary.PV.AnnuityPayments, pv)
		}
	}
}

// efficiency is the line's GLWB efficiency.
func efficiency(e *Engine) float64 {
	if f := e.basis.FixedIndexedAnnuity; f != nil {
		return f.GLWB.Efficiency
	}
	return e.basis.AccountValue.GLWB.Efficiency
}

// The rider's events month by month, against hand calculations.
func TestGLWBMechanics(t *testing.T) {
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
	rider := func(excess assumptions.GLWBExcess) *GLWB {
		mp := ModelPoint{ID: "X", IssueAge: 60, DurationMonths: 11, AccountValue: AccountValueTerms{Value: 100000}}
		g := &assumptions.PolicyGLWB{GLWB: &assumptions.GLWB{RollUp: assumptions.GLWBRollUp{Rate: 0.05, Type: assumptions.RollUpCompound, Years: 10,
			From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}, Ratchet: assumptions.RatchetAnnual, RatchetAfterWithdrawals: true,
			Efficiency: 1, ExcessTreatment: excess, FeePct: 0.01, LapseFactor: []assumptions.Step{{At: 1, Value: 1}, {At: 1.5, Value: 0.5}}},
			WithdrawalPct:    []assumptions.Step{{At: 0, Value: 0.04}, {At: 61, Value: 0.05}},
			UtilisationByAge: []assumptions.Step{{At: 0, Value: 0}, {At: 61, Value: 0.5}}}
		lb, err := newGLWB(&mp, g, &assumptions.ContractTerms{}, "account_value", &AccountValueBasis{}, 30)
		if err != nil {
			t.Fatal(err)
		}
		return lb.(*GLWB)
	}
	r := rider(assumptions.ExcessProRata)
	// Month 0 (policy month 11, age 60): nobody withdrawing; the fee on the base.
	r.Observe(11, 100000, 0, 0)
	near("fee", r.Fee(11), 0.01*100000/12)
	near("withdrawal", r.GuaranteedWithdrawal(11)*r.Utilization(11), 0)
	// Month 1, the anniversary at age 61: compound roll-up, no ratchet (AV
	// below the base); half start, at 5% of the rolled-up base.
	r.Observe(12, 90000, 0, 0)
	near("base", r.BenefitBase(12), 105000)
	near("guaranteed per withdrawing contract", r.GuaranteedWithdrawal(12), 0.05*105000/12)
	near("withdrawal", r.GuaranteedWithdrawal(12)*r.Utilization(12), 0.5*0.05*105000/12)
	near("fee", r.Fee(12), 0.01*105000/12)
	near("moneyness 1.17", livingLapse(r, 12, 0.01, moneyness(r.BenefitBase(12), 90000)), 0.01)     // in [1, 1.5): factor 1
	near("moneyness 1.75", livingLapse(r, 12, 0.01, moneyness(r.BenefitBase(12), 60000)), 0.01*0.5) // at or above 1.5: 0.5
	// Month 2: a basis withdrawal of 800, all excess for a contract not
	// withdrawing, all excess too for one withdrawing at full efficiency:
	// pro rata on the account value before (and after the guaranteed amount).
	r.Observe(13, 80000, 0, 800)
	b := 105000 * (1 - 800.0/80000)
	s := 0.5 * 105000 * (1 - 800/(80000-0.05*105000/12))
	near("base after excess", r.BenefitBase(13), 0.5*b+s)
	near("withdrawal before the excess", r.GuaranteedWithdrawal(13)*12, 0.05*105000)
	near("guaranteed after excess", r.flows.GuaranteedAmount[13-11], 0.05*s/0.5)

	// Dollar for dollar takes the excess off each base.
	d := rider(assumptions.ExcessDollarForDollar)
	d.Observe(11, 100000, 0, 0)
	d.Observe(12, 90000, 0, 0)
	d.Observe(13, 80000, 0, 800)
	near("base after excess", d.BenefitBase(13), 0.5*(105000-800)+0.5*(105000-800))
	near("guaranteed after excess", d.flows.GuaranteedAmount[13-11], 0.05*(105000-800))

	// The next anniversary: the base not yet withdrawing rolls up; the
	// withdrawing share does not (until_first_withdrawal), and both ratchet
	// to an account value above them.
	for m := 14; m < 24; m++ {
		d.Observe(m, 80000, 0, 0)
	}
	d.Observe(24, 120000, 0, 0)
	near("base after ratchet", d.BenefitBase(24), 120000)
	near("guaranteed after ratchet", d.GuaranteedWithdrawal(24)*12, 0.05*120000)
	// Exhaustion keeps the withdrawing half; then the company pays.
	d.OnExhaustion(25)
	if k := d.KeptShare(GuaranteeState{PolicyMonth: 25}); k != 0.5 {
		t.Fatalf("kept share %v, want 0.5", k)
	}
	d.Observe(26, 0, 0, 0)
	if !d.Paying(26) || d.Fee(26) != 0 || d.GuaranteedWithdrawal(26) != 0 || livingLapse(d, 26, 0.01, moneyness(d.BenefitBase(26), 0)) != 0 || livingAnnuitization(d, 26, 0.001) != 0 {
		t.Fatal("at a zero account value the company pays, with no fee, withdrawal, surrender or annuitization")
	}
	near("payment", d.pay[26-11], 0.05*120000/12)
	if k := d.KeptShare(GuaranteeState{PolicyMonth: 26}); k != 1 {
		t.Fatalf("kept share after exhaustion %v, want 1", k)
	}
}

// A record's glwb_ fields need a rider in the basis, and a start age no
// later than the valuation date.
func TestGLWBRecordChecks(t *testing.T) {
	e, mps := glwbLine(t, ProductFIA, 12, nil)
	if _, err := e.Project(mps[0]); err == nil || !strings.Contains(err.Error(), "the basis has no fixed_indexed_annuity.contract.glwb") {
		t.Fatalf("err %v", err)
	}
	e, mps = glwbLine(t, ProductFIA, 12, func(*assumptions.GLWB) {})
	mp := mps[1] // STARTED_M68, attained 68
	late := 70
	mp.AccountValue.GLWB.StartAge = &late
	if _, err := e.Project(mp); err == nil || !strings.Contains(err.Error(), "glwb_start_age 70 is above the attained age 68") {
		t.Fatalf("err %v", err)
	}
	mp = mps[0]
	mp.AccountValue.GLWB.StartAge = &late
	if err := mp.Validate(); err == nil || !strings.Contains(err.Error(), "needs glwb_withdrawals_started Y") {
		t.Fatalf("err %v", err)
	}
}

// GLWB records whose benefit base is their account value merge in
// proportion to it (with no minimum cash value or policy fee), and the
// totals, the rider's payments included, are those of the records
// projected one by one; records with a benefit base of their own merge
// only when identical.
func TestGroupGLWB(t *testing.T) {
	e, mps := glwbLine(t, ProductFDA, 600, func(*assumptions.GLWB) {})
	e.basis.AccountValue.MinimumCashValue = assumptions.MinimumCashValueTerms{}
	var rollup, started ModelPoint
	for _, mp := range mps {
		switch mp.ID {
		case "ROLLUP_M60":
			rollup = mp
		case "STARTED_F70":
			started = mp
		}
	}
	scaled := func(mp ModelPoint, id string, k, count float64) ModelPoint {
		mp.ID, mp.PolicyCount, mp.AccountValue.Value, mp.ModalPremium = id, count, mp.AccountValue.Value*k, mp.ModalPremium*k
		mp.AccountValue.MinimumCashValue = nil // the basis here has none
		return mp
	}
	set := []ModelPoint{scaled(rollup, "a", 1, 50), scaled(rollup, "b", 0.5, 10), scaled(rollup, "c", 2.5, 3),
		scaled(started, "d", 1, 20), scaled(started, "e", 0.7, 5)}
	if n := grouped(t, e, set); n != 3 {
		t.Fatalf("%d model points, want 3", n)
	}
	run := func(src Source) *Aggregate {
		r, err := e.Run(context.Background(), src, RunOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return r.Groups[TotalGroup]
	}
	src, err := e.Group(NewSliceSource(set), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	g, w := run(src).GLWB, run(NewSliceSource(set)).GLWB
	if w == nil || w.PVPayments <= 0 || math.Abs(g.PVPayments-w.PVPayments) > 1e-9*w.PVPayments {
		t.Fatalf("PV of GLWB payments grouped %v, seriatim %v", g, w)
	}
}

// incomeFIA projects one FIA contract issued on the valuation date (age
// 55, one policy, no mortality or lapse, τ = 0) with a single premium in
// one fixed strategy at rate, and the rider g (withdrawal 6.4% at 65).
func incomeFIA(t *testing.T, rate float64, premium float64, months int, g assumptions.GLWB) (Result, *GLWBFlows) {
	t.Helper()
	s := fixedStrategy("FIX", rate)
	ceiling := 1.0 // over the default 20%: a test declares 30%
	s.Ceiling = &ceiling
	b := fiaTestBasis(t, 0, 0, s)
	g.WithdrawalPct = assumptions.Flat([]assumptions.Step{{At: 55, Value: 0.05}, {At: 65, Value: 0.064}})
	if g.ExcessTreatment == "" {
		g.Ratchet, g.RatchetAfterWithdrawals, g.Efficiency, g.ExcessTreatment = assumptions.RatchetAnnual, true, 1, assumptions.ExcessProRata
	}
	if g.BaseBonusMonths == 0 {
		g.BaseBonusMonths = 12
	}
	if g.IncomeIncrease == "" {
		g.IncomeIncrease = assumptions.IncomeIncreaseNone
	}
	b.FixedIndexedAnnuity.GLWB = &g
	mp := fiaPoint("X", 0, []string{"FIX"}, []float64{0})
	mp.IssueAge, mp.PolicyCount, mp.ModalPremium = 55, 1, premium
	tau := 0.0
	r, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: months, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	return r, r.Flows.GLWB
}

// TestGLWBPublishedExample reproduces a published income rider's example
// (an indexed annuity's GLWB brochure): $200,000 at 55, a 10% simple roll-up for 10
// years, 6.4% at 65 and a fee of 1% of the benefit base a year: a base of
// $400,000 at the tenth anniversary, $25,600 a year ($2,133.33 a month), a
// year-1 fee of $2,000 (4,000 in year 11), and $25,600 a year for life
// once the account value runs out; with the fee taken monthly or, as
// the brochure's product takes it, once at the end of each contract year.
func TestGLWBPublishedExample(t *testing.T) {
	for _, annual := range []bool{false, true} {
		g := assumptions.GLWB{RollUp: assumptions.GLWBRollUp{Rate: 0.10, Type: assumptions.RollUpSimple, Years: 10, From: assumptions.RollUpFromIssue,
			UntilFirstWithdrawal: true}, ByPolicyYear: true,
			UtilisationByPolicyYear: assumptions.Flat([]float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}), FeePct: 0.01, FeeAnnual: annual}
		r, f := incomeFIA(t, 0, 200000, 600, g)
		near := func(what string, got, want float64) {
			t.Helper()
			if math.Abs(got-want) > 1e-7*math.Max(1, math.Abs(want)) {
				t.Errorf("annual fee %v: %s = %v, want %v", annual, what, got, want)
			}
		}
		yearFee := func(y int) float64 {
			s := 0.0
			for m := 12 * (y - 1); m < 12*y; m++ {
				s += f.Fees[m]
			}
			return s
		}
		near("benefit base in month 121", f.BenefitBase[120], 400000)
		near("guaranteed amount", f.GuaranteedAmount[120], 25600)
		near("rider withdrawal in month 121", f.Withdrawals[120], 25600.0/12)
		near("fee in year 1", yearFee(1), 2000)
		near("fee in year 11", yearFee(11), 4000)
		if annual && (f.Fees[0] != 0 || f.Fees[11] == 0) {
			t.Errorf("an annual fee is taken in the last month of the year: %v, %v", f.Fees[0], f.Fees[11])
		}
		x := f.ExhaustedMonth
		if x == 0 {
			t.Fatalf("annual fee %v: the account value never ran out", annual)
		}
		for m := x; m < x+24; m++ {
			near("annuity payments after exhaustion", r.Flows.AnnuityPayments[m], 25600.0/12)
			near("fee after exhaustion", f.Fees[m], 0)
		}
	}
}

// The benefit-base features of income FIAs, against hand calculations.
func TestGLWBIncomeFeatures(t *testing.T) {
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}
	none := assumptions.Flat([]float64{0})
	// A 35% bonus on the first year's premiums goes to the base, not the
	// account value (a published income annuity's bonus: $100,000 → a base of
	// $135,000 at issue).
	r, f := incomeFIA(t, 0, 100000, 24, assumptions.GLWB{ByPolicyYear: true, UtilisationByPolicyYear: none, BaseBonus: 0.35})
	near("base at issue", f.BenefitBase[0], 135000)
	near("account value at issue", r.Flows.AccountValue[0], 100000)
	// Credited interest multiple: an account credited 4% and a multiplier
	// of 1.5 take the base × 1.06 at the anniversary; with a 2% fixed
	// rate stacked on it, × 1.08.
	for _, c := range []struct{ rate, want float64 }{{0, 1.06}, {0.02, 1.08}} {
		g := assumptions.GLWB{RollUp: assumptions.GLWBRollUp{Rate: c.rate, Type: assumptions.RollUpCreditedInterest, Multiplier: 1.5, Years: 10,
			From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true}, Ratchet: assumptions.RatchetNone, Efficiency: 1,
			ExcessTreatment: assumptions.ExcessProRata, ByPolicyYear: true, UtilisationByPolicyYear: none}
		_, f = incomeFIA(t, 0.04, 100000, 24, g)
		near("base after a 4% year", f.BenefitBase[12], 100000*c.want)
	}
	// Income increase: withdrawing from issue, the income rises by the
	// year's credited rate (× 1.5 with the credited roll-up's multiplier);
	// without, it stays.
	all := assumptions.Flat([]float64{1})
	for _, c := range []struct {
		g    assumptions.GLWB
		want float64
	}{
		{assumptions.GLWB{ByPolicyYear: true, UtilisationByPolicyYear: all, IncomeIncrease: assumptions.IncomeIncreaseCredited}, 1.04},
		{assumptions.GLWB{RollUp: assumptions.GLWBRollUp{Type: assumptions.RollUpCreditedInterest, Multiplier: 1.5, Years: 10, From: assumptions.RollUpFromIssue,
			UntilFirstWithdrawal: true}, ByPolicyYear: true, UtilisationByPolicyYear: all, IncomeIncrease: assumptions.IncomeIncreaseCredited}, 1.06},
		{assumptions.GLWB{ByPolicyYear: true, UtilisationByPolicyYear: all}, 1},
	} {
		c.g.Ratchet, c.g.Efficiency, c.g.ExcessTreatment = assumptions.RatchetNone, 1, assumptions.ExcessProRata
		r, f = incomeFIA(t, 0.04, 100000, 24, c.g)
		// The credited rate is on the account value at τ, after the
		// withdrawal: 4% a year whatever is withdrawn.
		near("income after a 4% year", f.GuaranteedAmount[12], 0.05*100000*c.want)
	}
	// The ratchet after withdrawals and the income increase on the same
	// anniversary: the income rises by the larger, never by both.
	g := assumptions.GLWB{Ratchet: assumptions.RatchetAnnual, RatchetAfterWithdrawals: true, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
		ByPolicyYear: true, UtilisationByPolicyYear: all, IncomeIncrease: assumptions.IncomeIncreaseCredited}
	r, f = incomeFIA(t, 0.30, 100000, 24, g)
	av := r.Flows.AccountValue[11]
	if av <= 100000 || av >= 130000 {
		t.Fatalf("account value %v: the ratchet should step up, by less than the increase", av)
	}
	near("income after a ratchet and a larger increase", f.GuaranteedAmount[12], 0.05*100000*math.Max(1.30, av/100000))
	near("base after the ratchet", f.BenefitBase[12], av)
	// With half the credited rate (a credited roll-up's multiplier of 0.5
	// and no roll-up years), the ratchet is the larger.
	g.RollUp = assumptions.GLWBRollUp{Type: assumptions.RollUpCreditedInterest, Multiplier: 0.5, UntilFirstWithdrawal: true, From: assumptions.RollUpFromIssue}
	r, f = incomeFIA(t, 0.30, 100000, 24, g)
	av = r.Flows.AccountValue[11]
	near("income after a ratchet above the increase", f.GuaranteedAmount[12], 0.05*av)
	// Income available after 2 policy years and from age 58: nobody starts
	// before both, whatever the table says.
	g = assumptions.GLWB{Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata, ByPolicyYear: true,
		UtilisationByPolicyYear: assumptions.Flat([]float64{0.2, 0.4, 0.6, 0.8, 1}), IncomeAfterYears: 2, IncomeMinAge: 58}
	_, f = incomeFIA(t, 0, 100000, 60, g)
	for m, u := range map[int]float64{0: 0, 23: 0, 24: 0, 35: 0, 36: 0.8, 48: 1} {
		near("utilisation in month "+itoa(m), f.Utilisation[m], u)
	}
	// A record withdrawing against those conditions is an error.
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0))
	g.WithdrawalPct = assumptions.Flat([]assumptions.Step{{At: 55, Value: 0.05}})
	b.FixedIndexedAnnuity.GLWB = &g
	for _, c := range []struct {
		age, dur int
		want     string
	}{
		{57, 36, "glwb_withdrawals_started Y from age 57, below the basis' fixed_indexed_annuity.contract.glwb.income_available.min_age 58"},
		{60, 12, "glwb_withdrawals_started Y 12 months after issue, before the basis' fixed_indexed_annuity.contract.glwb.income_available.after_policy_years 2"},
	} {
		mp := fiaPoint("S", c.dur, []string{"FIX"}, []float64{1000})
		mp.IssueAge, mp.AccountValue.GLWB.WithdrawalsStarted = c.age-c.dur/12, true
		if _, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: 12}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("err %v, want mention of %q", err, c.want)
		}
	}
}
