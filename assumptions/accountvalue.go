package assumptions

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// AccountValue holds the contract terms of a fixed deferred annuity (FDA):
// how its fixed account is credited, its surrender charges, partial
// withdrawals and minimum cash value. A basis with an account_value block
// projects every policy as an FDA (projection/fda.go). In YAML:
//
//	account_value:
//	  interest_scenarios: interest_scenarios.yaml   # needed when a rate reads a tenor
//	  scenario: 1
//	  crediting:
//	    guarantee_months: 12
//	    stub:    {rate: 0.04}
//	    issue:   {rate: 0.045}
//	    renewal: {tenor: 5y, scalar: 1, spread: -0.0125}
//	    floor: 0.01
//	    ceiling: 0.20
//	  policy_fee: 0
//	  free_withdrawal: 0.10
//	  free_withdrawal_on_full_surrender: true
//	  annuitization_rate: 0.01
//	  surrender_charge_by_policy_year: [0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01]
//	  partial_withdrawal_by_policy_year: []
//	  minimum_cash_value: {premium_pct: 0.875, rate: 0.01, annual_fee: 0}
//	  market_value_adjustment:
//	    formula: standard                  # standard (default) | linear
//	    limit_to_surrender_charge: false
//	    period_months: 60
//	    renews: true
//	    market_rate: {tenor: 5y, scalar: 1, spread: 0}
//	    floor: -0.10
//	    cap: 0.10
//
// The crediting rules, surrender charges, partial withdrawals, free
// withdrawal, market value adjustment, policy fee, annuitization rate, the
// minimum cash value's numbers and the annuity purchase rate can vary by
// policy like any other assumption; the rest is one value for the line.
type AccountValue struct {
	// ContractTerms are the terms an FDA shares with an FIA: premium type,
	// interest rate scenario, surrender charges, MVA, free withdrawal,
	// minimum cash value, annuitization, partial withdrawals and policy fee.
	ContractTerms
	// Timing is the deprecated account_value.timing as the file gives it, nil when
	// it leaves it out. Every product now pays every flow at the run's
	// cash_flow_timing (projection.yaml); the key is accepted for one
	// release when it equals that setting (projection.NewEngine).
	Timing    *float64
	Crediting Varying[AVCrediting]
}

// ContractTerms are the deferred annuity contract terms an FDA's
// account_value block and an FIA's fixed_indexed_annuity block share, with
// the same keys in both.
type ContractTerms struct {
	// AnnuitizationPurchase is the contract's guaranteed annuity purchase
	// basis (contract.annuitization_purchase: a table and a rate, which
	// can vary by policy): what the account value buys on annuitization,
	// which the us_stat CARVM method's annuitization streams value
	// (reserves/us_stat_carvm.go), resolved per policy as
	// PolicyContractTerms.AnnuitizationPurchase. nil when the file gives
	// none; the projection does not read it.
	AnnuitizationPurchase *AnnuityPurchaseTerms
	// FuturePremiumRateGuarantee (contract.future_premium_rate_guarantee)
	// says whether the contract guarantees its interest rates on premiums
	// paid after issue: the annuity valuation rate formula's add-on for no
	// such guarantee (us_stat). nil when the file leaves it out; the
	// projection does not read it.
	FuturePremiumRateGuarantee *bool
	// PremiumType is single (the default) or flexible premium, for the
	// whole product.
	PremiumType PremiumType
	// InterestRates is the interest rate scenario file a rate with a tenor
	// reads; nil when the block names none. Scenario is numbered from 1.
	InterestRates *scenarios.InterestRates
	Scenario      int
	// PolicyFee is per policy per year, deducted from the account value.
	// It can vary by policy (PolicyContractTerms holds a policy's).
	PolicyFee Varying[float64]
	// FreeWithdrawal is the share of the account value that can be taken
	// out in a year without a surrender charge. On a full surrender the
	// charge applies only to the account value above it, so the cash value
	// is AV × (1 − charge × (1 − FreeWithdrawal)). Blank: 0. It can vary
	// by policy.
	FreeWithdrawal Varying[float64]
	// FreeWithdrawalPartialOnly (free_withdrawal_on_full_surrender: false)
	// allows the free amount only as a partial withdrawal: a full surrender
	// is charged on the whole account value, AV × (1 + MVA − charge).
	FreeWithdrawalPartialOnly bool
	// AnnuitizationRate is the constant annual rate at which contracts
	// annuitize, in every policy year; 0 means none. The annuitizing
	// contracts' account value leaves the rollforward and is paid out that
	// month as an annuitization benefit (the amount that buys the payout);
	// no payout annuity is projected. It can vary by policy.
	AnnuitizationRate Varying[float64]
	// SurrenderCharge is the share of the account value charged on
	// surrender, by policy year; 0 after the last year. PartialWithdrawal
	// is the annual share of the account value withdrawn, by policy year
	// (the last repeats); empty means none.
	SurrenderCharge   Varying[[]float64]
	PartialWithdrawal Varying[[]float64]
	// MinimumCashValue is the guaranteed minimum cash value, its numbers
	// varying by policy (PolicyContractTerms holds a policy's).
	MinimumCashValue MinimumCashValueTerms
	// MVA is the market value adjustment on surrender; the zero Varying (no
	// market_value_adjustment block) has none.
	MVA Varying[*AVMarketValueAdjustment]
	// GLWB is the guaranteed lifetime withdrawal benefit rider (glwb.go),
	// one block every policy holds; nil means none, or designs.
	// GLWBDesigns are the rider's designs when the block is a list of them
	// (a record's glwb_rider names the one it holds); nil for one block.
	GLWB        *GLWB
	GLWBDesigns []*GLWB
}

// PolicyContractTerms are the contract terms resolved for one policy:
// ContractTerms with the policy's policy fee, annuitization rate and
// minimum cash value, which shadow the varying ones. What the projection
// and the reserves read of a deferred annuity's contract.
type PolicyContractTerms struct {
	*ContractTerms
	PolicyFee, AnnuitizationRate float64
	MinimumCashValue             AVMinimumCashValue
	AnnuitizationPurchase        *AnnuityPurchaseBasis // nil: none
	// The present value test, maturity income and purchase basis the
	// terms point to, when they have them: held here so a policy's terms
	// take no allocation of their own.
	pvTest   Model805PVTest
	income   Model805MaturityIncome
	purchase AnnuityPurchaseBasis
}

// Resolve is the terms resolved for policy p (a basis' own are in
// PolicyAccountValue.Terms and PolicyFIA.Terms).
func (c *ContractTerms) Resolve(p Policy) (*PolicyContractTerms, error) {
	out := &PolicyContractTerms{}
	return out, c.resolve(p, out)
}

