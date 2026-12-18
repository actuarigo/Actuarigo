// =============================================================================
// PRODUCT:            Universal life with secondary guarantees (the
//
//	VM-20 ULSG reserving category, VM-20 2.A.2, 3.B.5): a shadow
//	account, cumulative premium or specified premium guarantee.
//
// VALUATION BASIS:    VM-20 net premium reserve (NPR), ULSG category
//
//	(3.B.5, with the funding measures of 3.B.1), on the
//	prescribed mortality, interest and lapse assumptions of 3.C,
//	floored (3.D.2), with the reinsurance credit (3.E, 8.B).
//
// REGULATORY REGIME:  US statutory (NAIC), principle-based: the Valuation
//
//	Manual's VM-20 (2026 edition); unvetted
//
// CONFIG:             a us_stat valuation-basis file's ul band with
//
//	options: {method: vm20_npr, table_age_basis, policy_age_basis}.
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// These calculations have not been vetted. Do not rely on them for valuation reporting. No
// credentialed reviewer has checked this method; the run log and the policy
// summary's reserve_method say so.
//
// Per policy (cited by section; the Valuation Manual's text is not
// reproduced), with q the band's table by policy year from issue (3.C.1)
// and deaths at the end of the year × i/δ (3.C.4):
//
//   - Without the guarantee (3.B.5.d), on Model 585's arithmetic
//     (us_stat_ul585.go, ul585Issue) at 3.C.2.a's rate and no lapse
//     (3.C.3.a): the level gross premium G that keeps the policy in force
//     to maturity on the policy's guarantees (Model 585's guaranteed
//     maturity premium, premiums every year to maturity: s = n); f_t the
//     fund it builds (the guaranteed maturity fund); the valuation net
//     premium ratio with APV at issue the benefits'; E_t of 3.B.5.d.iii
//     with x1 = G, y = 10% G, z1 = $2.50 per $1,000 (vm20AllowanceBalance);
//     the NPR r_t (A_t − VNP ä_t − E_t), r_t = min(e_t / f_t, 1) on the
//     account value e_t, A_t the benefits from max(e_t, f_t) with G paid
//     (3.B.5.d.iv–v). Model 585's §5B alternative minimum is not applied.
//   - With the guarantee (3.B.5.c), at 3.C.2.b's rate (VM20NPRRate): n the
//     guarantee's years (to its age or policy year, within maturity); P the
//     least level annual premium, paid at each anniversary for v = n years,
//     whose funding stays at or above 0 at every month-end to the end of
//     year n (the funding roll of AG 38, sgFunding: the projection's own
//     shadow charges, or the premium test's requirements); the valuation
//     net premium ratio with APV over n of P's net premiums the APV of the
//     death benefits over n, at the issue lapse rate 1% (3.C.3.c's
//     guidance); E_t of 3.B.5.c.i.3 (vm20AllowanceBalance, v = n), every
//     annuity in it at that same 1% issue rate, so E_t is fixed for the
//     policy from issue (3.B.5.c.i is "as of the policy issue date"; the 1%
//     follows 3.C.3.c's guidance note, not the section's own text). At a
//     valuation date the funding measures of 3.B.1 are the AG 38 ones read
//     at that month-end: ASG the actual funding, FFSG the full funding
//     (sgFunding.full), LSG the funding of P paid from issue; for a premium
//     test each is the accumulated requirements plus the AG 38 excess
//     (3.B.1.b.ii–d.ii). R = (FFSG − ASG) / (FFSG − LSG) within [0, 1]
//     and the level lapse L = R 1% + (1 − R) 0.5% r_t (3.C.3.c) for the
//     NSP at that date; the NPR min(ASG / FFSG, 1) NSP_t − E_t
//     (3.B.5.c.ii), NSP_t the death benefits to the end of year n.
//   - The NPR is the greater of the two while the guarantee is in effect
//     (3.B.5.a; in effect as for AG 38: passing, or failed with a catch-up
//     provision), the 3.B.5.d reserve after (3.B.5.b).
//   - Reported at each month-end as the anniversary values on each side,
//     interpolated linearly, both on the month-end's account value and
//     funding (3.B.3's "other appropriate methods"; Model 585's convention
//     in us_stat_ul.go): the whole 3.B.5.d reserve (at585), and of 3.B.5.c
//     the net single premium part, min(ASG / FFSG, 1) NSP. The 3.B.5.c E
//     between anniversaries is not interpolated: it is the next
//     anniversary's E discounted for the part year left, at the 3.C.2.b
//     rate, the policy year's rate of death and the valuation date's level
//     lapse L, each to the power of the part year (the guidance note at
//     3.B.5.c.ii.4; allowance). Not below the valuation mortality's cost of
//     insurance on the net amount at risk for a month (3.D.2.a) nor the
//     cash surrender value (3.D.2.b).
//   - Reinsurance credit (3.E, 8.B): coinsurance and modco as for Term
//     (vm20ReserveCredit). The credit for yearly renewable term ceded is
//     a one-year term reserve on the ceded amount at risk. It uses the
//     guarantee leg's 3.C.1 mortality and 3.C.2.b valuation rate at
//     every duration. Deaths are discounted to the start of the year and
//     paid immediately (× i/δ, 3.C.4, as the NPR's), and the year's cost
//     is held in proportion to the part of the year left.
//   - No due and deferred premium asset (2.A.2.d): a flexible premium
//     universal life policy has no premium due.
//
// Band options: method vm20_npr and the age bases. Refused, as VM-20
// prescribes them or the method does not read them: the Model 830 and
// deficiency keys (vm20PrescribedKeys), AG 38's (ag38OptionKeys) and the
// timing keys (timingOptionKeys). The valuation rate is the vm20_npr formula
// on a series (or life_svl): both 3.C.2.a and 3.C.2.b are read from it.
//
// Each secondary guarantee is valued on its own and the greatest reserve is held.
// This compares the explicit guarantees. An implicit combined or sequential
// guarantee under 3.B.1.a needs review under the filing's contract terms.
// Refused per policy, as AG 38 refuses them, with "VM-20 NPR" before the
// existing message: the shadow
// designs and charge sets AG 38 refuses (ag38CheckShadow), guarantee tests
// with loans; and, as us_stat's UL does, no guaranteed COI table or a death
// benefit option the projection does not carry. A record without a secondary guarantee
// is in the All Other category (3.B.6): forRecord sends it to the All Other
// route, Model 585 on VM-20's basis (us_stat_vm20_fund.go; UC1b).
//
// Simplifications to review:
//   - Annual valuation with linear interpolation between anniversaries,
//     but for the 3.B.5.c E, discounted from the next anniversary as the
//     guidance note at 3.B.5.c.ii.4 describes; the part year's deaths and
//     lapses are taken as (1 − q)^s and (1 − L)^s over a part s of the year
//     (the note does not say how). The 3.B.5.d E (the guidance note at
//     3.B.5.d.iv.1) is still interpolated with its reserve, on the routine
//     the legacy Model 585 reserve shares (at585): an open question.
//   - n is the guarantee's longest period; a shorter period that would give
//     a materially greater NPR (3.B.5.c) is not searched for.
//   - The valuation net premium ratio and every annuity in the 3.B.5.c E_t
//     are fixed at issue on the 1% lapse rate, a reading that follows
//     3.C.3.c's guidance note; only the NSP is on the valuation date's
//     level lapse L.
//   - s (3.B.5.d) is every year to maturity; premium limits of the contract
//     (pay_years) are not read.
//   - The 3.D.2.a floor is q / 12 of the policy year's rate × (face − account
//     value), not discounted.
//   - The 3.C.1.f–h adjustments, preferred structure tables and non-US
//     tables are not modeled; the band's table is the mortality.
package reserves

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// VM-20's prescribed amounts for the ULSG NPR.
const (
	vm20YExpense2To5 = 0.10  // 3.B.5.c.i.3, 3.B.5.d.iii: y2-5 is 10% of the level gross premium
	vm20ULSGLapseHi  = 0.01  // 3.C.3.c.ii: R × 1%
	vm20ULSGLapseLo  = 0.005 // 3.C.3.c.ii: (1 − R) × 0.5% × r
)

