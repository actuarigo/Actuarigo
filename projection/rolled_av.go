package projection

// The rolled snapshot of the account value products (VB01_4d): a base
// record of any of the five, FDA, FIA, UL, IUL and ISWL, rolled to the
// start of month t, each state the account value loop carries across
// months (avSteps) at t as the in-force field that holds it. The state is
// written on the record's result only on a roll (Engine.ForRoll):
// writeRolledAV, called by the shared pieces (runAV, projectDeferred),
// never by a product's own wrapper. The field table is rolledAVFields, one
// row per avSteps field, checked by TestRolledAVFieldsCoverSteps.

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"

	"github.com/actuarigo/actuarigo/assumptions"
)

// RolledAccountValue is an account value contract's state per policy at
// the start of month Month of a roll (Engine.ForRoll): each account's
// value and declared rate, in basis order, and the guaranteed minimum cash
// value. Written by writeRolledAV, read by RollRecord.
type RolledAccountValue struct {
	Month    int
	Accounts []RolledAccount
	// Face is the face per policy at the start of Month (AccountValueFlows.Face).
	Face float64
	// Grace is a UL or IUL policy's default state at the start of Month
	// (nil without a grace period).
	Grace *GraceTerms
	// LoanBalance is the policy loan per policy at the start of Month
	// (0 without loans).
	LoanBalance float64
	// IncreasedFace is the ISWL additions' face per policy at the cut.
	IncreasedFace float64
	// Minimum is the guaranteed minimum cash value per policy at the start
	// of Month (nil: the contract has none).
	Minimum *float64
	// Strategies are an FIA's or IUL's index strategies' state at the start
	// of Month, in the record's order (writeRolledStrategies); nil for other
	// products.
	Strategies []RolledStrategy
	// GLWB is a GLWB rider's state at the start of Month (nil without one).
	GLWB *GLWBRolled
	// SG is a UL or IUL policy's secondary guarantees' state at the start
	// of Month (nil without them).
	SG *SGRolled
	// StrategyNames are the strategies in the record's order (an IUL new
	// issue on the default allocation names none of its own).
	StrategyNames []string
	// Lives are the policies of the projection that wrote it in force at
	// the start of Month (a GLWB cell's pool's own).
	Lives float64
	// Split is a partially utilized GLWB cell's pools at the start of
	// Month (nil for a contract projected as one): see rolledSplitOf.
	Split *GLWBSplit
	// Allocation is each strategy's share of new premiums as the
	// projection resolved it (strategySet.alloc): the rolled record states
	// it, its strategy values' shares having moved.
	Allocation []float64
}

// RolledStrategy is an FIA or IUL strategy's state at the start of the
// rolled month: the override parameter of the term in progress then
// (strategy_current_rates; nil: the basis') and the index return of that
// term from its start (strategy_term_returns_to_date; nil: none, or a term
// starting then). Refusal, when set, says why the strategy's state is not
// exported.
type RolledStrategy struct {
	Current, ToDate *float64
	// Average is a monthly average strategy's term so far, part-way
	// through at t (nil: none, or a term starting then).
	Average *AverageToDate
	Refusal string
}

// clone is a deep copy of r (nil for nil).
func (r *RolledAccountValue) clone() *RolledAccountValue {
	if r == nil {
		return nil
	}
	c := *r
	c.Accounts = slices.Clone(r.Accounts)
	c.Strategies = slices.Clone(r.Strategies)
	c.Allocation = slices.Clone(r.Allocation)
	c.StrategyNames = slices.Clone(r.StrategyNames)
	if r.GLWB != nil {
		g := *r.GLWB
		c.GLWB = &g
	}
	if r.Grace != nil {
		g := *r.Grace
		c.Grace = &g
	}
	if r.Split != nil {
		x := *r.Split
		x.Pools = make([]*RolledAccountValue, len(r.Split.Pools))
		for i, p := range r.Split.Pools {
			x.Pools[i] = p.clone()
		}
		c.Split = &x
	}
	if r.SG != nil {
		g := *r.SG
		g.Dead, g.Last, g.Premium = slices.Clone(g.Dead), slices.Clone(g.Last), slices.Clone(g.Premium)
		g.Paid, g.Due, g.Names = slices.Clone(g.Paid), slices.Clone(g.Due), slices.Clone(g.Names)
		c.SG = &g
	}
	if r.Minimum != nil {
		m := *r.Minimum
		c.Minimum = &m
	}
	return &c
}

// RolledAccount is one account's value per policy at the start of the
// rolled month and its rate: the declared rate of the guarantee period in
// progress then (a fixed account credited at a declared rate), else the
// rate credited that month.
type RolledAccount struct {
	Name  string
	Kind  AccountKind
	Value float64
	Rate  float64
}

