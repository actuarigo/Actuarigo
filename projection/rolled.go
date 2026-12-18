package projection

// The rolled snapshot (VB01_3e): the expected position at month t of a
// base run as in-force records the engine reads as ordinary inputs. A
// record rolled to month t (RollRecord) is the base record scaled by its
// expected survivors at the start of month t, with its balances and states
// then; projected on the engine as seen from month t (Rolled), it gives
// the base projection's months t, t+1, … to the horizon (the identity,
// TestRolledIdentity in internal/runner). The analysis of change's
// expected rung (VB01_8a) reads it, and nothing else.
//
// Every product: term, whole life, preneed, endowment and SPIA; FDA, FIA,
// UL, IUL and ISWL (rolled_av.go, VB01_4d). A record whose month-t state
// the snapshot cannot carry (rolledFields, rolledAVFields: an accelerated
// CI residual group, a reduced joint refund, a premium credit held with no
// policy in force, …) is refused with the reason (rolledRefusal,
// RollRecord, rollAnnuity, rollAccountValue, rollGLWB), never a partial
// file.

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// rolledField is one piece of a projection's per-policy state across months
// and how a rolled record carries it: step names the tradSteps field (or
// the payout annuity's state), fields the in-force fields that hold it at
// month t, how says where its month-t value comes from, or why the step
// holds no state across months (no fields); refusals are the texts of the
// refusals the step's state can meet (each as the code words it), for a
// row that says it is refused.
type rolledField struct {
	step     string
	fields   []string
	how      string
	refusals []string
}

// rolledFields is the field table of the rolled snapshot: every step of the
// traditional month loop (tradSteps) and the payout annuity's states,
// with what of its month-t state is exported. TestRolledFieldsCoverSteps
// fails when a tradSteps field has no row, so a new step cannot be missed.
// A step whose state is not exported refuses the records it is on
// (rolledRefusal), naming the step.
var rolledFields = []rolledField{
	{step: "base", fields: []string{"policy_count"}, how: "policy_count × InForce[t] ÷ InForce[0]: the record's expected survivors at the start of month t; " +
		"issue_date, issue_age, sex, plan and class unchanged: the valuation date moves, so durations advance by themselves"},
	{step: "plt", how: "no state across months: the post-level term's jump ratio, shock lapse and cohorts are rebuilt from the record and the basis " +
		"(newPLTPolicy); the deterioration after the jump depends on the shock at the jump, which a record rolled past it rebuilds the same"},
	{step: "riders", fields: []string{"riders", "rider_amounts"}, how: "per rider its in-force share at t (Riders.ByRider[k].InForce): a rider leaving only with the base stays on the record; one surviving apart " +
		"(a term rider on a secondary life) splits the record into <id>.r, with it, scaled by the rider's in-force, and <id>.n, without it, the rest; " +
		"several apart (VB01_13c) split it into a cohort per combination held, <id>.rr, <id>.rn, <id>.nr, <id>.nn for two, scaled by the product of each rider's share or its complement"},
	{step: "ci", how: "accelerated CI's residual group (Riders.ResidualInForce) survives apart from the base: not exported (VB01_4d), refused once it is above 0"},
	{step: "eti", fields: []string{"eti_amount", "eti_expiry_month", "eti_endowment"}, how: "the ETI groups in force at the start of month t (ETI.Rolled, written on a roll, Engine.ForRoll): " +
		"each a record <id>.e (<id>.e1, <id>.e2, … for several expiries) of its policies, with the death benefit and pure endowment per policy at t and the policy month its cover ends; " +
		"no premiums, loan or riders; the base record keeps the policies on the base"},
	{step: "loans", fields: []string{"loan_balance"}, how: "Loans.BalanceBOM[t] ÷ InForce[t], the balance per policy at the start of month t"},
	{step: "before", how: "no state across months: lapses before a due premium read the basis' cash values by duration"},
	{step: "udd", how: "no state across months: the mortality's monthly conversion, chosen per policy from the basis"},
	{step: "par", fields: []string{"pua_face", "dividend_accumulations", "premium_credit", "premium_credit_held"}, how: "Par.PUAFace[t] and Par.Accumulations[t−1] per policy in force at t; " +
		"the premium credit per policy and the credit held to the next anniversary for policies gone (÷ the policies in force) at the start of month t " +
		"(Par.RolledCredit, Par.RolledCreditHeld, written on a roll, Engine.ForRoll); a credit held with no policy in force is refused (VB01_4d)"},
	{step: "endow", how: "no state across months: the survival benefits paid and the next one due are rebuilt from the duration (newEndowmentPolicy)"},
	{step: "matMonths", how: "no state across months: the maturity month from the record"},
	{step: "limit", fields: []string{"premiums_paid"}, how: "the shared base premium history (paid) carries the premiums used by a limited death benefit"},
	{step: "paid", fields: []string{"premiums_paid"}, how: "the base premiums paid per surviving original policy, captured at the start of month t (RolledPremiumsPaid, Engine.ForRoll); carried when the record gives premiums_paid, otherwise reconstructed from its schedule"},
	{step: "chargebacks", fields: []string{"commission_paid"}, how: "ExpenseFlows.CommissionBasePerPolicy[t−1], the riders' commission on the base included (the rolled run's rider sum restarts at 0, so the sum is the base's)"},
	{step: "store", how: "no state of its own: the storage the steps point at"},
	{step: "spia", fields: []string{"annuitant_status", "payments_to_date"}, how: "a joint record splits into its states, each scaled by its expected count at t: <id>.b both alive (Annuity.BothAlive), " +
		"<id>.p primary only, <id>.s secondary only, <id>.c the certain period after the last death (CertainInForce), <id>.r the installment refund (Annuity.RefundInForce); " +
		"a single life record is <id> alive and <id>.c, <id>.r deceased. The payment is stated on the original basis (annuity_payment the schedule's original payment, " +
		"rebuilt once from payment_basis current; payment_basis original): the schedule rebuilds every later payment, COLA and reductions, from the dates, exact. payments_to_date, when given, + the payments per contract due in months 0…t−1 (Annuity.PaymentAmount); " +
		"a refund on a joint annuity with a reduced survivor payment (its cohorts' payments to date differ) is refused (VB01_4d)"},
}

