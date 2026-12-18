package aoc

import (
	"context"
	"encoding/csv"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// Contractual oracle, independent of any engine output: finite single-life
// monthly annuities pay to lives at the start of each month, with annual q=.02,
// no guarantee/refund/COLA, and maintenance charged to the same starting lives.
// End-of-month reporting discount is preserved (it does not use the projection's
// cash_flow_timing). Each policy's count, payment, remaining term and expense
// below are primitive test inputs. No first-run engine values are regenerated.
type oracleAnnuity struct {
	count, payment float64
	months         int
}

func oracleAnnuityFlows(policies []oracleAnnuity, expense float64) []float64 {
	n := 0
	for _, p := range policies {
		n = max(n, p.months)
	}
	flows := make([]float64, n)
	for _, p := range policies {
		for m := 0; m < p.months; m++ {
			flows[m] += p.count * math.Pow(.98, float64(m)/12) * (p.payment + expense/12)
		}
	}
	return flows
}
func oracleAnnuityPV(flows []float64, elapsed int, rate float64) float64 {
	v := 0.
	for m := elapsed; m < len(flows); m++ {
		v += flows[m] / math.Pow(1+rate, float64(m+1-elapsed)/12)
	}
	return v
}
func oracleAnnuityLevels(policies []oracleAnnuity, expense, rate, held float64) map[string]float64 {
	flows := oracleAnnuityFlows(policies, expense)
	bel := oracleAnnuityPV(flows, 0, rate)
	rm := 0.
	// Para 36(4): capital at each annual start is charged once, discounted to
	// the next year end, a final partial year counted as a full year.
	for m := 0; m < len(flows); m += 12 {
		next := m + 12
		capital := 100 * math.Max(oracleAnnuityPV(flows, m, rate), 0) / bel
		rm += .06 * capital / math.Pow(1+rate, float64(next)/12)
	}
	return map[string]float64{"bel": bel, "bel_entity": bel, "rm_entity": rm, "tp_entity": bel + rm, "standalone_deficits": math.Max(bel-held, 0)}
}
func oracleNear(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
		t.Errorf("%s got %.15g want independent %.15g", label, got, want)
	}
}

