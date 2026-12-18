//go:build audit

package projection

import "testing"

// universal_life.md 5.2.2: a fixed_pct premium on the account value "cannot
// be rebuilt before the projection start, so an in-force contract using it
// must supply the values that are normally rebuilt from premiums". An
// in-force UL record (36 months) paying 10% of its account value a year,
// with a cumulative premium guarantee and a shadow account guarantee and
// blank sg_premiums_paid, sg_minimum_due and shadow_account_value, should be
// refused. Today rebuildCumulative and rebuildShadow read PremiumAt(m, 0):
// a % of AV premium on an account value of 0 is 0, so the openings are
// rebuilt as if no premium had ever been paid, and the guarantees fail.
func TestAuditSGRebuildPctOfAVPremium(t *testing.T) {
	cum := sgCumulative("cum", 600, 0)
	coi := make([]float64, 121)
	for i := range coi {
		coi[i] = 1
	}
	sh := sgShadow("shadow", 0.04, 5, coi)
	b := sgBasis(t, 0.002, 0, cum, sh)
	mp := ulPoint(36, 20000)
	mp.PremiumMode = Monthly
	mp.Premium = &PremiumPattern{Type: FixedPctPremium, PctOf: PremiumOnAccountValue, PctByPolicyYear: []float64{0.10}}
	r, err := Project(mp, b, Config{Product: ProductUL, HorizonMonths: 24})
	if err != nil {
		t.Logf("refused: %v", err)
		return
	}
	c, s := sgGuarantee(r.Flows.SG, "cum"), sgGuarantee(r.Flows.SG, "shadow")
	t.Logf("month 1 premium (all policies) %.2f", r.Flows.Premiums[0])
	t.Logf("cum month 1: paid %.2f due %.2f pass %v", c.PremiumsPaid[0], c.MinimumDue[0], c.Pass[0])
	t.Logf("shadow month 1 at tau %.2f pass %v", s.ShadowAtTiming[0], s.Pass[0])
	t.Errorf("an in-force %% of AV premium record with blank guarantee openings ran: the openings were rebuilt on a premium of 0")
}
