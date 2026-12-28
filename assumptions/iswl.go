package assumptions

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// InterestSensitiveWholeLife holds the contract terms of an
// interest-sensitive whole life policy (ISWL, 積立利率変動型終身保険):
// fixed-premium whole life whose policy fund accrues at a declared or
// scenario-linked accumulation rate with a guaranteed minimum, and whose
// interest above the guaranteed basis buys increased sum assured (増加保険金)
// as paid-up additions (projection/iswl.go). Only product iswl takes it. In
// YAML:
//
//	interest_sensitive_whole_life:
//	  accumulation_rate: { guarantee_months: 12, stub: {rate: 0.025}, issue: {tenor: 10y, spread: -0.005},
//	                       renewal: {tenor: 10y, spread: -0.005}, floor: 0.015 }  # as account_value.crediting
//	  guaranteed_rate: 0.015                        # the guaranteed basis
//	  coi: {table: ../tables/iswl_coi.csv, scalar: 1.0}   # select & ultimate, per 1,000 a year; scalar optional
//	  premium_load_by_policy_year: [0.05]
//	  policy_fee_monthly: 0.0
//	  pct_of_fund_annual: 0.0
//	  increase: paid_up_additions                   # optional: paid_up_additions (default) or credited_to_fund
//	  conversion: annual                            # optional: annual (default) or monthly
//	  pua_purchase_rate: {table: ../tables/pua_purchase.csv}   # per 1 of increased SA, by attained age
//	  pua_cash_value_rate: {table: ../tables/pua_cv.csv}       # optional; default the purchase table
//	  death_benefit_fund_factor: 1.0                # optional; default 1
//	  surrender_charge_by_policy_year: [0.05, 0.04, 0.03, 0.02, 0.01]   # or surrender_charge_per_1000: {table: ...}
//	  surrender_value_factor_while_paying: 1.0      # optional; default 1 (0.70 for a low-cash-value design)
//	  rpu_on_lapse: false                           # optional; true is not yet supported
//	  market_value_adjustment:                      # optional; default none
//	    market_rate: {tenor: 10y, spread: 0.0}      # J, as account_value.market_value_adjustment
//	    period_months: 120                          # optional; must be accumulation_rate.guarantee_months
//	    renews: true                                # optional; default true (the rate is re-declared every period)
//	    floor: -0.30                                # optional; default none
//	    cap: 0.30                                   # optional; default none
//	    formula: default                            # optional; only default ((1 + I) / (1 + J))^N − 1
//
// The accumulation rate, COI table and scalar, charges, PUA tables,
// surrender charges and the paying-period factor can vary by policy like
// any other assumption; the rest is one value for the line. Rates by policy
// year repeat their last value, and an empty list is none. With increase
// paid_up_additions, the guaranteed rate must be the accumulation rate's
// floor, so the fund never falls below the guaranteed fund.
//
// The market value adjustment is the FDA's (AVMarketValueAdjustment), on
// the fund's surrender value only (projection/iswl.go); it can vary by
// policy. It compares the accumulation rate declared for the guarantee
// period in progress with the market rate. Its period is the accumulation
// rate's guarantee period (period_months, when given, must equal it), and
// it renews unless it says renews: false. It needs a share-of-fund surrender charge
// (surrender_charge_by_policy_year): with surrender_charge_per_1000 it is
// not yet supported. The Japanese exemption on the rate reference date and
// other formulas are hooks: a formula other than default is an error.
type InterestSensitiveWholeLife struct {
	// InterestRates is the interest rate scenario file an accumulation rate
	// with a tenor reads; nil when the block names none. Scenario is
	// numbered from 1.
	InterestRates *scenarios.InterestRates
	Scenario      int
	// AccumulationRate is the fund's credited rate, declared every
	// guarantee period (the FDA crediting rules).
	AccumulationRate Varying[AVCrediting]
	// GuaranteedRate credits the guaranteed fund (annual effective);
	// PolicyISWL.GuaranteedRate per policy.
	GuaranteedRate Varying[float64]
	// COITable holds the cost of insurance rates on the guaranteed basis,
	// annual per 1,000 of net amount at risk; COIScalar multiplies them.
	COITable  Varying[*SelectUltimateTable]
	COIScalar Varying[float64]
	// COIAdditive is added to the annual COI rate, per 1 of net amount at
	// risk, after the scalar; 0 when the file leaves it out.
	COIAdditive Varying[float64]
	// Charges: a share of each premium by policy year (a single premium's
	// too), a fee per policy per month, and an annual share of the fund.
	PremiumLoad      Varying[[]float64]
	PolicyFeeMonthly Varying[float64]
	PctOfFundAnnual  Varying[float64]
	// Increase is what the excess interest does (ISWLPaidUpAdditions or
	// ISWLCreditedToFund), and Conversion when it is converted (annual, at
	// policy anniversaries, or monthly).
	Increase   string
	Conversion string
	// PUAPurchaseRate is the single premium per 1 of increased sum assured
	// by attained age; PUACashValueRate its cash value per 1 (nil entries:
	// the purchase table).
	PUAPurchaseRate  Varying[*AgeRates]
	PUACashValueRate Varying[*AgeRates]
	// DeathBenefitFundFactor floors the death benefit at the fund × factor
	// (at least 1); PolicyISWL.DeathBenefitFundFactor per policy.
	DeathBenefitFundFactor Varying[float64]
	// The surrender charge: a share of the fund by policy year
	// (SurrenderCharge), or, when SurrenderChargePer1000 has a table, per
	// 1,000 of base sum assured by issue age and policy year.
	SurrenderCharge        Varying[[]float64]
	SurrenderChargePer1000 Varying[*SurrenderChargeTable]
	HasSurrenderPer1000    bool
	// SurrenderValueFactorWhilePaying scales the fund's surrender value
	// during the premium-paying period (a low-cash-value design, 低解約返戻金型);
	// 1 after it.
	SurrenderValueFactorWhilePaying Varying[float64]
	// MVA is the market value adjustment on the fund's surrender value; the
	// zero Varying (no market_value_adjustment block) has none. A
	// PeriodMonths of 0 follows the accumulation rate's guarantee period
	// (filled in by For).
	MVA Varying[*AVMarketValueAdjustment]
}

