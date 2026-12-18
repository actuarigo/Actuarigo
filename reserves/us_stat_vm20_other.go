// =============================================================================
// PRODUCT:            Whole life and endowment (the VM-20 All Other
//
//	reserving category, VM-20 2.A.3, 3.B.6); the universal-life-type
//	products' records go to us_stat_vm20_fund.go.
//
// VALUATION BASIS:    VM-20 net premium reserve (NPR), All Other category
//
//	(3.B.6): the VM-A / VM-C basic reserve, CRVM, on the 3.C.1
//	mortality tables, floored (3.D.1), with the reinsurance credit
//	(3.E, 8.B) and the due and deferred premium asset (2.A.3).
//
// REGULATORY REGIME:  US statutory (NAIC), principle-based: the Valuation
//
//	Manual's VM-20 (2026 edition); unvetted
//
// CONFIG:             a us_stat valuation-basis file's whole_life or
//
//	endowment band with options: {method: vm20_npr, ...}.
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// These calculations have not been vetted. Do not rely on them for valuation reporting. No
// credentialed reviewer has checked this method; the run log and the policy
// summary's reserve_method say so.
//
// 3.B.6 sends the All Other category to VM-A and VM-C's basic reserve:
// today's us_stat CRVM (us_stat_life.go, lifeMonthEndWith), on the band's
// table (3.C.1: the 2017 CSO tables are shipped) and the band's valuation
// rate (the standard valuation law's: VM-20 3.C.2 sets rates for 3.B.4 and
// 3.B.5 only, so the vm20_npr formula is refused here; life_svl, a fixed
// rate or a rate table), with what VM-20 adds: deaths continuous and paid
// immediately (3.C.4: × i/δ), no deficiency reserve, and the floors of
// 3.D.1 (the cost of insurance to the next paid-to date, Model 830 §6C's
// floor as for Term, floorCostOfInsurance3D1a; the cash surrender value,
// cash_value_floor). Timing mean and the deferred premium asset on the
// CRVM net premiums by default, as for Term (2.A.3 reads the asset as
// 2.A.1.c does). The reinsurance credit is Term's (vm20ReserveCredit) on
// this valuation.
//
// A universal-life-type product's records (universal life with no
// secondary guarantee, interest-sensitive whole life, indexed universal
// life with no secondary guarantee) go to the All Other route for such
// products, us_stat_vm20_fund.go (forRecord). Indexed universal life with
// a secondary guarantee uses 3.B.5 (us_stat_vm20_ulsg.go).
//
// Simplifications to review: those of the
// CRVM method (us_stat_life.go); Model 830 is not applied to whole life
// (as us_stat's CRVM does not); the 3.C.1.f–h adjustments, preferred
// structure tables and non-US tables are not modeled.
package reserves

import (
	"fmt"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// usStatVM20Other is the VM-20 net premium reserve of the All Other
// category, a whole_life or endowment band's method vm20_npr. basic is an
// indexed band's indexed_guarantee: basic: its records with a secondary
// guarantee take the All Other route too (us_stat_vm20_npr.go).
type usStatVM20Other struct{ basic bool }

// policyValues gives the NPR per policy at the end of policy months 0..last.
func (u usStatVM20Other) policyValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment) ([]float64, error) {
	me, err := u.monthEndValues(mp, pb, last, end, nil)
	return me.reserve, err
}

// forRecord sends the record of a universal-life-type product (its legacy
// method a vm20FundLegacy) to the All Other route for such products
// (us_stat_vm20_fund.go); whole life and endowment stay here. An indexed
// record with a secondary guarantee takes 3.B.5 unless the band is basic.
func (u usStatVM20Other) forRecord(product string, s *projection.Summary) usStatMethod {
	if !u.basic && projection.ProductVM20IndexedSG(product) && s.UniversalLife != nil && len(s.UniversalLife.SecondaryGuarantees) > 0 {
		return usStatVM20ULSG{indexed: true}
	}
	if f, ok := vm20FundOf(product); ok {
		return f
	}
	return u
}

