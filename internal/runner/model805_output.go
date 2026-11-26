package runner

// Model 805 output: what a deferred annuity line whose minimum cash value
// has the Model 805 options (minimum_cash_value.maturity_income,
// present_value_test; projection/model805.go) adds, through one function
// each. A file gets the column only when its line has maturity_income, so
// other lines' files are unchanged:
//
//	policy_summary.csv  maturity_paid_up_income
//
// maturity_paid_up_income is the minimum annual paid-up income per policy at
// the deemed maturity (Model 805 Sections 5 and 8), blank when the maturity
// is before the valuation date. A guaranteed cash value schedule below the
// Section 6 minimum is a run-log warning (section6Warning).

import (
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// hasMaturityIncome reports whether the basis' FDA or FIA minimum cash
// value has maturity_income.
func hasMaturityIncome(b *assumptions.Basis) bool {
	return b.AccountValue != nil && b.AccountValue.MinimumCashValue.MaturityIncome != nil ||
		b.FixedIndexedAnnuity != nil && b.FixedIndexedAnnuity.MinimumCashValue.MaturityIncome != nil
}

// model805Columns are the Model 805 columns of a file; nil when it has none.
func model805Columns(table outTable, o *outCtx) func(int) []string {
	if table != outPolicy {
		return nil
	}
	return policyCols(o.policy.mi, o.cur, []string{"maturity_paid_up_income"}, func(s *projection.Summary) []string {
		if !s.HasMaturityIncome {
			return []string{""}
		}
		return []string{ff6(s.MaturityIncome)}
	})
}

// model805Note is the run log's note, once per line, that a line whose
// minimum cash value sets a Model 805 option is on an unvetted method; ""
// for a line that sets none.
func model805Note(line projection.Line, b *assumptions.Basis) string {
	if !(b.AccountValue != nil && b.AccountValue.MinimumCashValue.UsesModel805() ||
		b.FixedIndexedAnnuity != nil && b.FixedIndexedAnnuity.MinimumCashValue.UsesModel805()) {
		return ""
	}
	return fmt.Sprintf("note        %s: the minimum cash value's Model 805 options: %s "+
		"Their simplifications to review are listed in reserves/us_model805.go.", line.Name, yamlx.UnvettedNote)
}

// section6Warning is the run log's warning for a line whose deferred
// annuities' guaranteed cash value schedule falls below the Model 805
// Section 6 minimum (projection.Summary.Section6Shortfall), naming the
// first records and policy months; "" when none does.
func section6Warning(line projection.Line, total *projection.Aggregate) string {
	if total == nil || total.Section6Shortfall == nil {
		return ""
	}
	e := total.Section6Shortfall
	cells := strings.Join(e.FirstCells, ", ")
	if e.Cells > len(e.FirstCells) {
		cells += ", …"
	}
	plural := "s"
	if e.Cells == 1 {
		plural = ""
	}
	return fmt.Sprintf("warning     %s: %.2f policies in %d record%s (%s) have a guaranteed cash value below the Model 805 Section 6 minimum "+
		"(the present value of the guaranteed maturity value at the crediting floor plus max_rate_over_contract, or the minimum nonforfeiture amount): a check only, the values are not changed",
		line.Name, e.Policies, e.Cells, plural, cells)
}