func productOracleInputs(t *testing.T) (*period.Folder, period.Model, string) {
	t.Helper()
	_, model, dir := ebsChain(t, false)
	write(t, model.Projection, `valuation_date: 2026-01-31
horizon_years: 2
time_step: monthly
cash_flow_timing: 0.5
valuations: [{name: ebs, file: reporting/setup.yaml}]
structure: {entities: entities.yaml, blocks: blocks.yaml, segments: segments.yaml}
lines_of_business:
  - {name: spia, product: spia, inforce: inforce/spia.csv, inforce_layout: inforce/spia.yaml, assumptions: spia.yaml, reserve_method: pv_cash_flows}
asset_portfolios:
  - {name: fw_7, assumptions: assets/assumptions.yaml, classes: [{name: fw_7, file: assets/holdings.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}]}
asset_strategies:
  - {name: synthetic_strategy, file: assets/strategy.yaml}
`)
	write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: account, entity: reinsurer_a, fungibility: standalone, segment: fw_7, strategy: synthetic_strategy, lines: [spia]}\n")
	write(t, filepath.Join(dir, "segments.yaml"), "format_version: 1\nsegments:\n  - {name: fw_7, entity: reinsurer_a, portfolios: [fw_7], opening_cash: 2000}\n")
	assumptions := ebsRead(t, filepath.Join(dir, "spia.yaml"))
	assumptions = strings.Replace(assumptions, "expenses:\n  items: []\n", "expenses:\n  items:\n    - {name: Maintenance per policy, charged_on: per_policy, rate: 12}\n", 1)
	assumptions = strings.Replace(assumptions, "../../../tables/USA_Mortality/2015_preneed_basic_alb.csv", "oracle_mortality.csv", 1)
	write(t, filepath.Join(dir, "spia.yaml"), assumptions)
	var mortality strings.Builder
	mortality.WriteString("# actuarigo table: 1\n# past last column: continue_by_attained_age\nsex,issue_age,policy_year,rate\n")
	for age := 60; age <= 70; age++ {
		for year := 1; year <= 4; year++ {
			fmt.Fprintf(&mortality, "M,%d,%d,0.02\n", age, year)
		}
	}
	write(t, filepath.Join(dir, "oracle_mortality.csv"), mortality.String())
	writeOracleAnnuities(t, dir, false)
	write(t, filepath.Join(dir, "assets/holdings.csv"), "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,sba_category\nmaturing,fixed,1000,1000,1000,0,1,2026-02-28,,,A,0,acceptable\nretained,fixed,250,250,250,0,1,2030-01-31,,,A,0,acceptable\n")
	write(t, filepath.Join(dir, "assets/strategy.yaml"), `format_version: 3
kind: none
cash: {rate: 0, borrowing_rate: 0, minimum_pct: 0}
`)
	write(t, filepath.Join(dir, "reporting/setup.yaml"), `format_version: 1
basis: ebs
horizon_years: 2
closes: periods
financials: ../financials.yaml
settings:
  bel_method: standard
  sa_curve: flat
  sba_curve: flat
  coc_rate: 0.06
  rm_curve: flat
at_close:
  2026-01-31: {ecr: {entities: {reinsurer_a: 100}}}
`)
	writeOracleMarket(t, dir, "2026-01-31", .03)
	set, e := projection.LoadSettings(model.Projection)
	if e != nil {
		t.Fatal(e)
	}
	setup, e := period.LoadValuation(set, "")
	if e != nil {
		t.Fatal(e)
	}
	f, e := period.Open(setup, model.Projection, period.Options{Version: "product_oracle", Workers: 1, Ladder: Runner{}})
	if e != nil {
		t.Fatal(e)
	}
	return f, model, dir
}
func writeOracleMarket(t *testing.T, dir, date string, rate float64) {
	t.Helper()
	write(t, filepath.Join(dir, "reporting/market.yaml"), fmt.Sprintf("format_version: 1\nvaluation_date: %s\ncurves:\n  - {name: flat, source: synthetic contractual oracle, values: {1m: %g, 1y: %g, 2y: %g, 3y: %g}}\n", date, rate, rate, rate, rate))
}
func writeOracleAnnuities(t *testing.T, dir string, april bool) {
	t.Helper()
	path := filepath.Join(dir, "inforce/spia.csv")
	rows, e := csv.NewReader(strings.NewReader(ebsRead(t, path))).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	header := rows[0]
	body := [][]string{header}
	inputs := []map[string]string{
		{"id": "LIFE65", "issue_age": "65", "issue_date": "2025-01-01", "policy_count": "2", "annuity_payment": "75", "temporary_years": "3"},
		{"id": "LIFE70", "issue_age": "70", "issue_date": "2025-07-01", "policy_count": "3", "annuity_payment": "40", "temporary_years": "2"},
	}
	if april {
		inputs[0]["policy_count"] = "1.9"
		inputs[1]["policy_count"] = "2.95"
		inputs = append(inputs, map[string]string{"id": "NEW60", "issue_age": "60", "issue_date": "2026-02-01", "policy_count": "1", "annuity_payment": "30", "temporary_years": "2"})
	}
	for _, in := range inputs {
		in["plan_code"] = "TEMP"
		in["sex"] = "M"
		in["single_premium"] = "0"
		in["annuity_form"] = "temporary"
		in["annuity_frequency"] = "monthly"
		in["cohort"] = "contractual_oracle"
		row := make([]string, len(header))
		for i, k := range header {
			row[i] = in[k]
		}
		body = append(body, row)
	}
	var out strings.Builder
	w := csv.NewWriter(&out)
	if e := w.WriteAll(body); e != nil {
		t.Fatal(e)
	}
	write(t, path, out.String())
}

