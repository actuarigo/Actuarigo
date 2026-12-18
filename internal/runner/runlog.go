package runner

import (
	"bufio"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

// unreadScenarios is the run log's warning for a run whose projection names
// scenario files that nothing in it reads (reads: some line reads them),
// or "".
func unreadScenarios(set projection.Settings, reads bool, fin *financials.Config) string {
	if set.HasScenarios() && !reads && !assetsReadScenarios(fin) {
		return "the projection names scenario files, but no line or asset portfolio in this run reads them"
	}
	return ""
}

func (pl *preparedLine) printHeader(w io.Writer) {
	fmt.Fprintf(w, "\n== line %s\n", pl.line.Name)
	if len(pl.line.Tags) > 0 {
		fmt.Fprintf(w, "tags        %s\n", strings.Join(pl.line.Tags, ", "))
	}
	if p := pl.plan; p != nil {
		of := "new sales only"
		if pl.line.NewSalesOf != "" {
			of = "new sales of " + pl.line.NewSalesOf
		}
		fmt.Fprintf(w, "new business %s, %s  (sha256 %.12s; cells %s, layout %q)\n", p.Path, of, p.SHA256, p.CellsText(), pl.layout.Name)
		for _, warn := range pl.planWarns {
			fmt.Fprintf(w, "warning     %s\n", warn)
		}
		for _, a := range pl.planAbsent {
			fmt.Fprintln(w, a.line())
		}
	} else {
		fmt.Fprintf(w, "in-force    %s  (sha256 %.12s; layout %q, %s, sha256 %.12s)\n", pl.line.Inforce, pl.inforceHash(), pl.layout.Name, pl.layout.SourceFile, pl.layout.SourceSHA256)
		if rules := pl.line.KeepRecords; len(rules) > 0 {
			fmt.Fprintf(w, "rows used   %s (%s: %s)\n", pl.rowsUsed(), plural(len(rules), "rule"), projection.KeepRulesText(rules))
		}
	}
	files := pl.basis.SourceFiles
	if len(files) == 0 {
		files = []string{pl.basis.SourceFile}
	}
	fmt.Fprintf(w, "basis       %s  (%s, sha256 %.12s)\n", pl.basis.Name, strings.Join(files, " extends "), pl.basis.SourceSHA256)
	if rb := pl.resBasis; rb != nil {
		if rb.SourceFile != "" {
			fmt.Fprintf(w, "reserves    %s  (%s, sha256 %.12s)\n", rb.Name(), rb.SourceFile, rb.SourceSHA256)
		} else {
			fmt.Fprintf(w, "reserves    %s\n", rb.Name())
		}
		if rb.Anchor && pl.plan != nil {
			fmt.Fprintf(w, "            not anchored: nothing of a new business line is in force at the valuation date\n")
		}
	} else {
		fmt.Fprintf(w, "reserves    none\n")
	}
	if ts := pl.engine.Treaties(); ts != nil {
		if ts.Joined == nil {
			fmt.Fprintf(w, "reinsurance %s  (%s, sha256 %.12s)\n", strings.Join(ts.Names(), ", "), ts.SourceFile, ts.SourceSHA256)
		} else {
			files := make([]string, len(ts.Joined))
			for i, f := range ts.Joined {
				files[i] = fmt.Sprintf("%s, sha256 %.12s", f.SourceFile, f.SourceSHA256)
			}
			fmt.Fprintf(w, "reinsurance %s  (%s)\n", strings.Join(ts.Names(), ", "), strings.Join(files, "; "))
		}
	}
	if l := pl.ledger; l != nil {
		what := "reconciled"
		if pl.resBasis != nil && pl.resBasis.Anchor {
			what = "reserves anchored to it, and reconciled"
		}
		fmt.Fprintf(w, "ledger      %s  (%s)\n", l.Path, what)
	}
	printAttributeReads(w, pl.basis, pl.engine.Treaties(), pl.layout)
	pl.printHeaderWarnings(w)
}

// printHeaderWarnings are the warnings of the line's header (printHeader)
// on its basis and treaties: deprecated keys among them. A line
// written from a stored result (writeStored) prints them too.
func (pl *preparedLine) printHeaderWarnings(w io.Writer) {
	for _, warn := range pl.unmapped {
		fmt.Fprintf(w, "warning     %s\n", warn)
	}
	for _, warn := range pl.basis.Warnings {
		fmt.Fprintf(w, "warning     %s: %s\n", pl.basis.SourceFile, warn)
	}
	if warn := secondaryGuaranteeReserveWarning(pl.resBasis, pl.basis); warn != "" {
		fmt.Fprintf(w, "warning     %s: %s\n", pl.line.Name, warn)
	}
	if noMortality(pl.basis) {
		fmt.Fprintf(w, "warning     %s: mortality table is %s (no deaths projected)\n", pl.line.Name, NoMortalityTable)
	}
	if ts := pl.engine.Treaties(); ts != nil {
		for _, warn := range pl.engine.TreatyWarnings(pl.layout.Maps("face_growth") || pl.layout.Maps("graded") || pl.layout.Maps("rop")) {
			fmt.Fprintf(w, "warning     %s: %s\n", ts.SourceFile, warn)
		}
	}
}

// secondaryGuaranteeReserveWarning is the run log's warning on a line with
// a secondary guarantee block (universal_life.secondary_guarantees) whose
// reserve method is account_value or cash_value (USL02_1 1h); "" otherwise.
func secondaryGuaranteeReserveWarning(rb *reserves.Basis, basis *assumptions.Basis) string {
	if rb == nil || (rb.Method != "account_value" && rb.Method != "cash_value") {
		return ""
	}
	if ul := basis.UniversalLife; ul == nil || len(ul.SecondaryGuarantees) == 0 {
		return ""
	}
	return "the reserve (method " + rb.Method + ") ignores the secondary guarantee: a policy kept in force by the guarantee with no account value holds no reserve"
}

// rowsUsed is "11,824 of 14,681": the rows of the in-force file the line's
// keep_records keep, of the rows read. The tally taken as the projection
// read the file, else, for a header written before any read (a line read
// once per scenario), the file read for it now; "?" when that fails.
func (pl *preparedLine) rowsUsed() string {
	t := pl.keepTally
	if t == nil {
		f, err := yamlx.Open(pl.line.Inforce)
		if err != nil {
			return "?"
		}
		defer f.Close()
		if t, _, err = projection.KeepPreview(bufio.NewReaderSize(f, 1<<20), pl.layout, pl.line.Name, pl.line.KeepRecords, 0); err != nil {
			return "?"
		}
	}
	used := t.Read
	for _, n := range t.LeftOut {
		used -= n
	}
	return thousands(used) + " of " + thousands(t.Read)
}

// thousands is n with its thousands separated by commas.
func thousands(n int) string {
	s := strconv.Itoa(n)
	if n < 0 {
		return "-" + thousands(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// plural is "1 rule", "2 rules".
func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// headerFirst writes a line's header to w before the first thing written
// through it, or at flush when nothing is: the header names the in-force
// file's hash, known once the projection has read the file.
type headerFirst struct {
	w      io.Writer
	header func(w io.Writer)
}

func (hf *headerFirst) Write(p []byte) (int, error) {
	hf.flush()
	return hf.w.Write(p)
}

func (hf *headerFirst) flush() {
	if hf.header != nil {
		hf.header(hf.w)
		hf.header = nil
	}
}

// printResultWarnings are the run log's warnings and notes worked out from
// the line's results res: the plan_code total label (once per line), early
// nonforfeiture, the minimum unguaranteed, caps, clamped rates, ETI
// endowments and the horizon. A line written from a stored result
// (writeStored) prints them too.
func (pl *preparedLine) printResultWarnings(log io.Writer, res projection.RunResult) {
	line, engine := pl.line, pl.engine
	if w := projection.PlanCodeTotalWarning(line.Name, res, pl.ledger != nil); w != "" && !pl.totalLabelWarned { // once per line, not per scenario
		fmt.Fprintln(log, w)
		pl.totalLabelWarned = true
	}
	if w := earlyNCVWarning(line, res.Groups[projection.TotalGroup]); w != "" {
		fmt.Fprintln(log, w)
	}
	if n := minimumUnguaranteedNote(line, res.Groups[projection.TotalGroup]); n != "" {
		fmt.Fprintln(log, n)
	}
	if w := cappedWarning(line, res.Groups[projection.TotalGroup]); w != "" {
		fmt.Fprintln(log, w)
	}
	if w := rateClampedWarning(line, res.Groups[projection.TotalGroup]); w != "" {
		fmt.Fprintln(log, w)
	}
	if n := glwbRollUpYearsNote(line, res.Groups[projection.TotalGroup]); n != "" {
		fmt.Fprintln(log, n)
	}
	if w := etiEndowmentWarning(line, res.Groups[projection.TotalGroup]); w != "" {
		fmt.Fprintln(log, w)
	}
	if w := etiCapWarning(line, res.Groups[projection.TotalGroup]); w != "" {
		fmt.Fprintln(log, w)
	}
	if n := model805Note(line, pl.basis); n != "" {
		fmt.Fprintln(log, n)
	}
	if w := section6Warning(line, res.Groups[projection.TotalGroup]); w != "" {
		fmt.Fprintln(log, w)
	}
	for _, n := range horizonNotes(line, res.Groups[projection.TotalGroup], engine.PeriodStarts(), pl.basis.LapseAtHorizon, engine.Scenario()) {
		fmt.Fprintln(log, n)
	}
}

// groupsLimitForTest, when set (by a test), is the group limit
// groupsWarning reads for a line of groups groups, in place of the engine's.
var groupsLimitForTest func(groups int) int

// groupsWarning is load_report.csv's groups warning, or "": the line's
// groups' aggregates held, as Engine.Run counts them (merged, and in the
// batches in flight under o's workers and batch size), over half the limit.
// It is worked out when the file is written, from the run's own workers,
// so a line written from a stored result says what its projection would.
func groupsWarning(o Options, groups, limit int) string {
	workers, batch := o.Workers, o.Batch
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	if batch <= 0 {
		batch = projection.DefaultBatchSize
	}
	if held := groups + min(groups, 2*workers*batch); held > limit/2 {
		return fmt.Sprintf("%d groups (plan_code has %d values): with the batches in flight, over half the %d group aggregates the run's memory allows: is the policy number mapped to plan_code?", groups, groups, limit)
	}
	return ""
}

// glwbRollUpYearsNote is the run log's note on the policies whose record
// gives glwb_roll_up_years for a GLWB rider counting its roll-up from issue:
// the rider rolls up on the policy years, and the count is not read.
func glwbRollUpYearsNote(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.GLWBRollUpYearsIgnored == nil {
		return ""
	}
	e := total.GLWBRollUpYearsIgnored
	cells := strings.Join(e.FirstCells, ", ")
	if e.Cells > len(e.FirstCells) {
		cells += ", …"
	}
	plural := "s"
	if e.Cells == 1 {
		plural = ""
	}
	return fmt.Sprintf("note        %s: %.2f policies in %d cell%s (%s) give glwb_roll_up_years, but their GLWB roll-up counts from issue: "+
		"it rolls up on the policy years since issue, and the count is not read",
		line.Name, e.Policies, e.Cells, plural, cells)
}

// rateClampedWarning is the run log's warning for an account value line
// with policies whose crediting rate set at the projection start from an
// input (a specified stub or issue rate, or the record's credited_rate) the
// crediting floor or ceiling moved (projection.Summary.RateClamped): the
// policies, the cells and the first IDs; "" when none was.
func rateClampedWarning(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.RateClamped == nil {
		return ""
	}
	e := total.RateClamped
	cells := strings.Join(e.FirstCells, ", ")
	if e.Cells > len(e.FirstCells) {
		cells += ", …"
	}
	plural := "s"
	if e.Cells == 1 {
		plural = ""
	}
	return fmt.Sprintf("warning     %s: %.2f policies in %d cell%s (%s) have a stub, issue or in-force credited rate outside the crediting floor and ceiling; "+
		"it is credited at the floor or ceiling (a ceiling left out is %g)",
		line.Name, e.Policies, e.Cells, plural, cells, projection.DefaultCreditingCeiling)
}

// earlyNCVWarning is the run log's warning for a UL or IUL line whose
// policies the net cash value trigger lapsed in their first 12 policy
// months with an account value above 0 (a funded new sale whose surrender
// charge exceeds its account value): "" when none were.
func earlyNCVWarning(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.EarlyNCV == nil {
		return ""
	}
	e := total.EarlyNCV
	block := "universal_life" // or IUL's block, which holds the same keys
	if iul := "indexed_universal_life"; projection.TakesKey(line.Product, iul) {
		block = iul
	}
	cells := strings.Join(e.FirstCells, ", ")
	if e.Cells > len(e.FirstCells) {
		cells += ", …"
	}
	plural := "s"
	if e.Cells == 1 {
		plural = ""
	}
	return fmt.Sprintf("warning     %s: %.2f policies in %d cell%s (%s) lapsed through the net cash value trigger in their first 12 policy months with an account value above 0; "+
		"%s.net_cash_value_trigger_from_policy_year sets the first policy year the net cash value is tested (before it, only an exhausted account value puts a policy in default)",
		line.Name, e.Policies, e.Cells, plural, cells, block)
}

// etiEndowmentWarning is the run log's warning for a line whose extended
// term elections bought a pure endowment above the face
// (projection.Summary.ETIEndowmentAboveFace): the excess of the cash value
// over the NSP of term to the end buys it, with no cap (NY Ins. Law
// §4220(a)(4); Louisiana); "" when none did.
func etiEndowmentWarning(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.ETIEndowmentAboveFace == nil {
		return ""
	}
	e := total.ETIEndowmentAboveFace
	cells := strings.Join(e.FirstCells, ", ")
	if e.Cells > len(e.FirstCells) {
		cells += ", …"
	}
	plural := "s"
	if e.Cells == 1 {
		plural = ""
	}
	return fmt.Sprintf("warning     %s: %.2f policies in %d cell%s (%s) elected extended term and bought a pure endowment above the face: "+
		"the cash value above the net single premium of term to the end buys it, with no cap",
		line.Name, e.Policies, e.Cells, plural, cells)
}

// etiCapWarning is the run log's warning for a line whose basis caps the
// pure endowment extended term buys at the face (cap_pure_endowment_at_face)
// and whose elections met the cap: the value the cap left unused is
// reported, not paid; "" when none did.
func etiCapWarning(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.ETIEndowmentCapped == nil {
		return ""
	}
	e := total.ETIEndowmentCapped
	cells := strings.Join(e.FirstCells, ", ")
	if e.Cells > len(e.FirstCells) {
		cells += ", …"
	}
	plural := "s"
	if e.Cells == 1 {
		plural = ""
	}
	return fmt.Sprintf("warning     %s: %.2f policies in %d cell%s (%s) elected extended term with a pure endowment capped at the face "+
		"(cap_pure_endowment_at_face): %.2f of cash value is left unused at the elections, and is not paid",
		line.Name, e.Policies, e.Cells, plural, cells, total.ETIEndowmentUnused)
}

// cappedWarning is the run log's warning for a UL or IUL line with a
// current charge above its guaranteed maximum (coi.guaranteed_table,
// charges.guaranteed) for some policy: the COI in a projected month, the
// other charges in a policy year. The charge taken was cut to the maximum,
// so it is a warning, not an error: in a sensitivity it is the expected
// result. "" when none was.
func cappedWarning(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.Capped == nil {
		return ""
	}
	var parts []string
	for k, c := range total.Capped.Charges {
		if c.Cells == 0 {
			continue
		}
		plural := "s"
		if c.Cells == 1 {
			plural = ""
		}
		parts = append(parts, fmt.Sprintf("%s (%.2f policies in %d cell%s; first at issue age %d in policy year %d)",
			projection.CapChargeName(k), c.Policies, c.Cells, plural, c.FirstIssueAge, c.FirstYear))
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("warning     %s: current charges above their guaranteed maximum, charged at the maximum: %s",
		line.Name, strings.Join(parts, "; "))
}

// minimumUnguaranteedNote is the run log's note for a UL or IUL line with
// records paying their guarantee's minimum premium (premium_pattern:
// minimum) that were left with no premium-based guarantee to pay, and so
// paid no premium from then (projection.Summary.MinimumUnguaranteed); ""
// when none were.
func minimumUnguaranteedNote(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.MinimumUnguaranteed == nil {
		return ""
	}
	e := total.MinimumUnguaranteed
	cells := strings.Join(e.FirstCells, ", ")
	if e.Cells > len(e.FirstCells) {
		cells += ", …"
	}
	plural := "s"
	if e.Cells == 1 {
		plural = ""
	}
	return fmt.Sprintf("note        %s: %.2f policies in %d cell%s (%s) pay the minimum premium (premium_pattern: minimum) and were left with no premium-based "+
		"secondary guarantee alive (every one ended or lost); they pay no premium from then",
		line.Name, e.Policies, e.Cells, plural, cells)
}

// printGroups prints PVs and opening values for each group and the total.
func printGroups(w io.Writer, res projection.RunResult, sh shared) {
	keys := res.GroupKeys()
	pvs := make([]projection.FlowPVs, len(keys))
	for i, k := range keys {
		pvs[i] = res.Groups[k].PV.FlowPVs
	}
	cols := summaryPVColumns(pvs)
	fmt.Fprintf(w, "%-12s %9s %9s", "group", "records", "policies")
	printSummaryHead(w, cols)
	for i, k := range keys {
		g := res.Groups[k]
		fmt.Fprintf(w, "%-12s %9d %9.0f", projection.GroupLabel(k), g.Records, g.Policies)
		printSummaryRow(w, cols, pvs[i], g.OpeningReserve, g.OpeningCashValue)
	}
	if sh.anyReserves() {
		fmt.Fprintf(w, "(reserves and cash values are at the valuation date, %s)\n", sh.settings.ValuationDate.Format(yamlx.DateLayout))
	}
}

// summaryPVColumn is a PV column of the console summary: the outgo columns
// (every one but PV prem) less PV prem add up to outgo-prem.
type summaryPVColumn struct {
	head string
	pv   func(projection.FlowPVs) float64
}

// summaryPVColumns are the console summary's PV columns for these groups:
// premiums, then every part of FlowPVs.Total, signed as outgo (chargebacks
// and loan netting reduce it). Cash dividends, rider claims and loans are
// shown only when some group has them.
func summaryPVColumns(pvs []projection.FlowPVs) []summaryPVColumn {
	cols := []summaryPVColumn{
		{"PV prem", func(p projection.FlowPVs) float64 { return p.Premiums }},
		{"PV death", func(p projection.FlowPVs) float64 { return p.DeathBenefits }},
		{"PV surrender", func(p projection.FlowPVs) float64 { return p.Surrenders }},
		{"PV annuity", func(p projection.FlowPVs) float64 { return p.AnnuityPayments }},
		{"PV annuitize", func(p projection.FlowPVs) float64 { return p.Annuitizations }},
		{"PV expense", func(p projection.FlowPVs) float64 { return p.Expenses }},
		{"PV commission", func(p projection.FlowPVs) float64 { return p.Commissions }},
		{"PV chargeback", func(p projection.FlowPVs) float64 { return -p.CommissionChargebacks }},
	}
	optional := []summaryPVColumn{
		{"PV dividends", func(p projection.FlowPVs) float64 { return p.CashDividends }},
		{"PV rider", func(p projection.FlowPVs) float64 { return p.RiderClaims }},
		{"PV new loans", func(p projection.FlowPVs) float64 { return p.NewLoans }},
		{"PV netting", func(p projection.FlowPVs) float64 { return -p.LoanNetting }},
	}
	for _, c := range optional {
		for _, p := range pvs {
			if c.pv(p) != 0 {
				cols = append(cols, c)
				break
			}
		}
	}
	return cols
}

func printSummaryHead(w io.Writer, cols []summaryPVColumn) {
	for _, c := range cols {
		fmt.Fprintf(w, " %14s", c.head)
	}
	fmt.Fprintf(w, " %14s %14s %14s\n", "outgo-prem", "reserve", "cash value")
}

func printSummaryRow(w io.Writer, cols []summaryPVColumn, pv projection.FlowPVs, reserve, cashValue float64) {
	for _, c := range cols {
		fmt.Fprintf(w, " %14.2f", c.pv(pv)+0) // +0 turns -0 into 0
	}
	fmt.Fprintf(w, " %14.2f %14.2f %14.2f\n", pv.OutgoLessPremiums()+0, reserve+0, cashValue+0)
}

// warnHighMinimum warns of the deferred annuity records whose minimum cash
// value at the valuation date, given or rebuilt, is above
// projection.HighMinimumRatio × their account value: the minimum is then
// likely wrong (an in-force minimum_cash_value, or one rebuilt from
// premiums that leaves out withdrawals).
func warnHighMinimum(w io.Writer, res projection.RunResult) {
	all := res.Groups[projection.TotalGroup]
	if all == nil || all.HighMinimum.Records == 0 {
		return
	}
	h := all.HighMinimum
	fmt.Fprintf(w, "warning     %d records (%.0f policies) have a minimum cash value at the valuation date above %v × their account value: %.2f in total on an account value of %.2f; check minimum_cash_value\n",
		h.Records, h.Policies, projection.HighMinimumRatio, h.MinimumCashValue, h.AccountValue)
}