// label names the method and band.
func (usStatVM20Other) label(pb *usStatPolicyBasis) string {
	return "VM-20 NPR, All Other (CRVM basic reserve; band " + pb.band.name + "; unvetted, not a statutory filing)"
}

// monthEndValues is the CRVM basic reserve per policy at the end of policy
// months 0..last under the band's timing convention, not below the cost of
// insurance to the next paid-to date (3.D.1.a); the cash value floor
// (3.D.1.b) is applied after (PolicyReservesWith).
func (usStatVM20Other) monthEndValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (lifeMonthEnd, error) {
	me, lv, st, err := lifeMonthEndWith(mp, pb, last, end, cv)
	if err != nil {
		return lifeMonthEnd{}, err
	}
	period := coiLegacyPaidTo
	if pb.band.life.tm.convention == timingMean {
		period = coiHalfYear // retain the existing non-term treatment
	}
	f := &xxxValues{st: st, cost: tabularCosts(lv)}
	f.floorPeriod(mp, me.reserve, period)
	return me, nil
}

// creditValuation is the All Other NPR's annual valuation (the YRT credit's).
func (usStatVM20Other) creditValuation(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*lifeValues, *stream, error) {
	return lifeValuationWith(mp, pb, end, nil)
}

// detPremiums are the All Other policy's DET premiums (VM-20 6.B.5.a: the
// NPR is the VM-A / VM-C minimum reserve, so its valuation net premiums are
// the CRVM's, the first year's less the expense allowance; 6.B.6.b: the
// guaranteed gross premium is the contract's), by policy year.
func (usStatVM20Other) detPremiums(s *projection.Summary, pb *usStatPolicyBasis) (net, gross []float64, err error) {
	lv, _, err := lifeValuationWith(&s.ModelPoint, pb, s.Endowment, nil)
	if err != nil {
		return nil, nil, err
	}
	net, gross = make([]float64, lv.n+1), make([]float64, lv.n+1)
	for y := 1; y <= lv.n; y++ {
		net[y], gross[y] = lv.net(y), lv.g[y]
	}
	return net, gross, nil
}

// detMortality is the All Other NPR's CSO (its stream's monthly rates
// from issue) and its valuation rate's monthly discount, for 6.B.5.d's
// interim measure (OT2b).
func (usStatVM20Other) detMortality(s *projection.Summary, pb *usStatPolicyBasis) (q []float64, v float64, err error) {
	st, _, err := lifeStream(&s.ModelPoint, pb, s.Endowment)
	if err != nil {
		return nil, 0, err
	}
	return st.q[:st.K], st.v, nil
}

// vm20NotBuilt refuses a vm20_npr band of a product whose VM-20 NPR is not
// built: none today (UC2a and UC2b built interest-sensitive whole life's
// and indexed universal life's).
func vm20NotBuilt(string) error {
	return nil
}

// checkVM20Rate checks a vm20_npr band's valuation rate: an All Other band
// takes the standard valuation law's rate (VM-20 3.C.2's are for Term and
// ULSG); a ULSG band needs both of 3.C.2's rates, so the vm20_npr or
// life_svl formula on a series.
func (o *usStatLifeOptions) checkVM20Rate(r usStatRate) error {
	if o.method != methodVM20NPR {
		return nil
	}
	switch {
	case o.npr == nprAllOther && r.kind == rateVM20NPR:
		return fmt.Errorf("the All Other net premium reserve is the VM-A / VM-C basic reserve on the standard valuation rate (VM-20 3.B.6): give the life_svl formula, a fixed rate or a rate table; the vm20_npr formula (3.C.2.b) is for term and universal life with a secondary guarantee")
	case o.npr == nprULSG && r.kind != rateVM20NPR && r.kind != rateLifeSVL:
		return fmt.Errorf("the universal life net premium reserve uses both VM-20 rates (3.C.2.b with the guarantee, 3.C.2.a without, 3.B.5): give the vm20_npr formula on a rate series")
	}
	return nil
}
