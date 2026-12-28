package projection

// Interest-sensitive whole life (ISWL, 積立利率変動型終身保険): fixed-premium
// whole life whose policy fund (積立金) accrues at a declared or
// scenario-linked accumulation rate with a guaranteed minimum, and whose
// interest above the guaranteed basis buys increased sum assured (増加保険金)
// as paid-up additions. Every policy of a line with product iswl (whose basis
// must have an interest_sensitive_whole_life block) is projected by the
// account value module (accountvalue.go) and valued by the cash value module
// (cashvalue.go), as a UL policy is (ul.go), with the module's ISWL hook
// (AccountValueBasis.Conversion, FundConversion below) converting the excess
// interest.
//
// The contract, per policy, each month at τ (the run's cash_flow_timing):
//   - The fund: one fixed account, credited at the accumulation rate (a
//     CreditingRate from accumulation_rate, reset every guarantee period as
//     an FDA's; a record's credited_rate replaces the stub for the period in
//     progress). It takes each premium less the premium load
//     (premium_load_by_policy_year, the premium module's front-end load,
//     kept by the company), and is charged the policy fee
//     (policy_fee_monthly), pct_of_fund_annual / 12 of the fund, and COI =
//     NAR × COI rate / 1,000 / 12, the rate from the COI table (the
//     guaranteed basis) at (issue age, policy year) in its select period and
//     attained age after, times coi.scalar. A fixed-premium ISWL does not
//     normally exhaust its fund; if the charges would take it to 0 or below,
//     the policies left lapse with nothing paid from the fund, as in the
//     account value module.
//   - The guaranteed fund: a notional second roll-forward, the module's
//     shadow account, credited at guaranteed_rate and charged the same
//     premium load, fees and COI (on its own net amount at risk, by the
//     fund's formula with the guaranteed fund in place of the fund: its
//     death benefit floored at the guaranteed fund ×
//     death_benefit_fund_factor; ShadowCharges.PolicyNAR). It starts
//     at the record's guaranteed_fund (blank: the fund). It is not part of
//     the account value.
//   - Excess interest: at each conversion point (the month-end of each
//     policy anniversary month with conversion annual, every month-end with
//     monthly), excess = fund − guaranteed fund, per policy staying in force,
//     0 unless above 10⁻¹² of the fund (iswlRounding: the two are rolled by
//     different sums). With increase paid_up_additions it buys excess /
//     pua_purchase_rate(x) of increased sum assured, x the attained age in the
//     policy year starting (issue age + policy months completed / 12), and
//     leaves the fund (so the fund is then the guaranteed fund), at most the
//     fund free of any loan collateral: the rest stays in the fund and is
//     measured again at the next conversion. With
//     credited_to_fund it stays in the fund (no increased sum assured): the
//     bank-channel single-premium design, whose death benefit floor at the
//     fund does the work; excess is then reported, not converted, and is
//     the fund's whole excess over the guaranteed fund since the valuation
//     date.
//   - Death benefit, at τ: the fund's, from the account value module on the
//     base SA, plus the increased SA's face. The fund's is, with db_option A
//     (level, the default), the greater of base SA and fund ×
//     death_benefit_fund_factor; with B (increasing, fund_plus_sa), base SA +
//     fund (and at least fund × factor). The fund is charged COI on its own
//     NAR only: the fund's death benefit at the start of the month less the
//     fund, never below 0 (base SA − fund with a factor of 1, option A). The
//     increased SA is not charged COI: its purchase rate, a net single
//     premium, already pays for its mortality. C is not supported.
//   - Surrender: the fund's surrender value, the fund less a surrender charge
//     (surrender_charge_by_policy_year, a share of the fund, as an FDA's; or
//     surrender_charge_per_1,000 of base SA by issue age and policy year, as
//     a UL's, never below 0), times surrender_value_factor_while_paying in
//     the premium-paying period (policy months below pay_years × 12; never
//     for a single premium): ScaledWhilePaying. With a
//     market_value_adjustment, the fund is adjusted before the surrender
//     charge, as an FDA's (MarketValueAdjusted on the fund account: the
//     loan's collateral, if any, is not adjusted), and the paying-period
//     factor applies to the adjusted value; its period is the accumulation
//     rate's guarantee period (period_months, when given, must equal it),
//     and I is the accumulation rate declared for the period in progress
//     (a record's credited_rate for the period at the valuation date). On top,
//     the increased SA's cash value, increased SA × pua_cash_value_rate (the
//     purchase table by default) at τ: linear between the rate at the start and the end of
//     the month, as a participating policy's PUAs (dividends.go). The factor
//     and the MVA apply to the fund's value only: the increased SA is a
//     guaranteed paid-up benefit. Death benefits and partial withdrawals
//     are never adjusted.
//   - Decrements: deaths at the basis' mortality, then surrenders at
//     lapse_by_policy_year, at τ. The increased SA dies and lapses with its
//     policy. Premium persistency is not modeled: a fixed-premium contract
//     whose premium is missed lapses.
//   - Premiums: the record's modal premium by its mode over pay_years, or a
//     single premium. The premium load applies to every premium, a single
//     one included (the bank-channel products' initial charge), through the
//     premium module's front-end load (PremiumPattern.SingleCharges).
//   - Whole life: no maturity (the module's MaturityAge is 0).
//   - Commissions and expenses as for every account value product: on
//     premium paid, the % of AV rates (on the fund), all at τ.
//
// Results: the standard columns, with AccountValueBOM and AccountValue the
// fund plus the increased SA's cash value (what the account_value reserve
// method holds; the fund alone is ISWLFlows.Fund), CashValue and
// CashValueInForce the surrender value with the increased SA's cash value,
// Face the base SA, DeathBenefit the fund's death benefit plus the
// increased SA, and NetAmountAtRisk, COICharges and CorridorBinding (the
// fund floor) the fund's; CashFlows.Par with the increased SA as paid-up
// additions (PUAFace, PUAPurchased, DividendsToPUA for the excess converted,
// PUADeathBenefits inside DeathBenefits, PUACashValue, PUASurrenders inside
// Surrenders), so the par outputs and aggregation apply; and CashFlows.ISWL.
//
// Not modeled: dividends (an ISWL basis with a dividends block is an
// error), reduced paid-up on lapse (rpu_on_lapse true is an error),
// foreign exchange (one currency per run), and account-type UL variants
// (those are product ul). Policy loans are loans.go's, with the collateral
// inside the fund the excess interest is measured on, and the increased
// SA's cash value loanable with the fund's.

