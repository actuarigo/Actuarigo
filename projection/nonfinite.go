package projection

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// No NaN or Inf is ever published (IV1d, decision D3). The inputs are
// finite (yamlx.ParseFinite, yamlx.CheckFinite), but the arithmetic on them
// can overflow: a policy count of 1e308 times a face is +Inf. A record
// whose results hold a value that is not a finite number stops the run,
// naming the record, the scenario, the first month and the column, and the
// record's inputs large enough to explain an overflow (NonFiniteError).
//
// The check runs in projectBatch, before a batch reaches the collector, on
// the arrays the batch already holds: each record's summary as it is
// projected (summaryNonFinite, a few dozen numbers), the monthly detail of
// a record whose detail is kept, and once a batch the batch's group
// aggregates, every record's columns added up (a NaN or Inf in a record's
// column is one in the total). When a total is not finite the batch's
// records are projected again, one at a time, to name the record. A check
// in the projection that meets the overflow first (the treaties' ceded net
// amount at risk, a COI rate read at a NaN net amount at risk) gives this
// message in place of its own: it returns notFiniteOperand, and
// ProjectInto turns that into the record's NonFiniteError
// (overflowError), naming the first value in the months already written
// that is not finite, else the check's own.

// NonFiniteError is a projection result that is not a finite number: a
// record's (Record), or the total of a group of records (Group) when no
// one record's value is.
type NonFiniteError struct {
	Record string
	// Group names the group whose total it is ("plan_code T20"), when
	// Record is "".
	Group string
	// Scenario is the interest rate scenario projected; 0 for a line that
	// reads none.
	Scenario int
	// Month is the first projection month (from 1) holding the value, and
	// Period its first day; 0 for a value with no month (a present value,
	// or a value at the projection start in the record's summary).
	Month  int
	Period time.Time
	// Column is the result, as the output files name it.
	Column string
	Value  float64
	// Inputs are the record's in-force values large enough to explain an
	// overflow (largeInputs), as "policy_count = 1e+308".
	Inputs []string
}

func (e *NonFiniteError) Error() string {
	var b strings.Builder
	if e.Record != "" {
		b.WriteString("record " + e.Record)
	} else {
		b.WriteString(e.Group)
	}
	if e.Scenario > 0 {
		fmt.Fprintf(&b, ", scenario %d", e.Scenario)
	}
	if e.Month > 0 {
		fmt.Fprintf(&b, ", month %d", e.Month)
		if !e.Period.IsZero() {
			fmt.Fprintf(&b, " (%s)", e.Period.Format("2006-01"))
		}
	}
	b.WriteString(": ")
	if e.Record == "" {
		b.WriteString("the total over its records of ")
	}
	fmt.Fprintf(&b, "%s = %s %s", e.Column, strconv.FormatFloat(e.Value, 'g', -1, 64), yamlx.ErrNotFinite)
	if e.Record == "" {
		b.WriteString(", though no one record's is")
	}
	if len(e.Inputs) > 0 {
		b.WriteString("; the record's in-force values include " + strings.Join(e.Inputs, ", "))
	}
	return b.String()
}

// Unwrap is yamlx.ErrNotFinite, the refusal of a value that is not a
// finite number.
func (e *NonFiniteError) Unwrap() error { return yamlx.ErrNotFinite }

// skipFiniteCheck turns the run's check off, for the output files'
// backstop's test (SetNonFiniteCheckForTest).
var skipFiniteCheck atomic.Bool

// SetNonFiniteCheckForTest turns Engine.Run's check of the results (the
// summaries, the detail kept, the batches' aggregates) on or off, and
// returns a function that restores the setting. For tests only: the test
// that the output files refuse what the check would have stopped.
func SetNonFiniteCheckForTest(on bool) (restore func()) {
	prev := skipFiniteCheck.Load()
	skipFiniteCheck.Store(!on)
	return func() { skipFiniteCheck.Store(prev) }
}

// notFinite is the inline test for a value that is not a finite number
// (math.IsNaN(x) || math.IsInf(x, 0)).
func notFinite(x float64) bool { return math.IsNaN(x) || math.IsInf(x, 0) }