// parseVM20ULSG sets a universal life vm20_npr band's options: the
// interpolated terminal reserve with deaths × i/δ; AG 38's and the timing
// keys refused. (The 3.B.5.c expense allowance alone is
// not interpolated: vm20ULSG.allowance.)
func (o *usStatLifeOptions) parseVM20ULSG(key string, opts map[string]any) []error {
	var errs []error
	for _, k := range ag38OptionKeys {
		if _, ok := opts[k]; ok {
			errs = append(errs, fmt.Errorf("%s.%s: an AG 38 option; the VM-20 net premium reserve of universal life does not read it: give none", key, k))
		}
	}
	for _, k := range timingOptionKeys {
		if _, ok := opts[k]; ok {
			errs = append(errs, fmt.Errorf("%s.%s: the VM-20 net premium reserve of universal life is held as the terminal reserve interpolated on each month-end's account value and funding, the expense allowance of the reserve with the guarantee discounted from the next anniversary, with deaths paid immediately (3.B.3, 3.B.5.c, 3.C.4): give none", key, k))
		}
	}
	o.tm = usStatTiming{convention: timingInterpolated, claims: claimsIOverDelta}
	return errs
}

// usStatVM20ULSG is the VM-20 net premium reserve of the ULSG category, a
// ul band's method vm20_npr.
type usStatVM20ULSG struct{ indexed bool }

