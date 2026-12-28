package runner

// The load report: what a line read from its in-force file. With an output
// folder and load_report on (the default), each projection of a line
// writes <line>/load_report.csv, in long format (section, key, value):
//
//	about         what the report counts, the line, its in-force file and product
//	keep_records  the line's keep_records, rule_<n> in words (only when
//	              it has rules)
//	records       rows read, left out by each rule (left_out_<n>, with
//	              rules), accepted and rejected: read is their sum
//	ignored       <field>:<code>: the list entries the layout's ignore drops
//	              (a rider code the projection does not read), counted over
//	              the records accepted, by field and code as the file writes
//	              it; only when there are any
//	totals        policies, face, annualized premium, single premium and
//	              (fda, ul) account value; when a record gives premiums_paid,
//	              premiums_paid (the total given) and premiums_paid_blank
//	              (the records leaving it blank: rebuilt)
//	file_totals   with keep_records: the totals of the numeric fields the
//	              layout maps, as read, over every row read (kept or not)
//	group=<g>     the same by output group (plan code), with the records
//	issue_year=<y> the same by issue year
//	strategies    fia, iul: the records holding an index strategy mid-term at
//	              the projection start with no return to date, those of them
//	              on a monthly_average strategy, the first (midterm.go)
//	sex, uw_class, smoker, cohort, premium_mode and the product's own
//	              switches (rop, graded, plt, annuity_form, db_option), and
//	              attr_<name> for each in-force attribute the layout
//	              declares: records by value
//	spia          refund_exhausted: the records whose cash or installment
//	              refund has nothing left (payments_to_date at or above the
//	              premium), projected with no refund; only when there are any
//	issue_date, effective_issue_date: the earliest and latest over the
//	              dated records, the issue date as given and as the
//	              durations count from it (projection.EffectiveIssueDate:
//	              the 1st of the issue month, a record issued on the
//	              valuation date included), and effective_issue_date's
//	              snapped: the records whose two differ
//	issue_age, duration_months, paid_months, face, modal_premium,
//	account_value: min, median and max over the records (paid_months:
//	              the policy months that began on or before the valuation
//	              date, projection.ModelPoint.PaidMonths)
//
// It counts in-force records as read, before records are grouped into
// model points. Policies are the policy_count sums; face, premium and
// account value are per policy × policy_count. The annualized premium is
// the first projected year's premiums (from paid_months) of the records
// paying periodic premiums, from the premium module (projection.FirstYearPremium: the
// premium scale by policy year and a fixed_pct premium applied), with no
// decrements (single premiums are under single_premium, as given).
// Medians come from a bounded histogram (streamHistogram), not from the
// records, so memory does not grow with the file: exact up to 1,024
// records, and within one bucket (a 1,024th of the range) after.
//
// With reject_rows on, rows the in-force reader rejects (projection.
// InforceReader.Reject) are skipped and written to <line>/rejected_records.csv
// (line, reason, row); a run that rejected rows says so in every summary
// file (a rejected_records column) and in the run log.

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// histBuckets is the size of the bounded histogram behind the medians.
const histBuckets = 1024

// streamHistogram is the min, median and max of a stream of values in
// bounded memory: it keeps the values until there are histBuckets of them,
// then a histogram of histBuckets equal buckets over the range seen, whose
// buckets merge in pairs (doubling the range) when a value falls outside.
type streamHistogram struct {
	n        int
	min, max float64
	values   []float64 // until the histogram is built
	lo, w    float64   // the histogram: bucket i is [lo + i·w, lo + (i+1)·w)
	counts   []int
}

func (h *streamHistogram) add(x float64) {
	if h.n == 0 || x < h.min {
		h.min = x
	}
	if h.n == 0 || x > h.max {
		h.max = x
	}
	h.n++
	if h.counts == nil {
		h.values = append(h.values, x)
		if len(h.values) > histBuckets {
			h.build()
		}
		return
	}
	h.insert(x)
}

// build turns the kept values into the histogram over their range.
func (h *streamHistogram) build() {
	h.lo, h.w = h.min, (h.max-h.min)/histBuckets
	if h.w == 0 {
		h.w = math.Max(math.Abs(h.min), 1) * 1e-9
	}
	h.counts = make([]int, histBuckets)
	for _, v := range h.values {
		h.insert(v)
	}
	h.values = nil
}

