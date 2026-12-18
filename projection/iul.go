package projection

// Indexed universal life (IUL): universal life whose account value is spread
// over index strategies. A line with product iul (whose basis must have an
// indexed_universal_life block) joins two contracts that are already here,
// without changing either:
//   - the UL contract (ul.go): COI, charges, death benefit options A and B
//     with the corridor, surrender charge per 1,000, premium persistency and
//     stop age, maturity, commissions split at the target premium, and
//     secondary guarantees (ulsg.go);
//   - the FIA strategy machinery (fia.go, fiacredit.go): cap, participation,
//     spread, trigger, fixed and specified strategies, their terms, current
//     rate overrides, index scenarios and option budget.
//
// The cell's in-force terms are the FIA's (strategies, strategy_values,
// strategy_current_rates, term_months_elapsed) and the UL's (db_option,
// target_premium, surrender_charge_face, the secondary guarantee fields),
// and the strategy_premium_allocation (FIATerms.PremiumAllocation).
//
// The contract, per model point (a cell):
//   - Accounts: UL's account value and cash value bases (ulBases) with the
//     fixed account replaced by one account per strategy the cell holds, in
//     its order, built as an FIA's are (fiaCrediting, fiaTerms): an index
//     strategy is an indexed account credited at each term end, on its
//     value then (policies leaving mid-term forfeit the term's credit; no
//     partial-term credit), a fixed strategy a fixed account credited
//     monthly. The secondary guarantees' shadow accounts (ulGuarantees)
//     come after them, credited at their own rates, never at an index.
//   - Premiums: UL's (the planned premium times the premium persistency,
//     every premium paid when it is left out or empty,
//     to pay_years or premium_stop_age, less the premium load), allocated
//     by the record's strategy_premium_allocation, else by its strategy
//     values' shares at the projection start (equally when they are all
//     0). A record with no strategies yet takes the basis'
//     default_premium_allocation, each strategy starting at 0.
//   - Deductions (COI on the NAR of the total account value, the policy
//     fee, the charge per 1,000, the % of AV charge) and partial
//     withdrawals: from every strategy in proportion to its value
//     (charge_source pro_rata, the account value module's rule). With
//     charge_source fixed_first the deductions and withdrawals come from
//     the fixed strategies first (fixedFirst, a Rebalancer: the module takes them pro
//     rata at τ, and at the month-end what they took from the index
//     strategies beyond what the fixed strategies could not cover is moved
//     back to them from the fixed strategies).
//   - Death benefit (options A and B, corridor), surrender value (total AV
//     less the surrender charge per 1,000), maturity, commissions on the
//     target and excess premium, secondary guarantees and their lapse
//     override: UL's, on the total account value.
//   - Dynamic lapse compares the cell's fixed strategies' declared rate
//     (their average weighted by value, as an FIA's: dynamicLapse) with the
//     market rate; a cell with none is an error.
//   - The option budget, index credits and strategy values are reported as
//     an FIA's (CashFlows.FIA, so the FIA output columns and
//     pv_option_budget apply), and the UL columns as a UL's.
//
// Policy loans (loans.go) are standard loans, whose collateral account is
// outside the strategies (it sources no charges), or participating loans
// (policy_loans.type participating), whose loaned value stays in the
// strategies and goes on being credited at their rates (no transfer, so
// fixed_first is unaffected). A standard loan's collateral (the new loan
// and the capitalized interest swept to the collateral account at τ) is
// taken from the strategies as policy_loans.collateral_from says: the
// fixed strategies first (fixed_first) or every strategy in proportion to
// its value after the month's deductions (pro_rata); left out, as the
// charge_source. The loan step takes it pro rata, and fixedFirst moves the
// index strategies' share back when it comes from the fixed strategies
// first. Not modeled: overloan protection, cumulative
// (alternate) minimum credits and partial-term credits.

import (
	"fmt"
	"math"

	"github.com/actuarigo/actuarigo/assumptions"
)