// RolledSupport is nil when a line of product can be rolled, or the
// refusal naming the product and the spec that brings it.
func RolledSupport(product string) error {
	f, ok := products[product]
	if !ok {
		return fmt.Errorf("rolled snapshot: unknown product %q", product)
	}
	if f.rolledBy != "" {
		return fmt.Errorf("rolled snapshot: %s is not supported yet (%s)", productLabel(product), f.rolledBy)
	}
	return nil
}

// productLabel is the product's name in a refusal: the feature table's
// label, the YAML name without one.
func productLabel(product string) string {
	if l := products[product].label; l != "" {
		return l
	}
	return product
}

// Rolled is the engine as seen from month t (0 < t < Months()): what a
// rolled snapshot's records are projected on, the base's assumptions and
// calendar from month t (from: discount factors, the expense index, the
// scenarios' paths, the treaties' months).
func (e *Engine) Rolled(t int) (*Engine, error) {
	if t <= 0 || t >= e.n {
		return nil, fmt.Errorf("rolled snapshot: month %d is outside the projection's months 1 to %d", t, e.n-1)
	}
	return e.from(t), nil
}

// ForRoll is e with the steps writing their state at the start of month t
// (0 < t < Months()) on each policy's result, for RollRecord: the ETI
// groups (ETIFlows.Rolled) and the premium credits (ParFlows.Rolled…).
// Nothing is written on e itself, so a run without a roll allocates
// nothing for it.
func (e *Engine) ForRoll(t int) (*Engine, error) {
	if t <= 0 || t >= e.n {
		return nil, fmt.Errorf("rolled snapshot: month %d is outside the projection's months 1 to %d", t, e.n-1)
	}
	s := *e
	s.rollAt = t
	return &s, nil
}

// ErrRolledLeft is RollRecord's report that a record has no survivors at
// month t: it leaves the rolled file.
var ErrRolledLeft = errors.New("rolled snapshot: no survivors")

