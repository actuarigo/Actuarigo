package projection

// Universal life (UL): current-assumption universal life with one fixed
// account. Every policy of a line with product ul (whose basis must have a
// universal_life block) is projected by the account value module
// (accountvalue.go) and valued by the cash value module (cashvalue.go), like
// an FDA (fda.go), and the results are written into the same CashFlows as
// every other product.
//
// The contract, per policy:
//   - One fixed account, credited at a CreditingRate (crediting.go) built
//     from universal_life.crediting, as an FDA's; a record's credited_rate
//     replaces the stub for the guarantee period in progress.
//   - Premiums: the planned premium (modal_premium) on each due date, from
//     the premium module (premium.go), times the premium persistency rate
//     for the policy year (an expected value, not a decrement; left out or
//     empty, every premium is paid), until
//     pay_years or the anniversary at premium_stop_age. The premium load
//     (charges.premium_load_by_policy_year, or split at the record's target
//     premium: premium_load_up_to_target_by_policy_year and
//     premium_load_excess_by_policy_year, on the premiums paid in the
//     policy year up to and above it, as commissions are) and the charge
//     per premium (charges.per_premium_charge) are the module's front-end
//     load: kept by the company, never credited. The planned premium must be
//     periodic (a mode, and pay_years above 1).
//   - Monthly deductions from the account value: the per-policy fee
//     (charges.policy_fee_monthly), the charge per 1,000 of face by policy
//     year (charges.per_1000_face_monthly_by_policy_year, on the face at the
//     start of the month, or by charges.per_1000_on the face at issue, the
//     record's initial_face or its face at the valuation date, or the
//     greater), the M&E charge (charges.pct_of_av_annual / 12 of
//     the account value), partial withdrawals (a share of the account value
//     by policy year), and COI = NAR × COI rate / 1,000 / 12 (or, by
//     coi.rate_basis, NAR × the monthly rate / 1,000 for a table of monthly
//     rates, or NAR × (1 − (1 − rate / 1,000)^(1/12)) converting an annual
//     rate at a constant force). The NAR and
//     the M&E charge are on the account value at the start of the month, or
//     after the month's premium (nar_on, pct_of_av_on: see Charges in
//     accountvalue.go). The COI rate is
//     read from the COI table at (issue age, policy year) in its select
//     period and attained age after, times coi.scalar.
//   - Death benefit (deathbenefit.go), from the record's db_option: A
//     (level), the greater of the face and corridor × AV; B (increasing),
//     face + AV, and at least corridor × AV. The corridor is the GPT table,
//     none (1) or a table of factors by attained age. Under option A,
//     partial withdrawals reduce the face dollar for dollar. NAR = the death
//     benefit, discounted for a month at nar_discount_rate, less the AV, and
//     never below 0.
//   - Surrender: the cash value is max(0, AV − SC per 1,000(issue age,
//     policy year) × face / 1,000), with the face at the valuation date or
//     the record's surrender_charge_face (SurrenderChargePer1000), the
//     year's rate all year, or graded monthly to the next year's
//     (surrender_charge_grading: monthly). Partial
//     withdrawals carry no surrender charge.
//   - Decrements: deaths at the basis' mortality, then surrenders at
//     lapse_by_policy_year (with its scalar and additive, and dynamic lapse
//     when the basis has it), at τ. A policy is in default when the
//     deductions would take its account value to 0 or below, or, with
//     lapse_trigger: net_cash_value (from policy year
//     net_cash_value_trigger_from_policy_year), when its net cash value at
//     τ (the account value less the surrender charge and the loan balance)
//     is 0 or below. The contracts in default stay in force for
//     grace_period_months more months, their unpaid charges accruing as
//     arrears, then lapse with nothing paid; with no grace period (0, the
//     default) they lapse in the month of default. A secondary guarantee
//     (universal_life.secondary_guarantees, ulsg.go) that keeps a contract
//     in force keeps it out of default (see Default and grace in
//     accountvalue.go).
//   - Maturity: at the anniversary at the maturity age (the COI table's end
//     by default), the contracts left are paid their account value, at τ of
//     the month before (see the account value module). The value paid is in
//     Surrenders (and Maturities), and the contracts in MaturityCount
//     (writeMaturities, fda.go); nothing is counted in Expiries.
//   - Commissions: on premium paid, split at the record's target premium
//     (TargetCommissions, expenses.go), plus the % of AV commissions; and
//     every expense, all at τ.
//
// Policy loans (policy_loans, loans.go): AccountValueBasis.Loans and a
// collateral account, set by setAVLoans.
//
// Hooks not set from YAML yet:
//   - Death benefit option C: db_option C is rejected for product ul; the
//     account value module's return of premium option is unchanged.
//
// As for an FDA, every flow is at τ and discounted at v^((t+τ)/12);
// CashValueInForce at the end of month t is the policies in force then × the
// cash value at that month-end: the account value then less the next policy
// month's surrender charge (CashValueResult.PaidEnd).

