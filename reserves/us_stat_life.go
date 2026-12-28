// =============================================================================
// PRODUCT:            Whole life (including the participating base policy),
//
//	limited pay, endowment, preneed (graded and limited
//	death benefits), term (the pre-XXX unitary method, and the
//	pieces Model 830 builds on, us_stat_xxx.go).
//
// VALUATION BASIS:    Net premium reserve, CRVM (Commissioners Reserve
//
//	Valuation Method) or net level, on the valuation band's
//	mortality and interest rate (us_stat_basis.go).
//
// REGULATORY REGIME:  US statutory: Standard Valuation Law (Model 820) CRVM;
//
//	Model 817 for preneed; unvetted
//
// CONFIG:             a us_stat valuation-basis file's life bands, with the
//
//	band options below (options:).
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Per policy, from issue, annually (Appendix A L1–L5, L7, L16, T1, T2):
//
//   - The guaranteed benefit stream is the SNFL basis' (buildStream,
//     us_snfl_nonforfeiture.go) on the band's table and valuation rate:
//     monthly q by UDD, the death benefit (face, grading, return of premium,
//     limited death benefit) on the contractual face (no non-guaranteed face
//     growth), to the end of cover, the maturity age or the table's end; an
//     endowment line's maturity benefit (maturity_pct_of_face × the face) is
//     a pure endowment at the end of its term. Deaths are paid at
//     death_benefit_timing (default end_of_policy_year: curtate).
//   - A record's premiums paid (premiums_paid) move the return of premium
//     and a limited death benefit's refund from the valuation month on, as
//     the projection pays them (paidHistory); PVFB_t reads those benefits,
//     and the net premiums and the allowance stay the issue date's, on the
//     premium schedule. Model 830 and the VM-20 Term NPR still value the
//     schedule's (guaranteedSchedule, us_stat_xxx.go).
//   - Premiums are annual: the gross premium of policy year y, G_y, is the
//     sum of PremiumAt over its months, paid on the anniversary. A schedule
//     whose G_y are all equal over the premium-paying years is level and is
//     valued on 1 a year; any other on G_y (the uniform percentage).
//   - PVFB_t is the PV at duration t of the future benefits; W_t the PV of the
//     future premium weights w_y (1, or G_y).
//   - Net level: net premiums κ w_y with κ = PVFB_0 / W_0.
//   - CRVM: (B) = the PV at issue of year 1's death benefits (the one-year term
//     net premium). (A) = c × w_2 with c = (PVFB_0 − (B)) / (W_0 − w_1): the
//     net level premium for the benefits after year 1, payable from the
//     first anniversary; for non-level gross premiums a uniform percentage c
//     of the gross premiums from the first anniversary, and (A) is c × the
//     gross premium due on the first anniversary (AG XXI ¶2), so computed
//     even when the result is not full preliminary term (AG XXI ¶3). The
//     cap is the 19-pay whole life net premium at issue age + 1 (the band's
//     table read as a new issue at that age, to its end) on the cap amount:
//     AG XVII's renewal nine-year average, the mean death benefit at the
//     start of policy years 2 to 10 (years after the end of cover not
//     counted; never a pure endowment, AG VII). Allowance = min((A), cap) −
//     (B); a negative allowance is 0 under negative_allowance: zero (AG XXI
//     ¶1, issues from 1987-01-01) and taken as it is under literal. Net
//     premiums: κ w_y, less the allowance in year 1, with κ = (PVFB_0 +
//     allowance) / W_0 (level: β = P + allowance / ä, α = β − allowance;
//     non-level: k × G_y, the statute's uniform percentage of the
//     respective contract premiums).
//   - Single premium (no premium after year 1): the reserve is the net
//     single premium of the future benefits, PVFB_t, at issue included.
//   - V_t = PVFB_t − PV at t of the net premiums of years after t, held at 0
//     where negative. Reported at policy month 12t exactly; between
//     anniversaries interpolated linearly (timing: terminal_interpolated).
//
// Band options (options:, life products):
//
//	method:               crvm | net_level (required); a term band's
//	                      vm20_npr is us_stat_vm20_npr.go's
//	death_benefit_timing: end_of_policy_year (default) | mid_month | end_of_month
//	crvm_cap_amount:      renewal_nine_year_average (default; AG XVII) |
//	                      equivalent_level_renewal (reserved: refused)
//	negative_allowance:   zero | literal (default: by issue date, zero from
//	                      1987-01-01; literal is refused on a band reaching it)
//	table_age_basis:      alb | anb (required): the table's age basis
//	policy_age_basis:     alb | anb (required): the in-force issue ages'
//	deficiency, deficiency_net_premium, cash_value_floor,
//	endowment_test_1985:  USL01_3a's adjustments (us_stat_life_adjust.go)
//	timing, deferred_premium_asset, immediate_claims: us_stat_timing.go
//
// Sources (cited by section and paraphrased; the NAIC texts are
// copyrighted):
//   - Model 820 (SVL) §4 / CRVM as enacted (Tex. Ins. Code §425.064, NRS
//     681B.130): modified net premiums are a uniform percentage of the
//     respective contract premiums, their PV at issue being the benefits' plus
//     the excess of (A) over (B), (A) not above the 19-pay whole life net
//     premium one year older.
//   - AG XVII: for policies issued after the operative date of SNFL §5-c,
//     "insurance of the same amount" in that cap is the renewal nine-year
//     arithmetic average of the death benefit (policy years 2 to 10).
//   - AG XXI ¶1: a negative excess of (A) over (B) is taken as zero for
//     policies issued on or after 1987-01-01; earlier issues may apply it.
//   - AG XXI ¶2: with non-level gross premiums, the net level premiums of (A)
//     are a uniform percentage of the respective gross premiums equating
//     their PV from the first anniversary to the PV of the benefits after
//     it; (A) is the one payable on the first anniversary.
//   - AG XXI ¶3: (A) is calculated so even if the reserves are not full
//     preliminary term.
//   - AG XVIII: (A) − (B) may be computed on the reserve's non-curtate basis
//     (used by USL01_3b's immediate_claims; death_benefit_timing here
//     computes (A), (B) and the cap on the same basis as the reserve).
//   - AG VII: pure endowments are never part of an equivalent level amount.
//
// Simplifications to review:
//   - Annual curtate valuation: premiums annual on the anniversaries (a
//     modal payer's year of premiums is valued as paid on the anniversary);
//     deaths at the end of the policy year by default.
//   - Terminal reserves are interpolated linearly between anniversaries by
//     default; the other timings, the deferred premium asset and immediate
//     claims are us_stat_timing.go's (USL01_3b).
//   - The deficiency reserve, the cash value floor and the 1985 endowment
//     test are band options with their own simplifications
//     (us_stat_life_adjust.go); without them none applies.
//   - Term issued from 2000-01-01 is valued under Model 830
//     (us_stat_xxx.go) unless its band sets model_830: false; a policy with
//     one segment is this file's CRVM with Model 830's §6C minimum.
//   - Dividends are not reserved; paid-up additions are (us_stat_par.go).
//   - A negative reserve is held at zero: practice, not statute (no text read
//     requires it; AG XXI zeroes only a negative allowance).
//   - (A) and (B) are taken on the graded (or limited) benefit stream for
//     graded and limited death benefits.
//   - Future non-guaranteed face growth is not valued; growth already in
//     the record's face is valued. Without a contractual face schedule, a
//     premium-paying policy's net premiums are solved as if issued at today's
//     face. With deficiency: svl, those net premiums are compared with the
//     record's actual gross premiums. Credited face growth can therefore
//     create or increase a deficiency even when the gross premium stays
//     level. A contractual face schedule by policy year is valued as scheduled.
//   - The last policy year's terminal reserve and the reserve past the
//     table's end (q = 1) use the current face for a level face stream,
//     or the scheduled face for a contractual face pattern.
//   - An endowment's survival benefits above 0% of the face and
//     face_after_survival_benefit: reduced are refused (not valued yet).
//   - Age-basis conversion (table_age_basis ≠ policy_age_basis) averages
//     (ALB → ANB) or uses the VM-22 ASPA form (ANB → ALB) on an ultimate
//     table (assumptions.ConvertAgeBasis): approximations; a select table is
//     refused.
//   - equivalent_level_renewal (Menge's amount, RAIA XXXV, for bands wholly
//     before the SNFL §5-c operative date) has not been read: refused.
package reserves

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// usStatLifeOptions are a life band's method options.
type usStatLifeOptions struct {
	method       string      // crvm | net_level
	timing       deathTiming // death_benefit_timing
	capAmount    string      // renewal_nine_year_average
	negAllowance string      // zero | literal; "" by issue date
	tableAge     string      // alb | anb
	policyAge    string      // alb | anb
	// adjust are the USL01_3a options (us_stat_life_adjust.go).
	adjust lifeAdjust
	// tm are the USL01_3b timing options: timing, deferred_premium_asset,
	// immediate_claims (us_stat_timing.go).
	tm usStatTiming
	// xxx are a term band's Model 830 options (us_stat_xxx.go).
	xxx  xxxOptions
	ag38 ag38Options
	// npr is a vm20_npr band's VM-20 reserving category (us_stat_vm20_npr.go):
	// "" Term, nprAllOther, nprULSG.
	npr string
	// indexedBasic is a vm20_npr band's indexed_guarantee: basic: an
	// indexed record with a secondary guarantee takes the All Other route
	// (3.B.6) in place of 3.B.5 (us_stat_vm20_npr.go).
	indexedBasic bool
	// converted is each table block converted to the policies' age basis,
	// by the block it converts; nil when the bases agree.
	converted map[*assumptions.SelectUltimateTable]*assumptions.SelectUltimateTable
}

