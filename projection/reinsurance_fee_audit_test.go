package projection

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// The reinsurance audit's fee cases (SPEC_R2b; F5 and F6 in SPEC_R0): a
// YRT treaty's per_policy_annual fee is charged in a month only on a policy
// it cedes some NAR that month, under either retention basis, and its
// recapture_fee only on a policy it ceded in some projected month. On the
// audit's fixture (auditULPoint, reinsurance_audit_test.go).

// feeBases are the two retention bases, each given.
var feeBases = []reinsurance.RetentionBasis{reinsurance.RetentionProportional, reinsurance.RetentionConstant}

// feeMember is a pool member (100% above R, less the account value) on a
// retention basis, with a per-policy annual fee.
func feeMember(t *testing.T, R float64, basis reinsurance.RetentionBasis, fee float64) *reinsurance.Treaty {
	y := poolMember(t, "y", 1, R, 1)
	y.RetentionBasis, y.RetentionBasisSet = basis, true
	y.PerPolicyAnnual = fee
	return y
}

// A8: an account value of 260,000 on a face of 200,000 with no corridor,
// so the death benefit is the account value and the NAR is 0, and a fee of
// 120 a year. Nothing is ceded, so the YRT premium is 0.00 in month 1 (and
// every month) under both bases, as a quota share (R = 0) and above
// R = 100,000; the audit found 100.00, the fee alone, under proportional.
// A recapture fee on that policy is not charged either: it was never ceded.
func TestFeeWithNoNAR(t *testing.T) {
	basis := ulTestBasis(t, 0.01, 0.05)
	basis.UniversalLife.Corridor = assumptions.Corridor{Kind: assumptions.CorridorNone}
	for _, rb := range feeBases {
		for _, R := range []float64{0, 1e5} {
			y := feeMember(t, R, rb, 120)
			y.RecaptureAfterPolicyYear, y.RecaptureFee = 3, 100
			r := project(t, treatyEngine(t, basis, ProductUL, 24, y), auditULPoint(2e5, 2.6e5, DBLevel))
			f, c := &r.Flows, &r.Flows.Ceded[0]
			if n := ulNAR(f, 0); n != 0 {
				t.Fatalf("%s R %v: the NAR in month 1 is %v, want 0 (the fixture)", rb, R, n)
			}
			if got := math.Round(c.YRTPremiums[0]*100) / 100; got != 0 {
				t.Errorf("%s R %v: YRT premium in month 1 %.2f, want 0.00", rb, R, got)
			}
			for m := range f.InForce {
				if c.YRTPremiums[m] != 0 || c.RecapturePayment[m] != 0 {
					t.Fatalf("%s R %v month %d: YRT premium %v, recapture payment %v; want 0 (nothing ceded)", rb, R, m, c.YRTPremiums[m], c.RecapturePayment[m])
				}
			}
		}
	}
}

// The fee rule month by month, closed form on the gross columns: with
// NAR = max(0, death benefit − account value) per policy, the ceded NAR is
// (face − R) / face × NAR under proportional, max(0, NAR − R) under
// constant, and the YRT premium the in force × (ceded NAR × rate / 1,000 +
// fee) / 12 in a month the ceded NAR is above 0, else 0. On face 2,500,000
// above R = 1,000,000, option A: with a premium the account value grows,
// the NAR falls below R and the fee stops under constant (proportional
// cedes, and charges, every month, as before); with no premium the account
// value runs down from 1,600,000, the NAR rises from 900,000 above R and
// the fee starts.
func TestFeeFollowsCededNAR(t *testing.T) {
	const R, fee = 1e6, 120.0
	basis := ulTestBasis(t, 0.01, 0.05)
	falls := auditULPoint(2.5e6, 3e5, DBLevel)
	rises := auditULPoint(2.5e6, 1.6e6, DBLevel)
	rises.ModalPremium = 0
	for _, c := range []struct {
		name string
		mp   ModelPoint
	}{{"NAR falls", falls}, {"NAR rises", rises}} {
		for _, rb := range feeBases {
			r := project(t, treatyEngine(t, basis, ProductUL, 240, feeMember(t, R, rb, fee)), c.mp)
			f, cd := &r.Flows, &r.Flows.Ceded[0]
			charged, free := 0, 0
			for m := range f.InForce {
				if f.InForce[m] == 0 {
					continue
				}
				nar := ulNAR(f, m)
				ceded := (c.mp.Face - R) / c.mp.Face * nar
				if rb == reinsurance.RetentionConstant {
					ceded = math.Max(0, nar-R)
				}
				want := 0.0
				if ceded > 0 {
					want = f.InForce[m] * (ceded*testYRTRate(f.PolicyYear[m])/1000 + fee) / 12
					charged++
				} else {
					free++
				}
				if !nearRel(cd.YRTPremiums[m], want, 1e-9) {
					t.Fatalf("%s, %s, month %d: YRT premium %v, want %v (ceded NAR %v)", c.name, rb, m, cd.YRTPremiums[m], want, ceded)
				}
			}
			// Both kinds of month occur under constant; proportional cedes throughout.
			if charged == 0 || rb == reinsurance.RetentionConstant && free == 0 {
				t.Fatalf("%s, %s: %d months charged, %d free; the fixture should give both under constant", c.name, rb, charged, free)
			}
		}
	}
}

