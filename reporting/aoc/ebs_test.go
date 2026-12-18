package aoc

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// ebsThreeScenarios points the copied fixture's SBA shock set at a labeled
// three-scenario test definition. Tests of ladder mechanics (topology,
// allocation, components on every rung) use it; the nine-scenario valuation,
// the binding switch and the cold Verify keep the shipped bma_sba set.
//
// The shipped plan declares the nine itself (EB1a), so the test reads the
// copied package as a plan folder (P10) whose market step leaves the set to
// the snapshot, and the snapshot declares the three.
func ebsThreeScenarios(t *testing.T, dir string) {
	t.Helper()
	p := filepath.Join(dir, "reporting/market.yaml")
	write(t, p, ebsRead(t, p)+"shock_sets:\n  bma_sba: {curve: rf, deterministic: ../fixtures/three_scenarios/sba_three.yaml}\n")
	planFile := filepath.Join(dir, "../../../regimes/ebs/plan.yaml")
	const own = " shock_sets: {bma_sba: {curve: setting.sba_curve, deterministic: bma_sba}},"
	body := ebsRead(t, planFile)
	if !strings.Contains(body, own) {
		t.Fatalf("the shipped plan lost its bma_sba shock set")
	}
	write(t, planFile, strings.Replace(body, own, "", 1))
	setup := filepath.Join(dir, "reporting/setup.yaml")
	body = ebsRead(t, setup)
	if !strings.Contains(body, "basis: ebs") {
		t.Fatal("the fixture's setup does not name the built-in")
	}
	write(t, setup, strings.Replace(body, "basis: ebs", "basis: ../../../../regimes/ebs", 1))
}