// resolve sets out to the terms resolved for policy p.
func (c *ContractTerms) resolve(p Policy, out *PolicyContractTerms) error {
	out.ContractTerms = c
	var e1, e2 error
	out.PolicyFee, e1 = c.PolicyFee.For(p)
	out.AnnuitizationRate, e2 = c.AnnuitizationRate.For(p)
	e3 := c.MinimumCashValue.resolve(p, out)
	var e4 error
	out.AnnuitizationPurchase = nil
	if ap := c.AnnuitizationPurchase; ap != nil {
		out.purchase, e4 = ap.For(p)
		out.AnnuitizationPurchase = &out.purchase
	}
	return errors.Join(e1, e2, e3, e4)
}

// HasGLWB reports whether the terms have a GLWB rider: one block or a list
// of designs.
func (c *ContractTerms) HasGLWB() bool { return c.GLWB != nil || len(c.GLWBDesigns) > 0 }

// GLWBDesign is the design named name; nil for none.
func (c *ContractTerms) GLWBDesign(name string) *GLWB {
	for _, d := range c.GLWBDesigns {
		if d.Name == name {
			return d
		}
	}
	return nil
}

// warnGLWB warns of a GLWB fee the contract block at key gives by its old
// name.
func (f *contractTermsFile) warnGLWB(src *scenarioSource, key string) {
	for _, k := range f.GLWB.oldFeeKeys(key + ".contract") {
		if src != nil {
			src.warn("%s is deprecated: it is now fee_pct (actuarigo upgrade rewrites the file)", k)
		}
	}
}

// loadGLWBTables reads the GLWB riders' withdrawal tables, relative to the
// YAML file at base; each file once.
func (c *ContractTerms) loadGLWBTables(base, key string) error {
	load := cached(base, LoadGLWBWithdrawalTable)
	var errs []error
	for _, g := range append([]*GLWB{c.GLWB}, c.GLWBDesigns...) {
		if g == nil || g.WithdrawalTable == nil {
			continue
		}
		t, err := load(g.WithdrawalTable.Path)
		if t == nil {
			errs = append(errs, err) // a file that failed is reported once
			continue
		}
		file, _ := splitTableRef(g.WithdrawalTable.Path) // the file as the YAML names it, its between read
		g.WithdrawalTable = &GLWBWithdrawalTable{Path: file, grid: t.grid, keyed: t.keyed}
	}
	return errors.Join(errs...)
}

// PremiumType is how an FDA product takes premiums.
type PremiumType string

const (
	// SinglePremium: one premium, at issue (premium_mode single).
	SinglePremium PremiumType = "single"
	// FlexiblePremium: premiums by a mode over the premium-paying years.
	FlexiblePremium PremiumType = "flexible"
)

// AVCrediting is the fixed account's declared rate, reset every
// GuaranteeMonths from issue (see projection.CreditingRate).
type AVCrediting struct {
	GuaranteeMonths int
	// Stub, Issue and Renewal are each a specified rate, a scenario tenor
	// or the asset pool's earned rate (Portfolio; never the stub's).
	Stub, Issue, Renewal scenarios.RateSource
	Floor                float64
	Ceiling              *float64 // nil (left out) means the default, 1.00; 0 is a ceiling of 0
	// HoldStub (hold_stub) holds the rate set at the valuation date (the
	// record's current rate, else Stub) for the whole projection: Renewal
	// is not read, and may be left out.
	HoldStub bool
	// NoIssue: the file gives neither issue nor renewal (a held stub
	// rate), so a policy issued during the projection has no first-period
	// rate: the projection says so for such a policy. Issue left out with
	// a renewal rate is the renewal rate.
	NoIssue bool
}

// ReadsEarnedRate reports whether a rate the crediting reads is the asset
// pool's earned rate (earned_rate): the stub, the issue rate, or the
// renewal rate unless the stub rate is held.
func (c AVCrediting) ReadsEarnedRate() bool {
	return c.Stub.Portfolio || !c.NoIssue && c.Issue.Portfolio || !c.HoldStub && c.Renewal.Portfolio
}

// EarnedIncome is which earned rate of the asset pool a crediting rule
// reads (income).
type EarnedIncome string

const (
	// IncomeNet: net investment income plus recognised realised gains and
	// losses, over the base (the default).
	IncomeNet EarnedIncome = "net"
	// IncomeGross: interest income plus amortisation plus cash interest less
	// borrowing cost, over the base.
	IncomeGross EarnedIncome = "gross"
)

// AVMinimumCashValue is the guaranteed minimum cash value of one policy:
// PremiumPct of premiums, less withdrawals and AnnualFee, accumulated at
// Rate (for example the standard nonforfeiture law for deferred annuities,
// 87.5% at 1% to 3%). PremiumPct 0 means none.
type AVMinimumCashValue struct {
	PremiumPct, Rate, AnnualFee float64
	// The Model 805 options (model805.go); the zero values are the plain
	// rate, the fee monthly, no premium tax, no test and no income.
	// Model805, when set, replaces Rate; RedeterminedEvery is its
	// redetermination period in years (with Model805.Redetermination).
	Model805          *Model805Rate
	RedeterminedEvery int
	FeeTiming         MinimumFeeTiming
	PremiumTaxPct     float64
	PresentValueTest  *Model805PVTest
	MaturityIncome    *Model805MaturityIncome
}

// MinimumCashValueTerms are the guaranteed minimum cash value as the basis
// gives it: AVMinimumCashValue with its numbers varying by policy
// (resolve). The zero value is none.
type MinimumCashValueTerms struct {
	PremiumPct, Rate, AnnualFee, PremiumTaxPct Varying[float64]
	Model805                                   *Model805Rate
	FeeTiming                                  MinimumFeeTiming
	PresentValueTest                           *PVTestTerms
	MaturityIncome                             *MaturityIncomeTerms
}

