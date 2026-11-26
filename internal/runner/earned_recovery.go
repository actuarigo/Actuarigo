package runner

import "fmt"

// EarnedRecovery is an explicit recovery method for a block's earned-rate
// fixed-point iteration. The zero value preserves the original solve.
type EarnedRecovery uint8

const (
	EarnedRecoveryNone EarnedRecovery = iota
	EarnedRecoveryMidpointAfterLimit
)

const (
	earnedRecoveryNoneName     = "none"
	earnedRecoveryMidpointName = "midpoint_after_limit"
	maxRecoveredEarnedPasses   = 32
)

// ParseEarnedRecovery parses the optional solve argument. It never enables a
// recovery method by default.
func ParseEarnedRecovery(value string) (EarnedRecovery, error) {
	switch value {
	case "", earnedRecoveryNoneName:
		return EarnedRecoveryNone, nil
	case earnedRecoveryMidpointName:
		return EarnedRecoveryMidpointAfterLimit, nil
	default:
		return EarnedRecoveryNone, fmt.Errorf("earned_recovery %q: want %s or %s", value, earnedRecoveryNoneName, earnedRecoveryMidpointName)
	}
}

// RecoveryIdentity identifies the engine's declared method in a solve key.
// Callers omit this dependency for the original, undeclared method.
func RecoveryIdentity(mode EarnedRecovery) string {
	switch mode {
	case EarnedRecoveryNone:
		return earnedRecoveryNoneName
	case EarnedRecoveryMidpointAfterLimit:
		return fmt.Sprintf("%s:first=%d,total=%d,next=used/2+raw/2:fresh:accept=max_abs(raw-used)<=%.17g:all_scenarios,net,gross,months:inner_roots_settled", earnedRecoveryMidpointName, maxEarnedPasses, maxRecoveredEarnedPasses, earnedTolerance)
	default:
		return fmt.Sprintf("invalid earned recovery %d", mode)
	}
}

// EarnedRecoveryReadback records the actual execution of a declared method.
// Undeclared solves have no readback; a declared but unused method is explicit.
type EarnedRecoveryReadback struct {
	// RawResidual is the observed final raw portfolio-vs-used comparison.
	// Nil means no comparison; an observed zero has a non-nil zero value.
	RawResidual                           *EarnedResidualReadback
	Declared                              string
	Used                                  bool
	Passes, InitialPasses, RecoveryPasses int
}

// EarnedResidualReadback retains the actual maximum across all scenarios,
// net/gross paths and months. Month is one-based for a positive maximum;
// an observed all-zero comparison has no binding month and retains zero.
type EarnedResidualReadback struct {
	MaximumAnnualRateDifference float64
	Month                       int
}

func earnedRecoveryReadback(mode EarnedRecovery, passes int, rawKnown bool, move float64, month int) *EarnedRecoveryReadback {
	if mode == EarnedRecoveryNone {
		return nil
	}
	out := &EarnedRecoveryReadback{Declared: earnedRecoveryMidpointName, Used: passes > maxEarnedPasses, Passes: passes, InitialPasses: min(passes, maxEarnedPasses), RecoveryPasses: max(passes-maxEarnedPasses, 0)}
	if rawKnown {
		out.RawResidual = &EarnedResidualReadback{MaximumAnnualRateDifference: move, Month: month}
	}
	return out
}

// midpointEarnedPaths owns fresh outer and inner slices. Neither the used
// projection paths nor the raw portfolio paths are modified or published as
// averaged results; only the next liability projection reads these guesses.
func midpointEarnedPaths(used, raw [][]float64) [][]float64 {
	next := make([][]float64, len(used))
	for i := range used {
		next[i] = make([]float64, len(used[i]))
		for t := range used[i] {
			next[i][t] = used[i][t]/2 + raw[i][t]/2
		}
	}
	return next
}
