package projection

import (
	"context"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
)

// TestDeathCashValueByHand totals the cash value at death of three
// records by hand, one month each.
//
//   - Record A, past its surrender charge period: 1 death, death benefit
//     50,000, account value 20,000 and no charge, so a surrender would pay
//     20,000: min(50,000, 20,000) = 20,000.
//   - Record B, at a 25% charge: no deaths (its surrenders do not enter
//     the cash value at death): 0.
//   - Record C, in a month with no surrenders: 1 death, death benefit
//     10,000, account value 6,000 less a surrender charge of 2,000, so a
//     surrender would pay 4,000: min(10,000, 4,000) = 4,000.
//
// Month 1 holds A and B: 20,000 (not the surrender-weighted 17,000 a
// group's charge share would give). Month 2 holds C: 4,000 (not the whole
// 6,000 a month without surrenders would give). A traditional record
// (no surrender charges written) adds nothing.
func TestDeathCashValueByHand(t *testing.T) {
	e := &Engine{n: 2, deathCashValue: true}
	record := func(month int, deaths, benefits, paid float64, ul bool) *CashFlows {
		cf := &CashFlows{Deaths: make([]float64, 2), DeathBenefits: make([]float64, 2)}
		cf.Deaths[month], cf.DeathBenefits[month] = deaths, benefits
		res := &CashValueResult{PaidBeforeMVA: make([]float64, 2)}
		res.PaidBeforeMVA[month] = paid
		e.setDeathCash(cf, res)
		if ul {
			cf.written = grpUL
		}
		return cf
	}
	a := NewAggregate(2)
	addDeathCash(a, record(0, 1, 50000, 20000, true)) // A
	addDeathCash(a, record(0, 0, 0, 7500, true))      // B
	addDeathCash(a, record(1, 1, 10000, 4000, true))  // C
	addDeathCash(a, record(1, 1, 10000, 9000, false)) // traditional
	for m, want := range []float64{20000, 4000} {
		if got, ok := a.DeathCashValue(m); !ok || got != want {
			t.Errorf("month %d: cash value at death %v (totaled %v), want %v", m+1, got, ok, want)
		}
	}
	o := NewAggregate(2)
	o.mergeDeathCash(a.DeathCash)
	if got, _ := o.DeathCashValue(0); got != 20000 {
		t.Errorf("merged: month 1 %v, want 20,000", got)
	}
	if _, ok := NewAggregate(2).DeathCashValue(0); ok {
		t.Error("an aggregate not asked for the cash value at death says it totals it")
	}
}