import (
	"fmt"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// UL account and cash value names, as they appear in results.
const (
	ulAccount   = "fixed"
	ulCashValue = "av less surrender charge per 1,000"
)

// ulCOI is a UL or IUL policy's COI table, with its guaranteed maximum
// table when the basis gives one: rated as the current table, without its
// scale and addition.
func ulCOI(ul *assumptions.PolicyUniversalLife) *COITable {
	coi := newCOITable(ul.COITable, ul.COIScalar, ul.COIAdditive, ul.COIRateBasis, ul.COIRating, ul.COIFlatExtra)
	if t := ul.GuaranteedCOITable; t != nil { // rated as the current table, without its scale
		coi.Guaranteed = newCOITable(t, 1, 0, ul.GuaranteedCOIRateBasis, ul.COIRating, ul.COIFlatExtra)
	}
	return coi
}

// COIAgainstMaximum compares a UL or IUL policy's current COI rate with its
// guaranteed maximum's for an issue age in a 1-based policy year: above is
// the comparison the projection makes each month before it cuts the COI to
// the maximum (COITable.capped, behind the run's "current charges above
// their guaranteed maximum" warning), at that the two are equal. Both false
// without a guaranteed table. The tables must be unkeyed (a policy's block).
func COIAgainstMaximum(ul *assumptions.PolicyUniversalLife, issueAge, policyYear int) (above, at bool) {
	coi := ulCOI(ul)
	if coi.Guaranteed == nil {
		return false, false
	}
	charged, guaranteed, above := coi.capped(1000, issueAge, policyYear)
	return above, !above && charged == guaranteed
}

// ulBases builds the account value and cash value bases for one UL policy,
// at the run's cash flow timing tau: its charges capped at any guaranteed
// maximums (ulcaps.go). mp.Premium is set (ulSetPremium).
func ulBases(ul *assumptions.PolicyUniversalLife, mp *ModelPoint, tau float64) (AccountValueBasis, CashValueBasis) {
	coi := ulCOI(ul)
	pctOfAV, policyFee, per1000 := ul.PctOfAVAnnual, ul.PolicyFeeMonthly, ul.Per1000FaceMonthly
	caps := ulCaps(ul, mp, mp.Premium)
	if caps != nil {
		g := &ul.Guaranteed
		if g.Set&assumptions.MaxPctOfAV != 0 {
			pctOfAV = math.Min(pctOfAV, g.PctOfAVAnnual)
		}
		if g.Set&assumptions.MaxPolicyFee != 0 {
			policyFee = math.Min(policyFee, g.PolicyFeeMonthly)
		}
		if g.Set&assumptions.MaxPer1000 != 0 {
			per1000 = per1000.Min(g.Per1000FaceMonthly)
		}
	}
	avb := AccountValueBasis{
		Accounts:               []Account{{Name: ulAccount, Kind: FixedAccount, PremiumAllocation: 1, Crediting: creditingRate(ul.Crediting, mp.AccountValue.CreditedRate)}},
		PartialWithdrawal:      ul.PartialWithdrawal,
		PartialWithdrawalIndex: ul.PartialWithdrawalIndex,
		MEFee:                  pctOfAV,
		PolicyFee:              policyFee * 12,
		COITable:               coi,
		Per1000FaceMonthly:     per1000,
		ChargeCaps:             caps,
		Per1000On:              ul.Per1000On,
		InitialFace:            mp.Face,
		MaturityAge:            ul.MaturityAge(),
		TargetCommissions:      &TargetCommissions{Target: mp.UniversalLife.TargetPremium, UpToTarget: ul.CommissionUpToTarget, Excess: ul.CommissionExcess},
		Timing:                 tau,
		// The contract credits the premium and takes the deductions at the
		// monthiversary (USL02_1 Phase 2); the exits stay at τ.
		ContractAtMonthiversary: true,
		InterestRates:           ul.InterestRates,
		Scenario:                ul.Scenario,
		DeathBenefit: DeathBenefitBasis{Corridor: ulCorridor(ul.Corridor), NARDiscountRate: ul.NARDiscountRate,
			WithdrawalsReduceFace: true}, // under the level option only
		NAROn:        ul.NAROn,
		PctOfAVOn:    ul.PctOfAVOn,
		AVBonus:      ul.AVBonus,
		AVBonusIndex: ul.AVBonusIndex,
	}
	face := mp.Face
	if f := mp.UniversalLife.SurrenderChargeFace; f != nil {
		face = *f
	}
	if f := mp.UniversalLife.InitialFace; f != nil {
		avb.InitialFace = *f
	}
	sc := SurrenderChargePer1000{Label: ulCashValue, Table: ul.SurrenderCharge, Face: face, Monthly: ul.SurrenderChargeGrading == assumptions.SCGradingMonthly}
	if ul.LapseTrigger == assumptions.LapseOnNetCashValue || ul.GracePeriodMonths > 0 { // default and grace
		avb.Default = &DefaultRule{GraceMonths: ul.GracePeriodMonths}
		if ul.LapseTrigger == assumptions.LapseOnNetCashValue {
			issueAge := mp.IssueAge
			avb.Default.SurrenderCharge = func(dur int) float64 { return sc.charge(issueAge, dur) }
			avb.Default.NetCashValueFrom = max(ul.NetCashValueTriggerFromPolicyYear-1, 0) * 12
		}
	}
	return avb, CashValueBasis{Paid: sc}
}

// GraceFlows are the grace period columns of a UL or IUL policy, or of a
// group's, on a line with a grace period (universal_life.grace_period_months
// above 0): the policies in grace at the month-end, and their arrears (all
// policies), from the account value module (Default and grace there).
type GraceFlows struct {
	InForce, Arrears []float64
}

// graceCols are GraceFlows' monthly columns, a policy's or a group's.
var graceCols = colSet[GraceFlows]{
	{"InForce", func(g *GraceFlows) *[]float64 { return &g.InForce }, nil},
	{"Arrears", func(g *GraceFlows) *[]float64 { return &g.Arrears }, nil},
}

func (g *GraceFlows) clone() *GraceFlows { return cloneFlows(g, graceCols) }

// writeGrace sets cf's grace columns from the account value projection f:
// nil without a grace period.
func writeGrace(cf *CashFlows, f *AccountValueFlows, avb *AccountValueBasis) {
	if avb.Default == nil || avb.Default.GraceMonths == 0 {
		cf.Grace = nil
		return
	}
	cf.Grace = &GraceFlows{InForce: append([]float64(nil), f.GraceInForce...), Arrears: append([]float64(nil), f.GraceArrears...)}
}

// addGrace adds a policy's (or another group's) grace columns; nothing
// without them.
func (a *Aggregate) addGrace(g *GraceFlows) {
	if g == nil {
		return
	}
	graceCols.add(orNew(&a.Grace, a.Len(), graceCols), g)
}

// CellTally counts a group's policies of one kind, for a run log note:
// the model points (cells) with any, the first EarlyNCVCellsKept of their
// IDs in input order, and the policies.
type CellTally struct {
	Cells      int
	FirstCells []string
	Policies   float64
}

// EarlyNCVLapses counts a group's policies lapsed by the net cash value
// trigger in their first 12 policy months with an account value above 0
// (graceStep).
type EarlyNCVLapses = CellTally

// EarlyNCVCellsKept is how many cell IDs a CellTally keeps.
const EarlyNCVCellsKept = 5

// addTally adds a policy's (model point id's) count to *t; nothing without.
func addTally(t **CellTally, id string, policies float64) {
	if !(policies > 0) {
		return
	}
	mergeTally(t, &CellTally{Cells: 1, FirstCells: []string{id}, Policies: policies})
}

// mergeTally adds another group's tally to *t.
func mergeTally(t **CellTally, o *CellTally) {
	if o == nil {
		return
	}
	if *t == nil {
		*t = &CellTally{}
	}
	e := *t
	e.Cells += o.Cells
	e.Policies += o.Policies
	for _, id := range o.FirstCells {
		if len(e.FirstCells) < EarlyNCVCellsKept {
			e.FirstCells = append(e.FirstCells, id)
		}
	}
}

// addEarlyNCV adds a policy's (model point id's) early net cash value
// lapses; nothing without.
func (a *Aggregate) addEarlyNCV(id string, lapses float64) { addTally(&a.EarlyNCV, id, lapses) }

// mergeEarlyNCV adds another group's early net cash value lapses.
func (a *Aggregate) mergeEarlyNCV(o *EarlyNCVLapses) { mergeTally(&a.EarlyNCV, o) }

// BonusFlows is the account value bonus column of a UL or IUL policy, or
// of a group's, on a line with a bonus
// (account_value_bonus_pct_by_policy_year): the part of the interest
// credited the bonus adds, all policies, from the account value module
// (Account value bonus there).
type BonusFlows struct {
	AVBonus []float64
}

// bonusCols are BonusFlows' monthly column, a policy's or a group's.
var bonusCols = colSet[BonusFlows]{
	{"AVBonus", func(b *BonusFlows) *[]float64 { return &b.AVBonus }, nil},
}

func (b *BonusFlows) clone() *BonusFlows { return cloneFlows(b, bonusCols) }

// writeBonus sets cf's bonus column from the account value projection f:
// nil without a bonus.
func writeBonus(cf *CashFlows, f *AccountValueFlows, avb *AccountValueBasis) {
	if len(avb.AVBonus) == 0 {
		cf.Bonus = nil
		return
	}
	cf.Bonus = &BonusFlows{AVBonus: append([]float64(nil), f.Total.AVBonus...)}
}

// addBonus adds a policy's (or another group's) bonus column; nothing
// without one.
func (a *Aggregate) addBonus(b *BonusFlows) {
	if b == nil {
		return
	}
	bonusCols.add(orNew(&a.Bonus, a.Len(), bonusCols), b)
}

// ulCorridor is the corridor factors by attained age for a UL basis'
// corridor.
func ulCorridor(c assumptions.Corridor) RatesByAge {
	switch c.Kind {
	case assumptions.CorridorGPT:
		return GPTCorridor()
	case assumptions.CorridorTable:
		return RatesByAge{StartAge: c.StartAge, Rates: c.Factors}
	}
	return RatesByAge{} // none: the death benefit is at least the account value
}

// ULCorridor returns the projection corridor factors for resolved UL terms.
func ULCorridor(c assumptions.Corridor) RatesByAge { return ulCorridor(c) }

// ulPremium is the planned premium pattern for a UL policy: the basis'
// premium block (or the modal premium, mp.Premium), with the UL premium
// load as its front-end load (or the load split at the record's target
// premium), the charge per premium, and the premium persistency and stop
// age; the load and the charge per premium capped at any guaranteed
// maximums (cappedLoads, ulcaps.go).
func ulPremium(ul *assumptions.PolicyUniversalLife, mp *ModelPoint) (*PremiumPattern, error) {
	var out PremiumPattern
	if mp.Premium != nil {
		out = *mp.Premium
	}
	out.FrontEndLoad, out.Persistency, out.StopAge = ul.PremiumLoad, ul.PremiumPersistency, ul.PremiumStopAge
	out.FrontEndLoadIndex, out.PersistencyIndex = assumptions.ListIndex{}, ul.PremiumPersistencyIndex // the UL load reads by policy year
	if ul.HasLoadSplit {
		if mp.UniversalLife.TargetPremium <= 0 {
			return nil, fmt.Errorf("%s: the premium load is split at the target premium (charges.premium_load_up_to_target_by_policy_year), so the record needs a target_premium", mp.ID)
		}
		out.LoadSplit = &TargetCommissions{Target: mp.UniversalLife.TargetPremium, UpToTarget: ul.PremiumLoadUpToTarget, Excess: ul.PremiumLoadExcess}
	}
	out.PerPremiumCharge = ul.PerPremiumCharge
	if ul.Guaranteed.Set&(assumptions.MaxPremiumLoad|assumptions.MaxPerPremiumCharge) != 0 {
		out.FrontEndLoad, out.LoadSplit, out.PerPremiumCharge = cappedLoads(ul, &out)
	}
	return &out, nil
}

// ulChecks checks a UL or IUL record against its basis' UL half, ul, as
// product (ul or iul) with its UL block at key block: secondary guarantee
// fields need guarantees in the basis, and the planned premium must be
// periodic.
func ulChecks(mp *ModelPoint, ul *assumptions.PolicyUniversalLife, product, block string) error {
	if len(ul.SecondaryGuarantees) == 0 && mp.UniversalLife.HasSecondaryGuaranteeFields() {
		f := SecondaryGuaranteeFields
		return fmt.Errorf("%s: %s and %s are for a line whose basis has %s.secondary_guarantees; this one has none", mp.ID, strings.Join(f[:len(f)-1], ", "), f[len(f)-1], block)
	}
	if g := &mp.UniversalLife.Grace; g.set() {
		if ul.GracePeriodMonths == 0 {
			return fmt.Errorf("%s: grace_months_in_default, grace_arrears_fees and grace_arrears_coi are for a line whose basis has %s.grace_period_months; this one has none", mp.ID, block)
		}
		if m := g.MonthsInDefault; m != nil && *m >= ul.GracePeriodMonths {
			return fieldErr(fmt.Errorf("%s: grace_months_in_default %d must be below %s.grace_period_months %d (a policy in default that long has lapsed)", mp.ID, *m, block, ul.GracePeriodMonths), fieldGraceMonths)
		}
	}
	if !mp.PeriodicPremiums() {
		return fmt.Errorf("%s: product %s takes a planned premium by a mode over more than one year: premium_mode annual, semiannual, quarterly or monthly, and pay_years above 1 (premium_stop_age can stop it earlier)", mp.ID, product)
	}
	if ul.UniversalLife != nil {
		return checkPremiumStopAge(mp, ul.PremiumStopAge, block)
	}
	return nil
}

// checkPremiumStopAge refuses a UL or IUL record issued at or above its
// basis' premium stop age (stopAge, above 0; block is the UL block's key):
// it would pay no planned premium.
func checkPremiumStopAge(mp *ModelPoint, stopAge int, block string) error {
	if stopAge > 0 && mp.IssueAge >= stopAge {
		return fmt.Errorf("%s: issue age %d is at or above %s.premium_stop_age %d, so the record would pay no planned premium; raise the stop age or check the record's issue age", mp.ID, mp.IssueAge, block, stopAge)
	}
	return nil
}

// checkULBasis checks a UL or IUL record against its basis' UL block as the
// in-force file is read: its issue age is below the premium stop age (the
// record's; a stop age that does not resolve for it is left to the
// projection, which reports it).
func (mp *ModelPoint) checkULBasis(b *assumptions.Basis) error {
	check := func(ul *assumptions.UniversalLife, block string) error {
		if !ul.PremiumStopAge.IsSet() {
			return nil
		}
		age, err := ul.PremiumStopAge.For(mp.Policy())
		if err != nil {
			return nil
		}
		return checkPremiumStopAge(mp, int(age), block)
	}
	switch {
	case b.UniversalLife != nil:
		return check(b.UniversalLife, "universal_life")
	case b.IndexedUniversalLife != nil && b.IndexedUniversalLife.UL != nil:
		return check(b.IndexedUniversalLife.UL, "indexed_universal_life")
	}
	return nil
}

// ulSetPremium sets a UL or IUL record's premium pattern (mp.Premium):
// ulPremium's, or the guarantee's minimum premium for a record that pays it
// (premium_pattern minimum).
func ulSetPremium(ul *assumptions.PolicyUniversalLife, mp *ModelPoint) error {
	var err error
	if mp.Premium, err = ulPremium(ul, mp); err != nil {
		return err
	}
	if mp.UniversalLife.PremiumPattern == PayMinimum {
		if err := minimumPremiumPattern(ul, mp, mp.Premium); err != nil {
			return err
		}
	}
	return nil
}

// ulAccounts adds a UL or IUL contract's secondary guarantees' shadow
// accounts (ulGuarantees) and its policy loans (setAVLoans, loans.go) to
// avb, and their opening values to values; it returns the shadow accounts'
// opening values (nil without guarantees).
func (e *Engine) ulAccounts(mp *ModelPoint, ul *assumptions.PolicyUniversalLife, pb *assumptions.PolicyBasis, avb *AccountValueBasis, cvb CashValueBasis, values map[string]float64) (map[string]float64, error) {
	var shadow map[string]float64
	if len(ul.SecondaryGuarantees) > 0 {
		var err error
		if shadow, err = ulGuarantees(ul, mp, pb.Lapse, avb, lastAttainableAge(pb, mp.IssueAge)); err != nil {
			return nil, err
		}
		if mg, ok := avb.Guarantee.(*MultiGuarantee); ok && e.rollAt > 0 { // a rolled snapshot's state at the start of month rollAt
			mg.rollMonth = mp.DurationMonths + e.rollAt
		}
		for k, v := range shadow {
			values[k] = v
		}
	}
	if err := e.setAVLoans(mp, pb.PolicyLoans, avb, cvb, values); err != nil { // policy loans (loans.go)
		return nil, err
	}
	return shadow, nil
}

// projectUL projects a universal life policy into cf. mp.DurationMonths is
// set.
func (e *Engine) projectUL(mp ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (Summary, error) {
	ul := pb.UniversalLife
	if ul == nil {
		return Summary{}, fmt.Errorf("%s: product ul needs universal_life", mp.ID)
	}
	if err := ulChecks(&mp, ul, ProductUL, "universal_life"); err != nil {
		return Summary{}, err
	}
	var avb AccountValueBasis
	cvb, err := e.ulSetup(&mp, ul, &avb)
	if err != nil {
		return Summary{}, err
	}
	values := map[string]float64{ulAccount: mp.AccountValue.Value}
	shadow, err := e.ulAccounts(&mp, ul, pb, &avb, cvb, values)
	if err != nil {
		return Summary{}, err
	}
	c := CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: mp,
		AccountValues: values, DBOption: mp.UniversalLife.DBOption}}
	res, err := e.runAV(c, avb, cvb, pb, cf)
	if err != nil {
		return Summary{}, err
	}
	var sum Summary
	e.ulWrite(&sum, cf, &res, &mp, pb, &avb, shadow)
	sum.UniversalLife = ul // for a statutory reserve (reserves/us_stat_ul.go)
	return sum, nil
}

