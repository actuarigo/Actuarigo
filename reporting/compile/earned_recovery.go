package compile

import (
	"fmt"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// solveRecovery resolves only the declared generic method. The runner owns
// every pass budget, recovery operation and raw settlement criterion.
func solveRecovery(s *plan.Solve) (runner.EarnedRecovery, string) {
	if s == nil {
		return runner.EarnedRecoveryNone, ""
	}
	raw, set := s.Args["earned_recovery"]
	if !set {
		return runner.EarnedRecoveryNone, ""
	}
	value, ok := raw.(string)
	if !ok {
		return runner.EarnedRecoveryNone, "earned_recovery must name a supported method"
	}
	mode, err := runner.ParseEarnedRecovery(value)
	if err != nil {
		return runner.EarnedRecoveryNone, fmt.Sprintf("earned_recovery: %v", err)
	}
	return mode, ""
}

// actualRecoveryReadback copies observations from the runner without
// replacing an absent comparison with a measured zero.
func actualRecoveryReadback(actual *runner.EarnedRecoveryReadback) *rungraph.EarnedRecoveryReadback {
	if actual == nil {
		return nil
	}
	out := &rungraph.EarnedRecoveryReadback{Declared: actual.Declared, Used: actual.Used, Passes: actual.Passes, InitialPasses: actual.InitialPasses, RecoveryPasses: actual.RecoveryPasses}
	if raw := actual.RawResidual; raw != nil {
		out.RawResidual = &rungraph.EarnedResidualReadback{MaximumAnnualRateDifference: raw.MaximumAnnualRateDifference, Month: raw.Month}
	}
	return out
}
