package projection

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// The reinsurance audit's acceptance cases on a UL block (SPEC_R0's
// acceptance table): A1 pool arithmetic, A4 recaptured coinsurance with a
// pool on the retained NAR, A6b mixed NAR bases, A10 metamorphic identities,
// A11 boundaries and A12 the kitchen sink loaded from YAML (A6a, A14a, A14b
// and A14c are in reinsurance_audit_unchanged_test.go). Each benchmark is closed form on
// the projection's own gross columns; they must stay unchanged by the
// validation wave. The fixture is the audit's: ulTestBasis (q 1%, lapse
// 5%, crediting 4%, GPT corridor) with a scaled-up ulPoint (10 policies,
// issue age 45, 24 months in, an annual premium of 50,000 and a target
// premium of 25,000), and the test YRT table (2, 3 and 4 per 1,000 by
// policy year). The audit records the faces and account values but not
// the premium: 50,000 is the one that reproduces its A2 table to the
// dollar (TestAuditFixture). Where the audit printed a figure for a case,
// the test asserts it at the audit's precision.

// auditULPoint is the audit's ulPoint with a face per policy and an account
// value per policy, on a death benefit option.
func auditULPoint(face, avPerPolicy float64, opt DeathBenefitOption) ModelPoint {
	mp := ulPoint(24, avPerPolicy)
	mp.Face, mp.UniversalLife.DBOption = face, opt
	mp.ModalPremium, mp.UniversalLife.TargetPremium = 50000, 25000
	return mp
}

// auditRoll is the audit fixture's account value per policy rolled by hand
// (ulTestBasis' terms: a 6% premium load, a policy fee of 10 a month, the
// per-1,000 charge, COI on the start-of-month NAR under the GPT corridor,
// 4% credited), month m = 0, 1, … from 24 months in: start[m] at the start
// of month m+1, at[m] after the month's premium and deductions, which are
// at tauC of the month (the contract's steps), and the death benefit at the
// start of each month (level: max(face, c AV); increasing: max(face + AV,
// c AV)). The audit worked at tauC = 0.5 (the contract's steps at the
// mid-month cash flow timing, before USL02_1 Phase 2); the engine's contract
// steps are now at the monthiversary, tauC = 0.
type auditRollResult struct{ start, at, dbStart []float64 }

func auditRoll(t *testing.T, face, av float64, opt DeathBenefitOption, months int, tauC float64) auditRollResult {
	t.Helper()
	b := ulTestBasis(t, 0.01, 0.05)
	mp := auditULPoint(face, av, opt)
	pb, err := b.For(mp.Policy())
	if err != nil {
		t.Fatal(err)
	}
	ul := pb.UniversalLife
	g := math.Pow(1.04, 1.0/12)
	var out auditRollResult
	for m := 0; m < months; m++ {
		dur := 24 + m
		py := dur/12 + 1
		c, _ := GPTCorridor().Rate(45 + py - 1)
		db := math.Max(face, c*av)
		if opt == DBIncreasing {
			db = math.Max(face+av, c*av)
		}
		prem := 0.0
		if dur%12 == 0 {
			prem = 50000
		}
		coi := math.Max(db-av, 0) * ul.COITable.Qx(45, py) * ul.COIScalar / 1000 / 12
		at := av*math.Pow(g, tauC) + prem*(1-0.06) - ul.PolicyFeeMonthly - face*ul.Per1000FaceMonthly.At(py)/1000 - coi
		out.start, out.at, out.dbStart = append(out.start, av), append(out.at, at), append(out.dbStart, db)
		av = at * math.Pow(g, 1-tauC)
	}
	return out
}

// The fixture reproduces the audit's A2 table (face 2,500,000, account
// value 900,000, option A): rolled by hand on the audit's convention (the
// contract's steps at mid-month), the account value per policy at the
// start of months 61 and 120 is 1,313,519 and 1,822,600 and the death
// benefit in month 120 is 2,660,996 (the corridor binds). The engine's
// contract steps are at the monthiversary (USL02_1 Phase 2), where the same
// roll gives 1,313,883.17, 1,823,424.17 and 2,662,199.29 (+0.03%, +0.05%,
// +0.05% on the audit's): the engine is checked against that. A 100% YRT
// treaty above 1,000,000 on the death benefit charges 5,000.00 in month 1.
func TestAuditFixture(t *testing.T) {
	y := poolMember(t, "y", 1, 1e6, 1)
	y.NARBasis = reinsurance.NARDeathBenefit
	r := project(t, treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 120, y), auditULPoint(2.5e6, 9e5, DBLevel))
	f := &r.Flows
	audit, now := auditRoll(t, 2.5e6, 9e5, DBLevel, 120, 0.5), auditRoll(t, 2.5e6, 9e5, DBLevel, 120, 0)
	for _, c := range []struct {
		what           string
		hand, want     float64
		engine, handIn float64
	}{
		{"account value, month 61", audit.start[60], 1313519, f.AccountValueBOM[60] / f.InForce[60], now.start[60]},
		{"account value, month 120", audit.start[119], 1822600, f.AccountValueBOM[119] / f.InForce[119], now.start[119]},
		{"death benefit, month 120", audit.dbStart[119], 2660996, f.DeathBenefitBOM[119], now.dbStart[119]},
	} {
		if math.Round(c.hand) != c.want {
			t.Errorf("%s: the hand roll on the audit's convention %.2f, the audit's %.0f", c.what, c.hand, c.want)
		}
		if !nearRel(c.engine, c.handIn, 1e-12) {
			t.Errorf("%s: %.6f, the hand roll at the monthiversary %.6f", c.what, c.engine, c.handIn)
		}
	}
	if got := math.Round(f.Ceded[0].YRTPremiums[0]*100) / 100; got != 5000 {
		t.Errorf("YRT premium, month 1: %.2f, the audit's 5,000.00", got)
	}
}