// rolledAVFields is the field table of the account value products' rolled
// snapshot: every step of the account value month loop (avSteps) and the
// loop's own state across months, with what of its month-t state is
// exported, or why it holds none; a step whose state can be refused names
// each refusal (refusals, as the code words it).
var rolledAVFields = []rolledField{
	{step: "accounts", fields: []string{"account_value", "credited_rate"}, how: "each account's prior AVAtEnd per policy, or AVStart[t] ÷ InForce[t] for pools with transfers; " +
		"the declared rate of the guarantee period in progress at t (AccountFlows.declared[t]) as the record's current rate, which holds to the period's end as the base's did; " +
		"refused: a contract with other than one fixed account and no strategies (one credited_rate holds one rate); an FIA's or IUL's strategies are its first accounts (rollStrategies), " +
		"a renewal's committed contractual parameter is retained for the term in progress; refused: a missing or unrepresentable committed renewal (renewalSnapshot.snapshotRate), or a return to date the index scenarios cannot measure (rolledToDate)",
		refusals: []string{"%s: rolled snapshot: an account value contract with %d fixed accounts is not supported yet (VB01_4d)", "strategy "}},
	{step: "minimum", fields: []string{"minimum_cash_value"}, how: "the guaranteed minimum cash value per policy at τ of month t−1 grown to its end, (1 + rate)^((1−τ)/12), as GuaranteedMinimum carries it into month t"},
	{step: "loans", fields: []string{"loan_balance", "loan_collateral", "account_value", "strategy_values"}, how: "loanStep.rolledBalance; a standard loan's collateral account at t as loan_collateral, " +
		"stated inside account_value, each earning account scaled by (earning + collateral) ÷ earning so that setAVLoans' proportional cut leaves it; with zero earnings the first strategy carries all collateral and the full cut restores exact zero earnings; the resolved premium allocation is retained; a participating loan has no collateral"},
	{step: "pool", fields: []string{"glwb_withdrawing_policies", "glwb_withdrawing_values", "glwb_withdrawing_base", "glwb_withdrawing_amount", "glwb_withdrawing_roll_up_base", "glwb_withdrawing_minimum_cash_value"},
		how: "a partially utilized GLWB cell's pools: exported while nobody has started by t (the cell is its not-withdrawing pool); " +
			"once a withdrawing pool has contracts, split by state (rolledSplitOf); when more start after t, the pool they join (the last, not exhausted) is carried on the not-withdrawing record " +
			"(glwb_withdrawing_*, carryPool; projectGLWBCell starts its first withdrawing pool from it, VB01_13c); " +
			"refused: a withdrawing pool whose declared rate, strategies but their values, premiums or commission paid or roll-up years differ from the not-withdrawing record's, or a split not exported",
		refusals: []string{"%s: rolled snapshot: a GLWB cell part-way through its utilization, with more starting after the month rolled to, whose withdrawing pool's %s differs from its policies not withdrawing, is not supported yet (VB01_13c)", "a GLWB cell part-way through its utilization, with contracts withdrawing by the month rolled to and more starting after"}},
	{step: "glwb", fields: []string{"glwb_benefit_base", "glwb_withdrawals_started", "glwb_start_age", "glwb_roll_up_years", "glwb_guaranteed_amount", "glwb_utilization_reached", "glwb_roll_up_base"}, how: "the rider's state at the start of month t (GLWB.snapshot): " +
		"the base B (not started) or S (started, u = 1) as glwb_benefit_base, the start age the guaranteed amount was locked at (checked to reproduce A), the roll-up anniversaries counted from the valuation date; " +
		"a simple roll-up's base as glwb_roll_up_base; exhausted contracts at a zero account value pay from the start; " +
		"refused: a credited-interest roll-up or income increase mid-year, a contract part-way through its utilization that the cell split does not cover, an exhausted contract with an account value",
		refusals: []string{"a GLWB roll-up or income increase on credited interest part-way through the policy year", "a GLWB cell part-way through its utilization", "an exhausted GLWB contract with an account value"}},
	{step: "shadow", fields: []string{"shadow_account_value"}, how: "each shadow account's AVAtEnd[t-1], in guarantee order"},
	{step: "guarantee", fields: []string{"sg_status", "sg_lost_guarantees", "sg_failed_last_test", "sg_premiums_paid", "sg_minimum_due"}, how: "the members' state at the start of month t (MultiGuarantee.snapshot): lost (all members failed for good: sg_status lost), " +
		"some lost and others holding: sg_lost_guarantees, the lost members' names; each premium test's premiums paid and due at τ of month t − 1 restated as openings at t; an annual test failed at its last anniversary and holding the failure: sg_failed_last_test"},
	{step: "deficit", fields: []string{"sg_deficit"}, how: "DeficitAtEnd[t − 1], the deficit per policy staying at the end of month t − 1"},
	{step: "grace", fields: []string{"grace_months_in_default", "grace_arrears_fees", "grace_arrears_coi"}, how: "the months in default and the fees and COI in arrears carried into month t (graceStep.snapshot, at the end of month t − 1)"},
	{step: "bonus", how: "no state across months: the account value bonus rate by policy year, read on the issue date's policy year clock, which the rolled record keeps"},
	{step: "ul", fields: []string{"surrender_charge_face", "initial_face"}, how: "UL's and IUL's charge bases and maturity, chosen once per policy from the basis and the issue age; " +
		"a face changed by t (withdrawals under the level option) keeps the charges' faces as at the start: surrender_charge_face and initial_face, the base record's face where it gives none"},
	{step: "dynamic", how: "no state across months: dynamic lapse reads the declared rate (exported) and the market rate from the scenario (Rolled shifts it)"},
	{step: "rebalance", how: "no state across months: the IUL Rebalancer (fixed_first) works each month on the strategies' values at τ, from the values at the start of the month (strategy_values, exported)"},
	{step: "conversion", fields: []string{"guaranteed_fund", "increased_face"}, how: "the guaranteed fund (the shadow account) per policy at t and the increased sum assured bought to t (inc[t] per policy); " +
		"the conversion's carry restarts from the fund's excess over the guaranteed fund at t, which is what the base carries after the month's conversion"},
	{step: "caps", how: "no state across months the record does not rebuild: the premiums paid in the policy year against the target come from the record's dates (paidInPolicyYear), " +
		"the maximums and cuts are the month's, and the first year a charge was cut is for the run's warning only"},
	{step: "pwCap", how: "no state across months: each month's cap is the cash value at its start less the loan, which the rolled record's opening reproduces"},
	{step: "rateClamped", how: "no state across months: a run warning"},
	{step: "store", how: "no state of its own: the storage the steps point at"},
}

