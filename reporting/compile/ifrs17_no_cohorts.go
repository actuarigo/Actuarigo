package compile

// An IFRS 17 close that would form no cohorts says why, in plain words,
// never a blank reason or a later balance's error in its place (owner,
// 2026-12-13).

import (
	"errors"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// IFRS17NoCohortsText is the close's one sentence when it formed no
// cohorts of the contracts issued (no record in force, none placed in a
// cohort, or the grouping not computed), in the place of the balances the
// cohorts would have written and of a grouping failure in engine words.
const IFRS17NoCohortsText = "The close formed no cohorts, so no contract is valued under IFRS 17."

// groupingFailure is a grouping step's reason when its rule set or the run
// a result part reads cannot be set up: the requirement compile recorded
// for it, else (IFRS 17) a reserve method's own refusal or the close's one
// sentence on forming no cohorts, never the engine's words or a blank
// (owner, 2026-12-13), else the error itself.
func (c *compiler) groupingFailure(fs *fstep, err error) string {
	if fs.missing != "" {
		return fs.missing
	}
	if fs.b.plan.Regime != reporting.IFRS17Regime {
		return err.Error()
	}
	var refused reserveRefused
	if errors.As(err, &refused) {
		return refused.text
	}
	return IFRS17NoCohortsText
}

// NoMarketText is a requirement's words when the close names no market
// snapshot (its curves file, on Scenarios and rates, left blank).
const NoMarketText = "no market snapshot is named"

// NoMarketKind is the readback kind of an IFRS 17 close's one line when
// it formed no cohorts because the close names no curves file (its input
// on Scenarios and rates).
const NoMarketKind = "market"

// BlankInput reports whether the requirement is one of the valuation's
// own inputs left blank: a setting (Kind "setting"), or the close's
// curves file (NoMarketText). An IFRS 17 close that forms no cohorts for
// one says that input's own sentence as its one line
// (BlankInputSentence).
func (in MissingInput) BlankInput() bool {
	return in.Kind == "setting" && in.Ref != "" || strings.Contains(in.What, NoMarketText)
}

// IFRS17Grouping is an IFRS 17 basis's grouping of the contracts issued:
// the basis, the prefix of its nodes' IDs, the grouping's node, and
// whether the compile could not set the grouping up (its rule set, or a
// result part it reads, for any cause).
type IFRS17Grouping struct {
	Basis, Nodes, Node string
	NotSetUp           bool
	// Plan is the basis's plan (its labels: BlankInputSentence).
	Plan *plan.Plan
}

// ifrs17Basis records b when it is an IFRS 17 basis whose plan groups
// the contracts issued (a grouping step not of reinsurance held), before
// any of its steps: a close that builds no node for that grouping (its
// scope holds no contract, or its step is turned off) forms no cohorts
// (FormsNoCohorts: no node). A plan with no such step forms none by
// design and is not recorded.
func (c *compiler) ifrs17Basis(b *basis) {
	if b.plan.Regime != reporting.IFRS17Regime || !slices.ContainsFunc(b.plan.Steps, func(st plan.Step) bool {
		return st.Derived != nil && groupingFn(st.Derived.Fn) && st.Scope["ceded"] != true
	}) {
		return
	}
	c.req.IFRS17Groupings = append(c.req.IFRS17Groupings, IFRS17Grouping{Basis: b.name, Nodes: b.prefix + b.name + "/", Plan: b.plan})
}

// ifrs17Grouping records fs, a grouping step whose node is id, when it
// groups an IFRS 17 basis's contracts issued (not reinsurance held).
func (c *compiler) ifrs17Grouping(fs *fstep, id string, notSetUp bool) {
	if c.built {
		return
	}
	if fs.b.plan.Regime != reporting.IFRS17Regime || fs.scope.ceded {
		return
	}
	for i, g := range c.req.IFRS17Groupings {
		if g.Node == id || g.Node == "" && g.Basis == fs.b.name && g.Nodes == fs.b.prefix+fs.b.name+"/" {
			c.req.IFRS17Groupings[i].Node = id
			c.req.IFRS17Groupings[i].NotSetUp = g.NotSetUp || notSetUp
			return
		}
	}
	c.req.IFRS17Groupings = append(c.req.IFRS17Groupings, IFRS17Grouping{Basis: fs.b.name, Nodes: fs.b.prefix + fs.b.name + "/", Node: id, NotSetUp: notSetUp, Plan: fs.b.plan})
}

// FormsNoCohorts reports whether the grouping formed no cohorts, read
// from the outcome, whatever the cause (owner, 2026-12-14): the basis
// made no grouping step, or it could not be set up, or its node failed,
// was skipped, was not computed or formed no unit. A run that has not reached it (a draft's empty report, a node
// pruned for its cached dependants) says nothing.
func (g IFRS17Grouping) FormsNoCohorts(rep *rungraph.Report) bool {
	if g.NotSetUp || g.Node == "" {
		return true
	}
	n, ok := rep.Node(g.Node)
	if !ok {
		return false
	}
	switch n.State {
	case rungraph.Failed, rungraph.Skipped:
		return true
	case rungraph.Done, rungraph.Cached:
		out, ok := rep.Output(g.Node)
		if !ok {
			return false
		}
		r, ok := out.(*Result)
		return ok && (r.NotComputed != "" || len(r.Units) == 0)
	}
	return false
}

// Holds reports whether a requirement or failure of basis on nodes is the
// grouping's basis's: of that basis, or on its nodes only.
func (g IFRS17Grouping) Holds(basis string, nodes []string) bool {
	if basis == g.Basis {
		return true
	}
	return len(nodes) > 0 && !slices.ContainsFunc(nodes, func(id string) bool { return !strings.HasPrefix(id, g.Nodes) })
}