// resolve sets out's minimum cash value to the policy p's.
func (t *MinimumCashValueTerms) resolve(p Policy, out *PolicyContractTerms) error {
	m := &out.MinimumCashValue
	*m = AVMinimumCashValue{Model805: t.Model805, FeeTiming: t.FeeTiming}
	var errs [9]error
	m.PremiumPct, errs[0] = t.PremiumPct.For(p)
	m.Rate, errs[1] = t.Rate.For(p)
	m.AnnualFee, errs[2] = t.AnnualFee.For(p)
	m.PremiumTaxPct, errs[3] = t.PremiumTaxPct.For(p)
	if r := t.Model805; r != nil && r.Redetermination != nil {
		var every float64
		every, errs[4] = r.Redetermination.EveryYears.For(p)
		m.RedeterminedEvery = int(every)
	}
	if v := t.PresentValueTest; v != nil {
		var n float64
		n, errs[5] = v.MaturityYears.For(p)
		out.pvTest.MaturityYears = int(n)
		out.pvTest.MaxRateOverContract, errs[6] = v.MaxRateOverContract.For(p)
		m.PresentValueTest = &out.pvTest
	}
	if mi := t.MaturityIncome; mi != nil {
		out.income.AnnuityPurchaseBasis, errs[7] = mi.AnnuityPurchaseTerms.For(p)
		var n float64
		n, errs[8] = mi.MaturityYears.For(p)
		out.income.MaturityYears = int(n)
		m.MaturityIncome = &out.income
	}
	return errors.Join(errs[:]...)
}

// AVMarketValueAdjustment is a market value adjustment (MVA) on the account
// value paid on surrender (see projection.MarketValueAdjusted):
// ((1 + I) / (1 + J))^N − 1 (formula standard) or (I − J) × N (linear),
// with I the crediting rate declared at the start of the guarantee period
// in progress, J the market rate today (Market, its spread on J only) and
// N the years left in the MVA period, held between Floor and Cap when they
// are set and, with LimitToSurrenderCharge, within ± the policy year's
// surrender charge. The MVA period is the crediting's guarantee period: a
// different one is an error. Formula and LimitToSurrenderCharge are an
// FDA's keys; an ISWL's MVA is standard with no limit.
type AVMarketValueAdjustment struct {
	PeriodMonths           int      // the MVA period, from issue
	Renews                 bool     // a new period starts every PeriodMonths
	ReferenceRate          *float64 // nil uses the product’s fallback
	Market                 scenarios.RateSource
	Floor, Cap             *float64 // nil means none
	Formula                MVAFormula
	LimitToSurrenderCharge bool
}

// MVAFormula is a market value adjustment's formula, the
// market_value_adjustment.formula key.
type MVAFormula string

const (
	// MVAStandard (the default): ((1 + I) / (1 + J))^N − 1.
	MVAStandard MVAFormula = "standard"
	// MVALinear: (I − J) × N.
	MVALinear MVAFormula = "linear"
)

// PolicyAccountValue is the account value basis resolved for one policy;
// Terms are its contract terms.
type PolicyAccountValue struct {
	*AccountValue
	Terms             PolicyContractTerms
	Crediting         AVCrediting
	SurrenderCharge   EndingVector
	PartialWithdrawal RepeatingVector
	// PartialWithdrawalIndex is where the policy's months fall in
	// PartialWithdrawal (read with AtMonth).
	PartialWithdrawalIndex ListIndex
	FreeWithdrawal         float64
	MVA                    *AVMarketValueAdjustment // nil means none
	GLWB                   *PolicyGLWB              // nil means none
}

// DefaultFreeWithdrawal is the free withdrawal share when the basis gives
// none: 0, the whole account value charged (decided
// 2026-11-05; it was 0.10).
const DefaultFreeWithdrawal = 0.0

