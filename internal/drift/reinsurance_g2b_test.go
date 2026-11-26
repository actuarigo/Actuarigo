package drift

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// SPEC_G2b (n-reins-01): on a pv_cash_flows line the reserve a coinsurance
// treaty cedes a share of is the PV of the flows it cedes (benefits less
// premiums net of the allowance), whether or not the basis has a
// policy_loans block. The golden whole life run (pv_cash_flows at 5%, the
// statements' NIER 5%) shows gross pre-tax income 0 every month; with a 50%
// coinsurance and no allowance the reinsurer pays no expense, so the
// cedant's net pre-tax income stays 0 and its horizon surplus the gross
// line's. Before the fix the line without policy_loans took 0.5 × the gross
// reserve, expenses included, and lost 0.5 × (expenses + commissions) every
// month (horizon surplus −353,476.70), while the same line with an unused
// policy_loans block took the PV of the ceded flows (0.00).
func TestCoinsuranceCreditPVCashFlowsG2b(t *testing.T) {
	const treaty = "format_version: 2\ntreaties:\n  - name: coins_wl_50\n    form: coinsurance\n    quota_share: 0.50\n" +
		"    allowance_pct_of_premium_by_policy_year: [0.0]\n"
	const loans = "format_version: 2\nextends: wl.yaml\nbasis_name: g2b_wl_loans\npolicy_loans:\n  charged_rate: 0.06\n"
	wl := goldenRuns[3]
	if wl.name != "wl" {
		t.Fatalf("golden run 3 is %s", wl.name)
	}
	outs := map[string]string{}
	for _, c := range []struct {
		name        string
		coins, loan bool
	}{{"gross", false, false}, {"coins", true, false}, {"gross_loans", false, true}, {"coins_loans", true, true}} {
		v := newVariant(t)
		v.write(t, "g2b_re_wl.yaml", treaty)
		v.write(t, "g2b_wl_loans.yaml", loans)
		p := v.read(t, wl.projection)
		if c.loan {
			p = strings.Replace(p, "    assumptions: wl.yaml", "    assumptions: g2b_wl_loans.yaml", 1)
		}
		if c.coins {
			p = strings.Replace(p, "    inforce: modelpoints_wl.csv", "    inforce: modelpoints_wl.csv\n    reinsurance: g2b_re_wl.yaml", 1)
		}
		v.write(t, wl.projection, p)
		outs[c.name] = v.run(t, wl, nil)
	}
	// The ALL rows of a column of a file, by month.
	column := func(run, file, col string) []float64 {
		rows := readCSVFile(t, filepath.Join(outs[run], file))
		g, k := -1, -1
		for i, h := range rows[0] {
			switch h {
			case "group":
				g = i
			case col:
				k = i
			}
		}
		if g < 0 || k < 0 {
			t.Fatalf("%s: no group or %s in %v", file, col, rows[0])
		}
		var out []float64
		for _, r := range rows[1:] {
			if r[g] != "ALL" {
				continue
			}
			x, err := strconv.ParseFloat(r[k], 64)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, x)
		}
		return out
	}
	for _, pair := range [][2]string{{"gross", "coins"}, {"gross_loans", "coins_loans"}} {
		g, n := column(pair[0], "income_statement_monthly.csv", "pretax_income"), column(pair[1], "income_statement_monthly.csv", "pretax_income")
		if len(g) != len(n) || len(g) == 0 {
			t.Fatalf("%s: %d and %d months", pair[1], len(g), len(n))
		}
		for m := range g {
			if math.Abs(n[m]-g[m]) > 0.01 {
				t.Errorf("%s month %d: pre-tax income %.2f, gross %.2f", pair[1], m+1, n[m], g[m])
				break
			}
		}
		gs, ns := column(pair[0], "balance_sheet_monthly.csv", "capital_and_surplus"), column(pair[1], "balance_sheet_monthly.csv", "capital_and_surplus")
		if d := ns[len(ns)-1] - gs[len(gs)-1]; math.Abs(d) > 0.01 {
			t.Errorf("%s: horizon surplus %.2f, gross %.2f", pair[1], ns[len(ns)-1], gs[len(gs)-1])
		}
	}
	// With and without the unused policy_loans block, the net outputs are
	// the same: the treaty's file byte for byte, and every column of the
	// statements the line without loans writes (the loan line adds its
	// policy loan columns, all zero).
	a, err := os.ReadFile(filepath.Join(outs["coins"], "wl", "reinsurance_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(outs["coins_loans"], "wl", "reinsurance_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Errorf("reinsurance_cashflows.csv differs with and without an unused policy_loans block:\n%s", fileDiff("reinsurance_cashflows.csv", a, b, comparison{}))
	}
	for _, f := range []string{"income_statement_monthly.csv", "balance_sheet_monthly.csv"} {
		x, y := readCSVFile(t, filepath.Join(outs["coins"], f)), readCSVFile(t, filepath.Join(outs["coins_loans"], f))
		if len(x) != len(y) {
			t.Fatalf("%s: %d and %d rows", f, len(x), len(y))
		}
		at := map[string]int{}
		for j, h := range y[0] {
			at[h] = j
		}
		for i, h := range x[0] {
			j, ok := at[h]
			if !ok {
				t.Errorf("%s: no column %s with policy_loans", f, h)
				continue
			}
			for r := 1; r < len(x); r++ {
				if x[r][i] != y[r][j] {
					t.Errorf("%s row %d %s: %s without policy_loans, %s with", f, r, h, x[r][i], y[r][j])
					break
				}
			}
		}
	}
}