const (
	methodCRVM     = "crvm"
	methodNetLevel = "net_level"
	capNineYearAvg = "renewal_nine_year_average"
	capEquivLevel  = "equivalent_level_renewal"
)

// agXXIDate is AG XXI ¶1's date: a negative allowance is zero for issues
// from it.
var agXXIDate = time.Date(1987, 1, 1, 0, 0, 0, 0, time.UTC)

// lifeOptionKeys are the options a life band takes.
var lifeOptionKeys = append(append([]string{"method", "death_benefit_timing", "crvm_cap_amount", "negative_allowance", "table_age_basis", "policy_age_basis", indexedGuaranteeKey}, adjustOptionKeys...), append(xxxOptionKeys, ag38OptionKeys...)...)

// parseOptions reads a life band's options (method and the age bases
// required); a product with no method options refuses every key. A spia
// band's are parsePayoutOptions'.
func parseOptions(key, product string, life bool, opts map[string]any, allowAG38MethodII bool) (*usStatLifeOptions, []error) {
	var errs []error
	if !life {
		for _, o := range sortedNames(opts) {
			errs = append(errs, fmt.Errorf("%s: unknown key %q (no method option is defined yet)", key, o))
		}
		return nil, errs
	}
	if opts == nil {
		return nil, []error{yamlx.Missing(key, "method (crvm or net_level), table_age_basis and policy_age_basis (alb or anb)")}
	}
	for _, k := range sortedNames(opts) {
		if !slices.Contains(lifeOptionKeys, k) && !isTimingKey(k) {
			errs = append(errs, fmt.Errorf("%s: unknown key %q (a life band takes %s, %s)", key, k, strings.Join(lifeOptionKeys, ", "), strings.Join(timingOptionKeys, ", ")))
		}
	}
	o := &usStatLifeOptions{timing: deathEndOfYear, capAmount: capNineYearAvg}
	choice := func(k string, required bool, allowed ...string) string {
		v, ok := opts[k]
		if !ok {
			if required {
				errs = append(errs, yamlx.Missing(key+"."+k, allowed...))
			}
			return ""
		}
		str, isStr := v.(string)
		if !isStr {
			errs = append(errs, yamlx.ChoiceError(key+"."+k, fmt.Sprint(v), allowed...))
			return ""
		}
		c, err := yamlx.Choice(key+"."+k, str, allowed...)
		if err != nil {
			errs = append(errs, err)
		}
		return c
	}
	o.method = choice("method", true, methodCRVM, methodNetLevel, methodVM20NPR)
	if t := choice("death_benefit_timing", false, string(deathEndOfYear), string(deathMidMonth), string(deathEndOfMonth)); t != "" {
		o.timing = deathTiming(t)
	}
	switch choice("crvm_cap_amount", false, capNineYearAvg, capEquivLevel) {
	case capEquivLevel:
		errs = append(errs, fmt.Errorf("%s.crvm_cap_amount: equivalent_level_renewal (Menge's equivalent level renewal amount, RAIA XXXV) is for bands wholly before the SNFL §5-c operative date and is not implemented; AG XVII's renewal_nine_year_average is the amount after it", key))
	}
	o.negAllowance = choice("negative_allowance", false, "zero", "literal")
	o.tableAge = choice("table_age_basis", true, "alb", "anb")
	o.policyAge = choice("policy_age_basis", true, "alb", "anb")
	errs = append(errs, o.parseAdjust(key, product, opts)...)
	errs = append(errs, o.parseTiming(key, opts)...)
	errs = append(errs, o.parseXXX(key, product, opts)...)
	errs = append(errs, o.parseAG38(key, product, opts, allowAG38MethodII)...)
	errs = append(errs, o.parseVM20NPR(key, product, opts)...) // us_stat_vm20_npr.go
	return o, errs
}