// For resolves the crediting, surrender charges, partial withdrawals, free
// withdrawal, MVA, contract terms and annuity purchase basis for a policy.
func (a *AccountValue) For(p Policy) (*PolicyAccountValue, error) {
	cr, err1 := a.Crediting.For(p)
	sc, pw, mva, free, err2 := a.ContractTerms.For(p)
	g, err3 := a.GLWB.For(p)
	out := &PolicyAccountValue{AccountValue: a, Crediting: cr, SurrenderCharge: sc, PartialWithdrawal: pw, FreeWithdrawal: free, MVA: mva, GLWB: g,
		PartialWithdrawalIndex: ListIndexFor(a.ContractTerms.PartialWithdrawal, p)}
	err4 := a.ContractTerms.resolve(p, &out.Terms)
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		return nil, err
	}
	if mva != nil && mva.PeriodMonths == 0 { // blank: the guarantee period
		c := *mva
		c.PeriodMonths = cr.GuaranteeMonths
		out.MVA = &c
	} else if mva != nil {
		if err := samePeriod(accountValueMVAKey, mva.PeriodMonths, "account_value.crediting.guarantee_months", cr.GuaranteeMonths); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// For resolves the surrender charges, partial withdrawals, MVA and free
// withdrawal for a policy.
func (c *ContractTerms) For(p Policy) (surrenderCharge, partialWithdrawal []float64, mva *AVMarketValueAdjustment, freeWithdrawal float64, err error) {
	sc, err1 := c.SurrenderCharge.For(p)
	pw, err2 := c.PartialWithdrawal.For(p)
	m, err3 := c.MVA.For(p)
	free, err4 := c.FreeWithdrawal.For(p)
	return sc, pw, m, free, errors.Join(err1, err2, err3, err4)
}

type accountValueFile struct {
	PremiumType       *string                 `yaml:"premium_type"`                                                        // optional; default single
	InterestScenarios *string                 `yaml:"interest_scenarios"`                                                  // optional
	Scenario          *int                    `yaml:"scenario" blank:"1" blankclass:"feature"`                             // optional; default 1
	Timing            *float64                `yaml:"timing" deprecated:"cash_flow_timing" blank:"0" blankclass:"feature"` // accepted for one release; cash_flow_timing in projection.yaml
	Crediting         *Varying[creditingFile] `yaml:"crediting"`
	Contract          *fdaContractFile        `yaml:"contract"`
}

// contractFile is the contract block of an account_value or
// fixed_indexed_annuity block: the terms an FDA and an FIA share, all but
// an FDA's market value adjustment (fdaContractFile). Format version 1
// wrote its keys in the block itself (Moves).
type contractFile struct {
	// The statutory valuation's contract terms (us_stat CARVM), each
	// optional: the guaranteed annuity purchase basis and the interest
	// rate guarantee on future premiums.
	AnnuitizationPurchase      *annuityPurchaseFile  `yaml:"annuitization_purchase"`
	FuturePremiumRateGuarantee *yesNo                `yaml:"future_premium_rate_guarantee"`
	SurrenderCharge            *Varying[[]float64]   `yaml:"surrender_charge_by_policy_year" tail:"zero" blank:"0" blankclass:"feature"`
	FreeWithdrawal             *Varying[float64]     `yaml:"free_withdrawal" blank:"0" blankclass:"feature"`                                  // optional; blank 0
	FreeOnFull                 *yesNo                `yaml:"free_withdrawal_on_full_surrender"`                                               // optional; blank yes
	MinimumCashValue           *minimumCashValueFile `yaml:"minimum_cash_value"`                                                              // optional
	AnnuitizationRate          *Varying[float64]     `yaml:"annuitization_rate" blank:"0.0" blankclass:"rate"`                                // optional; default 0
	PartialWithdrawal          *Varying[[]float64]   `yaml:"partial_withdrawal_by_policy_year" read:"monthly" blank:"0" blankclass:"feature"` // optional; default none
	// PartialWithdrawalTable is the shares from a table file
	// (ratetable.go), in place of PartialWithdrawal.
	PartialWithdrawalTable *rateTableFile    `yaml:"partial_withdrawal_table" form:"block" read:"monthly"`
	PolicyFee              *Varying[float64] `yaml:"policy_fee" blank:"0.0" blankclass:"additive"` // optional; default 0
	GLWB                   *glwbBlockFile    `yaml:"glwb" form:"block"`                            // optional; default none
}

// terms is the contract block's keys in ContractTerms' file form.
func (c *contractFile) terms(t *contractTermsFile) *contractTermsFile {
	if c == nil {
		c = &contractFile{}
	}
	t.PolicyFee, t.FreeWithdrawal, t.FreeOnFull, t.AnnuitizationRate = c.PolicyFee, c.FreeWithdrawal, c.FreeOnFull, c.AnnuitizationRate
	t.SurrenderCharge, t.PartialWithdrawal, t.MinimumCashValue, t.GLWB = c.SurrenderCharge, c.PartialWithdrawal, c.MinimumCashValue, c.GLWB
	return t
}

// fdaContractFile is an FDA's contract block: the shared terms and the
// market value adjustment.
type fdaContractFile struct {
	Terms contractFile              `yaml:",inline"`
	MVA   *Varying[contractMVAFile] `yaml:"market_value_adjustment"` // optional; default none
}

// annuityPurchaseFile is contract.annuitization_purchase: the contract's
// guaranteed annuity purchase basis, a whole life annuity-due on a table
// at a rate.
type annuityPurchaseFile struct {
	CurrentRatesIfBetter *yesNo             `yaml:"current_rates_if_better"`
	Mortality            *Varying[tableRef] `yaml:"mortality"`
	Rate                 *Varying[float64]  `yaml:"rate" blank:"declared rate or scenario, then 0" blankclass:"rate"`
}

// buildValuationTerms reads the shared statutory valuation terms; key is the
// block's.
func (c *contractFile) buildValuationTerms(b *block, key string, a *ContractTerms) {
	if c == nil {
		return
	}
	if p := c.AnnuitizationPurchase; p != nil {
		k := key + ".contract.annuitization_purchase"
		// Blank: the purchase basis is none (no table, a rate of 0); the
		// mortality left blank prices the annuity certain. The rate can
		// vary by policy.
		ap := &AnnuityPurchaseTerms{mortalityPaths: given(b, tablePaths(p.Mortality), "contract.annuitization_purchase.mortality"), CurrentRatesIfBetter: bool(yamlx.DeclaredValue(p, "CurrentRatesIfBetter", p.CurrentRatesIfBetter, false)),
			Rate: optionalNumber(b, p.Rate, "contract.annuitization_purchase.rate", 0.0)}
		b.add(Check(&ap.Rate, k+".rate", yamlx.AboveMinusOne)...)
		a.AnnuitizationPurchase = ap
	}
	if g := c.FuturePremiumRateGuarantee; g != nil {
		v := bool(*g)
		a.FuturePremiumRateGuarantee = &v
	}
}

func (c *fdaContractFile) terms(t *contractTermsFile) *contractTermsFile {
	if c == nil {
		return (*contractFile)(nil).terms(t)
	}
	c.Terms.terms(t).MVA = c.MVA
	return t
}

// minimumCashValueFile is the guaranteed minimum cash value.
type minimumCashValueFile struct {
	PremiumPct *Varying[float64] `yaml:"premium_pct" blank:"0" blankclass:"feature"` // optional; default 0 (none)
	// Rate is a decimal, varying by policy like any number (default 0), or
	// {model805: {...}} (model805.go); the form shows it as the one rate
	// field.
	Rate      *model805RateFile `yaml:"rate" form:"block"`
	AnnualFee *Varying[float64] `yaml:"annual_fee" blank:"0" blankclass:"additive"` // optional; default 0
	// The Model 805 options (model805.go), each optional.
	FeeTiming        *string              `yaml:"fee_timing"`                                     // default monthly
	PremiumTaxPct    *Varying[float64]    `yaml:"premium_tax_pct" blank:"0" blankclass:"feature"` // default 0
	Redetermination  *redeterminationFile `yaml:"redetermination"`
	PresentValueTest *pvTestFile          `yaml:"present_value_test"`
	MaturityIncome   *maturityIncomeFile  `yaml:"maturity_income"`
}

// contractTermsFile is the keys of ContractTerms, as an account_value or
// fixed_indexed_annuity block gives them.
type contractTermsFile struct {
	PremiumType       *string
	InterestScenarios *string
	Scenario          *int
	PolicyFee         *Varying[float64]
	FreeWithdrawal    *Varying[float64]
	FreeOnFull        *yesNo
	AnnuitizationRate *Varying[float64]
	SurrenderCharge   *Varying[[]float64]
	PartialWithdrawal *Varying[[]float64]
	MinimumCashValue  *minimumCashValueFile
	MVA               *Varying[contractMVAFile]
	FIAMVA            *Varying[fiaMVAFile]
	GLWB              *glwbBlockFile
}

func (f *accountValueFile) terms() *contractTermsFile {
	return f.Contract.terms(&contractTermsFile{PremiumType: f.PremiumType, InterestScenarios: f.InterestScenarios, Scenario: f.Scenario})
}

// build checks the contract terms of the block at key, all but the
// interest rate scenario file (load). Like the other keys, a key it leaves
// out takes its default.
func (f *contractTermsFile) build(key string) (ContractTerms, []error) {
	a := ContractTerms{PremiumType: SinglePremium, Scenario: 1}
	ck := key + ".contract"
	b := &block{key: key}
	a.PremiumType = choice(b, f.PremiumType, "premium_type", a.PremiumType, SinglePremium, FlexiblePremium)
	a.Scenario = yamlx.DeclaredValue(f, "Scenario", f.Scenario, a.Scenario)
	// Blank: 0 (pending note UI02_blank_values); each can vary by policy.
	a.PolicyFee = optionalNumber(b, f.PolicyFee, "contract.policy_fee", 0.0)
	a.AnnuitizationRate = optionalNumber(b, f.AnnuitizationRate, "contract.annuitization_rate", 0.0)
	a.FreeWithdrawal = optional(b, f.FreeWithdrawal, "contract.free_withdrawal", DefaultFreeWithdrawal).Named(ck + ".free_withdrawal")
	if f.FreeOnFull != nil {
		a.FreeWithdrawalPartialOnly = !bool(*f.FreeOnFull)
	}
	a.SurrenderCharge = orNone(b, f.SurrenderCharge, "contract.surrender_charge_by_policy_year", []float64{})
	a.PartialWithdrawal = optional(b, f.PartialWithdrawal, "contract.partial_withdrawal_by_policy_year", []float64{})
	m := f.MinimumCashValue
	if m == nil { // none: its numbers at their defaults, as a block giving them
		m = &minimumCashValueFile{}
	}
	buildMinimum(b, ck, m, &a.MinimumCashValue)
	if f.MVA != nil {
		var err error
		a.MVA, err = mapVarying(given(b, f.MVA, "contract.market_value_adjustment"), func(m contractMVAFile) (*AVMarketValueAdjustment, error) {
			if m.Terms.Market == nil { // blank market rate: no adjustment
				return nil, nil
			}
			return m.build(ck)
		})
		b.add(err)
	}
	if f.FIAMVA != nil {
		var err error
		a.MVA, err = mapVarying(given(b, f.FIAMVA, "contract.market_value_adjustment"), func(m fiaMVAFile) (*AVMarketValueAdjustment, error) {
			if m.Terms.Terms.Market.blank() { // blank market rate (none, or {} as a page saves a blank rate): no adjustment
				return nil, nil
			}
			out, err := m.Terms.build(ck)
			if out.PeriodMonths == 0 {
				out.PeriodMonths = 12
			}
			out.ReferenceRate = m.ReferenceRate
			if m.ReferenceRate != nil {
				err = errors.Join(err, yamlx.AboveMinusOne(ck+".market_value_adjustment.reference_rate", *m.ReferenceRate))
			}
			return out, err
		})
		b.add(err)
	}
	if f.GLWB != nil {
		var gerrs []error
		a.GLWB, a.GLWBDesigns, gerrs = f.GLWB.build(ck)
		b.add(gerrs...)
	}
	return a, b.errs
}

// loadScenarios loads the interest rate scenario file the block names,
// relative to the YAML file at base.
func (c *ContractTerms) loadScenarios(src *scenarioSource, base, key string, f *contractTermsFile) error {
	var err error
	c.InterestRates, err = loadInterestScenarios(src, base, key, f.InterestScenarios, f.Scenario, &c.Scenario)
	return err
}

// creditingFile is the fixed account's crediting rules.
type creditingFile struct {
	GuaranteeMonths *int `yaml:"guarantee_months" blank:"1" blankclass:"feature"`
	// Method and Earned are gone (SPEC_V15): each rate gives its own
	// source. Read only to refuse them with the way to write it now.
	Method  any                  `yaml:"method" deprecated:"refused"`
	Earned  any                  `yaml:"earned" deprecated:"refused"`
	Stub    *creditingSourceFile `yaml:"stub"`
	Issue   *creditingSourceFile `yaml:"issue"` // optional; default the renewal rate
	Renewal *creditingSourceFile `yaml:"renewal"`
	Floor   *float64             `yaml:"floor" blank:"0" blankclass:"rate"`
	Ceiling *float64             `yaml:"ceiling" blank:"1.00" blankclass:"rate"` // optional; default 1.00
	Hold    *bool                `yaml:"hold_stub"`                              // optional; default false
}

// build checks the crediting rules of the block at key (account_value or
// universal_life).
func (c creditingFile) build(key string) (AVCrediting, error) { return c.buildAt(key + ".crediting.") }

// buildAt checks crediting rules whose keys start with pre (the block's
// crediting., or interest_sensitive_whole_life.accumulation_rate.).
func (c creditingFile) buildAt(pre string) (AVCrediting, error) {
	var out AVCrediting
	b := &block{key: strings.TrimSuffix(pre, ".")}
	// Blank: a rate lasts one month (no guarantee period); 0 would leave
	// the rate's period undefined.
	out.GuaranteeMonths = yamlx.DeclaredValue(c, "GuaranteeMonths", c.GuaranteeMonths)
	if c.Method != nil || c.Earned != nil {
		b.addf("method is gone: %s", errCreditingMethod)
	}
	out.HoldStub = yamlx.DeclaredValue(c, "Hold", c.Hold, false)
	var e1, e2, e3 error
	out.Stub, e1 = c.Stub.build(pre+"stub", false)
	if !out.HoldStub || c.Renewal != nil { // holding the stub rate, renewal is not read
		out.Renewal, e3 = c.Renewal.build(pre+"renewal", true)
	}
	if out.HoldStub && out.Renewal.Portfolio {
		b.addf("renewal: hold_stub holds the current rate for the whole projection, so the renewal rate is not read; remove renewal's earned_rate, or hold_stub")
	}
	// Issue left out is the renewal rate's source; with neither (a held
	// stub rate) a policy issued in the projection has no first rate.
	switch {
	case c.Issue != nil:
		out.Issue, e2 = c.Issue.build(pre+"issue", true)
	case c.Renewal != nil:
		out.Issue = out.Renewal
	default:
		out.NoIssue = out.HoldStub
		if !out.HoldStub { // renewal blank: its rate of 0
			out.Issue = out.Renewal
		}
	}
	b.add(e1, e2, e3)
	out.Floor = yamlx.DeclaredValue(c, "Floor", c.Floor) // blank: 0
	out.Ceiling = c.Ceiling
	return out, errors.Join(b.errs...)
}

// buildCrediting builds the crediting rules of the block at key.
func buildCrediting(v Varying[creditingFile], key string) (Varying[AVCrediting], error) {
	v.name = key + ".crediting"
	return mapVarying(v, func(c creditingFile) (AVCrediting, error) { return c.build(key) })
}

// mvaFile is the market value adjustment.
type mvaFile struct {
	PeriodMonths *int            `yaml:"period_months" blank:"0" blankclass:"feature"`
	Renews       *bool           `yaml:"renews"`                                   // optional; default false
	Market       *rateSourceFile `yaml:"market_rate"`                              // current_rate before (Moves)
	Floor        *float64        `yaml:"floor" blank:"no limit" blankclass:"rate"` // optional; default none
	Cap          *float64        `yaml:"cap" blank:"no limit" blankclass:"rate"`   // optional; default none
}

// contractMVAFile is an FDA's market value adjustment: mvaFile's
// keys, the formula and the limit to the surrender charge.
type contractMVAFile struct {
	Terms                  mvaFile `yaml:",inline"`
	Formula                *string `yaml:"formula"`                   // optional; default standard
	LimitToSurrenderCharge *bool   `yaml:"limit_to_surrender_charge"` // optional; default false
}

func (f contractMVAFile) build(key string) (*AVMarketValueAdjustment, error) {
	m, err := f.Terms.build(key)
	b := &block{key: key + ".market_value_adjustment"}
	if p := f.Terms.PeriodMonths; p != nil { // given: a month or more; blank: the guarantee period
		b.add(yamlx.AtLeastInt(b.at("period_months"), *p, 1))
	}
	var ferr error
	m.Formula, ferr = optionalChoice(f.Formula, b.at("formula"), m.Formula, MVAStandard, MVALinear)
	b.add(yamlx.Hint(ferr, "standard: ((1 + I) / (1 + J))^N − 1; linear: (I − J) × N"))
	m.LimitToSurrenderCharge = yamlx.DeclaredValue(f, "LimitToSurrenderCharge", f.LimitToSurrenderCharge, false)
	return m, errors.Join(append(b.errs, err)...)
}

func (f mvaFile) build(key string) (*AVMarketValueAdjustment, error) {
	b := &block{key: key + ".market_value_adjustment"}
	m := &AVMarketValueAdjustment{Floor: f.Floor, Cap: f.Cap, Formula: MVAStandard}
	m.PeriodMonths = yamlx.DeclaredValue(f, "PeriodMonths", f.PeriodMonths) // blank: 0, the crediting's guarantee period
	m.Renews = yamlx.DeclaredValue(f, "Renews", f.Renews, false)
	var err error
	m.Market, err = f.Market.build(b.at("market_rate"))
	return m, errors.Join(append(b.errs, err)...)
}

// rateSourceFile is a crediting rate source: {rate: 0.04}, or
// {tenor: 5y, scalar: 1, spread: -0.01}. Every key is optional.
type rateSourceFile struct {
	Rate   *float64 `yaml:"rate" blank:"declared rate or scenario, then 0" blankclass:"rate"`
	Tenor  *string  `yaml:"tenor"`
	Scalar *float64 `yaml:"scalar" blank:"1" blankclass:"multiplicative"`
	Spread *float64 `yaml:"spread" blank:"0" blankclass:"additive"`
}

// blank reports a source with nothing given: none, or every key blank
// ({} or {rate: null}).
func (f *rateSourceFile) blank() bool {
	return f == nil || (f.Rate == nil && f.Tenor == nil && f.Scalar == nil && f.Spread == nil)
}

func (f *rateSourceFile) build(name string) (scenarios.RateSource, error) {
	if f == nil { // blank: a rate of 0
		return scenarios.RateSource{Scalar: 1}, nil
	}
	s := scenarios.RateSource{Rate: yamlx.DeclaredValue(f, "Rate", f.Rate), Scalar: yamlx.DeclaredValue(f, "Scalar", f.Scalar), Spread: yamlx.DeclaredValue(f, "Spread", f.Spread)}
	if f.Tenor != nil {
		s.Tenor = strings.TrimSpace(*f.Tenor)
	}
	if err := s.Validate(); err != nil {
		return s, fmt.Errorf("%s: %w", name, err)
	}
	return s, nil
}

// creditingSourceFile is a crediting rate source: a rate source
// (rateSourceFile), or the asset pool's earned rate ({earned_rate:
// portfolio, scalar: 1, spread: -0.01}; earned_rate also takes {portfolio:
// ALL, income: net | gross}).
type creditingSourceFile struct {
	Source rateSourceFile    `yaml:",inline"`
	Earned *rateOrSourceFile `yaml:"earned_rate"`
}

// errCreditingMethod is the refusal of crediting.method and crediting.earned
// (the block's key.method is gone: …).
const errCreditingMethod = "give each rate its own source (rate, tenor, or earned_rate: portfolio); for example renewal: {earned_rate: portfolio, spread: -0.01}"

// errEarnedStub refuses an earned rate on the stub.
const errEarnedStub = "the current (stub) rate is a declared rate or a scenario rate; give each policy's own rate in the in-force file (credited_rate) to start it from the company's records"

// build checks the source named name; earned says whether it may read the
// earned rate (renewal and issue; not the stub).
func (f *creditingSourceFile) build(name string, earned bool) (scenarios.RateSource, error) {
	if f == nil || f.Earned == nil {
		var src *rateSourceFile
		if f != nil {
			src = &f.Source
		}
		return src.build(name)
	}
	if !earned {
		return scenarios.RateSource{}, fmt.Errorf("%s: earned_rate: %s", name, errEarnedStub)
	}
	var errs []error
	if f.Source.Rate != nil || f.Source.Tenor != nil {
		errs = append(errs, fmt.Errorf("%s: give earned_rate, a rate or a tenor, not more than one", name))
	}
	if !f.Earned.portfolio {
		errs = append(errs, fmt.Errorf("%s.earned_rate: give %s, or {portfolio: %s, income: net | gross}", name, EarnedPortfolio, EarnedPool))
	}
	s, err := f.Earned.buildEarned(name + ".earned_rate")
	s.Scalar, s.Spread = yamlx.DeclaredValue(f.Source, "Scalar", f.Source.Scalar), yamlx.DeclaredValue(f.Source, "Spread", f.Source.Spread)
	errs = append(errs, yamlx.Hint(yamlx.NonNegative(name+".scalar", s.Scalar), "1 for the earned rate as is"))
	return s, errors.Join(append(errs, err)...)
}

// build checks the block; the interest scenario path is relative to the
// YAML file at base.
func (f *accountValueFile) build(src *scenarioSource, base string) (*AccountValue, error) {
	const key = "account_value"
	terms := f.terms()
	ct, errs := terms.build(key)
	b := &block{key: key, errs: errs}
	a := &AccountValue{ContractTerms: ct, Timing: f.Timing}
	if f.Crediting == nil { // blank: every key of it blank
		f.Crediting = &Varying[creditingFile]{}
		*f.Crediting = Flat(creditingFile{})
	}
	{
		var err error
		a.Crediting, err = buildCrediting(*f.Crediting, key)
		b.add(err)
	}
	if f.Contract != nil {
		f.Contract.Terms.buildValuationTerms(b, key, &a.ContractTerms)
	}
	if err := errors.Join(b.errs...); err != nil {
		return nil, err
	}
	if err := a.loadScenarios(src, base, key, terms); err != nil {
		return nil, err
	}
	if err := a.loadGLWBTables(base, key); err != nil {
		return nil, err
	}
	if err := a.loadMinimumFiles(base, key); err != nil {
		return nil, fmt.Errorf("%s.contract.%w", key, err)
	}
	if p := a.AnnuitizationPurchase; p != nil {
		if err := p.load(base, key+".contract.annuitization_purchase.mortality"); err != nil {
			return nil, fmt.Errorf("%s.contract.annuitization_purchase.mortality: %w", key, err)
		}
	}
	terms.warnGLWB(src, key)
	return a, a.validate()
}

// scenarioSource is where a basis' blocks take their scenario files from
// (LoadOptions): the projection's, or (the deprecated fallback) each
// block's own interest_scenarios, index_scenarios and scenario keys. It
// collects the deprecation warnings the keys get.
type scenarioSource struct {
	opts     LoadOptions
	warnings []string
	data     []yamlx.PathValue // the data file of each scenario file read (Basis.InputFiles)
}

// read records the data file of a scenario file a block read at key.
func (s *scenarioSource) read(key, data string) {
	if !slices.ContainsFunc(s.data, func(p yamlx.PathValue) bool { return p.Path == data }) {
		s.data = append(s.data, yamlx.PathValue{Key: key, Path: data})
	}
}

// warn records a warning once.
func (s *scenarioSource) warn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if !slices.Contains(s.warnings, msg) {
		s.warnings = append(s.warnings, msg)
	}
}