func (usStatVM20ULSG) policyValues(*projection.ModelPoint, *usStatPolicyBasis, int, *assumptions.PolicyEndowment) ([]float64, error) {
	return nil, errors.New("the VM-20 ULSG NPR fills the reserves from the projection (fillReserves)")
}

// forRecord sends a record with no secondary guarantee to the All Other
// route (3.B.6; us_stat_vm20_fund.go): the product's legacy formula
// reserve on VM-20's basis. A record with a secondary guarantee stays here.
func (u usStatVM20ULSG) forRecord(product string, s *projection.Summary) usStatMethod {
	if ul := s.UniversalLife; ul != nil && len(ul.SecondaryGuarantees) == 0 {
		if f, ok := vm20FundOf(product); ok {
			return f
		}
	}
	return u
}

func (u usStatVM20ULSG) label(pb *usStatPolicyBasis) string {
	if u.indexed {
		return "VM-20 NPR, indexed ULSG (band " + pb.band.name + "; unvetted, not a statutory filing)"
	}
	return "VM-20 NPR, ULSG (band " + pb.band.name + "; unvetted, not a statutory filing)"
}

const ulsgYRTCreditNote = "the credit for yearly renewable term ceded is a one-year term reserve on the ceded amount at risk, using the guarantee leg’s basis"

// detPremiums are the ULSG policy's DET premiums (VM-20 6.B.5.b: the NPR is
// 3.B.5's, so lapses are 0% for the test), by policy year to maturity: the
// valuation net premium is the greater of 3.B.5.c's (the guarantee's level
// premium P × the valuation net premium ratio, recomputed at no lapse) over
// the guarantee's years and 3.B.5.d's (no lapse already, 3.C.3.a); the
// guaranteed gross premium is 6.B.6.a's: the premium the contract
// specifies, the record's modal premium × payments a year for its premium
// paying years (none after them), or, when the record specifies none (a
// modal premium of 0), the level annual gross premium at issue that keeps
// the policy in force on its guarantees, 3.B.5.d.i's G. A UL policy fee is
// a charge on the account value, not part of the premium.
func (u usStatVM20ULSG) detPremiums(s *projection.Summary, pb *usStatPolicyBasis) (net, gross []float64, err error) {
	v, _, err := u.setUp(s, pb)
	if err != nil {
		return nil, nil, err
	}
	n := v.d.n
	net, gross = make([]float64, n+1), ulDETGross(&s.ModelPoint, n, v.d.gmp)
	for y := 1; y <= n; y++ {
		net[y] = v.d.vnp
	}
	for _, leg := range v.guarantees {
		if a0 := leg.annuity(0, 0); leg.n >= 1 && a0 > 0 && leg.level > 0 {
			vnpr0 := leg.nsp(0, 0, 0) / (leg.level * a0)
			for y := 1; y <= leg.n; y++ {
				net[y] = math.Max(net[y], vnpr0*leg.level)
			}
		}
	}
	return net, gross, nil
}

