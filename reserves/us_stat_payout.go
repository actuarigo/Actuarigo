// =============================================================================
// PRODUCT:            spia: payout annuities, immediate and deferred income
//
//	(DIA): certain, life, certain and life, temporary, joint
//	and survivor, cash and installment refunds, COLA,
//	deferral with or without return of premium.
//
// VALUATION BASIS:    PV of guaranteed payments: the present value of the
//
//	future guaranteed payments, certain payments at interest
//	only and life-contingent payments at interest and
//	valuation mortality, on the contract's own schedule
//	(projection/annuityschedule.go), plus the refunds and the
//	deferral death benefit on death.
//
// REGULATORY REGIME:  US statutory: SVL annuity rate (pre-2018), VM-V (2018+);
//
//	2012 IAR / Annuity 2000 / 1983a by band; unvetted
//
// CONFIG:             a us_stat valuation-basis file's spia bands
//
//	(us_stat_basis.go), with the payout options below.
//
// STATUS:             First draft for actuarial review — see "Simplifications".
// =============================================================================
//
// Band options (options: on a spia band of the valuation-basis file):
//
//	mortality_improvement: {scale: <path>, base_year: 2012}
//	                     generational valuation mortality: the band's table
//	                     improved by the scale from base_year, rounded to 3
//	                     decimals per 1,000 half up (the 2012 IAR rule,
//	                     assumptions.GenerationalValuation), read on the
//	                     cohort's diagonal from the issue year
//	                     (GenTable.Diagonal). Absent: the static table.
//	fractional_ages:     udd | constant_force: the survival within a policy
//	                     year. Required when life-contingent payments are
//	                     more frequent than annual; absent with annual
//	                     payments (or certain-only ones), the month-ends
//	                     between anniversaries take udd (the values at the
//	                     anniversaries do not depend on it).
//	death_benefit_timing: end_of_policy_year (the default and only value):
//	                     refunds and the deferral death benefit are paid at
//	                     the end of the policy year of death.
//	ag9b_rate_year:      issue (default) | premium_received | payments_start:
//	                     the calendar year (and the VM-V quarter) whose rate
//	                     the contract takes (AG IX-B ¶3).
//	ag9_partial_first_year, ag9_year_basis, ix_c_qualifying_table: the AG IX
//	                     options, with the band rates deferred_valuation_rate
//	                     and ix_c_rate (us_stat_ag9.go).
//	ag9b_method, ag9b_block_mortality, ag9b_graded_cohort: the AG IX-B
//	                     rate methods (us_stat_ag9b.go).
//
// The valuation rate (valuation_rate: on the band) is one of:
//
//	{fixed: 0.045}
//	{table: <rate_tables name>}       the cell of the rate year and the
//	                                  guarantee-duration band of the years
//	                                  from issue to the first payment
//	{formula: spia_080, series: <path>, column: <name>, tie: half_up}
//	                                  3% + 0.80 × (R − 3%), nearest 0.25%
//	                                  (SPIARate), R the series' 12-month
//	                                  average for the rate year (pre-2018)
//	{formula: vmv, rates: <path>, jumbo_threshold: <amount>}
//	                                  the VM-V non-jumbo rate of the rate
//	                                  year's quarter for the contract's
//	                                  bucket (VMVBucket): a CSV
//	                                  quarter,bucket_a,...,bucket_d with
//	                                  quarters as 2018Q1 (2018+)
//
// Sources (NAIC Actuarial Guidelines, AP&P Manual Appendix C, March 2026;
// cited by section and paraphrased, never copied):
//   - AG IX-B ¶3: when payments begin under a SPIA, a supplementary contract
//     or a deferred annuity, the valuation rate may be the one for the
//     calendar year in which the contract was issued, the consideration was
//     received, or payments begin, used consistently (ag9b_rate_year, one
//     value per band).
//   - AG IX-B ¶2: for deferred payments without cash settlement options, the
//     reserve is the present value of the income on the valuation table at
//     the issue-year valuation rate for a guarantee duration equal to the
//     years from issue to the first payment. This is the DIA reading below
//     (the deferral is valued on the same basis), and 3c's
//     deferred_valuation_rate rule.
//
// The reserve. For a contract in each state (both lives alive, primary
// only, secondary only, the certain-only group, the installment refund
// group: the projection's states, projection/annuity.go), the value at the
// start of policy month m (time m/12 from the effective issue date) is the
// present value of the payments due in months m and later and of the death
// benefits on deaths from month m on, by a backward recursion over the
// months: a payment due in month m is paid at its start to the contracts in
// force then, before the month's deaths; the lives die independently, at
// monthly rates from their annual valuation rates; a death that ends the
// life-contingent payments moves the contract to the certain-only group
// (certain payments ahead), the refund group (installment refund payments
// ahead), pays a cash refund (premium less payments made, if positive) or,
// in the deferral with return_of_premium, the premium accumulated at
// rop_interest to mid-month of death (the projection's amount); the
// projection's rules, in the same order. The reserve at the end of
// projection month t is Σ over the states of the contracts in that state at
// the end of the month (the start of the next) × the state's value at the
// start of the next policy month, so a payment due on the 1st of a month is
// in the reserve at the end of the month before it ("just after" the
// payments of the month: an annuity-due reserve before a payment is the
// month-end value of the prior month).
//
// Simplifications to review:
//   - Valuation mortality is annual (the band's table, generational on the
//     cohort's diagonal when mortality_improvement is set: policy year t at
//     attained age issue age + t in calendar year issue year + t); months
//     within a policy year by fractional_ages (udd or constant force; udd
//     when absent with annual payments). The table's age basis is not read:
//     the issue age is used as given.
//   - Joint lives are independent, each on its own sex's table.
//   - DIA: the deferral is valued on the same basis as the payout (AG IX-B
//     ¶2's reading): the PV of the deferred payments, plus the deferral death
//     benefit (return of premium, accumulated at rop_interest to mid-month
//     of death) when the record has one. No cash surrender value is valued.
//   - Refunds and the deferral death benefit are paid at the end of the
//     policy year of death (death_benefit_timing: end_of_policy_year);
//     the projection pays them in the month of death.
//   - The rate is locked at the ag9b_rate_year for the life of the contract.
//     premium_received takes the date the consideration was received, which
//     no in-force field records: the issue date stands for it, and the run
//     log says so once per line.
//   - A {table} rate is read at the guarantee-duration band (le10, 10to20,
//     gt20, the life bands of the rate table) of the whole years from issue
//     to the first payment, rounded up (AG IX-B ¶2 for a DIA; an immediate
//     annuity is le10).
//   - VM-V: the bucket's readings are VMVBucket's defaults (us_stat_rates.go):
//     the reference period to the earlier of the last payment of the certain
//     or installment refund period and the first life-contingent payment
//     (the first payment when there is neither), rounded half up to years;
//     the initial age is the issue age, a joint life's the younger; a cash
//     refund and a return of premium are death benefits. Jumbo contracts
//     (premium at or above jumbo_threshold) are refused: their daily rate is
//     not an input yet (the product backlog).
//   - A joint annuity with a refund and a reduced survivor payment (the
//     projection follows it by cohort) is refused: the refund depends on
//     the cohort's payments made, which the reserve does not follow yet.
//   - The contracts in force in each state at the end of the last projection
//     month are the projection's start-of-month states moved by its own
//     monthly rates and expiries, as the projection moves them.
package reserves

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ag9bRateYear is the calendar year whose valuation rate a payout contract
// takes (AG IX-B ¶3).
type ag9bRateYear string