// validateIUL checks an indexed universal life policy on its own (the
// strategy names against the basis when it is projected): UL's death
// benefit option, FIA's strategy checks, and the premium allocation. A
// record may hold no strategies yet when the basis gives a
// default_premium_allocation (checked against the basis).
func (mp *ModelPoint) validateIUL() error {
	switch mp.UniversalLife.DBOption {
	case "":
		return needsError(mp.ID, ProductIUL, fieldDBOption)
	case DBReturnOfPremium:
		return fieldErr(fmt.Errorf("%s: death benefit option C is not yet supported for product iul", mp.ID), "db_option")
	}
	f := mp.FIA
	if len(f.Strategies) == 0 {
		if len(f.Values) > 0 || len(f.CurrentRates) > 0 || len(f.ReturnsToDate) > 0 || len(f.PremiumAllocation) > 0 {
			return fieldErr(fmt.Errorf("%s: strategy_values, strategy_current_rates, strategy_term_returns_to_date and strategy_premium_allocation need strategies", mp.ID),
				"strategy_values", "strategy_current_rates", "strategy_term_returns_to_date", "strategy_premium_allocation", "strategies")
		}
		return nil
	}
	return mp.validateFIA(ProductIUL) // with the premium allocation (checkAllocation)
}

// iulStrategies is a cell's strategies, their values per policy at the
// projection start and each one's share of new premiums: the record's, its
// allocation as an FIA's is (fiaAllocation: a record whose strategy values
// are all 0 and that gives no allocation takes the basis' default), or, for
// a record that holds none yet, the basis' default allocation, every
// strategy starting at 0 (set in mp.FIA).
func iulStrategies(mp *ModelPoint, iul *assumptions.PolicyIUL) (names []string, values, alloc []float64, err error) {
	f := mp.FIA
	if len(f.Strategies) > 0 {
		if alloc, err = fiaAllocation(mp, blockIUL, iul.DefaultPremiumAllocation); err != nil {
			return nil, nil, nil, err
		}
		return f.Strategies, f.Values, alloc, nil
	}
	if len(iul.DefaultPremiumAllocation) == 0 {
		return nil, nil, nil, fmt.Errorf("%s: product iul needs strategies (and strategy_values), or indexed_universal_life.default_premium_allocation in the basis", mp.ID)
	}
	if mp.AccountValue.Value != 0 {
		return nil, nil, nil, fmt.Errorf("%s: account_value %v and no strategies: give the strategies it is held in (the default premium allocation is for records with no account value yet)", mp.ID, mp.AccountValue.Value)
	}
	for _, s := range iul.DefaultPremiumAllocation {
		names, values, alloc = append(names, s.Name), append(values, 0), append(alloc, s.Share)
	}
	mp.FIA.Strategies, mp.FIA.Values = names, values // as the cell is projected (and summarized)
	return names, values, alloc, nil
}

// checkIULBasis checks a record against the line's IUL basis, as it is
// read (InforceReader.SetBasis), as checkBasis does an FIA's: its strategies
// must be in the basis, a record with none needs the basis' default
// allocation, and, with dynamic lapse, one of its strategies must be fixed.
// Projection checks the same (projectIUL).
func (mp *ModelPoint) checkIULBasis(b *assumptions.Basis) error {
	iul := b.IndexedUniversalLife
	if iul == nil {
		return nil
	}
	names := mp.FIA.Strategies
	if len(names) == 0 {
		if len(iul.DefaultPremiumAllocation) == 0 {
			return fieldErr(fmt.Errorf("%s: product iul needs strategies (and strategy_values), or indexed_universal_life.default_premium_allocation in the basis", mp.ID), "strategies", "strategy_values")
		}
		for _, s := range iul.DefaultPremiumAllocation {
			names = append(names, s.Name)
		}
	}
	return mp.checkStrategies(blockIUL, names, iul.Indexed.Strategies, iul.DefaultPremiumAllocation, b)
}