// ulDETGross is a universal life policy's guaranteed gross premium for the
// deterministic exclusion test (6.B.6.a), by policy year 1..n: the premium
// the contract specifies, the record's modal premium × payments a year for
// its premium paying years (none after them), or, when the record
// specifies none (a modal premium of 0), the level annual gross premium at
// issue that keeps the policy in force on its guarantees, gmp. A UL policy
// fee is a charge on the account value, not part of the premium.
func ulDETGross(mp *projection.ModelPoint, n int, gmp float64) []float64 {
	gross := make([]float64, n+1)
	specified := mp.ModalPremium * float64(mp.PremiumMode.PaymentsPerYear())
	for y := 1; y <= n; y++ {
		gross[y] = gmp
		if specified > 0 {
			gross[y] = 0
			if y <= mp.PayYears {
				gross[y] = specified
			}
		}
	}
	return gross
}

// detMortality is the ULSG NPR's CSO (the band's table by policy year,
// spread over the months, UDD) and 3.C.2.a's rate, 3.B.5.d's, for 6.B.5.d's
// interim measure (OT2b).
func (usStatVM20ULSG) detMortality(s *projection.Summary, pb *usStatPolicyBasis) (q []float64, v float64, err error) {
	_, _, vq, _, err := ulContract(s, pb)
	if err != nil {
		return nil, 0, fmt.Errorf("VM-20 NPR: %w", err)
	}
	ia, _, err := vm20Rates(pb.band.valuation, s.ModelPoint.IssueDate.Year(), pb.durationBand)
	if err != nil {
		return nil, 0, fmt.Errorf("band %s valuation_rate: %w", pb.band.name, err)
	}
	return monthlyUDD(vq), math.Pow(1+ia, -1.0/12), nil
}

// vm20ULSG is a policy's ULSG NPR set-up, worked out once from issue.
type vm20ULSG struct {
	*vm20Guarantee
	guarantees []*vm20Guarantee
}

type vm20Guarantee struct {
	face float64
	// d is 3.B.5.d on Model 585's arithmetic (rate 3.C.2.a, no lapse, ×
	// i/δ, VM-20's allowance balance).
	d *ul585Issue
	// 3.B.5.c: n the guarantee's years, q the table's rates of death by
	// policy year from issue (index 0 the first), ic the 3.C.2.b rate and
	// claims its i/δ; level the level gross premium P, vnpr the valuation
	// net premium ratio, x1z1 and y the allowances x1 + z1 and y2-5.
	n             int
	q             []float64
	ic, claims    float64
	level, vnpr   float64
	x1z1, y       float64
	e             []float64 // E_{x+t} of 3.B.5.c.i.3 at the end of policy year t (0..n), fixed at issue
	fund          *sgFunding
	full, levelAt []float64 // FFSG and the level premium's funding at the start of policy month m (0..12n)
	due           []float64 // a premium test's accumulated requirements likewise; nil for a shadow account
}

// vm20Rates are 3.C.2.a's and 3.C.2.b's rates for a policy issued in year
// with guarantee duration band db, from the band's vm20_npr or life_svl
// formula.
func vm20Rates(r usStatRate, year int, db durationBand) (a, b float64, err error) {
	if a, err = (usStatRate{kind: rateLifeSVL, svl: r.svl}).at(year, db, 0); err != nil {
		return 0, 0, err
	}
	b, err = (usStatRate{kind: rateVM20NPR, svl: r.svl}).at(year, db, 0)
	return a, b, err
}

// indexedULSGRateRefusal checks the record's VM-20 rate without changing
// which rate sources an All Other band accepts for records with no guarantee.
func indexedULSGRateRefusal(pb *usStatPolicyBasis) error {
	if pb.band.valuation.kind == rateLifeSVL {
		return nil
	}
	return refuse("VM-20 net premium reserve", "a secondary guarantee without the prescribed valuation rates",
		errors.New("VM-20 3.B.5 uses the 3.C.2 rates; an indexed universal life record with a secondary guarantee requires the standard valuation rate formula on a rate series"))
}