// nonFiniteError is the NonFiniteError of the record mp at month t (from
// 0; -1 for none) of column.
func (e *Engine) nonFiniteError(mp *ModelPoint, column string, t int, v float64) *NonFiniteError {
	ne := &NonFiniteError{Record: mp.ID, Scenario: e.Scenario(), Column: column, Value: v, Inputs: largeInputs(mp, e.n)}
	if t >= 0 {
		ne.Month = t + 1
		if t < len(e.periodStart) {
			ne.Period = e.periodStart[t]
		}
	}
	return ne
}

// recordNonFinite is the NonFiniteError of the record mp just projected
// into cf, with summary s (nil: not checked), or nil when every value is
// finite: the first month holding a value that is not finite and the first
// such column in it, else the first summary value that is not.
func (e *Engine) recordNonFinite(mp *ModelPoint, cf *CashFlows, s *Summary) *NonFiniteError {
	if at := firstNonFinite(reflect.ValueOf(cf).Elem()); at.found() {
		return e.nonFiniteError(mp, at.column(), at.month, at.value)
	}
	if s != nil {
		if name, v := summaryNonFinite(s); name != "" {
			return e.nonFiniteError(mp, name, -1, v)
		}
	}
	return nil
}

// operandError is a check in the projection meeting a value that is not a
// finite number (notFiniteOperand), before ProjectInto names the record
// (overflowError).
type operandError struct {
	column string
	value  float64
	// month is the month (from 0) the check is of, -1 when it does not
	// know; written is the months of the record's buffer fully written
	// when it ran (the months after hold the last record's values, or
	// NaN under SetVerifyWrittenSets).
	month, written int
}

func (o *operandError) Error() string {
	return fmt.Sprintf("%s = %s %s", o.column, strconv.FormatFloat(o.value, 'g', -1, 64), yamlx.ErrNotFinite)
}

func (o *operandError) Unwrap() error { return yamlx.ErrNotFinite }

// notFiniteOperand is the one error a check in the projection gives in
// place of its own when the value it checks (column, v) is not a finite
// number: an overflow, which the check would misreport (a treaty ceding
// more than the policy has, a COI rate missing at a NaN). t is the month
// (from 0) it checks, -1 when it does not know, and written the months of
// the record's buffer complete when it runs. ProjectInto makes it the
// record's NonFiniteError (overflowError).
func notFiniteOperand(column string, v float64, t, written int) error {
	return &operandError{column: column, value: v, month: t, written: written}
}

// atMonth is err with its operandError's month set to t, the month loop's
// month, when the check did not know it: the months before t are written.
func atMonth(err error, t int) error {
	var o *operandError
	if errors.As(err, &o) && o.month < 0 {
		o.month, o.written = t, t
	}
	return err
}

// overflowError is err, the error ProjectInto stops on for mp, or, when it
// is a check's notFiniteOperand, the record's NonFiniteError: the first
// value that is not finite in the months of cf already written, where the
// overflow began, else the check's own value at its month.
func (e *Engine) overflowError(mp *ModelPoint, cf *CashFlows, err error) error {
	var o *operandError
	if !errors.As(err, &o) {
		return err
	}
	if at := firstNonFiniteIn(reflect.ValueOf(cf).Elem(), o.written); at.found() {
		return e.nonFiniteError(mp, at.column(), at.month, at.value)
	}
	return e.nonFiniteError(mp, o.column, o.month, o.value)
}

// checkBatchFinite is the NonFiniteError of the batch's results, or nil:
// once a batch, each group aggregate's values (firstNonFinite); on one that
// is not finite, the batch's records are projected again into cf, in
// order, and the first whose results hold one is named; when none does,
// the group's total is.
func (e *Engine) checkBatchFinite(bt *batch, cf *CashFlows, opt RunOptions) error {
	keys := make([]string, 0, len(bt.groups))
	for k := range bt.groups {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		at := firstNonFinite(reflect.ValueOf(bt.groups[k]).Elem())
		if !at.found() {
			continue
		}
		for i := range bt.mps {
			mp := &bt.mps[i]
			cf.mayStop = opt.Detail == nil || opt.DetailValues || !opt.Detail(*mp)
			s, err := e.ProjectInto(*mp, cf)
			if err != nil {
				continue // a record whose error was deferred (DeferProjectionError) is in no aggregate
			}
			if ne := e.recordNonFinite(mp, cf, &s); ne != nil {
				return ne
			}
		}
		group := GroupLabel(k)
		if opt.GroupByName != "" && k != TotalGroup {
			group = opt.GroupByName + " " + group
		} else if k == TotalGroup {
			group = "the line"
		}
		ne := &NonFiniteError{Group: group, Scenario: e.Scenario(), Column: at.column(), Value: at.value}
		if at.month >= 0 {
			ne.Month = at.month + 1
			if at.month < len(e.periodStart) {
				ne.Period = e.periodStart[at.month]
			}
		}
		return ne
	}
	return nil
}