// fromProjection reports whether the blocks read the projection's files.
func (s *scenarioSource) fromProjection() bool { return s != nil && s.opts.ScenarioFromProjection }

// The keys the deprecated block keys moved to, in the projection file.
const (
	projectionInterestKey = "projection.scenarios.interest"
	projectionIndexKey    = "projection.scenarios.index"
	projectionRunKey      = "projection.scenarios.run"
)

// sameScenarioFile reports whether two scenario files are one world: their
// layout and data hash the same.
func sameScenarioFile(layoutA, dataA, layoutB, dataB string) bool {
	return layoutA == layoutB && dataA == dataB
}

// loadInterestScenarios is the interest rate scenario file the block at key
// reads: the projection's (projection.scenarios.interest), or else the
// file its deprecated interest_scenarios key names (path, relative to the
// YAML file at base); nil when there is none. number is the block's
// deprecated scenario key as given (nil when left out) and scenario the
// block's number, which reading the projection's files sets to 1: the run
// picks the scenarios (projection.scenarios.run).
//
// Each deprecated key gets one warning. In projection mode a key naming a
// different file than the projection's is an error, never a silent change
// of world.
func loadInterestScenarios(src *scenarioSource, base, key string, path *string, number *int, scenario *int) (*scenarios.InterestRates, error) {
	if src == nil {
		src = &scenarioSource{}
	}
	given := path != nil && strings.TrimSpace(*path) != ""
	var own *scenarios.InterestRates
	if given {
		r, err := scenarios.LoadInterestRates(yamlx.Rel(base, strings.TrimSpace(*path)))
		if err != nil {
			return nil, fmt.Errorf("%s.interest_scenarios: %w", key, err)
		}
		own = &r
		src.read(key+".interest_scenarios", r.DataFile)
	}
	if !src.fromProjection() {
		if given {
			src.warn("%s.interest_scenarios is deprecated: name the interest rate scenario file once, as %s, for every line and the asset portfolio", key, projectionInterestKey)
		}
		if number != nil {
			src.warn("%s.scenario is deprecated: give the scenarios to run as %s", key, projectionRunKey)
		}
		return own, nil
	}
	shared := src.opts.InterestRates
	if own != nil {
		switch {
		case shared == nil:
			return nil, fmt.Errorf("%s.interest_scenarios is %s but the projection names no interest rate scenario file (%s); remove the key, or name the file there",
				key, own.LayoutFile, projectionInterestKey)
		case !sameScenarioFile(own.LayoutSHA256, own.DataSHA256, shared.LayoutSHA256, shared.DataSHA256):
			return nil, fmt.Errorf("%s.interest_scenarios is %s but the projection reads %s (%s); remove the key", key, own.LayoutFile, shared.LayoutFile, projectionInterestKey)
		}
		src.warn("%s.interest_scenarios is deprecated and ignored: every line reads the projection's file (%s); remove the key", key, projectionInterestKey)
	}
	if number != nil {
		src.warn("%s.scenario is deprecated and ignored: the projection's %s picks the scenarios; remove the key", key, projectionRunKey)
	}
	*scenario = 1
	return shared, nil
}