// checkDates refuses negative_allowance: literal on a band whose issue dates
// reach 1987-01-01 (AG XXI ¶1).
func (o *usStatLifeOptions) checkDates(key string, d issueDates) error {
	if o.negAllowance == "literal" && !d.to.Before(agXXIDate) {
		return fmt.Errorf("%s.negative_allowance: literal applies a negative excess of (A) over (B), which AG XXI ¶1 takes as zero for policies issued on or after 1987-01-01; the band's issue dates reach %s", key, d.to.Format(yamlx.DateLayout))
	}
	return nil
}

// zeroNegative reports whether a negative allowance is taken as zero for a
// policy issued on issue.
func (o *usStatLifeOptions) zeroNegative(issue time.Time) bool {
	switch o.negAllowance {
	case "zero":
		return true
	case "literal":
		return false
	}
	return !issue.Before(agXXIDate)
}

// usStatLife is the net premium (CRVM or net level) method of the life
// products.
type usStatLife struct{}

// lifeValues are one policy's annual values on its valuation basis.
type lifeValues struct {
	n      int       // policy years valued
	single bool      // no premium after year 1: the reserve is the NSP
	level  bool      // a level premium schedule (valued on 1 a year)
	pvfb   []float64 // PVFB_t, t = 0..n
	w      []float64 // premium weight of policy year y (index y, 1..n)
	g      []float64 // gross premium of policy year y (index y, 1..n)
	// yearFactor[y] is the survival and discount through policy year y (its
	// months' (1 − q) v), index y, 1..n.
	yearFactor []float64
	dbStart    []float64 // the death benefit at the start of policy year y
	P          float64   // net level premium per unit weight (PVFB_0 / W_0)
	A, B       float64   // CRVM (A) and (B); c is (A)'s uniform percentage
	c          float64
	cap        float64 // the 19-pay cap on the cap amount
	capAmt     float64 // AG XVII's renewal nine-year average
	allow      float64 // the expense allowance applied
	kappa      float64 // net premium per unit weight (β level, k non-level)
	formulaV   []float64
	V          []float64 // terminal reserves, t = 0..n, held at 0
	// netYear, when set, is each year's valuation net premium in place of
	// κ w_y (deficiency_net_premium: tabular_cost, us_stat_life_adjust.go).
	netYear []float64
	// D is the deficiency reserve at each anniversary (nil without
	// deficiency: svl); ending and recalc are the 1985 test's assumed
	// ending date and recomputed reserves (0 and nil when it does not
	// apply).
	D      []float64
	ending int
	recalc []float64
}