// valuesNonFinite is the first of a record's values (RecordValues: its
// summary and the few numbers a per-record reserve reads) that is not a
// finite number, by name, or "".
func valuesNonFinite(v *RecordValues) (string, float64) {
	if name, x := summaryNonFinite(&v.Summary); name != "" {
		return name, x
	}
	for _, f := range [...]namedValue{
		{"npr_opening_reserve_credit", v.OpeningCredit}, {"det_deaths_prudent_estimate", v.DETDeathsPE}, {"det_deaths_cso", v.DETDeathsCSO},
		{"det_net_premiums", v.DETNet}, {"det_gross_premiums", v.DETGross}, {"deferred_premium_opening", v.DeferredPremiumOpening},
	} {
		if notFinite(f.v) {
			return f.name, f.v
		}
	}
	return "", 0
}

// namedValue is a result and its name in the output files.
type namedValue struct {
	name string
	v    float64
}

// summaryNonFinite is the first of a record's summary results that is not
// a finite number, by its name in policy_summary.csv, or "": the summary
// is checked for every record, so this is one pass over its numbers, no
// walk. TestSummaryNonFiniteCoversSummary keeps it complete.
func summaryNonFinite(s *Summary) (string, float64) {
	pv := &s.PV
	for _, f := range [...]namedValue{
		{"pv_premiums", pv.Premiums}, {"pv_death_benefits", pv.DeathBenefits}, {"pv_expenses", pv.Expenses},
		{"pv_commissions", pv.Commissions}, {"pv_surrenders", pv.Surrenders}, {"pv_annuity_payments", pv.AnnuityPayments},
		{"pv_annuitizations", pv.Annuitizations}, {"pv_cash_dividends", pv.CashDividends}, {"pv_rider_claims", pv.RiderClaims},
		{"pv_commission_chargebacks", pv.CommissionChargebacks}, {"pv_new_loans", pv.NewLoans}, {"pv_loan_netting", pv.LoanNetting},
		{"pv_loan_write_off", pv.LoanWriteOff}, {"pv_hedge", pv.Hedge},
		{"pv_ceded_premiums", pv.Ceded.Premiums}, {"pv_ceded_death_benefits", pv.Ceded.DeathBenefits}, {"pv_ceded_expenses", pv.Ceded.Expenses},
		{"pv_ceded_commissions", pv.Ceded.Commissions}, {"pv_ceded_surrenders", pv.Ceded.Surrenders}, {"pv_ceded_annuity_payments", pv.Ceded.AnnuityPayments},
		{"pv_ceded_annuitizations", pv.Ceded.Annuitizations}, {"pv_ceded_cash_dividends", pv.Ceded.CashDividends}, {"pv_ceded_rider_claims", pv.Ceded.RiderClaims},
		{"pv_ceded_commission_chargebacks", pv.Ceded.CommissionChargebacks}, {"pv_ceded_new_loans", pv.Ceded.NewLoans}, {"pv_ceded_loan_netting", pv.Ceded.LoanNetting},
		{"pv_ceded_loan_write_off", pv.Ceded.LoanWriteOff}, {"pv_ceded_hedge", pv.Ceded.Hedge},
		{"pv_yrt_premiums", pv.YRTPremiums}, {"pv_modco_adjustment", pv.ModcoAdjustment}, {"pv_reinsurance_settlements", pv.ReinsuranceSettlements},
		{"end_inforce", s.EndInForce}, {"opening_reserve", s.OpeningReserve}, {"opening_cash_value_total", s.OpeningCashValue},
		{"adjusted_premium", s.AdjustedPremium}, {"end_eti_inforce", s.EndETIInForce}, {"opening_minimum_cash_value", s.OpeningMinimumCashValue},
		{"ceded_share_coins", s.CededShareCoins}, {"ceded_share_yrt", s.CededShareYRT}, {"plt_jump_ratio", s.PLTJumpRatio},
		{"plt_shock_lapse", s.PLTShockLapse}, {"pv_option_budget", s.PVOptionBudget}, {"pv_dividends_paid", s.PVDividendsPaid},
		{"early_ncv_lapses", s.EarlyNCVLapses}, {"minimum_unguaranteed", s.MinimumUnguaranteed}, {"eti_endowment_above_face", s.ETIEndowmentAboveFace},
		{"eti_endowment_capped", s.ETIEndowmentCapped}, {"eti_endowment_unused", s.ETIEndowmentUnused}, {"rate_clamped", s.RateClamped},
		{"glwb_roll_up_years_ignored", s.GLWBRollUpYearsIgnored},
		{"section6_shortfall", s.Section6Shortfall}, {"maturity_income", s.MaturityIncome},
		{"horizon_inforce", s.Horizon.InForce}, {"horizon_value", s.Horizon.Value}, {"horizon_lapsed", s.Horizon.Lapsed},
		{"horizon_paid", s.Horizon.Paid}, {"horizon_loan_netting", s.Horizon.LoanNetting}, {"horizon_loan_write_off", s.Horizon.LoanWriteOff},
		{"horizon_ceded_paid", s.Horizon.CededPaid}, {"horizon_cash", s.Horizon.Cash},
		{"horizon_contingent_dividend", s.Horizon.ContingentDividend},
	} {
		if notFinite(f.v) {
			return f.name, f.v
		}
	}
	if sg := s.SG; sg != nil {
		for _, f := range [...]namedValue{{"sg_opening_funding", sg.OpeningFunding}, {"sg_pv_guarantee_cost", sg.PVGuaranteeCost}, {"sg_pv_deficit_repaid", sg.PVDeficitRepaid}} {
			if notFinite(f.v) {
				return f.name, f.v
			}
		}
		for _, f := range sg.OpeningFundingByGuarantee {
			if notFinite(f.Value) {
				return "sg_opening_funding", f.Value
			}
		}
		for _, x := range sg.OpeningShadow {
			if notFinite(x) {
				return "sg_opening_shadow", x
			}
		}
	}
	if c := s.Capped; c != nil {
		for _, ch := range c.Charges {
			if notFinite(ch.Policies) {
				return "capped_policies", ch.Policies
			}
		}
	}
	return "", 0
}

