// =============================================================================
// PRODUCT:            Term and term riders (the VM-20 Term reserving
//
//	category, VM-20 2.A.1, 3.A.2): level term, term with a
//	guaranteed post-level premium scale, term with a return of
//	premium.
//
// VALUATION BASIS:    VM-20 net premium reserve (NPR), Term category
//
//	(3.B.4), on the prescribed mortality, interest and lapse
//	assumptions of 3.C, floored (3.D.1), with the reinsurance
//	credit (3.E, 8.B) and the due and deferred premium asset
//	(2.A.1.c).
//
// REGULATORY REGIME:  US statutory (NAIC), principle-based: the Valuation
//
//	Manual's VM-20 (2026 edition); unvetted
//
// CONFIG:             a us_stat valuation-basis file's term band with
//
//	options: {method: vm20_npr, ...} (below).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// The same band method on a ul band is the ULSG category's NPR
// (us_stat_vm20_ulsg.go) and on a whole_life or endowment band All Other's
// (us_stat_vm20_other.go); this file keeps the option parsing and the
// reinsurance credit they share.
//
// These calculations have not been vetted. Do not rely on them for valuation reporting. No
// credentialed reviewer has checked this method; the run log, the policy
// summary's reserve_method and every output column it writes say so.
//
// Per policy, from issue, annually (cited by section; the Valuation Manual's
// text is not reproduced):
//
//   - Gross premiums (3.B.4.c, 3.B.2): the maximum guaranteed gross premium
//     of each policy year, annual mode, policy fee included: the record's
//     premiums, then the guaranteed post-level scale (guaranteedSchedule,
//     us_stat_xxx.go, Model 830's).
//   - Adjusted gross premiums (3.B.4.b, adjustedGrossPremiums3B4b): 0 in
//     policy year 1, 90% of the gross premium in years 2 to 5, the gross
//     premium after.
//   - Mortality (3.C.1): the band's table, read as given (select and
//     ultimate or ultimate, composite or smoker distinct: the company's
//     choice of 3.C.1.c, made by the table the band names; the 2017 CSO
//     tables are shipped under tables/USA_Mortality/).
//   - Interest (3.C.2.b): the band's valuation rate; its formula vm20_npr
//     (us_stat_basis.go, VM20NPRRate in us_stat_rates.go) is 3.C.2.a's
//     calendar-year rate plus 1.5%, capped at 125% of it. The guarantee
//     duration that sets 3.C.2.a's weight runs to the end of the
//     guaranteed post-level term (termGuaranteeYears).
//   - Lapse (3.C.3.b, lapseRates3C3b): by level premium period (a run of
//     equal guaranteed gross premiums): 10% in a period under five years,
//     6% in one of five or more, 10% in every paying year after an initial
//     period under five years; with a pure endowment at the end of the
//     initial period below the face (a return of premium), 6% in its first
//     half and 0% after but for its final year; 0% from the year the final
//     premium falls due; the final year of a level period followed by a
//     higher premium takes the shock lapse of 3.C.3.b.vi (the shipped
//     tables/USA_Lapse/vm20_npr_shock_lapse.csv, vm20ShockLapse). Each
//     year's lapse is taken at its end, after its deaths and before the
//     next premium (span, us_stat_xxx.go).
//   - Deaths (3.C.4): continuous with immediate payment, every death benefit
//     valued × i/δ (immediate_claims i_over_delta, us_stat_timing.go).
//   - Net premiums (3.B.4.a, netPremiums3B4a): a uniform percentage of the
//     adjusted gross premiums with APV at issue the APV of the benefits plus
//     $2.50 per $1,000 of face (the face at issue). A shock lapse year s
//     (lapse ≥ 25%) splits the policy: with i the APV of the benefits after
//     s and ii that of the net premiums after s, a ratio ii/i above 135%
//     scales the later net premiums down to 135% and the earlier ones up
//     to keep the issue equation; of several shock years, the one with the
//     largest ratio.
//   - The terminal NPR at t is the APV of the benefits after t less that of
//     the net premiums after t, held at 0 (lifeValues.reserves).
//   - Reported at each month-end by the band's timing convention (3.B.2–
//     3.B.3; us_stat_timing.go: mean by default), with the due and deferred
//     premium asset on the net premiums (2.A.1.c; 0 in policy year 1, whose
//     net premium is 0; deferred_premium_asset_eom).
//   - Floors (3.D.1): not below the cost of insurance to the next paid-to
//     date, the year's death benefits on the 3.C basis (Model 830 §6C's
//     floor, xxxValues.floor), nor below the cash surrender value
//     (cash_value_floor, us_stat.go).
//   - Reinsurance credit (3.E, 8.B; USStat.ReserveCredit): coinsurance, the
//     ceded share of the NPR, the ceded reserve the overlay holds; YRT, the band's timing convention on a one
//     year term valuation of the ceded net amount at risk at the NPR's
//     mortality and interest (the year's cost of insurance as its net
//     premium; half of it under the mean reserve); modco, none (funds
//     withheld coinsurance is modeled as modco, reinsurance/treaty.go, so
//     it takes none either). The policy
//     minimum NPR (minimum_npr_eom) is the NPR (reserve_eom, the gross NPR
//     8.D reads) less the credit (npr_reinsurance_credit_eom).
//
// Band options (options:, a term band; USL01_3b's timing keys and the age
// bases as for every life band):
//
//	method:                 vm20_npr
//	table_age_basis, policy_age_basis: alb | anb (required, as every life band)
//	timing:                 mean (default here) |
//	                        terminal_interpolated | terminal_interpolated_plus_unearned
//	deferred_premium_asset: true (default under mean) | false
//
// Prescribed, so not typed (a band giving one is refused): death_benefit_timing,
// immediate_claims, crvm_cap_amount, negative_allowance, deficiency,
// deficiency_net_premium, cash_value_floor, endowment_test_1985 and the
// Model 830 options.
//
// Simplifications to review:
//   - Annual valuation: premiums on the anniversaries; a modal payer's year of
//     premiums is the sum of its installments (the legacy method's reading of
//     the annual mode gross premium, 3.B.2).
//   - Deaths are uniform within the policy year on the table's annual rate
//     (UDD), valued × i/δ.
//   - Lapses are taken at the end of each policy year (3.C.3.b.vi says so
//     for the shock lapse; the other rates are read the same way).
//   - A level premium period is a run of equal annual guaranteed gross
//     premiums; the percent increase is per $1,000 of the face at the start
//     of each year. A premium that falls (or the shock table's period of one
//     year before the increase, which it has no row for) takes no shock.
//   - The return of premium reading (3.C.3.b.iii) applies to a pure
//     endowment at the end of the initial level period below the face; its
//     final year takes the ordinary rate, unless a shock lapse or 0% applies.
//   - Substandard ratings (3.C.1.f), the 3.C.1.g adjustment to anticipated
//     mortality, the preferred structure tables (3.C.1.d–e) and non-US tables
//     (3.C.1.h) are not modeled: the band's table is the mortality.
//   - Term with cash surrender values from issue is refused because future
//     surrender payments are omitted from the present value of benefits.
//   - Conversion options do not lengthen the guarantee duration.
//   - Term riders (3.A.2): us_stat values a record of the term product; a
//     rider attached to a base policy is refused.
//   - The YRT credit's net amount at risk is the overlay's ceded NAR of the
//     month, per policy in force at its start; the coinsurance credit is
//     the overlay's ceded reserve (the share of the floored NPR).
package reserves

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// methodVM20NPR is the band method of the VM-20 Term category NPR.
const methodVM20NPR = "vm20_npr"