// writeRolledAV writes an account value contract's state at the start of
// month t into cf.RolledAV (allocated on the first roll; a run without a
// roll never reaches it): each account's value per policy and declared
// rate, and the face per policy then. Called by runAV, which every account
// value product's projection runs.
func writeRolledAV(cf *CashFlows, res *CashValueResult, t int) {
	if cf.RolledAV == nil {
		cf.RolledAV = &RolledAccountValue{}
	}
	r := cf.RolledAV
	f := &res.AccountValue.Flows
	r.Month, r.Accounts, r.Minimum, r.Strategies, r.Allocation, r.GLWB, r.SG, r.StrategyNames = t, r.Accounts[:0], nil, nil, nil, nil, nil, nil
	r.Face, r.LoanBalance, r.IncreasedFace, r.Split = f.Face[t], 0, 0, nil
	r.Grace = nil
	if st := f.steps; st != nil && st.grace != nil && st.grace.rolled != nil {
		g := *st.grace.rolled
		r.Grace = &g
	}
	lives := f.InForce[t]
	r.Lives = lives
	if lives > 0 && f.steps.loans != nil {
		r.LoanBalance = f.steps.loans.rolledBalance
	}
	for i := range f.Accounts {
		a := &f.Accounts[i]
		ra := RolledAccount{Name: a.Name, Kind: a.Kind, Rate: a.CreditedRate[t]}
		if a.declared != nil {
			ra.Rate = a.declared[t]
		}
		if lives > 0 {
			// The prior ending register includes rebalancing and conversion.
			// Multiplying by survivors and dividing back can move the last
			// bit and change the month in which deductions exhaust a fund.
			ra.Value = a.AVAtEnd[t-1]
			if f.steps.pool != nil { // starters can change the opening after month-end
				ra.Value = a.AVStart[t] / lives
			}
		}
		r.Accounts = append(r.Accounts, ra)
	}
}

// writeRolledMinimum captures the completed final cash-value pass's actual
// month-end minimum per policy, before scratch storage is reused. Month t's
// opening is month t-1's ending, including redetermination and end-year fees.
// terms are the policy's.
func writeRolledMinimum(cf *CashFlows, terms *assumptions.PolicyContractTerms) error {
	r := cf.RolledAV
	if r == nil || terms == nil || terms.MinimumCashValue.PremiumPct == 0 {
		return nil
	}
	end := cf.MinimumCashValueEOM()
	if r.Month < 1 || r.Month > len(end) {
		return fmt.Errorf("rolled snapshot: minimum cash value month %d is outside month-end values 1 to %d", r.Month, len(end))
	}
	v := end[r.Month-1]
	r.Minimum = &v
	return nil
}

// rollAccountValue rolls an account value record (RollRecord): the record
// scaled by its survivors at t with each account's value per policy, the
// declared rate in progress and the minimum cash value then.
func (e *Engine) rollAccountValue(mp *ModelPoint, res *Result, t int) ([]ModelPoint, error) {
	f := &res.Flows
	lives := f.InForce[t]
	if !(lives > 0) {
		return nil, nil
	}
	ra := f.RolledAV
	if ra == nil || ra.Month != t {
		return nil, fmt.Errorf("%s: rolled snapshot: the result is not a roll's to month %d (Engine.ForRoll)", mp.ID, t)
	}
	sp := ra.Split
	if g := ra.GLWB; g == nil || !g.Moved || sp == nil {
		return e.rollAVPart(mp, f, ra, lives, mp.ID, t)
	}
	// A partially utilized GLWB cell with contracts withdrawing by t: its
	// not-withdrawing pool as <id>, holding the share started
	// (glwb_utilization_reached), and each withdrawing pool in force as
	// <id>.w1, <id>.w2, … in the order they took starters. With more
	// starting after t, the pool they join (the last, not exhausted) is
	// carried on <id> instead (glwb_withdrawing_*, VB01_13c), so that they
	// join it pooled, as in the cell.
	carry := -1
	if !sp.NoMore && ra.Lives > 0 {
		if n := len(sp.Pools); n > 0 {
			if p := sp.Pools[n-1]; p != nil && p.Lives > 0 && p.GLWB != nil && !p.GLWB.Exhausted {
				carry = n - 1
			}
		}
	}
	var out []ModelPoint
	if ra.Lives > 0 {
		own, g := *ra, *ra.GLWB // the pool as a cell of its own: its starters' history is the withdrawing records'
		g.Moved, own.GLWB = false, &g
		recs, err := e.rollAVPart(mp, f, &own, ra.Lives, mp.ID, t)
		if err != nil {
			return nil, err
		}
		for i := range recs {
			recs[i].AccountValue.GLWB.Utilized = sp.Utilized
		}
		if carry >= 0 {
			p := sp.Pools[carry]
			pool, err := e.rollAVPart(mp, f, p, p.Lives, mp.ID, t)
			if err != nil {
				return nil, err
			}
			if err := carryPool(recs, pool, p, mp.ID); err != nil {
				return nil, err
			}
		}
		out = append(out, recs...)
	}
	k := 0
	for i, p := range sp.Pools {
		if p == nil || !(p.Lives > 0) || i == carry {
			continue
		}
		k++
		recs, err := e.rollAVPart(mp, f, p, p.Lives, mp.ID+".w"+strconv.Itoa(k), t)
		if err != nil {
			return nil, err
		}
		out = append(out, recs...)
	}
	return out, nil
}