// What an ISWL's excess interest does.
const (
	ISWLPaidUpAdditions = "paid_up_additions" // buys increased sum assured
	ISWLCreditedToFund  = "credited_to_fund"  // stays in the fund
)

// When an ISWL's excess interest is converted.
const (
	ISWLConvertAnnual  = "annual"
	ISWLConvertMonthly = "monthly"
)

// PolicyISWL is the ISWL basis resolved for one policy.
type PolicyISWL struct {
	*InterestSensitiveWholeLife
	AccumulationRate                AVCrediting
	COITable                        *SelectUltimateTable
	COIScalar                       float64
	COIAdditive                     float64 // annual, per 1 of NAR
	PremiumLoad                     RepeatingVector
	PolicyFeeMonthly                float64
	PctOfFundAnnual                 float64
	PUAPurchaseRate                 *AgeRates // nil with increase credited_to_fund
	PUACashValueRate                *AgeRates // the purchase table when the block gives none
	SurrenderCharge                 EndingVector
	SurrenderChargePer1000          *SurrenderChargeTable // nil: the charge is SurrenderCharge
	SurrenderValueFactorWhilePaying float64
	MVA                             *AVMarketValueAdjustment // nil means none; its period filled in
	GuaranteedRate                  float64
	DeathBenefitFundFactor          float64
}

