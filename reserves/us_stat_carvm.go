// PRODUCT: FDA (and AG35 FIA through us_stat_ag35.go).
// VALUATION BASIS: Legacy us_stat CARVM, AG33 integrated benefit streams.
// REGULATORY REGIME: US statutory; first draft for actuarial review.
//
// Each valuation month tests surrender and guaranteed whole-life annuitization
// on actual contract anniversaries, with prescribed mortality and a
// constant-force first stub. Surrenders/withdrawals use surrender_rate; non-elective death
// benefits use plan_a_rate by default (death_benefit_rate retains the legacy
// surrender-rate approximation); annuitization uses plan_a_rate at the election's
// duration from issue. Rates are fixed, supplied tables, or the existing SVL
// annuity formula. guarantee_duration_years sets the withdrawal guarantee
// duration (derived from the contract, unless the band overrides it).
//
// Guaranteed accounts use the declared rate to the current guarantee's end,
// then the contractual floor, less monthly policy fees. The minimum cash
// value follows the contract's fee mechanics and AG41 for unknown future
// redeterminations. Future voluntary premiums and experience decrements do
// not enter the reserve. The current cash value is always a floor; with a
// market value adjustment, the cash value actually payable at the
// valuation point, with that point's own adjustment (cashFloor).
//
// withdrawal_streams: free_pct additionally tests the free amount on each
// anniversary followed by surrender OR annuitization. This is a documented
// subset of all possible partial elections; partial annuitization, other
// payout forms and health waivers remain outside the method. The purchase
// basis is required and values a whole-life annual annuity-due. A contract's
// annuitization_purchase.current_rates_if_better automatically triggers the
// AG33 section 6 fund floor, using a 7% allowance unless the band specifies
// a smaller one (including zero). The legacy explicit band floor also holds.
//
// The stream kernel here calls four hooks, each in its own file: the
// guaranteed fund (us_stat_carvm_fund.go), the surrender value
// (us_stat_carvm_surrender.go), the extra elective streams
// (us_stat_carvm_streams.go) and the valuation rates (us_stat_carvm_rates.go).
// Through them the method values a market value adjustment
// (us_stat_carvm_mva.go, UC2e), a GLWB rider's income streams
// (us_stat_carvm_glwb.go, UC2d) and the change-in-fund basis
// (us_stat_carvm_cif.go, UC2f), each unvetted; what each hook still refuses
// is a record not valued (refusal.go). See pending note ag33_ag35 for
// inputs, supported designs and limitations.
// Simplifications to review:
//   - Surrender-rate guarantee duration is the contract guarantee, rounded
//     up to whole years; guarantee_duration_years overrides it when present.
//     FIA uses the held strategy term as its current guarantee duration.
//   - The method follows the Academy's 2014 AG33 redline and SOA records as
//     the research read them; the adopted AG33 text was not read (Medium
//     confidence). The partial withdrawal blend (withdrawal_streams:
//     free_pct) is Low: one blend, the free share every anniversary then a
//     surrender or annuitization, stands for "every possible blend". withdrawal_streams
//     defaults to free_pct when the contract has a free partial withdrawal
//     and to none when it has none.
//   - Death benefits are discounted at the Plan A rate by default
//     (death_benefit_rate: plan_a); death_benefit_rate: surrender_rate
//     takes the contract's surrender rate (its plan type) instead. AG 33's
//     adopted text on which rate applies to death benefits was not read.
//   - Cash settlement on the annuity formula: plans B and C always have
//     it; a Plan A rate has it only on the surrenders of a contract with a
//     market value adjustment of Plan Type A. Death and annuitization
//     streams on the Plan A rate have none.
//   - Stream grid at the contract anniversaries (SVL §5a, "the end of each
//     respective contract year"): the valuation point, then each later
//     contract anniversary. Between anniversaries the first interval is the
//     fraction of a year to the next anniversary: discounted for that exact
//     time, its survival the policy year's annual rate of death at a
//     constant force within the year (1 − (1 − q)^f); a final partial
//     interval to maturity uses the same convention. A death in an interval is paid
//     at its end (DB_j); free withdrawals are taken and annuitization
//     offered at each anniversary.
//   - Annuitization at the valuation point is tested only at issue or on
//     a contract anniversary; between anniversaries its elections are unchanged.
//   - The charge reading: charge_at_surrender next_policy_year (the default,
//     Appendix A D1's reading: a surrender at duration t takes policy year
//     t + 1's charge) or ending_policy_year (at an anniversary, the charge of
//     the year just ended).
//   - The annuitization purchase basis is the contract's
//     annuitization_purchase (required): a whole life annual annuity-due,
//     static, on the record's sex. The valuation annuity-due runs on the
//     band's table from the election age in the election's calendar year,
//     annually, to the table's end. Certain periods and other income forms
//     are not valued.
//   - The expense allowance floor holds when explicitly supplied, and
//     automatically for current_rates_if_better purchase guarantees; the
//     allowance is at most 7%. The account value is the accumulation fund;
//     alternative bonus funds and other purchase forms are not represented.
//   - Flexible premium contracts are valued on the fund to date: the
//     account value at the valuation point, guaranteed forward with no
//     future premiums. That no future considerations are assumed is
//     standard practice as we understand it, not a text the research read
//     (Medium). The experience projection's scheduled premiums and partial
//     withdrawals are never read.
//   - The guaranteed rate of the period in progress is the projection's
//     declared rate for the month after the valuation point; at a month-end
//     that ends a guarantee period, the next period's rate as the
//     projection declares it.
//   - The policy fee comes off the guaranteed account value a twelfth at
//     each month-end.
//   - Streams run to the stream_horizon_years-th contract anniversary after
//     the valuation point, or, on a contract with a mandatory maturity, to
//     exact maturity, sooner or later than that anniversary (the indexed
//     grid to maturity's last anniversary): the maturity benefit is
//     guaranteed, so no window may stop before it.
//     The mandatory maturity benefit is max(AV, MCV), without surrender charges.
package reserves

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// usStatCARVM is the fda method.
type usStatCARVM struct{}