// ulSetup sets a UL or IUL contract's premium (ulSetPremium) and its
// bases: avb, with the run's settings, and the cash value basis it
// returns. The caller runs ulChecks first.
func (e *Engine) ulSetup(mp *ModelPoint, ul *assumptions.PolicyUniversalLife, avb *AccountValueBasis) (CashValueBasis, error) {
	if err := ulSetPremium(ul, mp); err != nil {
		return CashValueBasis{}, err
	}
	var cvb CashValueBasis
	*avb, cvb = ulBases(ul, mp, e.tau)
	e.runSettings(avb)
	return cvb, nil
}

// ulWrite writes a UL or IUL contract's columns of cf from its cash value
// projection (the UL columns and surrenders, loans, grace, bonus and
// secondary guarantees), and its summary into sum.
func (e *Engine) ulWrite(sum *Summary, cf *CashFlows, res *CashValueResult, mp *ModelPoint, pb *assumptions.PolicyBasis, avb *AccountValueBasis, shadow map[string]float64) {
	f := &res.AccountValue.Flows
	e.writeULColumns(cf, res)
	e.writeAVLoans(cf, f, mp, pb.PolicyLoans)
	writeGrace(cf, f, avb)
	writeBonus(cf, f, avb)
	writeCaps(cf, f, avb)
	*sum = avSummary(pb, res)
	e.writeSG(cf, sum, avb, res, mp, shadow)
}