// setUp chooses the product's Model 585 fund on the 3.C.2.a basis.
func (u usStatVM20ULSG) setUp(s *projection.Summary, pb *usStatPolicyBasis) (*vm20ULSG, *iulValuation, error) {
	if !u.indexed {
		v, err := newVM20ULSG(s, pb)
		return v, nil, err
	}
	if err := indexedULSGRateRefusal(pb); err != nil {
		return nil, nil, err
	}
	ia, ib, err := vm20Rates(pb.band.valuation, s.ModelPoint.IssueDate.Year(), pb.durationBand)
	if err != nil {
		return nil, nil, fmt.Errorf("band %s valuation_rate: %w", pb.band.name, err)
	}
	immediate := usStatTiming{claims: claimsIOverDelta}
	indexed, err := newIULValuation(s, pb, ia, immediate.claimsFactor(ia), false)
	if err != nil {
		return nil, nil, err
	}
	setVM20ULSGFundAllowance(indexed.floor)
	v, err := newVM20ULSGWithFund(s, indexed.ag36, ib)
	return v, indexed, err
}

// newVM20ULSG works out a policy's set-up. Its record has at least one secondary
// guarantee: a record with none never reaches the ULSG method
// (forRecord, through recordBandMethod, sends it to the All Other route).
func newVM20ULSG(s *projection.Summary, pb *usStatPolicyBasis) (*vm20ULSG, error) {
	mp := &s.ModelPoint
	nMat, _, vq, gb, err := ulContract(s, pb)
	if err != nil {
		return nil, fmt.Errorf("VM-20 NPR: %w", err)
	}
	ia, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
	if err != nil {
		return nil, fmt.Errorf("band %s valuation_rate: %w", pb.band.name, err)
	}
	immediate := usStatTiming{claims: claimsIOverDelta}
	face := mp.Face
	// 3.B.5.d: no allowance through Model 585's (net level: VNP = PVFB_0 / ä_0),
	// VM-20's balance in its place.
	d, err := newUL585IssueClaims(nMat, face, gb.roll, vq, ia, 0, lifeAllowance(nMat, face, vq, ia, 0, false, false, 1), immediate.claimsFactor(ia), gb)
	if err != nil {
		return nil, fmt.Errorf("VM-20 NPR: %w", err)
	}
	return newVM20ULSGWithFund(s, d, ib)
}

// newVM20ULSGWithFund adds the 3.B.5.c reserve and the 3.B.5.d allowance
// to the product's Model 585 issue fund on the 3.C.2.a basis.
func newVM20ULSGWithFund(s *projection.Summary, d *ul585Issue, ib float64) (*vm20ULSG, error) {
	setVM20ULSGFundAllowance(d)
	v := &vm20ULSG{}
	for _, g := range s.UniversalLife.SecondaryGuarantees {
		leg, err := newVM20Guarantee(s, d, ib, g)
		if err != nil {
			return nil, err
		}
		v.guarantees = append(v.guarantees, leg)
	}
	v.vm20Guarantee = v.guarantees[0]
	return v, nil
}

func newVM20Guarantee(s *projection.Summary, d *ul585Issue, ib float64, g assumptions.PolicySecondaryGuarantee) (*vm20Guarantee, error) {
	ul, mp := s.UniversalLife, &s.ModelPoint
	face, nMat := mp.Face, d.n
	immediate := usStatTiming{claims: claimsIOverDelta}
	v := &vm20Guarantee{face: face, d: d, q: d.vq, ic: ib, claims: immediate.claimsFactor(ib)}
	v.n = ulGuaranteeYears(g, mp.IssueAge, nMat)
	if v.n < 1 {
		return v, nil
	}
	if err := ag38CheckLoans(g); err != nil {
		return nil, fmt.Errorf("VM-20 NPR: %w", err)
	}
	gross := make([]float64, v.n+1)
	var err error
	if g.Kind == assumptions.SGSpecifiedPremium {
		if gross, err = ag38Premiums(g, ul, mp, v.n); err != nil {
			return nil, fmt.Errorf("VM-20 NPR: %w", err)
		}
	}
	if v.fund, err = newSGFunding(g, ul, mp, gross); err != nil {
		return nil, fmt.Errorf("VM-20 NPR: %w", err)
	}
	if v.full, err = v.fund.full(v.n); err != nil {
		return nil, fmt.Errorf("VM-20 NPR: %w", err)
	}
	// 3.B.5.c.i.1: the least level premium whose funding stays at or above 0.
	months := 12 * v.n
	path := func(p float64, out []float64) (float64, error) {
		lowest, bal := math.Inf(1), 0.0
		for m := range months {
			prem := 0.0
			if m%12 == 0 {
				prem = p
			}
			var err error
			if bal, err = v.fund.roll(bal, prem, m); err != nil {
				return 0, err
			}
			if out != nil {
				out[m+1] = bal
			}
			lowest = math.Min(lowest, bal)
		}
		return lowest, nil
	}
	if v.level, err = ag38Solve(func(p float64) (float64, error) { return path(p, nil) }, 0, face); err != nil {
		return nil, fmt.Errorf("VM-20 NPR: secondary guarantee %s: no level premium keeps it in force to the end of its period (%v)", g.Name, err)
	}
	v.levelAt = make([]float64, months+1)
	if _, err := path(v.level, v.levelAt); err != nil {
		return nil, fmt.Errorf("VM-20 NPR: %w", err)
	}
	if !v.fund.shadow {
		v.due = make([]float64, months+1)
		for m := range months {
			v.due[m+1] = (v.due[m] + v.fund.required(m)) * math.Pow(1+v.fund.rate, 1.0/12)
		}
	}
	// 3.B.5.c.i.2–3 at the issue lapse rate (L = 1% at t = 0).
	ac := func(t int) float64 { return v.annuity(t, vm20ULSGLapseHi) }
	if a0 := ac(0); a0 > 0 && v.level > 0 {
		v.vnpr = v.nsp(0, vm20ULSGLapseHi, 0) / (v.level * a0)
	}
	v.x1z1, v.y = v.level+vm20IssueAllowancePer1000*face/1000, vm20YExpense2To5*v.level
	v.e = make([]float64, v.n+1)
	for t := range v.e {
		v.e[t] = vm20AllowanceBalance(t, v.n, v.vnpr, v.x1z1, v.y, ac)
	}
	return v, nil
}