// vm20NPRNote is the run-log note on every vm20_npr band (P10).
const vm20NPRNote = "VM-20 net premium reserve (Term, 3.B.4): " + yamlx.UnvettedNote + " reserve_eom is the gross NPR, minimum_npr_eom the policy minimum NPR after the reinsurance credit (us_stat_vm20_npr.go)"

// vm20Note is a vm20_npr band's run-log note: vm20NPRNote for term, its
// category's for the others.
func (o *usStatLifeOptions) vm20Note() string {
	switch o.npr {
	case nprAllOther:
		return "VM-20 net premium reserve (All Other, 3.B.6: the CRVM basic reserve): " + yamlx.UnvettedNote + " reserve_eom is the gross NPR, minimum_npr_eom the policy minimum NPR after the reinsurance credit (us_stat_vm20_other.go)"
	case nprULSG:
		return "VM-20 net premium reserve (ULSG, 3.B.5): " + yamlx.UnvettedNote + " reserve_eom is the gross NPR, the greater of the reserves with and without the secondary guarantee, minimum_npr_eom the policy minimum NPR after the reinsurance credit; the legacy Model 585 and AG 38 reserves are not held (3.B.5.d reuses Model 585's guaranteed fund arithmetic and 3.B.5.c AG 38's funding roll, on VM-20's assumptions) (us_stat_vm20_ulsg.go)"
	}
	return vm20NPRNote
}

// VM-20's prescribed amounts for the Term NPR.
const (
	vm20IssueAllowancePer1000 = 2.50 // 3.B.4.a: $2.50 per $1,000 in the issue equation
	vm20AdjustedYears2To5     = 0.90 // 3.B.4.b.ii
	vm20ShockRatioCap         = 1.35 // 3.B.4.a.iii
	vm20ShockThreshold        = 0.25 // 3.B.4.a: a lapse rate of 25% or more is a shock lapse
	vm20LapseShort            = 0.10 // 3.C.3.b.i, iv
	vm20LapseLong             = 0.06 // 3.C.3.b.ii, iii
)