// writeULColumns writes a universal life contract's own columns of cf, and
// its surrenders and cash values, from its cash value projection: UL's and
// IUL's, and ISWL's, which adds its increased sum assured's amounts.
func (e *Engine) writeULColumns(cf *CashFlows, res *CashValueResult) {
	f := &res.AccountValue.Flows
	cf.mark(grpFace | grpUL)
	writeMaturities(cf, f)
	copy(cf.Face, f.Face)
	copy(cf.NetAmountAtRisk, f.NetAmountAtRisk)
	copy(cf.CorridorBinding, f.CorridorBinding)
	e.writeSurrenders(cf, res)
}

// graceStep is a default rule (AccountValueBasis.Default: a UL or IUL
// lapse trigger or grace period) in the account value month loop
// (accountvalue.go): a policy in default (its account value exhausted, or,
// from the rule's NetCashValueFrom, its net cash value at or below 0: the
// account value less the surrender charge, the loan balance and any
// guarantee deficit) lapses after the grace period unless a
// guarantee holds it, the charges it cannot cover owed as arrears, deducted
// with the next month's charges and from a death benefit in grace. Nil
// without a rule, where exits is the other alternative: an exhausted
// account value lapses the policies no guarantee keeps, that month.
type graceStep struct {
	rule *DefaultRule
	// month is the months in default so far (−1: not in default);
	// arrFees and arrCOI the arrears carried to the next month, per policy;
	// arrears this month's at τ.
	month                    int
	arrFees, arrCOI, arrears float64
	// earlyNCV is the policies lapsed in default on the net cash value in
	// their first 12 policy months with an account value above 0, for the
	// run's warning.
	earlyNCV float64
	// rollDur is the policy month a rolled snapshot asks the default state
	// at the start of (0 without, Engine.ForRoll), and rolled that state,
	// written at the end of the month before (rolled_av.go).
	rollDur int
	rolled  *GraceTerms
}