const (
	rateYearIssue           ag9bRateYear = "issue"
	rateYearPremiumReceived ag9bRateYear = "premium_received"
	rateYearPaymentsStart   ag9bRateYear = "payments_start"
)

// Payout rate formulas.
const (
	formulaSPIA080 = "spia_080"
	formulaVMV     = "vmv"
)

// payoutBand is a spia band's payout options.
type payoutBand struct {
	gen        *assumptions.GenTable // nil: the static table
	fractional assumptions.MonthlyMethod
	rateYear   ag9bRateYear
	ag9        ag9Options  // the AG IX options (us_stat_ag9.go)
	ag9b       ag9bOptions // the AG IX-B options (us_stat_ag9b.go)
	scaleFile  string      // the improvement scale's path ("" when static), for the run's inputs
}

// payoutOptionKeys are the options a spia band takes.
var payoutOptionKeys = []string{"ag9_partial_first_year", "ag9_year_basis", "ag9b_block_mortality", "ag9b_graded_cohort", "ag9b_method", "ag9b_rate_year", "death_benefit_timing", "fractional_ages", "ix_c_qualifying_table", "mortality_improvement"}

// parsePayoutOptions reads a spia band's options (k names a band key).
func parsePayoutOptions(k func(string) string, cfgPath string, opts map[string]any, table *assumptions.SelectUltimateTable) (*payoutBand, []error) {
	var errs []error
	pb := &payoutBand{rateYear: rateYearIssue}
	str := func(key string) (string, bool) {
		v, ok := opts[key]
		if !ok {
			return "", false
		}
		s, isStr := v.(string)
		if !isStr {
			errs = append(errs, fmt.Errorf("%s.%s: %v is not one of the values listed", k("options"), key, v))
			return "", false
		}
		return s, true
	}
	for _, key := range sortedNames(opts) {
		known := false
		for _, o := range payoutOptionKeys {
			known = known || o == key
		}
		if !known {
			errs = append(errs, fmt.Errorf("%s: unknown key %q (a spia band takes %s)", k("options"), key, strings.Join(payoutOptionKeys, ", ")))
		}
	}
	if s, ok := str("ag9b_rate_year"); ok {
		v, err := yamlx.Choice(k("options.ag9b_rate_year"), s, string(rateYearIssue), string(rateYearPremiumReceived), string(rateYearPaymentsStart))
		if err != nil {
			errs = append(errs, err)
		}
		pb.rateYear = ag9bRateYear(v)
	}
	if s, ok := str("death_benefit_timing"); ok {
		if _, err := yamlx.Choice(k("options.death_benefit_timing"), s, "end_of_policy_year"); err != nil {
			errs = append(errs, err)
		}
	}
	if s, ok := str("fractional_ages"); ok {
		switch s {
		case "udd":
			pb.fractional = assumptions.UDD
		case "constant_force":
			pb.fractional = assumptions.Exponential
		default:
			errs = append(errs, yamlx.ChoiceError(k("options.fractional_ages"), s, "udd", "constant_force"))
		}
	}
	var aerrs []error
	pb.ag9, aerrs = parseAG9Options(k, str)
	errs = append(errs, aerrs...)
	pb.ag9b, aerrs = parseAG9BOptions(k, str)
	errs = append(errs, aerrs...)
	if v, ok := opts["mortality_improvement"]; ok {
		gen, err := parseImprovement(k("options.mortality_improvement"), k("mortality"), cfgPath, v, table)
		if err != nil {
			errs = append(errs, err)
		}
		pb.gen = gen
		if m, ok := v.(map[string]any); ok {
			if s, ok := m["scale"].(string); ok && s != "" {
				pb.scaleFile = yamlx.Rel(cfgPath, s)
			}
		}
	}
	return pb, errs
}

