package compile

// The balances step kind's nodes (VB01_7b): the compiler names them and
// their dependencies; the runtime the period registers (Inputs.Balances,
// reporting/period/balances.go) keys and runs them.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// balancesNode adds a balances step's member: a read keyed on the opening,
// or a write over the steps it names.
func (c *compiler) balancesNode(fs *fstep, m, unit string, emit emitter) (string, error) {
	id := nodeID(fs, m)
	ba := fs.s.Balances
	if len(ba.Read) > 0 {
		key, run, why := c.in.Balances.Read(BalancesRead{Basis: fs.b.name, Step: fs.id, Member: m, Names: slices.Clone(ba.Read), Opening: ba.Opening})
		if why != "" {
			c.requireInput(fs, why)
			c.affects(fs, []string{id})
			return emit(missingNode(id, fs.missing))
		}
		return emit(rungraph.Node{ID: id, Key: gated(fs, key), Deps: c.deps(fs, m, unit), Run: run})
	}
	// A write reads of:, else the steps its names are.
	refs := fs.s.Of
	if len(refs) == 0 {
		refs = ba.Write
	}
	var groups []string
	names := slices.Clone(ba.Write)
	deps := c.deps(fs, m, unit)
	for _, r := range refs {
		if slices.Contains(names, r) && c.inactiveBalanceSource(fs, m, r) {
			names = slices.DeleteFunc(names, func(name string) bool { return name == r })
			continue
		}
		ids, ok := c.depsOne(fs, m, r, unit)
		if !ok {
			c.requireInput(fs, fmt.Sprintf("balance %s is written from step %s, which the plan does not have (or a when turned off)", r, r))
			c.affects(fs, []string{id})
			return emit(missingNode(id, fs.missing))
		}
		groups = append(groups, ids...)
		for _, d := range ids {
			if e, _, ok := cutToken(d); ok {
				d = e
			}
			deps = append(deps, d)
		}
	}
	w := BalancesWrite{Basis: fs.b.name, Step: fs.id, Member: m, Names: names, Kinds: ba.Kinds, Entities: map[string]string{}}
	w.Notice = OutputNotice(fs.b.plan) // the US stat basis's balances carry its notice (US4, P10)
	if st := c.model.Structure(); st != nil {
		for _, b := range st.Blocks {
			w.Entities[b.Name] = b.Entity
		}
		if len(st.Entities) == 1 {
			w.Entity = st.Entities[0].Name
		}
	}
	w.Sources = func(in rungraph.Inputs) ([]Sourced, string) {
		var out []Sourced
		for _, d := range resolveIDs(in, groups) {
			if _, ok := in[d].(rungraph.NotNeededOutput); ok {
				continue
			}
			r, why := result(in[d])
			if why != "" {
				return nil, why
			}
			for _, s := range r.Scalars {
				out = append(out, Sourced{Node: d, Scalar: s})
			}
		}
		return out, ""
	}
	return emit(rungraph.Node{ID: id, Deps: dedup(deps), Run: c.in.Balances.Write(w)})
}

// inactiveBalanceSource proves the named source is inapplicable. Empty
// outputs, unknown sources, undecided gates and failed active inputs are
// deliberately not evidence for omitting a ledger row.
func (c *compiler) inactiveBalanceSource(fs *fstep, member, ref string) bool {
	source, part := c.refStep(fs, ref)
	if source != nil && part == "" && source.scope.chapter != "" && source.s.Per != "" && len(source.members) == 0 && !source.dropped {
		return true // a chapter no record of the model falls in values no member (US2b)
	}
	if source == nil || part != "" || source.s.WhenExpr == nil {
		return false
	}
	if source.dropped {
		return true
	} // decide only drops a proven false when.
	kind, _, _ := strings.Cut(member, "=")
	if source.s.Per != kind || !source.memberWhen {
		return false
	}
	reads, _ := source.s.WhenExpr.Refs()
	local, why := c.settingsForMemberReads(source, member, reads)
	if why != "" {
		return false
	}
	value, known := evalMemberWhen(source.s.WhenExpr, local.settings)
	return known && !value
}

// MemberOwner is the level and owner of member m's scalars (VB01_13b): the
// one rule scale, pv_at_curve, compose and the balances runtime share.
// block=B is block B; entity=E is entity E; unit=U is entity-level, owned
// by the unit U; any other member (stress=X) or none is entity-level with
// no owner.
func MemberOwner(m string) (runner.Level, string) {
	kind, owner, _ := strings.Cut(m, "=")
	switch kind {
	case "block":
		return runner.LevelBlock, owner
	case "entity", "unit":
		return runner.LevelEntity, owner
	}
	return runner.LevelEntity, ""
}

// MemberOf is the member a node ID names in its last part ("unit=u",
// "block=b", "entity=e"), "" when none.
func MemberOf(nodeID string) string {
	parts := strings.Split(nodeID, "/")
	last := parts[len(parts)-1]
	for _, k := range []string{"unit=", "block=", "entity="} {
		if strings.HasPrefix(last, k) {
			return last
		}
	}
	return ""
}

// OutputNotice is the notice a basis's output files open with (balances.csv,
// movements.csv): its plan's unvetted note for a basis with a rule table
// (the US stat basis, P10), "" otherwise.
func OutputNotice(p *plan.Plan) string {
	if unvetted, note := p.Notice(); unvetted && p.Methods != nil {
		return note
	}
	return ""
}