// largeInput is the size from which a record's in-force amount is named as
// large enough to explain an overflow: a value this large leaves fewer than
// 209 powers of ten before the largest number a float64 holds (about
// 1.8e308), which a few products of amounts (face × policies × a rate per
// 1,000 × a discount) use up.
const largeInput = 1e100

// largeInputs are the record's in-force values large enough to explain an
// overflow, as "policy_count = 1e+308": an amount of at least largeInput
// in size, or a rate of at least largeInput or that compounds past the
// largest float64 over the n months projected. It says what is there; it
// does not guess which one overflowed.
func largeInputs(mp *ModelPoint, n int) []string {
	years := float64(n) / 12
	var out []string
	amount := func(name string, x float64) {
		if math.Abs(x) >= largeInput {
			out = append(out, name+" = "+strconv.FormatFloat(x, 'g', -1, 64))
		}
	}
	rate := func(name string, x float64) {
		if math.Abs(x) >= largeInput || math.Log1p(math.Abs(x))*years >= math.Log(math.MaxFloat64) {
			out = append(out, name+" = "+strconv.FormatFloat(x, 'g', -1, 64))
		}
	}
	opt := func(name string, x *float64, check func(string, float64)) {
		if x != nil {
			check(name, *x)
		}
	}
	amount("face", mp.Face)
	rate("face_growth", mp.FaceGrowth)
	amount("policy_count", mp.PolicyCount)
	amount("modal_premium", mp.ModalPremium)
	rate("rop_interest", mp.Traditional.ROPInterest)
	amount("annuity_payment", mp.Annuity.Payment)
	rate("cola_rate", mp.Annuity.COLARate)
	amount("account_value", mp.AccountValue.Value)
	opt("minimum_cash_value", mp.AccountValue.MinimumCashValue, amount)
	opt("credited_rate", mp.AccountValue.CreditedRate, rate)
	opt("glwb_benefit_base", mp.AccountValue.GLWB.BenefitBase, amount)
	amount("target_premium", mp.UniversalLife.TargetPremium)
	opt("surrender_charge_face", mp.UniversalLife.SurrenderChargeFace, amount)
	opt("initial_face", mp.UniversalLife.InitialFace, amount)
	for _, x := range mp.FIA.Values { // a list field once, at its first large entry
		n := len(out)
		amount("strategy_values", x)
		if len(out) > n {
			break
		}
	}
	for _, x := range mp.FIA.CurrentRates {
		n := len(out)
		opt("strategy_current_rates", x, rate)
		if len(out) > n {
			break
		}
	}
	amount("loan_balance", mp.Loans.Balance)
	opt("loan_rate", mp.Loans.Rate, rate)
	opt("premiums_paid", mp.PremiumsPaid, amount)
	opt("commission_paid", mp.CommissionPaid, amount)
	return out
}