// A11: option B with the face exactly at R = 1,000,000. The NAR is the face
// to rounding, so nothing is ceded and no fee is charged in any month,
// under either basis. Under constant the ceded NAR is a rounding residue
// (about 1e-10 per policy) in some months: the fee needs the amount in the
// layer above narTolerance × the NAR (1e-9 relative, the
// cedes-more-than-the-NAR check's rounding), so the residue charges no fee;
// its risk premium (the residue × the rate) is charged as before.
func TestFeeAtRetention(t *testing.T) {
	basis := ulTestBasis(t, 0.01, 0.05)
	for _, rb := range feeBases {
		r := project(t, treatyEngine(t, basis, ProductUL, 12, feeMember(t, 1e6, rb, 120)), auditULPoint(1e6, 3e5, DBIncreasing))
		f, c := &r.Flows, &r.Flows.Ceded[0]
		for m := range f.InForce {
			risk := c.NAR[m] * testYRTRate(f.PolicyYear[m]) / 12000
			if !near(c.YRTPremiums[m], risk, 1e-9) || math.Abs(c.NAR[m]) > narTolerance*1e6*f.InForce[m] {
				t.Fatalf("%s month %d: ceded NAR %v, YRT premium %v; want 0 to rounding and no fee", rb, m, c.NAR[m], c.YRTPremiums[m])
			}
		}
	}
}

// A treaty with a tiny share still cedes the policy: the fee test reads the
// amount the share applies to, not the treaty's own ceded NAR. A pool of
// 1e-9 and 1 − 1e-9 above R = 1,000,000 on a face of 1e12 (A11's), with a
// fee of 120 on the tiny member, and a quota share of 1e-9 on face
// 2,500,000 and an account value of 300,000: each month the YRT premium is
// the in force × (ceded NAR per policy × rate / 1,000 + 120) / 12, the risk
// premium as with no fee plus the fee.
func TestFeeOnATinyShare(t *testing.T) {
	const fee, tiny = 120.0, 1e-9
	basis := ulTestBasis(t, 0.01, 0.05)
	big := auditULPoint(1e12, 3e5, DBLevel)
	big.ModalPremium = 1e8
	pool := func(f float64) []*reinsurance.Treaty {
		a, b := poolMember(t, "tiny", tiny, 1e6, 1), poolMember(t, "rest", 1-tiny, 1e6, 1)
		a.PerPolicyAnnual = f
		return []*reinsurance.Treaty{a, b}
	}
	quota := func(f float64) []*reinsurance.Treaty {
		q := quotaYRT(t, tiny, reinsurance.NARLessAccountValue)
		q.PerPolicyAnnual = f
		return []*reinsurance.Treaty{q}
	}
	for _, c := range []struct {
		name      string
		mp        ModelPoint
		treaties  func(float64) []*reinsurance.Treaty
		ceded     func(nar float64) float64
		rateScale float64
	}{
		{"pool member of 1e-9", big, pool, func(nar float64) float64 { return tiny * math.Max(0, nar-1e6) }, 1},
		{"quota share of 1e-9", auditULPoint(2.5e6, 3e5, DBLevel), quota, func(nar float64) float64 { return tiny * nar }, 1.5},
	} {
		with := project(t, treatyEngine(t, basis, ProductUL, 12, c.treaties(fee)...), c.mp)
		without := project(t, treatyEngine(t, basis, ProductUL, 12, c.treaties(0)...), c.mp)
		f, w, n := &with.Flows, &with.Flows.Ceded[0], &without.Flows.Ceded[0]
		charged := 0
		for m := range f.InForce {
			if f.InForce[m] == 0 {
				continue
			}
			charged++
			ceded := c.ceded(ulNAR(f, m))
			risk := f.InForce[m] * ceded * testYRTRate(f.PolicyYear[m]) * c.rateScale / 12000
			if ceded <= 0 || !nearRel(n.YRTPremiums[m], risk, 1e-9) {
				t.Fatalf("%s month %d: risk premium %v, want %v (ceded NAR per policy %v)", c.name, m, n.YRTPremiums[m], risk, ceded)
			}
			if !nearRel(w.YRTPremiums[m], risk+f.InForce[m]*fee/12, 1e-12) {
				t.Fatalf("%s month %d: YRT premium %v, want the risk premium %v plus the fee %v", c.name, m, w.YRTPremiums[m], risk, f.InForce[m]*fee/12)
			}
		}
		if charged == 0 {
			t.Fatalf("%s: no month in force", c.name)
		}
	}
}

