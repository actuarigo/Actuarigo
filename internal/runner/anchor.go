package runner

// Anchoring the reserves to the ledger. A line whose reserve basis sets
// anchor: ledger (pv_cash_flows only) has its aggregate reserve path
// scaled, per group, so the group's opening reserve equals the reserve the
// company books (the line's ledger):
//
//	factor(g)      = ledger reserve(g) ÷ projected opening reserve(g)
//	Reserves[t](g) × factor(g), OpeningReserve(g) × factor(g)
//	ALL            = the sum of the scaled groups
//
// It is a scale, never a shift, so the run-off shape is the projection's.
// On a line with reinsurance, what is a share of the reserve is scaled with
// it, per group by the same factor: the ceded reserves (and the coinsurance
// reserve credit) at the valuation date and each month-end, by treaty and
// in total, and the modco adjustment (linear in the ceded reserve) and its
// PV, so the net statements stay consistent with the anchored gross
// reserve.
// Policies are projected once: the per-policy reserves (policy_summary.csv,
// <id>_cashflows.csv) are not scaled; the aggregates, and everything built
// on them (statements, company totals), are. PVs, cash values and cash
// flows are not scaled.
//
// In a scenario or sensitivity run the factors are worked out once, on the
// base run (the first scenario run), and the same factors are applied in
// every scenario and sensitivity, so differences between them remain the
// projection's own.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// anchorReserves scales each group's reserve path and opening reserve in
// res by its factor and rebuilds ALL's as the sum of the groups. With base
// nil the factors are worked out from the ledger (a group the ledger lacks
// is an error, or left unscaled at a factor of 1 when unscaledOK);
// otherwise base's factors (the base run's) are applied. It returns the
// factors applied, by group.
//
// This is the only place outside projection/stream.go that writes an
// aggregate's reserve: anything else that is a share of the reserve (such
// as a ceded reserve) belongs here too.
func anchorReserves(res *projection.RunResult, ledger *Ledger, unscaledOK bool, base map[string]float64) (map[string]float64, error) {
	var groups []string
	for _, k := range res.GroupKeys() {
		if k != projection.TotalGroup {
			groups = append(groups, k)
		}
	}
	if t := res.Groups[projection.TotalGroup]; t.Recaptures || t.Inception {
		// The settlements are part reserve (scaled), part per policy (not).
		return nil, fmt.Errorf("anchoring: a treaty with a recapture settlement (a coinsurance recapture or a recapture fee) or an effective date is not yet supported with anchor: ledger")
	}
	factors := map[string]float64{}
	for _, k := range groups {
		if base != nil {
			f, ok := base[k]
			if !ok {
				return nil, fmt.Errorf("anchoring: group %q is not in the base run, which set the factors", k)
			}
			factors[k] = f
			continue
		}
		f, err := anchorFactor(k, res.Groups[k].OpeningReserve, ledger, unscaledOK)
		if err != nil {
			return nil, err
		}
		factors[k] = f
	}
	total := res.Groups[projection.TotalGroup]
	total.OpeningReserve = 0
	clear(total.Reserves)
	for _, k := range groups {
		g, f := res.Groups[k], factors[k]
		g.OpeningReserve *= f
		for t := range g.Reserves {
			g.Reserves[t] *= f
		}
		total.OpeningReserve += g.OpeningReserve
		for t := range g.Reserves {
			total.Reserves[t] += g.Reserves[t]
		}
	}
	if total.ByTreaty != nil {
		anchorCeded(res, groups, factors)
	}
	return factors, nil
}

// anchorCeded scales each group's ceded reserves, reserve credit and modco
// adjustment (in total and by treaty, its PV too) by the group's factor, and rebuilds
// ALL's as the sum of the groups.
func anchorCeded(res *projection.RunResult, groups []string, factors map[string]float64) {
	total := res.Groups[projection.TotalGroup]
	cols := func(a *projection.Aggregate) [][]float64 {
		return [][]float64{a.CededReserves, a.ReserveCredit, a.ModcoAdjustment}
	}
	treatyCols := func(ta *projection.TreatyAggregate) [][]float64 {
		return [][]float64{ta.ReserveBOM, ta.ReserveEOM, ta.ModcoAdjustment}
	}
	for _, c := range cols(total) {
		clear(c)
	}
	total.OpeningCededReserve, total.OpeningReserveCredit, total.PV.ModcoAdjustment = 0, 0, 0
	for _, ta := range total.ByTreaty {
		for _, c := range treatyCols(ta) {
			clear(c)
		}
		ta.OpeningCededReserve, ta.PV.ModcoAdjustment = 0, 0
	}
	for _, k := range groups {
		g, f := res.Groups[k], factors[k]
		for i, c := range cols(g) {
			for t := range c {
				c[t] *= f
				cols(total)[i][t] += c[t]
			}
		}
		g.OpeningCededReserve *= f
		g.OpeningReserveCredit *= f
		g.PV.ModcoAdjustment *= f
		total.OpeningCededReserve += g.OpeningCededReserve
		total.OpeningReserveCredit += g.OpeningReserveCredit
		total.PV.ModcoAdjustment += g.PV.ModcoAdjustment
		for _, ta := range g.ByTreaty {
			var tt *projection.TreatyAggregate
			for _, x := range total.ByTreaty {
				if x.Name == ta.Name {
					tt = x
				}
			}
			for i, c := range treatyCols(ta) {
				for t := range c {
					c[t] *= f
					treatyCols(tt)[i][t] += c[t]
				}
			}
			ta.OpeningCededReserve *= f
			tt.OpeningCededReserve += ta.OpeningCededReserve
			ta.PV.ModcoAdjustment *= f
			tt.PV.ModcoAdjustment += ta.PV.ModcoAdjustment
		}
	}
}