// The fda band options.
// Each hook's own options (us_stat_carvm_*.go) follow the method's.
var carvmOptionKeys = slices.Concat([]string{"charge_at_surrender", "death_benefit_rate", "guarantee_duration_years", "expense_allowance_floor_pct", "mortality_improvement", "stream_horizon_years", "withdrawal_streams"},
	carvmSurrenderOptionKeys, carvmStreamsOptionKeys, carvmFundOptionKeys)

const (
	chargeNextYear   = "next_policy_year"
	chargeEndingYear = "ending_policy_year"
	streamsNone      = "none"
	streamsFreePct   = "free_pct"
	deathPlanA       = "plan_a"
	deathSurrender   = "surrender_rate"
	// maxExpenseAllowance is the largest expense allowance floor: 7% of the
	// fund (the gap analysis).
	maxExpenseAllowance = 0.07
	carvmDeferred       = "USL01_overview, Deferred"
)

// carvmBand is an fda band's CARVM options and rates.
type carvmBand struct {
	surrender, planA  usStatRate
	gen               *assumptions.GenTable // nil: the static table
	chargeEnding      bool
	streams           string // withdrawal_streams; "": the default, free_pct when the contract has a free withdrawal
	deathAtSurrender  bool   // death_benefit_rate: surrender_rate
	horizonYears      int
	expenseFloor      float64 // allowance, or none without a purchase-rate guarantee
	expenseFloorSet   bool
	guaranteeYears    int
	guaranteeYearsSet bool
	surrenderBand     carvmSurrenderBand // the surrender value hook's options
	rateBand          carvmRateBand      // the valuation rates hook's options
	streamsBand       carvmStreamsBand   // the extra streams hook's options
	fundBand          carvmFundBand      // the guaranteed fund hook's options
}

// usStatFDAProduct says whether a band of product is valued by CARVM.
func usStatFDAProduct(product string) bool {
	switch usStatMethods[product].(type) {
	case usStatCARVM, usStatIndexedCARVM:
		return true
	}
	return false
}