// RollRecord is the base record mp, whose projection is res (with its
// monthly detail, projected on ForRoll(t)), rolled to the start of month t:
// one record, or several (a payout annuity's states, rolledFields' spia
// row; a rider surviving apart; the ETI groups, <id>.e…), each with
// survivors. None when nothing survives. An error refuses the record: a
// feature whose month-t state is not exported, named.
func (e *Engine) RollRecord(mp *ModelPoint, res *Result, t int) ([]ModelPoint, error) {
	if err := RolledSupport(e.cfg.Product); err != nil {
		return nil, err
	}
	f := &res.Flows
	if t <= 0 || t >= f.Len() {
		return nil, fmt.Errorf("rolled snapshot: month %d is outside the projection's months 1 to %d", t, f.Len()-1)
	}
	if mp.NewIssue || mp.DurationMonths < 0 {
		return nil, fmt.Errorf("%s: rolled snapshot: a new issue is not in force at the valuation date", mp.ID)
	}
	if ProductTakes(e.cfg.Product, fieldAnnuitantStatus) { // a payout annuity: its states (the feature table)
		return e.rollAnnuity(mp, res, t)
	}
	if productTakesAccountValue(e.cfg.Product) { // an account value contract (rolled_av.go)
		return e.rollAccountValue(mp, res, t)
	}
	if err := rolledRefusal(mp, f, t); err != nil {
		return nil, err
	}
	eti, err := rolledETI(mp, f, t)
	if err != nil {
		return nil, err
	}
	lives := f.InForce[t]
	if !(lives > 0) {
		if p := f.Par; p != nil && p.RolledCreditHeld > 0 {
			return nil, fmt.Errorf("%s: rolled snapshot: a premium credit held to the next anniversary with no policy in force is not supported yet (VB01_4d)", mp.ID)
		}
		return eti, nil
	}
	r := *mp
	r.Traditional.ETI = nil
	rolledBase(&r, mp, f.InForce[t], f.InForce[0])
	r.Face = mp.FaceAt(mp.faceMonth() + t) // the face in the policy month in force at the new valuation date (faceMonth moves by t)
	if p := mp.Premium; p != nil && p.Type == RatePer1000Premium && r.Face != mp.Face && mp.PremiumFace == nil {
		face := mp.faceAtIssue(mp.Traditional.FacePattern) // ratePayment prices on the face at issue: kept (premium_face)
		r.PremiumFace = &face
	}
	if l := f.Loans; l != nil {
		r.Loans.Balance = l.BalanceBOM[t] / lives
	}
	if p := f.Par; p != nil {
		r.Participating.PUAFace = p.PUAFace[t] / lives
		r.Participating.DividendAccumulations = p.Accumulations[t-1] / lives
		if p.RolledMonth != t {
			return nil, fmt.Errorf("%s: rolled snapshot: the result is not a roll's to month %d (Engine.ForRoll)", mp.ID, t)
		}
		r.Participating.PremiumCredit = p.RolledCredit
		r.Participating.PremiumCreditHeld = p.RolledCreditHeld / lives
		if p.Bonus {
			r.Participating.DividendOption = "" // a reversionary bonus line takes none (the projection set the option it used)
		}
	}
	if f.Chargebacks {
		// The commission per policy on the chargeback base to the end of
		// month t−1, the riders' included (their R(t−1), which the rolled
		// run's R then continues from 0: the sum is the base's).
		paid := f.CommissionBasePerPolicy[t-1]
		r.CommissionPaid = &paid
	}
	if mp.PremiumsPaid != nil {
		if f.RolledPremiumsMonth != t {
			return nil, fmt.Errorf("%s: rolled snapshot: the base premium history is not a roll's to month %d (Engine.ForRoll)", mp.ID, t)
		}
		paid := f.RolledPremiumsPaid
		r.PremiumsPaid = &paid
	}
	out, err := rollRiders(&r, f, t)
	if err != nil {
		return nil, err
	}
	return append(out, eti...), nil
}