func (a *AccountValue) validate() error {
	const key = "account_value"
	errs := validateFixedAccount(key, key+".crediting", a.InterestRates, a.Scenario, &a.Crediting, nil)
	if t := a.Timing; t != nil {
		errs = append(errs, checkTiming(key, *t))
	}
	errs = append(errs, a.ContractTerms.validate(key)...)
	if a.MVA.IsFlat() && a.Crediting.IsFlat() { // else checked per policy (For)
		m, c := a.MVA.Values(), a.Crediting.Values()
		if len(m) == 1 && len(c) == 1 && m[0] != nil && m[0].PeriodMonths != 0 {
			errs = append(errs, samePeriod(accountValueMVAKey, m[0].PeriodMonths, key+".crediting.guarantee_months", c[0].GuaranteeMonths))
		}
	}
	return errors.Join(errs...)
}

// ReadContractTerms reads a deferred annuity's contract block (the
// contract: keys of account_value, key "account_value", or of
// fixed_indexed_annuity, as YAML text) through the loader's checks, all but
// the market rate's tenor against a scenario file: the GUI's read-back of
// what a surrender pays puts the terms in words from what it builds.
func ReadContractTerms(raw []byte, key string) (*ContractTerms, error) {
	var t contractTermsFile
	if key == "account_value" {
		var f fdaContractFile
		if err := yamlx.Decode(raw, &f); err != nil {
			return nil, fmt.Errorf("%s.contract: %w", key, err)
		}
		f.terms(&t)
	} else {
		var f fiaContractFile
		if err := yamlx.Decode(raw, &f); err != nil {
			return nil, fmt.Errorf("%s.contract: %w", key, err)
		}
		f.terms(&t)
	}
	a, errs := t.build(key)
	if len(errs) == 0 {
		errs = a.validateTerms(key, false)
	}
	return &a, errors.Join(errs...)
}