// parseCARVMBand reads an fda band's rates and options. k names a band key.
func parseCARVMBand(k func(string) string, cfgPath string, s *usStatBandSpec, rates rateSources, table *assumptions.SelectUltimateTable) (*carvmBand, []error) {
	var errs []error
	c := &carvmBand{}
	var err error
	if c.surrender, err = parseCARVMRate(k("surrender_rate"), s.SurrenderRate, rates, cfgPath, false); err != nil {
		errs = append(errs, err)
	}
	if c.planA, err = parseCARVMRate(k("plan_a_rate"), s.PlanARate, rates, cfgPath, true); err != nil {
		errs = append(errs, err)
	}
	var rerrs []error
	c.rateBand, rerrs = parseCARVMRateBand(k, s)
	errs = append(errs, rerrs...)
	key := k("options")
	opts := s.Options
	for _, o := range sortedNames(opts) {
		if !containsString(carvmOptionKeys, o) {
			errs = append(errs, fmt.Errorf("%s: unknown key %q (an fda band takes %s)", key, o, strings.Join(carvmOptionKeys, ", ")))
		}
	}
	choice := func(name, def string, allowed ...string) string {
		v, ok := opts[name]
		if !ok {
			return def
		}
		str, _ := v.(string)
		out, err := yamlx.Choice(key+"."+name, str, allowed...)
		if err != nil {
			errs = append(errs, err)
		}
		return out
	}
	c.chargeEnding = choice("charge_at_surrender", chargeNextYear, chargeNextYear, chargeEndingYear) == chargeEndingYear
	c.streams = choice("withdrawal_streams", "", streamsNone, streamsFreePct)
	c.deathAtSurrender = choice("death_benefit_rate", deathPlanA, deathPlanA, deathSurrender) == deathSurrender
	if v, ok := opts["stream_horizon_years"]; !ok {
		errs = append(errs, yamlx.Missing(key+".stream_horizon_years", "the years the streams are tested to, from the valuation point (Appendix A D1 uses 30)"))
	} else if n, ok := wholeNumber(v); !ok || n < 1 {
		errs = append(errs, fmt.Errorf("%s.stream_horizon_years: %v is not a whole number of years of at least 1", key, v))
	} else if n > yamlx.MaxHorizonYears {
		errs = append(errs, yamlx.OverLimit(key+".stream_horizon_years", n, yamlx.MaxHorizonYears, "test the streams over fewer years"))
	} else {
		c.horizonYears = n
	}
	if v, ok := opts["guarantee_duration_years"]; ok {
		if n, ok := wholeNumber(v); !ok || n < 0 || n > yamlx.MaxHorizonYears {
			errs = append(errs, fmt.Errorf("%s.guarantee_duration_years: give whole years from 0 to %d", key, yamlx.MaxHorizonYears))
		} else {
			c.guaranteeYears = n
			c.guaranteeYearsSet = true
		}
	}
	if v, ok := opts["expense_allowance_floor_pct"]; ok {
		c.expenseFloorSet = true
		x, isNum := yamlx.YAMLNumber(v)
		switch {
		case !isNum || math.IsNaN(x) || math.IsInf(x, 0):
			errs = append(errs, fmt.Errorf("%s.expense_allowance_floor_pct: %v is not a decimal", key, v))
		case x < 0 || x > maxExpenseAllowance:
			errs = append(errs, fmt.Errorf("%s.expense_allowance_floor_pct = %v: give a share of the fund from 0 to %v", key, x, maxExpenseAllowance))
		default:
			c.expenseFloor = x
		}
	}
	if v, ok := opts["mortality_improvement"]; ok {
		if c.gen, err = parseImprovement(key+".mortality_improvement", k("mortality"), cfgPath, v, table); err != nil {
			errs = append(errs, err)
		}
	}
	var herrs []error
	c.surrenderBand, herrs = parseCARVMSurrenderBand(key, opts)
	errs = append(errs, herrs...)
	c.streamsBand, herrs = parseCARVMStreamsBand(key, opts)
	errs = append(errs, herrs...)
	c.fundBand, herrs = parseCARVMFundBand(key, opts)
	errs = append(errs, herrs...)
	return c, errs
}

func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// parseCARVMRate reads surrender_rate or plan_a_rate: fixed, a rate table,
// or {formula: annuity, series, plan, tie}; planA says the rate is
// plan_a_rate (its plan, when given, must be A).
func parseCARVMRate(key string, s *rateSpec, rates rateSources, cfgPath string, planA bool) (usStatRate, error) {
	if s.Formula == nil || *s.Formula != formulaAnnuity {
		if s.Plan != nil {
			return usStatRate{}, fmt.Errorf("%s.plan: only the annuity formula takes a plan", key)
		}
		if s.Formula != nil {
			return usStatRate{}, fmt.Errorf("%s.formula: %s is not an fda rate (fixed, table, or formula: annuity)", key, *s.Formula)
		}
		return parseRate(key, s, rates, cfgPath)
	}
	if s.Fixed != nil || s.Table != nil {
		return usStatRate{}, fmt.Errorf("%s: give one of fixed, table and formula", key)
	}
	if s.Seed != nil || s.Floor != nil || s.Column != nil || s.Rates != nil || s.JumboThreshold != nil {
		return usStatRate{}, fmt.Errorf("%s: the annuity formula takes series, plan and tie", key)
	}
	out := usStatRate{kind: rateAnnuity, tie: TieHalfDown, plan: PlanA} // half down reproduces the NY annuity tables (us_stat_rates.go)
	if s.Tie != nil {
		t, err := ParseTieRule(*s.Tie)
		if err != nil {
			return usStatRate{}, fmt.Errorf("%s.tie: %w", key, err)
		}
		out.tie = t
	}
	switch {
	case s.Plan == nil && !planA:
		return usStatRate{}, yamlx.Missing(key+".plan", "the contract's plan type, A, B or C")
	case s.Plan != nil:
		p, err := yamlx.ChoiceUpper(key+".plan", *s.Plan, "A", "B", "C")
		if err != nil {
			return usStatRate{}, err
		}
		out.plan = AnnuityPlan(p[0])
		if planA && out.plan != PlanA {
			return usStatRate{}, fmt.Errorf("%s.plan: plan_a_rate is the Plan A rate (death and annuitization, AG33), not %s", key, p)
		}
	}
	if s.Series == nil {
		return usStatRate{}, yamlx.Missing(key+".series", "a rate_tables reference series with columns "+svlColumn12+" and "+svlColumn36)
	}
	series, err := rates.seriesFor(*s.Series, cfgPath)
	if err != nil {
		return usStatRate{}, fmt.Errorf("%s.series: %w", key, err)
	}
	if out.averages, err = series.Averages(svlColumn12, svlColumn36); err != nil {
		return usStatRate{}, fmt.Errorf("%s.series: %w", key, err)
	}
	out.seriesName = *s.Series
	return out, nil
}