func TestEBSAnalysisOfChangeProductOracle(t *testing.T) {
	f, model, dir := productOracleInputs(t)
	ctx := context.Background()
	prior, e := f.New(model, "2026-01-31", "")
	if e != nil {
		t.Fatal(e)
	}
	first, e := prior.Run(ctx)
	if e != nil || len(first.Open) > 0 || len(first.Failed) > 0 {
		t.Fatalf("opening %+v %v", first, e)
	}
	initial := []oracleAnnuity{{2, 75, 24}, {3, 40, 18}}
	opening := oracleAnnuityLevels(initial, 12, .03, 3250)
	for step, want := range opening {
		owner := "entity=reinsurer_a"
		if step == "bel" {
			owner = "block=account"
		}
		r := ebsResult(t, first.Report, "ebs/"+step+"/"+owner)
		if r.NotComputed != "" || len(r.Scalars) != 1 {
			t.Fatalf("opening %s %+v", step, r)
		}
		oracleNear(t, "opening "+step, r.Scalars[0].Value, want)
	}
	checkOracleTimedEvidence(t, first.Report, "", initial, 12, .03)
	if e := prior.Sign("independent SPIA oracle"); e != nil {
		t.Fatal(e)
	}
	checkOracleBalances(t, prior.Dir, opening)
	write(t, model.Projection, strings.Replace(ebsRead(t, model.Projection), "2026-01-31", "2026-04-30", 1))
	writeOracleAnnuities(t, dir, true)
	p := filepath.Join(dir, "spia.yaml")
	write(t, p, strings.Replace(ebsRead(t, p), "charged_on: per_policy, rate: 12}", "charged_on: per_policy, rate: 18}", 1))
	writeOracleMarket(t, dir, "2026-04-30", .04)
	p = filepath.Join(dir, "segments.yaml")
	write(t, p, strings.Replace(ebsRead(t, p), "opening_cash: 2000", "opening_cash: 1500", 1))
	p = filepath.Join(dir, "assets/holdings.csv")
	write(t, p, "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate,sba_category\npurchased,fixed,500,480,480,0,1,2028-04-30,,,A,0,acceptable\n")
	current, e := f.New(model, "2026-04-30", "2026-01-31")
	if e != nil {
		t.Fatal(e)
	}
	run, e := current.Run(ctx)
	if e != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("April %+v %v", run, e)
	}
	survival := math.Pow(.98, 3./12)
	expectedPolicies := []oracleAnnuity{{2 * survival, 75, 21}, {3 * survival, 40, 15}}
	expectedHeld := 3250.
	for _, flow := range oracleAnnuityFlows(initial, 12)[:3] {
		expectedHeld -= flow
	}
	withNB := append(append([]oracleAnnuity(nil), expectedPolicies...), oracleAnnuity{1, 30, 22})
	actual := []oracleAnnuity{{1.9, 75, 21}, {2.95, 40, 15}, {1, 30, 22}}
	levels := map[string]map[string]float64{
		Opening: opening, ModelSetup: opening, Expected: oracleAnnuityLevels(expectedPolicies, 12, .03, expectedHeld),
		NewBusiness: oracleAnnuityLevels(withNB, 12, .03, expectedHeld), ExperienceLiability: oracleAnnuityLevels(actual, 12, .03, expectedHeld),
		ExperienceAsset: oracleAnnuityLevels(actual, 12, .03, 1980), NonEconomic: oracleAnnuityLevels(actual, 18, .03, 1980),
		// One curve is the risk-free and the discount curve: the whole
		// economic change is the risk-free rate update's (CL1c).
		EconomicRiskFree: oracleAnnuityLevels(actual, 18, .04, 1980), EconomicSpreads: oracleAnnuityLevels(actual, 18, .04, 1980), Closing: oracleAnnuityLevels(actual, 18, .04, 1980),
	}

	for row, policies := range map[string][]oracleAnnuity{Expected: expectedPolicies, NewBusiness: withNB, ExperienceLiability: actual, ExperienceAsset: actual, NonEconomic: actual, EconomicRiskFree: actual, EconomicSpreads: actual, Closing: actual} {
		expense, rate := 12., .03
		economic := row == EconomicRiskFree || row == EconomicSpreads
		if row == NonEconomic || economic || row == Closing {
			expense = 18
		}
		if economic || row == Closing {
			rate = .04
		}
		prefix := ""
		if row != Closing {
			prefix = "aoc/ebs/" + row + "/"
		}
		checkOracleTimedEvidence(t, run.Report, prefix, policies, expense, rate)
	}
	graph, e := current.ReadDisplayGraph(period.ReadbackOptions{})
	if e != nil || graph == nil || len(graph.Ladders) != 1 {
		t.Fatalf("ladder %+v %v", graph, e)
	}
	for _, rung := range graph.Ladders[0].Rungs {
		seen := map[string]bool{}
		for _, v := range rung.Levels {
			if want, ok := levels[rung.Row][v.Step]; ok {
				if v.Value == nil {
					t.Fatalf("unavailable oracle %s/%s", rung.Row, v.Step)
				}
				oracleNear(t, rung.Row+"/"+v.Step, *v.Value, want)
				seen[v.Step] = true
			}
		}
		for step := range levels[rung.Row] {
			if !seen[step] {
				t.Errorf("missing %s/%s", rung.Row, step)
			}
		}
	}
	rows, e := csv.NewReader(strings.NewReader(ebsRead(t, filepath.Join(current.Dir, period.MovementsFile)))).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for _, row := range rows[1:] {
		want, ok := levels[row[5]][row[4]]
		if !ok {
			continue
		}
		if row[5] != Opening && row[5] != Closing {
			idx := slicesIndexRung(row[5])
			if idx < 1 {
				continue
			}
			want -= levels[ebsLadder[idx-1].Name][row[4]]
		}
		got, e := strconv.ParseFloat(row[7], 64)
		if e != nil {
			t.Fatal(e)
		}
		oracleNear(t, "movement "+row[4]+"/"+row[5], got, want)
		seen[row[4]+"/"+row[5]] = true
	}
	for _, step := range []string{"bel_entity", "rm_entity", "tp_entity", "standalone_deficits"} {
		for _, r := range ebsLadder {
			if !seen[step+"/"+r.Name] {
				t.Errorf("missing movement %s/%s", step, r.Name)
			}
		}
	}
	for _, row := range []string{Expected, NewBusiness, ExperienceLiability, NonEconomic, EconomicRiskFree} {
		i := slicesIndexRung(row)
		if levels[row]["tp_entity"] == levels[ebsLadder[i-1].Name]["tp_entity"] {
			t.Fatalf("oracle degenerates to zero TP movement at %s", row)
		}
	}
	if levels[ExperienceAsset]["standalone_deficits"] == levels[ExperienceLiability]["standalone_deficits"] {
		t.Fatal("asset deficit movement is zero")
	}
	if e := current.Sign("independent SPIA oracle"); e != nil {
		t.Fatal(e)
	}
	checkOracleBalances(t, current.Dir, levels[Closing])
	v, e := f.Verify(ctx, "2026-04-30")
	if e != nil || len(v.Differ) > 0 {
		t.Fatalf("Verify %+v %v", v, e)
	}
}