// accountValueMVAKey is an FDA's market value adjustment's key.
const accountValueMVAKey = "account_value.contract.market_value_adjustment"

// samePeriod is an error when the market value adjustment at mvaKey has a
// period other than the crediting rate's guarantee period (guaranteeKey):
// the MVA compares the rate declared at the start of the guarantee period,
// which is defined only when the two are the same period.
func samePeriod(mvaKey string, period int, guaranteeKey string, guarantee int) error {
	if period == guarantee {
		return nil
	}
	return fmt.Errorf("%s.period_months is %d but %s is %d: the MVA compares the crediting rate declared at the start of the guarantee period, so its period must be the guarantee period",
		mvaKey, period, guaranteeKey, guarantee)
}

// validate checks the contract terms of the block at key, all but the
// scenario number (checked with the block's scenario files).
func (a *ContractTerms) validate(key string) []error { return a.validateTerms(key, true) }

// validateTerms is validate; tenors false leaves out the check of the MVA's
// market rate tenor against the scenario file (ReadContractTerms reads the
// block on its own, with no scenario file).
func (a *ContractTerms) validateTerms(key string, tenors bool) []error {
	// Validate: also each record's, for a number read from the in-force
	// file.
	errs := a.MVA.Validate(func(m *AVMarketValueAdjustment) error {
		if m == nil { // a blank market rate: no adjustment
			return nil
		}
		if !tenors {
			c := *m
			c.Market.Tenor = ""
			m = &c
		}
		return checkMVA(key, key+".contract.market_value_adjustment", a.InterestRates, m, true)
	})
	errs = append(errs, NonNegative(&a.PolicyFee, key+".contract.policy_fee")...)
	for _, free := range a.FreeWithdrawal.Values() {
		errs = append(errs, yamlx.Unit(key+".contract.free_withdrawal", free))
	}
	errs = append(errs, Check(&a.AnnuitizationRate, key+".contract.annuitization_rate", yamlx.Unit)...)
	errs = append(errs, Check(&a.SurrenderCharge, key+".contract.surrender_charge_by_policy_year", yamlx.Units)...)
	errs = append(errs, Check(&a.PartialWithdrawal, key+".contract.partial_withdrawal_by_policy_year", yamlx.Units)...)
	m := &a.MinimumCashValue
	errs = append(errs, Check(&m.PremiumPct, key+".contract.minimum_cash_value.premium_pct", yamlx.Unit)...)
	errs = append(errs, Check(&m.Rate, key+".contract.minimum_cash_value.rate", yamlx.AboveMinusOne)...)
	errs = append(errs, NonNegative(&m.AnnualFee, key+".contract.minimum_cash_value.annual_fee")...)
	errs = append(errs, m.validateModel805(key, a.PremiumType)...)
	return errs
}