// vm20PrescribedKeys are the band options VM-20 prescribes for a vm20_npr
// band: given, they are refused.
var vm20PrescribedKeys = []string{"death_benefit_timing", "immediate_claims", "crvm_cap_amount", "negative_allowance",
	"deficiency", "deficiency_net_premium", "cash_value_floor", "endowment_test_1985",
	"model_830", "segment_mortality_adjustment", "select_factors", "x_factors"}

// The VM-20 reserving categories of a vm20_npr band other than Term
// (usStatLifeOptions.npr). The products a vm20_npr band is for, and each
// one's category, are the feature table's (projection.ProductVM20Category):
// term (the Term reserving category; term riders are valued as term,
// 3.A.2), whole life and endowment (All Other, 3.B.6,
// us_stat_vm20_other.go) and universal life (ULSG, 3.B.5,
// us_stat_vm20_ulsg.go; a record with no secondary guarantee All Other,
// us_stat_vm20_fund.go).
const (
	nprAllOther = "all_other"
	nprULSG     = "ulsg"
)

// indexedGuaranteeKey is a vm20_npr band's option for an indexed product
// whose secondary guarantee takes 3.B.5 (projection.ProductVM20IndexedSG):
// section_3b5 (the default) keeps it there; basic sends the record to the
// All Other route for universal-life-type products (3.B.6,
// us_stat_vm20_fund.go), the NPR the minimum reserve takes once both
// modeled reserves of its group are excluded (owner, 2026-12-09).
const (
	indexedGuaranteeKey   = "indexed_guarantee"
	indexedGuarantee3B5   = "section_3b5"
	indexedGuaranteeBasic = "basic"
	nprAllOtherBasic      = nprAllOther + ":" + indexedGuaranteeBasic
)

// parseVM20NPR sets a vm20_npr band's prescribed options (the others read
// as every life band's): continuous deaths paid immediately (3.C.4), the
// cash value floor (3.D.1.b), no Model 830 or SVL adjustment; timing mean
// and the deferred premium asset unless given.
func (o *usStatLifeOptions) parseVM20NPR(key, product string, opts map[string]any) []error {
	if o.method != methodVM20NPR {
		return nil
	}
	var errs []error
	category := projection.ProductVM20Category(product)
	if category == "" {
		errs = append(errs, fmt.Errorf("%s.method: vm20_npr is the VM-20 net premium reserve of term (3.B.4), whole life and endowment (3.B.6) and universal life (3.B.5) bands; product %s", key, product))
	}
	for _, k := range vm20PrescribedKeys {
		if _, ok := opts[k]; ok {
			errs = append(errs, fmt.Errorf("%s.%s: VM-20 prescribes it for a vm20_npr band (continuous deaths paid immediately, 3.C.4; the floors of 3.D; no Model 830 or deficiency reserve): give none", key, k))
		}
	}
	switch category {
	case projection.VM20AllOther:
		o.npr = nprAllOther
	case projection.VM20ULSG:
		o.npr = nprULSG
	}
	if v, ok := opts[indexedGuaranteeKey]; ok {
		str, _ := v.(string)
		switch {
		case !projection.ProductVM20IndexedSG(product):
			errs = append(errs, fmt.Errorf("%s.%s: for an indexed universal life band (its secondary guarantee valued by 3.B.5); product %s", key, indexedGuaranteeKey, product))
		default:
			c, err := yamlx.Choice(key+"."+indexedGuaranteeKey, str, indexedGuarantee3B5, indexedGuaranteeBasic)
			if err != nil {
				errs = append(errs, err)
			}
			o.indexedBasic = c == indexedGuaranteeBasic
		}
	}
	o.timing = deathEndOfYear
	o.tm.claims = claimsIOverDelta
	o.adjust = lifeAdjust{floor: true}
	o.xxx = xxxOptions{}
	if _, ok := opts["timing"]; !ok {
		o.tm.convention = timingMean
	}
	if _, ok := opts["deferred_premium_asset"]; !ok {
		o.tm.deferredAsset = o.tm.convention == timingMean
	}
	if _, fund := vm20FundOf(product); o.npr == nprULSG || o.npr == nprAllOther && fund {
		// a universal-life-type product's band: the interpolated terminal
		// reserve (us_stat_vm20_ulsg.go, us_stat_vm20_fund.go)
		errs = append(errs, o.parseVM20ULSG(key, opts)...)
	}
	return errs
}