// policyValues gives the reserve per policy at the end of policy months
// 0..last.
func (l usStatLife) policyValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment) ([]float64, error) {
	v, _, err := l.adjustedValues(mp, pb, last, end, nil)
	return v, err
}

// adjustedValues gives the reserve per policy at the end of policy months
// 0..last, the deficiency reserve included, and the deficiency reserve (nil
// without deficiency: svl); cv is the line's cash values from issue, for
// the 1985 test (nil: none to read).
func (l usStatLife) adjustedValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (reserve, deficiency []float64, err error) {
	me, err := l.monthEndValues(mp, pb, last, end, cv)
	return me.reserve, me.deficiency, err
}

// monthEndValues gives the reserve per policy (the deficiency reserve
// included), the deficiency reserve and the deferred premium asset at the
// end of policy months 0..last under the band's timing convention
// (us_stat_timing.go), on the annual values with the band's adjustments
// (us_stat_life_adjust.go); cv is the line's cash values from issue.
func (usStatLife) monthEndValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (lifeMonthEnd, error) {
	if o := pb.band.life; o != nil && o.xxx.appliesTo(mp) {
		return xxxMonthEnd(mp, pb, last, end, cv) // Model 830 (us_stat_xxx.go)
	}
	if mp.Traditional.PLTToAge > 0 {
		return lifeMonthEnd{}, errPLTPreXXX
	}
	me, _, _, err := lifeMonthEndWith(mp, pb, last, end, cv)
	return me, err
}