// setVM20ULSGFundAllowance replaces Model 585's allowance and alternative
// minimum with the 3.B.5.d expense allowance balance.
func setVM20ULSGFundAllowance(d *ul585Issue) {
	d.noAlt = true
	vnprD := d.vnp / d.gmp
	ad := func(t int) float64 { return d.annuity(t) }
	d.balance = func(t int, axt float64) float64 {
		return vm20AllowanceBalance(t, d.n, vnprD, d.gmp+vm20IssueAllowancePer1000*d.f/1000, vm20YExpense2To5*d.gmp, ad)
	}

}

// basis is 3.B.5.c's annual basis: the 3.C.2.b rate, level lapse L, × i/δ.
func (v *vm20Guarantee) basis(lapse float64) annualBasis {
	return annualBasis{q: v.q, i: v.ic, lapse: lapse, claims: v.claims}
}

// annuity is ä_{x+t: n−t} of 3.B.5.c at the 3.C.2.b rate and level lapse L
// (lapses at the end of each year, after its deaths).
func (v *vm20Guarantee) annuity(t int, lapse float64) float64 {
	return v.basis(lapse).annuity(t, v.n)
}

// nsp is NSP_{x+t} of 3.B.5.c.ii.3 on the 3.C.2.b basis. An
// increasing benefit uses the account value projected on the guarantees
// with the level premium that keeps the secondary guarantee in force.
// The guarantee keeps coverage in force when the fund reaches zero.
func (v *vm20Guarantee) nsp(t int, lapse, av float64) float64 {
	benefit := func(int) float64 { return v.face }
	if increasing := v.d.increasingBenefit(); increasing != nil {
		benefit = func(y int) float64 {
			av = math.Max(0, v.d.roll(av, v.level, y))
			return increasing(av, y)
		}
	}
	pv, _, _ := v.basis(lapse).deaths(t, v.n, benefit)
	return pv
}

// vm20AllowanceBalance is E_{x+t} of 3.B.5.c.i.3 and 3.B.5.d.iii: the
// unamortized expense allowance at the end of policy year t over a premium
// period of v years, VNPR ä_{x+t:v−t} [(x1 + z1) / ä_{x:v} + y2-5 C_{x+t}],
// C_{x+t} 0 at t ≤ 1, Σ_{w=1}^{t−1} 1 / ä_{x+w:v−w} at 2 ≤ t ≤ 5, C_{x+5}
// after; 0 from t = v. annuity(t) is ä_{x+t:v−t}.
func vm20AllowanceBalance(t, v int, vnpr, x1z1, y float64, annuity func(int) float64) float64 {
	if t >= v || vnpr == 0 {
		return 0
	}
	a0 := annuity(0)
	if a0 <= 0 {
		return 0
	}
	c := 0.0
	for w := 1; w < min(t, 5); w++ { // C_{x+t} = C_{x+5} after year 5
		if aw := annuity(w); aw > 0 {
			c += 1 / aw
		}
	}
	return vnpr * annuity(t) * (x1z1/a0 + y*c)
}