// bandKey is the band's key in usStatBandMethods: its method option, and
// for a vm20_npr band other than term its reserving category.
func (o *usStatLifeOptions) bandKey() string {
	if o.method == methodVM20NPR && o.npr != "" {
		if o.indexedBasic {
			return o.method + ":" + o.npr + ":" + indexedGuaranteeBasic
		}
		return o.method + ":" + o.npr
	}
	return o.method
}

// usStatVM20NPR is the VM-20 net premium reserve of the Term category, a
// term band's method vm20_npr (usStatBandMethods, us_stat.go).
type usStatVM20NPR struct{}

// policyValues gives the NPR per policy at the end of policy months 0..last.
func (u usStatVM20NPR) policyValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment) ([]float64, error) {
	me, err := u.monthEndValues(mp, pb, last, end, nil)
	return me.reserve, err
}

// label names the method and band.
func (usStatVM20NPR) label(pb *usStatPolicyBasis) string {
	return "VM-20 NPR, Term (band " + pb.band.name + "; unvetted, not a statutory filing)"
}

// monthEndValues gives the NPR per policy at the end of policy months
// 0..last under the band's timing convention, not below the cost of
// insurance to the next paid-to date (3.D.1.a), and the due and deferred
// premium asset; the cash value floor (3.D.1.b) is applied after
// (PolicyReservesWith).
func (usStatVM20NPR) monthEndValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (lifeMonthEnd, error) {
	v, err := vm20TermValuation(mp, pb, end)
	if err != nil {
		return lifeMonthEnd{}, err
	}
	if err := checkTermIssueCashValues(mp, v.st.K, cv); err != nil {
		return lifeMonthEnd{}, err
	}
	if v.lv.heldAtZero() {
		pb.zeros.add(mp)
	}
	tm := pb.band.life.tm
	me := tm.monthEnd(mp, v.lv, v.st, last, pb.valuationRate)
	floorCostOfInsurance3D1a(mp, v.st, v.lv, me.reserve)
	return me, nil
}

// termCashRecordRefusal uses the same converted mortality and contractual
// endpoints as the Term NPR stream without constructing the stream.
func termCashRecordRefusal(mp *projection.ModelPoint, policy *assumptions.PolicyBasis, pb *usStatPolicyBasis, e *projection.Engine) error {
	term := *mp
	values, ok := e.PrepareTermIssueCashValues(&term, policy)
	if !ok {
		return nil
	}
	tbl, err := pb.band.life.tableFor(pb.band.table, pb.band.tableKey, term.TableKey())
	if err != nil {
		return err
	}
	years, err := termGuaranteeYears(&term, tbl, "")
	if err != nil {
		return err
	}
	return checkTermIssueCashValues(&term, years*12, func(months int) ([]float64, error) {
		return values.Values(&term, months)
	})
}

func checkTermIssueCashValues(mp *projection.ModelPoint, statutoryMonths int, cv issueCVs) error {
	if cv == nil {
		return nil
	}
	values, err := termIssueCashValues(mp, statutoryMonths, cv)
	if err != nil {
		return err
	}
	for _, value := range values {
		if value != 0 {
			return refuse("VM-20 net premium reserve", "cash surrender values", errors.New("The VM-20 net premium reserve for term does not include cash surrender values yet."))
		}
	}
	return nil
}

// termIssueCashValues reads through level cover even if the statutory
// mortality table ends earlier. Check years before converting to months.
func termIssueCashValues(mp *projection.ModelPoint, statutoryMonths int, cv issueCVs) ([]float64, error) {
	years := mp.Traditional.CoverageYears
	if age := mp.Traditional.CoverageToAge; age > mp.IssueAge {
		toAge := age - mp.IssueAge
		if years <= 0 || toAge < years {
			years = toAge
		}
	}
	if limit := max(statutoryMonths, yamlx.MaxMonths) / 12; years > limit {
		// The issue-date request returns nil when the line provides no cash
		// value schedule. Do not allocate an unchecked contractual window.
		values, err := cv(0)
		if err != nil || values == nil {
			return nil, err
		}
		return nil, refuse("VM-20 net premium reserve", "a cash surrender schedule beyond the supported inspection size", yamlx.OverLimit("Term coverage for the cash surrender schedule", years, limit, "the net premium reserve must check cash values from issue through the end of coverage"))
	}
	return cv(max(statutoryMonths, years*12))
}

// vm20Term is a policy's Term NPR on its valuation basis, annually.
type vm20Term struct {
	st *stream
	// lv is the valuation: PVFB_t, the year factors (survival, lapse and
	// discount), the adjusted gross premiums as weights, the net premiums
	// (netYear) and the terminal reserves V.
	lv *lifeValues
	// lapse is each policy year's lapse rate (index y, 1..n) and shocks the
	// shock lapse years (ascending).
	lapse  []float64
	shocks []int
	// limited is the shock year whose ratio ii/i was above 135% and limited
	// (0: none), ratio that year's ratio before the limit.
	limited int
	ratio   float64
}