func ebsChain(t *testing.T, full bool) (*period.Folder, period.Model, string) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, part := range []string{"regimes", "testdata/reporting/ebs"} {
		if err := os.CopyFS(filepath.Join(root, part), os.DirFS(filepath.Join(repo, part))); err != nil {
			t.Fatal(err)
		}
	}
	table := "tables/USA_Mortality/2015_preneed_basic_alb.csv"
	copyFile(t, filepath.Join(repo, table), filepath.Join(root, table))
	dir := filepath.Join(root, "testdata/reporting/ebs")
	// Canonical acceptance uses the original, unscaled mixed-sign portfolio.
	if full {
		p := filepath.Join(dir, "reporting/setup.yaml")
		write(t, p, strings.Replace(ebsRead(t, p), "  rm_curve: rf\n", "  rm_curve: rf\n  aoc_full_components: true\n", 1))
	}
	model := period.Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: filepath.Join(dir, "financials.yaml"), Files: map[string][]string{"market": {filepath.Join(dir, "reporting/market.yaml")}}}
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(setup, model.Projection, period.Options{Version: "test", Workers: 1, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	return f, model, dir
}
func ebsRead(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func ebsChange(t *testing.T, dir string) {
	t.Helper()
	p := filepath.Join(dir, "projection.yaml")
	write(t, p, strings.Replace(ebsRead(t, p), "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1))
	p = filepath.Join(dir, "inforce/spia.csv")
	rows, e := csv.NewReader(strings.NewReader(ebsRead(t, p))).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	newRow := append([]string(nil), rows[1]...)
	newRow[col["id"]] = "NEW_SPIA"
	newRow[col["issue_date"]] = "2026-02-01"
	newRow[col["annuity_payment"]] = "100"
	rows[1][col["annuity_payment"]] = "1001"
	rows = append(rows, newRow)
	var body strings.Builder
	cw := csv.NewWriter(&body)
	if e := cw.WriteAll(rows); e != nil {
		t.Fatal(e)
	}
	write(t, p, body.String())
	p = filepath.Join(dir, "assets/holdings.csv")
	raw := ebsRead(t, p)
	raw = strings.Replace(raw, "a,fixed,", "c,fixed,", 1)
	raw = strings.Replace(raw, "2030-01-31", "2032-01-31", 1)
	write(t, p, raw)
	// The actual FDA policy is SPDA7: it uses this default nine-year row,
	// not the separate, unused SPDA5 override.
	p = filepath.Join(dir, "fda.yaml")
	oldLapse := "[0.02, 0.025, 0.03, 0.035, 0.04, 0.05, 0.06, 0.20, 0.08]"
	if strings.Count(ebsRead(t, p), oldLapse) != 1 {
		t.Fatal("actual SPDA7 default lapse row is not unique")
	}
	write(t, p, strings.Replace(ebsRead(t, p), oldLapse, "[0.025, 0.03, 0.035, 0.04, 0.045, 0.055, 0.065, 0.21, 0.085]", 1))
	p = filepath.Join(dir, "reporting/market.yaml")
	raw = ebsRead(t, p)
	raw = strings.Replace(raw, "valuation_date: 2026-01-31", "valuation_date: 2026-04-30", 1)
	raw = strings.Replace(raw, "{3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}", "{3m: 0.035, 1y: 0.04, 5y: 0.045, 10y: 0.05, 30y: 0.055}", 1)
	write(t, p, raw)
}
func ebsResult(t *testing.T, rep *rungraph.Report, id string) *compile.Result {
	t.Helper()
	out, ok := rep.Output(id)
	if !ok {
		t.Fatalf("missing rung output %s", id)
	}
	r, ok := out.(*compile.Result)
	if !ok {
		t.Fatalf("%s: %T", id, out)
	}
	return r
}

func TestEBSAnalysisOfChange(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	t.Parallel()
	for _, tc := range []struct {
		name          string
		full, binding bool
	}{{name: "endpoints"}, {name: "full", full: true}, {name: "binding_and_cache", binding: true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			full := tc.full
			ctx := context.Background()
			folder, model, dir := ebsChain(t, full)
			if full {
				ebsThreeScenarios(t, dir)
			}
			if tc.binding {
				p := filepath.Join(dir, "assets/holdings.csv")
				raw := ebsRead(t, p)
				raw = strings.Replace(raw, "2030-01-31", "2038-01-31", 1)
				raw = strings.Replace(raw, "2035-01-31", "2045-01-31", 1)
				// This variant's synthetic recipe moves the binding scenario
				// on the economic rung with two holdings held: the fixture's
				// holding of a blank SBA category, which counts as eligible
				// (EF1d) and would move the switch to the asset experience
				// rung, is marked not eligible here.
				blank := "blank,fixed,15000000,15000000,15000000,0.05,2,2033-01-31,,,A,,"
				if !strings.Contains(raw, blank+"\n") {
					t.Fatal("the fixture's holding with a blank SBA category has changed")
				}
				raw = strings.Replace(raw, blank+"\n", blank+"not_eligible\n", 1)
				write(t, p, raw)
			}
			prior, err := folder.New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			first, err := prior.Run(ctx)
			if err != nil || len(first.Open) > 0 || len(first.Failed) > 0 {
				t.Fatalf("first %+v %v", first, err)
			}
			if err := prior.Sign("synthetic EBS tester"); err != nil {
				t.Fatal(err)
			}
			ebsChange(t, dir)
			// Explicit synthetic cash change, independent of the engine's rolled cash
			// (1,000 times its first size, with the block: PF3).
			// Liability-only line keys must ignore this asset-experience input.
			segmentPath := filepath.Join(dir, "segments.yaml")
			cashBody := ebsRead(t, segmentPath)
			cashBody = strings.Replace(cashBody, "portfolios: [fw_7]", "portfolios: [fw_7], opening_cash: 1000000000", 1)
			write(t, segmentPath, cashBody)
			if tc.binding {
				p := filepath.Join(dir, "assets/holdings.csv")
				write(t, p, strings.Replace(ebsRead(t, p), "2038-01-31", "2040-01-31", 1))
				p = filepath.Join(dir, "reporting/market.yaml")
				write(t, p, strings.Replace(ebsRead(t, p), "{3m: 0.035, 1y: 0.04, 5y: 0.045, 10y: 0.05, 30y: 0.055}", "{3m: 0.15, 1y: 0.15, 5y: 0.15, 10y: 0.15, 30y: 0.15}", 1))
			}
			current, err := folder.New(model, "2026-04-30", "2026-01-31")
			if err != nil {
				t.Fatal(err)
			}
			started := time.Now()
			run, err := current.Run(ctx)
			t.Logf("the second close (2026-04-30) ran in %s", time.Since(started).Round(time.Millisecond))
			if run != nil && run.Report != nil {
				for _, rung := range []string{ModelSetup, Expected, NewBusiness, ExperienceLiability, ExperienceAsset, NonEconomic, EconomicRiskFree, EconomicSpreads, Closing} {
					id := "ebs/bel_sba/block=deal_7"
					if rung != Closing {
						id = "aoc/ebs/" + rung + "/" + id
					}
					if output, ok := run.Report.Output(id); ok {
						if result, ok := output.(*compile.Result); ok && result.Solve != nil {
							binding := result.Solve.Binding.Scenario
							if binding >= 0 && binding < len(result.Solve.Scenarios) {
								t.Logf("actual %s binding %d, required %.17g", rung, result.Solve.Scenarios[binding], result.Scalars[0].Value)
							}
						}
					}
				}
			}
			if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
				t.Fatalf("ladder %+v %v", run, err)
			}
			// The FDA policy actually uses the edited SPDA7/default assumption.
			// Its non-economic valuation must change, rather than merely a file key.
			assetBEL := ebsResult(t, run.Report, "aoc/ebs/experience_asset/ebs/bel_sba/block=deal_7")
			assumptionBEL := ebsResult(t, run.Report, "aoc/ebs/non_economic/ebs/bel_sba/block=deal_7")
			if len(assetBEL.Scalars) != 1 || len(assumptionBEL.Scalars) != 1 || assetBEL.Scalars[0].Value == assumptionBEL.Scalars[0].Value {
				t.Fatal("actual SPDA7 lapse edit produced no non-economic BEL movement")
			}
			table := ebsRead(t, filepath.Join(current.Dir, period.MovementsFile))
			rows, err := csv.NewReader(strings.NewReader(table)).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			if tc.binding {
				before := ebsResult(t, run.Report, "aoc/ebs/non_economic/ebs/bel_sba/block=deal_7")
				// The 15% curve is the risk-free curve: the switch is on the
				// risk-free rate update, and holds through the spread update.
				after := ebsResult(t, run.Report, "aoc/ebs/economic_risk_free/ebs/bel_sba/block=deal_7")
				spreads := ebsResult(t, run.Report, "aoc/ebs/economic_spreads/ebs/bel_sba/block=deal_7")
				a := before.Solve.Scenarios[before.Solve.Binding.Scenario]
				b := after.Solve.Scenarios[after.Solve.Binding.Scenario]
				c := spreads.Solve.Scenarios[spreads.Solve.Binding.Scenario]
				if a != 3 || b != 4 || c != 4 || !strings.Contains(table, ",economic_risk_free,Risk-free rate update,") || !strings.Contains(table, "binding scenario changed from 3 to 4") {
					t.Fatalf("genuine economic binding switch absent: %d→%d→%d", a, b, c)
				}
			}
			found := map[string]bool{}
			components := map[string]bool{}
			componentRows := map[string]bool{}
			for _, row := range rows[1:] {
				if len(row) != 10 {
					t.Fatalf("movement row %v", row)
				}
				found[row[6]] = true
				components[row[2]+"/"+row[4]] = true
				componentRows[row[2]+"/"+row[4]+"/"+row[5]] = true
				if _, e := strconv.ParseFloat(row[7], 64); e != nil {
					t.Fatal(e)
				}
				if !full && row[4] == "lapc" && row[5] != Opening && row[5] != Closing && row[5] != RowUnwind && row[5] != RowOtherEndpoint {
					t.Fatalf("LapC valued on intermediate rung: %v", row)
				}
			}
			for _, name := range []string{"Model and methodology changes", "Expected run-off (incl. unwind)", "New business", "Liability experience", "Asset experience and trading", "Assumption changes (non-economic)", "Risk-free rate update", "Spread update"} {
				if !found[name] {
					t.Errorf("missing movement label %s", name)
				}
			}
			// EBS values the economic change in two steps (CL1c).
			ladder := canonicalOrder(true)
			for _, component := range []string{"deal_7/tp", "general/tp", "/tp_entity"} {
				for _, rung := range ladder[1 : len(ladder)-1] {
					if !componentRows[component+"/"+rung.Name] {
						t.Errorf("missing TP accounting movement %s/%s", component, rung.Name)
					}
				}
			}
			for _, row := range rows[1:] {
				if row[5] != Closing {
					continue
				}
				node := ""
				if row[4] == "tp" && row[2] != "" {
					node = "ebs/tp/block=" + row[2]
				}
				if row[4] == "tp_entity" && row[2] == "" {
					node = "ebs/tp_entity/entity=" + row[1]
				}
				if node != "" {
					value, e := strconv.ParseFloat(row[7], 64)
					if e != nil {
						t.Fatal(e)
					}
					actual := ebsResult(t, run.Report, node)
					if len(actual.Scalars) != 1 || value != actual.Scalars[0].Value {
						t.Fatalf("actual TP closing differs at %s", node)
					}
				}
			}
			for _, key := range []string{"deal_7/bel", "deal_7/lapc", "deal_7/rm", "deal_7/tp", "general/bel", "general/rm", "general/tp", "/bel_entity", "/lapc_entity", "/rm_entity", "/tp_entity"} {
				if !components[key] {
					t.Errorf("missing component %s", key)
				}
			}
			for _, rung := range ladder[1 : len(ladder)-1] {
				id := "aoc/ebs/" + rung.Name + "/ebs/rm_entity/entity=reinsurer_a"
				r := ebsResult(t, run.Report, id)
				if len(r.Scalars) != 1 || r.NotComputed != "" {
					t.Fatalf("RM not valued on %s: %+v", rung.Name, r)
				}
				if full {
					lapc := ebsResult(t, run.Report, "aoc/ebs/"+rung.Name+"/ebs/lapc/block=deal_7")
					if len(lapc.Scalars) != 1 || lapc.NotComputed != "" {
						t.Fatalf("full LapC not actually valued on %s: %+v", rung.Name, lapc)
					}
				}
			}
			// Read actual key transitions, including aliases reused by the base.
			rungs := make([]RungGraph, len(ladder))
			for i, rung := range ladder {
				rungs[i] = RungGraph{Rung: rung}
				if rung.Name == Opening {
					rungs[i].Results = filepath.Join(prior.Dir, period.ResultsFolder)
				} else if rung.Name != Closing {
					rungs[i].Prefix = "aoc/ebs/" + rung.Name + "/"
				}
			}
			costs, err := Costs(rungs, run.Report)
			if err != nil {
				t.Fatal(err)
			}
			for _, cost := range costs {
				t.Logf("measured %s; lines=%v", cost.String(), cost.Lines)
			}
			for _, cost := range costs {
				if cost.Rung == EconomicRiskFree || cost.Rung == ExperienceAsset {
					if cost.Solves == 0 {
						t.Errorf("%s did not re-solve changed assets/curve", cost.Rung)
					}
				}
				if cost.Rung == EconomicRiskFree || cost.Rung == EconomicSpreads {
					for _, line := range []string{"spia", "term", "wl"} {
						if slices.Contains(cost.Lines, line) {
							t.Errorf("%s reprojected non-coupled %s", cost.Rung, line)
						}
					}
				}
			}

			ebsGeneralKeyCosts(t, rungs, costs, run.Report)
			log := ebsRead(t, filepath.Join(current.Dir, period.RunLogFile))
			t.Log(log)
			if !strings.Contains(log, "analysis of change, cost per rung:") {
				t.Fatal("missing cost log")
			}
			if err := current.Sign("synthetic EBS tester"); err != nil {
				t.Fatal(err)
			}
			// Verify replays the period cold: once, on the canonical ladder, is the
			// reproducibility check; the other variants differ only in inputs.
			if tc.name != "endpoints" {
				return
			}
			if v, err := folder.Verify(ctx, "2026-04-30"); err != nil || len(v.Differ) != 0 {
				t.Fatalf("ladder Verify %+v %v", v, err)
			}
		})
	}
}

// Reporting keys retain liability topology and assumptions, but asset-only cash
// changes must not invalidate uncoupled liability cashflows.
func ebsGeneralKeyCosts(t *testing.T, rungs []RungGraph, costs []Cost, rep *rungraph.Report) {
	t.Helper()
	var previous map[string]store.Hash
	for i, rung := range rungs {
		keys, e := rung.keys(rep)
		if e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			previous = keys
			continue
		}
		for _, line := range []string{"term", "wl"} {
			changed, seen := false, false
			for id, key := range keys {
				if !strings.HasPrefix(id, "lcf/"+line+"/") {
					continue
				}
				seen = true
				was := previous[id]
				if i == 1 {
					was = rungs[0].openingKey(id)
				}
				if key != was {
					changed = true
				}
			}
			want := rung.Rung.Name == Expected || rung.Rung.Name == ExperienceLiability
			if !seen || changed != want {
				t.Errorf("%s %s actualLCFkeychanged=%v seen=%v wantchanged=%v", rung.Rung.Name, line, changed, seen, want)
			}
			if slices.Contains(costs[i].Lines, line) != changed {
				t.Errorf("%s %s cost/projection readback does not match actual LCF identity transition", rung.Rung.Name, line)
			}
		}
		if rung.Rung.Name == ExperienceAsset {
			for _, line := range []string{"spia", "term", "wl"} {
				seen := false
				for id, key := range keys {
					if strings.HasPrefix(id, "lcf/"+line+"/") {
						seen = true
						if key != previous[id] {
							t.Errorf("actual edited cash invalidated uncoupled %s", id)
						}
					}
				}
				if !seen || slices.Contains(costs[i].Lines, line) || !slices.Contains(costs[i].CachedLines, line) {
					t.Errorf("asset experience %s: seen=%v lines=%v cached=%v", line, seen, costs[i].Lines, costs[i].CachedLines)
				}
			}
		}
		previous = keys
	}
}

// The account is physically120,000,000, not a filtered view of a larger account.
func ebsDeficitInventory(t *testing.T, dir string) {
	t.Helper()
	p := filepath.Join(dir, "assets/holdings.csv")
	raw := strings.ReplaceAll(ebsRead(t, p), "100000", "60000")
	var kept []string
	for _, row := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(row, "excluded,") && !strings.HasPrefix(row, "blank,") {
			kept = append(kept, row)
		}
	}
	write(t, p, strings.Join(kept, "\n"))
}

func TestEBSUnderfundedHeldRollDoesNotInventEarnedRate(t *testing.T) {
	_, model, dir := ebsChain(t, false)
	ebsDeficitInventory(t, dir)
	m, err := runner.LoadModel(runner.Options{Projection: model.Projection, Nonforfeiture: model.Nonforfeiture, Financials: model.Financials, Workers: 1, Store: t.TempDir(), ReportingProjectionKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	// The PV-modco reserve basis has a full-horizon backward dependency.
	// Although the desired snapshot is month3, later unfunded earned rates
	// cannot be guessed or hidden by truncating the contractual horizon.
	_, err = m.RollWith(3, t.TempDir(), runner.RollOptions{HeldAssets: true})
	if err == nil || !strings.Contains(err.Error(), "earned rate has no base") || !strings.Contains(err.Error(), "projection month 173") {
		t.Fatalf("underfunded full-horizon modco roll must remain unavailable: %v", err)
	}
}
