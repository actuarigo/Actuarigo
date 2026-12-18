// =============================================================================
// PRODUCT:            Interest-sensitive whole life (iswl).
// VALUATION BASIS:    Model 585 (universal life CRVM) for fixed premium
//
//	universal life (§3C, §5A, §5B); and through the VM-20 All
//	Other route (us_stat_vm20_fund.go) its VM-20 net premium
//	reserve (3.B.6).
//
// REGULATORY REGIME:  US statutory pre-PBR (and VM-20's All Other category);
//
//	unvetted, not a statutory filing.
//
// CONFIG:             a us_stat valuation-basis file's iswl band (the life
//
//	options of a universal life band; method crvm or net_level,
//	or vm20_npr for the VM-20 band).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// These calculations have not been vetted. Do not rely on them for valuation reporting. No
// credentialed reviewer has checked this method; its label in the policy
// summary's reserve_method and the run log say so.
//
// Under Model 585 a policy whose premiums are fixed by the contract is fixed
// premium universal life (§3C), and interest-sensitive whole life is one.
// Its reserve is §5A's with two differences from the flexible premium
// method of us_stat_ul.go, built on the same arithmetic (us_stat_ul585.go,
// newUL585IssueSchedule):
//
//   - The funding ratio r is 1 always.
//   - The guaranteed maturity premium is the contract's scheduled premium
//     (the record's premium per payment, or its premium by policy year,
//     times the payments a year, over its premium-paying period; a single
//     premium in the first year), not a solved one. The guaranteed maturity
//     fund is the fund that premium builds from issue on the contract's
//     guarantees: the guaranteed fund the projection rolls (projection/
//     iswl.go: the guaranteed rate, the premium load, the policy fee, the
//     share of the fund and the cost of insurance table with its scalar and
//     addition), on Model 585's annual roll (ul585Guaranteed.roll).
//
// Everything else is the universal life method: (A) the PV of the future
// guaranteed benefits projected from the greater of the guaranteed maturity
// fund and the policy fund, the net premiums and the CRVM allowance over the
// premium-paying period (the annuities run to the highest attained age at
// which a premium may be paid; with a single premium, no allowance), and
// §5B's alternative minimum year by year (each year's scheduled premium in
// place of the valuation net premium where it is the lower).
//
// The increased sums assured the excess interest has bought are guaranteed
// benefits at each valuation date: they are in (A) at their amount then, as
// paid-up whole life on the valuation basis (deaths × the basis' claims
// factor, the survivors at the table's end). Later increases are not
// projected. The policy value in Model 585's projection is the fund alone
// (with any loan collateral: loans do not enter the reserve).
//
// The VM-20 net premium reserve (All Other category, 3.B.6) is this method
// on the VM-20 band's table and rate, through the All Other route
// (vm20Fund): every death benefit × i/δ, no deficiency reserve, the 3.D.2
// floors. At a projected month-end the route values the fund and the
// increased sum assured the projection carries then (iswlMonthEnd), as the
// legacy method does, so an increase bought after the valuation date is
// valued as paid-up cover. At the valuation date it splits the policy value
// (the fund with the increased sum assured's cash value) at the record's
// increased sum assured, the fund the rest (the cash value at the
// anniversary's attained age).
//
// Refused, each a record not valued: a contract with no cost of insurance
// table (the guaranteed basis the fund is rolled on); a death benefit option
// other than level (as the universal life method). An interest-sensitive
// whole life contract always has a guaranteed minimum rate (blank is the
// accumulation rate's floor).
//
// Simplifications to review:
//   - Structural changes are not reflected: the record's current base sum
//     assured and premium are taken as the issue-date ones, and the
//     increased sums assured as they stand (Model 585's 1987 rule on
//     changes the scheduled premium did not anticipate is not applied).
//   - Those of the universal life method: annual guaranteed fund rolls,
//     deaths at the end of the year, with level or specified amount plus
//     fund death benefits. The contract's death benefit fund factor floors
//     the death benefit of either option, as the projection's corridor does:
//     on the fund at the start of the year in the guaranteed fund's cost of
//     insurance, on the year-end fund in the benefits valued.
//   - The guaranteed maturity fund is rebuilt from issue; the record's own
//     guaranteed fund is not read. The line's premium pattern (a scale by
//     policy year from the premium block) is not read: the scheduled
//     premium is the record's.
//   - No band option for AG 38 or Model 830 §7 applies (the product has no
//     secondary guarantee); a band giving one is read and not used.
package reserves

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// usStatISWL is the iswl method.
type usStatISWL struct{}