// parseImprovement reads mortality_improvement: {scale: <path>, base_year:
// <year>} and builds the generational table.
//
// tableKey is the input naming table, for a keyed table's error.
func parseImprovement(key, tableKey, cfgPath string, v any, table *assumptions.SelectUltimateTable) (*assumptions.GenTable, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: give {scale: <path>, base_year: <year>}", key)
	}
	var errs []error
	for _, name := range sortedNames(m) {
		if name != "scale" && name != "base_year" {
			errs = append(errs, fmt.Errorf("%s: unknown key %q (scale, base_year)", key, name))
		}
	}
	scale, okScale := m["scale"].(string)
	if !okScale || scale == "" {
		errs = append(errs, yamlx.Missing(key+".scale", "the improvement scale CSV, relative to this file"))
	}
	base, okYear := wholeNumber(m["base_year"])
	if !okYear {
		errs = append(errs, yamlx.Missing(key+".base_year", "the year of the base table (2012 for the 2012 IAM)"))
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	s, err := assumptions.LoadImprovementScaleCSV(yamlx.Rel(cfgPath, scale))
	if err != nil {
		return nil, fmt.Errorf("%s.scale: %w", key, err)
	}
	g, err := assumptions.GenerationalValuation(table, s, base, assumptions.RoundPer1000HalfUp)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", key, err)
	}
	g.Key = tableKey
	return g, nil
}

// wholeNumber reads a YAML whole number decoded into any.
func wholeNumber(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case uint64:
		return int(n), n < 1<<31
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1<<31 {
			return int(n), true
		}
	}
	return 0, false
}

// parsePayoutRate reads a spia band's valuation rate: fixed, table, or a
// formula (spia_080, vmv).
func parsePayoutRate(key, cfgPath string, s *rateSpec, rates rateSources) (usStatRate, error) {
	if s.Seed != nil || s.Floor != nil {
		return usStatRate{}, fmt.Errorf("%s: seed and floor are for a life band's formula (life_svl, life_nf_125)", key)
	}
	if s.Formula == nil {
		if s.Series != nil || s.Column != nil || s.Tie != nil || s.Rates != nil || s.JumboThreshold != nil {
			return usStatRate{}, fmt.Errorf("%s: series, column, tie, rates and jumbo_threshold go with a formula", key)
		}
		return parseRate(key, s, rates, cfgPath)
	}
	if s.Fixed != nil || s.Table != nil {
		return usStatRate{}, fmt.Errorf("%s: give one of fixed, table and formula", key)
	}
	f, err := yamlx.Choice(key+".formula", *s.Formula, formulaSPIA080, formulaVMV)
	if err != nil {
		return usStatRate{}, err
	}
	r := usStatRate{kind: rateSPIA080}
	if f == formulaVMV {
		r.kind = rateVMV
	}
	var errs []error
	only := func(name string, given bool) {
		if given {
			errs = append(errs, fmt.Errorf("%s.%s: formula %s takes no %s", key, name, f, name))
		}
	}
	switch f {
	case formulaSPIA080:
		only("rates", s.Rates != nil)
		only("jumbo_threshold", s.JumboThreshold != nil)
		if s.Series == nil || *s.Series == "" {
			errs = append(errs, yamlx.Missing(key+".series", "the reference series CSV (year,<column>,...), relative to this file"))
		}
		if s.Column == nil || *s.Column == "" {
			errs = append(errs, yamlx.Missing(key+".column", "the series' 12-month average column (moodys_12m)"))
		} else {
			r.column = *s.Column
		}
		r.tie = TieHalfUp
		if s.Tie != nil {
			if r.tie, err = ParseTieRule(*s.Tie); err != nil {
				errs = append(errs, fmt.Errorf("%s.tie: %w", key, err))
			}
		}
		if len(errs) == 0 {
			if r.series, err = LoadRateSeries(yamlx.Rel(cfgPath, *s.Series)); err != nil {
				errs = append(errs, fmt.Errorf("%s.series: %w", key, err))
			} else if r.series.Key != "year" {
				errs = append(errs, fmt.Errorf("%s.series: %s is keyed by %s, not year", key, r.series.Path, r.series.Key))
			} else if _, err := r.series.Value(r.series.Keys[0], r.column); err != nil {
				errs = append(errs, fmt.Errorf("%s.column: %w", key, err))
			}
		}
	case formulaVMV:
		only("series", s.Series != nil)
		only("column", s.Column != nil)
		only("tie", s.Tie != nil)
		if s.Rates == nil || *s.Rates == "" {
			errs = append(errs, yamlx.Missing(key+".rates", "the quarterly VM-V rates CSV (quarter,bucket_a,...,bucket_d), relative to this file"))
		}
		if s.JumboThreshold == nil {
			errs = append(errs, yamlx.Missing(key+".jumbo_threshold", "the single premium at and above which a contract is jumbo"))
		} else if *s.JumboThreshold <= 0 {
			errs = append(errs, fmt.Errorf("%s.jumbo_threshold = %v must be above 0", key, *s.JumboThreshold))
		} else {
			r.jumbo = *s.JumboThreshold
		}
		if len(errs) == 0 {
			if r.series, err = LoadRateSeries(yamlx.Rel(cfgPath, *s.Rates)); err != nil {
				errs = append(errs, fmt.Errorf("%s.rates: %w", key, err))
			} else if r.series.Key != "quarter" {
				errs = append(errs, fmt.Errorf("%s.rates: %s is keyed by %s, not quarter", key, r.series.Path, r.series.Key))
			}
		}
	}
	return r, errors.Join(errs...)
}