// projectIUL projects an indexed universal life policy into cf.
// mp.DurationMonths is set.
func (e *Engine) projectIUL(mp ModelPoint, pb *assumptions.PolicyBasis, cf *CashFlows) (Summary, error) {
	iul := pb.IndexedUniversalLife
	if iul == nil {
		return Summary{}, fmt.Errorf("%s: product iul needs indexed_universal_life", mp.ID)
	}
	ul, fia := iul.PolicyUL, iul.PolicyFIA
	if err := ulChecks(&mp, ul, ProductIUL, "indexed_universal_life"); err != nil {
		return Summary{}, err
	}
	names, startValues, alloc, err := iulStrategies(&mp, iul)
	if err != nil {
		return Summary{}, err
	}
	dur, elapsed, err := termElapsed(&mp)
	if err != nil {
		return Summary{}, err
	}
	var avb AccountValueBasis
	cvb, err := e.ulSetup(&mp, ul, &avb)
	if err != nil {
		return Summary{}, err
	}
	// The strategies replace the UL's fixed account.
	set, err := buildStrategies(&mp, fia, strategyInputs{key: "indexed_universal_life", names: names, values: startValues, alloc: alloc, pricing: e.renewal, offset: e.monthOffset, rollAt: e.rollAt,
		dur: dur, elapsed: elapsed, replace: true, dynamicLapse: pb.Lapse.Dynamic != nil}, &avb)
	if err != nil {
		return Summary{}, err
	}
	values := set.values
	shadow, err := e.ulAccounts(&mp, ul, pb, &avb, cvb, values)
	if err != nil {
		return Summary{}, err
	}
	// The deductions and the loans' collateral from the fixed strategies
	// first: the collateral as collateral_from says, else as the charges.
	charges := iul.ChargeSource == assumptions.ChargeFixedFirst
	loans := charges
	if pl := pb.PolicyLoans; pl != nil {
		from := iul.ChargeSource
		if pl.CollateralFrom != "" {
			from = pl.CollateralFrom
		}
		loans = from == assumptions.ChargeFixedFirst
	}
	if charges || loans {
		if avb.Rebalancer, err = newFixedFirst(&mp, &avb, charges, loans); err != nil {
			return Summary{}, err
		}
	}
	c := CashValueContract{AccountValueContract: AccountValueContract{ModelPoint: mp,
		AccountValues: values, DBOption: mp.UniversalLife.DBOption}}
	res, err := e.runAV(c, avb, cvb, pb, cf)
	if err != nil {
		return Summary{}, err
	}
	var sum Summary
	e.ulWrite(&sum, cf, &res, &mp, pb, &avb, shadow)
	// After ulWrite: the strategies' columns and summary fields are not
	// ulWrite's, so the order moves nothing.
	if err := e.writeStrategies(cf, &sum, &mp, &res, &avb, &set); err != nil {
		return Summary{}, err
	}
	// For a statutory reserve that values the strategies (us_stat AG 36,
	// reserves/us_stat_iul.go): the UL half's terms and the indexed
	// contract's snapshot, as an FIA's.
	if reader, ok := e.reserves.(interface{ WantsIndexedULValuation() bool }); ok && reader.WantsIndexedULValuation() {
		sum.UniversalLife = ul
		sum.Deferred = e.indexedValuation(&mp, fia, pb.MaturityAge, &set, &avb)
	}
	return sum, nil
}

