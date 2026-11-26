package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// ebsTolerance is one close of the EBS fixture with the valuation's
// solve_tolerance set to setting ("" blank); with noArg, on a copy of the
// plan whose run-off solves take no tolerance argument: the build before
// PF3. Its deal_7 results, and the run-off solves' trials per scenario.
type ebsTolerance struct {
	values map[string]float64
	trials float64 // per scenario, the base solve's
	tol    float64 // the tolerance the base solve stopped at
}

var ebsToleranceNodes = []string{"ebs/bel/block=deal_7", "ebs/lapse/stress=lapse_up/block=deal_7", "ebs/lapse/stress=lapse_down/block=deal_7",
	"ebs/lapc/block=deal_7", "ebs/rm/block=deal_7", "ebs/tp/block=deal_7", "ebs/rm_entity/entity=reinsurer_a", "ebs/tp_entity/entity=reinsurer_a"}

func ebsCloseAt(t *testing.T, setting string, noArg bool) ebsTolerance {
	t.Helper()
	model, setup, dir := ebsFixture(t)
	setupFile := filepath.Join(dir, "reporting/setup.yaml")
	if noArg {
		planFile := ebsPlanFolder(t, dir)
		raw := readText(t, planFile)
		next := strings.ReplaceAll(raw, ", tolerance: setting.solve_tolerance}", "}")
		if strings.Count(raw, "tolerance: setting.solve_tolerance") != 2 || strings.Contains(next, "tolerance: setting.") {
			t.Fatal("the plan's run-off steps no longer name the solve tolerance")
		}
		write(t, planFile, next)
	}
	if setting != "" {
		raw := readText(t, setupFile)
		write(t, setupFile, strings.Replace(raw, "settings:\n", "settings:\n  solve_tolerance: "+setting+"\n", 1))
	}
	var err error
	if noArg || setting != "" {
		if setup, err = LoadValuation(mustSettings(t, model.Projection), ""); err != nil {
			t.Fatal(err)
		}
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("EBS run at %q: %+v %v", setting, run, err)
	}
	out := ebsTolerance{values: map[string]float64{}}
	for _, id := range ebsToleranceNodes {
		out.values[id] = scalar(t, p.Dir, id)
	}
	solved := reportResult(t, run.Report, "ebs/bel_sba/block=deal_7")
	if solved.Solve == nil || !solved.Solve.Settled || len(solved.Solve.Scenarios) == 0 {
		t.Fatalf("the base solve at %q: %+v", setting, solved.Solve)
	}
	out.trials = float64(solved.Solve.Iterations) / float64(len(solved.Solve.Scenarios))
	out.tol = solved.Solve.Tolerance
	return out
}

func (a ebsTolerance) equal(b ebsTolerance) bool {
	for _, id := range ebsToleranceNodes {
		if a.values[id] != b.values[id] {
			return false
		}
	}
	return true
}

// TestEBSSolveToleranceAtOrBelowZero (PF3 test 4, decided
// 2026-11-24): a valuation with the tolerance 0, and one with a negative
// tolerance, each equal one with 0.01 to the last digit, and neither
// equals one with the setting blank (1,000); 1,000 typed equals blank.
func TestEBSSolveToleranceAtOrBelowZero(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	cent := ebsCloseAt(t, "0.01", false)
	blank := ebsCloseAt(t, "", false)
	if cent.tol != 0.01 || blank.tol != 1000 {
		t.Fatalf("tolerances %v and %v", cent.tol, blank.tol)
	}
	for _, setting := range []string{"0", "-250"} {
		got := ebsCloseAt(t, setting, false)
		if got.tol != 0.01 || !got.equal(cent) {
			t.Errorf("%s: tolerance %v, %v; 0.01: %v", setting, got.tol, got.values, cent.values)
		}
	}
	if cent.equal(blank) {
		t.Error("0.01 equals blank")
	}
	if typed := ebsCloseAt(t, "1000", false); !typed.equal(blank) {
		t.Errorf("1,000 typed %v, blank %v", typed.values, blank.values)
	}
}

// TestEBSSolveToleranceHalfCent (PF3 test 5): the setting at 0.005 equals
// the build before PF3 (the plan's run-off solves told no tolerance) to the
// last digit: only the tolerance moves the numbers.
func TestEBSSolveToleranceHalfCent(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	half := ebsCloseAt(t, "0.005", false)
	before := ebsCloseAt(t, "", true)
	if half.tol != 0.005 || before.tol != 0.005 || !half.equal(before) {
		t.Errorf("0.005 (%v): %v; before PF3 (%v): %v", half.tol, half.values, before.tol, before.values)
	}
	if half.trials != before.trials {
		t.Errorf("trials per scenario %v and %v", half.trials, before.trials)
	}
}

// TestEBSSolveToleranceRange (PF3 tests 6 and 7): the setting at 1 and at
// 1,000,000 both run, and the trials per scenario fall as it rises; at
// blank (1,000) the risk margin is computed on a block whose run-off ended
// within the tolerance, not "not computed".
func TestEBSSolveToleranceRange(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	one := ebsCloseAt(t, "1", false)
	blank := ebsCloseAt(t, "", false)
	million := ebsCloseAt(t, "1000000", false)
	t.Logf("trials per scenario: 1 %v, 1,000 %v, 1,000,000 %v", one.trials, blank.trials, million.trials)
	if !(one.trials >= blank.trials && blank.trials >= million.trials && one.trials > million.trials) {
		t.Errorf("trials per scenario do not fall as the tolerance rises: 1 %v, 1,000 %v, 1,000,000 %v", one.trials, blank.trials, million.trials)
	}
	if rm := blank.values["ebs/rm/block=deal_7"]; !(rm > 0) {
		t.Errorf("the risk margin at 1,000: %v", rm)
	}
}

func mustSettings(t *testing.T, proj string) projection.Settings {
	t.Helper()
	s, err := projection.LoadSettings(proj)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