// rolledETI are the records of mp's policies on extended term at the start
// of month t, one per group (ETIFlows.Rolled; groups differ by expiry):
// <id>.e, or <id>.e1, <id>.e2, … for several, each with its policies, the
// death benefit and pure endowment per policy then and its expiry month
// (ETIStatus); no premiums, loan or riders. None without ETI.
func rolledETI(mp *ModelPoint, f *CashFlows, t int) ([]ModelPoint, error) {
	e := f.ETI
	if e == nil {
		return nil, nil
	}
	if e.RolledMonth != t {
		return nil, fmt.Errorf("%s: rolled snapshot: the result is not a roll's to month %d (Engine.ForRoll)", mp.ID, t)
	}
	// A group's amount is in units of the face at the projection start
	// (etiPolicy.pattern): the death benefit at t is amount × face(t) ÷ that.
	w := 1.0
	if mp.Face > 0 {
		w = f.Face[t] / mp.Face
	}
	var out []ModelPoint
	for i, g := range e.Rolled {
		if !(g.Lives > 0) {
			continue
		}
		r := *mp
		r.ID = mp.ID + ".e"
		if len(e.Rolled) > 1 {
			r.ID += strconv.Itoa(i + 1)
		}
		r.PolicyCount = g.Lives
		r.DurationMonths, r.PaidMonths = 0, 0
		r.Face = mp.FaceAt(mp.faceMonth() + t)
		r.Traditional.ETI = &ETIStatus{Amount: g.Amount * w / g.Lives, ExpiryMonth: g.ExpiryMonth, Endowment: g.Endowment / g.Lives}
		r.Loans.Balance = 0
		r.Riders.Attached, r.Riders.Life = nil, nil
		r.Participating = ParTerms{DividendOption: mp.Participating.DividendOption}
		out = append(out, r)
	}
	return out, nil
}

// rollRiders splits a rolled record whose rider survives apart from the
// base (a term rider on a secondary life): <id>.r, the policies whose rider
// is in force at t (Riders.ByRider[k].InForce[t]), with it, and <id>.n, the
// rest, without it. Riders surviving with the base stay on the one record.
// Several riders each surviving apart split it by cohort (VB01_13c).
func rollRiders(r *ModelPoint, f *CashFlows, t int) ([]ModelPoint, error) {
	rf := f.Riders
	if rf == nil {
		return []ModelPoint{*r}, nil
	}
	var apart []int
	for k := range rf.ByRider {
		c := &rf.ByRider[k]
		// The rider's in-force share at t against at the start, exact
		// when the rider leaves only with the base.
		if math.Abs(c.InForce[t]*f.InForce[0]-c.InForce[0]*f.InForce[t]) <= 1e-12*c.InForce[0]*f.InForce[t] {
			continue
		}
		apart = append(apart, k)
	}
	if len(apart) == 0 {
		return []ModelPoint{*r}, nil
	}
	idx := make([]int, len(apart)) // each rider apart's place on the record
	for j, k := range apart {
		idx[j] = -1
		for i, a := range r.Riders.Attached {
			if a.Name == rf.ByRider[k].Name {
				idx[j] = i
			}
		}
		if idx[j] < 0 {
			return nil, fmt.Errorf("%s: rolled snapshot: rider %s is not on the record", r.ID, rf.ByRider[k].Name)
		}
	}
	lives := f.InForce[t]
	if len(apart) == 1 {
		c := &rf.ByRider[apart[0]]
		with, without := *r, *r
		with.ID, without.ID = r.ID+".r", r.ID+".n"
		with.PolicyCount = r.PolicyCount * c.InForce[t] / lives
		without.PolicyCount = r.PolicyCount - with.PolicyCount
		without.Riders.Attached = slices.Delete(slices.Clone(r.Riders.Attached), idx[0], idx[0]+1)
		if !onSecondary(rf, apart, nil) {
			without.Riders.Life = nil
		}
		var out []ModelPoint
		for _, x := range []ModelPoint{with, without} {
			if x.PolicyCount > 0 {
				out = append(out, x)
			}
		}
		return out, nil
	}
	// Several riders apart (VB01_13c): one record per cohort, holding or
	// not each rider apart, <id>.<r|n per rider apart, in rider order>,
	// scaled by the product of each rider's in-force share at t or its
	// complement. Each rider's own projection is linear in the policies
	// holding it, so any split with these shares reproduces every rider's
	// in-force; the product is the one with no other assumption.
	if len(apart) > maxRidersApart {
		return nil, fmt.Errorf("%s: rolled snapshot: %d riders surviving apart from the base, over %d, are not supported yet (VB01_13c)", r.ID, len(apart), maxRidersApart)
	}
	var out []ModelPoint
	for mask := 0; mask < 1<<len(apart); mask++ {
		x := *r
		share, suffix := 1.0, ""
		var drop []int // the riders apart this cohort does not hold, by their place on the record
		var held []bool
		for j, k := range apart {
			a := rf.ByRider[k].InForce[t] / lives
			if mask&(1<<j) == 0 { // held
				share *= a
				suffix += "r"
				held = append(held, true)
			} else {
				share *= 1 - a
				suffix += "n"
				drop = append(drop, idx[j])
				held = append(held, false)
			}
		}
		x.ID, x.PolicyCount = r.ID+"."+suffix, r.PolicyCount*share
		if !(x.PolicyCount > 0) {
			continue
		}
		slices.Sort(drop)
		att := slices.Clone(r.Riders.Attached)
		for i := len(drop) - 1; i >= 0; i-- {
			att = slices.Delete(att, drop[i], drop[i]+1)
		}
		x.Riders.Attached = att
		if !onSecondary(rf, apart, held) {
			x.Riders.Life = nil
		}
		out = append(out, x)
	}
	return out, nil
}