// start readies the step for a policy, from its default state at the
// valuation date (grace: not in default when blank).
func (g *graceStep) start(rule *DefaultRule, grace GraceTerms) {
	*g = graceStep{rule: rule, month: -1, arrFees: grace.ArrearsFees, arrCOI: grace.ArrearsCOI}
	if m := grace.MonthsInDefault; m != nil {
		g.month = *m
	}
}

// charges are the month's policy fees and COI with last month's arrears
// added, deducted with them.
func (g *graceStep) charges(policyFees, coi float64) (float64, float64) {
	if g == nil || !(g.arrFees+g.arrCOI > 0) {
		return policyFees, coi
	}
	return policyFees + g.arrFees, coi + g.arrCOI
}

// exits are the month's zero-AV lapses and whether a guarantee holds the
// policies at a zero account value (gs, nil for none): staying is the
// policies in force less the exits; avTau the account value at τ and
// tested that less any guarantee deficit; the charges before (uncut) and
// after the exhaustion cut give the arrears.
func (g *graceStep) exits(gs *guaranteeStep, dur int, premium, withdrawal float64, exhausted bool, debt, lives, staying, avTau, tested float64,
	uncutFees, policyFees, uncutCOI, coi float64) (zeroLapses float64, held bool) {
	if g == nil { // no default rule: an exhausted account value lapses, but for those a guarantee keeps
		if exhausted {
			kept := gs.kept(dur, premium, withdrawal, exhausted, debt)
			if kept < 1 {
				zeroLapses = staying * (1 - kept) // with an account value of 0, they take nothing
			}
			held = kept > 0 // kept in force by a guarantee at a zero account value
		}
		return zeroLapses, held
	}
	// In default: lapsing after the grace period, unless a guarantee holds
	// the policy.
	g.arrears = 0
	inDefault := exhausted && lives > 0 // a contract that has gone is not in default
	if g.rule.SurrenderCharge != nil && !inDefault && lives > 0 && dur >= g.rule.NetCashValueFrom {
		inDefault = tested-g.rule.SurrenderCharge(dur)-debt <= 0
	}
	kept := 0.0
	if inDefault {
		kept = gs.kept(dur, premium, withdrawal, exhausted, debt)
	}
	held = exhausted && kept > 0
	g.arrFees, g.arrCOI = 0, 0
	if inDefault && kept < 1 {
		g.month++
		if g.rule.GraceMonths > 0 { // the charges not covered, owed at τ
			g.arrears = uncutFees - policyFees + uncutCOI - coi
		}
		if g.month >= g.rule.GraceMonths {
			zeroLapses = staying * (1 - kept) // whatever the account value, they take nothing
			if !exhausted && avTau > 0 && dur < 12 {
				g.earlyNCV += zeroLapses
			}
		} else { // carried to the next month
			g.arrFees, g.arrCOI = uncutFees-policyFees, uncutCOI-coi
		}
	} else {
		g.month = -1
	}
	if dur+1 == g.rollDur { // a rolled snapshot's state at the start of the next month
		g.snapshot()
	}
	return zeroLapses, held
}

