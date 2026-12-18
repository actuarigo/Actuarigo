package projection

import (
	"hash/maphash"
	"math"
	"time"
	"unsafe"
)

// groupSeed seeds the group key hash (Engine.Group's index). The hash only
// buckets the keys: records share a model point only when their keys are
// equal, and model points keep the order of their first records, so the
// seed changes nothing a run writes.
var groupSeed = maphash.MakeSeed()

// keyHash accumulates a hash of a groupKey, field by field. Each field is
// mixed in so that equal fields (==) mix in equal values: a float's 0 and
// −0 alike, a time by its instant, a pointer by its address.
type keyHash uint64

func (h *keyHash) u(v uint64) {
	x := (uint64(*h) ^ v) * 0x9e3779b97f4a7c15
	*h = keyHash(x ^ x>>29)
}

func (h *keyHash) i(v int) { h.u(uint64(v)) }

func (h *keyHash) b(v bool) {
	if v {
		h.u(1)
	} else {
		h.u(0)
	}
}

func (h *keyHash) f(v float64) {
	if v == 0 {
		h.u(0) // 0 and −0 are equal
		return
	}
	h.u(math.Float64bits(v))
}

func (h *keyHash) s(v string) {
	if v == "" {
		h.u(0)
		return
	}
	h.u(maphash.String(groupSeed, v))
}

func (h *keyHash) t(v time.Time) {
	h.u(uint64(v.Unix()))
	h.u(uint64(v.Nanosecond()))
}

func (h *keyHash) p(v unsafe.Pointer) { h.u(uint64(uintptr(v))) }

