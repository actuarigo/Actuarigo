// =============================================================================
// PRODUCT:            Universal-life-type products in the VM-20 All Other
//
//	reserving category (VM-20 2.A.3, 3.B.6): today universal
//	life with no secondary guarantee; the route interest-
//	sensitive whole life (UC2a) and indexed universal life
//	with no secondary guarantee (UC2b) register for.
//
// VALUATION BASIS:    VM-20 net premium reserve (NPR), All Other category
//
//	(3.B.6): the VM-A / VM-C basic reserve, the product's own
//	legacy formula reserve (universal life: Model 585's CRVM),
//	on the 3.C.1 mortality table and the standard valuation
//	law's rate, deaths paid immediately (3.C.4), floored
//	(3.D.2), with the reinsurance credit (3.E, 8.B).
//
// REGULATORY REGIME:  US statutory (NAIC), principle-based: the Valuation
//
//	Manual's VM-20 (2026 edition); unvetted
//
// CONFIG:             the product's vm20_npr band (a ul band's record with
//
//	no secondary guarantee; an All Other band of a product
//	whose legacy method is a vm20FundLegacy).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// These calculations have not been vetted. Do not rely on them for valuation reporting. No
// credentialed reviewer has checked this method; the policy summary's
// reserve_method says so.
//
// 3.B.6 sends the All Other category to VM-A and VM-C's basic reserve: for a
// universal-life-type product, the product's legacy formula reserve exactly
// as its legacy method computes it, on VM-20's table and rate, with what
// VM-20 adds, as usStatVM20Other adds it for whole life:
//
//   - The legacy anniversary reserve (vm20FundLegacy.vm20Fund): universal
//     life's is Model 585 (us_stat_ul585.go through newUL585: the guaranteed
//     maturity premium and fund, the funding ratio capped at 1, the prorated
//     net level reserve less the prorated CRVM allowance, §5B's alternative
//     minimum) on the band's table (3.C.1: the shipped 2017 CSO) and the
//     standard valuation law's rate (as for whole life: a life_svl, fixed or
//     table rate; on a universal life band's vm20_npr formula, which its
//     records with a secondary guarantee read, the life_svl rate of the same
//     series, vm20AllOtherRate). 3.C.2's rates are not used.
//   - Deaths paid immediately (3.C.4): every death benefit × i/δ, the
//     allowance's (B) and its 19-pay cap included (the whole basis, as
//     scaleDeaths gives whole life).
//   - No deficiency reserve.
//   - Month-ends between anniversaries: Model 585's convention in
//     us_stat_ul.go, the anniversaries on each side interpolated linearly on
//     the month-end's account value (interpolatedAnniversaries).
//   - The floors of 3.D.2, as for universal life with a secondary guarantee
//     (floor3D2): the valuation mortality's cost of insurance on the net
//     amount at risk for a month and the cash surrender value.
//   - The reinsurance credit as the universal life VM-20 NPR takes it:
//     coinsurance (its ceded reserve) and modco (none), vm20ReserveCredit; a
//     YRT credit is not built and is refused, as for ULSG.
//   - The deterministic exclusion test's premiums (6.B.5.a, 6.B.6.a): the
//     legacy reserve's valuation net premiums (the first year's less the
//     allowance) and the contract's specified premium, else the guaranteed
//     maturity premium (ulDETGross).
//
// How a product registers (UC2a, UC2b): its legacy method, in usStatMethods
// (us_stat.go), implements vm20FundLegacy; its row in projection/products.go
// carries vm20Category VM20AllOther (VM20ULSG when its records with a
// secondary guarantee take 3.B.5); its band in the VM-20 template; its case
// removed from vm20NotBuilt. The All Other band method (usStatVM20Other) and
// the ULSG one (usStatVM20ULSG, for a record with no secondary guarantee)
// then hand its records to this route (forRecord), and its All Other band
// takes the universal life band's options (parseVM20NPR).
//
// Simplifications to review: those of the
// legacy method (us_stat_ul.go: annual guaranteed fund rolls, no corridor,
// level death benefit only, structural changes not represented); the 3.D.2.a
// floor is not discounted; the 3.C.1.f–h adjustments, preferred structure
// tables and non-US tables are not modeled.
package reserves

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// vm20FundLegacy is a universal-life-type product's legacy formula reserve
// method (its entry in usStatMethods) that the VM-20 All Other route values
// on VM-20's basis.
type vm20FundLegacy interface {
	// vm20Fund sets the policy's legacy formula reserve up on the band's
	// table at the valuation rate i, every death benefit × claims (3.C.4).
	vm20Fund(s *projection.Summary, pb *usStatPolicyBasis, i, claims float64) (*vm20Fund, error)
	// vm20FundLabel names the legacy reserve in the route's label.
	vm20FundLabel() string
}

