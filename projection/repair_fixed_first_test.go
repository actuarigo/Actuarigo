package projection

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Independent contract reference: at cash-flow timing, take charges and
// then loans from their selected pools, prioritising fixed funds where
// requested. Fixed balances then earn their own remaining-month interest.
// Rebalancing occurs at month-end and conserves the original total: indexed
// recipients receive exactly the resulting debit from fixed donors.
func repairFixedFirstReference(fixed []bool, month []RebalanceAccount, before []float64, charges, loan float64, chargesFirst, loansFirst bool) []float64 {
	post := make([]float64, len(month))
	for j, m := range month {
		post[j] = m.Start*m.GrowTo + m.In
	}
	take := func(amount float64, first bool) {
		for _, pool := range []int{0, 1} {
			total := 0.0
			for j, v := range post {
				if !first || fixed[j] == (pool == 0) {
					total += v
				}
			}
			paid := math.Min(amount, total)
			if total > 0 {
				for j := range post {
					if !first || fixed[j] == (pool == 0) {
						post[j] *= 1 - paid/total
					}
				}
			}
			amount -= paid
			if !first || amount <= 0 {
				return
			}
		}
	}
	take(charges, chargesFirst)
	take(loan, loansFirst)
	out := slices.Clone(before)
	debit, indexPre := 0.0, 0.0
	for j, m := range month {
		if fixed[j] {
			out[j] = post[j] * m.GrowAfter
			debit += before[j] - out[j]
		} else {
			indexPre += m.Start*m.GrowTo + m.In
		}
	}
	if indexPre > 0 {
		for j, m := range month {
			if !fixed[j] {
				out[j] += debit * (m.Start*m.GrowTo + m.In) / indexPre
			}
		}
	}
	return out
}

func TestRepairFixedFirstTimingAndPriority(t *testing.T) {
	for _, rates := range [][]float64{{0}, {.04}, {-.02}, {-.02, .06}} {
		for _, tau := range []float64{0, .5, 1} {
			for _, priority := range [][2]bool{{true, true}, {true, false}, {false, true}} {
				for _, charge := range []string{"none", "small", "belowFixed", "exactFixed", "hundred", "aboveFixed"} {
					for _, loan := range []float64{0, 50} {
						t.Run(fmt.Sprintf("rates%v/tau%g/priority%v/%s/loan%g", rates, tau, priority, charge, loan), func(t *testing.T) {
							var month []RebalanceAccount
							var fixed []bool
							f, total := 0.0, 0.0
							for _, rate := range rates {
								m := RebalanceAccount{Start: 100 / float64(len(rates)), GrowTo: math.Pow(1+rate, tau/12), GrowAfter: math.Pow(1+rate, (1-tau)/12)}
								month = append(month, m)
								fixed = append(fixed, true)
								f += m.Start * m.GrowTo
							}
							month = append(month, RebalanceAccount{Start: 3900, In: 10, GrowTo: 1, GrowAfter: 1}, RebalanceAccount{Start: 5990, GrowTo: 1, GrowAfter: 1})
							fixed = append(fixed, false, false)
							for _, m := range month {
								total += m.Start*m.GrowTo + m.In
							}
							d := map[string]float64{"none": 0, "small": 50, "belowFixed": .9999 * f, "exactFixed": f, "hundred": 100, "aboveFixed": f + 10}[charge]
							before := make([]float64, len(month))
							for j, m := range month {
								pre := m.Start*m.GrowTo + m.In
								afterCharges := pre * (1 - d/total)
								month[j].Loan = afterCharges * loan / (total - d)
								before[j] = (afterCharges - month[j].Loan) * m.GrowAfter
							}
							want := repairFixedFirstReference(fixed, month, before, d, loan, priority[0], priority[1])
							got := slices.Clone(before)
							r := fixedFirst{fixed: fixed, pre: make([]float64, len(month)), chargesFirst: priority[0], loansFirst: priority[1]}
							r.Rebalance(1, got, month)
							sumBefore, sumAfter, debit, credit := 0.0, 0.0, 0.0, 0.0
							for j, v := range got {
								if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
									t.Fatalf("account%d invalid balance %g", j, v)
								}
								if !near(v, want[j], 1e-8) {
									t.Errorf("account%d %g want independently timed balance %g", j, v, want[j])
								}
								sumBefore += before[j]
								sumAfter += v
								if fixed[j] {
									debit += before[j] - v
								} else {
									credit += v - before[j]
								}
							}
							if !near(sumBefore, sumAfter, 1e-9*math.Max(1, sumBefore)) {
								t.Errorf("conservation %g→%g", sumBefore, sumAfter)
							}
							if !near(debit, credit, 1e-10) {
								t.Errorf("donor debit %g recipient credit %g", debit, credit)
							}
						})
					}
				}
			}
		}
	}
}