// poolMember is a YRT treaty taking a quota share of the NAR, less the
// account value, above a retention held constant, at a rate scalar.
func poolMember(t *testing.T, name string, share, retention, scalar float64) *reinsurance.Treaty {
	y := constantYRT(t, name, retention, reinsurance.NARLessAccountValue, 0)
	y.QuotaShare, y.QuotaShareSet = assumptions.Flat(share), true
	y.Rates = assumptions.Flat(reinsurance.YRTRates{Table: yrtRateTable(t), Scalar: scalar})
	return y
}

// testYRTRate is the test table's rate per 1,000 in a policy year.
func testYRTRate(policyYear int) float64 {
	return float64(min(policyYear, 3) + 1)
}

// ulNAR is the NAR per policy less the account value in month m, from the
// gross columns at the start of the month.
func ulNAR(f *CashFlows, m int) float64 {
	return math.Max(0, f.DeathBenefitBOM[m]-f.AccountValueBOM[m]/f.InForce[m])
}

// nearRel is near within tol relative to the larger of 1 and |want|.
func nearRel(got, want, tol float64) bool { return near(got, want, tol*math.Max(1, math.Abs(want))) }

// A1: a pool of 50%, 30% and 20% above R = 1,000,000 (constant, UL's
// default) at rate scalars 1.0, 1.1 and 0.9, on face 2,500,000 and an
// account value of 300,000, options A and B. Each month, per policy:
// member i cedes q_i × max(0, NAR − R), its YRT premium is the in force ×
// that × rate × scalar_i / 12,000, its ceded death benefits the deaths ×
// that, and the cedant keeps min(NAR, R). As in the audit, the pool cedes
// in 205 of the 240 months on option A (the account value grows until the
// NAR is below R) and in all 240 on option B.
func TestAuditPoolArithmeticUL(t *testing.T) {
	const R = 1e6
	shares, scalars := []float64{0.5, 0.3, 0.2}, []float64{1.0, 1.1, 0.9}
	for opt, months := range map[DeathBenefitOption]int{DBLevel: 205, DBIncreasing: 240} {
		var ts []*reinsurance.Treaty
		for i, s := range shares {
			ts = append(ts, poolMember(t, "pool_"+string(rune('a'+i)), s, R, scalars[i]))
		}
		r := project(t, treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 240, ts...), auditULPoint(2.5e6, 3e5, opt))
		f := &r.Flows
		ceding := 0
		for m := range f.InForce {
			if f.InForce[m] == 0 {
				continue
			}
			nar := ulNAR(f, m)
			ceded := 0.0
			for i := range shares {
				c := &f.Ceded[i]
				want := shares[i] * math.Max(0, nar-R)
				prem := 0.0
				if want > 0 {
					prem = f.InForce[m] * want * testYRTRate(f.PolicyYear[m]) * scalars[i] / 12000
				}
				if !nearRel(c.NAR[m], f.InForce[m]*want, 1e-12) || !nearRel(c.DeathBenefits[m], f.Deaths[m]*want, 1e-12) || !nearRel(c.YRTPremiums[m], prem, 1e-12) {
					t.Fatalf("option %s month %d %s: NAR %v (want %v), death benefits %v (want %v), premium %v (want %v)", opt, m, c.Name,
						c.NAR[m], f.InForce[m]*want, c.DeathBenefits[m], f.Deaths[m]*want, c.YRTPremiums[m], prem)
				}
				ceded += c.NAR[m] / f.InForce[m]
			}
			if !nearRel(nar-ceded, math.Min(nar, R), 1e-12) {
				t.Fatalf("option %s month %d: kept %v, want min(NAR %v, R)", opt, m, nar-ceded, nar)
			}
			if ceded > 0 {
				ceding++
			}
		}
		if ceding != months {
			t.Errorf("option %s: %d of %d months cede, the audit's %d", opt, ceding, len(f.InForce), months)
		}
	}
}