// nonFiniteAt is where firstNonFinite found a value that is not a finite
// number: its path (field names, an element's name or index), its month
// (from 0; -1 for a value with no month) and the value.
type nonFiniteAt struct {
	path  []string
	month int
	value float64
	ok    bool
}

func (a *nonFiniteAt) found() bool { return a.ok }

// column is the path as the output files name a column: snake case, an
// element of a list of named parts (a treaty's ceded flows) by its name.
func (a *nonFiniteAt) column() string {
	return strings.Join(a.path, ".")
}

// firstNonFinite walks v (a CashFlows, an Aggregate: structs, pointers,
// slices and maps, their exported fields only: the unexported ones are
// working space) for the earliest month holding a value that is not a
// finite number, and the first column in it in field order; a value with
// no month counts after every month. It is the batch's and the failure's
// walk, never a record's in the month loop.
func firstNonFinite(v reflect.Value) nonFiniteAt { return walkFor(v, math.MaxInt) }

// firstNonFiniteIn is firstNonFinite over the first months months of each
// column only, and no value with no month: the months a check stopped
// after (overflowError).
func firstNonFiniteIn(v reflect.Value, months int) nonFiniteAt {
	if months <= 0 {
		return nonFiniteAt{}
	}
	return walkFor(v, months)
}

func walkFor(v reflect.Value, months int) nonFiniteAt {
	w := walker{months: months, best: nonFiniteAt{month: math.MaxInt}}
	w.walk(v)
	if !w.best.ok {
		return nonFiniteAt{}
	}
	if w.best.month == math.MaxInt {
		w.best.month = -1
	}
	return w.best
}

// walker is a walk's state. It allocates only when it finds a value (the
// path's names are built then): the batch's walk runs once a batch.
type walker struct {
	months int // the months looked at; math.MaxInt for all, and the values with no month
	stack  [16]step
	depth  int
	best   nonFiniteAt
}

// step is one step of the walk's path: a field (its Go name) or an element
// (its index and value, for its name).
type step struct {
	field string
	index int
	elem  reflect.Value
}

// name is the step as the output files name it.
func (s *step) name() string {
	if s.field != "" {
		return snakeCase(s.field)
	}
	return elementName(s.elem, s.index)
}

// see records x at month t (math.MaxInt: none) when it is earlier than the
// best so far.
func (w *walker) see(t int, x float64) {
	if w.best.ok && t >= w.best.month {
		return
	}
	path := make([]string, 0, w.depth)
	for i := range min(w.depth, len(w.stack)) {
		path = append(path, w.stack[i].name())
	}
	w.best = nonFiniteAt{path: path, month: t, value: x, ok: true}
}

func (w *walker) push(s step) {
	if w.depth < len(w.stack) {
		w.stack[w.depth] = s
	}
	w.depth++
}

func (w *walker) pop() { w.depth-- }

var floatSlice = reflect.TypeFor[[]float64]()

