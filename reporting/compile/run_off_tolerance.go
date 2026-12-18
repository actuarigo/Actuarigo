package compile

import (
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// SolveToleranceArg is a run-off or sufficiency solve's argument naming its
// tolerance (PF3, D9): an amount in the run's currency units the least
// month-end asset value must come within of 0 for each scenario's solve to
// stop; a number, or setting.<name> read from the step's settings (the EBS
// plan's solve_tolerance, blank 1,000 by its default:).
const SolveToleranceArg = "tolerance"

// toleranceAtOrBelowZero is what a tolerance of 0 or less is run as: one
// cent (decided 2026-11-24). Silently: it is not refused, raises no note and
// is not read as blank.
const toleranceAtOrBelowZero = 0.01

// runOffTolerance is the step's solve tolerance: 0 (the solve's own half a
// cent, assets.RunOff) when the solve has no tolerance argument or its
// setting holds no value; 0.01 for a value of 0 or less; else the value.
// given is whether the argument is there: the tolerance is then in the
// solve's key. A value that is not a finite number is an error, and so is
// the argument on a target other than run_off or sufficiency (the collar's
// tolerance is its own, VM-20).
func runOffTolerance(fs *fstep, sv *plan.Solve) (tol float64, given bool, err error) {
	if sv == nil {
		return 0, false, nil
	}
	v, set := sv.Args[SolveToleranceArg]
	if !set || v == nil {
		return 0, false, nil
	}
	if sv.Target != "run_off" && sv.Target != "sufficiency" {
		return 0, true, fmt.Errorf("solve: %s: a %s solve takes no tolerance (only run_off and sufficiency do)", SolveToleranceArg, sv.Target)
	}
	what := SolveToleranceArg
	if s, ok := v.(string); ok {
		name, isSetting := strings.CutPrefix(s, "setting.")
		if !isSetting {
			return 0, true, fmt.Errorf("solve: %s: %q is not a number or setting.<name>", SolveToleranceArg, s)
		}
		if _, declared := settingDecls(fs.p)[name]; !declared {
			return 0, true, fmt.Errorf("solve: %s: setting %s is not declared", SolveToleranceArg, name)
		}
		what = "setting " + name
		if v, set = fs.settings[name]; !set || v == nil {
			return 0, true, nil
		}
	}
	x, ok := yamlx.YAMLNumber(v)
	if !ok {
		return 0, true, fmt.Errorf("%s: %v is not a finite number", what, v)
	}
	if x <= 0 {
		x = toleranceAtOrBelowZero
	}
	return x, true, nil
}