// A4: 50% coinsurance recaptured after policy year 5, and a pool of 60% and
// 40% on the retained NAR above 500,000. Each month member i cedes
// q_i × max(0, (1 − the month's coinsurance share) × NAR − R): from policy
// year 6 the pool takes the whole retained NAR above R. The recapture
// settles in the last ceded month: the reinsurer pays back the ceded
// reserve. The fixture is the audit's A3 policy (face 2,500,000 and a NAR
// of 2,400,000 in month 1: an account value of 100,000, option A). As in
// the audit, the pool takes 700,000 per policy in month 1 (half of
// 2,400,000, less 500,000) and, once the coinsurance is recaptured, about
// 1.73M (the whole retained NAR above R): months 38 to 49 (policy year 6
// from its second month, and year 7's first) are checked at the audit's
// precision. Month 37, the first after the recapture, is the NAR at the
// start of the month, before that year's premium, less R: 2,000,000 less
// the account value then, rolled by hand (auditRoll; 1,778,400 on the
// audit's mid-month contract convention, 180 less now that the contract's
// steps are at the monthiversary, USL02_1 Phase 2).
func TestAuditRecapturedCoinsuranceAndRetainedPool(t *testing.T) {
	const R = 5e5
	c := coinsurance("coins", 0.5, 0.1)
	c.RecaptureAfterPolicyYear = 5
	a, b := retainedYRT(poolMember(t, "pool_a", 0.6, R, 1)), retainedYRT(poolMember(t, "pool_b", 0.4, R, 1))
	r := project(t, treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 240, c, a, b), auditULPoint(2.5e6, 1e5, DBLevel))
	f := &r.Flows
	pool := func(m int) float64 { return (f.Ceded[1].NAR[m] + f.Ceded[2].NAR[m]) / f.InForce[m] }
	if got := pool(0); math.Round(got) != 700000 {
		t.Errorf("month 1: the pool cedes %.2f per policy, the audit's 700,000", got)
	}
	if hand := 2e6 - auditRoll(t, 2.5e6, 1e5, DBLevel, 37, 0.5).start[36]; math.Round(hand) != 1778400 {
		t.Errorf("month 37: the hand roll on the audit's convention cedes %.2f, the audit's 1,778,400", hand)
	}
	if got, want := pool(36), 2e6-auditRoll(t, 2.5e6, 1e5, DBLevel, 37, 0).start[36]; !nearRel(got, want, 1e-12) {
		t.Errorf("month 37: the pool cedes %.6f per policy, the hand roll %.6f", got, want)
	}
	for m := 37; m <= 48; m++ {
		if got := pool(m); math.Round(got/1e4)/100 != 1.73 {
			t.Errorf("month %d (policy year %d): the pool cedes %.2f per policy, the audit's 1.73M", m+1, f.PolicyYear[m], got)
		}
	}
	recaptured := false
	for m := range f.InForce {
		if f.InForce[m] == 0 {
			continue
		}
		s := 0.5
		if f.PolicyYear[m] > 5 {
			s, recaptured = 0, true
		}
		if f.Ceded[0].Share[m] != s {
			t.Fatalf("month %d (year %d): coinsurance share %v, want %v", m, f.PolicyYear[m], f.Ceded[0].Share[m], s)
		}
		for i, q := range []float64{0.6, 0.4} {
			want := q * math.Max(0, (1-s)*ulNAR(f, m)-R)
			if got := f.Ceded[i+1].NAR[m]; !nearRel(got, f.InForce[m]*want, 1e-12) {
				t.Fatalf("month %d: %s cedes %v, want %v", m, f.Ceded[i+1].Name, got, f.InForce[m]*want)
			}
		}
		if m+1 < len(f.PolicyYear) && f.PolicyYear[m] == 5 && f.PolicyYear[m+1] == 6 {
			if got, want := f.Ceded[0].RecapturePayment[m], 0.5*f.Reserves[m]; !nearRel(got, want, 1e-12) {
				t.Errorf("month %d: recapture payment %v, want the ceded reserve %v", m, got, want)
			}
		}
	}
	if !recaptured {
		t.Fatal("the projection never reaches policy year 6")
	}
}

// A10: metamorphic identities. The pool cedes the NAR a single 100% treaty
// on the same retention cedes, its YRT premiums are the single treaty's
// times the blended scalar Σ q_i × scalar_i, listing the members in another
// order changes nothing, and a record of 5 policies is half of one of 10: the
// audit's absolute difference of 0, asserted with == on the ceded NAR, YRT
// premiums and death benefits (the count enters only as a factor, and
// halving is exact in floating point).
func TestAuditPoolMetamorphic(t *testing.T) {
	const R = 1e6
	basis := ulTestBasis(t, 0.01, 0.05)
	mp := auditULPoint(2.5e6, 3e5, DBIncreasing)
	a, b, c := poolMember(t, "a", 0.5, R, 1.0), poolMember(t, "b", 0.3, R, 1.1), poolMember(t, "c", 0.2, R, 0.9)
	pool := project(t, treatyEngine(t, basis, ProductUL, 240, a, b, c), mp)
	single := project(t, treatyEngine(t, basis, ProductUL, 240, poolMember(t, "one", 1, R, 1)), mp)
	reordered := project(t, treatyEngine(t, basis, ProductUL, 240, c, a, b), mp)
	half := mp
	half.PolicyCount = 5
	halved := project(t, treatyEngine(t, basis, ProductUL, 240, a, b, c), half)
	blended := 0.5*1.0 + 0.3*1.1 + 0.2*0.9
	p, s := &pool.Flows, &single.Flows
	for m := range p.InForce {
		nar, prem := 0.0, 0.0
		for k := range p.Ceded {
			nar += p.Ceded[k].NAR[m]
			prem += p.Ceded[k].YRTPremiums[m]
		}
		if !nearRel(nar, s.Ceded[0].NAR[m], 1e-12) || !nearRel(prem, s.Ceded[0].YRTPremiums[m]*blended, 1e-12) {
			t.Fatalf("month %d: pool NAR %v, premiums %v; single NAR %v, premiums × blended %v", m, nar, prem, s.Ceded[0].NAR[m], s.Ceded[0].YRTPremiums[m]*blended)
		}
		for k, j := range []int{1, 2, 0} { // a, b, c are at 1, 2, 0 when listed c, a, b
			if x, y := p.Ceded[k], reordered.Flows.Ceded[j]; x.NAR[m] != y.NAR[m] || x.YRTPremiums[m] != y.YRTPremiums[m] || x.DeathBenefits[m] != y.DeathBenefits[m] {
				t.Fatalf("month %d: %s differs when the treaties are reordered", m, x.Name)
			}
			if x, y := p.Ceded[k], halved.Flows.Ceded[k]; y.NAR[m] != x.NAR[m]/2 || y.YRTPremiums[m] != x.YRTPremiums[m]/2 || y.DeathBenefits[m] != x.DeathBenefits[m]/2 {
				t.Fatalf("month %d: %s on 5 policies is not half of 10", m, x.Name)
			}
		}
	}
	if !nearRel(pool.Summary.PV.YRTPremiums, single.Summary.PV.YRTPremiums*blended, 1e-12) {
		t.Errorf("PV of the pool's YRT premiums %v, want the single treaty's × %v = %v", pool.Summary.PV.YRTPremiums, blended, single.Summary.PV.YRTPremiums*blended)
	}
}

