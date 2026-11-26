package period

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

func lapcForBlock(t *testing.T, dir, block string) float64 {
	t.Helper()
	if block == "general" {
		return 0
	}
	return scalar(t, dir, "ebs/lapc/block="+block)
}

func TestEBSLapseCost(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	was := runner.StoreAnyBuild(true)
	defer runner.StoreAnyBuild(was)
	model, setup, _ := ebsFixture(t)
	folder := open(t, setup, model)
	p, err := folder.New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	bel := scalar(t, p.Dir, "ebs/bel_sba/block=deal_7")
	up := scalar(t, p.Dir, "ebs/loss_up/block=deal_7")
	down := scalar(t, p.Dir, "ebs/loss_down/block=deal_7")
	for direction, loss := range map[string]float64{"up": up, "down": down} {
		id := "ebs/lapse/stress=lapse_" + direction + "/block=deal_7"
		solved := reportResult(t, run.Report, id)
		if solved.Solve == nil || !solved.Solve.Settled || len(solved.Solve.Scenarios) != 9 {
			t.Fatalf("stress %s %+v", direction, solved)
		}
		output := reportResult(t, run.Report, "ebs/loss_"+direction+"/block=deal_7")
		if output.Scalars[0].Level.String() != "block" || output.Scalars[0].Owner != "deal_7" {
			t.Fatalf("loss owner %+v", output.Scalars)
		}
		want := math.Max(solved.Scalars[0].Value-bel, 0)
		if loss != want {
			t.Fatalf("%s loss %g want %g", direction, loss, want)
		}
	}
	// This filled fixture is the decreasing-BEL variant: down loss floors
	// to zero and the positive up loss binds before direction-specific scaling.
	if down != 0 || up <= 0 || reportResult(t, run.Report, "ebs/lapse/stress=lapse_down/block=deal_7").Scalars[0].Value >= bel {
		t.Fatal("fixture no longer exercises the floored down loss")
	}
	for _, step := range []string{"lapc_if_up", "lapc_if_down", "lapc"} {
		value := reportResult(t, run.Report, "ebs/"+step+"/block=deal_7")
		if len(value.Scalars) != 1 || value.Scalars[0].Level.String() != "block" || value.Scalars[0].Owner != "deal_7" {
			t.Fatalf("%s owner %+v", step, value.Scalars)
		}
	}
	want := up * .10 / .25
	if down > up {
		want = down * .10 / .20
	}
	got := scalar(t, p.Dir, "ebs/lapc/block=deal_7")
	recordExpected(t, filepath.Dir(model.Projection), map[string]float64{"lapc_deal_7": got, "lapse_loss_up": up})
	expected := expectedResults(t, filepath.Dir(model.Projection))
	if got != expected["lapc_deal_7"] || up != expected["lapse_loss_up"] {
		t.Fatalf("synthetic LapC fixture moved: lapc %.17g up %.17g", got, up)
	}
	if math.Abs(got-want) > 1e-12*math.Max(1, math.Abs(want)) {
		t.Fatalf("LapC %g want %g", got, want)
	}
	for _, node := range run.Report.Nodes {
		if strings.Contains(node.ID, "lapse") && strings.Contains(node.ID, "block=general") {
			t.Fatalf("standard block lapse node %s", node.ID)
		}
	}
	if scalar(t, p.Dir, "ebs/tp/block=deal_7") != bel+got+scalar(t, p.Dir, "ebs/rm/block=deal_7") {
		t.Fatal("TP != BEL+LapC+RM")
	}
	// The coupled FDA's base, up and down final-path keys are distinct;
	// the lapse-insensitive SPIA is allowed to share its unchanged LCF.
	finalKeys := map[string]bool{}
	for _, node := range run.Report.Nodes {
		if strings.HasPrefix(node.ID, "lcf/fda/") && strings.Contains(node.ID, "/solved=") {
			if finalKeys[string(node.Key)] {
				t.Fatal("base/stress FDA final paths share a key")
			}
			finalKeys[string(node.Key)] = true
		}
	}
	if len(finalKeys) != 3 {
		t.Fatalf("FDA base/up/down final paths %d want3", len(finalKeys))
	}
	// Re-running reads the same stress LCF keys from the store.
	beforeWarm := runner.EngineRuns()
	again, err := p.Run(context.Background())
	if err != nil || len(again.Failed) > 0 {
		t.Fatalf("warm run %+v %v", again, err)
	}
	if projected := runner.EngineRuns() - beforeWarm; projected != 0 {
		t.Fatalf("warm period projected %d liability paths", projected)
	}
	// This fixture's only lapse-sensitive line is coupled FDA. Its graph LCF
	// nodes are cheap readbacks of the solve's final pass; the actual projected
	// paths are cached inside the runner, as the zero engine count proves.
	readbacks := 0
	for _, node := range again.Report.Nodes {
		if strings.HasPrefix(node.ID, "lcf/") && strings.Contains(node.ID, "overlay=") && strings.Contains(node.ID, "/solved=") {
			readbacks++
		}
	}
	if readbacks != 2 {
		t.Fatalf("coupled stress readbacks %d want 2", readbacks)
	}
	for _, direction := range []string{"up", "down"} {
		id := "ebs/lapse/stress=lapse_" + direction + "/block=deal_7"
		first, _ := run.Report.Node(id)
		next, _ := again.Report.Node(id)
		a, b := reportResult(t, run.Report, id), reportResult(t, again.Report, id)
		if first.Key == "" || first.Key != next.Key || a.Scalars[0].Value != b.Scalars[0].Value || a.Solve.Passes != b.Solve.Passes {
			t.Fatalf("warm solve changed %s", id)
		}
	}
	t.Logf("base %.17g lapse up loss %.17g down loss %.17g LapC %.17g", bel, up, down, got)

	if err = p.Sign("tester"); err != nil {
		t.Fatal(err)
	}
	verified, err := folder.Verify(context.Background(), "2026-01-31")
	if err != nil || len(verified.Differ) > 0 {
		t.Fatalf("verify %+v %v", verified, err)
	}
}