// TestDeathCashValueUL runs a universal life record with no lapses (no
// surrenders in any month) under a surrender charge, the engine asked for
// the cash value at death, and checks each month's total against the
// record's own projection: deaths × min(death benefit per death, the cash
// value a surrender would pay), which is below the account value released
// while the charge runs. An engine not asked totals none.
func TestDeathCashValueUL(t *testing.T) {
	b := ulTestBasis(t, 0.01, 0)
	mp := ulPoint(12, 30000)
	const months = 48
	e, err := NewEngine(b, Config{Product: ProductUL, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	e.SetDeathCashValue(true)
	res, err := e.Run(context.Background(), NewSliceSource([]ModelPoint{mp}), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.Project(mp)
	if err != nil {
		t.Fatal(err)
	}
	f, a := r.Flows, res.Groups[TotalGroup]
	charged := 0
	for m := range months {
		want := 0.0
		if d := f.Deaths[m]; d > 0 {
			want = d * math.Min(f.DeathBenefits[m]/d, f.CashValue[m])
			if f.Surrenders[m] != 0 {
				t.Fatalf("month %d: surrenders %v, want none", m, f.Surrenders[m])
			}
			if want < f.DeathAV[m]-1e-6 {
				charged++
			}
		}
		if got, ok := a.DeathCashValue(m); !ok || math.Abs(got-want) > 1e-9*math.Max(1, want) {
			t.Fatalf("month %d: cash value at death %v (totaled %v), want %v", m, got, ok, want)
		}
	}
	if charged == 0 {
		t.Fatal("no month has a death under a surrender charge: the test does not exercise the charge")
	}
	e.SetDeathCashValue(false)
	res, err = e.Run(context.Background(), NewSliceSource([]ModelPoint{mp}), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Groups[TotalGroup].DeathCash != nil {
		t.Fatal("an engine not asked totals the cash value at death")
	}
}

// TestDeathCashValueGLWBPools: a GLWB cell half withdrawing is projected
// as a not-withdrawing pool and withdrawing pools merged into one record
// (mergePool); its cash value at death is the sum of its pools' own, so
// the cell's total equals its never-withdrawing and always-withdrawing
// cells' together. At duration 13 the surrender charge runs, so the cash
// value, not the death benefit, caps the deaths in some month (month 1:
// 321.419, where the not-withdrawing pool's cash value taken for every
// death gave 323.854).
func TestDeathCashValueGLWBPools(t *testing.T) {
	cell := func(util, count float64) (*Engine, ModelPoint) {
		e, mp := fdaPoolCell(t, util, count)
		mp.IssueDate, mp.DurationMonths = time.Time{}, 13 // undated: policy year 2, under its charge
		e.SetDeathCashValue(true)
		return e, mp
	}
	e, mp := cell(0.5, 10)
	eN, mpN := cell(0, 5)
	eW, mpW := cell(1, 5)
	got := total(t, e, mp)
	want := total(t, eN, mpN)
	want.Merge(total(t, eW, mpW))
	if d := nearDiff(reflect.ValueOf(got).Elem(), reflect.ValueOf(want).Elem(), "Aggregate", 1e-9, map[string]bool{"Records": true}); d != "" {
		t.Fatal(d)
	}
	capped := 0
	for m := range got.Len() {
		x, ok := got.DeathCashValue(m)
		if !ok {
			t.Fatal("the cell does not total the cash value at death")
		}
		if got.Deaths[m] > 0 && x < got.DeathBenefits[m]-1e-6 {
			capped++
		}
	}
	if capped == 0 {
		t.Fatal("no month's cash value at death is below the death benefits: the case does not test a surrender charge")
	}
}

// TestSurrenderMVAGains: one record credited 5% against a 3% market rate
// (positive adjustments) and one credited 1% (negative) in one group. The
// group's gains are the first record's alone, its MVA column nets both, and
// the horizon's lapse, which pays no adjustment, adds none.
func TestSurrenderMVAGains(t *testing.T) {
	b := fdaTestBasis(t, 0, 0.10, 0.03, []float64{0.05}, assumptions.AVMinimumCashValue{})
	b.LapseAtHorizon = true
	b.AccountValue.Crediting = assumptions.Flat(assumptions.AVCrediting{GuaranteeMonths: 60, Stub: rate(0.03), Issue: rate(0.03), Renewal: rate(0.03)})
	b.AccountValue.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{PeriodMonths: 60, Market: rate(0.03)})
	const months = 12
	e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: months})
	if err != nil {
		t.Fatal(err)
	}
	e.SetDeathCashValue(true)
	point := func(id string, credited float64) ModelPoint {
		mp := fdaPoint(12, 1000)
		mp.ID, mp.AccountValue.CreditedRate = id, &credited
		return mp
	}
	mps := []ModelPoint{point("gain", 0.05), point("loss", 0.01)}
	res, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a := res.Groups[TotalGroup]
	var flows [2][]float64
	for i, mp := range mps {
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		flows[i] = append([]float64(nil), r.Flows.MVA...)
	}
	for m := range months {
		gain, loss := flows[0][m], flows[1][m]
		if gain <= 0 || loss >= 0 {
			t.Fatalf("month %d: adjustments %v and %v, want one of each sign", m+1, gain, loss)
		}
		if got, ok := a.SurrenderMVAGain(m); !ok || !near(got, gain, 1e-9) || !near(a.AV.MVA[m], gain+loss, 1e-9) {
			t.Errorf("month %d: gains %v, MVA %v; want %v and %v", m+1, got, a.AV.MVA[m], gain, gain+loss)
		}
	}
	if _, ok := NewAggregate(1).SurrenderMVAGain(0); ok {
		t.Error("an aggregate not asked says it totals the gains")
	}
}

// surrenderGains runs the records and checks each month's gains are the
// records' own positive adjustments added (each from its projection alone,
// Flows.MVA: the case must hold no partial withdrawals' adjustments), and
// gives the gains and losses over all months.
func surrenderGains(t *testing.T, e *Engine, mps []ModelPoint) (gains, losses float64) {
	t.Helper()
	e.SetDeathCashValue(true)
	res, err := e.Run(context.Background(), NewSliceSource(mps), RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a := res.Groups[TotalGroup]
	want := make([]float64, a.Len())
	for _, mp := range mps {
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		for m, x := range r.Flows.MVA {
			want[m] += max(x, 0)
			gains += max(x, 0)
			losses += min(x, 0)
		}
	}
	for m, w := range want {
		if got, ok := a.SurrenderMVAGain(m); !ok || !near(got, w, 1e-9) {
			t.Fatalf("month %d: gains %v (totaled %v), want %v", m+1, got, ok, w)
		}
	}
	return gains, losses
}

// An indexed annuity: with a reference rate above the market's the
// adjustment is a gain, below it a loss, which totals none.
func TestSurrenderMVAGainsFIA(t *testing.T) {
	for _, c := range []struct {
		reference float64
		gain      bool
	}{{0.06, true}, {0.02, false}} {
		b := fiaTestBasis(t, 0, 0.10, specifiedStrategy("INDEX", 12, 0))
		b.FixedIndexedAnnuity.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{PeriodMonths: 72, ReferenceRate: &c.reference, Market: rate(0.04)})
		e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		gains, losses := surrenderGains(t, e, []ModelPoint{fiaPoint("p", 12, []string{"INDEX"}, []float64{1000})})
		if (gains > 1) != c.gain || (losses < -1) == c.gain {
			t.Errorf("reference %v: gains %v, losses %v", c.reference, gains, losses)
		}
	}
}

// Interest-sensitive whole life: the fixture's records against a market
// rate of 2.5%, between their credited rates, have adjustments of both signs.
func TestSurrenderMVAGainsISWL(t *testing.T) {
	e, mps := iswlMVAEngine(t, "iswl_mva_credited.yaml", false)
	e.basis.ISWL.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{Renews: true, Market: rate(0.025)})
	gains, losses := surrenderGains(t, e, mps)
	if gains < 1 || losses > -1 {
		t.Fatalf("gains %v, losses %v: the case does not hold both signs", gains, losses)
	}
}

