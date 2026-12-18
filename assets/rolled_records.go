package assets

// The rolled snapshot's scheduled holdings (AM4a): beside the bond
// holdings file (rolled.go), snapshot t's holdings that are not plain
// bullets are written back as the records the engine reads them from, so
// a period roll keeps every holding (overview rule 10):
//
//   - a bond with a principal schedule (a sinking fund, schedule rows or a
//     Go PrincipalSchedule): its row in the bond holdings file with no sink
//     fields, and its remaining schedule as dated amounts on the current par
//     in a bond_principal_schedule file, the regular sinkers' too (the
//     rolled file states the schedule explicitly, so a capped or partly sold
//     sink rolls exactly); each amount is the month's share of the par then
//     outstanding times that par, dated the end of its month, the maturity's
//     own repayment left to the maturity;
//   - a callable bond: call_date and call_price on its row, or its rows in a
//     bond_call_schedule file when it had one (every step: a price applies
//     from its date to the next);
//   - mortgage loans in a mortgage_holdings file with their terms at t; a
//     loan in extension with maturity_date its extended final date,
//     amortization_months such that the payments left are those of the
//     continuing schedule (planLevel counts back from the new maturity) and
//     extended 1, so no rule extends it again (D7); a step_down loan's
//     mortgage_penalties rows still in effect (the last on or before t and
//     every later one);
//   - structured holdings in a structured_holdings file; a window in
//     progress keeps its start (AM2c accepts a start before the valuation
//     date); an extended CMBS window its new end, its start the first
//     payment left and extended 1; an expected call date on or before t is
//     written as the call's payment date (the first payment on or after it).
//
// An extension of a number of months that is not a multiple of the
// payment period ends off the payment grid, which no holdings row can
// state: such a holding is refused, naming it.

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// RolledRecordFile is a file RolledHoldings adds for month t when some
// holding needs its record (AM4a): the record, the data file and its
// layout, by their names in the folder.
type RolledRecordFile struct {
	Record, File, Layout string
}

// RolledRecordFiles are the record files RolledHoldings may add for month
// t, in the order it writes them: principal schedules, call schedules,
// mortgages, mortgage penalties and structured holdings. Each is written
// only when some holding at t needs it.
func RolledRecordFiles(t int) []RolledRecordFile {
	f := func(record, stem string) RolledRecordFile {
		return RolledRecordFile{record, fmt.Sprintf("%s_t%d.csv", stem, t), fmt.Sprintf("%s_t%d_layout.yaml", stem, t)}
	}
	return []RolledRecordFile{f(RecordPrincipalSchedule, "principal_schedule"), f(RecordBondCallSchedule, "call_schedule"),
		f(RecordMortgageHoldings, "mortgages"), f(RecordMortgagePenalties, "mortgage_penalties"), f(RecordStructuredHoldings, "structured")}
}

