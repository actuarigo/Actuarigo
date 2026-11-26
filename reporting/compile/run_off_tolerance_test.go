package compile

import (
	"math"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// TestRunOffToleranceSetting (PF3): a run-off solve's tolerance as the plan
// reads it. No argument: 0, the solve's own half a cent, out of the key.
// The setting's value as given; 0 or less one cent, 0.01 (decided
// 2026-11-24), never blank's 1,000; a value that is not a finite number,
// or an undeclared setting, an error.
func TestRunOffToleranceSetting(t *testing.T) {
	p := &plan.Plan{Settings: []plan.SettingDecl{{Name: "solve_tolerance", Kind: "number", Default: 1000}}}
	ref := &plan.Solve{Target: "run_off", Args: map[string]any{SolveToleranceArg: "setting.solve_tolerance"}}
	at := func(settings map[string]any, sv *plan.Solve) (float64, bool, error) {
		return runOffTolerance(&fstep{p: p, settings: settings}, sv)
	}
	for _, sv := range []*plan.Solve{nil, {Target: "run_off"}, {Target: "run_off", Args: map[string]any{"path_timing": "actual"}}} {
		if tol, given, err := at(map[string]any{"solve_tolerance": 250}, sv); tol != 0 || given || err != nil {
			t.Errorf("no argument: %v %v %v", tol, given, err)
		}
	}
	for _, tc := range []struct {
		value any
		want  float64
	}{{1000, 1000}, {250, 250}, {0.005, 0.005}, {1e6, 1e6}, {0.01, 0.01}, {0, 0.01}, {0.0, 0.01}, {-5, 0.01}, {-0.001, 0.01}} {
		tol, given, err := at(map[string]any{"solve_tolerance": tc.value}, ref)
		if tol != tc.want || !given || err != nil {
			t.Errorf("setting %v: %v %v %v, want %v", tc.value, tol, given, err, tc.want)
		}
	}
	if tol, given, err := at(map[string]any{SolveToleranceArg: 0}, &plan.Solve{Target: "run_off", Args: map[string]any{SolveToleranceArg: 40}}); tol != 40 || !given || err != nil {
		t.Errorf("a number in the plan: %v %v %v", tol, given, err)
	}
	for name, tc := range map[string]struct {
		settings map[string]any
		sv       *plan.Solve
	}{
		"not a number": {map[string]any{"solve_tolerance": "lots"}, ref},
		"not finite":   {map[string]any{"solve_tolerance": math.Inf(1)}, ref},
		"not declared": {nil, &plan.Solve{Target: "run_off", Args: map[string]any{SolveToleranceArg: "setting.other"}}},
		"neither":      {nil, &plan.Solve{Target: "run_off", Args: map[string]any{SolveToleranceArg: "a thousand"}}},
		"on a collar":  {nil, &plan.Solve{Target: "collar", Args: map[string]any{SolveToleranceArg: 1000}}},
	} {
		if _, _, err := at(tc.settings, tc.sv); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