// graces reports whether a policy overloaned in policy month dur is given
// a grace period: with the net cash value trigger, tested that month, and
// a grace period. Its net cash value is at most 0 once the balance has
// reached the account value, so it is in default (exits) rather than
// surrendering (loanStep.overloanRates).
func (g *graceStep) graces(dur int) bool {
	return g != nil && g.rule.SurrenderCharge != nil && g.rule.GraceMonths > 0 && dur >= g.rule.NetCashValueFrom
}

// earlyNCVLapses is the policies lapsed on the net cash value in their
// first 12 policy months with an account value above 0 (0 without a rule).
func (g *graceStep) earlyNCVLapses() float64 {
	if g == nil {
		return 0
	}
	return g.earlyNCV
}

// deathBenefit is the death benefit per policy at τ: in grace, less the
// arrears.
func (g *graceStep) deathBenefit(db float64) float64 {
	if g == nil || !(g.arrears > 0) {
		return db
	}
	return math.Max(db-g.arrears, 0)
}

// write writes the policies in grace at the month-end (in force less the
// exits and maturities: staying) and their arrears, when none lapsed with
// a zero account value this month.
func (g *graceStep) write(f *AccountValueFlows, t int, zeroLapses, staying float64) {
	if g == nil {
		return
	}
	f.GraceInForce[t], f.GraceArrears[t] = 0, 0
	if g.month >= 0 && zeroLapses == 0 { // in grace at the month-end
		f.GraceInForce[t], f.GraceArrears[t] = staying, staying*g.arrears
	}
}