// inForceAtYear5 is the audit fixture's policies in force at the start of
// policy year 5 (month 25, from 24 months in): 10 × ((1 − 1%)(1 − 5%))²
// from the decrement table, 8.8454025.
const inForceAtYear5 = 10 * 0.99 * 0.95 * 0.99 * 0.95

// A9: recapture after policy year 4 with a recapture fee of 100, on face
// 2,500,000 and an account value of 300,000, options A and B. Above R =
// 3,000,000 the NAR (at most 2,500,000) is never ceded: the recapture
// payment is 0. Above R = 1,000,000 it is ceded every month: the payment,
// in month 24 (the last ceded month), is −100 × the policies in force at
// recapture, −884.54.
func TestRecaptureFeeAudit(t *testing.T) {
	basis := ulTestBasis(t, 0.01, 0.05)
	for _, opt := range []DeathBenefitOption{DBLevel, DBIncreasing} {
		for _, c := range []struct {
			R, want float64
		}{{3e6, 0}, {1e6, -884.54}} {
			y := poolMember(t, "y", 1, c.R, 1)
			y.RecaptureAfterPolicyYear, y.RecaptureFee = 4, 100
			r := project(t, treatyEngine(t, basis, ProductUL, 60, y), auditULPoint(2.5e6, 3e5, opt))
			pay := r.Flows.Ceded[0].RecapturePayment
			total := 0.0
			for m, p := range pay {
				if m != 23 && p != 0 {
					t.Fatalf("%s R %v: recapture payment %v in month %d, want it in month 24 only", opt, c.R, p, m+1)
				}
				total += p
			}
			if got := math.Round(total*100) / 100; got != c.want {
				t.Errorf("%s R %v: recapture payment %.2f, the audit's %.2f", opt, c.R, got, c.want)
			}
			if c.want != 0 && !nearRel(pay[23], -100*inForceAtYear5, 1e-12) {
				t.Errorf("%s R %v: recapture payment %v, want −100 × %v", opt, c.R, pay[23], inForceAtYear5)
			}
		}
	}
}

// The new recapture case: option A, face 2,500,000, account value 900,000,
// R = 1,500,000. The NAR starts at 1,600,000, above R, and the growing
// account value takes it to R or below from month 14, so the treaty cedes
// in the first months only and nothing in month 24, the last before the
// recapture after policy year 4. The policy was ceded, so the fee of 100 is
// charged: the payment is −100 × the policies in force at recapture,
// −884.54 (it was 0 when only the last ceded month counted).
func TestRecaptureFeeAfterNARRunsOff(t *testing.T) {
	const R = 1.5e6
	y := poolMember(t, "y", 1, R, 1)
	y.RecaptureAfterPolicyYear, y.RecaptureFee = 4, 100
	r := project(t, treatyEngine(t, ulTestBasis(t, 0.01, 0.05), ProductUL, 60, y), auditULPoint(2.5e6, 9e5, DBLevel))
	f, c := &r.Flows, &r.Flows.Ceded[0]
	if ulNAR(f, 0) <= R || ulNAR(f, 23) > R || c.NAR[23] != 0 {
		t.Fatalf("fixture: NAR %v in month 1 and %v in month 24 (ceded %v), want above and at most R", ulNAR(f, 0), ulNAR(f, 23), c.NAR[23])
	}
	for m, p := range c.RecapturePayment {
		want := 0.0
		if m == 23 {
			want = -100 * inForceAtYear5
		}
		if !nearRel(p, want, 1e-12) {
			t.Fatalf("month %d: recapture payment %v, want %v", m+1, p, want)
		}
	}
	if got := math.Round(c.RecapturePayment[23]*100) / 100; got != -884.54 {
		t.Errorf("recapture payment %.2f, want −884.54", got)
	}
}