// checkMVA checks a market value adjustment, the one at pre in the block at
// key: the market rate's tenor against rates, the period (at least a month;
// with allowZeroPeriod, 0 too, a period that follows the guarantee period),
// then the period checks the caller adds (period), the floor and the cap.
func checkMVA(key, pre string, rates *scenarios.InterestRates, m *AVMarketValueAdjustment, allowZeroPeriod bool, period ...error) error {
	errs := []error{checkTenor(key, rates, pre+".market_rate", m.Market)}
	if !allowZeroPeriod {
		errs = append(errs, yamlx.AtLeastInt(pre+".period_months", m.PeriodMonths, 1))
	}
	errs = append(errs, period...)
	if m.Floor != nil {
		errs = append(errs, yamlx.AboveMinusOne(pre+".floor", *m.Floor))
	}
	if m.Floor != nil && m.Cap != nil && *m.Floor > *m.Cap {
		errs = append(errs, fmt.Errorf("%s.floor = %v is above the cap %v", pre, *m.Floor, *m.Cap))
	}
	return errors.Join(errs...)
}

// validateFixedAccount checks the scenario and crediting rules of the fixed
// account of the block at key (account_value, universal_life, or
// interest_sensitive_whole_life), the rules at pre (key.crediting, or
// key.accumulation_rate): every tenor a crediting rate reads is in the
// interest rate scenario file. extra, when not nil, is a rule the block adds
// on each value. The rules are checked as each record resolves them too
// (Validate), for a number read from the in-force file.
func validateFixedAccount(key, pre string, rates *scenarios.InterestRates, scenario int, crediting *Varying[AVCrediting], extra func(AVCrediting) error) []error {
	var errs []error
	if rates != nil && (scenario < 1 || scenario > len(rates.Scenarios)) {
		errs = append(errs, fmt.Errorf("%s.scenario %d is not in %s (it has %d)", key, scenario, rates.LayoutFile, len(rates.Scenarios)))
	}
	return append(errs, crediting.Validate(func(c AVCrediting) error {
		var errs []error
		for _, s := range []struct {
			name string
			src  scenarios.RateSource
		}{{"stub", c.Stub}, {"issue", c.Issue}, {"renewal", c.Renewal}} {
			errs = append(errs, checkTenor(key, rates, pre+"."+s.name, s.src))
		}
		errs = append(errs,
			yamlx.AtLeastInt(pre+".guarantee_months", c.GuaranteeMonths, 1),
			yamlx.AboveMinusOne(pre+".floor", c.Floor))
		if c.Ceiling != nil && (*c.Ceiling < 0 || c.Floor > *c.Ceiling) {
			errs = append(errs, fmt.Errorf("%s.ceiling = %v must not be below the floor %v", pre, *c.Ceiling, c.Floor))
		}
		if extra != nil {
			errs = append(errs, extra(c))
		}
		return errors.Join(errs...)
	})...)
}

// checkTenor checks that a rate source named name, reading the scenario, has
// the file (key.interest_scenarios) and the tenor.
func checkTenor(key string, rates *scenarios.InterestRates, name string, src scenarios.RateSource) error {
	switch {
	case src.Tenor == "":
	case rates == nil:
		return fmt.Errorf("%s reads a tenor, so give %s (or the deprecated %s.interest_scenarios)", name, projectionInterestKey, key)
	default:
		if _, err := scenarios.TenorIndex(rates.Tenors, src.Tenor); err != nil {
			return fmt.Errorf("%s: tenor %s is not in %s", name, src.Tenor, rates.LayoutFile)
		}
	}
	return nil
}

// checkTiming checks τ, the share of the month gone when account value
// flows happen, of the block at key.
func checkTiming(key string, timing float64) error {
	return yamlx.Unit(key+".timing", timing)
}