// formulaAnnuity is the fda bands' rate formula.
const formulaAnnuity = "annuity"

// carvmRate is an fda rate for a policy issued in issueYear, for a benefit
// with an interest guarantee of years; futureGuarantee is the contract's
// interest guarantee on future premiums (true for single premium).
func carvmRate(r usStatRate, issueYear, years int, futureGuarantee bool) (float64, error) {
	return carvmRateOn(r, issueYear, years, futureGuarantee, IssueYearBasis)
}

// carvmRateOn is carvmRate on an annuity basis: on the change-in-fund basis
// year is the year of the change in fund (us_stat_carvm_rates.go).
func carvmRateOn(r usStatRate, issueYear, years int, futureGuarantee bool, basis AnnuityBasis) (float64, error) {
	switch r.kind {
	case rateAnnuity:
		a, ok := r.averages[issueYear]
		if !ok {
			what := "issue year"
			if basis == ChangeInFundBasis {
				what = "deposit year"
			}
			return 0, fmt.Errorf("formula annuity: series %s has no averages for %s %d", r.seriesName, what, issueYear)
		}
		in := AnnuityRateInput{Plan: r.plan, Band: annuityBandOf(years), Basis: basis, CashSettlement: r.plan != PlanA || r.cashSettlement,
			FuturePremiumGuarantee: futureGuarantee, Ref12: a.M12, Ref36: a.M36, Tie: r.tie}
		if err := in.Check(); err != nil {
			return 0, err
		}
		return bpRate(AnnuityValuationRate(in)), nil
	case rateFromTable:
		return r.at(issueYear, durationBandOf(years), 0)
	}
	return r.at(issueYear, "", 0)
}

// annuityBandOf bands an annuity guarantee duration in years.
func annuityBandOf(years int) AnnuityDurationBand {
	switch {
	case years <= 5:
		return AnnuityBand5OrLess
	case years <= 10:
		return AnnuityBand5To10
	case years <= 20:
		return AnnuityBand10To20
	}
	return AnnuityBandOver20
}

func (usStatCARVM) policyValues(*projection.ModelPoint, *usStatPolicyBasis, int, *assumptions.PolicyEndowment) ([]float64, error) {
	return nil, errors.New("the CARVM method fills the reserves from the projection (fillReserves)")
}

func (usStatCARVM) label(pb *usStatPolicyBasis) string {
	return "US statutory CARVM (AG33 streams; band " + pb.band.name + pb.mva + ")"
}

// fillReserves values each month-end of the projection, and the valuation
// date, on the account value and minimum cash value per policy then.
func (usStatCARVM) fillReserves(s *projection.Summary, pb *usStatPolicyBasis, cf *projection.CashFlows) (float64, error) {
	p, err := newCARVMPolicy(s, pb.band)
	if err != nil {
		return 0, err
	}
	p.observeProjection(pb, cf) // the surrender value hook reads the projection (UC2e)
	start, n := s.ModelPoint.DurationMonths, len(cf.Reserves)
	mcvEnd := cf.MinimumCashValueEOM()
	if p.mcv != nil && len(mcvEnd) < n {
		return 0, errors.New("the projection has no minimum cash value at its month-ends")
	}
	stream, dur := cf.CARVMColumns()
	declared := cf.DeferredDeclaredRates()
	if n > 0 && len(declared) < n+1 {
		return 0, errors.New("CARVM: the projection has no declared rate for the coverage month after its final month-end")
	}
	declaredAfter := func(t int) float64 { // t = −1 is the valuation date
		return declared[t+1]
	}
	for t := 0; t < n; t++ {
		stream[t], dur[t] = 0, 0
		staying := inForceAtEnd(cf, t)
		if !(staying > 0) {
			cf.Reserves[t] = 0
			continue
		}
		mcv := 0.0
		if p.mcv != nil {
			mcv = mcvEnd[t]
		}
		v, err := p.value(start+t+1, cf.AccountValue[t]/staying, mcv, declaredAfter(t))
		if err != nil {
			return 0, err
		}
		v = p.cashFloor(v, t, start+t+1, mcv)
		cf.Reserves[t] = staying * v.reserve
		stream[t], dur[t] = float64(v.binding), v.years
	}
	if len(cf.InForce) == 0 || !(cf.InForce[0] > 0) || n == 0 {
		return 0, nil
	}
	mcv, _ := cf.MinimumCashValueOpening()
	v, err := p.value(start, cf.AccountValueBOM[0]/cf.InForce[0], mcv, declaredAfter(-1))
	if err != nil {
		return 0, err
	}
	return cf.InForce[0] * p.cashFloor(v, -1, start, mcv).reserve, nil
}