// vm20TermValuation works out a policy's Term NPR annually from issue.
func vm20TermValuation(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*vm20Term, error) {
	ts, err := guaranteedSchedule(mp, pb, end)
	if err != nil {
		return nil, err
	}
	n := ts.base.n
	v := &vm20Term{st: ts.st}
	v.lapse, v.shocks = lapseRates3C3b(ts)
	persist := make([]float64, n+1)
	for y := 1; y <= n; y++ {
		persist[y] = 1 - v.lapse[y]
	}
	lv, _, _ := ts.base.span(1, n, endowAt(ts.base, n), persist)
	lv.g = ts.g
	lv.w = adjustedGrossPremiums3B4b(ts.g, ts.paying, n)
	lv.netYear = make([]float64, n+1)
	v.lv = lv
	v.limited, v.ratio = netPremiums3B4a(lv, vm20IssueAllowancePer1000*ts.st.face[0]/1000, v.shocks)
	lv.reserves()
	if ts.st.tableEnd && n > 0 {
		lv.V[n] = ts.st.faceAt(&ts.mp, ts.st.K) // nobody survives the table: a death is certain at its end
	}
	return v, nil
}

// adjustedGrossPremiums3B4b are VM-20 3.B.4.b's adjusted gross premiums by
// policy year (index y, 1..n; n+2 long, as every premium weight): 0 in year
// 1, 90% of the gross premium in years 2 to 5, the gross premium after.
func adjustedGrossPremiums3B4b(g []float64, paying []bool, n int) []float64 {
	w := make([]float64, n+2)
	for y := 2; y <= n; y++ {
		switch {
		case !paying[y]:
		case y <= 5:
			w[y] = vm20AdjustedYears2To5 * g[y]
		default:
			w[y] = g[y]
		}
	}
	return w
}

// netPremiums3B4a sets VM-20 3.B.4.a's valuation net premiums (lv.netYear,
// by policy year) on the adjusted gross premiums lv.w: a uniform percentage
// whose APV at issue is the benefits' plus z1; then, for the shock lapse
// year (of shocks) with the largest ratio ii/i of the APVs of the net
// premiums and of the benefits after it, a ratio above 135% limits the net
// premiums after it to 135% of the benefits and raises those up to it to
// keep the issue equation (3.B.4.a.i–iv). It returns the year limited (0:
// none) and its ratio. No adjusted premium at all (a single premium): no
// net premium, the reserve is the APV of the benefits.
func netPremiums3B4a(lv *lifeValues, z1 float64, shocks []int) (limited int, ratio float64) {
	W := lv.pvWeights(0)
	if W <= 0 {
		return 0, 0
	}
	k := (lv.pvfb[0] + z1) / W
	for y := 1; y <= lv.n; y++ {
		lv.netYear[y] = k * lv.w[y]
	}
	// The APVs at issue after year s: survival, lapse and discount to the end
	// of year s, times the values there.
	after := func(s int) (benefits, weights float64) {
		f := 1.0
		for y := 1; y <= s; y++ {
			f *= lv.yearFactor[y]
		}
		return f * lv.pvfb[s], f * lv.pvWeights(s)
	}
	var bestI, bestW float64
	for _, s := range shocks {
		i, w := after(s)
		if i <= 0 {
			continue
		}
		if r := k * w / i; limited == 0 || r > ratio {
			limited, ratio, bestI, bestW = s, r, i, w
		}
	}
	if limited == 0 || ratio <= vm20ShockRatioCap {
		return 0, ratio
	}
	post := vm20ShockRatioCap * bestI / bestW
	pre := (lv.pvfb[0] + z1 - vm20ShockRatioCap*bestI) / (W - bestW)
	for y := 1; y <= lv.n; y++ {
		if y <= limited {
			lv.netYear[y] = pre * lv.w[y]
		} else {
			lv.netYear[y] = post * lv.w[y]
		}
	}
	return limited, ratio
}

// premiumRun is a level premium period: policy years from..to, inclusive.
type premiumRun struct{ from, to int }

func (r premiumRun) years() int { return r.to - r.from + 1 }

// levelPremiumPeriods are the runs of equal guaranteed gross premiums over
// the premium-paying policy years (index y, 1..n); a year with no premium
// ends a run.
func levelPremiumPeriods(g []float64, paying []bool, n int) []premiumRun {
	var out []premiumRun
	for y := 1; y <= n; y++ {
		if !paying[y] {
			continue
		}
		if l := len(out) - 1; l >= 0 && out[l].to == y-1 && math.Abs(g[y]-g[y-1]) <= 1e-12*math.Max(1, math.Abs(g[y-1])) {
			out[l].to = y
			continue
		}
		out = append(out, premiumRun{y, y})
	}
	return out
}