// vm20Fund is a policy's legacy formula reserve on the All Other route's
// basis.
type vm20Fund struct {
	face float64
	// deathBenefit, when set, is the death benefit per policy in policy
	// year t (from 0) on policy value pv, which 3.D.2.a's floor reads; nil
	// is the face.
	deathBenefit func(pv float64, t int) float64
	// q are the band's rates of death by policy year from issue (index 0
	// the first) to maturity.
	q []float64
	// reserve is the legacy reserve per policy at the end of policy year t
	// (0 at and after maturity) on policy value pv.
	reserve func(t int, pv float64) float64
	// reserveAt, when set, is the legacy reserve per policy at the end of
	// policy year t on policy value pv on the contract state the projection
	// holds at policy month k (IUL: the allocation and the terms in
	// progress), which atMonth reads at a month-end k for both its
	// anniversaries; nil is reserve.
	reserveAt func(k int) (func(t int, pv float64) float64, error)
	// bind, when set, gives the legacy reserve the projection's cash flows
	// before the route fills the month-ends.
	bind func(cf *projection.CashFlows)
	// net and gross are the deterministic exclusion test's valuation net
	// and guaranteed gross premiums per policy by policy year (1..n).
	net, gross []float64
	// split, when set, values a policy value that holds paid-up additions
	// (ISWL) on its parts at a projected month-end (vm20Split); nil values
	// the policy value as one.
	split *vm20Split
}

// vm20Split is a legacy reserve on a policy value's two parts: the fund and
// the increased sum assured per policy, as the projection carries them at a
// month-end (monthEnd: false where it carries neither); the legacy reserve
// per policy at the end of policy year t on them; and the death benefit per
// policy in policy year t on them.
type vm20Split struct {
	monthEnd     func(cf *projection.CashFlows, t int, count float64) (fund, inc float64, ok bool)
	reserve      func(t int, fund, inc float64) float64
	deathBenefit func(fund, inc float64, t int) float64
}

// atSplit is at on the parts fund and inc of the policy value av: the
// anniversaries' legacy reserves interpolated on the fund, not below 3.D.2's
// floors on the death benefit those parts give.
func (v *vm20Fund) atSplit(k int, fund, inc, av, csv float64) float64 {
	sp := v.split
	r := interpolatedAnniversaries(k, fund, func(t int, f float64) float64 { return sp.reserve(t, f, inc) })
	return floor3D2(r, k, v.q, sp.deathBenefit(fund, inc, k/12), av, csv)
}

// at is the NPR per policy at the end of policy month k on account value av
// and cash surrender value csv per policy: the anniversaries' legacy
// reserves interpolated on av, not below 3.D.2's floors.
func (v *vm20Fund) at(k int, av, csv float64) float64 {
	benefit := v.face
	if v.deathBenefit != nil {
		benefit = v.deathBenefit(av, k/12)
	}
	return floor3D2(interpolatedAnniversaries(k, av, v.reserve), k, v.q, benefit, av, csv)
}

// atMonth is at with each anniversary's legacy reserve on the contract
// state at month-end k (reserveAt), where the legacy reserve has one.
func (v *vm20Fund) atMonth(k int, av, csv float64) (float64, error) {
	if v.reserveAt == nil {
		return v.at(k, av, csv), nil
	}
	reserve, err := v.reserveAt(k)
	if err != nil {
		return 0, err
	}
	benefit := v.face
	if v.deathBenefit != nil {
		benefit = v.deathBenefit(av, k/12)
	}
	return floor3D2(interpolatedAnniversaries(k, av, reserve), k, v.q, benefit, av, csv), nil
}

// usStatVM20Fund is the All Other route of a universal-life-type product
// (legacy, its legacy method): a filler.
type usStatVM20Fund struct{ legacy vm20FundLegacy }