// cashFloor is the reserve v at valuation point t (−1 the valuation date,
// else the end of projection month t; k policy months after issue), at
// least the cash value a full surrender actually pays there: the
// projection's, with that point's own market value adjustment, at least
// the minimum cash value mcv. Where it binds, the cash value at the
// valuation point binds. One floor for the reserve with and without a
// GLWB; a contract whose surrender hook does not know it is unchanged.
func (p *carvmPolicy) cashFloor(v carvmValue, t, k int, mcv float64) carvmValue {
	h, ok := p.surrenderHook().(carvmCashPayable)
	if !ok {
		return v
	}
	cash, ok := h.payable(t)
	if !ok {
		return v
	}
	if cash = max(cash, mcv, 0); cash > v.reserve {
		return carvmValue{reserve: cash, binding: projection.CARVMCashValue, years: float64(k) / 12}
	}
	return v
}

// carvmPolicy is a policy's CARVM set-up: its guarantees, valuation
// mortality and rates, worked out once.
type carvmPolicy struct {
	ag35Transitions map[ag35TransitionKey]ag35Transition
	glwb            []projection.GLWBValuationPool
	band            *carvmBand
	mp              *projection.ModelPoint
	q               []float64 // valuation rates of death by policy year from issue
	charges         []float64
	free            float64 // the free withdrawal on a full surrender (0 when it does not apply)
	pwShare         float64 // the free withdrawal share a withdrawal stream takes
	guaranteeMonths int
	floor, fee      float64
	mcv             *projection.MinimumForward // nil: no minimum cash value
	iC, iA          float64                    // surrender and death rates
	issueYear       int
	futureGuarantee bool
	purchase        *assumptions.AnnuityPurchaseBasis
	maturityMonths  int // 0: none
	// The annuitization rate and factor ratio by election policy year
	// from issue, worked out as needed.
	annRate, annRatio map[int]float64
	gen               *assumptions.GenTable
	table             *usStatBand
	// The hooks (nil: today's): each in its own file.
	surrender carvmSurrender // us_stat_carvm_surrender.go
	rates     carvmRates     // us_stat_carvm_rates.go
	fund      carvmFund      // us_stat_carvm_fund.go (an indexed annuity's: carvmIndexedFund)
	streams   carvmStreams   // us_stat_carvm_streams.go
}

// newCARVMPolicy checks the policy's contract and sets up its valuation.
func newCARVMPolicy(s *projection.Summary, band *usStatBand) (*carvmPolicy, error) {
	d := s.Deferred
	contractKey := "account_value"
	if d.FIA != nil {
		contractKey = "fixed_indexed_annuity"
	}
	if d.Terms == nil {
		return nil, errors.New("CARVM values a fixed deferred annuity's contract, and the projection gave none")
	}
	terms := d.Terms
	mp := &s.ModelPoint
	c := band.carvm
	surrender, err := newCARVMSurrender(terms, c)
	if err != nil {
		return nil, err
	}
	streams, err := newCARVMStreams(terms, c)
	if err != nil {
		return nil, err
	}
	switch {
	case terms.Terms.AnnuitizationPurchase == nil:
		return nil, fmt.Errorf("CARVM needs %s.contract.annuitization_purchase: the contract's guaranteed annuity purchase basis (mortality and rate) the annuitization streams are valued against", contractKey)
	case mp.IssueDate.IsZero():
		return nil, errors.New("CARVM needs an issue date")
	}
	p := &carvmPolicy{band: c, mp: mp, glwb: d.GLWB, surrender: surrender, streams: streams, charges: terms.SurrenderCharge, guaranteeMonths: terms.Crediting.GuaranteeMonths,
		floor: terms.Crediting.Floor, fee: terms.Terms.PolicyFee, issueYear: mp.IssueDate.Year(), futureGuarantee: true,
		purchase: terms.Terms.AnnuitizationPurchase, gen: c.gen, table: band, annRate: map[int]float64{}, annRatio: map[int]float64{}}
	if !terms.FreeWithdrawalPartialOnly {
		p.free = terms.FreeWithdrawal
	}
	if c.streams == streamsFreePct || (c.streams == "" && terms.FreeWithdrawal > 0) {
		p.pwShare = terms.FreeWithdrawal
	}
	if terms.PremiumType == assumptions.FlexiblePremium {
		if terms.FuturePremiumRateGuarantee == nil {
			return nil, fmt.Errorf("CARVM on a flexible premium contract needs %s.contract.future_premium_rate_guarantee (true or false): the annuity valuation rate's add-on for no interest guarantee on future premiums", contractKey)
		}
		p.futureGuarantee = *terms.FuturePremiumRateGuarantee
	}
	if d.MaturityAge > 0 {
		p.maturityMonths = max((d.MaturityAge-mp.IssueAge)*12, 0)
	}
	if terms.Terms.MinimumCashValue.PremiumPct > 0 {
		if p.mcv, err = projection.NewMinimumForward(&terms.Terms, mp, d.Timing); err != nil {
			return nil, err
		}
	}
	if p.q, err = (&payoutBand{gen: c.gen}).annualRates(band, mp.IssueAge, p.issueYear, mp.TableKey()); err != nil {
		return nil, fmt.Errorf("band %s: %w", band.name, err)
	}
	if p.fund, err = newCARVMFund(p); err != nil {
		return nil, err
	}
	if p.rates, err = newCARVMRates(p); err != nil {
		return nil, err
	}
	if p.iC, p.iA, err = p.rates.benefitRates(p); err != nil {
		return nil, err
	}
	return p, nil
}