// lapseRates3C3b are VM-20 3.C.3.b's annual lapse rates by policy year
// (index y, 1..n) for a policy's guaranteed schedule, and the shock lapse
// years (a rate of 25% or more, 3.B.4.a).
func lapseRates3C3b(ts *termSchedule) (lapse []float64, shocks []int) {
	n := ts.base.n
	lapse = make([]float64, n+1)
	runs := levelPremiumPeriods(ts.g, ts.paying, n)
	if len(runs) == 0 {
		return lapse, nil
	}
	initial := runs[0].years()
	lastPay := runs[len(runs)-1].to
	st := ts.st
	faceAt := func(y int) float64 { return st.face[12*(y-1)] }
	// iii: a pure endowment at the end of the initial level period, below
	// the face (a return of premium).
	endowment := st.K == 12*runs[0].to && st.endow+st.ropEndow > 0 && st.endow+st.ropEndow < faceAt(runs[0].to)
	for r, run := range runs {
		for y := run.from; y <= run.to; y++ {
			rate := vm20LapseLong // ii
			if initial < 5 || run.years() < 5 {
				rate = vm20LapseShort // i, iv
			}
			if endowment && r == 0 && y < run.to {
				rate = vm20LapseLong // iii: the first half
				if y > initial/2 {
					rate = 0
				}
			}
			if y >= lastPay {
				rate = 0 // v: the final premium has been payable
			}
			if y == run.to && r+1 < len(runs) && runs[r+1].from == y+1 {
				if inc := ts.g[y+1]/faceAt(y+1)/(ts.g[y]/faceAt(y)) - 1; inc > 0 {
					if s, ok := vm20ShockLapse(run.years(), runs[r+1].years(), inc); ok {
						rate = s // vi
					}
				}
			}
			lapse[y] = rate
			if rate >= vm20ShockThreshold {
				shocks = append(shocks, y)
			}
		}
	}
	return lapse, shocks
}

// shockLapseRow is a row of VM-20 3.C.3.b.vi's table: the level premium
// period before the increase in (beforeFrom, beforeTo] years and after it
// in (afterFrom, afterTo] (a to of 0: no upper limit), the increase per
// $1,000 (a decimal) in [incFrom, incTo) (incTo 0: no upper limit), and
// the shock lapse rate.
type shockLapseRow struct {
	beforeFrom, beforeTo, afterFrom, afterTo int
	incFrom, incTo, rate                     float64
}

// vm20ShockLapse3C3bvi is VM-20 3.C.3.b.vi's table, as shipped in
// tables/USA_Lapse/vm20_npr_shock_lapse.csv (with its source; the two are
// held equal by TestVM20ShockLapseTableShipped).
var vm20ShockLapse3C3bvi = []shockLapseRow{
	{1, 5, 0, 1, 0, 0, 0.50},
	{1, 5, 1, 0, 0, 0, 0.25},
	{5, 10, 0, 1, 0, 4.00, 0.70},
	{5, 10, 0, 1, 4.00, 0, 0.80},
	{5, 10, 1, 5, 0, 0, 0.50},
	{5, 10, 5, 0, 0, 0, 0.25},
	{10, 0, 0, 1, 0, 4.00, 0.70},
	{10, 0, 0, 1, 4.00, 0, 0.80},
	{10, 0, 1, 5, 0, 0, 0.70},
	{10, 0, 5, 0, 0, 0, 0.50},
}

// vm20ShockLapse is the shock lapse rate for a level premium period of
// before years followed by one of after years at a premium increase inc (a
// decimal, per $1,000); false when the table has no row (a period of one
// year before the increase).
func vm20ShockLapse(before, after int, inc float64) (float64, bool) {
	in := func(x, from, to int) bool { return x > from && (to == 0 || x <= to) }
	for _, r := range vm20ShockLapse3C3bvi {
		if in(before, r.beforeFrom, r.beforeTo) && in(after, r.afterFrom, r.afterTo) && inc >= r.incFrom && (r.incTo == 0 || inc < r.incTo) {
			return r.rate, true
		}
	}
	return 0, false
}

// floorCostOfInsurance3D1a holds the NPR at each month-end at least the
// cost of insurance to the next paid-to date (VM-20 3.D.1.a): the policy
// year's death benefits on the 3.C basis, by the share of the year to the
// next premium due date (half the year under the mean reserve), Model 830
// §6C's floor (xxxValues.floor), and at least 0.
func floorCostOfInsurance3D1a(mp *projection.ModelPoint, st *stream, lv *lifeValues, reserve []float64) {
	f := &xxxValues{st: st, cost: tabularCosts(lv)}
	f.floorPeriod(mp, reserve, coiPaidTo)
}