// fixedFirst is charge_source fixed_first: a Rebalancer that, at each
// month-end, moves back to the index strategies, from the fixed ones, what
// the month's deductions took from them beyond the share the fixed
// strategies could not cover.
//
// The account value module takes the month's deductions D (COI, fees,
// charge per 1,000, % of AV charge and the partial withdrawal) at τ from
// every account in proportion to its value then, pre_j: account j keeps
// pre_j × k, k = 1 − D / Σ pre. Under fixed_first the fixed strategies
// would give min(D, F), F = Σ pre over the fixed ones, and the index
// strategies the rest, D − min(D, F), in proportion to pre_j. So index
// strategy j is owed T_j = pre_j × (1 − k) − (D − min(D, F)) × pre_j / I
// (I = Σ pre over the index ones; T_j ≥ 0), which is moved to it from the
// fixed strategies at the month-end after applying their remaining-month
// growth to the transferred funds.
//
// The rebalancer takes pre_j as the module made it (RebalanceAccount): each
// account's value at the start of the month grown to τ (with any account
// value bonus, so each strategy keeps its own bonus) plus the premium that
// reached it (after the load and bonus, and after any guarantee deficit's
// repayment, so a premium that only repaid the deficit moves nothing); k is
// then the fixed strategies' month-end value brought back to τ over their
// pre.
//
// The intended transfer is measured at τ. Taking that fraction of each
// fixed strategy's remaining value converts it to month-end dollars,
// including each donor's own remaining-month growth. Indexed recipients
// receive exactly the amount actually removed. In a month that ends an
// index term the module credited the term's rate on the value after the
// pro rata deductions; under fixed_first the moved value was in the index
// strategy all along, so the recipient is also credited the term's rate on
// what it receives (RebalanceAccount.Rate and Credit). The partial
// withdrawal is part of D here, so it too comes from the fixed strategies
// first.
//
// Standard policy loans. The loan step moves the new loan and the interest
// swept, L, from every strategy at τ to the collateral account, after the
// deductions and in proportion to the values then (RebalanceAccount.Loan):
// every strategy keeps the share c = 1 − L / Σ (values after the
// deductions). Taken from the fixed strategies first (collateral_from
// fixed_first, by default with charge_source fixed_first), L is a
// deduction like D: k above is then the share left after both, which is
// the rebalancer's rule as it stands (loansFirst with chargesFirst). Taken
// pro rata (collateral_from pro_rata) after the deductions from the fixed
// strategies first, every strategy's value after those deductions is
// scaled by c, so T_j, worked on the deductions alone (k over the values
// before the loan), is moved scaled by c. Taken from the fixed strategies
// first after deductions taken pro rata (charge_source pro_rata), T_j is
// worked as above on the loan alone, with the values after the deductions
// (pre_j × k) for pre_j and c for k.
type fixedFirst struct {
	fixed []bool    // per real account: a fixed strategy
	pre   []float64 // per policy: each account at τ before deductions
	// chargesFirst and loansFirst say what comes from the fixed strategies
	// first: the deductions (charge_source fixed_first) and the standard
	// loans' collateral (collateral_from fixed_first).
	chargesFirst, loansFirst bool
}

// newFixedFirst builds the fixed_first rebalancer for a contract whose
// premium pattern is set, its strategies first among avb's accounts, for
// the deductions (charges) or the loans' collateral (loans) or both from
// the fixed strategies first.
func newFixedFirst(mp *ModelPoint, avb *AccountValueBasis, charges, loans bool) (*fixedFirst, error) {
	if p := mp.premiumPattern(); p != nil && p.Type == FixedPctPremium {
		what := "charge_source fixed_first"
		if !charges {
			what = "policy_loans.collateral_from fixed_first"
		}
		return nil, fmt.Errorf("%s: %s needs a premium that is an amount, not a share of face or account value", mp.ID, what)
	}
	r := &fixedFirst{chargesFirst: charges, loansFirst: loans}
	for _, a := range avb.Accounts {
		if a.Kind == ShadowAccount || a.Kind == CollateralAccount { // policy loans: the collateral sources no charges
			continue
		}
		r.fixed = append(r.fixed, a.Kind == FixedAccount)
	}
	r.pre = make([]float64, len(r.fixed))
	return r, nil
}