// iswlMethod names the method in a record's refusal.
const iswlMethod = "statutory interest-sensitive whole life reserve"

func (usStatISWL) policyValues(*projection.ModelPoint, *usStatPolicyBasis, int, *assumptions.PolicyEndowment) ([]float64, error) {
	return nil, errors.New("the interest-sensitive whole life method fills the reserves from the projection (fillReserves)")
}

func (usStatISWL) label(pb *usStatPolicyBasis) string {
	return "US statutory ISWL (Model 585 fixed premium universal life CRVM; structural changes not reflected; unvetted, not a statutory filing; band " + pb.band.name + ")"
}

// vm20FundLabel names the legacy reserve on the VM-20 All Other route.
func (usStatISWL) vm20FundLabel() string {
	return "Model 585 fixed premium universal life CRVM, structural changes not reflected"
}

// iswlNote is the run log's note on a line valued by the method.
const iswlNote = "reserves on method us_stat: interest-sensitive whole life on Model 585 as fixed premium universal life (funding ratio 1, the scheduled premium as the guaranteed maturity premium): " + yamlx.UnvettedNote + " Structural changes are not reflected and increased sums assured are valued at their amount at each valuation date"

// recordRefusal: the contract (the guaranteed basis and the death benefit
// option).
func (usStatISWL) recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, _ *usStatPolicyBasis) error {
	if pb.ISWL == nil {
		return nil
	}
	return iswlRefusal(mp, pb.ISWL)
}

// vm20FundRefuser is a legacy method on the VM-20 All Other route whose
// record refusals hold on the route too.
type vm20FundRefuser interface {
	vm20FundRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis) error
}

// vm20FundRefusal: the legacy method's refusals.
func (usStatISWL) vm20FundRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis) error {
	return usStatISWL{}.recordRefusal(mp, pb, nil)
}

// recordRefusal: the refusals of the route's legacy method, where it states
// them for the route (vm20FundRefuser); none otherwise.
func (f usStatVM20Fund) recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, _ *usStatPolicyBasis) error {
	if r, ok := f.legacy.(vm20FundRefuser); ok {
		return r.vm20FundRefusal(mp, pb)
	}
	return nil
}

// iswlRefusal is the method's refusal of a record (mp, its contract w) it
// does not value; nil for one it values. It reads the record and the
// contract only.
func iswlRefusal(mp *projection.ModelPoint, w *assumptions.PolicyISWL) error {
	switch {
	case w.COITable == nil:
		return refuse(iswlMethod, "no guaranteed cost of insurance table", errors.New("interest-sensitive whole life: Model 585's guaranteed maturity fund is rolled on the contract's guaranteed cost of insurance, and the contract gives no cost of insurance table"))
	case mp.UniversalLife.DBOption != "" && !ul585DeathBenefitSupported(mp.UniversalLife.DBOption):
		return refuse(iswlMethod, "an unsupported death benefit option", fmt.Errorf("interest-sensitive whole life: death benefit option %s is not valued (the projection carries level and specified amount plus fund)", ul585DeathBenefitWords(mp.UniversalLife.DBOption)))
	}
	return nil
}

// iswlValuation is an ISWL policy's Model 585 set-up, worked out once.
type iswlValuation struct {
	u *ul585Issue
	// inc0 is the increased sum assured per policy at the valuation date,
	// and cvAt its cash value per 1 at the end of policy year t (index t,
	// 0..n; nil without one).
	inc0 float64
	cvAt []float64
}