// ReserveCredit writes a vm20_npr policy's credit for reinsurance ceded and
// its policy minimum NPR (VM-20 3.E, 8.B; projection.ReserveCreditBasis),
// once the overlay has written the ceded flows; for a policy on a legacy
// formula reserve that values its annual stream (the net premium methods),
// each YRT treaty's credit at the valuation date and monthly (legacyYRTCredit);
// nothing for a policy on any other method.
func (u *USStat) ReserveCredit(s *projection.Summary, cf *projection.CashFlows) error {
	if u.product == "" || !u.basis.hasBandMethod(u.product, methodVM20NPR) && !cedesYRT(cf) {
		return nil
	}
	mp := &s.ModelPoint
	pb, err := u.basis.resolve(u.product, mp)
	if err != nil {
		return err
	}
	pb.pricing = u.pricing // the line's contract terms (interest-sensitive whole life, us_stat_iswl.go)
	bm := recordBandMethod(u.product, pb.band, s)
	if bm == nil { // the product's own method: a legacy formula reserve
		if l, ok := usStatMethods[u.product].(creditValued); ok {
			return legacyYRTCredit(mp, pb, cf, func() (*lifeValues, *stream, error) { return l.creditValuation(mp, pb, s.Endowment) })
		}
		return nil
	}
	last := mp.DurationMonths + len(cf.Reserves)
	var units func() ([]float64, error)
	switch c := bm.(type) {
	case usStatVM20ULSG:
		units = func() ([]float64, error) { return vm20ULSGCreditUnits(s, pb, last) }
	case creditValued:
		units = func() ([]float64, error) {
			return yrtAnnualUnit(mp, pb, last, func() (*lifeValues, *stream, error) { return c.creditValuation(mp, pb, s.Endowment) })
		}
	default:
		return nil
	}
	if err := vm20ReserveCredit(mp, cf, units); err != nil {
		return err
	}
	if _, ok := bm.(usStatVM20ULSG); ok && cedesOnYRT(cf.Ceded) {
		s.ReserveMethod += ". " + ulsgYRTCreditNote + "."
	}
	if d, ok := bm.(vm20DETValued); ok {
		if err := vm20DETPremiums(s, pb, cf, d); err != nil {
			return err
		}
		if u.pricing != nil && u.pricing.PrudentMortality {
			return vm20DETDeaths(s, pb, cf, d)
		}
	}
	return nil
}

// vm20DETValued is a VM-20 NPR band method whose deterministic exclusion
// test premiums are built (VM-20 6.B.2.a, 6.B.5, 6.B.6; US3b): each policy
// year's valuation net premium and guaranteed gross premium per policy,
// index y the policy year from issue (1..n). Term has none: the DET may
// not be used for term (6.B.1.b), and the reporting layer refuses it.
type vm20DETValued interface {
	detPremiums(s *projection.Summary, pb *usStatPolicyBasis) (net, gross []float64, err error)
	// detMortality is the NPR's CSO as monthly rates of death from issue
	// (index k the policy month k+1) and its valuation rate's monthly
	// discount factor, which 6.B.5.d's interim measure reads.
	detMortality(s *projection.Summary, pb *usStatPolicyBasis) (q []float64, v float64, err error)
}

// vm20DETDeaths fills 6.B.5.d's interim measure (OT2b, P5) for a policy
// of a line with prudent-estimate mortality: the present value at the
// valuation date of the future death claims per unit of face of the
// policies in force then, with no lapse, on the projection's mortality
// (its deaths over its lives in force, month by month) and on the NPR's
// CSO, both at the NPR's valuation rate and over the same months (to the
// end of the projection, of the CSO's months, or of the projection's
// lives), each claim at the end of its month; times the face of the
// policies in force at the valuation date.
func vm20DETDeaths(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows, d vm20DETValued) error {
	out := cf.NPR
	if out == nil || len(cf.InForce) == 0 || !(cf.InForce[0] > 0) || len(cf.Deaths) != len(cf.InForce) {
		return nil
	}
	q, v, err := d.detMortality(s, pb)
	if err != nil {
		return err
	}
	start := s.ModelPoint.DurationMonths
	pe, cso := vm20DeathsPV(cf.InForce, cf.Deaths, q, start, v)
	amount := cf.InForce[0] * s.ModelPoint.Face
	out.DETDeathsPE += amount * pe
	out.DETDeathsCSO += amount * cso
	return nil
}

// vm20DeathsPV is the two present values per unit of vm20DETDeaths: lives
// and deaths the projection's by month from the valuation date, q the
// CSO's monthly rates from issue, start the policy months elapsed there.
func vm20DeathsPV(lives, deaths, q []float64, start int, v float64) (pe, cso float64) {
	lp, lc, disc := 1.0, 1.0, 1.0
	for t := range lives {
		k := start + t
		if k < 0 || k >= len(q) || !(lives[t] > 0) {
			break
		}
		disc *= v
		qp := min(max(deaths[t]/lives[t], 0), 1)
		pe += lp * qp * disc
		cso += lc * q[k] * disc
		lp *= 1 - qp
		lc *= 1 - q[k]
	}
	return pe, cso
}

