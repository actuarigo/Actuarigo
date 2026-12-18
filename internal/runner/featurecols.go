package runner

// Output columns: the helpers every column file (<feature>_output.go) builds
// its columns with, and the one list of the features' columns in output
// order (featureOutputs). A file's columns are a function of the row: row 0
// is the header, row n ≥ 1 the n-th data row. A nil function means the file
// has none of them.
//
// The aggregate files have one row per group (in GroupKeys order) and
// month (aggregate_cashflows.csv) or per group (aggregate_summary.csv); the
// policy summary one per policy (the summary *cur being written); a
// policy's monthly detail one per month.

import (
	"io"
	"slices"
	"strconv"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// ff6 and ff10 format a number to 6 decimals (the aggregate and summary
// files) and to 10 (a policy's monthly detail).
func ff6(x float64) string  { return fixed(x, 6) }
func ff10(x float64) string { return fixed(x, 10) }

// outTable is an output file with feature columns.
type outTable int

const (
	outCashFlows outTable = iota // aggregate_cashflows.csv
	outSummary                   // aggregate_summary.csv
	outPolicy                    // policy_summary.csv
	outDetail                    // <id>_cashflows.csv
)

// policyLine is what the policy summary's columns know of the line: whether
// it is an FIA (fia), has secondary guarantees (sg), modified premiums
// (prem), is a new business line (nb) or has commission chargebacks (cb).
type policyLine struct {
	fia, sg, prem, nb, cb bool
	mi                    bool // a Model 805 maturity income (model805_output.go)
}

// outCtx is what a file's columns are read from: for the aggregate files,
// the run's groups (res, months a group) and the valuation date; for the
// policy summary, the line (policy) and the summary being written (*cur);
// for the detail, the policy's flows.
type outCtx struct {
	res           projection.RunResult
	months        int
	valuation     time.Time
	policy        policyLine
	cur           **projection.Summary
	flows         *projection.CashFlows
	monthlyHeader *monthlyHeader // set only while building a monthly report's columns
}

// featureOutputs lists every feature's columns, in output order, for the
// three aggregate tables and the detail: each file has the features' columns
// in this order, after every column the file has for all lines (the in-force
// exits and the account value roll-forward first, aggregate_summary.csv's
// scenario file columns last). A feature's function is nil for a table the
// feature has no columns in.
var featureOutputs = []struct {
	name string
	cols func(table outTable, o *outCtx) func(int) []string
}{
	{"mcv", mcvColumns},                  // mcv_output.go
	{"fia", fiaColumns},                  // fia_output.go
	{"ulsg", ulsgColumns},                // ulsg_output.go
	{"endowment", endowmentColumns},      // endowment_output.go
	{"glwb", glwbColumns},                // glwb_output.go
	{"iswl", iswlColumns},                // iswl_output.go
	{"premium_pattern", premiumColumns},  // premium_scale_pattern, policy_summary.csv only
	{"new_business", newBusinessColumns}, // newbusiness_output.go
	{"riders", riderColumns},             // rider_output.go
	{"loans", loanColumns},               // loan_output.go
	{"chargebacks", chargebackColumns},   // chargeback_output.go
	{"eti", etiColumns},                  // eti_output.go
	{"grace", graceColumns},              // grace_output.go
	{"bonus", bonusColumns},              // bonus_output.go
	{"caps", capColumns},                 // caps_output.go
	{"model805", model805Columns},        // model805_output.go
	{"carvm", carvmColumns},              // carvm_output.go
	{"pua_reserve", puaReserveColumns},   // pua_reserve_output.go
	{"us_stat", usStatColumns},           // usstat_output.go
	{"dpa", deferredPremiumColumns},      // deferred_premium_output.go
	{"ul_stat", ulStatColumns},           // ulstat_output.go
	{"vm20_npr", nprColumns},             // npr_output.go
	{"cost_items", costItemColumns},      // costitem_output.go
}

// featureCols are a file's feature columns, in featureOutputs order; nil
// when it has none.
func featureCols(table outTable, o *outCtx) func(int) []string {
	cols := make([]func(int) []string, len(featureOutputs))
	for i, f := range featureOutputs {
		cols[i] = f.cols(table, o)
		if o.monthlyHeader != nil && cols[i] != nil {
			o.monthlyHeader.names = append(o.monthlyHeader.names, cols[i](0)...)
		}
	}
	return joinCols(cols...)
}

// monthlyHeader tracks which report columns derive their headings from a
// strategy or rider name. Standard columns keep their names even when they
// occur after one of these columns.
type monthlyHeader struct {
	names []string
	named map[int]string // column index to fallback prefix
}

// appendNamedColumns adds headings derived from a strategy or rider name.
func (o *outCtx) appendNamedColumns(names []string, prefix string, more ...string) []string {
	if h := o.monthlyHeader; h != nil {
		if h.named == nil {
			h.named = make(map[int]string)
		}
		for i := range more {
			h.named[len(h.names)+len(names)+i] = prefix
		}
	}
	return append(names, more...)
}

// disambiguate preserves all standard headings and each uncontested heading.
// Avoid every original heading when choosing a replacement, including ones
// from features written later in the same report.
func (h *monthlyHeader) disambiguate() {
	if len(h.named) == 0 {
		return
	}
	owners := make(map[string]int, len(h.names))
	for i, name := range h.names {
		_, taken := owners[name]
		_, named := h.named[i]
		if !taken || !named {
			owners[name] = i
		}
	}
	for i, name := range h.names {
		prefix, named := h.named[i]
		if !named || owners[name] == i {
			continue
		}
		base := prefix + name
		name = base
		for n := 2; ; n++ {
			if _, taken := owners[name]; !taken {
				break
			}
			name = base + "__" + strconv.Itoa(n)
		}
		h.names[i], owners[name] = name, i
	}
}

// newMonthlyCSV composes the full header before assigning collision names.
// Data rows continue to use the same column functions and positions.
func newMonthlyCSV(w io.Writer, table outTable, o *outCtx, names []string, leading ...func(int) []string) *fiaCSV {
	h := monthlyHeader{names: names}
	for _, cols := range leading {
		if cols != nil {
			h.names = append(h.names, cols(0)...)
		}
	}
	ctx := *o
	ctx.monthlyHeader = &h
	rows := joinCols(append(leading, featureCols(table, &ctx))...)
	h.disambiguate()
	return newFIACSV(w, func(n int) []string {
		if n == 0 {
			return h.names
		}
		if rows == nil {
			return nil
		}
		return rows(n)
	})
}

// joinCols is cols' columns, one after the other; nil ones are skipped, and
// with none it is nil.
func joinCols(cols ...func(int) []string) func(int) []string {
	var live []func(int) []string
	for _, c := range cols {
		if c != nil {
			live = append(live, c)
		}
	}
	switch len(live) {
	case 0:
		return nil
	case 1:
		return live[0]
	}
	return func(n int) []string {
		out := slices.Clip(live[0](n)) // a header may be a shared slice: never append into it
		for _, c := range live[1:] {
			out = append(out, c(n)...)
		}
		return out
	}
}

// perMonth are the columns names of an aggregate cash flow file: row reads
// group g's month t.
func perMonth(res projection.RunResult, months int, names []string, row func(g *projection.Aggregate, t int) []string) func(int) []string {
	keys := res.GroupKeys()
	return func(n int) []string {
		if n == 0 {
			return names
		}
		return row(res.Groups[keys[(n-1)/months]], (n-1)%months)
	}
}

// perGroup are the columns names of an aggregate summary file: row reads
// the group named group, g.
func perGroup(res projection.RunResult, names []string, row func(group string, g *projection.Aggregate) []string) func(int) []string {
	keys := res.GroupKeys()
	return func(n int) []string {
		if n == 0 {
			return names
		}
		k := keys[n-1]
		return row(k, res.Groups[k])
	}
}

// groupCols are the columns names of an aggregate summary file read by
// group name alone.
func groupCols(res projection.RunResult, names []string, row func(group string) []string) func(int) []string {
	return perGroup(res, names, func(group string, _ *projection.Aggregate) []string { return row(group) })
}

// anyGroup reports whether some group of res has a feature (has).
func anyGroup(res projection.RunResult, has func(*projection.Aggregate) bool) bool {
	for _, g := range res.Groups {
		if has(g) {
			return true
		}
	}
	return false
}

// aggMonthly are a feature's columns in aggregate_cashflows.csv, read from
// the feature's aggregate (pick) in month t: zeros for a group without the
// feature, nil when no group has it.
func aggMonthly[A any](res projection.RunResult, months int, pick func(*projection.Aggregate) *A, names []string, row func(*A, int) []string) func(int) []string {
	if !anyGroup(res, func(g *projection.Aggregate) bool { return pick(g) != nil }) {
		return nil
	}
	return perMonth(res, months, names, func(g *projection.Aggregate, t int) []string {
		a := pick(g)
		if a == nil {
			return zeros(len(names), ff6(0))
		}
		return row(a, t)
	})
}

// aggSummary are a feature's columns in aggregate_summary.csv, read from
// the feature's aggregate (pick): zeros for a group without the feature,
// nil when no group has it.
func aggSummary[A any](res projection.RunResult, pick func(*projection.Aggregate) *A, names []string, row func(*A) []string) func(int) []string {
	if !anyGroup(res, func(g *projection.Aggregate) bool { return pick(g) != nil }) {
		return nil
	}
	return perGroup(res, names, func(_ string, g *projection.Aggregate) []string {
		a := pick(g)
		if a == nil {
			return zeros(len(names), ff6(0))
		}
		return row(a)
	})
}

// detail are a feature's columns in a policy's monthly detail, read from
// its flows f in month t; nil when the policy has no such flows.
func detail[F any](f *F, names []string, row func(*F, int) []string) func(int) []string {
	if f == nil {
		return nil
	}
	return func(n int) []string {
		if n == 0 {
			return names
		}
		return row(f, n-1)
	}
}

// policyCols are columns names of the policy summary, read from the summary
// being written (*cur); nil when the line has none (on false).
func policyCols(on bool, cur **projection.Summary, names []string, row func(s *projection.Summary) []string) func(int) []string {
	if !on {
		return nil
	}
	return func(n int) []string {
		if n == 0 {
			return names
		}
		return row(*cur)
	}
}

// premiumColumns is policy_summary.csv's premium_scale_pattern column
// (level, scaled or scheduled: projection.ModelPoint.PremiumPatternName),
// for a line with modified premiums.
func premiumColumns(table outTable, o *outCtx) func(int) []string {
	if table != outPolicy {
		return nil
	}
	return policyCols(o.policy.prem, o.cur, []string{"premium_scale_pattern"}, func(s *projection.Summary) []string {
		return []string{s.ModelPoint.PremiumPatternName()}
	})
}

// zeros is n copies of zero.
func zeros(n int, zero string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = zero
	}
	return out
}

// formatAll formats values to the given decimals.
func formatAll(x []float64, decimals int) []string {
	out := make([]string, len(x))
	for i, v := range x {
		out[i] = fixed(v, decimals)
	}
	return out
}
