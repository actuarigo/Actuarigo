package projection

import (
	"math"
	"testing"
)

// With lapse_at_horizon every policy still in force at the end of the last
// month lapses then, on every shipped line, in force at the valuation date
// or issued in the last month: none is in force at the end; the last
// month's lapses rise by the policies in force then and its surrenders by
// what they are paid, their value in force (with a participating policy's
// terminal dividend); no other month or column moves but the reserves; and
// the PV of surrenders rises by the payment discounted a full month,
// v^(n/12). Without the key nothing moves but Summary.Horizon.
func TestLapseAtHorizonPolicies(t *testing.T) {
	const months = 120
	for _, ln := range nbLines {
		t.Run(ln.name, func(t *testing.T) {
			bOff, mps := nbLoad(t, ln.basis, ln.layout, ln.data, ln.product)
			bOn, _ := nbLoad(t, ln.basis, ln.layout, ln.data, ln.product)
			bOn.LapseAtHorizon = true
			off, on := nbEngine(t, bOff, ln.product, nbValuation, months), nbEngine(t, bOn, ln.product, nbValuation, months)
			last := months - 1
			lapsed := 0
			for _, mp := range mps {
				for _, issue := range []bool{false, true} {
					if issue { // a new sale in the last month
						mp.AccountValue.Value = 0
						for i := range mp.FIA.Values {
							mp.FIA.Values[i] = 0
						}
						mp.IssueDate = off.PeriodStarts()[last]
					}
					ro, err := off.Project(mp)
					rn, errOn := on.Project(mp)
					if issue && skipInForceState(t, mp.ID, err, errOn) {
						continue
					}
					if err != nil || errOn != nil {
						t.Fatalf("%s: %v / %v", mp.ID, err, errOn)
					}
					h, ho := rn.Summary.Horizon, ro.Summary.Horizon
					if ho.Lapsed != 0 || ho.Paid != 0 || h.InForce != ho.InForce || h.Value != ho.Value {
						t.Fatalf("%s: horizon %+v off, %+v on", mp.ID, ho, h)
					}
					if rn.EndInForce != 0 || rn.Summary.EndETIInForce != 0 {
						t.Errorf("%s: %v in force at the end", mp.ID, rn.EndInForce)
					}
					if h.InForce > 0 {
						lapsed++
					}
					fo, fn := &ro.Flows, &rn.Flows
					if d := fn.Lapses[last] - fo.Lapses[last]; math.Abs(d-h.InForce) > 1e-9*math.Max(1, h.InForce) || h.Lapsed != h.InForce {
						t.Errorf("%s: lapses rise by %v, lapsed %v, want the %v in force", mp.ID, d, h.Lapsed, h.InForce)
					}
					if d := fn.Surrenders[last] - fo.Surrenders[last]; math.Abs(d-h.Paid) > 1e-9*math.Max(1, h.Paid) {
						t.Errorf("%s: surrenders rise by %v, want the %v paid", mp.ID, d, h.Paid)
					}
					if fn.Par == nil || fn.Product == ProductISWL {
						if h.Paid != h.Value {
							t.Errorf("%s: paid %v, want the value in force %v", mp.ID, h.Paid, h.Value)
						}
					} else if hp := fn.horizon; h.Paid < h.Value-hp.held || hp.held != 0 && !(hp.cash > 0) { // the month's dividend in cash, out of the value paid
						t.Errorf("%s: paid %v, below the value in force %v less %v paid in cash (%v)", mp.ID, h.Paid, h.Value, hp.held, hp.cash)
					}
					for m := 0; m < months; m++ {
						for _, c := range [][2][]float64{{fo.Premiums, fn.Premiums}, {fo.Expenses, fn.Expenses}, {fo.Commissions, fn.Commissions},
							{fo.PremiumTax, fn.PremiumTax}, {fo.DeathBenefits, fn.DeathBenefits}, {fo.CommissionChargebacks, fn.CommissionChargebacks}} {
							if c[0][m] != c[1][m] {
								t.Fatalf("%s: month %d: a premium, expense, commission or death benefit moved: %v to %v", mp.ID, m+1, c[0][m], c[1][m])
							}
						}
						if m < last && (fo.Lapses[m] != fn.Lapses[m] || fo.Surrenders[m] != fn.Surrenders[m] || fo.InForce[m] != fn.InForce[m]) {
							t.Fatalf("%s: month %d moved", mp.ID, m+1)
						}
					}
					want := ro.PV.Surrenders + h.Paid*on.discEnd
					if got := rn.PV.Surrenders; math.Abs(got-want) > 1e-9*math.Max(1, want) {
						t.Errorf("%s: PV of surrenders %v, want %v + %v × v^(n/12)", mp.ID, got, ro.PV.Surrenders, h.Paid)
					}
					if fn.AccountValue[last] != 0 || fn.CashValueInForce[last] != 0 {
						t.Errorf("%s: account value %v, cash value in force %v at the end", mp.ID, fn.AccountValue[last], fn.CashValueInForce[last])
					}
				}
			}
			if lapsed == 0 {
				t.Fatal("no policy in force at the horizon")
			}
		})
	}
}

// The net cash flow's PV month by month (PVNet) adds up to the PVs' net
// outgo less premiums, and the pv_cash_flows-style value at the start
// (ValueNetOutgo rolled back at the discount rate) to the PV of the net
// outgo, with the lapse at the horizon paid at the month-end.
func TestLapseAtHorizonPVNet(t *testing.T) {
	const months = 60
	for _, ln := range nbLines {
		t.Run(ln.name, func(t *testing.T) {
			b, mps := nbLoad(t, ln.basis, ln.layout, ln.data, ln.product)
			b.LapseAtHorizon = true
			e := nbEngine(t, b, ln.product, nbValuation, months)
			v := math.Pow(1+b.DiscountRate, -1.0/12)
			for _, mp := range mps {
				r, err := e.Project(mp)
				if err != nil {
					t.Fatal(err)
				}
				f := &r.Flows
				pvNet, back := 0.0, 0.0
				for m := months - 1; m >= 0; m-- {
					pvNet += f.PVNet(m)
					back = f.ValueNetOutgo(m, v) + v*back
				}
				want := r.PV.OutgoLessPremiums()
				if f.Loans != nil {
					want -= f.Loans.PVNetting - f.Loans.PVNewLoans
				}
				if math.Abs(-pvNet-want) > 1e-6*math.Max(1, math.Abs(want)) || math.Abs(back-want) > 1e-6*math.Max(1, math.Abs(want)) {
					t.Errorf("%s: PV net %v, rolled back %v, want %v", mp.ID, -pvNet, back, want)
				}
			}
		})
	}
}
