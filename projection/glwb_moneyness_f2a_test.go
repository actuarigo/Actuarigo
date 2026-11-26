package projection

import (
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

func TestAuditGLWBMoneynessPremiumMonth(t *testing.T) {
	rider := func(dur int) *GLWB {
		mp := ModelPoint{ID: "X", IssueAge: 60, DurationMonths: dur, PaidMonths: dur, AccountValue: AccountValueTerms{Value: 100000}}
		g := &assumptions.PolicyGLWB{GLWB: &assumptions.GLWB{RollUp: assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue, UntilFirstWithdrawal: true},
			Ratchet: assumptions.RatchetNone, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata,
			LapseFactor: []assumptions.Step{{At: 0, Value: 1}, {At: 1.5, Value: 0.5}}},
			WithdrawalPct:    []assumptions.Step{{At: 0, Value: 0.05}},
			UtilisationByAge: []assumptions.Step{{At: 0, Value: 0}}}
		lb, err := newGLWB(&mp, g, &assumptions.ContractTerms{}, "account_value", &AccountValueBasis{}, 24)
		if err != nil {
			t.Fatal(err)
		}
		return lb.(*GLWB)
	}
	const wm = 0.01
	r := rider(13)
	var s glwbStep
	s.start(r)
	_, got, _ := s.observe(13, 100000, 100000, 100000, 0, wm, 0)
	t.Logf("benefit base after the month's premium %v, AV at the start %v, moneyness read %v", r.BenefitBase(13), 100000.0, r.flows.Moneyness[0])
	if got != wm {
		t.Fatalf("monthly surrender rate %v, want %v: base 200,000 over AV 200,000 after the premium (or 100,000 over 100,000 before it) is at the money, factor 1", got, wm)
	}
}

// f2aRider is a GLWB on a record at policy month dur with an account value
// of 100,000 and a benefit base of base, no roll-up, nobody withdrawing, and
// the lapse factor table steps.
func f2aRider(t *testing.T, dur int, base float64, ratchet assumptions.GLWBRatchet, bonus float64, steps []assumptions.Step) *GLWB {
	t.Helper()
	av := 100000.0
	if dur == 0 {
		av = 0 // a new issue: no account value before its first premium
	}
	mp := ModelPoint{ID: "X", IssueAge: 60, DurationMonths: dur, PaidMonths: dur, AccountValue: AccountValueTerms{Value: av, GLWB: GLWBTerms{BenefitBase: &base}}}
	g := &assumptions.PolicyGLWB{GLWB: &assumptions.GLWB{RollUp: assumptions.GLWBRollUp{Type: assumptions.RollUpCompound, From: assumptions.RollUpFromIssue},
		Ratchet: ratchet, Efficiency: 1, ExcessTreatment: assumptions.ExcessProRata, BaseBonus: bonus, BaseBonusMonths: 12, LapseFactor: steps},
		WithdrawalPct:    []assumptions.Step{{At: 0, Value: 0.05}},
		UtilisationByAge: []assumptions.Step{{At: 0, Value: 0}}}
	lb, err := newGLWB(&mp, g, &assumptions.ContractTerms{}, "account_value", &AccountValueBasis{}, 24)
	if err != nil {
		t.Fatal(err)
	}
	return lb.(*GLWB)
}

// In the money before a premium month: base 150,000, account value 100,000,
// a premium of 50,000. The moneyness is 150,000 ÷ 100,000 = 1.5, both
// before the premium (200,000 ÷ 100,000 = 2 with the base after it), and the
// factor is read at 1.5: 0.5, a monthly surrender rate of 0.01 × 0.5 =
// 0.005 (0.0025 at 2). Both in the first projection month (the record's
// base) and in a later one (the base carried into the month).
func TestGLWBMoneynessInTheMoneyPremiumMonth(t *testing.T) {
	steps := []assumptions.Step{{At: 0, Value: 1}, {At: 1.5, Value: 0.5}, {At: 2, Value: 0.25}}
	const wm = 0.01
	for _, first := range []bool{true, false} {
		r := f2aRider(t, 13, 150000, assumptions.RatchetNone, 0, steps)
		var s glwbStep
		s.start(r)
		m := 13
		if !first {
			s.observe(m, 100000, 0, 0, 0, wm, 0) // a month with no premium
			m++
		}
		_, got, _ := s.observe(m, 100000, 50000, 50000, 0, wm, 0)
		if read := r.flows.Moneyness[m-13]; read != 1.5 || got != wm*0.5 {
			t.Errorf("first month %v: moneyness %v and surrender rate %v, want 1.5 and %v", first, read, got, wm*0.5)
		}
		if b := r.BenefitBase(m); b != 200000 {
			t.Errorf("first month %v: base after the premium %v, want 200,000", first, b)
		}
	}
}

// An anniversary with a ratchet: base 100,000; the account value at the
// start of policy month 24 is 150,000, so the base ratchets to 150,000. The
// moneyness is on the base before the ratchet: 100,000 ÷ 150,000 = 2/3,
// factor 2 in [0, 1), a surrender rate of 0.02 (1 and 0.01 after it).
func TestGLWBMoneynessBeforeRatchet(t *testing.T) {
	steps := []assumptions.Step{{At: 0, Value: 2}, {At: 1, Value: 1}}
	const wm = 0.01
	r := f2aRider(t, 23, 100000, assumptions.RatchetAnnual, 0, steps)
	var s glwbStep
	s.start(r)
	s.observe(23, 100000, 0, 0, 0, wm, 0)
	_, got, _ := s.observe(24, 150000, 0, 0, 0, wm, 0)
	if b := r.BenefitBase(24); b != 150000 {
		t.Fatalf("base after the ratchet %v, want 150,000", b)
	}
	if read := r.flows.Moneyness[1]; read != 100000.0/150000 || got != wm*2 {
		t.Errorf("moneyness %v and surrender rate %v, want 2/3 and %v", read, got, wm*2)
	}
}

// The issue month reads moneyness 1, whatever the values: a new issue's
// 100,000 premium with a 35% base bonus would read 135,000 ÷ 100,000 = 1.35
// after the premium (factor 0.5), and has no account value before it. The
// factor is the one at 1: 1, a surrender rate of 0.01.
func TestGLWBMoneynessIssueMonth(t *testing.T) {
	steps := []assumptions.Step{{At: 0, Value: 2}, {At: 1, Value: 1}, {At: 1.2, Value: 0.5}}
	const wm = 0.01
	r := f2aRider(t, 0, 0, assumptions.RatchetNone, 0.35, steps)
	var s glwbStep
	s.start(r)
	_, got, _ := s.observe(0, 0, 100000, 100000, 0, wm, 0)
	if b := r.BenefitBase(0); b != 135000 {
		t.Fatalf("base after the premium %v, want 135,000", b)
	}
	if read := r.flows.Moneyness[0]; read != 1 || got != wm {
		t.Errorf("moneyness %v and surrender rate %v, want 1 and %v", read, got, wm)
	}
}