// allowance is E of 3.B.5.c.i.3 per policy at the end of policy month k
// (k < 12n) on the valuation date's level lapse L: at an anniversary the
// policy's own from issue (v.e); between two, the next anniversary's
// discounted for the part year left at the 3.C.2.b rate, the policy year's
// rate of death and L (the guidance note at 3.B.5.c.ii.4), each to the
// power of the part year.
func (v *vm20Guarantee) allowance(k int, lapse float64) float64 {
	t0, m := k/12, k%12
	if m == 0 {
		return v.e[t0]
	}
	return v.e[t0+1] * math.Pow((1-v.q[t0])*(1-lapse)/(1+v.ic), float64(12-m)/12)
}

// measures are 3.B.1's ASG, FFSG and LSG per policy at the start of policy
// month k (k ≤ 12n) on the actual funding (AG 38's: a shadow balance, or a
// premium test's excess of premiums paid over requirements).
func (v *vm20Guarantee) measures(k int, funding float64) (asg, ffsg, lsg float64) {
	asg, ffsg, lsg = funding, v.full[k], v.levelAt[k]
	if v.due != nil {
		asg, ffsg, lsg = asg+v.due[k], ffsg+v.due[k], lsg+v.due[k]
	}
	return
}

// lapse3C3c is 3.C.3.c's level lapse rate on the measures and r.
func lapse3C3c(asg, ffsg, lsg, r float64) float64 {
	var R float64
	switch {
	case ffsg-lsg > 0:
		R = math.Min(1, math.Max(0, (ffsg-asg)/(ffsg-lsg)))
	case asg < ffsg:
		R = 1
	}
	return R*vm20ULSGLapseHi + (1-R)*vm20ULSGLapseLo*r
}

// floor3D2 is the NPR per policy npr at the end of policy month k held at
// least the valuation mortality's cost of insurance on the net amount at
// risk for a month (3.D.2.a: q / 12 of the policy year's rate q[k/12], by
// policy year from issue, × (death benefit − av), av the account value per policy)
// and the cash surrender value csv (3.D.2.b).
func floor3D2(npr float64, k int, q []float64, benefit, av, csv float64) float64 {
	if t0 := k / 12; t0 < len(q) {
		npr = math.Max(npr, q[t0]/12*math.Max(benefit-av, 0)) // 3.D.2.a
	}
	return math.Max(npr, csv) // 3.D.2.b
}

// parts are the two reserves per policy at the end of policy month k on
// account value av and funding: c with the guarantee in effect (3.B.5.c;
// ok false when it is not, or has ended), its net single premium part
// interpolated between the anniversaries, less the allowance balance at
// the month-end (allowance); and d without it (3.B.5.d), interpolated
// between the anniversaries.
func (v *vm20Guarantee) parts(k int, av, funding float64, inEffect bool) (c, d float64, ok bool) {
	d = (&ulValuation{u: v.d}).at585(k, av)
	c, ok = v.guaranteePart(k, av, funding, inEffect)
	return c, d, ok
}

func (v *vm20Guarantee) guaranteePart(k int, av, funding float64, inEffect bool) (float64, bool) {
	t0, f := k/12, float64(k%12)/12
	if !inEffect || k >= 12*v.n {
		return 0, false
	}
	gmf := v.d.gmf[min(t0, v.d.n)]
	if t0 < v.d.n {
		gmf = (1-f)*gmf + f*v.d.gmf[t0+1]
	}
	r := 1.0
	if gmf > 0 {
		r = math.Min(1, math.Max(av, 0)/gmf)
	}
	asg, ffsg, lsg := v.measures(k, funding)
	lapse := lapse3C3c(asg, ffsg, lsg, r)
	rho := 1.0
	if ffsg > 0 {
		rho = math.Min(1, math.Max(0, asg)/ffsg)
	}
	nsp := v.nsp(t0, lapse, av)
	if f > 0 {
		nsp = (1-f)*nsp + f*v.nsp(t0+1, lapse, av)
	}
	return rho*nsp - v.allowance(k, lapse), true
}

