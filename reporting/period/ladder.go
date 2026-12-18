package period

import (
	"fmt"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// The analysis of change inside a period's run (VB01_11b). This package
// cannot import reporting/aoc (aoc imports it), so the ladder is a hook:
// Options.Ladder, an interface reporting/aoc implements (aoc.Runner) and
// the command that opens the periods passes in explicitly. No init()-time
// registry; with no hook a period's run has no analysis of change.

// MovementsFile is the analysis of change's table in a period folder,
// written by a run whose bases' plans declare movements (the ladder
// hook's), signed with the period and compared by Verify.
const MovementsFile = "movements.csv"

// LadderRunner builds a period's analysis of change in its run.
type LadderRunner interface {
	// Ladder checks the bases' ladder settings (aoc_order,
	// aoc_full_components: a bad value is a requirement naming the setting,
	// never an error) and, when the base has a signed prior, adds each
	// basis's rungs (a basis whose plan declares movements) to the base's
	// graph, before it is executed. An error stops the run.
	Ladder(base *LadderBase) (*LadderPlan, error)
}

// LadderBase is a period's base valuation as its run compiled it: what a
// ladder is built on.
type LadderBase struct {
	Period *Period
	// Prior is the signed prior period the opening reads (signedPrior: the
	// close the run used, when it is the prior's current one); nil for a
	// first period, a one-off valuation, one opened from an import, a run
	// on no close or on a re-opened prior's last signed close (no prior
	// results to open from: no ladder).
	Prior *Period
	// Inputs are the run's inputs (inputs.csv as the run took it).
	Inputs []Input
	// Graph is the base's graph, with its compiled nodes; the rungs are
	// added to it, so a rung's node sharing a key with the base is that
	// node.
	Graph        *rungraph.Graph
	Requirements compile.Requirements
	// Model, Setup, Plans and Files are the base's, loaded from Dir (the
	// inputs materialized for the run).
	Model *runner.Model
	Setup reporting.Setup
	Plans []*plan.Plan
	Files map[string][]string
	Dir   string
	// Work is a scratch folder for the rungs' inputs, removed after the
	// run.
	Work string
	// StoreDir is the blob store the inputs are in (rolled files are put
	// there); LCFStore the LCF store the rungs' runs read and write, ""
	// for none (Verify: every line projects).
	StoreDir, LCFStore string
	Workers            int
	Version            string
	// Balances is the period's balances runtime (its opening).
	Balances compile.BalancesRuntime
	// Deferred are the close's steps that read the analysis of change
	// (IF1b): a hook that adds rungs finishes them after (Finish, with
	// each basis's rungs) and returns the close's requirements in
	// LadderPlan.Close; one that does not leaves them to the period, which
	// finishes them with every rung read absent.
	Deferred *compile.Deferred
}

// LadderPlan is what a ladder hook added to a period's graph.
type LadderPlan struct {
	// Readback describes the actual compiled rung inputs before execution.
	Readback []LadderReadback

	// Requirements are the ladder's at compile: bad ladder settings and
	// the rungs' own compile requirements.
	Requirements compile.Requirements
	// Close are the close's own requirements once the hook finished the
	// deferred steps (LadderBase.Deferred), the base's they replace; nil
	// when it did not.
	Close *compile.Requirements
	// Finish reads the executed graph's report: the movements table and
	// its defects, and the rungs' costs. Nil when no basis has a ladder.
	Finish func(rep *rungraph.Report) (*LadderResult, error)
}

// LadderResult is a ladder's outcome after the graph ran.
type LadderResult struct {
	// Readback adds actual component levels and deterministic key-difference costs.
	Readback []LadderReadback

	// Movements is movements.csv's bytes, nil when no basis has a ladder.
	Movements []byte
	// Defects are the components whose table does not reconcile:
	// requirements that block sign-off.
	Defects []compile.MissingInput
	// Log is the rungs' costs for run_log.txt (aoc.CostText).
	Log string
}

// signedPrior is the prior period a run's ladder opens from: the close
// the run's opening used (prior_signed, VB01_11e's closeOf), when that is
// the prior's current close, read from its signed folder. The ladder reads
// the prior's whole signed folder (results, inputs, model), so with no
// close, or with the prior's last signed close (a re-opened prior: only its
// balances and groups were kept), there is no ladder and why says so, for
// the run log. A restated prior read by Verify is no longer the close the
// period used: no ladder, and Verify reports movements.csv as differing.
func (f *Folder) signedPrior(meta *File) (*Period, string, error) {
	if none(meta.Prior) {
		return nil, "", nil
	}
	if meta.PriorSigned == "" {
		return nil, fmt.Sprintf("analysis of change: none: the run used no close of the prior period %s (not signed)", meta.Prior), nil
	}
	c, err := f.closeOf(meta.Prior, false)
	if err != nil {
		return nil, "", err
	}
	if c.dir == "" || c.signed != meta.PriorSigned {
		return nil, fmt.Sprintf("analysis of change: none: the run used the prior period %s's close SIGNED %s, which is not its current signed close (re-opened or restated): the ladder opens only on the prior's signed folder", meta.Prior, meta.PriorSigned), nil
	}
	meta2, err := readMeta(c.dir)
	if err != nil {
		return nil, "", err
	}
	return &Period{Dir: c.dir, Date: meta.Prior, Meta: meta2, f: f}, "", nil
}