// newISWLValuation checks an ISWL policy's contract and works out its Model
// 585 fixed premium quantities on the band's table at the valuation rate
// vi, every death benefit × claims (1 for the legacy method; the VM-20
// route's i/δ), with the CRVM allowance when crvm (net level otherwise).
func newISWLValuation(s *projection.Summary, pb *usStatPolicyBasis, vi, claims float64, crvm bool) (*iswlValuation, error) {
	mp := &s.ModelPoint
	o := pb.band.life
	switch {
	case pb.pricing == nil || pb.pricing.ISWL == nil:
		return nil, errors.New("us_stat ISWL: the line's interest-sensitive whole life contract terms are not available to the reserve")
	case o == nil:
		return nil, fmt.Errorf("band %s has no method options", pb.band.name)
	case o.adjust.tabularCost || o.adjust.test1985 != nil:
		return nil, fmt.Errorf("band %s: the tabular cost and 1985 endowment test deficiency premiums are not for an interest-sensitive whole life band", pb.band.name)
	}
	w, err := pb.pricing.ISWL.For(mp.Policy())
	if err != nil {
		return nil, err
	}
	if err := iswlRefusal(mp, w); err != nil {
		return nil, err
	}
	x, face := mp.IssueAge, mp.Face
	tbl, err := o.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
	if err != nil {
		return nil, err
	}
	n := tbl.LastAge() + 1 - x // whole life: to the table's end
	if n < 2 {
		return nil, fmt.Errorf("us_stat ISWL: issue age %d leaves %d policy years on the valuation table", x, n)
	}
	vq := make([]float64, n)
	for y := range vq {
		vq[y] = tbl.Qx(x, y+1)
	}
	prem := iswlPremiums(mp, n)
	cap19 := nineteenPayWL(x+1, tbl, endOfYearStream(vi)) * claims
	allow := lifeAllowancePaid(n, len(prem), face, vq, vi, cap19, o.zeroNegative(mp.IssueDate), crvm, claims)
	gb := iswlGuaranteed(w, mp, n)
	u, err := newUL585IssueSchedule(n, face, gb.roll, vq, vi, prem, allow, claims, gb)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", mp.ID, err)
	}
	v := &iswlValuation{u: u, inc0: mp.Participating.PUAFace}
	if v.inc0 > 0 && w.PUACashValueRate != nil {
		v.cvAt = make([]float64, n+1)
		last := 0.0
		for t := range v.cvAt {
			if r, err := w.PUACashValueRate.Rate(x + t); err == nil {
				last = r
			}
			v.cvAt[t] = last // past the table's ages, its last rate
		}
	}
	return v, nil
}

// iswlGuaranteed is the contract's guaranteed basis over n policy years,
// as the projection's guaranteed fund is charged (projection/iswl.go): the
// cost of insurance table × its scalar plus its addition (annual, per 1 of
// net amount at risk), the guaranteed rate, the premium load by policy
// year, the policy fee and the share of the fund; the base sum assured as
// the face; the death benefit floored at the fund × the contract's death
// benefit fund factor (death_benefit_fund_factor, the projection's corridor),
// whatever the death benefit option.
func iswlGuaranteed(w *assumptions.PolicyISWL, mp *projection.ModelPoint, n int) *ul585Guaranteed {
	g := &ul585Guaranteed{q: make([]float64, n), i: w.GuaranteedRate, load: make([]float64, n), fee: make([]float64, n), pctAV: w.PctOfFundAnnual, f: mp.Face,
		corridor: []float64{w.DeathBenefitFundFactor}}
	if mp.UniversalLife.DBOption == projection.DBIncreasing {
		g.increasing = true
	}
	for y := range n {
		r := math.Max(w.COITable.Qx(mp.IssueAge, y+1)*w.COIScalar+w.COIAdditive*1000, 0)
		g.q[y] = annualCOIRate(r, assumptions.COIAnnualDividedBy12)
		g.load[y] = w.PremiumLoad.At(y + 1)
		g.fee[y] = 12 * w.PolicyFeeMonthly
	}
	return g
}

// iswlPremiums is the contract's scheduled annual premium by policy year
// (index t from 0) over its premium-paying period (at most n years): the
// premium per payment (the record's by policy year, when it gives one) times
// the payments a year; a single premium in the first year alone.
func iswlPremiums(mp *projection.ModelPoint, n int) []float64 {
	pay := mp.PayYears
	if mp.PremiumMode == projection.Single {
		pay = 1
	}
	if pay < 1 || pay > n {
		pay = n
	}
	out := make([]float64, pay)
	per := float64(mp.PremiumMode.PaymentsPerYear())
	for t := range out {
		p := mp.ModalPremium
		if len(mp.PremiumByPolicyYear) > 0 && mp.PremiumMode != projection.Single {
			p = mp.PremiumByPolicyYear.At(t + 1)
		}
		out[t] = p * per
	}
	return out
}

// at is the reserve per policy at the end of policy year t on fund fund and
// increased sum assured inc per policy: Model 585's regular reserve and
// §5B's alternative minimum, each with the increased sum assured's paid-up
// value in (A), the greater, not below 0; 0 at and after the table's end.
func (v *iswlValuation) at(t int, fund, inc float64) float64 {
	if t >= v.u.n {
		return 0
	}
	r := v.u.reserve(t, fund)
	add := 0.0
	if inc > 0 {
		pv, p, d := v.u.basis().deaths(t, v.u.n, func(int) float64 { return 1 })
		add = inc * (pv + p*d)
	}
	out := r.regular + add
	if !math.IsNaN(r.alt) {
		out = math.Max(out, r.alt+add)
	}
	return math.Max(out, 0)
}