// anchorFactor is a group's factor: its ledger reserve over its projected
// opening reserve. A ledger of 0 on a projection of 0 is 1 (nothing to
// scale).
func anchorFactor(group string, projected float64, ledger *Ledger, unscaledOK bool) (float64, error) {
	booked, ok := ledger.Value(group, ledgerReserve)
	switch {
	case !ok && unscaledOK:
		return 1, nil
	case !ok:
		total := ""
		if group == projection.TotalLabel {
			total = fmt.Sprintf("; the ledger's row %q is the projection's total, not the plan coded %q: to anchor the plan, rename it with a values table in the in-force layout", projection.TotalLabel, projection.TotalLabel)
		}
		return 0, fmt.Errorf("anchoring: group %q is in the projection but has no reserve in the ledger %s (add it, or set anchor_missing_groups: unscaled to leave such groups unscaled)%s", group, ledger.Path, total)
	case booked == 0 && projected == 0:
		return 1, nil
	case projected <= 0:
		return 0, fmt.Errorf("anchoring: group %q has a projected opening reserve of %s, so it cannot be scaled to the ledger reserve %s", group, ff6(projected), ff6(booked))
	case booked < 0:
		return 0, fmt.Errorf("anchoring: group %q has a negative ledger reserve %s; scaling to it would turn the reserve path over", group, ff6(booked))
	}
	return booked / projected, nil
}

// lineInfo is what a line's projection reports beside its aggregates: its
// anchoring, ledger, load counts and face.
type lineInfo struct {
	anchored bool
	factors  map[string]float64 // by group, when anchored
	// unanchored is each group's opening reserve before anchoring, and
	// ALL's (the projection's own when not anchored).
	unanchored map[string]float64
	ledger     *Ledger // the line's ledger, or nil
	rejected   int     // in-force rows rejected (reject_rows)
	// rejectedReasons counts the rejected rows by reason, for the plan
	// compiler: each is a liability missing from the balance sheet (VB01_5a).
	rejectedReasons map[string]int
	// face is each group's face in force at the valuation date (face ×
	// policies over the records), and ALL's, for the reconciliation; nil
	// for a line without a ledger or load report.
	face map[string]float64
}

// openingReserves are each group's opening reserve, ALL's included.
func openingReserves(res projection.RunResult) map[string]float64 {
	out := map[string]float64{}
	for k, g := range res.Groups {
		out[k] = g.OpeningReserve
	}
	return out
}

// anchorColumns are aggregate_summary.csv's anchoring columns, written
// when some line in the run anchors: reserve_anchor is ledger when some of
// the row's reserve was scaled to a ledger; reserve_factor is the group's
// factor (on a line's own groups only); opening_reserve_unanchored is the
// opening reserve before scaling.
var anchorColumns = []string{"reserve_anchor", "reserve_factor", "opening_reserve_unanchored"}

// lineAnchorCells are the anchoring cells of a line's own aggregate
// summary row for a group.
func (li *lineInfo) lineAnchorCells(group string) []string {
	anchor, factor := "", ""
	if li.anchored {
		if group == projection.TotalGroup {
			anchor = "ledger"
		} else if li.ledger.HasGroup(group) {
			if _, ok := li.ledger.Value(group, ledgerReserve); ok {
				anchor, factor = "ledger", fmtFactor(li.factors[group])
			}
		}
	}
	return []string{anchor, factor, ff6(li.unanchored[group])}
}

// columns are the extra columns of a line's own aggregate summary (of
// res's groups): the anchoring columns when the line anchors, and
// rejected_records when it rejected rows; nil for neither.
func (li *lineInfo) columns(res projection.RunResult) func(int) []string {
	var anchor, rejected func(int) []string
	if li.anchored {
		anchor = groupCols(res, anchorColumns, li.lineAnchorCells)
	}
	if li.rejected > 0 {
		rejected = rejectedColumn(res, func(string) int { return li.rejected })
	}
	return joinCols(anchor, rejected)
}

// companyColumns are the extra columns of a company aggregate summary (of
// company's groups, by line): the anchoring columns when some line in the
// run anchors, and rejected_records when some line rejected rows.
func (sh shared) companyColumns(company projection.RunResult, lines []projection.Line, info map[string]*lineInfo) func(int) []string {
	names := make([]string, len(lines))
	for i, l := range lines {
		names[i] = l.Name
	}
	var anchor, rejected func(int) []string
	if sh.anchors {
		anchor = groupCols(company, anchorColumns, func(group string) []string { return companyAnchorCells(info, names, group) })
	}
	if count := rejectedByLine(info); count != nil {
		rejected = rejectedColumn(company, count)
	}
	return joinCols(anchor, rejected)
}

// companyAnchorCells are the anchoring cells of a company summary row: a
// line's total, or ALL (the sum over the lines).
func companyAnchorCells(info map[string]*lineInfo, lines []string, group string) []string {
	if group != projection.TotalGroup {
		lines = []string{group}
	}
	anchor, sum := "", 0.0
	for _, l := range lines {
		li := info[l]
		if li == nil {
			continue
		}
		if li.anchored {
			anchor = "ledger"
		}
		sum += li.unanchored[projection.TotalGroup]
	}
	return []string{anchor, "", ff6(sum)}
}

// factorList writes the factors for the run log, by group.
func factorList(factors map[string]float64) string {
	keys := make([]string, 0, len(factors))
	for k := range factors {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + " " + fmtFactor(factors[k])
	}
	return strings.Join(parts, ", ")
}

func fmtFactor(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) } // exact: it round-trips