// ebsLadder is the EBS ladder's rungs: the economic change in two steps
// (CL1c).
var ebsLadder = canonicalOrder(true)

func slicesIndexRung(name string) int {
	for i, r := range ebsLadder {
		if r.Name == name {
			return i
		}
	}
	return -1
}

func checkOracleBalances(t *testing.T, dir string, levels map[string]float64) {
	t.Helper()
	rows, e := period.ReadBalances(filepath.Join(dir, period.BalancesFile))
	if e != nil {
		t.Fatal(e)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		step := map[string]string{"bel": "bel", "rm": "rm_entity", "tp": "tp_entity"}[r.Name]
		if step != "" && r.Block == "account" {
			oracleNear(t, "balance "+r.Name, r.Value, levels[step])
			seen[r.Name] = true
		}
	}
	for _, name := range []string{"bel", "rm", "tp"} {
		if !seen[name] {
			t.Errorf("missing independent closing balance %s", name)
		}
	}
}

func checkOracleTimedEvidence(t *testing.T, rep *rungraph.Report, prefix string, policies []oracleAnnuity, expense, rate float64) {
	t.Helper()
	flows := oracleAnnuityFlows(policies, expense)
	bel := ebsResult(t, rep, prefix+"ebs/bel_entity/entity=reinsurer_a")
	if bel.PathNotComputed != "" || len(bel.MonthlyPath) != len(flows)+1 {
		t.Fatalf("monthly coverage %s: %v months%d expected%d", prefix, bel.PathNotComputed, len(bel.MonthlyPath), len(flows)+1)
	}
	for m, v := range bel.MonthlyPath {
		oracleNear(t, fmt.Sprintf("%s monthly BEL%d", prefix, m), v, oracleAnnuityPV(flows, m, rate))
	}
	rm := ebsResult(t, rep, prefix+"ebs/rm_entity/entity=reinsurer_a")
	meta := rm.CostOfCapitalReadback
	starts := 0
	for m := 0; m < len(flows); m += 12 {
		starts++
	}
	if meta == nil || len(meta.PaymentMonths) != starts || len(meta.CapitalMonths) != starts || len(meta.DiscountFactors) != starts {
		t.Fatalf("timed CoC metadata %s %+v", prefix, meta)
	}
	for i, m := range meta.CapitalMonths {
		wantStart := i * 12
		next := wantStart + 12
		if m != wantStart || meta.PaymentMonths[i] != next {
			t.Errorf("%s CoCgrid %+v", prefix, meta)
		}
		oracleNear(t, "CoC discount", meta.DiscountFactors[i], math.Pow(1+rate, -float64(next)/12))
		oracleNear(t, "modified capital", meta.ModifiedCapital[i], 100*oracleAnnuityPV(flows, m, rate)/oracleAnnuityPV(flows, 0, rate))
	}
}