// For resolves the varying terms for a policy.
func (w *InterestSensitiveWholeLife) For(p Policy) (*PolicyISWL, error) {
	out := &PolicyISWL{InterestSensitiveWholeLife: w}
	var errs [14]error
	out.GuaranteedRate, errs[12] = w.GuaranteedRate.For(p)
	out.DeathBenefitFundFactor, errs[13] = w.DeathBenefitFundFactor.For(p)
	out.AccumulationRate, errs[0] = w.AccumulationRate.For(p)
	out.COITable, errs[1] = w.COITable.For(p)
	if errs[1] == nil {
		out.COITable, errs[1] = out.COITable.ForPolicy(w.COITable.Key(), p)
	}
	out.COIScalar, errs[2] = w.COIScalar.For(p)
	var errAdd error
	if out.COIAdditive, errAdd = w.COIAdditive.For(p); errAdd != nil {
		return nil, errAdd
	}
	out.PremiumLoad, errs[3] = w.PremiumLoad.For(p)
	out.PolicyFeeMonthly, errs[4] = w.PolicyFeeMonthly.For(p)
	out.PctOfFundAnnual, errs[5] = w.PctOfFundAnnual.For(p)
	out.PUAPurchaseRate, errs[6] = w.PUAPurchaseRate.For(p)
	out.PUACashValueRate, errs[7] = w.PUACashValueRate.For(p)
	out.SurrenderCharge, errs[8] = w.SurrenderCharge.For(p)
	out.SurrenderChargePer1000, errs[9] = w.SurrenderChargePer1000.For(p)
	out.SurrenderValueFactorWhilePaying, errs[10] = w.SurrenderValueFactorWhilePaying.For(p)
	out.MVA, errs[11] = w.MVA.For(p)
	if err := errors.Join(errs[:]...); err != nil {
		return nil, err
	}
	if !w.GuaranteedRate.IsFlat() { // one guaranteed rate is checked against every floor at load (validate)
		if err := w.checkFloor(out.AccumulationRate, out.GuaranteedRate); err != nil {
			return nil, err
		}
	}
	out.PUAPurchaseRate, errs[0] = out.PUAPurchaseRate.For(p)
	out.PUACashValueRate, errs[1] = out.PUACashValueRate.For(p)
	out.SurrenderChargePer1000, errs[2] = out.SurrenderChargePer1000.For(p)
	if err := errors.Join(errs[:3]...); err != nil {
		return nil, err
	}
	if m := out.MVA; m != nil && m.PeriodMonths == 0 { // the period follows the guarantee period
		c := *m
		c.PeriodMonths = out.AccumulationRate.GuaranteeMonths
		out.MVA = &c
	} else if m != nil {
		if err := samePeriod(iswlKey+".market_value_adjustment", m.PeriodMonths, iswlKey+".accumulation_rate.guarantee_months", out.AccumulationRate.GuaranteeMonths); err != nil {
			return nil, err
		}
	}
	out.PUACashValueRate = puaCashValue(out.PUAPurchaseRate, out.PUACashValueRate)
	return out, nil
}

type iswlFile struct {
	AccumulationRate *Varying[creditingFile] `yaml:"accumulation_rate"`
	GuaranteedRate   *Varying[float64]       `yaml:"guaranteed_rate" blank:"The common accumulation rate floor, or 0 for policy-dependent floors." blankclass:"rate" blankfrom:"interest_sensitive_whole_life.accumulation_rate.floor"`
	COI              *struct {
		Table    *Varying[tableRef] `yaml:"table"`
		Scalar   *Varying[float64]  `yaml:"scalar" blank:"1" blankclass:"multiplicative"` // optional; default 1
		Additive *Varying[float64]  `yaml:"additive" blank:"0" blankclass:"additive"`     // optional; default 0
	} `yaml:"coi"`
	PremiumLoad                     *Varying[[]float64]   `yaml:"premium_load_by_policy_year" blank:"0" blankclass:"additive"`
	PolicyFeeMonthly                *Varying[float64]     `yaml:"policy_fee_monthly" blank:"0" blankclass:"additive"`
	PctOfFundAnnual                 *Varying[float64]     `yaml:"pct_of_fund_annual" blank:"0" blankclass:"additive"`
	Increase                        *string               `yaml:"increase"`                                                                   // optional; default paid_up_additions
	Conversion                      *string               `yaml:"conversion"`                                                                 // optional; default annual
	PUAPurchaseRate                 *puaTableFile         `yaml:"pua_purchase_rate"`                                                          // required with paid_up_additions
	PUACashValueRate                *puaTableFile         `yaml:"pua_cash_value_rate"`                                                        // optional; default the purchase table
	DeathBenefitFundFactor          *Varying[float64]     `yaml:"death_benefit_fund_factor" blank:"1" blankclass:"multiplicative"`            // optional; default 1
	SurrenderCharge                 *Varying[[]float64]   `yaml:"surrender_charge_by_policy_year" tail:"zero" blank:"0" blankclass:"feature"` // this or surrender_charge_per_1000
	SurrenderChargePer1000          *scTableFile          `yaml:"surrender_charge_per_1000"`
	SurrenderValueFactorWhilePaying *Varying[float64]     `yaml:"surrender_value_factor_while_paying" blank:"1" blankclass:"multiplicative"` // optional; default 1
	RPUOnLapse                      *yesNo                `yaml:"rpu_on_lapse"`                                                              // optional; default false
	MVA                             *Varying[iswlMVAFile] `yaml:"market_value_adjustment"`                                                   // optional; default none
}

