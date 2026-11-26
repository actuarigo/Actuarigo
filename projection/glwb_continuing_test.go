package projection

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

func continuingRollUp(t *testing.T) *assumptions.GLWB {
	basisPath, err := filepath.Abs("../testdata/fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf(`format_version: 2
extends: %s
fixed_indexed_annuity:
  contract:
    glwb:
      roll_up: {rate: 0.10, type: compound, years: 10, from: issue, until_first_withdrawal: false}
      ratchet: none
      withdrawal_pct_by_age: [{age: 0, value: 0.10}]
      utilisation_by_age: [{age: 0, value: 1}]
      efficiency: 1
      fee_pct: 0
      lapse_factor_by_moneyness: []
`, basisPath)
	path := filepath.Join(t.TempDir(), "rollup.yaml")
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("YAML accepted fixed 10% rollup until_first_withdrawal:false")
	return b.FixedIndexedAnnuity.GLWB
}

func TestFIARollUpAfterExhaustion(t *testing.T) {
	for _, value := range []float64{1, 1000000} {
		b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0))
		b.FixedIndexedAnnuity.GLWB = continuingRollUp(t)
		mp := fiaPoint("ROLL", 13, []string{"FIX"}, []float64{value})
		mp.PolicyCount, mp.PaidMonths = 1, 14
		base := 100000.0
		mp.AccountValue.GLWB = GLWBTerms{BenefitBase: &base, WithdrawalsStarted: true}
		r, err := Project(mp, b, Config{Product: ProductFIA, HorizonMonths: 24})
		if err != nil {
			t.Fatal(err)
		}
		g := r.Flows.GLWB
		t.Logf("opening_AV=%.0f exhausted_month=%d month12_base=%.9f month12_guaranteed=%.9f month12_company_payment=%.9f", value, g.ExhaustedMonth, g.BenefitBase[11], g.GuaranteedAmount[11], g.Payments[11])
		for _, want := range []struct {
			month        int
			base, annual float64
		}{{11, 100000, 10000}, {12, 110000, 11000}, {13, 110000, 11000}, {24, 121000, 12100}} {
			m := want.month - 1
			if math.Abs(g.BenefitBase[m]-want.base) > 1e-7 || math.Abs(g.GuaranteedAmount[m]-want.annual) > 1e-7 {
				t.Errorf("opening AV %.0f month %d: base %v and guarantee %v, want %v and %v",
					value, want.month, g.BenefitBase[m], g.GuaranteedAmount[m], want.base, want.annual)
			}
			payment := 0.0
			if value == 1 {
				payment = want.annual / 12
			}
			if math.Abs(g.Payments[m]-payment) > 1e-7 {
				t.Errorf("opening AV %.0f month %d: company payment %v, want %v", value, want.month, g.Payments[m], payment)
			}
		}
		if value == 1 {
			// The account funds exactly one dollar of the first withdrawal.
			if want := 10000.0/12 - 1; math.Abs(g.Payments[0]-want) > 1e-7 {
				t.Errorf("exhaustion-month payment %v, want %v", g.Payments[0], want)
			}
		}
	}
}

// Expected values come from compound or simple accumulation of the opening
// contractual base. The empty account has no credited-interest component.
func TestGLWBPayingRollUpClosedForm(t *testing.T) {
	for _, product := range []string{ProductFIA, ProductFDA} {
		for _, kind := range []assumptions.GLWBRollUpType{assumptions.RollUpCompound, assumptions.RollUpSimple, assumptions.RollUpCreditedInterest} {
			for _, stop := range []bool{false, true} {
				for _, rate := range []float64{0, .1} {
					for _, av := range []float64{0, 1, 1e6} {
						t.Run(fmt.Sprintf("%s/%s/stop=%v/rate=%v/av=%v", product, kind, stop, rate, av), func(t *testing.T) {
							b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0))
							mp := fiaPoint("ROLL", 13, []string{"FIX"}, []float64{av})
							g := continuingRollUp(t)
							g.RollUp.Type, g.RollUp.Rate, g.RollUp.UntilFirstWithdrawal = kind, rate, stop
							g.RollUp.Multiplier = 3
							if product == ProductFDA {
								b = fdaTestBasis(t, 0, 0, 0, nil, assumptions.AVMinimumCashValue{})
								mp = fdaPoint(13, av)
								b.AccountValue.GLWB = g
							} else {
								b.FixedIndexedAnnuity.GLWB = g
							}
							mp.PolicyCount, mp.PaidMonths = 1, 14
							base := 100000.0
							mp.AccountValue.GLWB = GLWBTerms{BenefitBase: &base, WithdrawalsStarted: true}
							r, err := Project(mp, b, Config{Product: product, HorizonMonths: 132})
							if err != nil {
								t.Fatal(err)
							}
							for m := range r.Flows.GLWB.Payments {
								k := min((13+m)/12, 10) - 1
								want := base
								if !stop {
									if kind == assumptions.RollUpSimple {
										want += float64(k) * rate * base / (1 + rate)
									} else {
										want *= math.Pow(1+rate, float64(k))
									}
								}
								f := r.Flows.GLWB
								if math.Abs(f.BenefitBase[m]-want) > 1e-7 || math.Abs(f.GuaranteedAmount[m]-.1*want) > 1e-7 {
									t.Fatalf("month %d base=%v guaranteed=%v want base=%v", m+1, f.BenefitBase[m], f.GuaranteedAmount[m], want)
								}
								if av <= 1 && m > 0 && math.Abs(f.Payments[m]-.1*want/12) > 1e-7 {
									t.Fatalf("month %d company=%v want=%v", m+1, f.Payments[m], .1*want/12)
								}
								if av == 1e6 && f.Payments[m] != 0 {
									t.Fatalf("funded company payment month %d = %v", m+1, f.Payments[m])
								}
							}
						})
					}
				}
			}
		}
	}
}

// Cession is one half of each contractual company payment; discounting uses
// the fixed 4% annual rate and explicit month-end timing, independently.
func TestGLWBContinuingPaymentsCededAndDiscounted(t *testing.T) {
	b := fiaTestBasis(t, 0, 0, fixedStrategy("FIX", 0))
	b.FixedIndexedAnnuity.GLWB = continuingRollUp(t)
	b.DiscountRate = .04
	mp := fiaPoint("CEDED", 13, []string{"FIX"}, []float64{0})
	mp.PolicyCount, mp.PaidMonths = 1, 14
	base := 100000.0
	mp.AccountValue.GLWB = GLWBTerms{BenefitBase: &base, WithdrawalsStarted: true}
	tau := 1.0
	e, err := NewEngine(b, Config{Product: ProductFIA, HorizonMonths: 36, CashFlowTiming: &tau})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(&reinsurance.Treaties{Treaties: []*reinsurance.Treaty{coinsurance("half", .5)}}); err != nil {
		t.Fatal(err)
	}
	r := project(t, e, mp)
	pv := 0.0
	for m, got := range r.Flows.GLWB.Payments {
		want := base * .1 * math.Pow(1.1, float64((13+m)/12-1)) / 12
		if math.Abs(got-want) > 1e-7 || math.Abs(r.Flows.Ceded[0].AnnuityPayments[m]-.5*want) > 1e-7 {
			t.Fatalf("month %d gross=%v ceded=%v want=%v", m+1, got, r.Flows.Ceded[0].AnnuityPayments[m], want)
		}
		pv += want * math.Pow(1.04, -float64(m+1)/12)
	}
	if math.Abs(r.Flows.GLWB.PVPayments-pv) > 1e-7 {
		t.Fatalf("PV=%v want=%v", r.Flows.GLWB.PVPayments, pv)
	}
}

// Default stopping and a zero fixed rate preserve the carried state, too:
// neither inactive base nor roll-up year count advances after exhaustion.
func TestGLWBPayingUnchangedCarriedControls(t *testing.T) {
	for _, c := range []struct {
		rate float64
		stop bool
	}{{.1, true}, {0, false}} {
		g := continuingRollUp(t)
		g.RollUp.Rate, g.RollUp.UntilFirstWithdrawal, g.RollUp.From = c.rate, c.stop, assumptions.RollUpFromValuation
		pg, err := g.For(assumptions.Policy{})
		if err != nil {
			t.Fatal(err)
		}
		mp := fdaPoint(13, 0)
		mp.PaidMonths = 14
		base := 100000.0
		mp.AccountValue.GLWB = GLWBTerms{BenefitBase: &base, WithdrawalsStarted: true}
		lb, err := newGLWB(&mp, pg, &assumptions.ContractTerms{}, "account_value", &AccountValueBasis{}, 24)
		if err != nil {
			t.Fatal(err)
		}
		rider := lb.(*GLWB)
		for dur := 13; dur <= 36; dur++ {
			rider.Observe(dur, 0, 0, 0)
		}
		rider.snapshot(23, 36)
		state := rider.rolled
		if state.RollUpYears != 0 || state.B != base || state.S != base || state.A != base*.1 || state.YearGrowth != 1 {
			t.Fatalf("rate=%v stop=%v: carried state changed: %+v", c.rate, c.stop, state)
		}
	}
}
