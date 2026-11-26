package projection

import (
	"math"
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SPEC_F1c (audit finding av-01): the secondary guarantee test starts
// fresh on each withdrawal-cap pass (projectCashValue), so it sees the
// withdrawals the policy actually took. The first two tests are the audit's
// repro, as filed.

// A UL with a specified premium guarantee (no interest, withdrawals reduce
// the premiums paid) and a partial withdrawal the cash value cap binds on
// (surrender charge above the account value in year 1), so the projection
// runs a second pass (withdrawalcap.go). The guarantee's premiums paid must
// be the premiums less the withdrawals actually paid.
func TestAuditSGWithCappedWithdrawals(t *testing.T) {
	b := sgBasis(t, 0.002, 0, sgSpecified("spec", 1000))
	b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.05})
	mp := ulPoint(0, 0) // new policy: annual premium 1200, face 100,000, SC 30 per 1,000 in year 1
	r := projectUL(t, mp, b, 24)
	f := r.Flows
	g := sgGuarantee(f.SG, "spec")
	paid := 0.0
	for m := 0; m < 24; m++ {
		lives := f.InForce[m]
		prem, pw := f.AVPremiums[m]/lives, f.PartialWithdrawals[m]/lives
		paid += prem - pw
		t.Logf("month %d: premium %.2f withdrawal %.4f premiums paid (SG) %.4f expected %.4f due %.4f", m+1, prem, pw, g.PremiumsPaid[m], paid, g.MinimumDue[m])
		if math.Abs(g.PremiumsPaid[m]-paid) > 0.005 {
			t.Errorf("month %d: sg premiums paid %v, want premiums less withdrawals paid %v", m+1, g.PremiumsPaid[m], paid)
		}
		if want := 1000.0 / 12 * float64(m+1); math.Abs(g.MinimumDue[m]-want) > 0.005 {
			t.Errorf("month %d: minimum due %v, want %v", m+1, g.MinimumDue[m], want)
		}
	}
}

// The same, with a specified premium of 1,180 a year, catch-up not allowed
// and no lapses while the guarantee passes. The premiums paid (1,200) less
// the withdrawals paid (none: the cap is 0 while the surrender charge is
// above the account value) are never below the 1,180 due in the first two
// years, so the guarantee passes in every month and no policy lapses.
func TestAuditSGWithCappedWithdrawalsLapses(t *testing.T) {
	g := sgSpecified("spec", 1180)
	g.CatchUp = false
	b := sgBasis(t, 0.002, 0.05, g)
	b.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.05})
	b.UniversalLife.LapseScalarWhileGuaranteed = assumptions.Flat(0.0)
	r := projectUL(t, ulPoint(0, 0), b, 24)
	f := r.Flows
	sg := sgGuarantee(f.SG, "spec")
	for m := 0; m < 24; m++ {
		if f.PartialWithdrawals[m] != 0 {
			t.Fatalf("month %d: withdrawal %v paid: the case needs the cap at 0", m+1, f.PartialWithdrawals[m])
		}
	}
	lapses := 0.0
	for m := 0; m < 24; m++ {
		lapses += f.Lapses[m]
		t.Logf("month %d: pass %v lapses %.6f in force %.6f", m+1, sg.Pass[m], f.Lapses[m], f.InForce[m])
	}
	if lapses != 0 {
		t.Errorf("lapses over 24 months %v, want 0 (the guarantee passes every month on the withdrawals paid)", lapses)
	}
}

// A capped run against a single-pass one: each policy below asks for a 5%
// withdrawal the cash value cap cuts to 0 in every month projected (the
// surrender charge is above the account value), so the capped run takes
// two passes or more and pays no withdrawal; the same policy with no
// withdrawal asked runs once and pays none. Every guarantee column, its
// history and what follows from it (lapses, in force, premiums, account
// value) must be equal to the last digit: a field of a guarantee type
// that the reset misses carries pass 1's state into pass 2 and shows here.
func TestF1cCappedPassesMatchSinglePass(t *testing.T) {
	noCOI := make([]float64, 121)
	cases := []struct {
		name  string
		basis func() *assumptions.Basis
		point func() ModelPoint
	}{
		{"specified, no catch-up, scalar 0", func() *assumptions.Basis {
			g := sgSpecified("spec", 1180)
			g.CatchUp = false
			b := sgBasis(t, 0.002, 0.05, g)
			b.UniversalLife.LapseScalarWhileGuaranteed = assumptions.Flat(0.0)
			return b
		}, func() ModelPoint { return ulPoint(0, 0) }},
		{"tiers: cumulative at interest, specified, shadow", func() *assumptions.Basis {
			spec := sgSpecified("spec", 1190)
			spec.CatchUp = false
			return sgBasis(t, 0.002, 0.05, sgCumulative("cum", 1150, 0.04), spec, sgShadow("sh", 0.03, 5, noCOI))
		}, func() ModelPoint { return ulPoint(0, 0) }},
		{"annual test", func() *assumptions.Basis {
			b := sgBasis(t, 0.002, 0.05, sgCumulative("cum", 1190, 0.03), sgSpecified("spec", 1195))
			b.UniversalLife.SGTestFrequency = assumptions.SGTestAnnual
			return b
		}, func() ModelPoint { return ulPoint(0, 0) }},
		{"minimum premium payer", func() *assumptions.Basis {
			spec := sgSpecified("spec", 1200)
			spec.CatchUp = false
			return sgBasis(t, 0.002, 0.05, spec, sgCumulative("cum", 1100, 0.02))
		}, func() ModelPoint {
			mp := ulPoint(0, 0)
			mp.PremiumMode = Monthly
			mp.UniversalLife.PremiumPattern = PayMinimum
			return mp
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			capped := c.basis()
			capped.UniversalLife.PartialWithdrawal = assumptions.Flat([]float64{0.05})
			got := projectUL(t, c.point(), capped, 24)
			want := projectUL(t, c.point(), c.basis(), 24)
			for m, w := range got.Flows.PartialWithdrawals {
				if w != 0 {
					t.Fatalf("month %d: withdrawal %v paid: the case needs the cap at 0", m+1, w)
				}
			}
			if !reflect.DeepEqual(got.Flows.SG, want.Flows.SG) {
				for i := range want.Flows.SG.Guarantees {
					g, w := got.Flows.SG.Guarantees[i], want.Flows.SG.Guarantees[i]
					if !reflect.DeepEqual(g, w) {
						t.Errorf("guarantee %s: capped %+v\nsingle pass %+v", w.Name, g, w)
					}
				}
				t.Fatalf("SG columns differ from the single pass")
			}
			for _, col := range []struct {
				name      string
				got, want []float64
			}{
				{"in force", got.Flows.InForce, want.Flows.InForce},
				{"lapses", got.Flows.Lapses, want.Flows.Lapses},
				{"premiums", got.Flows.Premiums, want.Flows.Premiums},
				{"account value", got.Flows.AccountValue, want.Flows.AccountValue},
			} {
				if !reflect.DeepEqual(col.got, col.want) {
					t.Errorf("%s: capped %v\nsingle pass %v", col.name, col.got, col.want)
				}
			}
			if got.Summary.MinimumUnguaranteed != want.Summary.MinimumUnguaranteed {
				t.Errorf("minimum unguaranteed: capped %v, single pass %v", got.Summary.MinimumUnguaranteed, want.Summary.MinimumUnguaranteed)
			}
		})
	}
}