func (w *walker) walk(v reflect.Value) {
	if !holdsFloat(v.Type()) {
		return
	}
	switch v.Kind() {
	case reflect.Float64:
		if x := v.Float(); w.months == math.MaxInt && notFinite(x) {
			w.see(math.MaxInt, x)
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			w.walk(v.Elem())
		}
	case reflect.Struct:
		for _, f := range walkFields(v.Type()) {
			if f.embedded {
				w.walk(v.Field(f.index))
				continue
			}
			w.push(step{field: f.name})
			w.walk(v.Field(f.index))
			w.pop()
		}
	case reflect.Slice, reflect.Array:
		if v.Type() == floatSlice {
			var xs []float64
			if v.CanAddr() {
				xs = *v.Addr().Interface().(*[]float64) // a pointer in the interface: no allocation
			} else {
				xs = v.Interface().([]float64)
			}
			end := min(len(xs), w.months)
			if w.best.ok && w.best.month < end {
				end = w.best.month // only an earlier month can be better
			}
			for t, x := range xs[:end] {
				if notFinite(x) {
					w.see(t, x)
					break
				}
			}
			return
		}
		for i := range v.Len() {
			e := v.Index(i)
			w.push(step{index: i, elem: e})
			w.walk(e)
			w.pop()
		}
	case reflect.Map:
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }) // the same first value in every run
		for i, k := range keys {
			w.push(step{index: i, elem: k})
			w.walk(v.MapIndex(k))
			w.pop()
		}
	}
}

// elementName names element i of a list: by its Name field when it has
// one (a treaty's ceded flows, a rider's columns), a map's by its key,
// else by its number from 1.
func elementName(e reflect.Value, i int) string {
	s := e
	for s.Kind() == reflect.Pointer && !s.IsNil() {
		s = s.Elem()
	}
	switch s.Kind() {
	case reflect.Struct:
		if f := s.FieldByName("Name"); f.IsValid() && f.Kind() == reflect.String && f.String() != "" {
			return f.String()
		}
	case reflect.String:
		return s.String()
	}
	return strconv.Itoa(i + 1)
}

// field is a struct field the walk visits: exported, holding a float.
type field struct {
	index    int
	name     string
	embedded bool
}

// walkFields are the fields of struct type t the walk visits (cached by
// type: reflect.Type.Field allocates).
func walkFields(t reflect.Type) []field {
	if fs, ok := structFields.Load(t); ok {
		return fs.([]field)
	}
	var fs []field
	for i := range t.NumField() {
		if f := t.Field(i); f.IsExported() && holdsFloat(f.Type) {
			fs = append(fs, field{index: i, name: f.Name, embedded: f.Anonymous})
		}
	}
	structFields.Store(t, fs)
	return fs
}

var structFields sync.Map

// holdsFloat reports whether a value of type t can hold a float64 in an
// exported field (cached by type): the walk skips the rest (dates, flags,
// counts).
func holdsFloat(t reflect.Type) bool {
	if h, ok := floatTypes.Load(t); ok {
		return h.(bool)
	}
	h := typeHoldsFloat(t, map[reflect.Type]bool{})
	floatTypes.Store(t, h)
	return h
}

// typeHoldsFloat is holdsFloat's answer, a type being looked at (in
// seen) holding none through itself.
func typeHoldsFloat(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Float64:
		return true
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return typeHoldsFloat(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			if f := t.Field(i); f.IsExported() && typeHoldsFloat(f.Type, seen) {
				return true
			}
		}
	}
	return false
}

var floatTypes sync.Map

// snakeCase is a Go field name as the output files write a column:
// "DeathBenefits" is death_benefits, "AccountValueBOM" account_value_bom,
// "NAR" nar.
func snakeCase(name string) string {
	r := []rune(name)
	var b strings.Builder
	for i, c := range r {
		if unicode.IsUpper(c) && i > 0 {
			prevLower := unicode.IsLower(r[i-1]) || unicode.IsDigit(r[i-1])
			nextLower := i+1 < len(r) && unicode.IsLower(r[i+1])
			if prevLower || (unicode.IsUpper(r[i-1]) && nextLower) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToLower(c))
	}
	return b.String()
}