// qAt is the valuation rate of death in policy year y (0 = the first) from
// issue; 1 past the table.
func (p *carvmPolicy) qAt(y int) float64 {
	if y < len(p.q) {
		return p.q[y]
	}
	return 1
}

// annuitization is the rate and the ratio of the valuation annuity-due to
// the guaranteed purchase annuity-due for an election y policy years after
// issue (attained age issue age + y, calendar year issue year + y).
func (p *carvmPolicy) annuitization(y int) (rate, ratio float64, err error) {
	if r, ok := p.annRate[y]; ok {
		return r, p.annRatio[y], nil
	}
	if rate, err = p.ratesHook().annuitizationRate(p, y); err != nil {
		return 0, 0, err
	}
	age := p.mp.IssueAge + y
	q, err := (&payoutBand{gen: p.gen}).annualRates(p.table, age, p.issueYear+y, p.mp.TableKey())
	if err != nil {
		return 0, 0, fmt.Errorf("band %s: %w", p.table.name, err)
	}
	val := annuityDueOn(q, rate)
	guar, err := p.purchase.AnnuityDue(age, p.mp.Sex)
	if err != nil {
		return 0, 0, fmt.Errorf("annuitization_purchase: %w", err)
	}
	if !(guar > 0) {
		return 0, 0, fmt.Errorf("annuitization_purchase: the annuity-due at age %d is %v", age, guar)
	}
	ratio = val / guar
	p.annRate[y], p.annRatio[y] = rate, ratio
	return rate, ratio, nil
}

// annuityDueOn is the whole life annual annuity-due of 1 on annual rates of
// death q at rate i.
func annuityDueOn(q []float64, i float64) float64 {
	v, pr, s := 1/(1+i), 1.0, 0.0
	for k, x := range q {
		s += pr * math.Pow(v, float64(k))
		if pr *= 1 - x; !(pr > 0) {
			break
		}
	}
	return s
}

// carvmValue is a valuation point's reserve per policy, the stream that
// binds, and the policy years from issue at which it takes its benefit.
type carvmValue struct {
	reserve float64
	binding projection.CARVMBinding
	years   float64
}

// value is the reserve per policy k policy months after issue, on account
// value av and minimum cash value mcv per policy then, with declared the
// rate of the guarantee period in progress for the month after. The grid
// points are the valuation point (j = 0) and each later contract
// anniversary (j = 1 … h): the first interval is the fraction of a year to
// the next anniversary (a whole year at an anniversary), every later one a
// policy year, except the final interval to exact mandatory maturity.
func (p *carvmPolicy) value(k int, av, mcv, declared float64) (carvmValue, error) {
	return p.valueGLWB(k, glwbPoint{av: av, mcv: mcv}, func(part *carvmPolicy, point glwbPoint) (carvmValue, error) {
		return part.fixedValue(k, point.av, point.mcv, declared)
	})
}