import (
	"errors"
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// iswlRounding is the share of the fund an excess must exceed to be one:
// the fund and the guaranteed fund are rolled by different sums, so at the
// same rate they can differ by rounding.
const iswlRounding = 1e-12

// ISWL account names, as they appear in results.
const (
	iswlFund       = "fund"
	iswlGuaranteed = "guaranteed_fund"
)

// ISWLTerms are an ISWL policy's in-force values beyond its base sum assured
// (Face), fund (AccountValue.Value), credited rate (AccountValue.CreditedRate)
// and death benefit option (UniversalLife.DBOption): the guaranteed fund per
// policy at the valuation date (nil: the fund), and the increased sum
// assured per policy then.
type ISWLTerms struct {
	GuaranteedFund *float64
	IncreasedFace  float64
}

// validateISWL checks an ISWL policy's own fields.
func (mp *ModelPoint) validateISWL() error {
	if mp.UniversalLife.DBOption == DBReturnOfPremium {
		return fieldErr(fmt.Errorf("%s: death benefit option C is not supported for product iswl (A level, or B fund plus sum assured)", mp.ID), "db_option")
	}
	if err := yamlx.NonNegative(mp.ID+": increased_face", mp.ISWL.IncreasedFace); err != nil {
		return fieldErr(err, "increased_face")
	}
	// The guaranteed fund is a signed notional account: deductions can take
	// it below zero even while the real policy fund stays positive.
	if g := mp.ISWL.GuaranteedFund; g != nil && (math.IsNaN(*g) || math.IsInf(*g, 0)) {
		return fieldErr(fmt.Errorf("%s: guaranteed_fund = %v must be finite", mp.ID, *g), "guaranteed_fund")
	}
	return nil
}

// FundConversion is the account value module's ISWL hook
// (AccountValueBasis.Conversion): it takes value out of the fund. At the end
// of each policy month the contract stays in force, after the month's
// crediting (and any rebalancing), the module calls MonthEnd with the
// per-policy month-end value of the fund (the fixed, indexed and separate
// accounts with any loan collateral), of the part of it free to take (the
// accounts without the collateral) and of each shadow account; MonthEnd
// returns the amount per policy to take out of the fund, at most free
// (taken from the accounts in proportion to their values, and reported as
// a negative transfer). The shadow map is the
// buffer's, reused for the next month and policy: valid only during the
// call; copy what must be kept.
type FundConversion interface {
	MonthEnd(policyMonth int, fund, free float64, shadow map[string]float64) (taken float64)
}

// conversionStep is the ISWL conversion in the account value month loop
// (accountvalue.go, AccountValueBasis.Conversion): at the month-end, after
// any rebalancing, value out of the accounts. Nil for every product but
// ISWL: monthEnd then does nothing.
type conversionStep struct {
	conv   FundConversion
	shadow map[string]float64 // each shadow account at the month-end; kept for the buffer, cleared per policy
}

// start readies the step for a policy.
func (c *conversionStep) start(conv FundConversion) {
	c.conv = conv
	if c.shadow == nil {
		c.shadow = map[string]float64{}
	}
	clear(c.shadow)
}

// monthEnd converts at the month-end of policy month dur, when policies
// stay in force (staying > 0): convertFund, on the real accounts' values
// after any rebalancing (rebalanced) and the collateral at the month-end.
func (c *conversionStep) monthEnd(dur int, staying float64, accts []accountState, realIdx []int, ends []float64, rebalanced bool, collateral float64) {
	if c == nil || staying <= 0 {
		return
	}
	convertFund(c.conv, dur, accts, realIdx, ends, rebalanced, c.shadow, collateral)
}

// convertFund applies the conversion at the month-end of policy month dur:
// ends receives each real account's value after it (filled from the
// accounts unless a rebalancer filled it). The module then sets the accounts
// from ends.
func convertFund(conv FundConversion, dur int, accts []accountState, realIdx []int, ends []float64, rebalanced bool, shadow map[string]float64, collateral float64) {
	fund := 0.0
	for j, k := range realIdx {
		if !rebalanced {
			ends[j] = accts[k].end
		}
		fund += ends[j]
	}
	for k := range accts {
		if accts[k].shadow {
			shadow[accts[k].acct.Name] = accts[k].end
		}
	}
	// Policy loans: the excess interest is measured on the whole fund, the
	// collateral included, and taken from the rest.
	if taken := conv.MonthEnd(dur, fund+collateral, math.Max(fund, 0), shadow); taken > 0 && fund > 0 {
		taken = math.Min(taken, fund)
		for j := range ends {
			ends[j] -= taken * ends[j] / fund
		}
	}
}

// iswlConversion is an ISWL policy's FundConversion: it records, per
// projection month and per policy, the excess interest at each conversion
// point, what it took from the fund (the excess, at most the fund free of
// any loan collateral; what is left stays in the fund and is measured again
// at the next conversion) and the increased SA that bought.
type iswlConversion struct {
	dur0, issueAge int
	lastAge        int                   // the policy's last attainable age: a purchase rate past the table's ages is read at it
	monthly        bool                  // convert every month-end, not only at anniversaries
	convert        bool                  // buy increased SA (paid_up_additions)
	purchase       *assumptions.AgeRates // checked over the projection's ages before it runs
	// stock is the excess (fund − guaranteed fund) at each month-end, and
	// excess the month's flow: the stock less what was left of it after
	// the month before (carry: the stock then, less what a conversion took).
	stock, excess, taken []float64
	bought               []float64
	carry                float64
	// face is the increased SA per policy bought so far: at the start of
	// the month being projected.
	face float64
}

func (c *iswlConversion) MonthEnd(dur int, fund, free float64, shadow map[string]float64) (taken float64) {
	t := dur - c.dur0
	x := excessOver(fund, shadow[iswlGuaranteed])
	c.stock[t], c.excess[t], c.carry = x, x-c.carry, x
	if !iswlConversionDue(c.monthly, dur) {
		return 0
	}
	if !c.convert || x == 0 {
		return 0
	}
	taken = math.Min(x, free)
	if taken <= 0 {
		return 0
	}
	rate := rateUpTo(c.purchase, c.issueAge+(dur+1)/12, c.lastAge)
	c.taken[t], c.bought[t] = taken, taken/rate
	c.face += c.bought[t]
	c.carry = x - taken
	return taken
}

// iswlConversionDue selects the policy month-ends at which excess can buy increased face.
func iswlConversionDue(monthly bool, dur int) bool { return monthly || (dur+1)%12 == 0 }

// excessOver is the fund's excess over the guaranteed fund, per policy: 0
// unless above iswlRounding of the fund (the two are rolled by different
// sums, so a fund at the guaranteed rate can differ in the last digits).
func excessOver(fund, guaranteed float64) float64 {
	if x := fund - guaranteed; x > iswlRounding*fund {
		return x
	}
	return 0
}

// ScaledWhilePaying is a cash value times Factor at the points in the
// premium-paying period (policy months below PayMonths), and as it is
// after: the low-surrender-value design (低解約返戻金型). It works at an
// account value contract's points: at τ of each month (the policy month it
// is in), and at the month-ends (the policy month starting then).
type ScaledWhilePaying struct {
	Label     string // "" names it after the cash value it scales
	Of        CashValue
	Factor    float64
	PayMonths int
}

func (s ScaledWhilePaying) Name() string {
	if s.Label != "" || s.Of == nil {
		return orDefault(s.Label, "scaled while paying")
	}
	return s.Of.Name() + " scaled while paying"
}

func (s ScaledWhilePaying) Parts() []CashValue { return []CashValue{s.Of} }

func (s ScaledWhilePaying) Validate() error {
	var errs []error
	if s.Of == nil {
		errs = append(errs, errors.New("give the cash value to scale"))
	}
	errs = append(errs,
		yamlx.Unit("factor", s.Factor),
		yamlx.NonNegativeInt("premium-paying months", s.PayMonths))
	return errors.Join(errs...)
}

func (s ScaledWhilePaying) Values(ctx *CashValueContext) ([]float64, error) {
	v, err := ctx.Value(s.Of)
	if err != nil {
		return nil, err
	}
	out := ctx.newValues()
	copy(out, v)
	for t := range out {
		if ctx.policyMonth(t) < s.PayMonths {
			out[t] *= s.Factor
		}
	}
	return out, nil
}

// ISWL cash value names, as they appear in results.
const (
	iswlCashValuePct  = "fund less surrender charge"
	iswlCashValue1000 = "fund less surrender charge per 1,000"
	iswlCashValueMVA  = "fund with mva less surrender charge"
)

// iswlBases builds the account value and cash value bases for one ISWL
// policy, at the run's cash flow timing tau, with its conversion.
func iswlBases(w *assumptions.PolicyISWL, mp *ModelPoint, tau float64, conv FundConversion) (AccountValueBasis, CashValueBasis) {
	// ISWL's table is annual ÷ 12 and has no rating or flat extra (its
	// block has none).
	coi := newCOITable(w.COITable, w.COIScalar, w.COIAdditive, assumptions.COIAnnualDividedBy12, 0, 0)
	load := w.PremiumLoad // on every premium, a single one included (iswlPremium)
	avb := AccountValueBasis{
		Accounts: []Account{
			{Name: iswlFund, Kind: FixedAccount, PremiumAllocation: 1, Crediting: creditingRate(w.AccumulationRate, mp.AccountValue.CreditedRate)},
			{Name: iswlGuaranteed, Kind: ShadowAccount, PremiumAllocation: 1, Crediting: FixedRate{ByPolicyYear: []float64{w.GuaranteedRate}},
				Shadow: &ShadowCharges{PremiumLoadByPolicyYear: load, PctOfAV: w.PctOfFundAnnual, PolicyFee: w.PolicyFeeMonthly * 12, COITable: coi, PolicyNAR: true}},
		},
		MEFee:     w.PctOfFundAnnual,
		PolicyFee: w.PolicyFeeMonthly * 12,
		COITable:  coi,
		Timing:    tau,
		// The same contract steps as UL: the premium and deductions at the
		// monthiversary, the exits at τ (USL02_1 Phase 2).
		ContractAtMonthiversary: true,
		InterestRates:           w.InterestRates,
		Scenario:                w.Scenario,
		DeathBenefit:            DeathBenefitBasis{Corridor: RatesByAge{Rates: []float64{w.DeathBenefitFundFactor}}},
		Conversion:              conv,
	}
	var paid CashValue = SurrenderValue{Label: iswlCashValuePct, SurrenderCharge: w.SurrenderCharge}
	if m := w.MVA; m != nil { // the loader refuses it with a per 1,000 charge
		paid = MarketValueAdjusted{Label: iswlCashValueMVA, SurrenderCharge: w.SurrenderCharge, Accounts: []string{iswlFund},
			PeriodMonths: m.PeriodMonths, Renews: m.Renews, Credited: iswlFund, Market: m.Market, Floor: m.Floor, Cap: m.Cap}
	}
	if w.SurrenderChargePer1000 != nil {
		paid = SurrenderChargePer1000{Label: iswlCashValue1000, Table: w.SurrenderChargePer1000, Face: mp.Face}
	}
	payMonths := 0
	if mp.PremiumMode != Single {
		payMonths = mp.PayYears * 12
	}
	return avb, CashValueBasis{Paid: ScaledWhilePaying{Of: paid, Factor: w.SurrenderValueFactorWhilePaying, PayMonths: payMonths}}
}

// iswlPremium is the premium pattern for an ISWL policy: the basis' premium
// block (or the modal premium), with the ISWL premium load as its front-end
// load, on a single premium too.
func iswlPremium(w *assumptions.PolicyISWL, p *PremiumPattern) *PremiumPattern {
	var out PremiumPattern
	if p != nil {
		out = *p
	}
	out.FrontEndLoad, out.SingleCharges, out.OnePayYear = w.PremiumLoad, true, true
	out.FrontEndLoadIndex = assumptions.ListIndex{} // the ISWL load reads by policy year
	return &out
}

// checkISWLTables checks the PUA tables cover every attained age the
// projection reads: the purchase rate at the ages bought at (when excess
// buys increased SA), and the cash value rate from the projection start to
// its end (when the policy can hold increased SA); in both, no age past the
// policy's last attainable age (lastAge, A8): an age past it the table does
// not give is read at it (rateUpTo; past it every policy left dies in the
// month).
func (e *Engine) checkISWLTables(mp *ModelPoint, w *assumptions.PolicyISWL, lastAge int) error {
	if e.n == 0 {
		return nil
	}
	convert := w.Increase == assumptions.ISWLPaidUpAdditions
	var errs []error
	if convert {
		lastChecked := -1
		for t := 0; t < e.n; t++ {
			dur := mp.DurationMonths + t
			if !iswlConversionDue(w.Conversion == assumptions.ISWLConvertMonthly, dur) {
				continue
			}
			age := min(mp.IssueAge+(dur+1)/12, lastAge)
			if age == lastChecked {
				continue
			}
			lastChecked = age
			if _, err := w.PUAPurchaseRate.Rate(age); err != nil {
				errs = append(errs, fmt.Errorf("PUA purchase rate table %w", err))
			}
		}
	}
	if convert || mp.ISWL.IncreasedFace > 0 {
		if w.PUACashValueRate == nil {
			return fmt.Errorf("%s: increased_face needs %s.pua_cash_value_rate (or pua_purchase_rate) for its cash value", mp.ID, "interest_sensitive_whole_life")
		}
		for _, age := range []int{mp.IssueAge + mp.DurationMonths/12, mp.IssueAge + (mp.DurationMonths+e.n)/12} {
			if _, err := w.PUACashValueRate.Rate(min(age, lastAge)); err != nil {
				errs = append(errs, fmt.Errorf("PUA cash value rate table %w", err))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("%s: interest_sensitive_whole_life: %w", mp.ID, err)
	}
	return nil
}

// rateUpTo is a PUA table's rate at an age, or, when the table stops
// before it, at the last attainable age (lastAge) where the age is past it;
// checkISWLTables checked the table has that one.
func rateUpTo(r *assumptions.AgeRates, age, lastAge int) float64 {
	x, err := r.Rate(age)
	if err != nil && age > lastAge {
		x, _ = r.Rate(lastAge)
	}
	return x
}

// ISWLFlows are an ISWL policy's own columns, one value per projection
// month, for all policies: the fund and the guaranteed fund at the
// month-end (after any conversion), the excess interest at each conversion
// point (converted into increased SA, or with credited_to_fund left in the
// fund), the increased SA in force at the start of the month, the fund's
// credited rate and the COI charged to the fund.
type ISWLFlows struct {
	Fund, GuaranteedFund, ExcessInterest, IncreasedFace, CreditedRate, COICharges []float64
	// ExcessInterestCumulative is the fund's excess over the guaranteed fund
	// at the month-end (what a conversion converts, or under
	// credited_to_fund the whole excess so far); ExcessInterest the month's
	// part of it. IncreasedFaceCVChange is the change over the month in the
	// increased SA's cash value in force (in the account value columns).
	ExcessInterestCumulative, IncreasedFaceCVChange []float64
}

// iswlFlowCols are ISWLFlows' monthly columns.
var iswlFlowCols = colSet[ISWLFlows]{
	{"Fund", func(i *ISWLFlows) *[]float64 { return &i.Fund }, nil},
	{"GuaranteedFund", func(i *ISWLFlows) *[]float64 { return &i.GuaranteedFund }, nil},
	{"ExcessInterest", func(i *ISWLFlows) *[]float64 { return &i.ExcessInterest }, nil},
	{"IncreasedFace", func(i *ISWLFlows) *[]float64 { return &i.IncreasedFace }, nil},
	{"CreditedRate", func(i *ISWLFlows) *[]float64 { return &i.CreditedRate }, nil},
	{"COICharges", func(i *ISWLFlows) *[]float64 { return &i.COICharges }, nil},
	{"ExcessInterestCumulative", func(i *ISWLFlows) *[]float64 { return &i.ExcessInterestCumulative }, nil},
	{"IncreasedFaceCVChange", func(i *ISWLFlows) *[]float64 { return &i.IncreasedFaceCVChange }, nil},
}

func (f *ISWLFlows) clone() *ISWLFlows { return cloneFlows(f, iswlFlowCols) }

// ISWLAggregate holds an ISWL group's totals by month: the fund and
// guaranteed fund at the month-end, the excess interest and the increased SA
// in force at the start of the month.
type ISWLAggregate struct {
	Fund, GuaranteedFund, ExcessInterest, IncreasedFace []float64
	ExcessInterestCumulative, IncreasedFaceCVChange     []float64
}

// iswlAggCols are ISWLAggregate's monthly columns.
var iswlAggCols = colSet[ISWLAggregate]{
	{"Fund", func(i *ISWLAggregate) *[]float64 { return &i.Fund }, nil},
	{"GuaranteedFund", func(i *ISWLAggregate) *[]float64 { return &i.GuaranteedFund }, nil},
	{"ExcessInterest", func(i *ISWLAggregate) *[]float64 { return &i.ExcessInterest }, nil},
	{"IncreasedFace", func(i *ISWLAggregate) *[]float64 { return &i.IncreasedFace }, nil},
	{"ExcessInterestCumulative", func(i *ISWLAggregate) *[]float64 { return &i.ExcessInterestCumulative }, nil},
	{"IncreasedFaceCVChange", func(i *ISWLAggregate) *[]float64 { return &i.IncreasedFaceCVChange }, nil},
}

// iswlPairs add a policy's ISWL columns into the group's.
var iswlPairs = pairsByName(iswlAggCols, iswlFlowCols)

// addISWL adds a policy's ISWL columns into the aggregate (nothing for
// another product).
func (a *Aggregate) addISWL(f *ISWLFlows) {
	if f == nil {
		return
	}
	iswlPairs.add(orNew(&a.ISWL, a.Len(), iswlAggCols), f)
}

// mergeISWL adds another aggregate's ISWL totals into this one.
func (a *Aggregate) mergeISWL(o *ISWLAggregate) {
	if o == nil {
		return
	}
	iswlAggCols.add(orNew(&a.ISWL, a.Len(), iswlAggCols), o)
}

// projectISWL projects an interest-sensitive whole life policy into cf.
// mp.DurationMonths is set.
func (e *Engine) projectISWL(mp ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (Summary, error) {
	w := pb.ISWL
	if w == nil {
		return Summary{}, fmt.Errorf("%s: product iswl needs interest_sensitive_whole_life", mp.ID)
	}
	if mp.UniversalLife.DBOption == "" {
		mp.UniversalLife.DBOption = DBLevel
	}
	lastAge := contractTableLastAge(pb, mp.IssueAge) // the PUA tables are read at most at it
	if err := e.checkISWLTables(&mp, w, lastAge); err != nil {
		return Summary{}, err
	}
	mp.Premium = iswlPremium(w, mp.Premium)
	n := e.n
	conv := &iswlConversion{dur0: mp.DurationMonths, issueAge: mp.IssueAge, lastAge: lastAge, monthly: w.Conversion == assumptions.ISWLConvertMonthly,
		convert: w.Increase == assumptions.ISWLPaidUpAdditions, purchase: w.PUAPurchaseRate,
		stock: make([]float64, n), excess: make([]float64, n), taken: make([]float64, n), bought: make([]float64, n), face: mp.ISWL.IncreasedFace}
	avb, cvb := iswlBases(w, &mp, e.tau, conv)
	e.runSettings(&avb)
	guaranteed := mp.AccountValue.Value
	if g := mp.ISWL.GuaranteedFund; g != nil {
		guaranteed = *g
	}
	conv.carry = excessOver(mp.AccountValue.Value, guaranteed) // the excess at the valuation date is not the first month's
	values := map[string]float64{iswlFund: mp.AccountValue.Value, iswlGuaranteed: guaranteed}
	cv := func(age int) float64 { return rateUpTo(w.PUACashValueRate, age, lastAge) } // checked in checkISWLTables
	// A policy loan's opening balance may be against the increased
	// SA's cash value at the valuation date as well as the fund.
	pua := 0.0
	if conv.face > 0 {
		pua = conv.face * cv(mp.IssueAge+mp.DurationMonths/12)
	}
	if err := e.setAVLoans(&mp, pb.PolicyLoans, &avb, cvb, values, pua); err != nil { // policy loans (loans.go)
		return Summary{}, err
	}
	tau := avb.Timing
	if l, ok := avb.Loans.(*NoRepaymentLoans); ok {
		// The increased SA's cash value at τ is loanable with the fund's.
		l.SetMore(func(dur int) float64 {
			if conv.face == 0 {
				return 0
			}
			return conv.face * ((1-tau)*cv(mp.IssueAge+dur/12) + tau*cv(mp.IssueAge+(dur+1)/12))
		})
	}
	c := CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: mp,
		AccountValues: values, DBOption: mp.UniversalLife.DBOption}}
	res, err := e.runAV(c, avb, cvb, pb, cf)
	if err != nil {
		return Summary{}, err
	}
	f := &res.AccountValue.Flows
	fund, gfund := &f.Accounts[0], &f.Accounts[1]
	p, x := reuse(&cf.Par, n, parFlowCols), reuse(&cf.ISWL, n, iswlFlowCols)
	parFlowCols.clear(p)
	inc := make([]float64, n+1) // increased SA per policy at the start of each month, and after the last
	inc[0] = mp.ISWL.IncreasedFace
	for t := 0; t < n; t++ {
		inc[t+1] = inc[t] + conv.bought[t]
	}
	if e.rollAt > 0 {
		cf.RolledAV.IncreasedFace = inc[e.rollAt]
	}
	// The increased SA's cash value per policy at τ in month t (0 with none).
	cvTau := func(t int) float64 {
		if inc[t] == 0 {
			return 0
		}
		dur := mp.DurationMonths + t
		return inc[t] * ((1-tau)*cv(mp.IssueAge+dur/12) + tau*cv(mp.IssueAge+(dur+1)/12))
	}
	// The base columns as UL writes them (face, net amount at risk, corridor
	// binding, maturities, surrenders and cash values); the loop adds the
	// increased SA's amounts to them.
	e.writeULColumns(cf, &res)
	for t := 0; t < n; t++ {
		dur := mp.DurationMonths + t
		lives, deaths := f.InForce[t], f.Deaths[t]
		lapses := f.Surrenders[t] + f.ZeroAVLapses[t]
		stay := f.staying(t)
		cvEnd := 0.0 // the increased SA's cash value per policy at the month-end
		if inc[t+1] > 0 {
			cvEnd = inc[t+1] * cv(mp.IssueAge+(dur+1)/12)
		}
		cvStart := 0.0
		if inc[t] > 0 {
			cvStart = inc[t] * cv(mp.IssueAge+dur/12)
		}
		p.PUAFace[t] = lives * inc[t]
		p.PUAPurchased[t] = stay * conv.bought[t]
		p.DividendsToPUA[t] = stay * conv.taken[t]
		p.PUADeathBenefits[t] = deaths * inc[t]
		p.PUASurrenders[t] = lapses * cvTau(t)
		p.PUACashValue[t] = cvEnd
		x.Fund[t], x.GuaranteedFund[t] = fund.AVEnd[t], gfund.AVEnd[t]
		if pb.PolicyLoans != nil { // policy loans: the fund includes its collateral
			x.Fund[t] = f.Total.AVEnd[t]
		}
		x.ExcessInterest[t], x.ExcessInterestCumulative[t] = stay*conv.excess[t], stay*conv.stock[t]
		x.IncreasedFaceCVChange[t] = stay*cvEnd - lives*cvStart
		x.IncreasedFace[t] = p.PUAFace[t]
		x.CreditedRate[t], x.COICharges[t] = fund.CreditedRate[t], f.Total.COI[t]

		// The increased SA pays its face on death, on top of the fund's
		// death benefit.
		cf.DeathBenefit[t] = f.DeathBenefit[t] + inc[t]
		cf.DeathBenefitBOM[t] = f.DeathBenefitBOM[t] + inc[t]
		cf.DeathBenefits[t] = f.DeathBenefits[t] + p.PUADeathBenefits[t]
		// The increased SA's cash value and surrenders, on top of the
		// fund's (writeSurrenders), and the cash value in force on both.
		cf.CashValue[t] += cvTau(t)
		cf.CashValueEOM[t] += cvEnd
		cf.CashValueBOM[t] += cvStart
		cf.Surrenders[t] += p.PUASurrenders[t]
		cf.fullSurrenders[t] += p.PUASurrenders[t]
		cf.CashValueInForce[t] = stay * cf.CashValueEOM[t]
		cf.AccountValueBOM[t] += lives * cvStart
		cf.AccountValue[t] += stay * cvEnd
	}
	e.writeAVLoans(cf, f, &mp, pb.PolicyLoans)
	if e.lapsesAtHorizon() { // lapse_at_horizon (horizon.go): the increased SA's cash value paid, a memo
		cf.horizon.puaCV = f.staying(n-1) * p.PUACashValue[n-1]
	}
	sum := avSummary(pb, &res)
	// The policy's value at the projection start, as the account_value
	// reserve and the par aggregates read it: the fund plus the increased
	// SA's cash value, and the increased SA as its PUA face. The increased
	// SA's cash value is in the opening cash value too.
	if inc[0] > 0 {
		pua := inc[0] * cv(mp.IssueAge+mp.DurationMonths/12)
		sum.ModelPoint.AccountValue.Value += pua
		sum.OpeningCashValue += mp.PolicyCount * pua
	}
	sum.ModelPoint.Participating.PUAFace = inc[0]
	return sum, nil
}
