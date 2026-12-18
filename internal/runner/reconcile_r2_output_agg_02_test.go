//go:build audit

package runner

import (
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// output-agg-02: a ledger with a total row named ALL. The line's
// reconciliation leaves the row out of its ALL ledger sum (it is neither a
// projection group nor "group not in projection"); the company's row for the
// same line adds every ledger row, ALL included, so it counts the book twice
// and disagrees with the line's own ALL row.
func TestAuditLedgerTotalRowCountedTwiceInCompany(t *testing.T) {
	res := handResult() // groups A and B, opening reserves 200 and 50
	res.Groups["A"].Policies, res.Groups["B"].Policies = 10, 4
	res.Groups[projection.TotalGroup].Policies = 14
	led := ledgerOf(t, "group,policies,reserve\nA,10,200\nB,4,50\nALL,14,250\n")
	info := &lineInfo{ledger: led, unanchored: openingReserves(res),
		face: map[string]float64{"A": 1, "B": 1, projection.TotalGroup: 2}}
	line := lineReconciliation(res, info)
	lineAll := line[len(line)-1]
	company := projection.RunResult{Groups: map[string]*projection.Aggregate{
		"book": res.Groups[projection.TotalGroup], projection.TotalGroup: res.Groups[projection.TotalGroup]}}
	rows := companyReconciliation(company, []projection.Line{{Name: "book"}}, map[string]*lineInfo{"book": info})
	t.Logf("line ALL: policies ledger %v, reserve ledger %v", *lineAll.ledger[ledgerPolicies], *lineAll.ledger[ledgerReserve])
	t.Logf("company book: policies ledger %v, reserve ledger %v", *rows[0].ledger[ledgerPolicies], *rows[0].ledger[ledgerReserve])
	if *rows[0].ledger[ledgerReserve] != *lineAll.ledger[ledgerReserve] || *rows[0].ledger[ledgerPolicies] != *lineAll.ledger[ledgerPolicies] {
		t.Errorf("company row for the line (ledger reserve %v, policies %v) differs from the line's ALL row (%v, %v)",
			*rows[0].ledger[ledgerReserve], *rows[0].ledger[ledgerPolicies], *lineAll.ledger[ledgerReserve], *lineAll.ledger[ledgerPolicies])
	}
}

// output-agg-03: two lines with ledgers, one with a reserve column, one
// without. The company file has reserve diff columns (one ledger has the
// measure); the company ALL row sums both lines' projected reserves but
// only the first line's ledger reserve, so its reserve_diff is the second
// line's whole projected reserve.
func TestAuditCompanyAllDiffMixesLinesWithoutMeasure(t *testing.T) {
	mk := func(reserve float64) (*projection.Aggregate, map[string]float64) {
		g := projection.NewAggregate(3)
		g.OpeningReserve, g.Policies = reserve, 10
		return g, map[string]float64{projection.TotalGroup: reserve}
	}
	ga, ua := mk(1000)
	gb, ub := mk(500)
	ia := &lineInfo{ledger: ledgerOf(t, "group,policies,reserve\nP,10,1000\n"), unanchored: ua, face: map[string]float64{projection.TotalGroup: 0}}
	ib := &lineInfo{ledger: ledgerOf(t, "group,policies\nQ,10\n"), unanchored: ub, face: map[string]float64{projection.TotalGroup: 0}}
	all := projection.NewAggregate(3)
	all.Merge(ga)
	all.Merge(gb)
	company := projection.RunResult{Groups: map[string]*projection.Aggregate{"a": ga, "b": gb, projection.TotalGroup: all}}
	rows := companyReconciliation(company, []projection.Line{{Name: "a"}, {Name: "b"}}, map[string]*lineInfo{"a": ia, "b": ib})
	tot := rows[len(rows)-1]
	diff := *tot.projected[ledgerReserve] - *tot.ledger[ledgerReserve]
	t.Logf("company ALL reserve projected %v, ledger %v, diff %v", *tot.projected[ledgerReserve], *tot.ledger[ledgerReserve], diff)
	if diff != 0 {
		t.Errorf("company ALL reserve_diff = %v though every ledger that books a reserve agrees with the projection (line b has no reserve column)", diff)
	}
}

// output-agg-04: two lines with ledgers, one anchored (opening reserve
// 200 scaled to 240), one not (opening reserve 100). The company's opening
// reserve is 340; the company reconciliation's ALL reserve_anchored is
// only the anchored line's 240. A line's own ALL row counts its unscaled
// groups at their own reserve (TestLineReconciliation: 240 + 50 = 290).
func TestAuditCompanyAllAnchoredOmitsUnanchoredLines(t *testing.T) {
	ga := projection.NewAggregate(3)
	ga.OpeningReserve = 240 // anchored from 200
	gb := projection.NewAggregate(3)
	gb.OpeningReserve = 100
	ia := &lineInfo{anchored: true, ledger: ledgerOf(t, "group,reserve\nP,240\n"), unanchored: map[string]float64{projection.TotalGroup: 200}, face: map[string]float64{}}
	ib := &lineInfo{ledger: ledgerOf(t, "group,reserve\nQ,100\n"), unanchored: map[string]float64{projection.TotalGroup: 100}, face: map[string]float64{}}
	all := projection.NewAggregate(3)
	all.Merge(ga)
	all.Merge(gb)
	company := projection.RunResult{Groups: map[string]*projection.Aggregate{"a": ga, "b": gb, projection.TotalGroup: all}}
	rows := companyReconciliation(company, []projection.Line{{Name: "a"}, {Name: "b"}}, map[string]*lineInfo{"a": ia, "b": ib})
	tot := rows[len(rows)-1]
	t.Logf("company ALL reserve_anchored %v; company opening reserve %v", *tot.anchored, all.OpeningReserve)
	if *tot.anchored != all.OpeningReserve {
		t.Errorf("company ALL reserve_anchored = %v, want the company's opening reserve %v", *tot.anchored, all.OpeningReserve)
	}
}