func (p *carvmPolicy) fixedValue(k int, av, mcv, declared float64) (carvmValue, error) {
	if h, ok := p.streamsHook().(*glwbStreams); ok {
		h.guaranteedRate = declared
	}
	if p.maturityMonths > 0 && k >= p.maturityMonths {
		return carvmValue{reserve: max(av, mcv, 0), binding: projection.CARVMMaturity, years: float64(k) / 12}, nil
	}
	first := (k/12 + 1) * 12 // next contract anniversary
	last := first + 12*(p.band.horizonYears-1)
	if p.maturityMonths > 0 {
		// Mandatory maturity is a guaranteed benefit: the grid runs to it,
		// past the stream horizon when it is later, never beyond it.
		last = p.maturityMonths
	}
	months := make([]int, 1, (last-k)/12+3)
	months[0] = k
	for month := first; month <= last; month += 12 {
		months = append(months, month)
	}
	// Maturity is mandatory even when it precedes the next anniversary or
	// falls between later anniversaries. Never extend a stream past it.
	if p.maturityMonths == last && months[len(months)-1] < last {
		months = append(months, last)
	}
	g := grid{n: len(months)}
	g.alloc()
	pointMonth := func(j int) int { return months[j] }
	fund := p.fundHook()
	// The policy keeps an immutable minimum origin. Each valuation and each
	// stream gets independent rate advancement, including the effective rate
	// at k rather than a later rate left by a previous valuation.
	iN := p.ratesHook().minimumRate(p)
	minimum, minimumW := p.mcv.ForValuation(k, iN), p.mcv.ForValuation(k, iN)
	a, m, aw, mw := av, mcv, av, mcv // the account and minimum, without and with withdrawals
	pr := 1.0
	for j := 0; j < g.n; j++ {
		month := pointMonth(j)
		if j > 0 {
			g.span[j] = float64(month-pointMonth(j-1)) / 12
			g.yrs[j] = float64(month-k) / 12
			a, aw = fund.grow(p, k, declared, pointMonth(j-1), month, a, aw)
			if p.mcv != nil {
				for mm := pointMonth(j - 1); mm < month; mm++ {
					m, mw = minimum.Month(m, mm, 0), minimumW.Month(mw, mm, 0)
				}
			}
			q := p.qAt((month - 1) / 12)
			if g.span[j] < 1 { // constant force over the actual part policy year
				q = 1 - math.Pow(1-q, g.span[j])
			}
			g.q[j] = q
			pr *= 1 - g.q[j]
		}
		g.p[j] = pr
		g.av[j], g.cv[j], g.db[j], g.m[j] = a, p.cashValue(a, m, month), max(a, m), m
		g.avw[j], g.cvw[j], g.dbw[j] = aw, p.cashValue(aw, mw, month), max(aw, mw)
		if p.maturityMonths > 0 && month == p.maturityMonths {
			// The contractual maturity benefit has no surrender charge.
			g.cv[j], g.cvw[j] = max(a, m, 0), max(aw, mw, 0)
		}
		if j > 0 && month%12 == 0 && month != p.maturityMonths && p.pwShare > 0 {
			w := p.pwShare * aw
			g.w[j] = w
			aw -= w
			mw = max(mw-w, 0)
		}
		// No annuitization stream where no one survives to elect it, or past
		// the valuation table's last age (where qAt is 1): its value there is
		// p_j × ann_j = 0, and the annuity at an age past the table has no
		// rates to value it on.
		if month%12 == 0 && p.purchase != nil && pr > 0 && month/12 < len(p.q) { // purchase nil only in a kernel test
			discount, err := p.ratesHook().annuitizationDiscount(p, month/12, g.yrs[j])
			if err != nil {
				return carvmValue{}, err
			}
			g.ann[j] = g.av[j] * discount
			g.annw[j] = g.avw[j] * discount
		}
	}
	res, err := p.streamValue(&g, k)
	if err != nil {
		return carvmValue{}, err
	}
	res = p.expenseFloor(av, res)
	if res.binding == projection.CARVMSurrender && pointMonth(res.t) == p.maturityMonths {
		res.binding = projection.CARVMMaturity
	}
	return carvmValue{reserve: res.reserve, binding: res.binding, years: float64(pointMonth(res.t)) / 12}, nil
}

// expenseFloor applies AG33 section 6 automatically when the contract
// guarantees future unknown purchase rates, using at most 7% allowance.
func (p *carvmPolicy) expenseFloor(av float64, r kernelResult) kernelResult {
	f := p.band.expenseFloor
	unknown := p.purchase != nil && p.purchase.CurrentRatesIfBetter
	if unknown && !p.band.expenseFloorSet {
		f = maxExpenseAllowance
	}
	if (unknown || f > 0) && av*(1-f) > r.reserve {
		return kernelResult{reserve: av * (1 - f), binding: projection.CARVMExpenseFloor}
	}
	return r
}

// grid is the guaranteed values at the dated points j = 0 … n − 1 from a
// valuation point: survival p_j, the rate of death q_j of the interval ending
// at j, account value, cash value and death benefit without (av, cv, db)
// and with free withdrawals (avw, cvw, dbw: before the withdrawal at j),
// the withdrawal w_j taken at j, and the annuitization value at j
// discounted to the valuation point (ann_j = AV_j × ä_val / ä_guar ×
// v_N(j)^j).
type grid struct {
	n                               int
	p, q, av, cv, db, avw, cvw, dbw []float64
	m                               []float64 // the minimum cash value without withdrawals (a death benefit's floor)
	w, ann, annw                    []float64
	yrs, span                       []float64 // time to point j and actual interval ending there, in years
	dC, dA                          []float64 // discount from the valuation point to j, surrender and death (the rates hook)
}