// usStatPayout is the statutory payout reserve (spia).
type usStatPayout struct{}

// usStatPayoutProduct reports whether product's statutory method is the
// payout reserve (its bands take the payout options and rate forms).
func usStatPayoutProduct(product string) bool {
	_, ok := usStatMethods[product].(usStatPayout)
	return ok
}

// payoutState indexes the contract states.
type payoutState int

const (
	stBoth payoutState = iota
	stPrimary
	stSecondary
	stCertain
	stRefund
	nStates
)

// payoutValues are a contract's values by state at the start of each policy
// month from issue (index m), 0 past the last cash flow.
type payoutValues struct {
	v     [nStates][]float64
	pay   [nStates][]float64 // the payment per contract in the state, in month m
	rate  float64
	sch   projection.PaymentSchedule
	rules payoutRules
	// The contract's AG IX classification and impairment (us_stat_ag9.go),
	// and how AG IX-B valued it (us_stat_ag9b.go; nil when not applied).
	ag9        ag9Result
	impairment impairment
	ag9b       *ag9bResult
}

// at is state s's value at the start of policy month m.
func (pv *payoutValues) at(s payoutState, m int) float64 {
	if m < 0 || m >= len(pv.v[s]) {
		return 0
	}
	return pv.v[s][m]
}

// after is state s's value at the start of policy month m just after the
// month's payment (the appendix's "just after a payment").
func (pv *payoutValues) after(s payoutState, m int) float64 {
	if m < 0 || m >= len(pv.v[s]) {
		return 0
	}
	return pv.v[s][m] - pv.pay[s][m]
}

// payoutRules are the projection's rules for a contract (annuity.go): the
// last months of each payment group, what a death ends in, and the
// survivor shares. With lump sums (projection/annuityschedule.go),
// lastCertain is the certain-only group's end (the later of the certain
// period's last payment, lastCertainPay, and the last guaranteed lump sum),
// lastLife the last life-contingent payment or lump sum, and last the
// contract's last payment or lump sum; without them lastCertain is
// lastCertainPay and last the form's last payment.
type payoutRules struct {
	lastCertain, lastRefund, last, lastLife, first int
	lastCertainPay                                 int
	rop, cash                                      bool
	pPays, sPays                                   bool
	fP, fS                                         float64
	premium, ropGrowth                             float64
	// part, when not nil, keeps only some of the payments (AG IX-B's
	// split method, us_stat_ag9b.go); nil keeps them all.
	part *payPart
}

// payPart is a part of a contract's payments: the periodic payments or
// not (each times scale[m] when scale is set: AG IX-B's split of a step-up,
// us_stat_ag9b.go), and the lump sums of the policy months lumps marks.
type payPart struct {
	periodic bool
	scale    []float64 // by policy month; nil: the whole payment
	lumps    []bool    // by policy month; nil: no lump sum
}

// mortality reports whether the lives die in month m: while a
// life-contingent payment or the deferral's return of premium is ahead.
func (r *payoutRules) mortality(m int) bool {
	return r.lastLife > m || (r.rop && r.first > m)
}

// endedTo is where a contract whose life-contingent payments end on a death
// in month m goes (stCertain, stRefund, or nStates for none), and the
// death benefit it is paid.
func (r *payoutRules) endedTo(m int, sch *projection.PaymentSchedule) (payoutState, float64) {
	switch {
	case r.rop && r.first > m:
		return nStates, r.premium * math.Pow(r.ropGrowth, (float64(m)+0.5)/12)
	case r.lastCertain > m:
		return stCertain, 0
	case r.lastRefund > m:
		return stRefund, 0
	case r.cash && r.lastLife > m:
		return nStates, math.Max(0, r.premium-(sch.PaidBefore[m]+sch.Amount[m]))
	}
	return nStates, 0
}

// payments fills the payment per contract in each state in month m.
func (r *payoutRules) payments(m int, sch *projection.PaymentSchedule, out *[nStates]float64) {
	*out = [nStates]float64{}
	r.periodic(m, sch, out)
	if r.part != nil && r.part.scale != nil {
		f := 0.0
		if m < len(r.part.scale) {
			f = r.part.scale[m]
		}
		for s := range out {
			out[s] *= f
		}
	}
	if sch.HasLumps() {
		r.lumps(m, sch, out)
	}
}

// periodic puts month m's payment in out.
func (r *payoutRules) periodic(m int, sch *projection.PaymentSchedule, out *[nStates]float64) {
	if m >= len(sch.Due) || !sch.Due[m] || (r.part != nil && !r.part.periodic) {
		return
	}
	a := sch.Amount[m]
	switch {
	case m <= r.lastCertainPay || m <= r.lastRefund:
		out[stBoth], out[stPrimary], out[stSecondary] = a, a, a
		if m <= r.lastCertainPay {
			out[stCertain] = a
		}
		if m <= r.lastRefund {
			out[stRefund] = a
			if m == r.lastRefund {
				out[stRefund] = sch.RefundRemainder
			}
		}
	case m <= r.last:
		out[stBoth], out[stPrimary], out[stSecondary] = a, r.fP*a, r.fS*a
	}
}