// monthlyUDD spreads annual rates of death by policy year (index y the
// policy year y+1) over its months, deaths uniform within the year: month
// j's rate uddQ(q, j), q/12 / (1 − j q/12).
func monthlyUDD(annual []float64) []float64 {
	out := make([]float64, 12*len(annual))
	for y, qy := range annual {
		for j := range 12 {
			out[12*y+j] = uddQ(qy, j)
		}
	}
	return out
}

// vm20DETPremiums fills the DET columns (projection.NPRFlows): for the
// policies in force at the valuation date (no decrement: the test sums the
// premiums of all future years, 6.B.2.a), each future policy year's
// premiums in the month that year starts. A future year is one starting at
// or after the valuation date; the years starting after the projection's
// last month are added into that month, so the columns' sums are those of
// all future years (their readers only sum them).
func vm20DETPremiums(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows, d vm20DETValued) error {
	out := cf.NPR
	if out == nil || len(cf.InForce) == 0 || !(cf.InForce[0] > 0) {
		return nil
	}
	net, gross, err := d.detPremiums(s, pb)
	if err != nil {
		return err
	}
	start, count := s.ModelPoint.DurationMonths, cf.InForce[0]
	for y := 1; y < len(net) && y < len(gross); y++ {
		t := 12*(y-1) - start
		if t < 0 {
			continue
		}
		t = min(t, len(out.DETNetPremiums)-1)
		out.DETNetPremiums[t] += count * net[y]
		out.DETGrossPremiums[t] += count * gross[y]
	}
	return nil
}

// creditValuation is the Term NPR's annual valuation.
func (usStatVM20NPR) creditValuation(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*lifeValues, *stream, error) {
	v, err := vm20TermValuation(mp, pb, end)
	if err != nil {
		return nil, nil, err
	}
	return v.lv, v.st, nil
}

// hasBandMethod reports whether a band of the product has the band method.
func (b *usStatBasis) hasBandMethod(product, method string) bool {
	for i := range b.products[product] {
		if l := b.products[product][i].life; l != nil && l.method == method {
			return true
		}
	}
	return false
}

// hasBandNotMethod reports whether a band of the product has a method other
// than the band method.
func (b *usStatBasis) hasBandNotMethod(product, method string) bool {
	for i := range b.products[product] {
		if l := b.products[product][i].life; l == nil || l.method != method {
			return true
		}
	}
	return false
}

// vm20ReserveCredit fills the NPR credit columns (8.B): each coinsurance
// treaty's ceded reserve (its share of the NPR, 8.B.1's guidance), each
// YRT treaty's ceded net amount at risk valued as one year term at the
// NPR's basis (the year's cost of insurance per unit of death benefit as
// its net premium, reported by the band's timing convention), summed over
// the treaties (8.B.2); a modco treaty takes none (funds withheld
// coinsurance is a modco treaty in the engine: a deal's funds_withheld
// assets need every treaty to be modco). The minimum NPR is
// reserve_eom less the credit. The credit at the valuation date
// (OpeningCredit, the policies in force then) is the coinsurance treaties'
// ceded reserve then and the YRT treaties' month-0 ceded amount at risk
// valued at the policy month the projection starts; the opening reserve less
// it is the policy minimum NPR at the valuation date (US4).
func vm20ReserveCredit(mp *projection.ModelPoint, cf *projection.CashFlows, units func() ([]float64, error)) error {
	out := cf.NPRColumns()
	// The YRT credit per unit of NAR at policy month-ends, worked out on
	// the first YRT treaty (us_stat_yrt_credit.go).
	yrt := &yrtCredit{mp: mp, cf: cf, units: units}
	for k := range cf.Ceded {
		c := &cf.Ceded[k]
		switch {
		case c.IsCoinsurance():
			for t := range out.ReinsuranceCredit {
				out.ReinsuranceCredit[t] += c.ReserveEOM[t]
			}
			if len(c.ReserveBOM) > 0 {
				out.OpeningCredit += c.ReserveBOM[0] // the ceded reserve at the valuation date
			}
		case c.IsYRT():
			opening, ok, err := yrt.treaty(c, out.ReinsuranceCredit)
			if err != nil {
				return err
			}
			if ok {
				out.OpeningCredit += opening
			}
		}
	}
	for t := range out.MinimumNPR {
		out.MinimumNPR[t] = cf.Reserves[t] - out.ReinsuranceCredit[t]
	}
	return nil
}