// iswlMVAFile is the ISWL's market value adjustment: the FDA's keys
// (mvaFile), with period_months optional (the accumulation rate's
// guarantee period, which it must equal when given), its own blanks
// (ISWLMVABlanks), and formula, which
// names the adjustment's formula (only default for now).
type iswlMVAFile struct {
	Terms   mvaFile `yaml:",inline"`
	Formula *string `yaml:"formula"` // optional; default
}

// ISWLMVABlanks are an ISWL's: it renews, as the rate is re-declared every
// period.
var ISWLMVABlanks = MVABlanks{Formula: MVAStandard, Renews: true}

// iswlMVAFormula is the only formula supported: the FDA's
// ((1 + I) / (1 + J))^N − 1 (projection.MarketValueAdjusted).
const iswlMVAFormula = "default"

// build checks the adjustment; a PeriodMonths of 0 follows the guarantee
// period.
func (f iswlMVAFile) build(key string) (*AVMarketValueAdjustment, error) {
	b := &block{key: key + ".market_value_adjustment"}
	_, err := optionalChoice(f.Formula, b.at("formula"), iswlMVAFormula, iswlMVAFormula)
	b.add(yamlx.Hint(err, "((1 + I) / (1 + J))^N − 1; other formulas are not yet supported, so leave it out or set "+iswlMVAFormula))
	m := f.Terms
	if m.PeriodMonths == nil {
		m.PeriodMonths = new(int) // 0: the accumulation rate's guarantee period
	} else {
		b.add(yamlx.Hint(yamlx.AtLeastInt(b.at("period_months"), *m.PeriodMonths, 1), "leave it out for the guarantee period"))
	}
	out, err := m.build(key, ISWLMVABlanks)
	return out, errors.Join(append(b.errs, err)...)
}

// iswlKey is the block's YAML key.
const iswlKey = "interest_sensitive_whole_life"

