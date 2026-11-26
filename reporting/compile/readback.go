package compile

import "github.com/actuarigo/actuarigo/internal/rungraph"

// Shared wire types are declared below the compiler so output codecs do not
// depend on reporting or duplicate deterministic computation evidence.
type SolverReadback = rungraph.SolverReadback
type CostOfCapitalReadback = rungraph.CostOfCapitalReadback

// RunOffTerminal is portable evidence produced by an actual asset solve.
type RunOffTerminal = rungraph.RunOffTerminal