// vm20FundOf is the All Other route of the product, false when its legacy
// method is not a vm20FundLegacy.
func vm20FundOf(product string) (usStatVM20Fund, bool) {
	l, ok := usStatMethods[product].(vm20FundLegacy)
	return usStatVM20Fund{legacy: l}, ok
}

func (usStatVM20Fund) policyValues(*projection.ModelPoint, *usStatPolicyBasis, int, *assumptions.PolicyEndowment) ([]float64, error) {
	return nil, errors.New("the VM-20 All Other NPR of a universal-life-type policy fills the reserves from the projection (fillReserves)")
}

func (f usStatVM20Fund) label(pb *usStatPolicyBasis) string {
	return "VM-20 NPR, All Other (" + f.legacy.vm20FundLabel() + " on the VM-20 table; band " + pb.band.name + "; unvetted, not a statutory filing)"
}

// vm20AllOtherRate is the All Other route's valuation rate for the policy,
// the standard valuation law's: the band's rate (life_svl, fixed or a
// table), or on a vm20_npr formula band the life_svl rate of the same
// series (vm20Rates' 3.C.2.a reading).
func vm20AllOtherRate(mp *projection.ModelPoint, pb *usStatPolicyBasis) (float64, error) {
	if pb.band.valuation.kind != rateVM20NPR {
		return pb.valuationRate, nil
	}
	i, _, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
	if err != nil {
		return 0, fmt.Errorf("band %s valuation_rate: %w", pb.band.name, err)
	}
	return i, nil
}

// setUp is the policy's legacy reserve on the route's basis, and its rate.
func (f usStatVM20Fund) setUp(s *projection.Summary, pb *usStatPolicyBasis) (*vm20Fund, float64, error) {
	i, err := vm20AllOtherRate(&s.ModelPoint, pb)
	if err != nil {
		return nil, 0, err
	}
	v, err := f.legacy.vm20Fund(s, pb, i, usStatTiming{claims: claimsIOverDelta}.claimsFactor(i))
	if err != nil {
		return nil, 0, fmt.Errorf("VM-20 NPR: %w", err)
	}
	return v, i, nil
}

// fillReserves values each month-end and the valuation date: a policy value
// with a split (ISWL) on the parts the projection carries at a month-end,
// else on the policy value.
func (f usStatVM20Fund) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	v, _, err := f.setUp(s, pb)
	if err != nil {
		return 0, err
	}
	if v.bind != nil {
		v.bind(cf)
	}
	return fillFundReserves(s, cf, func(t, k int, av, csv, count float64) (float64, error) {
		if v.split != nil {
			if fund, inc, ok := v.split.monthEnd(cf, t, count); ok {
				return v.atSplit(k, fund, inc, av, csv), nil
			}
		}
		return v.atMonth(k, av, csv)
	})
}

// creditValuation: a YRT credit is not built for a universal-life-type
// policy (as for ULSG).
func (usStatVM20Fund) creditValuation(*projection.ModelPoint, *usStatPolicyBasis, *assumptions.PolicyEndowment) (*lifeValues, *stream, error) {
	return nil, nil, errors.New("VM-20 NPR: the credit for YRT reinsurance ceded (8.B) is not built for a universal life policy in the All Other category; it is not approximated")
}

// detPremiums are the policy's DET premiums (6.B.5.a: the NPR is the VM-A /
// VM-C basic reserve, so its valuation net premiums are the legacy
// reserve's; 6.B.6.a: the contract's guaranteed gross premium), by policy
// year to maturity.
func (f usStatVM20Fund) detPremiums(s *projection.Summary, pb *usStatPolicyBasis) (net, gross []float64, err error) {
	v, _, err := f.setUp(s, pb)
	if err != nil {
		return nil, nil, err
	}
	return v.net, v.gross, nil
}

// detMortality is the route's CSO (the band's table by policy year, spread
// over the months, UDD) and its rate's monthly discount, for 6.B.5.d's
// interim measure (OT2b).
func (f usStatVM20Fund) detMortality(s *projection.Summary, pb *usStatPolicyBasis) (q []float64, v float64, err error) {
	fund, i, err := f.setUp(s, pb)
	if err != nil {
		return nil, 0, err
	}
	return monthlyUDD(fund.q), math.Pow(1+i, -1.0/12), nil
}