// onTotal is the reserve per policy at the end of policy year t on the
// policy value pv the VM-20 route passes (the fund with the increased sum
// assured's cash value): the increased sum assured the valuation date's,
// the fund the rest.
func (v *iswlValuation) onTotal(t int, pv float64) float64 {
	return v.at(t, v.fundPortion(t, pv), v.inc0)
}

func (v *iswlValuation) fundPortion(t int, pv float64) float64 {
	if v.cvAt != nil && t < len(v.cvAt) {
		return pv - v.inc0*v.cvAt[t]
	}
	return pv
}

// fillReserves values each month-end and the valuation date: the
// anniversaries' reserves on each side of a month-end, on its fund and its
// increased sum assured, interpolated (Model 585's convention), with the
// band's cash value floor when it sets one.
func (usStatISWL) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	v, err := newISWLValuation(s, pb, pb.valuationRate, 1, pb.band.life.method == methodCRVM)
	if err != nil {
		return 0, err
	}
	mp := &s.ModelPoint
	floor := pb.band.life.adjust.floor
	return fillFundReserves(s, cf, func(t, k int, av, csv, count float64) (float64, error) {
		fund, inc := av, v.inc0
		if f, i, ok := iswlMonthEnd(cf, t, count); ok {
			fund, inc = f, i
		} else if t < 0 && v.cvAt != nil { // the valuation date: the fund is the policy value less the increased sum assured's cash value
			fund -= v.inc0 * v.cvAt[min(mp.DurationMonths/12, len(v.cvAt)-1)]
		}
		r := interpolatedAnniversaries(k, fund, func(y int, f float64) float64 { return v.at(y, f, inc) })
		if floor {
			r = math.Max(r, csv)
		}
		return r, nil
	})
}

// iswlMonthEnd is the fund and the increased sum assured per policy at the
// end of projection month t (count the policies staying then), as the
// projection carries them; false at the valuation date (t < 0) and where
// the projection carries neither.
func iswlMonthEnd(cf *projection.CashFlows, t int, count float64) (fund, inc float64, ok bool) {
	if t < 0 || cf.ISWL == nil || cf.Par == nil || !(cf.InForce[t] > 0) {
		return 0, 0, false
	}
	return cf.ISWL.Fund[t] / count, cf.Par.PUAFace[t]/cf.InForce[t] + cf.Par.PUAPurchased[t]/count, true
}

// vm20Fund is an ISWL policy's Model 585 reserve on the VM-20 All Other
// route's basis (us_stat_vm20_fund.go): at rate i, every death benefit ×
// claims, the CRVM allowance; the DET premiums the valuation net premium
// over the premium-paying period (the first year's less the allowance) and
// the contract's scheduled premium.
func (usStatISWL) vm20Fund(s *projection.Summary, pb *usStatPolicyBasis, i, claims float64) (*vm20Fund, error) {
	v, err := newISWLValuation(s, pb, i, claims, true)
	if err != nil {
		return nil, err
	}
	u := v.u
	pay := u.payEnd()
	net, gross := make([]float64, u.n+1), make([]float64, u.n+1)
	for y := 1; y <= pay; y++ {
		net[y], gross[y] = u.vnp, u.premiums[y-1]
	}
	net[1] -= u.ea
	// The death benefit 3.D.2.a's floor reads: the base policy's on the fund
	// (the face, or the specified amount plus the fund, either floored at the
	// fund × its factor) and the increased sum assured.
	// At the valuation date the policy value is split at the record's
	// increased sum assured (onTotal); at a projected month-end the fund and
	// the increased sum assured are the projection's (iswlMonthEnd).
	fund := &vm20Fund{face: u.f, q: u.vq, reserve: v.onTotal, net: net, gross: gross,
		deathBenefit: func(pv float64, t int) float64 { return u.deathBenefit(v.fundPortion(t, pv), t) + v.inc0 },
		split:        &vm20Split{monthEnd: iswlMonthEnd, reserve: v.at, deathBenefit: func(f, inc float64, t int) float64 { return u.deathBenefit(f, t) + inc }}}
	return fund, nil
}
