package aoc

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestExpectedRollsReinvestmentIDsAndCashOnlyPortfolios(t *testing.T) {
	t.Run("same template in two portfolios", func(t *testing.T) {
		f, model, dir := productOracleInputs(t)
		proj := ebsRead(t, model.Projection)
		proj = strings.Replace(proj, "lines_of_business:", "scenarios: {interest: assets/interest_scenarios.yaml, run: 1}\nlines_of_business:", 1)
		proj = strings.Replace(proj, "asset_portfolios:", "  - {name: spia2, product: spia, inforce: inforce/spia2.csv, inforce_layout: inforce/spia.yaml, assumptions: spia.yaml, reserve_method: pv_cash_flows}\nasset_portfolios:", 1)
		proj = strings.Replace(proj, "asset_strategies:", "  - {name: second_pool, assumptions: assets/assumptions.yaml, classes: [{name: second_pool, file: assets/second_pool.csv, layout: assets/layout.yaml}]}\nasset_strategies:", 1)
		write(t, model.Projection, proj)
		ann := ebsRead(t, filepath.Join(dir, "inforce/spia.csv"))
		write(t, filepath.Join(dir, "inforce/spia2.csv"), strings.ReplaceAll(ann, "LIFE", "OTHER"))
		path := filepath.Join(dir, "blocks.yaml")
		write(t, path, ebsRead(t, path)+"  - {name: account2, entity: reinsurer_a, fungibility: standalone, segment: second_pool, strategy: synthetic_strategy, lines: [spia2]}\n")
		path = filepath.Join(dir, "segments.yaml")
		write(t, path, ebsRead(t, path)+"  - {name: second_pool, entity: reinsurer_a, portfolios: [second_pool], opening_cash: 2000}\n")
		body := ebsRead(t, filepath.Join(dir, "assets/holdings.csv"))
		rows := strings.Split(strings.TrimSpace(body), "\n")
		write(t, filepath.Join(dir, "assets/second_pool.csv"), rows[0]+"\n"+strings.Replace(rows[2], "retained,", "other_bond,", 1)+"\n")
		write(t, filepath.Join(dir, "assets/strategy.yaml"), "format_version: 3\nkind: invest_new_money\nweights: {one: 1}\nshortfall: sell_pro_rata\nmin_trade: 0.000001\ntemplates: [{name: one, term_years: 1, frequency: 1, rating: A}]\nspreads: {table: spreads.csv}\ncash: {rate: 0, borrowing_rate: 0, minimum_pct: 0}\n")
		p := runExpectedSegmentClose(t, f, model, dir)
		got := expectedHoldings(t, f, p)
		purchaseID := func(file string) string {
			for _, row := range strings.Split(got[file], "\n") {
				id, _, _ := strings.Cut(row, ",")
				if strings.Contains(id, "one@1") {
					return id
				}
			}
			t.Fatalf("no month-one purchase in %s: %s", file, got[file])
			return ""
		}
		a, b := purchaseID("holdings.csv"), purchaseID("second_pool.csv")
		if a == b {
			t.Fatalf("both portfolios' month-one purchase has asset ID %s", a)
		}
	})
	t.Run("all held bonds mature", func(t *testing.T) {
		f, model, dir := productOracleInputs(t)
		path := filepath.Join(dir, "assets/holdings.csv")
		body := ebsRead(t, path)
		head, maturing, _ := strings.Cut(body, "\n")
		row, _, _ := strings.Cut(maturing, "\n")
		write(t, path, head+"\n"+row+"\n")
		p := runExpectedSegmentClose(t, f, model, dir, func() { write(t, path, body) })
		rolled := expectedHoldings(t, f, p)["holdings.csv"]
		if rolled == "" || strings.Contains(strings.TrimSpace(rolled), "\n") {
			t.Fatalf("matured bonds should leave a cash-only rolled portfolio, got %q", rolled)
		}
	})
}