// lifeMonthEndWith is the net premium method's values at the end of policy
// months 0..last (no Model 830) under the band's timing convention, and the
// annual valuation they are on.
func lifeMonthEndWith(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, end *assumptions.PolicyEndowment, cv issueCVs) (lifeMonthEnd, *lifeValues, *stream, error) {
	lv, st, err := lifeValuationWith(mp, pb, end, cv)
	if err != nil {
		return lifeMonthEnd{}, nil, nil, err
	}
	if lv.heldAtZero() {
		pb.zeros.add(mp)
	}
	me := pb.band.life.tm.monthEnd(mp, lv, st, last, pb.valuationRate)
	me.pua, err = parNetSinglePremium(mp, pb, last, end)
	return me, lv, st, err
}

// heldAtZero reports whether a terminal reserve came out negative and is
// held at 0 (beyond rounding: below −1e-9 of the PV of benefits at issue).
func (lv *lifeValues) heldAtZero() bool {
	tol := 1e-9 * max(1, lv.pvfb[0])
	for _, v := range lv.formulaV {
		if v < -tol {
			return true
		}
	}
	return false
}

// zeroFloorTally counts a line's model points and policies whose net
// premium reserve came out negative at some duration and is held at 0, for
// one run-log line (Basis.RecordNotes; the review's N‑2).
type zeroFloorTally struct {
	mu       sync.Mutex
	points   int
	policies float64
}

func (z *zeroFloorTally) add(mp *projection.ModelPoint) {
	if z == nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	z.points++
	z.policies += mp.PolicyCount
}

func (z *zeroFloorTally) reset() {
	if z == nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	z.points, z.policies = 0, 0
}