// lumps adds month m's lump sums to out: a guaranteed one to every state, a
// life-contingent one to the living (lump sums are for a single life,
// projection/annuity.go).
func (r *payoutRules) lumps(m int, sch *projection.PaymentSchedule, out *[nStates]float64) {
	if r.part != nil && (r.part.lumps == nil || m >= len(r.part.lumps) || !r.part.lumps[m]) {
		return
	}
	lc, ll := sch.Lump(m)
	out[stBoth] += lc + ll
	out[stPrimary] += lc + ll
	out[stSecondary] += lc + ll
	out[stCertain] += lc
}

// payoutContract is a record prepared for valuation: the record as the
// projection reads it (a refund with nothing left dropped), its rules and
// its schedule from issue.
func payoutContract(mp0 *projection.ModelPoint, months int) (projection.ModelPoint, payoutRules, projection.PaymentSchedule, error) {
	mp := *mp0
	a := &mp.Annuity
	if mp.RefundExhausted() {
		a.Refund, a.PaymentsToDate, a.PaymentsToDateGiven = projection.RefundNone, 0, false
	}
	if a.ReducedRefund() {
		return mp, payoutRules{}, projection.PaymentSchedule{}, fmt.Errorf("us_stat: a refund on a joint annuity whose survivor payment is reduced is not valued yet (the projection follows it by cohort)")
	}
	sch, err := mp.PaymentSchedule(0, months)
	if err != nil {
		return mp, payoutRules{}, sch, err
	}
	r := payoutRules{lastCertain: sch.CertainGroupEnd(), lastCertainPay: sch.LastCertainMonth(), lastRefund: sch.LastRefundMonth(), last: sch.End(),
		lastLife: sch.LifeEnd(a.Form), first: sch.FirstMonth, rop: a.DeferralDeathBenefit == projection.DeferralReturnOfPremium, cash: a.Refund == projection.RefundCash,
		premium: mp.AnnuityPremium(), ropGrowth: 1 + a.ROPInterest}
	r.fP, r.fS = a.SurvivorFactors()
	r.pPays, r.sPays = r.fP > 0, r.fS > 0
	return mp, r, sch, nil
}

// annualRates are a life's annual valuation rates by policy year from issue,
// ending with 1.
func (pb *payoutBand) annualRates(band *usStatBand, issueAge, issueYear int, key assumptions.TableKey) ([]float64, error) {
	if pb.gen != nil {
		return pb.gen.Diagonal(issueAge, issueYear, key)
	}
	t, err := band.table.For(band.tableKey, key)
	if err != nil {
		return nil, err
	}
	if issueAge < t.MinIssueAge || issueAge > t.LastAge() {
		return nil, fmt.Errorf("%s: issue age %d is outside the valuation table (ages %d to %d)", band.tableFile, issueAge, t.MinIssueAge, t.LastAge())
	}
	n := t.LastAttainableAge(issueAge) - issueAge + 1
	q := make([]float64, n)
	for i := range q {
		q[i] = t.Qx(issueAge, i+1)
	}
	q[n-1] = 1
	return q, nil
}

// monthly is month m's rate from the annual rates q (1 past their end).
func (pb *payoutBand) monthly(q []float64, m int) float64 {
	y := m / 12
	if y >= len(q) {
		return 1
	}
	if pb.fractional == assumptions.Exponential {
		return assumptions.Monthly(q[y])
	}
	return assumptions.UDDMonthly(q[y], m%12)
}

// valuePayout values a payout contract on its band: each state's value at
// the start of every policy month from issue.
func valuePayout(mp0 *projection.ModelPoint, band *usStatBand) (*payoutValues, error) {
	return valuePayoutWith(mp0, band, nil)
}

// valuePayoutWith is valuePayout with the line's best-estimate mortality
// (nil: none), which ix_c_qualifying_table pricing reads: the contract's
// rate by AG IX's immediate annuity test, its primary life's mortality
// with an impairment's constant extra death rate (us_stat_ag9.go).
func valuePayoutWith(mp0 *projection.ModelPoint, band *usStatBand, pricing *assumptions.Basis) (*payoutValues, error) {
	return valuePayoutBlocks(mp0, band, pricing, nil)
}

// valuePayoutBlocks is valuePayoutWith with the line's AG IX-B blocks
// (us_stat_ag9b.go; nil: none tested): a contract failing the immediate
// annuity test on a band with ag9b_method is valued by AG IX-B.
func valuePayoutBlocks(mp0 *projection.ModelPoint, band *usStatBand, pricing *assumptions.Basis, blocks *ag9bBlocks) (*payoutValues, error) {
	c, err := preparePayout(mp0, band)
	if err != nil {
		return nil, err
	}
	t, err := c.classify(band)
	if err != nil {
		return nil, err
	}
	var ag9b *ag9bResult
	if !t.immediate && band.payout.ag9b.method != "" {
		q1, imp, err := c.impaired(band, pricing)
		if err != nil {
			return nil, err
		}
		pv, res, err := c.valueAG9B(band, q1, c.q2, blocks)
		if err != nil {
			return nil, err
		}
		if pv != nil {
			pv.ag9, pv.impairment, pv.ag9b = t, imp, res
			return pv, nil
		}
		ag9b = res // not applied: as without AG IX-B
	}
	rate, err := c.contractRate(band, &t)
	if err != nil {
		return nil, err
	}
	q1, imp, err := c.impaired(band, pricing)
	if err != nil {
		return nil, err
	}
	pv := c.values(q1, c.q2, rate, nil)
	pv.ag9, pv.impairment, pv.ag9b = t, imp, ag9b
	return pv, nil
}