// A GLWB cell half withdrawing totals the gains of its pools: the cell's
// are the never-withdrawing and always-withdrawing cells' together
// (mergePool), and none where the adjustment is a loss.
func TestSurrenderMVAGainsGLWBPools(t *testing.T) {
	for _, market := range []float64{0.001, 0.15} {
		cell := func(util, count float64) *Aggregate {
			e, mp := fdaPoolCell(t, util, count)
			mp.IssueDate, mp.DurationMonths = time.Time{}, 13
			e.basis.AccountValue.MVA = assumptions.Flat(&assumptions.AVMarketValueAdjustment{PeriodMonths: 12, Renews: true, Market: rate(market)})
			e.SetDeathCashValue(true)
			return total(t, e, mp)
		}
		got, never, always := cell(0.5, 10), cell(0, 5), cell(1, 5)
		gains, net := [2]float64{}, 0.0
		for m := range got.Len() {
			g, ok := got.SurrenderMVAGain(m)
			n, _ := never.SurrenderMVAGain(m)
			w, _ := always.SurrenderMVAGain(m)
			if !ok || !near(g, n+w, 1e-9) {
				t.Fatalf("market %v, month %d: gains %v, want %v + %v", market, m+1, g, n, w)
			}
			gains[0], gains[1], net = gains[0]+n, gains[1]+w, net+got.AV.MVA[m]
		}
		if gain := market < 0.05; gain != (gains[0] > 1 && gains[1] > 1) || gain != (net > 0) || !gain && gains != [2]float64{} {
			t.Errorf("market %v: the pools' gains %v, the cell's net adjustment %v", market, gains, net)
		}
	}
}