// hash is k's hash: every field of the key is in it (TestGroupKeyHash),
// so that keys differing anywhere rarely share one. A part of the key that
// is its zero value (most records leave the other products' parts empty) is
// mixed in as one value: equal keys still hash equal, as a part equal to
// zero in one key is zero in the other.
func (k *groupKey) hash() uint64 {
	var h keyHash
	h.s(k.PlanCode)
	h.s(k.Cohort)
	h.s(k.Treaty)
	h.i(int(k.Sex))
	h.i(k.IssueAge)
	h.i(k.DurationMonths)
	h.i(k.PaidMonths)
	h.t(k.IssueDate)
	h.s(string(k.UWClass))
	h.s(string(k.Smoker))
	h.f(k.Face)
	h.f(k.FaceGrowth)
	h.p(unsafe.Pointer(k.Premium))
	h.s(string(k.PremiumMode))
	h.i(k.PayYears)
	h.f(k.ModalPremium)
	h.s(k.PremiumByPolicyYear)

	t := &k.Traditional
	if *t == (traditionalKey{}) {
		h.u(0) // a part the record leaves empty, hashed as one value
	} else {
		h.b(t.ROP)
		h.i(t.ROPYears)
		h.f(t.ROPInterest)
		h.s(string(t.ROPPaidOn))
		h.f(t.ROPPct)
		h.b(t.Graded)
		h.s(t.GradedPcts)
		h.i(t.CoverageYears)
		h.i(t.CoverageToAge)
		if t.coverEndDefaulted {
			h.u(1)
		}
		h.i(t.PLTToAge)
		h.i(t.FaceChangeYear)
		h.f(t.FaceBeforeChange)
		h.p(unsafe.Pointer(t.FacePattern))
		h.i(t.MaturityAge)
		h.b(t.HasETI)
		h.f(t.ETI.Amount)
		h.i(t.ETI.ExpiryMonth)
		h.f(t.ETI.Endowment)
	}

	a := &k.Annuity
	if *a == (AnnuityTerms{}) {
		h.u(0) // a part the record leaves empty, hashed as one value
	} else {
		h.s(string(a.BenefitType))
		h.i(a.DeferralMonths)
		h.i(a.RatedYears)
		h.s(string(a.Form))
		h.f(a.Payment)
		h.s(string(a.Frequency))
		h.i(a.CertainYears)
		h.i(a.TemporaryYears)
		h.b(a.Joint)
		h.b(a.DeferralGiven)
		h.i(int(a.JointSex))
		h.i(a.JointIssueAge)
		h.f(a.SurvivorPct)
		h.s(string(a.ReduceOn))
		h.s(string(a.Status))
		h.s(string(a.Timing))
		h.t(a.FirstPaymentDate)
		h.f(a.COLARate)
		h.s(string(a.COLAType))
		h.s(string(a.Refund))
		h.s(string(a.DeferralDeathBenefit))
		h.f(a.ROPInterest)
		h.f(a.PaymentsToDate)
		h.b(a.PaymentsToDateGiven)
		h.s(string(a.PaymentBasis))
		h.s(string(a.Impairment))
		h.f(a.UnderwrittenLE)
		h.f(a.MedicalLEReduction)
		h.b(a.MedicalLEReductionGiven)
		h.p(unsafe.Pointer(a.LumpSums))
	}

	v := &k.AccountValue
	if *v == (accountValueKey{}) {
		h.u(0) // a part the record leaves empty, hashed as one value
	} else {
		h.f(v.Value)
		h.b(v.HasMinimumCashValue)
		h.f(v.MinimumCashValue)
		h.b(v.HasCreditedRate)
		h.f(v.CreditedRate)
		h.s(v.FundByDepositYear)
		g := &v.GLWB
		h.b(g.HasBenefitBase)
		h.f(g.BenefitBase)
		h.b(g.WithdrawalsStarted)
		h.b(g.HasStartAge)
		h.i(g.StartAge)
		h.s(g.Rider)
		h.i(g.RollUpYears)
		h.b(g.HasAmount)
		h.f(g.Amount)
		h.f(g.Utilized)
		h.b(g.HasRollUpBase)
		h.f(g.RollUpBase)
		h.s(g.Withdrawing)
	}

	u := &k.UniversalLife
	if *u == (universalLifeKey{}) {
		h.u(0) // a part the record leaves empty, hashed as one value
	} else {
		h.s(string(u.DBOption))
		h.f(u.TargetPremium)
		h.b(u.HasSurrenderChargeFace)
		h.f(u.SurrenderChargeFace)
		h.b(u.HasInitialFace)
		h.f(u.InitialFace)
		h.s(string(u.SGStatus))
		h.s(string(u.PremiumPattern))
		h.s(u.SGValues)
	}

	x := &k.FIA
	if *x == (fiaKey{}) {
		h.u(0) // a part the record leaves empty, hashed as one value
	} else {
		h.s(x.Strategies)
		h.s(x.Values)
		h.s(x.Rates)
		h.s(x.ReturnsToDate)
		h.s(x.Average)
		h.s(x.PremiumAllocation)
		h.s(x.Shares)
		h.b(x.HasElapsed)
		h.i(x.Elapsed)
	}

	pt := &k.Participating
	if *pt == (ParTerms{}) {
		h.u(0) // a part the record leaves empty, hashed as one value
	} else {
		h.s(string(pt.DividendOption))
		h.f(pt.PUAFace)
		h.f(pt.DividendAccumulations)
		h.f(pt.PremiumCredit)
		h.f(pt.PremiumCreditHeld)
	}

	h.b(k.ISWL.HasGuaranteedFund)
	h.f(k.ISWL.GuaranteedFund)
	h.f(k.ISWL.IncreasedFace)
	h.s(k.Riders)
	h.f(k.Loans.Balance)
	h.b(k.Loans.HasRate)
	h.f(k.Loans.Rate)
	h.b(k.Loans.HasCollateral)
	h.f(k.Loans.Collateral)
	h.b(k.HasCommissionPaid)
	h.f(k.CommissionPaid)
	h.b(k.HasPremiumsPaid)
	h.b(k.HasPremiumFace)
	h.f(k.PremiumFace)
	h.f(k.PremiumsPaid)
	h.s(k.Attrs)
	h.s(k.Unit)
	h.b(k.averaged)
	return uint64(h)
}