// month is the policy months from issue at grid point j of a valuation k
// policy months after issue.
func (g *grid) month(k, j int) int {
	return k + int(math.Round(g.yrs[j]*12))
}

func (g *grid) alloc() {
	buf := make([]float64, 16*g.n)
	for i, x := range []*[]float64{&g.p, &g.q, &g.av, &g.cv, &g.db, &g.avw, &g.cvw, &g.dbw, &g.w, &g.ann, &g.annw, &g.yrs, &g.span, &g.dC, &g.dA, &g.m} {
		*x = buf[i*g.n : (i+1)*g.n]
	}
}

// kernelResult is the greatest stream on a grid: its value, kind and grid
// point.
type kernelResult struct {
	reserve float64
	binding projection.CARVMBinding
	t       int
}

// kernel is the greatest present value over the cash value now and every
// stream at the surrender rate iC and the death rate iA (the annuitization
// values carry their own discount): surrender and annuitization at each
// grid point, and with withdrawals the withdrawal streams. A later stream
// binds only when strictly greater.
func (g *grid) kernel(iC, iA float64, withdrawals bool) kernelResult {
	g.discountAt(iC, iA)
	return g.best(withdrawals, nil)
}

// discountAt fills the grid's discount factors at the surrender rate iC and
// the death rate iA, compounded over each interval.
func (g *grid) discountAt(iC, iA float64) {
	if len(g.dC) < g.n || len(g.dA) < g.n {
		g.dC, g.dA = make([]float64, g.n), make([]float64, g.n)
	}
	vC, vA := 1/(1+iC), 1/(1+iA)
	dC, dA := 1.0, 1.0
	if g.n > 0 {
		g.dC[0], g.dA[0] = dC, dA
	}
	for t := 1; t < g.n; t++ {
		years := 1.0 // an undated synthetic grid is annual
		if g.yrs != nil {
			years = g.yrs[t] - g.yrs[t-1]
		}
		if years == 1 {
			dC, dA = dC*vC, dA*vA
		} else {
			dC, dA = dC*math.Pow(vC, years), dA*math.Pow(vA, years)
		}
		g.dC[t], g.dA[t] = dC, dA
	}
}

// best is the greatest present value over the cash value now and every
// stream on the grid's discount factors (g.dC, g.dA), then each extra
// stream (each part on its own discount, carvmStream).
func (g *grid) best(withdrawals bool, extras []carvmStream) kernelResult {
	best := kernelResult{reserve: g.cv[0], binding: projection.CARVMCashValue}
	deaths, deathsW, pvW := 0.0, 0.0, 0.0
	try := func(x float64, b projection.CARVMBinding, t int) {
		if x > best.reserve {
			best = kernelResult{reserve: x, binding: b, t: t}
		}
	}
	try(g.p[0]*g.ann[0], projection.CARVMAnnuitization, 0)
	for t := 1; t < g.n; t++ {
		dC, dA := g.dC[t], g.dA[t]
		deaths += g.p[t-1] * g.q[t] * g.db[t] * dA
		try(deaths+g.p[t]*g.cv[t]*dC, projection.CARVMSurrender, t)
		try(deaths+g.p[t]*g.ann[t], projection.CARVMAnnuitization, t)
		if withdrawals {
			deathsW += g.p[t-1] * g.q[t] * g.dbw[t] * dA
			try(deathsW+pvW+g.p[t]*g.cvw[t]*dC, projection.CARVMWithdrawal, t)
			try(deathsW+pvW+g.p[t]*g.annw[t], projection.CARVMWithdrawalAnnuitization, t)
			pvW += g.p[t] * g.w[t] * dC // paid at t to the streams surrendering later
		}
	}
	for i := range extras {
		e := &extras[i]
		pv := 0.0
		for t := 0; t < g.n; t++ {
			if t > 0 && e.db != nil {
				pv += g.p[t-1] * g.q[t] * e.db[t] * g.dA[t]
			}
			for j := range e.parts {
				part := &e.parts[j]
				pv += g.p[t] * part.pay[t] * part.d[t]
			}
		}
		try(pv, e.binding, e.t)
	}
	return best
}

// streamValue is the reserve of a policy on its grid of a valuation k
// policy months after issue: the extra streams hook's streams, the valuation
// rates hook's discount factors, then the greatest stream.
func (p *carvmPolicy) streamValue(g *grid, k int) (kernelResult, error) {
	extras, err := p.streamsHook().extra(p, g, k)
	if err != nil {
		return kernelResult{}, err
	}
	rates := p.ratesHook()
	rates.discount(p, g)
	for i := range extras {
		for j := range extras[i].parts {
			if err := rates.partDiscount(p, g, &extras[i].parts[j]); err != nil {
				return kernelResult{}, err
			}
		}
	}
	return g.best(p.pwShare > 0, extras), nil
}