// build checks the block; table and interest scenario paths are relative to
// the YAML file at base.
func (f *iswlFile) build(src *scenarioSource, base string) (*InterestSensitiveWholeLife, error) {
	const key = iswlKey
	w := &InterestSensitiveWholeLife{Scenario: 1, Increase: ISWLPaidUpAdditions, Conversion: ISWLConvertAnnual, DeathBenefitFundFactor: Flat(1.0).Named(key + ".death_benefit_fund_factor"),
		COIScalar: Flat(1.0), COIAdditive: Flat(0.0), SurrenderValueFactorWhilePaying: Flat(1.0), SurrenderCharge: Flat([]float64{}),
		SurrenderChargePer1000: Flat[*SurrenderChargeTable](nil), PUAPurchaseRate: Flat(blankPUAPurchase()), PUACashValueRate: Flat[*AgeRates](nil)}
	b := &block{key: key}
	if f.AccumulationRate == nil { // blank: every key of it blank
		f.AccumulationRate = &Varying[creditingFile]{}
		*f.AccumulationRate = Flat(creditingFile{})
	}
	{
		var err error
		w.AccumulationRate, err = mapVarying(f.AccumulationRate.Named(b.at("accumulation_rate")), func(c creditingFile) (AVCrediting, error) { return c.buildAt(b.at("accumulation_rate.")) })
		b.add(err)
	}
	// Blank: the accumulation rate's guaranteed minimum when it is one
	// value, else 0.
	w.GuaranteedRate = orNone(b, f.GuaranteedRate, "guaranteed_rate", blankGuaranteedRate(w.AccumulationRate))
	var coiPaths Varying[string]
	if f.COI != nil {
		if f.COI.Table != nil {
			coiPaths = tablePaths(f.COI.Table).Named(b.at("coi.table"))
		}
		w.COIScalar = optional(b, f.COI.Scalar, "coi.scalar", 1)
		w.COIAdditive = optional(b, f.COI.Additive, "coi.additive", 0).Named(b.at("coi.additive"))
	}
	w.PremiumLoad = orNone(b, f.PremiumLoad, "premium_load_by_policy_year", []float64{})
	w.PolicyFeeMonthly = orNone(b, f.PolicyFeeMonthly, "policy_fee_monthly", 0)
	w.PctOfFundAnnual = orNone(b, f.PctOfFundAnnual, "pct_of_fund_annual", 0)
	w.Increase = choice(b, f.Increase, "increase", w.Increase, ISWLPaidUpAdditions, ISWLCreditedToFund)
	w.Conversion = choice(b, f.Conversion, "conversion", w.Conversion, ISWLConvertAnnual, ISWLConvertMonthly)
	w.DeathBenefitFundFactor = orNone(b, f.DeathBenefitFundFactor, "death_benefit_fund_factor", 1)
	w.SurrenderValueFactorWhilePaying = optional(b, f.SurrenderValueFactorWhilePaying, "surrender_value_factor_while_paying", 1)
	var scPaths Varying[string]
	// A blank per 1,000 table (as the assumption manager writes one not
	// used) is none, and an empty or zero % list beside a table is none.
	sc1000 := f.SurrenderChargePer1000 != nil && f.SurrenderChargePer1000.Table != nil &&
		slices.ContainsFunc(f.SurrenderChargePer1000.Table.Values(), func(p tableRef) bool { return strings.TrimSpace(string(p)) != "" })
	if sc1000 && f.SurrenderCharge != nil && !slices.ContainsFunc(f.SurrenderCharge.Values(), func(xs []float64) bool {
		return slices.ContainsFunc(xs, func(x float64) bool { return x != 0 })
	}) {
		f.SurrenderCharge = nil
	}
	switch {
	case f.SurrenderCharge != nil && sc1000:
		b.add(fmt.Errorf("%s: give surrender_charge_by_policy_year or surrender_charge_per_1000, not both", key))
	case f.SurrenderCharge != nil:
		w.SurrenderCharge = orNone(b, f.SurrenderCharge, "surrender_charge_by_policy_year", []float64{})
	case sc1000:
		scPaths = tablePaths(f.SurrenderChargePer1000.Table).Named(b.at("surrender_charge_per_1000.table"))
		w.HasSurrenderPer1000 = true
	default: // blank: no surrender charge
		w.SurrenderCharge = Flat([]float64{}).Named(b.at("surrender_charge_by_policy_year"))
	}
	if f.RPUOnLapse != nil && bool(*f.RPUOnLapse) {
		b.addf("rpu_on_lapse: reduced paid-up on lapse is not yet supported for product iswl; leave it out or set false")
	}
	purchasePaths, cvPaths := puaPaths(b, f.PUAPurchaseRate, f.PUACashValueRate)
	if f.MVA != nil {
		var err error
		w.MVA, err = mapVarying(f.MVA.Named(b.at("market_value_adjustment")), func(m iswlMVAFile) (*AVMarketValueAdjustment, error) {
			if m.Terms.Market == nil { // blank market rate: no adjustment
				return nil, nil
			}
			return m.build(key)
		})
		b.add(err)
		if sc1000 && f.SurrenderCharge == nil {
			b.addf("market_value_adjustment with surrender_charge_per_1000 is not yet supported: the adjustment applies to the fund before a share-of-fund charge, so give surrender_charge_by_policy_year")
		}
	}
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}

	// Each table file is read once, however many rules use it.
	var err error
	if w.COITable, err = loadCOITables(coiPaths, base, b.at("coi.table")); err != nil {
		return nil, fmt.Errorf("%s.coi.table: %w", key, err)
	}
	if w.HasSurrenderPer1000 {
		if w.SurrenderChargePer1000, err = mapVarying(scPaths, blankAs(cached(base, LoadSurrenderChargeCSV), noSurrenderCharge)); err != nil {
			return nil, fmt.Errorf("%s.surrender_charge_per_1000.table: %w", key, err)
		}
	}
	if purchasePaths.IsSet() || cvPaths.IsSet() {
		purchase, cashValue, err := loadPUARates(key, base, purchasePaths, cvPaths)
		if err != nil {
			return nil, err
		}
		if purchasePaths.IsSet() {
			w.PUAPurchaseRate = purchase
		}
		if cvPaths.IsSet() {
			w.PUACashValueRate = cashValue
		}
	}
	w.InterestRates = loadInterestScenarios(src, &w.Scenario)
	return w, w.validate()
}