// bonusStep is an account value bonus (AccountValueBasis.AVBonus) in the
// account value month loop (accountvalue.go): an annual rate by policy year
// on top of each fixed, indexed and separate account's own rate, and the
// bonus's part of the interest. Nil without a bonus: every method then
// does nothing or returns 0.
type bonusStep struct {
	rates assumptions.RepeatingVector
	index assumptions.ListIndex // where the policy's months fall in rates
}

// rate is the bonus rate, annual, in policy month dur.
func (b *bonusStep) rate(dur int) float64 {
	if b == nil {
		return 0
	}
	return b.rates.AtMonth(b.index, dur)
}

// onTop adds an account's bonus to its monthly rate, when it has one,
// keeping its own rate and growth from τ (the guard stays: compounding by
// a zero bonus is not exact).
func (b *bonusStep) onTop(s *accountState, tau float64) {
	if b == nil || s.bonus == 0 {
		return
	}
	s.ownMonth, s.ownAfter = s.iMonth, math.Pow(1+s.iMonth, 1-tau)
	s.iMonth = (1+s.iMonth)*math.Pow(1+s.bonus, 1.0/12) - 1
}

// write writes an account's bonus part of the month's interest: the
// interest less that at the account's own rate (net is the account's net
// flow per policy at the contract's step, leaving the policies going then;
// exitGap the share of the month from the contract's step to the exits, over which the
// leavers' value grows, ContractAtMonthiversary).
func (b *bonusStep) write(f *AccountFlows, t int, s *accountState, lives, net, leaving, exitGap float64) {
	if b == nil {
		return
	}
	f.AVBonus[t] = 0
	if s.bonus != 0 {
		f.AVBonus[t] = lives*s.av*(s.iMonth-s.ownMonth) + (lives*net-leaving*s.avTau)*(s.growAfter-s.ownAfter)
		if s.gap != 1 { // the leavers' growth to the exits, less that at the own rate
			f.AVBonus[t] += leaving * s.avTau * (s.gap - math.Pow(1+s.ownMonth, exitGap))
		}
	}
}

// ulStep holds a policy's charge bases in the account value month loop
// (accountvalue.go) as function values chosen once per policy, not
// branches every month: what the M&E and rider fees are a % of
// (PctOfAVOn), what the net amount at risk is on (NAROn, with PctOfAVOn's
// coupling: after charges it leaves the % of AV fee out when that is taken
// after COI, and reads the face after the withdrawal), the COI (a table or a scale by attained age), the face the
// per-1,000 charge is on (Per1000On), and the maturity month. Never nil:
// every account value product has its bases (the defaults: the account
// value at the start of the month).
type ulStep struct {
	b        *AccountValueBasis
	id       string
	issueAge int
	matureAt int     // the policy month at whose end the contract matures; −1 for none
	meRate   float64 // MEFee + RiderFee, annual
	meOn     func(avStart, afterPremium float64) float64
	narOn    func(avStart, afterPremium, perPolicyFee, per1000, withdrawal, living, meFee float64) float64
	// nar is the net amount at risk on narOn's base: on the face at the
	// start of the month, or, on a base after the charges (net of the
	// withdrawal), on the face after the withdrawal.
	nar func(dbs *deathBenefitState, av, corridor, withdrawal float64) float64
	// meAfterCOI, when set, is the % of AV fee taken after COI.
	meAfterCOI func(afterPremium, perPolicyFee, per1000, coi, meRate float64) float64
	coi        func(u *ulStep, nar float64, attained, policyYear int) (float64, error)
	per1000On  func(face, initial float64) float64 // nil without a per-1,000 charge
	// caps is the guaranteed maximums' step (ulcaps.go), told each charge
	// where it is computed; nil without maximums.
	caps *capStep
}