func (h *streamHistogram) insert(x float64) {
	for x < h.lo || x >= h.lo+h.w*histBuckets {
		// Double the range, toward x: each new bucket is two old ones.
		merged := make([]int, histBuckets)
		off := 0
		if x < h.lo {
			off = histBuckets / 2
			h.lo -= h.w * histBuckets
		}
		for i := 0; i < histBuckets; i += 2 {
			merged[off+i/2] = h.counts[i] + h.counts[i+1]
		}
		h.counts, h.w = merged, 2*h.w
	}
	h.counts[min(int((x-h.lo)/h.w), histBuckets-1)]++
}

// median is the exact median while the values are kept, else the value at
// the middle of the histogram, by linear interpolation in its bucket.
func (h *streamHistogram) median() float64 {
	if h.counts == nil {
		v := append([]float64(nil), h.values...)
		sort.Float64s(v)
		if len(v)%2 == 1 {
			return v[len(v)/2]
		}
		return (v[len(v)/2-1] + v[len(v)/2]) / 2
	}
	half, cum := float64(h.n)/2, 0.0
	for i, c := range h.counts {
		if c > 0 && cum+float64(c) >= half {
			x := h.lo + h.w*(float64(i)+(half-cum)/float64(c))
			return math.Min(math.Max(x, h.min), h.max)
		}
		cum += float64(c)
	}
	return h.max
}

// loadTotals are the totals of a set of records.
type loadTotals struct {
	records                                    int
	policies, face, annualPrem, singlePrem, av float64
	premiumsPaid                               float64 // premiums_paid × policy_count, over the records giving it
	premiumsPaidBlank                          int     // the records leaving premiums_paid blank
}

func (t *loadTotals) add(mp *projection.ModelPoint, valuationDate time.Time, basis *assumptions.Basis) {
	t.records++
	t.policies += mp.PolicyCount
	t.face += mp.Face * mp.PolicyCount
	t.av += mp.AccountValue.Value * mp.PolicyCount
	if p := mp.PremiumsPaid; p != nil {
		t.premiumsPaid += *p * mp.PolicyCount
	} else {
		t.premiumsPaidBlank++
	}
	switch {
	case mp.PremiumMode == projection.Single:
		t.singlePrem += mp.ModalPremium * mp.PolicyCount
	default: // 0 when nothing is due in the year; a post-level term record's ART premiums past its level term
		t.annualPrem += projection.FirstYearPremium(mp, basis, durationMonths(mp, valuationDate), paidMonths(mp, valuationDate)) * mp.PolicyCount
	}
}

// paidMonths is the record's policy months whose premiums were paid before
// the projection start, as the engine works them out: the next premium
// projected is from that policy month.
func paidMonths(mp *projection.ModelPoint, valuationDate time.Time) int {
	_, paid := projection.ValuationMonths(mp, valuationDate)
	return paid
}

// durationMonths is the record's months since issue at the projection
// start, as the engine works it out.
func durationMonths(mp *projection.ModelPoint, valuationDate time.Time) int {
	duration, _ := projection.ValuationMonths(mp, valuationDate)
	return duration
}

// loadReport accumulates a line's load report as its records pass.
type loadReport struct {
	line          projection.Line
	valuationDate time.Time
	av            bool // the product has an account value
	stats         projection.ReadStats
	// ignored are the list entries the layout's ignore lists dropped, by
	// field and code (section ignored).
	ignored []projection.IgnoredEntry
	// keep is what the line's keep_records did (nil without rules):
	// sections keep_records and file_totals, and records' left_out_<n>.
	keep        *projection.KeepTally
	total       loadTotals
	byGroup     map[string]*loadTotals
	byYear      map[int]*loadTotals
	counts      map[string]map[string]int // by category, then value
	categories  []string
	numbers     map[string]*streamHistogram
	numberOrder []string
	// The dated records' earliest and latest issue dates, as given and
	// effective (projection.EffectiveIssueDate), and the records snapped
	// (the two differ).
	issueMin, issueMax, effMin, effMax time.Time
	snapped                            int
	// plan is a new business line's sales plan (newbusiness.go), or nil:
	// its records are then the plan's new issues, and the report lists the
	// plan.
	plan *Plan
	// A plan's policies issued, by cell row and by calendar month of issue.
	byCell  map[int]float64
	byMonth map[time.Time]float64
	// warnings are rows of section warning, as key and text:
	// unmapped_field (rules on a built-in characteristic the layout does
	// not map). The groups row (the groups near their limit) follows them,
	// given when the file is written (groupsWarning): it depends on the
	// run's workers, which a line's stored result does not.
	warnings [][2]string
	// basis is the line's liability basis, whose premium module sets the
	// annualized premium (nil: modal premium × payments a year).
	basis *assumptions.Basis
	// An ISWL line's records with a blank guaranteed_fund (it starts at
	// the fund) and, converting to paid-up additions, with a guaranteed
	// fund above the fund (no excess interest converts until the fund
	// exceeds it): section iswl.
	iswlFundBlank, iswlFundAbove int
	guaranteedFund               bool // the product takes guaranteed_fund (ISWL)
	// A SPIA line's records whose refund is exhausted (payments_to_date at
	// or above the premium: projected with no refund,
	// projection.ModelPoint.RefundExhausted): section spia, when any.
	refundExhausted int
	// midTerm counts an FIA or IUL line's records holding an index strategy
	// mid-term with no return to date (midterm.go): section strategies;
	// nil for other products.
	midTerm *midTermTally
}

