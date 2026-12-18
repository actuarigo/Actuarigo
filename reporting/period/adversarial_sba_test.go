//go:build audit

package period

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

const sbaAuditRf = "  - {name: rf, source: synthetic fixture, values: {3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}}"

func TestAuditSBA01UnusedShocksCurve(t *testing.T) {
	for _, given := range []bool{false, true} {
		edit := func(dir string) {
			if given {
				writeNine(t, dir, "given", []int{1, 2, 3})
			}
		}
		ref := givenRun(t, edit)
		probe := givenRun(t, func(dir string) {
			edit(dir)
			sbaAuditReplace(t, filepath.Join(dir, "reporting/market.yaml"), sbaAuditRf, sbaAuditRf+"\n"+strings.Replace(sbaAuditRf, "name: rf", "name: shocks", 1))
		})
		if !slices.Equal(ref.values, probe.values) || ref.lapc != probe.lapc {
			t.Errorf("supplied=%v: unused shocks curve changes scenarios %d to %d, BEL %.5f to %.5f, lapse %.5f to %.5f", given, len(ref.values), len(probe.values), ref.bel, probe.bel, ref.lapc, probe.lapc)
		}
	}
}
func TestAuditSBA06ZeroShocks(t *testing.T) {
	p, run := sbaAuditPeriod(t, func(dir string) {
		f := filepath.Join(dir, "reporting/setup.yaml")
		sbaAuditReplace(t, f, "lapse_shock_up: {blocks: {deal_7: 0.25}}", "lapse_shock_up: {blocks: {deal_7: 0}}")
		sbaAuditReplace(t, f, "lapse_shock_down: {blocks: {deal_7: 0.20}}", "lapse_shock_down: {blocks: {deal_7: 0}}")
	})
	if len(run.Open) > 0 {
		t.Errorf("explicit disabled shocks block the close: %s", readText(t, filepath.Join(p.Dir, RequirementsFile)))
	}
}
func TestAuditSBA11SmithWilson(t *testing.T) {
	ref := givenRun(t, nil)
	probe := givenRun(t, func(dir string) {
		f := filepath.Join(dir, "reporting/market.yaml")
		sbaAuditReplace(t, f, sbaAuditRf, "  - name: rf\n    source: synthetic fixture\n    values: {3m: 0.025, 1y: 0.03, 5y: 0.035, 10y: 0.04, 30y: 0.045}\n    extrapolation: {method: smith_wilson, last_liquid_point: 10y, ultimate_forward_rate: 0.08, convergence_point: 40y, convergence_tolerance: 0.0001}")
		snap, err := scenarios.LoadSnapshot(f)
		if err != nil {
			t.Fatal(err)
		}
		rf, err := snap.Curve("rf")
		if err != nil {
			t.Fatal(err)
		}
		spots, err := rf.SpotsTo(360)
		if err != nil {
			t.Fatal(err)
		}
		if len(spots) <= 360 || spots[360] < 0.06 {
			t.Fatalf("control didn't move 30-year spot: len %d", len(spots))
		}
		t.Logf("30-year spot with extrapolation = %.7f", spots[360])
	})
	if slices.Equal(ref.values, probe.values) && ref.lapc == probe.lapc {
		t.Errorf("the changed curve has identical SBA scenarios, BEL %.5f and lapse %.5f", ref.bel, ref.lapc)
	}
}
func TestAuditSBAA2UnusedStandardCurve(t *testing.T) {
	p, run := sbaAuditPeriod(t, func(dir string) {
		f := filepath.Join(dir, "reporting/setup.yaml")
		sbaAuditReplace(t, f, "bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: sba")
		sbaAuditReplace(t, f, "  sa_curve: sa\n", "")
		b := filepath.Join(dir, "blocks.yaml")
		sbaAuditReplace(t, b, "  - {name: general, entity: reinsurer_a, fungibility: pooled, lines: [term, wl]}\n", "")
		proj := filepath.Join(dir, "projection.yaml")
		raw := readText(t, proj)
		start := strings.Index(raw, "  - name: term\n")
		end := strings.Index(raw, "asset_portfolios:")
		if start < 0 || end < start {
			t.Fatal("fixture layout has changed")
		}
		write(t, proj, raw[:start]+raw[end:])

		sbaAuditReplace(t, f, "lapse_sigma: {blocks: {deal_7: 0.10}}", "lapse_sigma: 0.10")
		writeNine(t, dir, "given", []int{1})
	})
	req := readText(t, filepath.Join(p.Dir, RequirementsFile))
	if len(run.Open) > 0 && (strings.Contains(req, "sa_curve") || strings.Contains(req, "Standard approach discount curve")) {
		t.Errorf("all-SBA close waits for unused standard curve: %s", readText(t, filepath.Join(p.Dir, RequirementsFile)))
	}
}