// A missing sigma holds the lapse cost on its requirement; shocks left
// blank run at the program's 0.40 (EB1a: lapse rates × 1.40 and × 0.60),
// with nothing to fill and nothing open.
func TestEBSLapseMissingInputs(t *testing.T) {
	for _, missing := range []string{"sigma", "shocks"} {
		t.Run(missing, func(t *testing.T) {
			model, setup, dir := ebsFixture(t)
			file := filepath.Join(dir, "reporting/setup.yaml")
			raw := readText(t, file)
			if missing == "sigma" {
				delete(setup.Settings["ebs"], "lapse_sigma")
				raw = strings.Replace(raw, "  lapse_sigma: {blocks: {deal_7: 0.10}}\n", "", 1)
			} else {
				delete(setup.Settings["ebs"], "lapse_shock_up")
				delete(setup.Settings["ebs"], "lapse_shock_down")
				raw = strings.Replace(raw, "  lapse_shock_up: {blocks: {deal_7: 0.25}}\n  lapse_shock_down: {blocks: {deal_7: 0.20}}\n", "  lapse_shock_up:\n  lapse_shock_down: {blocks: {deal_7: }}\n", 1)
			}
			write(t, file, raw)
			p, err := open(t, setup, model).New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			run, err := p.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			value, ok := run.Report.Output("ebs/lapc/block=deal_7")
			if missing == "shocks" {
				if len(run.Open) > 0 || len(run.Failed) > 0 || !ok || value.(*compile.Result).NotComputed != "" {
					t.Fatalf("default shocks did not run: %+v", run)
				}
				up := scalar(t, p.Dir, "ebs/loss_up/block=deal_7")
				if got := scalar(t, p.Dir, "ebs/lapc_if_up/block=deal_7"); math.Abs(got-up*.10/.40) > 1e-9*math.Max(1, math.Abs(got)) {
					t.Fatalf("LapC if up %g, want loss %g × 0.10 / 0.40", got, up)
				}
				if up == expectedResults(t, filepath.Dir(model.Projection))["lapse_loss_up"] {
					t.Fatal("the default up shock gave the 0.25 shock's loss")
				}
				return
			}
			if len(run.Open) != 1 {
				t.Fatalf("sigma requirements: %+v", run.Open)
			}
			if !ok || value == nil || value.(*compile.Result).NotComputed == "" {
				t.Fatal("no missing LapC marker")
			}
			if requirement := readText(t, filepath.Join(p.Dir, RequirementsFile)); !strings.Contains(requirement, "lapse_sigma") {
				t.Fatal(requirement)
			}
		})
	}
}