func TestRepairFixedFirstZeroPools(t *testing.T) {
	for _, tc := range []struct {
		fixed []bool
		month []RebalanceAccount
		ends  []float64
	}{
		{nil, nil, nil},
		{[]bool{true, false}, []RebalanceAccount{{GrowTo: 1, GrowAfter: 1}, {Start: 100, GrowTo: 1, GrowAfter: 1}}, []float64{0, 50}},
		{[]bool{true, false}, []RebalanceAccount{{Start: 100, GrowTo: 1, GrowAfter: 1}, {GrowTo: 1, GrowAfter: 1}}, []float64{50, 0}},
		{[]bool{true, false}, []RebalanceAccount{{Start: 100, GrowTo: 1, GrowAfter: 1}, {Start: 100, GrowTo: 1, GrowAfter: 1}}, []float64{0, 0}},
	} {
		before := slices.Clone(tc.ends)
		r := fixedFirst{fixed: tc.fixed, pre: make([]float64, len(tc.ends)), chargesFirst: true, loansFirst: true}
		r.Rebalance(1, tc.ends, tc.month)
		if !slices.Equal(tc.ends, before) {
			t.Fatalf("empty pool changes balances: %v→%v", before, tc.ends)
		}
	}
}

func TestRepairIULFixedFirstNegativeRate(t *testing.T) {
	for _, rate := range []float64{-.02, 0, .04} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			fixed := fixedStrategy("FIX", rate)
			fixed.Floor = math.Min(rate, 0)
			b := iulFromUL(ulTestBasis(t, 0, 0), fixed, specifiedStrategy("IDX", 12, 0))
			u := b.IndexedUniversalLife.UL
			u.COIScalar = assumptions.Flat(0.0)
			u.PolicyFeeMonthly = assumptions.Flat(100.0)
			u.Per1000FaceMonthly = assumptions.Flat([]float64{})
			u.PremiumLoad = assumptions.Flat([]float64{})
			b.IndexedUniversalLife.ChargeSource = assumptions.ChargeFixedFirst
			mp := ulPoint(30, 10000)
			mp.PolicyCount = 1
			mp.ModalPremium = 0
			mp.FIA = FIATerms{Strategies: []string{"FIX", "IDX"}, Values: []float64{100, 9900}}
			r, err := Project(mp, b, Config{Product: ProductIUL, HorizonMonths: 2})
			if err != nil {
				t.Fatal(err)
			}
			// UL/IUL deduct at the monthiversary; the unit matrix also
			// covers the review's midpoint timing independently.
			g := math.Pow(1+rate, 1.0/12)
			before := []float64{99 * g, 9801}
			month := []RebalanceAccount{{Start: 100, GrowTo: 1, GrowAfter: g}, {Start: 9900, GrowTo: 1, GrowAfter: 1}}
			want := repairFixedFirstReference([]bool{true, false}, month, before, 100, 0, true, true)
			for j := range want {
				if got := r.Flows.FIA.Strategies[j].AV[0]; !near(got, want[j], 1e-8) {
					t.Errorf("strategy%d %g want %g", j, got, want[j])
				}
			}
			if !near(r.Flows.AccountValue[0], before[0]+before[1], 1e-8) {
				t.Fatalf("rebalancing total %g want %g", r.Flows.AccountValue[0], before[0]+before[1])
			}
		})
	}
}

// For a month with two strategies, no index term credit and enough fixed
// funds, charges are first deducted pro rata by the shared account module.
// The indexed share is then restored with the fixed donor's growth. This
// independently states the monthly economic expectation for legacy controls.
func repairFixedFirstIndexMonth(t *testing.T, cf *CashFlows, m int, preF, preI, growF, growI float64) float64 {
	t.Helper()
	d := (cf.PolicyFees[m] + cf.Per1000Charges[m] + cf.COICharges[m] + cf.MEFees[m] + cf.RiderFees[m] + cf.AssetFees[m] + cf.AVPartialWithdrawals[m]) / cf.InForce[m]
	if d > preF {
		t.Fatalf("month %d: reference requires fixed funds %g to cover deductions %g", m, preF, d)
	}
	return preI*growI + d*preI/(preF+preI)*(growF-growI)
}