// A11: boundaries. A pool on R = 0 is a plain quota share of the same
// shares, bit for bit in the ceded NAR, YRT premiums and death benefits;
// on option B a face of exactly R cedes nothing (to rounding) and charges
// no fee; a face of 1e12 split 1e-9 and 1 − 1e-9 above 1,000,000 stays
// finite and keeps 1,000,000 exactly; a UL policy whose account value runs
// out lapses (month 16) with finite ceded columns.
func TestAuditPoolBoundaries(t *testing.T) {
	basis := ulTestBasis(t, 0.01, 0.05)
	mp := auditULPoint(2.5e6, 3e5, DBLevel)
	zero := project(t, treatyEngine(t, basis, ProductUL, 120, poolMember(t, "a", 0.6, 0, 1), poolMember(t, "b", 0.4, 0, 1)), mp)
	qa, qb := quotaYRT(t, 0.6, reinsurance.NARLessAccountValue), quotaYRT(t, 0.4, reinsurance.NARLessAccountValue)
	qa.Name, qb.Name = "a", "b"
	// quotaYRT's rate scalar is 1.5; the pool members' is 1
	qa.Rates, qb.Rates = assumptions.Flat(reinsurance.YRTRates{Table: yrtRateTable(t), Scalar: 1}), assumptions.Flat(reinsurance.YRTRates{Table: yrtRateTable(t), Scalar: 1})
	quota := project(t, treatyEngine(t, basis, ProductUL, 120, qa, qb), mp)
	for m := range zero.Flows.InForce {
		for k := range 2 {
			if z, q := &zero.Flows.Ceded[k], &quota.Flows.Ceded[k]; z.NAR[m] != q.NAR[m] || z.YRTPremiums[m] != q.YRTPremiums[m] || z.DeathBenefits[m] != q.DeathBenefits[m] {
				t.Fatalf("month %d, %s: R = 0 cedes NAR %v premium %v death benefits %v; the quota share %v, %v, %v", m, z.Name,
					z.NAR[m], z.YRTPremiums[m], z.DeathBenefits[m], q.NAR[m], q.YRTPremiums[m], q.DeathBenefits[m])
			}
		}
	}

	atR := poolMember(t, "at_r", 1, 1e6, 1)
	atR.PerPolicyAnnual = 120
	r := project(t, treatyEngine(t, basis, ProductUL, 12, atR), auditULPoint(1e6, 3e5, DBIncreasing))
	// The audit found 0 ceded and no fee. R2b landed (TestFeeAtRetention):
	// a face at R charges no per-policy fee (120 a year, about 98 a month on
	// these lives), asserted as a premium of at most 1e-9 in every month. The
	// NAR is the face to rounding (the death benefit less the account value
	// it holds), so it is 0 in 11 of the 12 months and a residue of 1.1e-9
	// in month 4 (index 3), whose premium is that residue times the rate,
	// 3.8e-13: the audit's "0" holds to 1e-6, not to the bit.
	for m, n := range r.Flows.Ceded[0].NAR {
		prem := r.Flows.Ceded[0].YRTPremiums[m]
		if math.Abs(n) > 1e-6 || prem > 1e-9 || (n == 0 && prem != 0) {
			t.Fatalf("option B, face = R, month %d: ceded NAR %v, premium %v; want 0 (to 1e-6) and no fee", m, n, prem)
		}
	}

	big := auditULPoint(1e12, 3e5, DBLevel)
	big.ModalPremium = 1e8
	r = project(t, treatyEngine(t, basis, ProductUL, 12, poolMember(t, "tiny", 1e-9, 1e6, 1), poolMember(t, "rest", 1-1e-9, 1e6, 1)), big)
	f := &r.Flows
	for m := range f.InForce {
		if f.InForce[m] == 0 {
			continue
		}
		ceded := 0.0
		for k := range f.Ceded {
			if c := &f.Ceded[k]; math.IsNaN(c.NAR[m]+c.YRTPremiums[m]+c.DeathBenefits[m]) || math.IsInf(c.NAR[m]+c.YRTPremiums[m], 0) {
				t.Fatalf("face 1e12 month %d: %s is not finite", m, c.Name)
			}
			ceded += f.Ceded[k].NAR[m] / f.InForce[m]
		}
		if kept := ulNAR(f, m) - ceded; kept != 1e6 {
			t.Fatalf("face 1e12 month %d: kept %v, want 1,000,000", m, kept)
		}
	}

	runsOut := auditULPoint(2.5e5, 2000, DBLevel)
	runsOut.ModalPremium = 0
	r = project(t, treatyEngine(t, basis, ProductUL, 120, poolMember(t, "a", 0.6, 1e5, 1), poolMember(t, "b", 0.4, 1e5, 1)), runsOut)
	for k := range r.Flows.Ceded {
		c := &r.Flows.Ceded[k]
		for m := range c.NAR {
			if v := c.NAR[m] + c.YRTPremiums[m] + c.DeathBenefits[m]; math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("account value runs out, month %d: %s is not finite", m, c.Name)
			}
		}
	}
	// The block has no premium and an account value of 2,000 a policy that
	// the charges run down: the voluntary lapse (about 0.04 of 10 policies a
	// month) is all there is until month 16 (index 15), when what is left of
	// the account value cannot cover the charges and every policy still in
	// force lapses (9.254 of 9.262, the rest die). In force is 0 from month
	// 17 on and EndInForce is 0; nothing before then is a zero-AV lapse.
	f = &r.Flows
	for m := range 15 {
		if f.InForce[m] == 0 || f.Lapses[m] > 0.05*f.InForce[m] {
			t.Fatalf("account value runs out, month %d: in force %v, lapses %v; want the voluntary lapse only", m+1, f.InForce[m], f.Lapses[m])
		}
	}
	if f.Lapses[15] < 0.99*(f.InForce[15]-f.Deaths[15]) || f.Lapses[15] > f.InForce[15] {
		t.Errorf("account value runs out, month 16: lapses %v of %v in force (deaths %v); want all the survivors to lapse", f.Lapses[15], f.InForce[15], f.Deaths[15])
	}
	if f.InForce[16] != 0 || r.EndInForce != 0 {
		t.Errorf("account value runs out: in force %v in month 17, %v at the end; want 0", f.InForce[16], r.EndInForce)
	}
}