// payoutSetup is a payout contract prepared for valuation on its band: the
// lives' annual valuation rates, the months to value, and the record as the
// projection reads it with its rules and schedule.
type payoutSetup struct {
	pb     *payoutBand
	q1, q2 []float64 // q2 nil for a single life
	joint  bool
	months int
	mp     projection.ModelPoint
	rules  payoutRules
	sch    projection.PaymentSchedule
	full   *projection.PaymentSchedule // the schedule from issue (fullSchedule, us_stat_ag9b.go); nil until read
}

// preparePayout reads a payout contract's valuation rates, months and
// schedule on its band.
func preparePayout(mp0 *projection.ModelPoint, band *usStatBand) (*payoutSetup, error) {
	pb := band.payout
	key := mp0.TableKey()
	issueYear := mp0.IssueDate.Year()
	q1, err := pb.annualRates(band, mp0.IssueAge, issueYear, key)
	if err != nil {
		return nil, err
	}
	var q2 []float64
	a := &mp0.Annuity
	if a.Joint {
		sp := mp0.SecondPolicy()
		if q2, err = pb.annualRates(band, a.JointIssueAge, issueYear, sp.TableKey()); err != nil {
			return nil, fmt.Errorf("second life: %w", err)
		}
	}
	// Months to value: past the lives' tables, the certain period and an
	// installment refund.
	k := a.Frequency.MonthsBetweenPayments()
	first := k // the first payment month, at the latest
	if !a.FirstPaymentDate.IsZero() {
		first = max(k, projection.CompletedMonths(mp0.EffectiveIssueDate(), a.FirstPaymentDate)+1)
	}
	months := max(12*max(len(q1), len(q2)), first+12*a.CertainYears)
	if a.Refund == projection.RefundInstallment && a.Payment > 0 {
		months = max(months, first+int(math.Ceil(mp0.AnnuityPremium()/a.Payment))*k)
	}
	months = max(months, a.LastLumpMonth()+1) // past the last lump sum
	months += 12 + k
	if months > yamlx.MaxMonths {
		return nil, yamlx.OverLimit("valuation months", months, yamlx.MaxMonths, "the payout reserve values each month to the end of the valuation table, the certain period and the refunds")
	}
	if pb.fractional == "" && k < 12 && (a.Form != projection.AnnuityCertain || a.DeferralDeathBenefit == projection.DeferralReturnOfPremium) {
		return nil, fmt.Errorf("band %s: options.fractional_ages (udd or constant_force) is required for life-contingent payments more frequent than annual", band.name)
	}
	mp, r, sch, err := payoutContract(mp0, months)
	if err != nil {
		return nil, err
	}
	// The estimate above reads the first payment from the frequency or the
	// date and an installment refund as level payments. The schedule knows
	// the exact deferral and the refund's own amounts (COLA included): when
	// a guaranteed payment falls at or past the estimate, value to it.
	if need := payoutMonthsNeeded(&sch, k); need > months {
		if sch.LastRefundMonth() >= months { // the refund was not repaid in the window: look over the longest one
			if _, _, sch, err = payoutContract(mp0, yamlx.MaxMonths); err != nil {
				return nil, err
			}
			need = payoutMonthsNeeded(&sch, k)
			if sch.LastRefundMonth() >= yamlx.MaxMonths {
				return nil, yamlx.OverLimit("valuation months", need, yamlx.MaxMonths, "the installment refund does not return the premium within the longest horizon")
			}
		}
		if need > yamlx.MaxMonths {
			return nil, yamlx.OverLimit("valuation months", need, yamlx.MaxMonths, "the payout reserve values each month to the end of the valuation table, the certain period and the refunds")
		}
		months = need
		if mp, r, sch, err = payoutContract(mp0, months); err != nil {
			return nil, err
		}
	}
	return &payoutSetup{pb: pb, q1: q1, q2: q2, joint: a.Joint, months: months, mp: mp, rules: r, sch: sch}, nil
}

// payoutMonthsNeeded is the months to value for the guaranteed payments of
// schedule sch, k months apart: past the certain group's end, the last
// installment refund payment and the last lump sum, with the same margin as
// preparePayout's estimate.
func payoutMonthsNeeded(sch *projection.PaymentSchedule, k int) int {
	return max(sch.CertainGroupEnd(), sch.LastRefundMonth(), sch.LastLifeLumpMonth()) + 1 + 12 + k
}

// values is the backward recursion: each state's value at the start of
// every policy month from issue, with the lives' annual rates q1 and q2, at
// rate. into, when not nil, is reused (its slices overwritten).
func (c *payoutSetup) values(q1, q2 []float64, rate float64, into *payoutValues) *payoutValues {
	d := levelDiscount(rate)
	return c.valuesWith(q1, q2, &d, into)
}

// discount is the recursion's discounting: a month's discount factor and
// the discount from a month of death to the end of its policy year.
type discount struct {
	rate float64 // the rate reported (payoutValues.rate)
	vm   float64
	db   [13]float64 // by months to the end of the policy year
	// graded, when not nil, discounts by month instead (us_stat_ag9b.go).
	graded *gradedDiscount
}

// levelDiscount discounts at one annual effective rate.
func levelDiscount(rate float64) discount {
	d := discount{rate: rate, vm: math.Pow(1+rate, -1.0/12)}
	for i := range d.db {
		d.db[i] = math.Pow(1+rate, -float64(i)/12)
	}
	return d
}

// month is month m's discount factor and the discount from month m to the
// end of its policy year.
func (d *discount) month(m int) (vm, db float64) {
	if d.graded != nil {
		return d.graded.month(m)
	}
	return d.vm, d.db[12*(m/12+1)-m]
}