// maxRidersApart is how many riders surviving apart one record may split
// by: 2^n cohorts.
const maxRidersApart = 4

// onSecondary reports whether a cohort keeps a rider on the secondary
// life: a rider not apart, or one of apart held (held nil: none held).
func onSecondary(rf *RiderFlows, apart []int, held []bool) bool {
	for k := range rf.ByRider {
		if !rf.ByRider[k].Secondary {
			continue
		}
		j := slices.Index(apart, k)
		if j < 0 || held != nil && held[j] {
			return true
		}
	}
	return false
}

// rolledBase sets r, a copy of mp, to mp's policy count scaled by its
// survivors at t, its durations cleared for the engine to fill again from
// the new valuation date.
func rolledBase(r, mp *ModelPoint, at, start float64) {
	r.PolicyCount = mp.PolicyCount * at / start
	r.DurationMonths, r.PaidMonths = 0, 0
}

// rolledRefusal is the refusal of a traditional record whose month-t state
// the rolled snapshot does not export (rolledFields), or nil.
func rolledRefusal(mp *ModelPoint, f *CashFlows, t int) error {
	refuse := func(what string) error {
		return fmt.Errorf("%s: rolled snapshot: %s is not supported yet (VB01_4d)", mp.ID, what)
	}
	if r := f.Riders; r != nil && r.ResidualInForce != nil {
		for k := range t + 1 {
			if r.ResidualInForce[k] != 0 || r.CIIncidence[k] != 0 {
				return refuse("an accelerated critical illness rider's residual group")
			}
		}
	}
	return nil
}

// The suffixes rollAnnuity puts on a payout annuity record's id, one per
// state: a joint annuity's both alive, primary only and secondary only, and
// the deceased states still paying (the certain period, the refund). A
// single life's living state keeps the id.
const (
	rolledBoth      = ".b"
	rolledPrimary   = ".p"
	rolledSecondary = ".s"
	rolledCertain   = ".c"
	rolledRefund    = ".r"
)

// rolledStatus is each payout roll suffix's annuitant status.
var rolledStatus = map[string]AnnuitantStatus{
	rolledBoth: StatusAllAlive, rolledPrimary: StatusPrimaryOnly, rolledSecondary: StatusSecondaryOnly,
	rolledCertain: StatusDeceased, rolledRefund: StatusDeceased,
}