// A12: the kitchen sink, loaded from YAML. Coinsurance 30% recaptured after
// year 6 with a fee, modco 20% at 4%, and on the retained NAR: l1a 60% and
// l1b 40% of the band from 250,000 to 1,000,000 (l1b recaptured after year
// 3), and l2 all of it above 1,000,000 for the records naming it. Option B,
// face 4,000,000, 240 months, with and without a record naming l2. Every
// month: each YRT member cedes its share of its band of (1 − the month's
// coinsurance and modco shares) × NAR; the shares add up to at most 1; the
// ceded death benefits are at most the gross.
func TestAuditKitchenSink(t *testing.T) {
	ts, err := reinsurance.Load(writeTreaties(t, `treaties:
  - {name: coins, form: coinsurance, quota_share: 0.30, allowance_pct_of_premium_by_policy_year: [0.5, 0.05], recapture_after_policy_year: 6, recapture_fee: 25}
  - {name: mod, form: modco, quota_share: 0.20, allowance_pct_of_premium_by_policy_year: [0.1], modco_rate: 0.04}
  - {name: l1a, form: yrt, applies_to_retained: true, nar_basis: death_benefit_less_account_value, excess_of_retention: 250000, layer_limit: 1000000, quota_share: 0.6, per_policy_annual: 12, rates: {table: `+yrtTablePath(t)+`, scalar: 1}}
  - {name: l1b, form: yrt, applies_to_retained: true, nar_basis: death_benefit_less_account_value, excess_of_retention: 250000, layer_limit: 1000000, quota_share: 0.4, recapture_after_policy_year: 3, rates: {table: `+yrtTablePath(t)+`, scalar: 1}}
  - {name: l2, form: yrt, applies_to_retained: true, nar_basis: death_benefit_less_account_value, excess_of_retention: 1000000, applies_to_treaty_field: true, rates: {table: `+yrtTablePath(t)+`, scalar: 1}}
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(ts.Warnings) != 0 {
		t.Errorf("warnings %v", ts.Warnings)
	}
	for _, tr := range ts.Treaties[2:] {
		if tr.RetentionBasis != reinsurance.RetentionConstant {
			t.Errorf("%s: retention basis %s, want constant (the default beside coinsurance)", tr.Name, tr.RetentionBasis)
		}
	}
	e, err := NewEngine(ulTestBasis(t, 0.01, 0.05), Config{Product: ProductUL, HorizonMonths: 240})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	if err := e.SetTreaties(ts); err != nil {
		t.Fatal(err)
	}
	band := func(x, lo, hi float64) float64 { return math.Max(0, math.Min(x, hi)-lo) }
	for _, field := range []string{"", "l2"} {
		mp := auditULPoint(4e6, 3e5, DBIncreasing)
		mp.Treaty = field
		r := project(t, e, mp)
		f := &r.Flows
		for m := range f.InForce {
			if f.InForce[m] == 0 {
				continue
			}
			retained := 1 - f.Ceded[0].Share[m] - f.Ceded[1].Share[m]
			amount := retained * ulNAR(f, m)
			l1b := 0.4
			if f.PolicyYear[m] > 3 {
				l1b = 0
			}
			l2 := 0.0
			if field == "l2" {
				l2 = band(amount, 1e6, math.Inf(1))
			}
			want := []float64{0.6 * band(amount, 2.5e5, 1e6), l1b * band(amount, 2.5e5, 1e6), l2}
			shares, cededDB := 0.0, 0.0
			for k := range f.Ceded {
				shares += f.Ceded[k].Share[m]
				cededDB += f.Ceded[k].DeathBenefits[m]
				if k >= 2 && !nearRel(f.Ceded[k].NAR[m]/f.InForce[m], want[k-2], 1e-12) {
					t.Fatalf("field %q month %d: %s cedes %v, want %v", field, m, f.Ceded[k].Name, f.Ceded[k].NAR[m]/f.InForce[m], want[k-2])
				}
			}
			if shares > 1+1e-12 || cededDB > f.DeathBenefits[m]*(1+1e-12)+1e-9 {
				t.Fatalf("field %q month %d: shares %v, ceded death benefits %v of %v", field, m, shares, cededDB, f.DeathBenefits[m])
			}
		}
		want := "coins;mod;l1a;l1b"
		if field != "" {
			want += ";l2"
		}
		if r.Summary.Treaties != want {
			t.Errorf("field %q: summary treaties %q, want %q", field, r.Summary.Treaties, want)
		}
	}
}

// A5 and A7 at the engine: a pool of 50%, 30% and 25% above 1,000,000, and
// 60% above 5,000,000 with 50% above 6,000,000, are refused when the
// treaties are set, before any policy. The per-month check alone would
// catch them only on a policy whose NAR reaches the band (A5a, a face of
// 2,500,000), not on the block's policies below it (A5b, a face of
// 500,000; A7).
func TestAuditOverCommittedAtLoad(t *testing.T) {
	basis := ulTestBasis(t, 0.01, 0.05)
	pool := []*reinsurance.Treaty{poolMember(t, "pool_a", 0.5, 1e6, 1), poolMember(t, "pool_b", 0.3, 1e6, 1), poolMember(t, "pool_c", 0.25, 1e6, 1)}
	bandRefused(t, basis, ProductUL, []string{"the net amount at risk from 1,000,000 up — 105% in total (pool_a 50%, pool_b 30%, pool_c 25%)"}, pool...)
	if _, err := bandUncheckedEngine(t, basis, ProductUL, 24, pool...).Project(auditULPoint(2.5e6, 3e5, DBLevel)); err == nil ||
		!strings.Contains(err.Error(), "from 1,000,000 up at 105%") {
		t.Errorf("A5a per month: %v", err)
	}
	project(t, bandUncheckedEngine(t, basis, ProductUL, 24, pool...), auditULPoint(5e5, 3e5, DBLevel))
	overlap := []*reinsurance.Treaty{poolMember(t, "low", 0.6, 5e6, 1), poolMember(t, "high", 0.5, 6e6, 1)}
	bandRefused(t, basis, ProductUL, []string{"from 6,000,000 up — 110% in total (low 60%, high 50%)"}, overlap...)
	project(t, bandUncheckedEngine(t, basis, ProductUL, 24, overlap...), auditULPoint(2.5e6, 3e5, DBIncreasing))
}

// A6b: a pool whose members measure the NAR on different bases, each 50%
// above 50,000: pool_a on the death benefit less the account value, pool_b
// on the death benefit. Face 400,000, account value 300,000, no corridor:
// the true NAR is 100,000; pool_a cedes 25,000 and pool_b 175,000, so the
// company would keep −100,000. The treaty set is refused when it is set
// (one NAR basis per line, CheckTreatySet), though the band check passes
// (the pool is 100% of its band). Set past the load checks, the run stops
// in month 1 with the runtime check's error, the backstop.
func TestAuditMixedNARBasesStopTheRun(t *testing.T) {
	basis := ulTestBasis(t, 0.01, 0.05)
	basis.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorNone}
	a := poolMember(t, "pool_a", 0.5, 5e4, 1)
	b := poolMember(t, "pool_b", 0.5, 5e4, 1)
	b.NARBasis = reinsurance.NARDeathBenefit
	e, err := NewEngine(basis, Config{Product: ProductUL, HorizonMonths: 24, ValuationDate: date(2026, 1, 31)})
	if err != nil {
		t.Fatal(err)
	}
	e.SetReserveBasis(testReserves{})
	ts := &reinsurance.Treaties{Treaties: []*reinsurance.Treaty{a, b}, SourceFile: "test.yaml"}
	const refused = "test.yaml: the YRT treaties measure the net amount at risk differently — pool_a uses death_benefit_less_account_value, " +
		"pool_b uses death_benefit. Use the same nar_basis on every YRT treaty on the line."
	if err := e.SetTreaties(ts); err == nil || err.Error() != refused {
		t.Fatalf("the load check: %v, want %q", err, refused)
	}
	if err := ts.CheckBands(""); err != nil {
		t.Fatalf("the band check: %v", err)
	}
	if err := e.useTreaties(ts); err != nil {
		t.Fatal(err)
	}
	_, err = e.Project(auditULPoint(4e5, 3e5, DBLevel))
	var ne *NARError
	if !errors.As(err, &ne) {
		t.Fatalf("want a NAR error, got %v", err)
	}
	want := `Reinsurance error on record ul, projection month 1 (2026-02), policy year 3:
the treaties cede more net amount at risk than the policy has.
  Net amount at risk: 100,000.00 (death benefit less account value, the smallest of the treaties' bases)
  Retention: 50,000.00
  Ceded: pool_a 25,000.00, pool_b 175,000.00 — total 200,000.00
  Kept by the company: -100,000.00
Likely cause: pool_a measures the net amount at risk as death benefit less account value,
but pool_b measures it as death benefit. Use the same nar_basis on every YRT treaty on this line.`
	if err.Error() != want {
		t.Errorf("got\n%s\nwant\n%s", err, want)
	}
}

// The runtime check on constructed amounts: a whole-life policy of face
// 200,000 (the NAR on nar_basis death_benefit) with a YRT quota share of
// 50%, its ceded NAR in month 4 set by hand. Ceded above the NAR by more
// than 1e-9 of it stops the run (the company keeps a negative amount), as
// does a coinsurance share plus YRT ceding more than all of it; just inside
// the tolerance is accepted.
func TestCededNARCheck(t *testing.T) {
	c := coinsurance("coins", 0.4)
	y := quotaYRT(t, 0.5, reinsurance.NARDeathBenefit)
	y.AppliesToRetained = true
	e := treatyEngine(t, wlBasis(t), ProductWholeLife, 12, c, y)
	mp := wlPoint()
	r := project(t, e, mp)
	pts, err := e.treaties.For(mp.Policy(), mp.RetentionFace(), e.deathBenefitLevel(&mp), mp.Treaty)
	if err != nil {
		t.Fatal(err)
	}
	cf := &r.Flows
	const m = 3
	nar, n := cf.DeathBenefitBOM[m], cf.InForce[m]
	if err := e.checkCededNAR(cf, &mp, pts, r.Summary.OpeningReserve); err != nil {
		t.Fatalf("as projected: %v", err)
	}
	for _, c := range []struct {
		name  string
		yrt   float64 // the YRT ceded NAR per policy
		fails bool
	}{
		{"just inside the tolerance", 0.6*nar + 0.5e-9*nar, false},
		{"ceded above the NAR", 0.6*nar + 2e-9*nar, true},
		{"kept below 0", 0.7 * nar, true},
	} {
		saved := cf.Ceded[1].NAR[m]
		cf.Ceded[1].NAR[m] = n * c.yrt
		err := e.checkCededNAR(cf, &mp, pts, r.Summary.OpeningReserve)
		cf.Ceded[1].NAR[m] = saved
		var ne *NARError
		if !c.fails {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if !errors.As(err, &ne) || ne.Month != m+1 || !near(ne.NAR, nar, 1e-9) || !near(ne.Total, 0.4*nar+c.yrt, 1e-6) || ne.NAR-ne.Total >= 0 {
			t.Errorf("%s: %+v (%v)", c.name, ne, err)
			continue
		}
		for _, s := range []string{"projection month 4, policy year 1:", "  Net amount at risk: 200,000.00 (death benefit)", "  Retention: none",
			"  Ceded: coins 80,000.00, y ", "Likely cause: this is an engine error and should be reported."} {
			if !strings.Contains(err.Error(), s) {
				t.Errorf("%s: %q does not say %q", c.name, err, s)
			}
		}
	}
}

// A2 (SPEC_R2a): a 100% YRT treaty above 1,000,000 on face 2,500,000 and an
// account value of 900,000 per policy, option A, loaded from YAML. With no
// nar_basis it is refused on UL (there is no default on an account value
// product). With death_benefit_less_account_value it cedes the audit's
// "less AV" column, and with death_benefit, set explicitly, its
// "death_benefit" column: the ceded NAR per policy and the YRT premium
// (10 policies, the test table's 4 per 1,000 a year in policy years 3 and
// on) in months 1, 61 and 120. Month 1's figures are the audit's; months
// 61 and 120 move with the account value now that the contract's steps are
// at the monthiversary (USL02_1 Phase 2): the ceded NAR is the hand roll's
// death benefit less its account value (auditRoll) less 1,000,000, its
// premium the in force × 4 / 1,000 / 12 of it, and the roll on the audit's
// mid-month convention gives the audit's figures (186,481 and 457.41 less
// AV in month 61; 1,660,996 and 3,013.39 on the death benefit in month 120).
func TestAuditNARBasisUL(t *testing.T) {
	treaty := func(nar string) *reinsurance.Treaties {
		t.Helper()
		ts, err := reinsurance.Load(writeTreaties(t, "treaties:\n  - {name: y, form: yrt, excess_of_retention: 1000000"+nar+
			", rates: {table: "+yrtTablePath(t)+", scalar: 1}}\n"))
		if err != nil {
			t.Fatal(err)
		}
		ts.Treaties[0].Rates = assumptions.Flat(reinsurance.YRTRates{Table: yrtRateTable(t), Scalar: 1}) // the audit's table
		return ts
	}
	basis := ulTestBasis(t, 0.01, 0.05)
	const missing = `Line "ul_pool", treaty y: set nar_basis. On a UL product the net amount at risk is usually the death benefit less the account value ` +
		"(death_benefit_less_account_value). Use death_benefit only if the treaty really cedes the whole death benefit."
	if err := CheckTreatySet("ul_pool", ProductUL, treaty("")); err == nil || err.Error() != missing {
		t.Errorf("no nar_basis: %v, want %q", err, missing)
	}
	e, err := NewEngine(basis, Config{Product: ProductUL, HorizonMonths: 120})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetTreaties(treaty("")); err == nil || !strings.Contains(err.Error(), "treaty y: set nar_basis") {
		t.Errorf("SetTreaties with no nar_basis: %v", err)
	}
	ceded := func(h auditRollResult, nar reinsurance.NARBasis, m int) float64 {
		x := h.dbStart[m]
		if nar == reinsurance.NARLessAccountValue {
			x -= h.start[m]
		}
		return math.Max(x-1e6, 0)
	}
	audit, now := auditRoll(t, 2.5e6, 9e5, DBLevel, 120, 0.5), auditRoll(t, 2.5e6, 9e5, DBLevel, 120, 0)
	if got := [4]float64{ceded(audit, reinsurance.NARLessAccountValue, 60), ceded(audit, reinsurance.NARDeathBenefit, 119)}; math.Round(got[0]) != 186481 || math.Round(got[1]) != 1660996 {
		t.Errorf("the hand roll on the audit's convention: %.2f less AV in month 61, %.2f on the death benefit in month 120; the audit's 186,481 and 1,660,996", got[0], got[1])
	}
	for _, c := range []struct {
		nar           reinsurance.NARBasis
		ceded, premia [3]float64
	}{
		{reinsurance.NARLessAccountValue, [3]float64{600000, ceded(now, reinsurance.NARLessAccountValue, 60), 0}, [3]float64{2000.00, -1, 0.00}},
		{reinsurance.NARDeathBenefit, [3]float64{1500000, 1500000, ceded(now, reinsurance.NARDeathBenefit, 119)}, [3]float64{5000.00, 3679.29, -1}},
	} {
		ts := treaty(", nar_basis: " + string(c.nar))
		if err := CheckTreatySet("ul_pool", ProductUL, ts); err != nil {
			t.Fatalf("%s: %v", c.nar, err)
		}
		r := project(t, treatyEngine(t, basis, ProductUL, 120, ts.Treaties...), auditULPoint(2.5e6, 9e5, DBLevel))
		f := &r.Flows
		for i, m := range []int{0, 60, 119} {
			ceded := f.Ceded[0].NAR[m] / f.InForce[m]
			premium := math.Round(f.Ceded[0].YRTPremiums[m]*100) / 100
			wantPremium := c.premia[i]
			if wantPremium < 0 { // the hand roll's: the in force × 4 / 1,000 / 12 of the ceded NAR
				wantPremium = math.Round(c.ceded[i]*f.InForce[m]*4/1000/12*100) / 100
			}
			if !nearRel(ceded, c.ceded[i], 1e-12) || premium != wantPremium {
				t.Errorf("%s month %d: ceded NAR %.2f, YRT premium %.2f; want %.2f and %.2f", c.nar, m+1, ceded, premium, c.ceded[i], wantPremium)
			}
		}
	}
}

// A3 (SPEC_R2a, F2): coinsurance of 50% beside a YRT pool of 60% and 40%
// above 2,000,000 on the whole net amount at risk, on UL, cedes the band
// above 2,000,000 at 150%. It is refused when the treaties are set, each
// pool member named; R1's band check refuses it too. With
// applies_to_retained on both members it is accepted.
func TestAuditCoinsuranceBesideWholePool(t *testing.T) {
	pool := func() []*reinsurance.Treaty {
		return []*reinsurance.Treaty{coinsurance("coins", 0.5), poolMember(t, "pool_a", 0.6, 2e6, 1), poolMember(t, "pool_b", 0.4, 2e6, 1)}
	}
	ts := &reinsurance.Treaties{Treaties: pool(), SourceFile: "test.yaml"}
	want := []string{
		`Line "ul_base_pool": pool_a cedes from the whole net amount at risk, but the line also has coinsurance (coins, 50%), which already cedes 50% of every dollar. ` +
			"Set applies_to_retained: true on pool_a so it cedes from what the company keeps after coinsurance.",
		`Line "ul_base_pool": pool_b cedes from the whole net amount at risk, but the line also has coinsurance (coins, 50%), which already cedes 50% of every dollar. ` +
			"Set applies_to_retained: true on pool_b so it cedes from what the company keeps after coinsurance.",
	}
	if err := CheckTreatySet("ul_base_pool", ProductUL, ts); err == nil || err.Error() != strings.Join(want, "\n") {
		t.Errorf("A3: %v, want\n%s", err, strings.Join(want, "\n"))
	}
	bandRefused(t, ulTestBasis(t, 0.01, 0.05), ProductUL, []string{"pool_a cedes from the whole net amount at risk", "from 2,000,000 up — 150% in total"}, pool()...)
	retained := pool()
	for _, y := range retained[1:] {
		y.AppliesToRetained = true
	}
	if err := CheckTreatySet("ul_base_pool", ProductUL, &reinsurance.Treaties{Treaties: retained}); err != nil {
		t.Errorf("applies_to_retained: %v", err)
	}
	project(t, treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 24, retained...), auditULPoint(2.5e6, 1e5, DBLevel))
}