// The rolled records' columns, in order; each layout maps every column to
// the field of its name.
var (
	rolledScheduleColumns  = []string{"asset_id", "date", "amount"}
	rolledCallColumns      = []string{"asset_id", "call_date", "call_price"}
	rolledPenaltyColumns   = []string{"asset_id", "start_date", "penalty"}
	rolledMortgageColumns  = []string{"asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "index", "spread", "cap", "floor", "payment_frequency", "origination_date", "maturity_date", "amortization_months", "io_months", "accrued_interest", "rating", "property_type", "ltv", "dscr", "default_rate", "asset_class", "statement_schedule", "segment", "default_survival", "lockout_end_date", "penalty_type", "extended"}
	rolledStructuredColumn = []string{"asset_id", "structure", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "frequency", "index", "spread", "cap", "floor", "window_start_date", "window_end_date", "legal_final_date", "accrued_interest", "rating", "default_rate", "asset_class", "statement_schedule", "segment", "default_survival", "reinvestment_end_date", "expected_call_date", "collateral", "extended"}
)

// rolledRecordLayout is a rolled record's layout: every column its field.
func rolledRecordLayout(name, record string, cols []string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# The rolled snapshot's %s (AM4a), written by actuarigo.\nname: %s\nrecord: %s\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n", strings.ToLower(name), name, record)
	for _, c := range cols {
		fmt.Fprintf(&b, "  %s: {column: %s}\n", c, c)
	}
	return []byte(b.String())
}

// rolledRecords collects the record files' rows for one snapshot.
type rolledRecords struct {
	t   int
	val time.Time // the rolled valuation date: the end of month t
	// val0 is the projection's valuation date (month u ends on
	// monthEnd(val0, u)).
	val0                                              time.Time
	schedule, calls, mortgages, penalties, structured [][]string
	// callCols reports a bond row with call_date and call_price.
	callCols bool
}

// bondCall is a bullet or scheduled bond row's call_date and call_price
// ("" with none, or when its prices go to the call schedule file), its
// call schedule rows added to r.
func (r *rolledRecords) bondCall(h *HoldingRow) (date, price string) {
	st := h.rollOf()
	if st == nil || st.bond.call == nil {
		return "", ""
	}
	c := st.bond.call
	if c.fromSchedule {
		for _, s := range c.steps {
			r.calls = append(r.calls, []string{h.ID, s.date.Format(yamlx.DateLayout), formatNum(s.price)})
		}
		return "", ""
	}
	r.callCols = true
	return c.date.Format(yamlx.DateLayout), formatNum(c.steps[0].price)
}

// bondSchedule adds a scheduled bond's remaining principal schedule rows:
// each month's share of the par then outstanding as an amount on h's par,
// dated the end of its month; the maturity month's own repayment is the
// maturity's.
func (r *rolledRecords) bondSchedule(h *HoldingRow) {
	st := h.rollOf()
	if st == nil || st.rest == nil {
		return
	}
	left := h.Par
	mat := st.bond.MaturityMonth()
	for i, s := range st.rest {
		u := r.t + i + 1
		if u >= mat {
			return // the maturity repays what is left
		}
		if !(s > 0) {
			continue
		}
		a := left
		if s < 1 {
			a = s * left
		}
		r.schedule = append(r.schedule, []string{h.ID, monthEnd(r.val0, u).Format(yamlx.DateLayout), formatNum(a)})
		left -= a
		if s == 1 {
			return
		}
	}
}

// offGrid refuses a holding in extension whose extension's months are not
// a multiple of its payment period: its final payment is off the payment
// grid a holdings row's dates run back on.
func offGrid(h *HoldingRow) error {
	b := h.rollOf().bond
	if h.rollOf().extended && !b.alreadyExtended() && b.extension != nil && b.extension.months%b.step() != 0 {
		return fmt.Errorf("rolled snapshot: asset %s is in balloon extension for %d months, not a multiple of its %d months between payments; its final payment is off the payment dates a holdings row runs back from its final date, so it cannot be written back (give extension.months a multiple of the payment period)",
			h.ID, b.extension.months, b.step())
	}
	return nil
}

// common are the columns every record writes the same way: a holding's
// accrued interest, default rate and class (other written blank).
func common(h *HoldingRow) (accrued, def, class string) {
	if h.HasDefault {
		def = formatNum(h.DefaultRate)
	}
	class = h.AssetClass
	if class == "other" {
		class = ""
	}
	return formatNum(h.AccruedInterest), def, class
}

// coupon is a row's coupon_type, coupon_rate, index and spread: a
// floater's coupon for the period in progress (PeriodCoupon).
func coupon(h *HoldingRow) (kind, rate, index, spread string) {
	switch {
	case h.Floating:
		return "float", formatNum(h.PeriodCoupon), h.Index, formatNum(h.Spread)
	case h.WAC:
		return CouponWAC, formatNum(h.CouponRate), "", ""
	}
	return "fixed", formatNum(h.CouponRate), "", ""
}

func optNum(x *float64) string {
	if x == nil {
		return ""
	}
	return formatNum(*x)
}

func label(x float64) string {
	if x == 0 {
		return ""
	}
	return formatNum(x)
}

func optDate(d time.Time) string {
	if d.IsZero() {
		return ""
	}
	return d.Format(yamlx.DateLayout)
}

func flag(on bool) string {
	if on {
		return "1"
	}
	return ""
}

// mortgage adds h's mortgage_holdings row, and its penalty rows.
func (r *rolledRecords) mortgage(h *HoldingRow) error {
	if err := offGrid(h); err != nil {
		return err
	}
	b := h.rollOf().bond
	m := b.Mortgage
	kind, rate, index, spread := coupon(h)
	accrued, def, class := common(h)
	amort, io := m.AmortizationMonths, m.IOMonths
	mat := b.monthDate(r.val0, b.MaturityMonth())
	if h.rollOf().extended {
		amort = r.extendedAmortization(b, mat)
	}
	r.mortgages = append(r.mortgages, []string{h.ID, kind, formatNum(h.Par), formatNum(h.BookValue), formatNum(h.MarketValue), rate, index, spread,
		optNum(h.Cap), optNum(h.Floor), strconv.Itoa(b.Frequency), m.Origination.Format(yamlx.DateLayout), mat.Format(yamlx.DateLayout),
		strconv.Itoa(amort), strconv.Itoa(io), accrued, h.Rating, m.PropertyType, label(m.LTV), label(m.DSCR), def, class, h.StatementSchedule,
		h.Segment, formatNum(h.Survival), optDate(m.Lockout), m.Penalty, flag(h.rollOf().extended)})
	if m.Penalty == PenaltyStepDown {
		first := 0
		for i, s := range m.steps {
			if !s.date.After(r.val) {
				first = i
			}
		}
		for _, s := range m.steps[first:] {
			r.penalties = append(r.penalties, []string{h.ID, s.date.Format(yamlx.DateLayout), formatNum(s.rate)})
		}
	}
	return nil
}

// extendedAmortization is the amortization_months of an extended loan b
// (its final date mat) for which planLevel, counting back from mat at the
// rolled valuation date, gives its first payment left the amortizing
// payments its continuing schedule has (levelN): 0 when it is interest
// only.
func (r *rolledRecords) extendedAmortization(b *Bond, mat time.Time) int {
	j := slices.IndexFunc(b.couponMonths, func(u int) bool { return u > r.t })
	if j < 0 || b.levelN[j] == 0 {
		return 0
	}
	step := b.step()
	ioEnd := addMonths(b.Mortgage.Origination, b.Mortgage.IOMonths)
	past := 0
	for k := 0; ; k++ {
		d := addMonths(mat, -k*step)
		if !d.After(ioEnd) {
			break
		}
		if !d.After(r.val) {
			past++
		}
	}
	return (past + b.levelN[j]) * step
}

// structuredRow adds h's structured_holdings row.
func (r *rolledRecords) structuredRow(h *HoldingRow) error {
	if err := offGrid(h); err != nil {
		return err
	}
	b := h.rollOf().bond
	s := b.Structured
	kind, rate, index, spread := coupon(h)
	accrued, def, class := common(h)
	end := b.monthDate(r.val0, b.MaturityMonth())
	start := s.WindowStart
	if h.rollOf().extended {
		// The window left is every payment after t: it starts at the first.
		if j := slices.IndexFunc(b.couponMonths, func(u int) bool { return u > r.t }); j >= 0 {
			start = b.monthDate(r.val0, b.couponMonths[j])
		}
	}
	legal := s.LegalFinal
	if !legal.IsZero() && legal.Before(end) {
		legal = end
	}
	call := s.ExpectedCall
	if !call.IsZero() && !call.After(r.val) && b.windowCall > 0 {
		call = b.monthDate(r.val0, b.windowCall) // the call's payment, after t
	}
	collateral := s.Collateral
	if s.Structure != StructureABS {
		collateral = ""
	}
	r.structured = append(r.structured, []string{h.ID, s.Structure, kind, formatNum(h.Par), formatNum(h.BookValue), formatNum(h.MarketValue), rate,
		strconv.Itoa(b.Frequency), index, spread, optNum(h.Cap), optNum(h.Floor), optDate(start), end.Format(yamlx.DateLayout), optDate(legal), accrued,
		h.Rating, def, class, h.StatementSchedule, h.Segment, formatNum(h.Survival), optDate(s.ReinvestmentEnd), optDate(call), collateral, flag(h.rollOf().extended)})
	return nil
}

// files are the nonempty records (and includeRecord even when empty),
// in RolledRecordFiles' order.
func (r *rolledRecords) files(includeRecord string) ([]RolledFile, error) {
	var out []RolledFile
	for i, f := range RolledRecordFiles(r.t) {
		rows, cols, name := [][][]string{r.schedule, r.calls, r.mortgages, r.penalties, r.structured}[i],
			[][]string{rolledScheduleColumns, rolledCallColumns, rolledMortgageColumns, rolledPenaltyColumns, rolledStructuredColumn}[i],
			[]string{"Rolled principal schedule", "Rolled call schedule", "Rolled mortgage holdings", "Rolled mortgage penalties", "Rolled structured holdings"}[i]
		if len(rows) == 0 && f.Record != includeRecord {
			continue
		}
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		w.Write(cols)
		w.WriteAll(rows)
		if err := w.Error(); err != nil {
			return nil, err
		}
		out = append(out, RolledFile{f.File, b.Bytes()}, RolledFile{f.Layout, rolledRecordLayout(name, f.Record, cols)})
	}
	return out, nil
}
