package runner

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// reconRows reads an opening_reconciliation.csv as maps by its first column.
func reconRows(t *testing.T, path string) ([]string, map[string]map[string]string) {
	t.Helper()
	rows := readCSV(t, path)
	out := map[string]map[string]string{}
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, h := range rows[0] {
			m[h] = r[i]
		}
		out[r[0]] = m
	}
	return rows[0], out
}

// Every arithmetic column, on hand-made aggregates: groups A (anchored),
// B (in the projection, not the ledger: left unscaled) and C (in the
// ledger only), and ALL.
func TestLineReconciliation(t *testing.T) {
	res := handResult()
	res.Groups["A"].Policies, res.Groups["B"].Policies = 10, 4
	res.Groups[projection.TotalGroup].Policies = 14
	led := ledgerOf(t, "group,policies,reserve,cash_value\nA,11,240,2.5\nC,2,30,\n")
	info := &lineInfo{ledger: led, unanchored: openingReserves(res), face: map[string]float64{"A": 1000, "B": 400, projection.TotalGroup: 1400}}
	factors, err := anchorReserves(&res, led, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	info.anchored, info.factors = true, factors
	path := filepath.Join(t.TempDir(), "r.csv")
	if err := writeReconciliation(path, "group", lineReconciliation(res, info), led.Has); err != nil {
		t.Fatal(err)
	}
	head, rows := reconRows(t, path)
	if !slices.Equal(head, []string{"group", "policies_projected", "policies_ledger", "policies_diff", "policies_diff_pct",
		"face_projected", "face_ledger", "reserve_projected", "reserve_ledger", "reserve_diff", "reserve_diff_pct", "reserve_factor", "reserve_anchored",
		"cash_value_projected", "cash_value_ledger", "cash_value_diff", "cash_value_diff_pct", "note"}) {
		t.Fatalf("header %v (the ledger has no face, so face has no diff columns)", head)
	}
	if order := []string{readCSV(t, path)[1][0], readCSV(t, path)[2][0], readCSV(t, path)[3][0], readCSV(t, path)[4][0]}; !slices.Equal(order, []string{"A", "B", "C", "ALL"}) {
		t.Fatalf("rows %v, want the projection's groups, the ledger's others, then ALL", order)
	}
	for _, c := range []struct{ group, col, want string }{
		{"A", "policies_projected", "10.000000"}, {"A", "policies_ledger", "11.000000"}, {"A", "policies_diff", "-1.000000"}, {"A", "policies_diff_pct", "-0.09090909"},
		{"A", "face_projected", "1000.000000"}, {"A", "face_ledger", ""},
		{"A", "reserve_projected", "200.000000"}, {"A", "reserve_ledger", "240.000000"}, {"A", "reserve_diff", "-40.000000"}, {"A", "reserve_diff_pct", "-0.16666667"},
		{"A", "reserve_factor", "1.2"}, {"A", "reserve_anchored", "240.000000"},
		{"A", "cash_value_projected", "3.000000"}, {"A", "cash_value_ledger", "2.500000"}, {"A", "cash_value_diff", "0.500000"}, {"A", "cash_value_diff_pct", "0.20000000"},
		{"A", "note", ""},
		// B: not in the ledger, so its ledger columns and diffs are blank and it is unscaled.
		{"B", "policies_ledger", ""}, {"B", "policies_diff", ""}, {"B", "reserve_projected", "50.000000"}, {"B", "reserve_factor", ""},
		{"B", "reserve_anchored", "50.000000"}, {"B", "note", "group not in ledger; reserve not anchored"},
		// C: in the ledger only, so its projected columns are blank.
		{"C", "policies_projected", ""}, {"C", "policies_ledger", "2.000000"}, {"C", "reserve_ledger", "30.000000"}, {"C", "reserve_anchored", ""},
		{"C", "cash_value_ledger", ""}, {"C", "note", "group not in projection"},
		// ALL: the projection's total and the sum of the ledger's rows.
		{"ALL", "policies_projected", "14.000000"}, {"ALL", "policies_ledger", "13.000000"}, {"ALL", "policies_diff", "1.000000"},
		{"ALL", "face_projected", "1400.000000"}, {"ALL", "reserve_projected", "250.000000"}, {"ALL", "reserve_ledger", "270.000000"},
		{"ALL", "reserve_diff_pct", strconv.FormatFloat(-20.0/270, 'f', 8, 64)}, {"ALL", "reserve_factor", ""}, {"ALL", "reserve_anchored", "290.000000"},
		{"ALL", "cash_value_projected", "6.000000"}, {"ALL", "cash_value_ledger", "2.500000"},
	} {
		if got := rows[c.group][c.col]; got != c.want {
			t.Errorf("%s %s = %q, want %q", c.group, c.col, got, c.want)
		}
	}
	// ALL is the sum of the groups, column by column.
	for _, col := range []string{"policies_projected", "policies_ledger", "face_projected", "reserve_projected", "reserve_ledger", "reserve_anchored", "cash_value_projected", "cash_value_ledger"} {
		sum := 0.0
		for _, g := range []string{"A", "B", "C"} {
			if v := rows[g][col]; v != "" {
				sum += num(t, v)
			}
		}
		if !near(num(t, rows["ALL"][col]), sum, 1e-12) {
			t.Errorf("ALL %s = %s, want the sum of the groups %v", col, rows["ALL"][col], sum)
		}
	}
}

// The preneed line with its ledger, anchored: the line's file and the
// company's, by line, which is the line's ALL row and the company ALL.
func TestRunReconciliation(t *testing.T) {
	o := Options{Projection: anchoredProjection(t, filepath.Join(td(t), "ledger_preneed.csv")), Reserves: "../../testdata/reserves/pv_anchored.yaml",
		Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml", Financials: "none", Out: t.TempDir(), Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	_, line := reconRows(t, filepath.Join(o.Out, "preneed", "opening_reconciliation.csv"))
	agg := summaryRows(t, filepath.Join(o.Out, "preneed", "aggregate_summary.csv"))
	for _, g := range []string{"A1", "MP3", "SP", "ALL"} {
		if line[g]["reserve_projected"] != agg[g]["opening_reserve_unanchored"] || line[g]["reserve_anchored"] != agg[g]["opening_reserve"] ||
			line[g]["cash_value_projected"] != agg[g]["opening_cash_value"] || line[g]["policies_projected"] != agg[g]["policies"] {
			t.Errorf("group %s: reconciliation %v, aggregates %v", g, line[g], agg[g])
		}
	}
	if line["MP5"]["face_projected"] != "8000.000000" || line["MP5"]["face_diff"] != "-50.000000" || line["Z9"]["note"] != "group not in projection" {
		t.Errorf("MP5 %v, Z9 %v", line["MP5"], line["Z9"])
	}
	head, company := reconRows(t, filepath.Join(o.Out, "opening_reconciliation.csv"))
	if head[0] != "line" || len(company) != 2 {
		t.Fatalf("company file: %v %v", head, company)
	}
	for _, k := range []string{"preneed", "ALL"} {
		for col, v := range line["ALL"] {
			if col != "group" && col != "line" && company[k][col] != v {
				t.Errorf("company %s %s = %q, want the line's ALL %q", k, col, company[k][col], v)
			}
		}
	}
}