// rolledGives reports whether rollAnnuity can give a record of status (on
// a joint annuity or not) the state of suffix: a joint annuity's living
// states only on a joint annuity, both alive only from both alive, one
// survivor from both alive or that survivor, the deceased states from any.
func rolledGives(status AnnuitantStatus, joint bool, suffix string) bool {
	switch suffix {
	case rolledCertain, rolledRefund:
		return true
	case rolledBoth:
		return joint && status == StatusAllAlive
	case rolledPrimary, rolledSecondary:
		return joint && (status == StatusAllAlive || status == rolledStatus[suffix])
	}
	return false
}

// RolledAnnuityOrigins are the ids a payout annuity record may have been
// rolled from (rollAnnuity), nearest first: its id with one roll suffix
// taken off at a time while each is a state the roll gives. The last
// suffix must give the record's status (a joint annuity's living states
// only on a joint record), and each earlier one a status the roll can
// give the next state from; the first that cannot ends the list. None
// for a record whose id ends in no such suffix.
func RolledAnnuityOrigins(mp *ModelPoint) []string {
	id, joint := mp.ID, mp.Annuity.Joint
	var out []string
	next := ""
	for {
		i := strings.LastIndexByte(id, '.')
		if i <= 0 {
			return out
		}
		suffix := id[i:]
		status, ok := rolledStatus[suffix]
		if !ok || (suffix == rolledBoth || suffix == rolledPrimary || suffix == rolledSecondary) && !joint {
			return out
		}
		if next == "" && status != mp.Annuity.Status || next != "" && !rolledGives(status, joint, next) {
			return out
		}
		id, next = id[:i], suffix
		out = append(out, id)
	}
}

// rollAnnuity rolls a payout annuity record: one record per state with
// contracts at the start of month t.
func (e *Engine) rollAnnuity(mp *ModelPoint, res *Result, t int) ([]ModelPoint, error) {
	f := &res.Flows
	a := f.Annuity
	if a == nil {
		return nil, fmt.Errorf("%s: rolled snapshot: the payout annuity's states are not on the result", mp.ID)
	}
	if mp.Annuity.reducedRefund() {
		return nil, fmt.Errorf("%s: rolled snapshot: a refund on a joint annuity with a reduced survivor payment is not supported yet (VB01_4d)", mp.ID)
	}
	start := mp.PolicyCount
	payment := mp.Annuity.Payment
	if mp.Annuity.PaymentBasis == PaymentCurrent {
		// Today's payment rebuilt as the original (the schedule's P₀),
		// which every later payment is built from by the dates: the
		// rolled record states it on the original basis.
		sch, err := mp.PaymentSchedule(mp.DurationMonths, f.Len())
		if err != nil {
			return nil, err
		}
		payment = sch.Original
	}
	paid := mp.Annuity.PaymentsToDate
	if mp.Annuity.PaymentsToDateGiven {
		for k := range t {
			if f.AnnuityDue[k] {
				paid += a.PaymentAmount[k]
			}
		}
	}
	type state struct {
		suffix string
		count  float64
		status AnnuitantStatus
	}
	var states []state
	if mp.Annuity.Joint {
		states = []state{{rolledBoth, a.BothAlive[t], StatusAllAlive}, {rolledPrimary, a.PrimaryOnly[t], StatusPrimaryOnly}, {rolledSecondary, a.SecondaryOnly[t], StatusSecondaryOnly}}
	} else {
		states = []state{{"", a.PrimaryOnly[t], StatusAllAlive}}
	}
	states = append(states, state{rolledCertain, f.CertainInForce[t], StatusDeceased}, state{rolledRefund, a.RefundInForce[t], StatusDeceased})
	var out []ModelPoint
	for _, s := range states {
		if !(s.count > 0) {
			continue
		}
		r := *mp
		rolledBase(&r, mp, s.count, start)
		r.ID = mp.ID + s.suffix
		r.Annuity.Status = s.status
		r.Annuity.Payment, r.Annuity.PaymentBasis = payment, PaymentOriginal
		r.Annuity.PaymentsToDate = paid
		out = append(out, r)
	}
	return out, nil
}

// rolledSteps are the tradSteps fields, for TestRolledFieldsCoverSteps.
func rolledSteps() []string {
	ty := reflect.TypeOf(tradSteps{})
	out := make([]string, ty.NumField())
	for i := range out {
		out[i] = ty.Field(i).Name
	}
	return out
}