func TestAuditSBA03SharedAssets(t *testing.T) {
	p, run := sbaAuditPeriod(t, func(dir string) {
		f := filepath.Join(dir, "blocks.yaml")
		sbaAuditReplace(t, f, "lines: [spia, fda]}", "lines: [spia]}\n  - {name: deal_b, entity: reinsurer_a, fungibility: standalone, segment: fw_7, strategy: synthetic_strategy, lines: [fda]}")
		f = filepath.Join(dir, "reporting/setup.yaml")
		for _, x := range []string{"sba", "0.10", "0.25", "0.20"} {
			sbaAuditReplace(t, f, "deal_7: "+x+"}", "deal_7: "+x+", deal_b: "+x+"}")
		}
	})
	// Each block's own requirement stays available.
	for _, b := range []string{"deal_7", "deal_b"} {
		if req := reportResult(t, run.Report, "ebs/asset_requirement/block="+b); req.NotComputed != "" || len(req.Scalars) == 0 {
			t.Errorf("block %s's own asset requirement is withheld: %+v", b, req)
		}
	}
	r := reportResult(t, run.Report, "ebs/standalone_deficits/entity=reinsurer_a")
	if r.NotComputed == "" && r.Held["deal_7"] > 0 && r.Held["deal_7"] == r.Held["deal_b"] {
		t.Errorf("two standalone blocks credited with the same entire account, held=%v deficits=%+v", r.Held, r.Scalars)
	}
	// The shared account is named where sign-off waits, in words that name
	// both blocks and what they share.
	named := false
	for _, o := range run.Open {
		named = named || (strings.Contains(o, "deal_7") && strings.Contains(o, "deal_b") && strings.Contains(o, "same assets"))
	}
	if !named {
		t.Errorf("the shared account is not named where sign-off waits: %v", run.Open)
	}
	if err := p.Sign("audit"); err == nil {
		t.Errorf("signed with two standalone blocks counting the same assets, held=%v deficits=%+v", r.Held, r.Scalars)
	}
}
func TestAuditSBA04ReinvestIneligible(t *testing.T) {
	ref := givenRun(t, nil)
	p, run := sbaAuditPeriod(t, func(dir string) {
		f := filepath.Join(dir, "assets/strategy.yaml")
		raw := readText(t, f)
		if strings.Count(raw, "rating: A}") != 3 {
			t.Fatal("expected exactly three purchase templates")
		}
		write(t, f, strings.ReplaceAll(raw, "rating: A}", "rating: A, sba_category: not_eligible}"))
	})
	proof := reportResult(t, run.Report, givenSBA)
	if proof.Solve == nil || proof.Solve.Result == nil {
		t.Fatal("asset path unavailable")
	}
	bought := false
	for _, p := range proof.Solve.Result.Purchases {
		bought = bought || p > 0
	}
	probe := readGivenClose(t, p, run)
	if bought && slices.Equal(ref.values, probe.values) && ref.lapc == probe.lapc {
		t.Errorf("making all 3 reinvestment targets ineligible leaves every requirement unchanged, BEL %.5f lapse %.5f", ref.bel, ref.lapc)
	}
}
func TestAuditSBAA1UnusedIndexFile(t *testing.T) {
	p, run := sbaAuditPeriodAllowFailed(t, func(dir string) {
		f := filepath.Join(dir, "projection.yaml")
		sbaAuditReplace(t, f, "interest: assets/interest_scenarios.yaml, run: 1", "interest: assets/interest_scenarios.yaml, index: assets/audit_index.yaml, run: 1")
		write(t, filepath.Join(dir, "assets/audit_index.yaml"), "name: unused audit index\nfile: {path: audit_index.csv}\nscenario: {column: scenario}\ntime: {column: month}\nindices: [{index: IDX, column: IDX}]\n")
		write(t, filepath.Join(dir, "assets/audit_index.csv"), "scenario,month,IDX\n1,0,100\n1,180,200\n")
	})
	if len(run.Open)+len(run.Failed) > 0 {
		t.Errorf("unused index scenario file prevents full SBA output: %s", readText(t, filepath.Join(p.Dir, RequirementsFile)))
	}
}
func TestAuditSBAA3PooledMissing(t *testing.T) {
	_, run := sbaAuditPeriod(t, func(dir string) {
		f := filepath.Join(dir, "reporting/setup.yaml")
		sbaAuditReplace(t, f, "bel_method: {default: standard, blocks: {deal_7: sba}}", "bel_method: sba")
		hold := filepath.Join(dir, "assets/holdings.csv")
		write(t, hold, strings.ReplaceAll(readText(t, hold), "100000000", "40000000"))
	})
	req := reportResult(t, run.Report, "ebs/asset_requirement/block=deal_7")
	if req.NotComputed != "" || len(req.Scalars) == 0 {
		t.Fatalf("standalone requirement unavailable: %+v", req)
	}
	r := reportResult(t, run.Report, "ebs/standalone_deficits/entity=reinsurer_a")
	if r.NotComputed != "" || len(r.Scalars) == 0 {
		t.Errorf("cannot see standalone deficit despite available %.5f requirement: %s", req.Scalars[0].Value, r.NotComputed)
	}
}
func TestAuditSBAA4SpreadInheritance(t *testing.T) {
	p, run := sbaAuditPeriodAllowFailed(t, func(dir string) {
		f := filepath.Join(dir, "reporting/sba_asset_rules.yaml")
		sbaAuditReplace(t, f, "spreads: {table: ../assets/spreads.csv, long_term_table: ../assets/spreads.csv, grade_months: 120}", "spreads: {grade_months: 120}")
	})
	if len(run.Open)+len(run.Failed) > 0 {
		t.Errorf("grade-only overlay cannot use segment's spread table: %s", readText(t, filepath.Join(p.Dir, RequirementsFile)))
	}
}