// valuesWith is values with discounting d.
func (c *payoutSetup) valuesWith(q1, q2 []float64, d *discount, into *payoutValues) *payoutValues {
	pb, r, sch, months := c.pb, c.rules, &c.sch, c.months
	pv := into
	if pv == nil {
		pv = &payoutValues{}
		for s := range pv.v {
			pv.v[s] = make([]float64, months+1)
			pv.pay[s] = make([]float64, months+1)
		}
	} else {
		for s := range pv.v {
			clear(pv.v[s])
			clear(pv.pay[s])
		}
	}
	pv.rate, pv.sch, pv.rules = d.rate, c.sch, r
	var pay [nStates]float64
	for m := months - 1; m >= 0; m-- {
		vm, dbDisc := d.month(m) // dbDisc: from the month of death to the end of its policy year
		r.payments(m, sch, &pay)
		next := func(s payoutState) float64 { return vm * pv.v[s][m+1] }
		for s := range pay {
			pv.pay[s][m] = pay[s]
		}
		if m <= r.lastCertain {
			pv.v[stCertain][m] = pay[stCertain] + next(stCertain)
		}
		if m <= r.lastRefund {
			pv.v[stRefund][m] = pay[stRefund] + next(stRefund)
		}
		if m > r.last {
			continue
		}
		if m == r.last {
			pv.v[stBoth][m], pv.v[stPrimary][m], pv.v[stSecondary][m] = pay[stBoth], pay[stPrimary], pay[stSecondary]
			continue
		}
		m1, m2 := 0.0, 0.0
		if r.mortality(m) {
			m1 = pb.monthly(q1, m)
			if c.joint {
				m2 = pb.monthly(q2, m)
			}
		}
		to, db := r.endedTo(m, sch)
		ended := db * dbDisc
		if to != nStates {
			ended += next(to)
		}
		pv.v[stPrimary][m] = pay[stPrimary] + m1*ended + (1-m1)*next(stPrimary)
		pv.v[stSecondary][m] = pay[stSecondary] + m2*ended + (1-m2)*next(stSecondary)
		toP, toS := ended, ended // a survivor paid nothing ends with the death
		if r.pPays {
			toP = next(stPrimary)
		}
		if r.sPays {
			toS = next(stSecondary)
		}
		pv.v[stBoth][m] = pay[stBoth] + m1*m2*ended + m2*(1-m1)*toP + m1*(1-m2)*toS + (1-m1)*(1-m2)*next(stBoth)
	}
	return pv
}

// startState is the state of the record's contracts at policy month dur, by
// its annuitant_status (the projection's reading, annuity.go).
func startState(mp *projection.ModelPoint, r *payoutRules, dur int) (payoutState, error) {
	a := &mp.Annuity
	status := a.Status
	if (status == projection.StatusSecondaryOnly && !r.sPays) || (status == projection.StatusPrimaryOnly && !r.pPays) {
		status = projection.StatusDeceased
	}
	switch status {
	case projection.StatusPrimaryOnly:
		return stPrimary, nil
	case projection.StatusSecondaryOnly:
		return stSecondary, nil
	case projection.StatusDeceased:
		switch {
		case r.lastCertain >= dur:
			return stCertain, nil
		case r.lastRefund >= dur:
			return stRefund, nil
		}
		return 0, fmt.Errorf("annuitant_status deceased, and no certain or installment refund payment is left")
	}
	if a.Joint {
		return stBoth, nil
	}
	return stPrimary, nil
}

// policyValues is the value per contract of the record's state at the
// valuation date, at the start of policy months 0..last (the state's own
// path, no state changes).
func (usStatPayout) policyValues(mp *projection.ModelPoint, pb *usStatPolicyBasis, last int, _ *assumptions.PolicyEndowment) ([]float64, error) {
	pv, err := valuePayoutBlocks(mp, pb.band, pb.pricing, pb.blocks)
	if err != nil {
		return nil, err
	}
	pb.tally.add(mp, pb.band.name, pv)
	s, err := startState(mp, &pv.rules, mp.DurationMonths)
	if err != nil {
		return nil, err
	}
	out := make([]float64, last+1)
	for m := range out {
		out[m] = pv.at(s, m)
	}
	return out, nil
}

// label names the method and band: "US statutory payout (band S)".
func (usStatPayout) label(pb *usStatPolicyBasis) string {
	return "US statutory payout (band " + pb.band.name + ")"
}

// states are the contracts in force in each state.
type states [nStates]float64

// fillReserves holds each state's value for the contracts the projection
// has in that state at each month-end, and returns the reserve at the
// valuation date.
func (usStatPayout) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	mp := &s.ModelPoint
	af := cf.Annuity
	if af == nil {
		return 0, fmt.Errorf("us_stat payout reserve: the projection has no payout annuity columns")
	}
	pv, err := valuePayoutBlocks(mp, pb.band, pb.pricing, pb.blocks)
	if err != nil {
		return 0, err
	}
	pb.tally.add(mp, pb.band.name, pv)
	start, n := mp.DurationMonths, len(cf.Reserves)
	bom := func(t int) states {
		return states{stBoth: af.BothAlive[t], stPrimary: af.PrimaryOnly[t], stSecondary: af.SecondaryOnly[t],
			stCertain: cf.CertainInForce[t], stRefund: af.RefundInForce[t]}
	}
	value := func(st states, m int) float64 {
		v := 0.0
		for s := range st {
			if st[s] != 0 {
				v += st[s] * pv.at(payoutState(s), m)
			}
		}
		return v
	}
	for t := 0; t < n; t++ {
		var end states
		if t+1 < len(cf.InForce) {
			end = bom(t + 1)
		} else {
			end = pv.rules.endOfMonth(bom(t), cf.QxMonthly[t], af.SecondaryQxMonth[t], start+t)
		}
		cf.Reserves[t] = value(end, start+t+1)
	}
	if n == 0 {
		return 0, nil
	}
	return value(bom(0), start), nil
}