// start chooses the policy's bases from b; caps is the policy's guaranteed
// maximums' step (nil for none).
func (u *ulStep) start(b *AccountValueBasis, id string, issueAge, matureAt int, caps *capStep) {
	*u = ulStep{b: b, id: id, issueAge: issueAge, matureAt: matureAt, meRate: b.MEFee + b.RiderFee,
		meOn: onStart, narOn: narOnStart, nar: narOnFace, coi: coiFromScale, caps: caps}
	if b.PctOfAVOn == assumptions.PctOfAVOnAfterPremium {
		u.meOn = onAfterPremium
	}
	switch b.NAROn {
	case assumptions.NAROnAfterPremium:
		u.narOn = narOnAfterPremium
	case assumptions.NAROnAfterPremiumAndCharges:
		u.narOn, u.nar = narOnAfterCharges, narAfterWithdrawal
		if b.PctOfAVOn == assumptions.PctOfAVOnAfterPremiumAndCOI { // taken after COI
			u.narOn = narOnAfterChargesButME
		}
	}
	if b.PctOfAVOn == assumptions.PctOfAVOnAfterPremiumAndCOI {
		u.meAfterCOI = meFeeAfterCOI
	}
	if b.COITable != nil {
		u.coi = coiFromTable
		if b.COITable.Guaranteed != nil {
			u.coi = coiFromTableCapped
		}
	}
	if len(b.Per1000FaceMonthly) > 0 {
		switch b.Per1000On {
		case assumptions.Per1000OnInitialFace:
			u.per1000On = per1000OnInitial
		case assumptions.Per1000OnGreaterOf:
			u.per1000On = per1000OnGreater
		default:
			u.per1000On = per1000OnFace
		}
	}
}

func onStart(avStart, afterPremium float64) float64        { return avStart }
func onAfterPremium(avStart, afterPremium float64) float64 { return afterPremium }

func narOnStart(avStart, afterPremium, perPolicyFee, per1000, withdrawal, living, meFee float64) float64 {
	return avStart
}

func narOnAfterPremium(avStart, afterPremium, perPolicyFee, per1000, withdrawal, living, meFee float64) float64 {
	return afterPremium
}

func narOnAfterCharges(avStart, afterPremium, perPolicyFee, per1000, withdrawal, living, meFee float64) float64 {
	narOn := afterPremium - perPolicyFee - per1000 - withdrawal - living
	narOn -= meFee
	return math.Max(narOn, 0)
}

func narOnFace(dbs *deathBenefitState, av, corridor, withdrawal float64) float64 {
	return dbs.nar(av, corridor)
}

func narAfterWithdrawal(dbs *deathBenefitState, av, corridor, withdrawal float64) float64 {
	return dbs.narAfterWithdrawal(av, corridor, withdrawal)
}

func narOnAfterChargesButME(avStart, afterPremium, perPolicyFee, per1000, withdrawal, living, meFee float64) float64 {
	return math.Max(afterPremium-perPolicyFee-per1000-withdrawal-living, 0)
}

func meFeeAfterCOI(afterPremium, perPolicyFee, per1000, coi, meRate float64) float64 {
	return math.Max(afterPremium-perPolicyFee-per1000-coi, 0) * meRate / 12
}

func coiFromScale(u *ulStep, nar float64, attained, policyYear int) (float64, error) {
	return coiAt(u.id, u.b.COIPer1000, nar, attained)
}

func coiFromTable(u *ulStep, nar float64, attained, policyYear int) (float64, error) {
	return u.b.COITable.monthly(nar, u.issueAge, policyYear), nil
}

// coiFromTableCapped is the COI from the table, capped at the guaranteed
// table's on the same net amount at risk (COITable.capped).
func coiFromTableCapped(u *ulStep, nar float64, attained, policyYear int) (float64, error) {
	return u.caps.coiCharge(u.b.COITable.capped(nar, u.issueAge, policyYear)), nil
}

func per1000OnFace(face, initial float64) float64    { return face }
func per1000OnInitial(face, initial float64) float64 { return initial }
func per1000OnGreater(face, initial float64) float64 { return math.Max(face, initial) }

// per1000 is the month's charge per 1,000 of face, per policy.
func (u *ulStep) per1000(face float64, policyYear int) float64 {
	if u.per1000On == nil {
		return 0
	}
	on := u.per1000On(face, u.b.InitialFace)
	u.caps.per1000Charge(on, policyYear) // a guaranteed maximum's, on the same face
	return on * u.b.Per1000FaceMonthly.At(policyYear) / 1000
}

// charges are the month's M&E and rider fees, net amount at risk and COI
// per policy, on the bases chosen: corridor is the death benefit's at the
// attained age.
func (u *ulStep) charges(dbs *deathBenefitState, corridor, avStart, afterPremium, perPolicyFee, per1000, withdrawal, living float64,
	attained, policyYear int) (meFee, nar, coi float64, err error) {
	meFee = u.meOn(avStart, afterPremium) * u.meRate / 12
	nar = u.nar(dbs, u.narOn(avStart, afterPremium, perPolicyFee, per1000, withdrawal, living, meFee), corridor, withdrawal)
	if coi, err = u.coi(u, nar, attained, policyYear); err != nil {
		return 0, 0, 0, err
	}
	if u.meAfterCOI != nil {
		meFee = u.meAfterCOI(afterPremium, perPolicyFee, per1000, coi, u.meRate)
	}
	u.caps.meFee(u, avStart, afterPremium, perPolicyFee, per1000, coi) // a guaranteed maximum's, on the same value
	return meFee, nar, coi, nil
}

// maturities are the policies maturing in policy month dur: those staying
// (before maturities) in the month at whose end the contract matures.
func (u *ulStep) maturities(dur int, staying float64) float64 {
	if dur == u.matureAt-1 {
		return staying
	}
	return 0
}