func newLoadReport(line projection.Line, valuationDate time.Time, attrs []string) *loadReport {
	r := &loadReport{line: line, valuationDate: valuationDate, av: projection.ProductTakes(line.Product, "account_value"), guaranteedFund: projection.ProductTakes(line.Product, "guaranteed_fund"),
		byGroup: map[string]*loadTotals{}, byYear: map[int]*loadTotals{}, counts: map[string]map[string]int{}, numbers: map[string]*streamHistogram{}}
	r.categories = []string{"sex", "uw_class", "smoker", "cohort", "premium_mode"}
	for _, f := range []string{"rop", "graded", "plt_to_age", "annuity_form", "db_option"} {
		if projection.ProductTakes(line.Product, f) {
			r.categories = append(r.categories, strings.TrimSuffix(f, "_to_age"))
		}
	}
	for _, a := range attrs {
		r.categories = append(r.categories, "attr_"+a)
	}
	r.numberOrder = []string{"issue_age", "duration_months", "paid_months", "face", "modal_premium"}
	if r.av {
		r.numberOrder = append(r.numberOrder, "account_value")
	}
	for _, k := range r.numberOrder {
		r.numbers[k] = &streamHistogram{}
	}
	return r
}

// observe adds a record.
func (r *loadReport) observe(mp *projection.ModelPoint) {
	if r.plan != nil {
		if r.byCell == nil {
			r.byCell, r.byMonth = map[int]float64{}, map[time.Time]float64{}
		}
		row, _ := strconv.Atoi(mp.ID[:strings.IndexByte(mp.ID, '_')]) // <cell row>_<YYYYMM>
		r.byCell[row] += mp.PolicyCount
		r.byMonth[time.Date(mp.IssueDate.Year(), mp.IssueDate.Month(), 1, 0, 0, 0, 0, time.UTC)] += mp.PolicyCount
	}
	r.total.add(mp, r.valuationDate, r.basis)
	g := r.byGroup[mp.PlanCode]
	if g == nil {
		g = &loadTotals{}
		r.byGroup[mp.PlanCode] = g
	}
	g.add(mp, r.valuationDate, r.basis)
	y := r.byYear[mp.IssueDate.Year()]
	if y == nil {
		y = &loadTotals{}
		r.byYear[mp.IssueDate.Year()] = y
	}
	y.add(mp, r.valuationDate, r.basis)
	if d := mp.IssueDate; !d.IsZero() {
		eff := projection.EffectiveIssueDate(d, r.valuationDate)
		if r.issueMin.IsZero() || d.Before(r.issueMin) {
			r.issueMin = d
		}
		if d.After(r.issueMax) {
			r.issueMax = d
		}
		if r.effMin.IsZero() || eff.Before(r.effMin) {
			r.effMin = eff
		}
		if eff.After(r.effMax) {
			r.effMax = eff
		}
		if !eff.Equal(d) {
			r.snapped++
		}
	}
	for _, c := range r.categories {
		var v string
		switch c {
		case "sex":
			v = mp.Sex.String()
		case "uw_class":
			v = string(mp.UWClass)
		case "smoker":
			v = string(mp.Smoker)
		case "cohort":
			v = mp.Cohort
		case "premium_mode":
			v = string(mp.PremiumMode)
		case "rop":
			v = yn(mp.Traditional.ROP)
		case "graded":
			v = yn(mp.Traditional.Graded)
		case "plt":
			v = yn(mp.Traditional.PLTToAge > 0)
		case "annuity_form":
			v = string(mp.Annuity.Form)
		case "db_option":
			v = string(mp.UniversalLife.DBOption)
		default:
			v = mp.Attrs[strings.TrimPrefix(c, "attr_")]
		}
		if v == "" {
			v = "(blank)"
		}
		m := r.counts[c]
		if m == nil {
			m = map[string]int{}
			r.counts[c] = m
		}
		m[v]++
	}
	if r.guaranteedFund {
		switch g := mp.ISWL.GuaranteedFund; {
		case g == nil:
			r.iswlFundBlank++
		case r.basis != nil && r.basis.ISWL != nil && r.basis.ISWL.Increase == assumptions.ISWLPaidUpAdditions && *g > mp.AccountValue.Value:
			r.iswlFundAbove++
		}
	}
	if mp.RefundExhausted() {
		r.refundExhausted++
	}
	r.numbers["issue_age"].add(float64(mp.IssueAge))
	r.numbers["duration_months"].add(float64(durationMonths(mp, r.valuationDate)))
	r.numbers["paid_months"].add(float64(paidMonths(mp, r.valuationDate)))
	r.numbers["face"].add(mp.Face)
	r.numbers["modal_premium"].add(mp.ModalPremium)
	if r.av {
		r.numbers["account_value"].add(mp.AccountValue.Value)
	}
}