func (w *InterestSensitiveWholeLife) validate() error {
	const key = iswlKey
	errs := Check(&w.GuaranteedRate, key+".guaranteed_rate", yamlx.AboveMinusOne)
	pre := key + ".accumulation_rate"
	errs = append(errs, validateFixedAccount(key, pre, w.InterestRates, w.Scenario, &w.AccumulationRate, func(c AVCrediting) error {
		if g := w.GuaranteedRate.Values(); w.GuaranteedRate.IsFlat() && len(g) == 1 { // varied: each policy's, For
			return w.checkFloor(c, g[0])
		}
		return nil
	})...)
	errs = append(errs, NonNegative(&w.COIScalar, key+".coi.scalar")...)
	errs = append(errs, InRange(&w.PctOfFundAnnual, key+".pct_of_fund_annual", 0, 1)...)
	errs = append(errs, InRange(&w.SurrenderValueFactorWhilePaying, key+".surrender_value_factor_while_paying", 0, 1)...)
	errs = append(errs, NonNegative(&w.PolicyFeeMonthly, key+".policy_fee_monthly")...)
	errs = append(errs, Check(&w.PremiumLoad, key+".premium_load_by_policy_year", yamlx.Units)...)
	errs = append(errs, Check(&w.SurrenderCharge, key+".surrender_charge_by_policy_year", yamlx.Units)...)
	errs = append(errs, Check(&w.DeathBenefitFundFactor, key+".death_benefit_fund_factor", func(k string, x float64) error { return yamlx.AtLeast(k, x, 1) })...)
	errs = append(errs, w.validateMVA()...)
	return errors.Join(errs...)
}

// checkFloor checks the accumulation rate's floor is the guaranteed rate
// with increase paid_up_additions, so the fund never falls below the
// guaranteed fund.
func (w *InterestSensitiveWholeLife) checkFloor(c AVCrediting, guaranteed float64) error {
	if w.Increase == ISWLPaidUpAdditions && c.Floor != guaranteed {
		return fmt.Errorf("%s.accumulation_rate.floor = %v must equal guaranteed_rate %v with increase %s, so the fund never falls below the guaranteed fund (or use increase %s)",
			iswlKey, c.Floor, guaranteed, ISWLPaidUpAdditions, ISWLCreditedToFund)
	}
	return nil
}

// validateMVA checks the market value adjustment's rules: the market
// rate's tenor against the scenario file, the floor and cap, for a period
// that follows the guarantee period, that there is one, and for one given,
// that it is the guarantee period (one rule each: else per policy, For).
func (w *InterestSensitiveWholeLife) validateMVA() []error {
	pre := iswlKey + ".market_value_adjustment"
	return w.MVA.Validate(func(m *AVMarketValueAdjustment) error { // also each record's (Validate)
		if m == nil { // a blank market rate: no adjustment
			return nil
		}
		var period []error
		if m.PeriodMonths == 0 && slices.ContainsFunc(w.AccumulationRate.CompleteValues(), func(c AVCrediting) bool { return c.GuaranteeMonths < 1 }) { // one read per policy is checked with its record's rate
			period = append(period, fmt.Errorf("%s needs a rate guarantee period: give accumulation_rate.guarantee_months", pre))
		}
		if c := w.AccumulationRate.Values(); m.PeriodMonths != 0 && w.MVA.IsFlat() && w.AccumulationRate.IsFlat() && len(c) == 1 {
			period = append(period, samePeriod(pre, m.PeriodMonths, iswlKey+".accumulation_rate.guarantee_months", c[0].GuaranteeMonths))
		}
		return checkMVA(iswlKey, pre, w.InterestRates, m, true, period...)
	})
}

// blankGuaranteedRate is a blank guaranteed_rate: the accumulation rate's
// guaranteed minimum (floor) when the basis supplies one common floor,
// else 0. Values holds placeholders for leaves read per policy, not the
// floors those policies will actually take.
func blankGuaranteedRate(acc Varying[AVCrediting]) float64 {
	for i := range acc.rules {
		if slices.ContainsFunc(acc.rules[i].leaves, func(leaf leafRead) bool { return leaf.key == "floor" }) {
			return 0
		}
	}
	vs := acc.Values()
	if len(vs) == 0 {
		return 0
	}
	for _, c := range vs[1:] {
		if c.Floor != vs[0].Floor {
			return 0
		}
	}
	return vs[0].Floor
}