// endOfMonth moves the contracts in force at the start of policy month m to
// its end, at the projection's monthly rates q1 and q2 (its own columns),
// with its expiries: the projection's transitions (annuity.go).
func (r *payoutRules) endOfMonth(st states, q1, q2 float64, m int) states {
	b, p, s := st[stBoth], st[stPrimary], st[stSecondary]
	ended := b*q1*q2 + p*q1 + s*q2
	out := st
	out[stBoth] = b * (1 - q1) * (1 - q2)
	out[stPrimary] = p * (1 - q1)
	out[stSecondary] = s * (1 - q2)
	if r.pPays {
		out[stPrimary] += b * q2 * (1 - q1)
	} else {
		ended += b * q2 * (1 - q1)
	}
	if r.sPays {
		out[stSecondary] += b * q1 * (1 - q2)
	} else {
		ended += b * q1 * (1 - q2)
	}
	switch {
	case r.rop && r.first > m:
	case r.lastCertain > m:
		out[stCertain] += ended
	case r.lastRefund > m:
		out[stRefund] += ended
	}
	if m == r.lastCertain {
		out[stCertain] = 0
	}
	if m == r.lastRefund {
		out[stRefund] = 0
	}
	if m == r.last {
		out[stBoth], out[stPrimary], out[stSecondary] = 0, 0, 0
	}
	return out
}

// payoutRate is the contract's rate r on its band (name: the band key it
// is read from), for its ag9b_rate_year.
func payoutRate(mp *projection.ModelPoint, band *usStatBand, sch *projection.PaymentSchedule, r usStatRate, name string) (float64, error) {
	date, err := rateDate(mp, band)
	if err != nil {
		return 0, err
	}
	year := date.Year()
	key := "band " + band.name + " " + name
	switch r.kind {
	case rateSPIA080:
		ref, err := r.series.Year(year, r.column)
		if err != nil {
			return 0, fmt.Errorf("%s (spia_080, rate year %d): %w", key, year, err)
		}
		return bpRate(SPIARate(ref, r.tie)), nil
	case rateVMV:
		if p := mp.AnnuityPremium(); p >= r.jumbo {
			return 0, fmt.Errorf("%s (vmv): premium %v is at or above jumbo_threshold %v: jumbo contracts (a daily VM-V rate) are not valued yet", key, p, r.jumbo)
		}
		_, bucket := vmvBucket(mp, sch)
		col := "bucket_" + strings.ToLower(string(bucket))
		bp, err := r.series.Value(quarterKey(date), col)
		if err != nil {
			return 0, fmt.Errorf("%s (vmv, bucket %c): %w", key, bucket, err)
		}
		return bpRate(bp), nil
	}
	guarantee := (sch.FirstMonth + 11) / 12
	v, err := r.atGuarantee(year, guarantee)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	return v, nil
}

// rateDate is the date whose calendar year (and VM-V quarter) gives the
// contract's rate, by the band's ag9b_rate_year.
func rateDate(mp *projection.ModelPoint, band *usStatBand) (time.Time, error) {
	date := mp.IssueDate // issue, and premium_received (no in-force field records the date received)
	if band.payout.rateYear == rateYearPaymentsStart {
		date = mp.FirstPaymentDate()
	}
	if date.IsZero() {
		return date, errors.New("us_stat payout reserve: needs an issue date")
	}
	return date, nil
}

// quarterKey is a VM-V rates file's quarter for date: 2018Q1.
func quarterKey(date time.Time) string {
	return strconv.Itoa(date.Year()) + "Q" + strconv.Itoa((int(date.Month())-1)/3+1)
}

// vmvBucket is the contract's VM-V reference period (years) and bucket, on
// VMVBucket's default readings (see the header).
func vmvBucket(mp *projection.ModelPoint, sch *projection.PaymentSchedule) (int, byte) {
	a := &mp.Annuity
	lastNonLC := max(sch.LastCertainMonth(), sch.LastRefundMonth())
	if a.Form == projection.AnnuityCertain {
		return VMVBucket(false, 0, max(sch.LastMonth(), 0), TieHalfUp)
	}
	rp := sch.FirstMonth // to the first life-contingent payment
	if lastNonLC >= 0 {
		rp = lastNonLC // the certain or refund payments come first
	}
	ages := []int{mp.IssueAge}
	if a.Joint {
		ages = append(ages, a.JointIssueAge)
	}
	return VMVBucket(true, VMVBucketAge(ages, 0, VMVAgeReading{}), rp, TieHalfUp)
}

// gradedDiscount discounts by month (AG IX-B's graded interest,
// us_stat_ag9b.go): factor[m] from the start of policy month m to the next.
type gradedDiscount struct {
	factor []float64
}

// month is month m's factor and the discount from month m to the end of
// its policy year (1 past the factors' end).
func (g *gradedDiscount) month(m int) (vm, db float64) {
	vm, db = 1, 1
	if m < len(g.factor) {
		vm = g.factor[m]
	}
	for k := m; k < 12*(m/12+1) && k < len(g.factor); k++ {
		db *= g.factor[k]
	}
	return vm, db
}