// carryPool carries a withdrawing pool, rolled as its own record (pool,
// from its state p at t), on the record of the cell's policies not
// withdrawing (recs, one record): glwb_withdrawing_* (GLWBPoolTerms). The
// pool's other state must be the record's (its declared rate, its
// strategies but their values, the premiums and commission paid, the
// roll-up years), as one record carries one of each; otherwise refused.
func carryPool(recs, pool []ModelPoint, p *RolledAccountValue, id string) error {
	refuse := func(what string) error {
		return fmt.Errorf("%s: rolled snapshot: a GLWB cell part-way through its utilization, with more starting after the month rolled to, whose withdrawing pool's %s differs from its policies not withdrawing, is not supported yet (VB01_13c)", id, what)
	}
	if len(recs) != 1 || len(pool) != 1 {
		return refuse("records")
	}
	r, w := &recs[0], &pool[0]
	eq := func(a, b *float64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	switch {
	case !eq(r.AccountValue.CreditedRate, w.AccountValue.CreditedRate):
		return refuse("declared rate")
	case !eq(r.PremiumsPaid, w.PremiumsPaid):
		return refuse("premiums paid")
	case !eq(r.CommissionPaid, w.CommissionPaid):
		return refuse("commission paid")
	case r.AccountValue.GLWB.RollUpYears != w.AccountValue.GLWB.RollUpYears:
		return refuse("roll-up years")
	case w.AccountValue.GLWB.BenefitBase == nil || p.GLWB == nil:
		return refuse("benefit base")
	}
	fr, fw := r.FIA, w.FIA
	fr.Values, fw.Values = nil, nil
	if !reflect.DeepEqual(fr, fw) {
		return refuse("strategies")
	}
	values := []float64{w.AccountValue.Value}
	if len(w.FIA.Strategies) > 0 {
		values = slices.Clone(w.FIA.Values)
	}
	gw := w.AccountValue.GLWB
	r.AccountValue.GLWB.Withdrawing = &GLWBPoolTerms{Policies: w.PolicyCount, Values: values, Base: *gw.BenefitBase, Amount: p.GLWB.A,
		RollUpBase: gw.RollUpBase, MinimumCashValue: w.AccountValue.MinimumCashValue}
	return nil
}

// rollAVPart is the record id of mp's policies whose state at t is ra,
// lives of them at the start of month t: the base record, or one pool of a
// partially utilized GLWB cell.
func (e *Engine) rollAVPart(mp *ModelPoint, f *CashFlows, ra *RolledAccountValue, lives float64, id string, t int) ([]ModelPoint, error) {
	r := *mp
	r.ID = id
	rolledBase(&r, mp, lives, f.InForce[0])
	if mp.PolicyCount == f.InForce[0] {
		r.PolicyCount = lives // no scaling needed, keep the exact survivor count
	}
	var fixed []RolledAccount
	earning, collateral, hasCollateral := 0.0, 0.0, false
	for _, a := range ra.Accounts {
		switch a.Kind {
		case FixedAccount, IndexedAccount, SeparateAccount:
			earning += a.Value
			if a.Kind == FixedAccount {
				fixed = append(fixed, a)
			}
		case CollateralAccount:
			collateral, hasCollateral = a.Value, true
		}
	}
	// Policy loans: the balance at t. A standard loan's collateral account
	// at t (loan_collateral) is taken from the earning accounts in
	// proportion (setAVLoans): the record states the account value with
	// the collateral, and each earning account scaled by (earning +
	// collateral) ÷ earning, which the cut leaves.
	r.AccountValue.Value, r.Loans.Balance = earning, 0
	scale := 1.0
	if f.Loans != nil {
		r.Loans.Balance = ra.LoanBalance
		if hasCollateral {
			c := collateral
			r.Loans.Collateral = &c
			r.AccountValue.Value = earning + collateral
			if earning > 0 {
				scale = r.AccountValue.Value / earning
			}
		}
	}
	if productTakesUniversalLife(e.cfg.Product) { // a specified face: the face at t, the charges' faces as at the start
		r.Face = ra.Face
		if r.Face != mp.Face {
			u := &r.UniversalLife
			if u.SurrenderChargeFace == nil {
				x := mp.Face
				u.SurrenderChargeFace = &x
			}
			if u.InitialFace == nil {
				x := mp.Face
				u.InitialFace = &x
			}
		}
	}
	if ra.Strategies != nil { // an FIA or IUL: its strategies are its first accounts, in order
		if err := rollStrategies(&r, mp, ra, t, scale); err != nil {
			return nil, err
		}
		if earning == 0 && collateral > 0 && len(r.FIA.Values) > 0 {
			// The public values precede the collateral carve-out. At zero
			// earnings put it in the first strategy in stable record order;
			// setAVLoans' full cut restores every earning value to zero.
			// rollStrategies separately retains the resolved allocation, so
			// this representation cannot redirect later positive premiums.
			r.FIA.Values[0] = collateral
		}
	} else if ProductTakes(e.cfg.Product, fieldCreditedRate) {
		if len(fixed) != 1 {
			return nil, fmt.Errorf("%s: rolled snapshot: an account value contract with %d fixed accounts is not supported yet (VB01_4d)", mp.ID, len(fixed))
		}
		rate := fixed[0].Rate
		r.AccountValue.CreditedRate = &rate
	}
	r.AccountValue.MinimumCashValue = nil
	if ra.Minimum != nil {
		m := *ra.Minimum
		r.AccountValue.MinimumCashValue = &m
	}
	if f.GLWB != nil { // a GLWB rider: its state at t (or refused)
		if err := rollGLWB(&r, mp, ra.GLWB, t); err != nil {
			return nil, err
		}
	}
	r.UniversalLife.Grace = GraceTerms{}
	if productConvertsFund(e.cfg.Product) { // ISWL: the guaranteed fund (its shadow account) and the increased sum assured at t
		for _, a := range ra.Accounts {
			if a.Kind == ShadowAccount {
				g := a.Value
				r.ISWL.GuaranteedFund = &g
			}
		}
		r.ISWL.IncreasedFace = ra.IncreasedFace
	}
	if f.Grace != nil { // a grace period: the default state at t
		if ra.Grace == nil {
			return nil, fmt.Errorf("%s: rolled snapshot: the result is not a roll's to month %d (Engine.ForRoll)", mp.ID, t)
		}
		r.UniversalLife.Grace = *ra.Grace
	}
	if f.SG != nil { // secondary guarantees: their state at t (or refused)
		if err := rollSG(&r, mp, ra, t); err != nil {
			return nil, err
		}
	}
	if f.Chargebacks {
		paid := f.CommissionBasePerPolicy[t-1]
		r.CommissionPaid = &paid
	}
	if mp.PremiumsPaid != nil {
		paid := *mp.PremiumsPaid
		for k := range t {
			if f.PremiumDue[k] && f.InForce[k] > 0 {
				paid += f.Premiums[k] / f.InForce[k]
			}
		}
		r.PremiumsPaid = &paid
	}
	return rollRiders(&r, f, t) // riders: on the record, or split by one surviving apart (rolled.go)
}

// rolledAVSteps are the avSteps fields, for TestRolledFieldsCoverSteps.
func rolledAVSteps() []string {
	ty := reflect.TypeOf(avSteps{})
	out := make([]string, ty.NumField())
	for i := range out {
		out[i] = ty.Field(i).Name
	}
	return out
}

// writeRolledStrategies writes an FIA's or IUL's strategies' state at the
// start of month t into cf.RolledAV (written by writeRolledAV first): for
// each strategy, the current parameter of the term in progress at t (the
// record's, while the term in progress at the projection start runs; the
// committed solve or basis parameter for a later term; a fixed strategy's
// declared rate then), and an
// index strategy's return from its term's start to t, measured as the
// term's credit measures it (point to point: (1 + to date) × level(t) ÷
// level(from) − 1; monthly sum: the capped moves added in the same order),
// so that the rolled record's first term credits what the base's does.
func writeRolledStrategies(cf *CashFlows, mp *ModelPoint, set *strategySet, accts []AccountFlows, ctx CreditingContext, t int) {
	r := cf.RolledAV
	if r == nil || r.Month != t {
		return
	}
	dur := mp.DurationMonths
	r.Allocation = slices.Clone(set.alloc)
	r.StrategyNames = make([]string, len(set.strats))
	for i, s := range set.strats {
		r.StrategyNames[i] = s.Name
	}
	for i, s := range set.strats {
		var rs RolledStrategy
		var current *float64
		if i < len(mp.FIA.CurrentRates) {
			current = mp.FIA.CurrentRates[i]
		}
		if !s.Method.Indexed() { // a fixed strategy: the rate declared for the policy year in progress at t
			v := accts[i].CreditedRate[t]
			rs.Current = &v
			r.Strategies = append(r.Strategies, rs)
			continue
		}
		it := set.terms[i]
		// The term in progress at t started at projection month from
		// (below 0: before the projection start, the base's first term).
		from := t - mod(dur+t-it.Start, it.Months)
		if from >= t { // the next renewal is part of the restarted first month
			current = nil
		} else if from >= 0 {
			if from > 0 {
				current = nil
			}
			if set.renewals != nil && set.renewals[i] != nil && !(from == 0 && current != nil) {
				renewal := set.renewals[i]
				current, rs.Refusal = renewal.snapshot.snapshotRate(s.Name, string(s.Method), string(renewal.r.Solve))
			}
		} else if current == nil && set.renewals != nil && set.renewals[i] != nil && set.renewals[i].r.Solve == "" {
			// A specified strategy crediting its budget, its term begun before
			// the projection start: the credit the base read at its start.
			v, err := set.renewals[i].creditOf(ctx, from, max(dur+from, 0)/12+1)
			if err != nil {
				rs.Refusal = "strategy " + s.Name + ": " + err.Error()
			} else {
				current = &v
			}
		}

		rs.Current = current
		if from < t {
			rs.ToDate, rs.Average, rs.Refusal = rolledToDate(set.indexes[i], ctx, max(from, 0), t, dur+from, current, s, rs.Refusal)
		}
		r.Strategies = append(r.Strategies, rs)
	}
}

// rolledToDate is an index strategy's return from projection time from
// (0: with the record's own to date) to t, the term having started at
// policy month start (its parameters' policy year), measured as index measures its
// term's return; refusal is kept, or set when the measure cannot be carried
// (monthly average).
func rolledToDate(index IndexReturnSource, ctx CreditingContext, from, t, start int, current *float64, s *assumptions.PolicyFIAStrategy, refusal string) (*float64, *AverageToDate, string) {
	var v float64
	switch x := index.(type) {
	case ScenarioIndexReturns:
		if x.Method == MonthlyAverage { // the term's levels so far, as TermReturn sums them, ÷ the level at t
			ls, err := x.Levels.TermLevels(ctx.Scenario, from, t-from, x.Column)
			if err != nil {
				return nil, nil, err.Error()
			}
			a := &AverageToDate{Months: t - from, Start: ls[0] / ls[t-from]}
			if from == 0 && x.Average != nil { // the record's own average so far, carried on
				a.Months += x.Average.Months
				a.Start = x.Average.Start * ls[0] / ls[t-from]
				a.Sum = x.Average.Sum * ls[0]
			}
			f, d := 1.0, 1.0
			if x.DividendYield != 0 {
				d = math.Pow(1-x.DividendYield, 1.0/12)
				if from == 0 && x.Average != nil {
					f = math.Pow(d, float64(x.Average.Months))
				}
			}
			for _, l := range ls[1:] {
				f *= d
				a.Sum += l * f
			}
			a.Sum /= ls[t-from]
			return nil, a, refusal
		}
		r, err := x.Levels.TermReturn(ctx.Scenario, from, t-from, x.Column)
		if err != nil {
			return nil, nil, err.Error()
		}
		if x.DividendYield != 0 {
			r = (1+r)*math.Pow(1-x.DividendYield, float64(t-from)/12) - 1
		}
		if from == 0 && x.ToDate != 0 {
			r = (1+x.ToDate)*(1+r) - 1
		}
		v = r
	case FixedGrowthReturns:
		if x.Method == MonthlyAverage { // as TermReturn sums the fixed index's levels, ÷ the level at t
			g := 1 + x.Growth.move(t-from)
			a := &AverageToDate{Months: t - from, Start: 1 / g}
			k0 := 0
			if from == 0 && x.Average != nil {
				a.Months += x.Average.Months
				a.Sum, a.Start = x.Average.Sum, x.Average.Start
				k0 = 0
			}
			for k := k0 + 1; k <= t-from; k++ {
				a.Sum += 1 + x.Growth.move(k)
			}
			a.Sum /= g
			if from == 0 && x.Average != nil {
				a.Start = x.Average.Start / g
			}
			return nil, a, refusal
		}
		r := x.Growth.move(t - from)
		if from == 0 && x.ToDate != 0 {
			r = (1+x.ToDate)*(1+r) - 1
		}
		v = r
	case MonthlySumReturns:
		cp := 0.0
		if current != nil {
			cp = *current
		} else if len(x.MonthlyCap) > 0 {
			cp = x.MonthlyCap.At(max(start, 0)/12 + 1)
		}
		sum := 0.0
		if from == 0 {
			sum = x.ToDate
		}
		ls, err := x.Levels.TermLevels(ctx.Scenario, from, t-from, x.Column)
		if err != nil {
			return nil, nil, err.Error()
		}
		d := 1.0
		if x.DividendYield != 0 {
			d = math.Pow(1-x.DividendYield, 1.0/12)
		}
		for i := 1; i < len(ls); i++ {
			if x.DividendYield != 0 {
				sum += math.Min(cp, ls[i]/ls[i-1]*d-1)
			} else {
				sum += math.Min(cp, ls[i]/ls[i-1]-1)
			}
		}
		v = sum
	case FixedGrowthMonthlySum:
		cp := 0.0
		if current != nil {
			cp = *current
		} else if len(x.MonthlyCap) > 0 {
			cp = x.MonthlyCap.At(max(start, 0)/12 + 1)
		}
		sum := 0.0
		if from == 0 {
			sum = x.ToDate
		}
		move := math.Min(cp, x.Growth.move(1))
		for range t - from {
			sum += move
		}
		v = sum
	default: // a specified return: no to date
		return nil, nil, refusal
	}
	return &v, nil, refusal
}

// rollStrategies sets r's strategy fields from the strategies' state at t
// (ra): each strategy's value per policy, current parameter and return to
// date, the term clock advanced by t (term_months_elapsed, when the record
// gives it) and the premium allocation as resolved.
func rollStrategies(r, mp *ModelPoint, ra *RolledAccountValue, t int, scale float64) error {
	n := len(ra.Strategies)
	if len(ra.Accounts) < n {
		return fmt.Errorf("%s: rolled snapshot: %d strategies and %d accounts", mp.ID, n, len(ra.Accounts))
	}
	f := FIATerms{Strategies: slices.Clone(ra.StrategyNames), Values: make([]float64, n), CurrentRates: make([]*float64, n), PremiumAllocation: slices.Clone(ra.Allocation)}
	toDate, avg := false, false
	for i, s := range ra.Strategies {
		if s.Refusal != "" {
			return fmt.Errorf("%s: rolled snapshot: %s is not supported yet (VB01_4d)", mp.ID, s.Refusal)
		}
		f.Values[i] = ra.Accounts[i].Value * scale
		f.CurrentRates[i] = s.Current
		toDate = toDate || s.ToDate != nil
		avg = avg || s.Average != nil
	}
	if avg {
		f.AverageSum, f.AverageMonths, f.AverageStart = make([]*float64, n), make([]*float64, n), make([]*float64, n)
		for i, s := range ra.Strategies {
			if a := s.Average; a != nil {
				sum, months, start := a.Sum, float64(a.Months), a.Start
				f.AverageSum[i], f.AverageMonths[i], f.AverageStart[i] = &sum, &months, &start
			}
		}
	}
	if toDate {
		f.ReturnsToDate = make([]*float64, n)
		for i, s := range ra.Strategies {
			f.ReturnsToDate[i] = s.ToDate
		}
	}
	if p := mp.FIA.TermMonthsElapsed; p != nil {
		e := *p + t
		f.TermMonthsElapsed = &e
	}
	r.FIA = f
	return nil
}

// GLWBRolled is a GLWB rider's state per policy at the start of the rolled
// month (GLWB.snapshot): the not-withdrawing base B and roll-up base R, the
// share withdrawing U with its base S, guaranteed amount A and roll-up base
// SR (summed over the share), the roll-up anniversaries counted, the
// policy year's credited growth so far, whether the account value has run
// out, and the start age the guaranteed amount was locked at (StartAgeOK
// false when none reproduces it). Pool is set for a pool of a partially
// utilized cell, Moved when its starters had left it before the month.
type GLWBRolled struct {
	Month                int
	B, R, U, S, A, SR    float64
	YearGrowth           float64
	RollUpYears          int
	Exhausted            bool
	StartAge             int
	StartAgeOK           bool
	Pool, Moved, Written bool
	// UMoved is a not-withdrawing pool's utilization its starters had
	// reached before the month (GLWB.uMoved before the month's starters).
	UMoved float64
	// The design's roll-up and income increase, as the rider reads them:
	// a simple roll-up, one counting from the valuation date, one on
	// credited interest or an income increase on it.
	Simple, FromValuation, ReadsCredited bool
}

// snapshot records the rider's state at the start of projection month t
// (policy month dur), before the month's events.
func (r *GLWB) snapshot(t, dur int) {
	s := GLWBRolled{Month: t, B: r.b, R: r.r, U: r.u, S: r.s, A: r.a, SR: r.sr, YearGrowth: r.yearGrowth,
		RollUpYears: r.anniversaries, Exhausted: r.exhausted, Pool: r.pool != nil, Written: true, UMoved: r.uMoved}
	if x := r.pool; x != nil && !x.withdrawing {
		s.UMoved = r.uBefore // the month's starters have left (poolStep.start, before Observe): the record holds them, not started
	}
	ru := r.g.RollUp
	s.Simple = ru.Rate > 0 && ru.Type == assumptions.RollUpSimple
	s.FromValuation = ru.From == assumptions.RollUpFromValuation
	if s.FromValuation && ru.Years > 0 {
		// The anniversaries credited, not counted past the term: a later
		// one rolls nothing up either way (checkRollUpYears).
		s.RollUpYears = min(s.RollUpYears, ru.Years)
	}
	s.ReadsCredited = ru.Type == assumptions.RollUpCreditedInterest || r.g.IncomeIncrease == assumptions.IncomeIncreaseCredited
	if x := r.pool; x != nil && !x.withdrawing {
		for k := range t {
			s.Moved = s.Moved || x.moved[k] > 0
		}
	}
	if r.u == 1 && r.s > 0 {
		// The age the share locked its percentage at: the record's, or
		// the age at which the cell's utilization reached 1.
		ages := []int{r.startAge}
		for age := r.issueAge; age <= r.issueAge+dur/12; age++ {
			ages = append(ages, age)
		}
		for _, age := range ages {
			if a := r.g.Withdrawal(age, age-r.issueAge) * r.s; math.Abs(a-r.a) <= 1e-12*math.Max(1, math.Abs(r.a)) {
				s.StartAge, s.StartAgeOK = age, true
				break
			}
		}
	}
	r.rolled = s
}

// setGLWBRoll asks a GLWB rider (lb, nil or another kind: nothing) for its
// state at the start of month t.
func setGLWBRoll(lb LivingBenefit, t int) {
	if r, ok := lb.(*GLWB); ok {
		r.rollAt = t
	}
}

// writeRolledGLWB writes the rider's state at the start of the rolled month
// into cf.RolledAV (written by runAV first).
func writeRolledGLWB(lb LivingBenefit, cf *CashFlows) {
	r, ok := lb.(*GLWB)
	if !ok || cf.RolledAV == nil {
		return
	}
	s := r.rolled
	cf.RolledAV.GLWB = &s
}

// rollGLWB sets a rolled record's GLWB fields from the rider's state at t,
// or refuses it: a partially utilized cell with contracts withdrawing by t
// and more starting after (its withdrawing pool takes the later starters,
// which a record of its own would not), a credited-interest roll-up or
// income increase part-way through the policy year, a contract part-way
// through its utilization that the cell split does not cover, or an
// exhausted contract with an account value. A simple roll-up's base is
// written as glwb_roll_up_base, and a guaranteed amount no start age
// reproduces as glwb_guaranteed_amount.
func rollGLWB(r, mp *ModelPoint, g *GLWBRolled, t int) error {
	refuse := func(what string) error {
		return fmt.Errorf("%s: rolled snapshot: %s is not supported yet (VB01_4d)", mp.ID, what)
	}
	if g == nil || !g.Written || g.Month != t {
		return fmt.Errorf("%s: rolled snapshot: the result is not a roll's to month %d (Engine.ForRoll)", mp.ID, t)
	}
	if g.Pool && g.Moved && g.U == 0 {
		return refuse("a GLWB cell part-way through its utilization, with contracts withdrawing by the month rolled to and more starting after")
	}
	if g.ReadsCredited && g.YearGrowth != 1 {
		return refuse("a GLWB roll-up or income increase on credited interest part-way through the policy year")
	}
	gt := &r.AccountValue.GLWB
	gt.RollUpYears = 0
	if g.FromValuation {
		gt.RollUpYears = g.RollUpYears
	}
	gt.RollUpBase = nil
	switch {
	case g.U == 0:
		b := g.B
		gt.BenefitBase, gt.WithdrawalsStarted, gt.StartAge, gt.GuaranteedAmount = &b, false, nil, nil
		if g.Simple {
			rb := g.R
			gt.RollUpBase = &rb
		}
	case g.U == 1:
		if g.Simple {
			rb := g.SR
			gt.RollUpBase = &rb
		}
		b := g.S
		gt.BenefitBase, gt.WithdrawalsStarted, gt.StartAge, gt.GuaranteedAmount = &b, true, nil, nil
		if g.StartAgeOK { // the start age reproduces the amount
			age := g.StartAge
			gt.StartAge = &age
		} else { // a pool of starters at several ages: the amount itself
			a := g.A
			gt.GuaranteedAmount = &a
		}
	default:
		return refuse("a GLWB cell part-way through its utilization")
	}
	if g.Exhausted && r.AccountValue.Value != 0 {
		return refuse("an exhausted GLWB contract with an account value")
	}
	return nil
}

// SGRolled is a policy's secondary guarantees' state at the start of the
// rolled month (MultiGuarantee.snapshot), per member in basis order: failed
// for good (Dead, or the record's guarantees lost before the projection),
// the result an annual test holds (Last), and a premium test's premiums
// paid and due restated as openings at the month's start (Premium marks
// those members). Deficit is the deficit per policy then (HasDeficit with
// zero_av_charges: deficit).
type SGRolled struct {
	Written, Annual     bool
	Names               []string // the members' names in the basis
	Dead, Last, Premium []bool
	Paid, Due           []float64
	HasDeficit          bool
	Deficit             float64
	PolicyMonth         int
}

// snapshot records the members' state at the start of the month about to
// be tested.
func (g *MultiGuarantee) snapshot() {
	n := len(g.Members)
	s := SGRolled{Written: true, Annual: g.Annual, PolicyMonth: g.rollMonth, Dead: make([]bool, n), Last: slices.Clone(g.last), Premium: make([]bool, n),
		Paid: make([]float64, n), Due: make([]float64, n), Names: make([]string, n)}
	for i, m := range g.Members {
		s.Names[i] = sgMemberName(m)
		s.Dead[i] = g.Lost || g.dead[i]
		if c, ok := cumulativeOf(m.Test); ok {
			s.Premium[i] = true
			s.Paid[i], s.Due[i] = c.openings()
		}
	}
	g.rolled = s
}

// cumulativeOf is a premium test's cumulative test (cumulative or
// specified premium).
func cumulativeOf(t SGTest) (*CumulativePremiumGuarantee, bool) {
	switch x := t.(type) {
	case *CumulativePremiumGuarantee:
		return x, true
	case *SpecifiedPremiumGuarantee:
		return &x.CumulativePremiumGuarantee, true
	}
	return nil, false
}

// openings are the premiums paid and due per policy as openings at the
// start of the month about to be checked: the values at τ of the month
// last checked, grown to the next τ and back by the opening's growth to τ,
// so that Check starting from them takes the values the running test
// would; the openings themselves before any check.
func (g *CumulativePremiumGuarantee) openings() (paid, due float64) {
	if !g.started {
		return g.OpeningPaid, g.OpeningDue
	}
	if g.InterestRate == 0 {
		return g.paid, g.due
	}
	k := g.grow / math.Pow(1+g.InterestRate, g.Timing/12)
	return g.paid * k, g.due * k
}

// writeRolledSG writes the guarantees' state at the start of month t into
// cf.RolledAV (written by runAV first): the members' snapshot and the
// deficit per policy then.
func writeRolledSG(cf *CashFlows, mg *MultiGuarantee, f *AccountValueFlows, deficit bool, t int) {
	if cf.RolledAV == nil || cf.RolledAV.Month != t {
		return
	}
	s := mg.rolled
	if deficit && len(f.DeficitAtEnd) >= t {
		s.HasDeficit, s.Deficit = true, f.DeficitAtEnd[t-1]
	}
	cf.RolledAV.SG = &s
}

// rollSG sets a rolled UL or IUL record's secondary guarantee fields from
// their state at t (ra.SG): shadow accounts (in guarantee order: the shadow
// accounts' order), premiums paid and due per premium test, the status
// (lost once every member has failed for good; the lost members by name
// while others hold; an annual test failed at its last anniversary, by
// name), the deficit.
func rollSG(r, mp *ModelPoint, ra *RolledAccountValue, t int) error {
	g := ra.SG
	if g == nil || !g.Written {
		return fmt.Errorf("%s: rolled snapshot: the result is not a roll's to month %d (Engine.ForRoll)", mp.ID, t)
	}
	dead := 0
	for _, d := range g.Dead {
		if d {
			dead++
		}
	}
	u := &r.UniversalLife
	switch {
	case dead == len(g.Dead):
		u.SGStatus = SGLost
	default:
		u.SGStatus = ""
	}
	u.SGLostGuarantees = nil
	if dead > 0 && dead < len(g.Dead) { // some lost, others holding (sg_lost_guarantees)
		for i, d := range g.Dead {
			if d {
				u.SGLostGuarantees = append(u.SGLostGuarantees, g.Names[i])
			}
		}
	}
	u.SGFailedLastTest = nil
	if g.Annual && dead < len(g.Dead) { // an annual test failed at its last anniversary holds the failure to the next
		for i, l := range g.Last {
			if !l && !g.Dead[i] {
				u.SGFailedLastTest = append(u.SGFailedLastTest, g.Names[i])
			}
		}
	}
	u.ShadowAccountValues, u.SGPremiumsPaid, u.SGMinimumDue = nil, nil, nil
	for _, a := range ra.Accounts {
		if a.Kind == ShadowAccount {
			v := a.Value
			u.ShadowAccountValues = append(u.ShadowAccountValues, &v)
		}
	}
	for i, p := range g.Premium {
		if p {
			paid, due := g.Paid[i], g.Due[i]
			u.SGPremiumsPaid, u.SGMinimumDue = append(u.SGPremiumsPaid, &paid), append(u.SGMinimumDue, &due)
		}
	}
	u.SGDeficit = nil
	if g.HasDeficit {
		d := g.Deficit
		u.SGDeficit = &d
	}
	return nil
}

// rollFrom asks the step for its default state at the start of month t
// of a roll (Engine.ForRoll; t 0: none), the policy at policy month dur0
// at the projection start.
func (g *graceStep) rollFrom(dur0, t int) {
	if g == nil || t <= 0 {
		return
	}
	g.rollDur = dur0 + t
}

// snapshot records the default state the next month starts from.
func (g *graceStep) snapshot() {
	s := GraceTerms{ArrearsFees: g.arrFees, ArrearsCOI: g.arrCOI}
	if g.month >= 0 {
		m := g.month
		s.MonthsInDefault = &m
	}
	g.rolled = &s
}

// GLWBSplit is a partially utilized GLWB cell's pools at the start of the
// rolled month: each withdrawing pool's state (Pools, in the order they
// took starters; the not-withdrawing pool's is the RolledAccountValue
// holding it), the share of the cell started by then (Utilized: the
// not-withdrawing pool's utilization reached), and whether no policy
// starts from then on (NoMore): only then do the pools roll as records of
// their own, since a later starter joins a withdrawing pool, pooled.
type GLWBSplit struct {
	Pools    []*RolledAccountValue
	Utilized float64
	NoMore   bool
}

// rolledSplitOf is a partially utilized GLWB cell's split at the start of
// month t (0: no roll, nil), once its not-withdrawing pool (its transfer
// rec) is projected into cf.
func rolledSplitOf(cf *CashFlows, rec *poolTransfer, t int) *GLWBSplit {
	if t <= 0 || cf.RolledAV == nil || cf.RolledAV.Month != t || t >= len(rec.moved) {
		return nil
	}
	s := &GLWBSplit{NoMore: true}
	for _, m := range rec.moved[t:] {
		s.NoMore = s.NoMore && !(m > 0)
	}
	if g := cf.RolledAV.GLWB; g != nil {
		s.Utilized = g.UMoved
	}
	// The split is the cell before month t's starters move (VB01_13c): the
	// not-withdrawing pool still holds them (its InForce[t] is after they
	// left); its values per policy are unchanged by their leaving.
	cf.RolledAV.Lives += rec.moved[t]
	cf.RolledAV.Split = s
	return s
}

// add adds a withdrawing pool's state at t (nil s: no split): before
// month t's starters join it (pool's preLives and preAV, VB01_13c), as
// its GLWB state is (GLWB.snapshot, before Observe's starters).
func (s *GLWBSplit) add(p *RolledAccountValue, pool *glwbPool) {
	if s == nil {
		return
	}
	c := p.clone()
	if pool != nil && pool.preSet {
		c.Lives = pool.preLives
		i := 0
		for k := range c.Accounts {
			if a := &c.Accounts[k]; a.Kind != ShadowAccount && a.Kind != CollateralAccount && i < len(pool.preAV) {
				a.Value = pool.preAV[i]
				i++
			}
		}
	}
	s.Pools = append(s.Pools, c)
}