func (z *zeroFloorTally) lines() []string {
	if z == nil {
		return nil
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.points == 0 {
		return nil
	}
	return []string{fmt.Sprintf("us_stat: %d model points (%.2f policies) have a net premium reserve that came out negative at some duration; it is held at 0 there", z.points, z.policies)}
}

// monthlyValues reports annual values V (t = 0..n, at the anniversaries)
// at the end of policy months 0..last: V_t at month 12t, interpolated
// linearly between anniversaries (timing: terminal_interpolated), V_n at
// the end of the stream; after it 0, or the face where the table ends and
// face is set (a death is certain there).
func monthlyValues(mp *projection.ModelPoint, st *stream, V []float64, last int, face bool) []float64 {
	out := make([]float64, last+1)
	K, n := st.K, len(V)-1
	for m := range out {
		switch {
		case m < K:
			t := m / 12
			next := min(12*(t+1), K)
			f := float64(m-12*t) / float64(next-12*t)
			out[m] = V[t] + f*(V[t+1]-V[t])
		case m == K:
			out[m] = V[n]
		case face && st.tableEnd:
			out[m] = st.faceAt(mp, m)
		}
	}
	return out
}

// creditValuation is the policy's benefit stream and annual values on its
// band's table and valuation rate, which the YRT reserve credit reads
// (yrtCreditPerUnit, us_stat_yrt_credit.go; OT2a): a one year term reserve
// needs no net premium method nor the band's adjustments.
func (usStatLife) creditValuation(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*lifeValues, *stream, error) {
	if mp.Traditional.PLTToAge > 0 {
		mpX := *mp
		setGuaranteedTermEnd(&mpX)
		mp = &mpX
	}
	st, _, err := lifeStream(mp, pb, end)
	if err != nil {
		return nil, nil, err
	}
	return annualValues(mp, st), st, nil
}

// lifeValuation works out a policy's annual values on its valuation basis.
func lifeValuation(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*lifeValues, *stream, error) {
	return lifeValuationWith(mp, pb, end, nil)
}

// lifeValuationWith is lifeValuation with the band's annual adjustments
// (us_stat_life_adjust.go) on the line's cash values from issue cv.
func lifeValuationWith(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment, cv issueCVs) (*lifeValues, *stream, error) {
	o := pb.band.life
	st, tbl, err := lifeStream(mp, pb, end)
	if err != nil {
		return nil, nil, err
	}
	// The net premiums are the issue date's, on the premium schedule; the
	// benefits valued from the valuation date on read the record's premiums
	// paid (lifeStream).
	issue := st
	if st.history {
		if issue, _, err = lifeScheduledStream(mp, pb, end); err != nil {
			return nil, nil, err
		}
	}
	lv := annualValues(mp, issue)
	if !lv.single {
		switch o.method {
		case methodNetLevel:
			lv.kappa = lv.P
		default:
			lv.crvm(mp, issue, tbl, o)
		}
	}
	if issue != st {
		lv.pvfb = annualValues(mp, st).pvfb
	}
	if lv.single {
		lv.V = append(lv.V[:0], lv.pvfb...)
		lv.formulaV = lv.V
	} else {
		lv.reserves()
	}
	if st.tableEnd && lv.n > 0 {
		lv.V[lv.n] = st.faceAt(mp, st.K) // nobody survives the table: a death is certain at its end
	}
	if err := lv.adjust(mp, st, o, cv); err != nil {
		return nil, nil, err
	}
	return lv, st, nil
}

// lifeStream builds a policy's guaranteed benefit stream on its band's
// table (converted to the policies' age basis) and valuation rate, with the
// immediate claims scaling and an endowment line's maturity benefit, and
// returns the table block it read. From the valuation month on its
// benefits read the record's premiums paid where it gives them
// (premiums_paid: a return of premium, a limited death benefit's refund),
// as the projection pays them (paidHistory).
func lifeStream(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*stream, *assumptions.SelectUltimateTable, error) {
	return lifeStreamOn(mp, pb, end, true)
}

// lifeScheduledStream is lifeStream on the premium schedule from issue,
// whatever the record's premiums paid: the benefits the issue-date net
// premiums are calibrated to.
func lifeScheduledStream(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment) (*stream, *assumptions.SelectUltimateTable, error) {
	return lifeStreamOn(mp, pb, end, false)
}

// lifeStreamOn is lifeStream, its benefits on the record's premiums paid
// when history.
func lifeStreamOn(mp *projection.ModelPoint, pb *usStatPolicyBasis, end *assumptions.PolicyEndowment, history bool) (*stream, *assumptions.SelectUltimateTable, error) {
	o := pb.band.life
	if o == nil {
		return nil, nil, fmt.Errorf("band %s has no method options", pb.band.name)
	}
	tbl, err := o.tableFor(pb.band.table, pb.band.tableKey, mp.TableKey())
	if err != nil {
		return nil, nil, err
	}
	b := &band{table: tbl, tableKey: pb.band.tableKey, rate: pb.valuationRate}
	st, err := buildStreamWithFace(mp, b, 0, false, o.timing, true, history)
	if err != nil {
		return nil, nil, err
	}
	o.tm.scaleDeaths(st, pb.valuationRate) // immediate_claims half_year, i_over_delta (us_stat_timing.go)
	if end != nil {
		if end.PaysSurvival() || end.Reduced {
			return nil, nil, errors.New("us_stat does not value an endowment's survival benefits (or face_after_survival_benefit: reduced) yet")
		}
		if cm := mp.CoverageMonths(); cm > 0 && cm == st.K {
			st.endow = end.MaturityPct * st.face[st.K-1]
		}
		if end.NoDeathBenefit {
			clear(st.db)
		}
	}
	return st, tbl, nil
}

// annualValues builds PVFB_t at each anniversary from the monthly stream
// (deaths at the stream's timing), the premium weights and P.
func annualValues(mp *projection.ModelPoint, st *stream) *lifeValues {
	K := st.K
	n := (K + 11) / 12
	lv := &lifeValues{n: n, pvfb: make([]float64, n+1), w: make([]float64, n+2), yearFactor: make([]float64, n+1), dbStart: make([]float64, n+1)}
	for y := 1; y <= n; y++ {
		f := 1.0
		for k := 12 * (y - 1); k < min(12*y, K); k++ {
			f *= (1 - st.q[k]) * st.v
		}
		lv.yearFactor[y] = f
		lv.dbStart[y] = st.db[12*(y-1)]
	}
	// Backward recursion: pvb at month k is the PV at k of benefits from k.
	pvb := st.endow + st.ropEndow
	lv.pvfb[n] = pvb
	for k := K - 1; k >= 0; k-- {
		pvb = st.q[k]*st.db[k]*st.vDeath[k%12] + (1-st.q[k])*st.v*pvb
		if k%12 == 0 {
			lv.pvfb[k/12] = pvb
		}
	}
	// Annual gross premiums and the premium-paying years.
	g := make([]float64, n+1)
	paying := make([]bool, n+1)
	for k := 0; k < K; k++ {
		if mp.PremiumDue(k) {
			y := k/12 + 1
			paying[y] = true
			g[y] += mp.PremiumAt(k, 0)
		}
	}
	lv.setPremiums(g, paying)
	return lv
}

// setPremiums sets the gross premiums g and the premium weights by policy
// year (index y, 1..n; paying marks the premium-paying years): 1 a year
// for a level schedule, G_y otherwise; whether the policy is single
// premium; and P.
func (lv *lifeValues) setPremiums(g []float64, paying []bool) {
	n := lv.n
	lv.g = g
	lv.level = true
	first := -1.0
	for y := 1; y <= n; y++ {
		if !paying[y] {
			continue
		}
		if first < 0 {
			first = g[y]
		} else if g[y] != first {
			lv.level = false
		}
	}
	for y := 1; y <= n; y++ {
		switch {
		case !paying[y]:
		case lv.level:
			lv.w[y] = 1
		default:
			lv.w[y] = g[y]
		}
	}
	W0, w1 := lv.pvWeights(0), lv.w[1]
	lv.single = W0 <= 0 || W0-w1 <= 0
	if !lv.single {
		lv.P = lv.pvfb[0] / W0
	}
}

// pvWeights is the PV at duration t, per survivor, of the premium weights
// of the policy years after t.
func (lv *lifeValues) pvWeights(t int) float64 {
	pv := 0.0
	for y := lv.n; y > t; y-- {
		pv = lv.w[y] + lv.yearFactor[y]*pv
	}
	return pv
}

// crvm sets (A), (B), the cap, the allowance and κ.
func (lv *lifeValues) crvm(mp *projection.ModelPoint, st *stream, tbl *assumptions.SelectUltimateTable, o *usStatLifeOptions) {
	// (B): the PV at issue of year 1's death benefits.
	surv, disc := 1.0, 1.0
	for k := 0; k < min(12, st.K); k++ {
		lv.B += surv * st.q[k] * st.db[k] * disc * st.vDeath[k%12]
		surv *= 1 - st.q[k]
		disc *= st.v
	}
	lv.crvmAllowance(nineteenPayWL(mp.IssueAge+1, tbl, st), o.zeroNegative(mp.IssueDate))
}

// crvmAllowance sets (A), the cap on AG XVII's amount (the 19-pay whole
// life premium per unit cap19 × the mean death benefit of years 2..10),
// the allowance (negative taken as 0 when zeroNeg) and κ, (B) set.
func (lv *lifeValues) crvmAllowance(cap19 float64, zeroNeg bool) {
	W0 := lv.pvWeights(0)
	lv.c = (lv.pvfb[0] - lv.B) / (W0 - lv.w[1])
	lv.A = lv.c * lv.w[2]
	// AG XVII: the mean death benefit at the start of policy years 2..10
	// (those of cover).
	years := 0
	for y := 2; y <= min(10, lv.n); y++ {
		lv.capAmt += lv.dbStart[y]
		years++
	}
	if years > 0 {
		lv.capAmt /= float64(years)
	}
	lv.cap = lv.capAmt * cap19
	lv.allow = math.Min(lv.A, lv.cap) - lv.B
	if lv.allow < 0 && zeroNeg {
		lv.allow = 0
	}
	lv.kappa = (lv.pvfb[0] + lv.allow) / W0
}

// nineteenPayWL is the 19-pay whole life net premium per unit at age x,
// read as a new issue at x on the table, to its end, at the stream's
// interest and death benefit timing (premiums on the first 19
// anniversaries). +Inf when x is past the table.
func nineteenPayWL(x int, tbl *assumptions.SelectUltimateTable, st *stream) float64 {
	if x > tbl.LastAge() {
		return math.Inf(1)
	}
	K := (tbl.LastAge() + 1 - x) * 12
	A, ann, surv, disc := 0.0, 0.0, 1.0, 1.0
	for k := 0; k < K; k++ {
		if k%12 == 0 && k < 19*12 {
			ann += surv * disc
		}
		q := uddQ(tbl.Qx(x, k/12+1), k%12)
		A += surv * q * disc * st.vDeath[k%12]
		surv *= 1 - q
		disc *= st.v
	}
	return A / ann
}

// dbAtYearStart is the death benefit at the start of policy year y.
func (lv *lifeValues) dbAtYearStart(y int) float64 { return lv.dbStart[y] }

// net is the net premium of policy year y.
func (lv *lifeValues) net(y int) float64 {
	if lv.netYear != nil {
		return lv.netYear[y]
	}
	p := lv.kappa * lv.w[y]
	if y == 1 {
		p -= lv.allow
	}
	return p
}

// reserves sets V_t = PVFB_t − PV at t of the net premiums after t, held at
// 0 where negative.
func (lv *lifeValues) reserves() {
	lv.formulaV = make([]float64, lv.n+1)
	lv.V = make([]float64, lv.n+1)
	// pvn at t, backward: pvn_t = net_{t+1} + (year t+1's p v) pvn_{t+1}.
	pvn := 0.0
	for t := lv.n - 1; t >= 0; t-- {
		pvn = lv.net(t+1) + lv.yearFactor[t+1]*pvn
		lv.formulaV[t] = lv.pvfb[t] - pvn
	}
	lv.formulaV[lv.n] = lv.pvfb[lv.n]
	for t, v := range lv.formulaV {
		lv.V[t] = math.Max(0, v)
	}
}

// label names the method and band: "US statutory CRVM (band A)".
func (usStatLife) label(pb *usStatPolicyBasis) string {
	m := "CRVM"
	if pb.band.life != nil && pb.band.life.method == methodNetLevel {
		m = "net level"
	}
	return "US statutory " + m + " (band " + pb.band.name + ")"
}

// tableFor is the policy's block of the band's table, converted to the
// policies' age basis when the band's bases differ.
//
// input is the key of the input naming the table, for a keyed table's
// error.
func (o *usStatLifeOptions) tableFor(t *assumptions.SelectUltimateTable, input string, k assumptions.TableKey) (*assumptions.SelectUltimateTable, error) {
	blk, err := t.For(input, k)
	if err != nil || o.converted == nil {
		return blk, err
	}
	return o.converted[blk], nil
}

// convert converts each block of the band's table to the policies' age
// basis when table_age_basis and policy_age_basis differ
// (assumptions.ConvertAgeBasis), and returns the run-log note saying so. A
// select table is refused: the conversion is by attained age.
func (o *usStatLifeOptions) convert(t *assumptions.SelectUltimateTable, path string) (string, error) {
	from, to := assumptions.AgeBasis(o.tableAge), assumptions.AgeBasis(o.policyAge)
	if from == "" || to == "" || from == to {
		return "", nil
	}
	o.converted = map[*assumptions.SelectUltimateTable]*assumptions.SelectUltimateTable{}
	for _, blk := range t.Blocks() {
		if blk.SelectPeriod > 0 {
			return "", fmt.Errorf("table_age_basis %s differs from policy_age_basis %s, but %s is a select table: the age-basis conversion is for ultimate tables (give a table on the policies' basis)", from, to, path)
		}
		q := make([]float64, blk.LastAge()-blk.MinIssueAge+1)
		for i := range q {
			q[i] = blk.Qx(blk.MinIssueAge+i, 1)
		}
		conv, _ := assumptions.ConvertAgeBasis(q, from, to)
		var b strings.Builder
		b.WriteString("attained_age,rate\n")
		for i, x := range conv {
			fmt.Fprintf(&b, "%d,%s\n", blk.MinIssueAge+i, strconv.FormatFloat(x, 'g', -1, 64))
		}
		ct, err := assumptions.ReadSelectUltimateCSV(blk.Name+" ("+string(to)+")", strings.NewReader(b.String()))
		if err != nil {
			return "", fmt.Errorf("converting %s to %s: %w", path, to, err)
		}
		o.converted[blk] = ct
	}
	how := "by averaging adjacent ages (ALB to ANB)"
	if from == assumptions.ANB {
		how = "by the VM-22 ASPA form (ANB to ALB)"
	}
	return fmt.Sprintf("table %s is %s and the policies' ages %s: its rates are converted %s (assumptions.ConvertAgeBasis; an approximation)",
		filepath.Base(path), strings.ToUpper(string(from)), strings.ToUpper(string(to)), how), nil
}