// write writes load_report.csv, with groups (groupsWarning) the groups
// warning's text, or "", and notApplied the writing run's rows of section
// warning, key sensitivity (notAppliedRows).
func (r *loadReport) write(path string, grouped bool, groups string, notApplied []string) error {
	return writeCSV(path, loadReportHeader, func(w *csv.Writer) error { return r.rows(w, grouped, groups, notApplied, nil) })
}

// notAppliedRows are the rows of section warning, key sensitivity a line's
// load_report.csv holds in a sensitivity with all_lines: the keys of its
// all-lines file the line's product does not take, and its operators that
// change nothing on the line. They are the writing
// run's (sh.overlays), never kept with a line's stored result: another
// sensitivity laying the same values over the line shares the result
// (lineOverlay.Hash), under its own name.
func (sh shared) notAppliedRows(line string) []string {
	ov, ok := sh.overlays[line]
	if !ok {
		return nil
	}
	var out []string
	for _, k := range ov.notApplied {
		out = append(out, notAppliedText(ov.sensitivity, line, k))
	}
	return append(out, ov.unreachedTexts(ov.sensitivity, line)...)
}

// loadReportHeader is load_report.csv's header.
var loadReportHeader = []string{"section", "key", "value"}

// rows writes load_report.csv's rows to w (grouped, groupsRow and
// notApplied as write's). mark, when given, is called with 0 where the
// groups row goes, after the other warnings of the report's own, and with
// 1 where the not-applied rows go (lineResult.loadReportBytes).
func (r *loadReport) rows(w *csv.Writer, grouped bool, groupsRow string, notApplied []string, mark func(at int)) error {
	row := func(section, key, value string) { w.Write([]string{section, key, value}) }
	counts := "in-force records as read"
	if grouped && r.plan == nil {
		counts += ", before grouping into model points"
	}
	if r.plan != nil {
		counts = "new issues from the sales plan, one per cell per issue month"
	}
	row("about", "counts", counts)
	row("about", "line", r.line.Name)
	if r.plan != nil {
		if r.line.NewSalesOf != "" {
			row("about", "new_business_of", r.line.NewSalesOf)
		}
		row("about", "plan", r.plan.Path)
		row("about", "cells", r.plan.CellsText())
	} else {
		row("about", "inforce", r.line.Inforce)
	}
	row("about", "product", r.line.Product)
	if r.plan != nil {
		r.writePlan(row)
	}
	if r.keep != nil {
		for i, k := range r.line.KeepRecords {
			row("keep_records", fmt.Sprintf("rule_%d", i+1), k.String())
		}
	}
	row("records", "read", strconv.Itoa(r.stats.Read))
	if r.keep != nil {
		for i, n := range r.keep.LeftOut {
			row("records", fmt.Sprintf("left_out_%d", i+1), strconv.Itoa(n))
		}
	}
	if r.stats.Filtered > 0 { // a scoped run's (VB01_5a): never in an unscoped run's report
		row("records", "out_of_scope", strconv.Itoa(r.stats.Filtered))
	}
	row("records", "accepted", strconv.Itoa(r.stats.Accepted))
	row("records", "rejected", strconv.Itoa(r.stats.Rejected))
	for _, e := range r.ignored {
		row("ignored", e.Field+":"+e.Value, strconv.Itoa(e.Entries))
	}
	if r.guaranteedFund {
		row("iswl", "guaranteed_fund_blank", strconv.Itoa(r.iswlFundBlank))
		if r.basis != nil && r.basis.ISWL != nil && r.basis.ISWL.Increase == assumptions.ISWLPaidUpAdditions {
			row("iswl", "guaranteed_fund_above_fund", strconv.Itoa(r.iswlFundAbove))
		}
	}
	if r.refundExhausted > 0 {
		row("spia", "refund_exhausted", strconv.Itoa(r.refundExhausted))
	}
	r.midTerm.rows(row)
	for _, w := range r.warnings {
		row("warning", w[0], w[1])
	}
	if mark != nil {
		mark(0)
	}
	if groupsRow != "" {
		row("warning", "groups", groupsRow)
	}
	if m := r.midTerm; m != nil && m.records > 0 {
		row("warning", "strategy_term_returns_to_date", fmt.Sprintf("%d records hold an index strategy mid-term with no return to date: the term's credit reads the index from the projection start only", m.records))
	}
	if r.iswlFundAbove > 0 {
		row("warning", "guaranteed_fund", fmt.Sprintf("%d records: no excess interest converts until the fund exceeds it", r.iswlFundAbove))
	}
	if mark != nil {
		mark(1)
	}
	for _, w := range notApplied {
		row("warning", "sensitivity", w)
	}
	totals := func(section string, t *loadTotals, records bool) {
		if records {
			row(section, "records", strconv.Itoa(t.records))
		}
		row(section, "policies", ff6(t.policies))
		row(section, "face", ff6(t.face))
		row(section, "annualized_premium", ff6(t.annualPrem))
		row(section, "single_premium", ff6(t.singlePrem))
		if r.av {
			row(section, "account_value", ff6(t.av))
		}
		if r.total.premiumsPaidBlank < r.total.records { // only when some record gives premiums_paid
			row(section, "premiums_paid", ff6(t.premiumsPaid))
			row(section, "premiums_paid_blank", strconv.Itoa(t.premiumsPaidBlank))
		}
	}
	totals("totals", &r.total, false)
	if r.keep != nil {
		// The numeric fields' totals over every row read, beside the
		// accepted records' totals.
		for i, f := range r.keep.Fields {
			row("file_totals", f, ff6(r.keep.File[i]))
		}
	}
	groups := make([]string, 0, len(r.byGroup))
	for g := range r.byGroup {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	for _, g := range groups {
		totals("group="+g, r.byGroup[g], true)
	}
	years := make([]int, 0, len(r.byYear))
	for y := range r.byYear {
		years = append(years, y)
	}
	sort.Ints(years)
	for _, y := range years {
		totals("issue_year="+strconv.Itoa(y), r.byYear[y], true)
	}
	for _, c := range r.categories {
		vals := make([]string, 0, len(r.counts[c]))
		for v := range r.counts[c] {
			vals = append(vals, v)
		}
		sort.Strings(vals)
		for _, v := range vals {
			row(c, v, strconv.Itoa(r.counts[c][v]))
		}
	}
	if !r.issueMin.IsZero() {
		row("issue_date", "min", r.issueMin.Format(yamlx.DateLayout))
		row("issue_date", "max", r.issueMax.Format(yamlx.DateLayout))
		row("effective_issue_date", "min", r.effMin.Format(yamlx.DateLayout))
		row("effective_issue_date", "max", r.effMax.Format(yamlx.DateLayout))
		row("effective_issue_date", "snapped", strconv.Itoa(r.snapped))
	}
	for _, k := range r.numberOrder {
		h := r.numbers[k]
		if h.n == 0 {
			continue
		}
		row(k, "min", ff6(h.min))
		row(k, "median", ff6(h.median()))
		row(k, "max", ff6(h.max))
	}
	return nil
}

// observedSource passes a source's model points on, showing each to see.
type observedSource struct {
	src projection.Source
	see func(*projection.ModelPoint)
}

func (s observedSource) Next() (projection.ModelPoint, error) {
	mp, err := s.src.Next()
	if err == nil {
		s.see(&mp)
	}
	return mp, err
}

// rejectedFile writes rejected_records.csv, created at the first rejected
// row (a run that rejects none writes none).
type rejectedFile struct {
	path      string // "" counts only
	delimiter rune   // the in-force file's, to write the row back as read
	fixed     bool
	csvOut    // started at the first rejected row
	err       error
	reasons   map[string]int // rejected rows by reason, whether or not the file is written
}

func (r *rejectedFile) reject(rej projection.Rejection) {
	if r.reasons == nil {
		r.reasons = map[string]int{}
	}
	r.reasons[rej.Reason]++
	if r.path == "" || r.err != nil {
		return
	}
	if r.f == nil {
		if r.csvOut, r.err = newCSVOut(r.path); r.err != nil {
			return
		}
		r.w.Write([]string{"line", "reason", "row"})
	}
	row := ""
	if r.fixed && len(rej.Raw) == 1 {
		row = rej.Raw[0]
	} else {
		var b bytes.Buffer
		cw := csv.NewWriter(&b)
		cw.Comma = r.delimiter
		cw.Write(rej.Raw)
		cw.Flush()
		row = strings.TrimRight(b.String(), "\r\n")
	}
	r.w.Write([]string{strconv.Itoa(rej.Line), rej.Reason, row})
}

func (r *rejectedFile) close() error {
	if r.f == nil {
		return r.err
	}
	if err := r.csvOut.close(); r.err == nil {
		r.err = err
	}
	return r.err
}

// rejectedNote is the run log's note on a line's rejected rows.
func rejectedNote(n int, dir string) string {
	where := ""
	if dir != "" {
		where = ", see " + filepath.Join(dir, "rejected_records.csv")
	}
	return fmt.Sprintf("rejected    %d in-force rows%s", n, where)
}

// rejectedColumn is the rejected_records column of a summary of res's
// groups, for a run that rejected rows: the rows rejected by group (a line,
// or ALL).
func rejectedColumn(res projection.RunResult, rejected func(group string) int) func(int) []string {
	return groupCols(res, []string{"rejected_records"}, func(group string) []string { return []string{strconv.Itoa(rejected(group))} })
}

// rejectedByLine counts the rows rejected by line, and ALL's, from the
// lines' reports; nil when no line rejected any.
func rejectedByLine(info map[string]*lineInfo) func(group string) int {
	total := 0
	for _, li := range info {
		if li != nil {
			total += li.rejected
		}
	}
	if total == 0 {
		return nil
	}
	return func(group string) int {
		if group == projection.TotalGroup {
			return total
		}
		if li := info[group]; li != nil {
			return li.rejected
		}
		return 0
	}
}

// writePlan writes a new business line's plan: its settings, each period
// (and the policies it issued within the horizon) and each cell (its
// weight, normalized, and the policies issued).
func (r *loadReport) writePlan(row func(section, key, value string)) {
	p := r.plan
	row("plan", "sha256", p.SHA256)
	row("plan", "size", p.Size)
	row("plan", "issue_day", "first")
	season := "even"
	if p.Seasonality != nil {
		var parts []string
		for _, x := range p.Seasonality {
			parts = append(parts, g(x))
		}
		season = strings.Join(parts, "|")
	}
	row("plan", "seasonality", season)
	for i, pp := range p.Periods {
		sec := "period=" + strconv.Itoa(i+1)
		row(sec, "from", pp.From.Format("2006-01"))
		row(sec, "to", pp.To.Format("2006-01"))
		if pp.Monthly {
			row(sec, "policies_per_month", g(pp.PerMonth))
		} else {
			row(sec, "policies_per_year", g(pp.PerYear))
		}
		row(sec, "growth_per_year", g(pp.Growth))
		months, issued := 0, 0.0
		for m, x := range r.byMonth {
			if !m.Before(pp.From) && !m.After(pp.To) {
				months++
				issued += x
			}
		}
		row(sec, "issue_months", strconv.Itoa(months))
		row(sec, "policies_issued", ff6(issued))
	}
	weights := 0.0
	for _, c := range p.Cells {
		weights += c.Weight
	}
	for _, c := range p.Cells {
		sec := "cell=" + strconv.Itoa(c.Row)
		row(sec, "weight", g(c.Weight/weights))
		row(sec, "policies_issued", ff6(r.byCell[c.Row]))
	}
}
