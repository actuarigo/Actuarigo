package aoc

import (
	"context"
	"encoding/csv"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// A small finite SBA control; independent product-level numerical coverage is
// TestEBSAnalysisOfChangeProductOracle in ebs_product_oracle_test.go.
func primitiveEBSInputs(t *testing.T) (*period.Folder, period.Model, string, string) {
	_, model, dir := ebsChain(t, false)
	write(t, model.Projection, `valuation_date: 2026-01-31
horizon_years: 1
time_step: monthly
cash_flow_timing: 0.5
valuations: [{name: ebs, file: reporting/setup.yaml}]
structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}
lines_of_business:
  - {name: term, product: term, inforce: inforce/term.csv, inforce_layout: inforce/layout.yaml, assumptions: term.yaml, reserve_method: pv_cash_flows}
asset_portfolios:
  - {name: fw_7, assumptions: assets/assumptions.yaml, classes: [{name: fw_7, file: assets/holdings.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}]}
asset_strategies:
  - {name: synthetic_strategy, file: assets/strategy.yaml}
`)
	write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: account, entity: reinsurer_a, fungibility: standalone, segment: fw_7, strategy: synthetic_strategy, lines: [term]}\n")
	write(t, filepath.Join(dir, "term.yaml"), `format_version: 2
basis_name: primitive_oracle
discount_rate: 0
lapse: {rates_by_policy_year: [0]}
paid_up_lapse: {rates_by_policy_year: []}
rpu_election: 0
expenses:
  items:
    - {name: Maintenance per policy, charged_on: per_policy, rate: 0}
commissions: {items: []}
mortality:
  table: ../../../tables/USA_Mortality/2015_preneed_basic_alb.csv
  scalar: 0
  improvement: {rate: 0, type: generational, base_year: 2015}
`)
	// Retain the shipped explicit layout, setting every mapped input below.
	p := filepath.Join(dir, "inforce/term.csv")
	rows, err := csv.NewReader(strings.NewReader(ebsRead(t, p))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	row := make([]string, len(rows[0]))
	vals := map[string]string{"id": "ONE", "plan_code": "T2", "sex": "M", "issue_age": "30", "issue_date": "2025-07-01", "face": "1", "face_growth": "0", "policy_count": "1", "premium_mode": "annual", "pay_years": "2", "modal_premium": "100", "rop": "N", "graded": "N", "coverage_years": "2", "uw_class": "standard", "smoker": "nonsmoker", "cohort": "oracle"}
	for i, name := range rows[0] {
		row[i] = vals[name]
	}
	var body strings.Builder
	cw := csv.NewWriter(&body)
	if err := cw.WriteAll([][]string{rows[0], row}); err != nil {
		t.Fatal(err)
	}
	write(t, p, body.String())
	write(t, filepath.Join(dir, "assets/holdings.csv"), "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,sba_category\nzero,fixed,90,90,90,0,1,2027-01-31,,,A,0,acceptable\n")
	write(t, filepath.Join(dir, "assets/spreads.csv"), "rating,years_to_maturity,value\nA,1,0\nA,5,0\nA,10,0\nA,30,0\n")
	write(t, filepath.Join(dir, "assets/strategy.yaml"), `format_version: 3
kind: invest_new_money
weights: {one: 1}
shortfall: sell_pro_rata
min_trade: 0.000001
templates: [{name: one, term_years: 1, frequency: 1, rating: A}]
spreads: {table: spreads.csv}
cash: {rate: 0, borrowing_rate: 0, minimum_pct: 0}
`)
	write(t, filepath.Join(dir, "reporting/setup.yaml"), `format_version: 1
basis: ebs
horizon_years: 1
closes: periods
financials: ../financials.yaml
settings:
  bel_method: standard
  sa_curve: flat
  sba_curve: flat
  coc_rate: 0.06
  rm_curve: flat
at_close:
  2026-01-31: {ecr: {entities: {reinsurer_a: 20}}}
`)
	market := filepath.Join(dir, "reporting/market.yaml")
	write(t, market, "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: flat, source: synthetic primitive oracle, values: {1m: 0, 1y: 0, 2y: 0}}\n")
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := period.Open(setup, model.Projection, period.Options{Version: "oracle", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	return folder, model, dir, market
}

// This separate finite, non-coupled account exercises positive SBA+LapC deficits
// through the complete ladder. It has no modco/backward reserve or asset-earned
// dependence. The separate product oracle supplies the independent numerical
// check; this test does not freeze a solver's first answer as truth.
func TestEBSFiniteSBALapseDeficitLadder(t *testing.T) {
	_, model, dir, market := primitiveEBSInputs(t)
	write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "horizon_years: 1", "horizon_years: 2", 1))
	// The valuation's own horizon (EB2a §2).
	horizonFile := filepath.Join(dir, "reporting/setup.yaml")
	write(t, horizonFile, strings.Replace(ebsRead(t, horizonFile), "horizon_years: 1", "horizon_years: 2", 1))
	assumptions := filepath.Join(dir, "term.yaml")
	raw := ebsRead(t, assumptions)
	raw = strings.Replace(raw, "rates_by_policy_year: [0]", "rates_by_policy_year: [0.1]", 1)
	raw = strings.Replace(raw, "charged_on: per_policy, rate: 0}", "charged_on: per_policy, rate: 120}", 1)
	write(t, assumptions, raw)
	setupPath := filepath.Join(dir, "reporting/setup.yaml")
	// The account's BEL is about 100, below the plan's default solve
	// tolerance of 1,000, which may place the required assets anywhere up to
	// 1,000 above what is needed (and the lapse-stressed BEL alike, so LapC
	// can read 0); the account is solved to the cent instead (0 or less).
	raw = strings.Replace(ebsRead(t, setupPath), "bel_method: standard", "bel_method: sba\n  solve_tolerance: 0\n  sba_asset_rules: sba_asset_rules.yaml\n  lapse_sigma: 0.1\n  lapse_shock_up: 0.25\n  lapse_shock_down: 0.2", 1)
	write(t, setupPath, raw)
	holdings := filepath.Join(dir, "assets/holdings.csv")
	write(t, holdings, strings.Replace(ebsRead(t, holdings), "90,90,90", "60,60,60", 1))
	write(t, filepath.Join(dir, "reporting/sba_asset_rules.yaml"), `# Explicit synthetic finite-account inputs, not regulatory assumptions.
format_version: 1
asset_overlay: finite_account
replace:
  defaults: {method: par_decrement, rate: 0, by_rating: {A: 0}}
  strategy: {kind: invest_new_money, weights: {one: 1}, shortfall: sell_pro_rata, min_trade: 0.000001}
  spreads: {table: ../assets/spreads.csv, long_term_table: ../assets/spreads.csv, grade_months: 1}
  transaction_costs_bps: 0
cash: {rate: 0, minimum_pct: 0.01}
forbid: [borrowing]
`)
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := period.Open(setup, model.Projection, period.Options{Version: "finite_sba", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	prior, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	opening, err := prior.Run(context.Background())
	if err != nil || len(opening.Open) > 0 || len(opening.Failed) > 0 {
		t.Fatalf("finite opening %+v %v", opening, err)
	}
	bel := ebsResult(t, opening.Report, "ebs/bel/block=account")
	lapc := ebsResult(t, opening.Report, "ebs/lapc/block=account")
	deficit := ebsResult(t, opening.Report, "ebs/standalone_deficits/entity=reinsurer_a")
	if len(bel.Scalars) != 1 || len(lapc.Scalars) != 1 || lapc.Scalars[0].Value <= 0 || len(deficit.Scalars) != 1 || deficit.Held["account"] != 60 {
		t.Fatalf("positive finite SBA/LapC/actual60 absent: BEL%+v LapC%+v deficit%+v", bel, lapc, deficit)
	}
	want := math.Max(bel.Scalars[0].Value+lapc.Scalars[0].Value-60, 0)
	if want <= 0 || deficit.Scalars[0].Value != want {
		t.Fatalf("finite deficit=%g != BEL+LapC-held60=%g", deficit.Scalars[0].Value, want)
	}
	if err := prior.Sign("finite account"); err != nil {
		t.Fatal(err)
	}
	write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "2026-01-31", "2026-04-30", 1))
	write(t, market, strings.Replace(ebsRead(t, market), "2026-01-31", "2026-04-30", 1))
	write(t, holdings, strings.Replace(ebsRead(t, holdings), "60,60,60", "65,65,65", 1))
	write(t, assumptions, strings.Replace(ebsRead(t, assumptions), "charged_on: per_policy, rate: 120}", "charged_on: per_policy, rate: 132}", 1))
	current, err := folder.New(model, "2026-04-30", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	closing, err := current.Run(context.Background())
	if err != nil || len(closing.Open) > 0 || len(closing.Failed) > 0 {
		t.Fatalf("finite closing %+v %v", closing, err)
	}
	graph, err := current.ReadDisplayGraph(period.ReadbackOptions{})
	if err != nil || graph == nil || len(graph.Ladders) != 1 {
		t.Fatalf("finite ladder %v %v", graph, err)
	}
	ladder := canonicalOrder(true) // EBS values the economic change in two steps (CL1c)
	levels := map[string]float64{}
	for _, rung := range graph.Ladders[0].Rungs {
		for _, v := range rung.Levels {
			if v.Step == "standalone_deficits" && v.Block == "account" {
				if v.Value == nil {
					t.Fatalf("finite deficit missing %s", rung.Row)
				}
				levels[rung.Row] = *v.Value
			}
		}
	}
	for _, rung := range ladder {
		if _, ok := levels[rung.Name]; !ok {
			t.Fatalf("finite deficit missing rung %s", rung.Name)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(ebsRead(t, filepath.Join(current.Dir, period.MovementsFile)))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var moves []move
	for _, row := range rows[1:] {
		if row[4] != "standalone_deficits" || row[2] != "account" {
			continue
		}
		got, err := strconv.ParseFloat(row[7], 64)
		if err != nil {
			t.Fatal(err)
		}
		want := levels[row[5]]
		if row[5] != Opening && row[5] != Closing {
			for i, r := range ladder {
				if r.Name == row[5] {
					want = levels[r.Name] - levels[ladder[i-1].Name]
					moves = append(moves, move{value: got, terms: []float64{levels[r.Name], -levels[ladder[i-1].Name]}, from: i - 1, to: i})
				}
			}
		}
		if got != want {
			t.Fatalf("finite actual deficit movement %s=%g want exact%g", row[5], got, want)
		}
		seen[row[5]] = true
	}
	for _, rung := range ladder {
		if !seen[rung.Name] {
			t.Fatalf("finite movement missing %s", rung.Name)
		}
	}
	if len(moves) != len(ladder)-2 || residual(levels[Opening], moves, levels[Closing]) != 0 {
		t.Fatalf("finite standalone deficit accounting is not exact: moves=%d residual=%g", len(moves), residual(levels[Opening], moves, levels[Closing]))
	}
	if err := current.Sign("finite account"); err != nil {
		t.Fatal(err)
	}
	verified, err := folder.Verify(context.Background(), "2026-04-30")
	if err != nil || len(verified.Differ) > 0 {
		t.Fatalf("finite Verify %+v %v", verified, err)
	}
}