// fillReserves values each month-end and the valuation date.
func (u usStatVM20ULSG) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	v, indexed, err := u.setUp(s, pb)
	if err != nil {
		return 0, err
	}
	states := make([]guaranteeState, len(v.guarantees))
	for i := range states {
		states[i] = newGuaranteeState(s, cf, i)
	}
	fund := (&ulValuation{u: v.d}).at585
	fundReserve := func(_, k int, av float64) (float64, error) { return fund(k, av), nil }
	if indexed != nil {
		fundReserve = (iulState{s: s, cf: cf, v: indexed}).reserve
	}
	return fillFundReserves(s, cf, func(t, k int, av, csv, count float64) (float64, error) {
		npr, err := fundReserve(t, k, av)
		if err != nil {
			return 0, err
		}
		for i, leg := range v.guarantees {
			if leg.fund == nil || k >= 12*leg.n {
				continue
			}
			funding, err := ag38Funding(s, cf, i, t, count)
			if err != nil {
				return 0, fmt.Errorf("VM-20 NPR: %w", err)
			}
			catchUp := s.UniversalLife.SecondaryGuarantees[i].CatchUp
			c, ok := leg.guaranteePart(k, av, funding, states[i].inEffect(t, funding, catchUp))
			if ok {
				npr = math.Max(npr, c)
			}
		}
		benefit := v.face
		if increasing := v.d.increasingBenefit(); increasing != nil {
			benefit = increasing(av, k/12)
		}
		return floor3D2(npr, k, v.q, benefit, av, csv), nil
	})
}

// vm20ULSGCreditUnits values the YRT credit on 3.B.5.c's mortality and
// valuation rate. The 3.B.5.c and 3.B.5.d reserve amounts are not inputs.
func vm20ULSGCreditUnits(s *projection.Summary, pb *usStatPolicyBasis, last int) ([]float64, error) {
	_, _, q, _, err := ulContract(s, pb)
	if err != nil {
		return nil, fmt.Errorf("VM-20 NPR: %w", err)
	}
	mp := &s.ModelPoint
	_, ib, err := vm20Rates(pb.band.valuation, mp.IssueDate.Year(), pb.durationBand)
	if err != nil {
		return nil, fmt.Errorf("band %s valuation_rate: %w", pb.band.name, err)
	}
	term := ulsgYRTTerm(mp, q, ib)
	unit := make([]float64, last+1)
	for m := max(0, mp.DurationMonths); m <= last; m++ {
		unit[m] = term(m)
	}
	return unit, nil
}

// fillFundReserves fills cf.Reserves with a fund-valued policy's reserve
// for the policies in force at each month-end and returns it at the
// valuation date. value is the reserve per policy at the end of policy
// month k on the account value av and the cash surrender value csv per
// policy, count the policies it is held for, at projection month t (−1 at
// the valuation date: the account value at the start of the projection and
// the opening cash value per policy).
func fillFundReserves(s *projection.Summary, cf *projection.CashFlows, value func(t, k int, av, csv, count float64) (float64, error)) (float64, error) {
	mp := &s.ModelPoint
	start, n := mp.DurationMonths, len(cf.Reserves)
	for t := 0; t < n; t++ {
		staying := inForceAtEnd(cf, t)
		cf.Reserves[t] = 0
		if !(staying > 0) {
			continue
		}
		csv := 0.0
		if t < len(cf.CashValueEOM) {
			csv = cf.CashValueEOM[t]
		}
		r, err := value(t, start+t+1, cf.AccountValue[t]/staying, csv, staying)
		if err != nil {
			return 0, err
		}
		cf.Reserves[t] = staying * r
	}
	if n == 0 || len(cf.InForce) == 0 || !(cf.InForce[0] > 0) {
		return 0, nil
	}
	csv := 0.0
	if mp.PolicyCount > 0 {
		csv = s.OpeningCashValue / mp.PolicyCount
	}
	r, err := value(-1, start, cf.AccountValueBOM[0]/cf.InForce[0], csv, cf.InForce[0])
	if err != nil {
		return 0, err
	}
	return cf.InForce[0] * r, nil
}