// Rebalance moves the fixed_first transfers in policy month dur (see
// fixedFirst).
func (r *fixedFirst) Rebalance(dur int, ends []float64, month []RebalanceAccount) {
	var sumPre, preF, preI, tauF, endF, loanF float64
	for j := range ends {
		m := &month[j]
		r.pre[j] = m.Start*m.GrowTo + m.In
		if r.fixed[j] {
			preF += r.pre[j]
			tauF += ends[j] / m.GrowAfter // its value at τ, after deductions
			endF += ends[j]
			loanF += m.Loan
		} else {
			preI += r.pre[j]
		}
		sumPre += r.pre[j]
	}
	if preF <= 0 || preI <= 0 || tauF <= 0 || endF <= 0 {
		return // nothing in the fixed strategies to take the deductions, or no index strategy to spare
	}
	k := tauF / preF // the share of every account's value at τ left after the deductions (and, loansFirst, the loans)
	// T_j is worked on each pre_j × on, and moved scaled by scale (see
	// fixedFirst): 1 and 1 when both come from the fixed strategies first.
	on, scale := 1.0, 1.0
	if !r.loansFirst || !r.chargesFirst {
		aF := tauF + loanF // the fixed strategies at τ before the loans
		if aF <= 0 {
			return
		}
		k, scale = aF/preF, tauF/aF
		if !r.chargesFirst { // the loans alone, on the values after the deductions
			on, k, scale = k, scale, 1
			sumPre, preF, preI = sumPre*on, aF, preI*on
		}
	}
	if preI <= 0 {
		return
	}
	d := sumPre * (1 - k)
	rest := d - math.Min(d, preF) // what the index strategies give under fixed_first
	// This fraction is in τ dollars on both sides. Apply it to each
	// donor's month-end value to preserve the intended deduction priority,
	// even when negative growth makes its month-end balance smaller.
	fraction := math.Min(math.Max((preI*(1-k)-rest)*scale/tauF, 0), 1)
	moved := 0.0
	last := -1
	for j := range ends {
		if r.fixed[j] {
			before := ends[j]
			ends[j] = before * (1 - fraction)
			moved += before - ends[j]
		} else if r.pre[j]*on > 0 {
			last = j
		}
	}
	// Credit only the represented donor debit. Assign any rounding
	// remainder to the last positive recipient deterministically.
	remaining := moved
	for j := range ends {
		if !r.fixed[j] && r.pre[j]*on > 0 {
			credit := remaining
			if j != last {
				credit = math.Min(moved*(r.pre[j]*on)/preI, remaining)
			}
			ends[j] += credit
			remaining -= credit
			// A term ending this month: the moved value earns the term's
			// credit, as it would have had it never left.
			month[j].Credit = credit * month[j].Rate
			ends[j] += month[j].Credit
		}
	}
}

// rebalanceStep is the Rebalancer in the account value month loop
// (accountvalue.go, AccountValueBasis.Rebalancer): at the month-end, before
// the ISWL conversion, the real accounts' values moved between them. Nil
// without a rebalancer: monthEnd then does nothing.
type rebalanceStep struct {
	r     Rebalancer
	month []RebalanceAccount // per real account, reused
}

// monthEnd rebalances the real accounts' month-end values into ends when
// policies stay in force (staying > 0), and checks it moved no value.
func (r *rebalanceStep) monthEnd(id string, dur int, staying float64, accts []accountState, realIdx []int, ends []float64) error {
	if r == nil || staying <= 0 {
		return nil
	}
	sum := 0.0
	r.month = r.month[:0]
	for j, k := range realIdx {
		s := &accts[k]
		ends[j] = s.end
		sum += ends[j]
		rate := 0.0
		if s.term > 1 && s.creditsAt(dur) { // the term's credit at this month-end
			rate = s.rate
		}
		r.month = append(r.month, RebalanceAccount{Start: s.av, In: s.in, GrowTo: s.growTo, GrowAfter: s.growAfter, Loan: -s.loanIn, Rate: rate})
	}
	r.r.Rebalance(dur, ends, r.month)
	after := 0.0
	for j, k := range realIdx {
		after += ends[j]
		if c := r.month[j].Credit; c != 0 { // the credit on value moved in: the account's credit, kept out of its transfer
			s := &accts[k]
			s.credit += c
			s.end += c
			sum += c
		}
	}
	if math.Abs(after-sum) > 1e-9*math.Max(1, math.Abs(sum)) {
		return fmt.Errorf("%s: rebalancing in policy month %d changed the account value from %v to %v", id, dur, sum, after)
	}
	return nil
}
