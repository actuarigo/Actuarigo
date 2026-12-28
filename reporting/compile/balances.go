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
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// balancesNode adds a balances step's member: a read keyed on the opening,
// or a write over the steps it names.
func (c *compiler) balancesNode(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	unit := ""
	if u != nil {
		unit = u.name
	}
	id := nodeID(fs, m)
	ba := fs.s.Balances
	if len(ba.Read) > 0 {
		key, run, why := c.in.Balances.Read(BalancesRead{Basis: fs.b.name, Step: fs.id, Member: m, Names: slices.Clone(ba.Read), Opening: ba.Opening})
		if why != "" {
			c.requireInput(fs, why)
			c.affects(fs, []string{id})
			return emit(missingNode(id, fs.missing))
		}
		if newNames := absentIsNew(fs.b.plan, ba); len(newNames) > 0 {
			// The opening read, then the node that gives a unit with no
			// such curve this close's (IF2a §4.1).
			read, err := emit(rungraph.Node{ID: id + "/opening", Key: gated(fs, key), Deps: c.deps(fs, m, unit), Run: run})
			if err != nil {
				return "", err
			}
			return c.lockedCurveNode(fs, m, u, id, read, newNames, emit)
		}
		return emit(rungraph.Node{ID: id, Key: gated(fs, key), Deps: c.deps(fs, m, unit), Run: run})
	}
	if why := c.withheldChapter(fs); why != "" {
		c.requireWithheld(fs, why, id)
		return emit(missingNode(id, why))
	}
	// A write reads of:, else the steps its names are.
	refs := fs.s.Of
	if len(refs) == 0 {
		refs = ba.Write
	}
	var groups []string
	var parts []string // the part each of a ref's ids reads ("" for none)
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
		part := ""
		if t, p := c.refStep(fs, r); t != nil {
			if ra, known := ifrs17RAPart(t, p); ra && known || unitCSMPart(t, p) {
				part = p
			}
		}
		for range ids {
			parts = append(parts, part)
		}
		for _, d := range ids {
			if e, _, ok := cutToken(d); ok {
				d = e
			}
			deps = append(deps, d)
		}
	}
	w := BalancesWrite{Basis: fs.b.name, Step: fs.id, Member: m, Names: names, Kinds: ba.Kinds, Entities: map[string]string{}, NoneOK: c.cededUnitsOnly(fs, refs)}
	w.Notice = OutputNotice(fs.b.plan) // the US stat basis's balances carry its notice (US4, P10)
	if !w.NoneOK && c.writesUnits(fs, refs) {
		w.NoUnits = IFRS17NoCohortsText
	}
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
		for i, g := range groups {
			for _, d := range resolveIDs(in, []string{g}) {
				if _, ok := in[d].(rungraph.NotNeededOutput); ok {
					continue
				}
				r, why := result(in[d])
				if why != "" {
					return nil, why
				}
				if parts[i] == IFRS17CSMPart && r != nil && r.IFRS17CSM == nil {
					continue // the CSM step's part nodes, fed under its unit prefix too
				}
				// A part node (<step>.<part>) is its member's: its node
				// without the part names the member.
				node := d
				if parts[i] != "" {
					node = strings.TrimSuffix(d, "/"+parts[i])
				}
				for _, s := range r.Scalars {
					out = append(out, Sourced{Node: node, Scalar: s, Ref: r.Refs[s.Name]})
				}
			}
		}
		return out, ""
	}
	return emit(rungraph.Node{ID: id, Deps: dedup(deps), Run: c.in.Balances.Write(w)})
}

// inactiveBalanceSource proves the named source is inapplicable. Empty
// outputs, unknown sources, undecided gates and failed active inputs are
// deliberately not evidence for omitting a ledger row.
func (c *compiler) inactiveBalanceSource(fs *fstep, scopeMember, ref string) bool {
	source, part := c.refStep(fs, ref)
	if source != nil && part == "" {
		if source.scope.chapter != "" && source.s.Per != "" && len(source.members) == 0 && !source.dropped {
			return true // a chapter no record of the model falls in values no member (US2b)
		}
		if source.s.Kind == plan.KindCompose && len(source.members) > 0 &&
			!slices.ContainsFunc(source.members, func(m member) bool { return c.missingLegacyPayoutNote(source, m.name) == "" }) {
			return true // every member of this balance is counted as not valued
		}
	}
	if source == nil || part != "" || source.s.WhenExpr == nil {
		return false
	}
	if source.dropped {
		return true
	} // decide only drops a proven false when.
	kind, _, _ := strings.Cut(scopeMember, "=")
	if source.s.Per != kind || !source.memberWhen {
		return false
	}
	reads, _ := source.s.WhenExpr.Refs()
	local, why := c.settingsForMemberReads(source, scopeMember, reads)
	if why != "" {
		return false
	}
	value, known := evalMemberWhen(source.s.WhenExpr, local.settings)
	return known && !value
}

// MemberOwner is the level and owner of member m's scalars (VB01_13b): the
// one rule scale, pv_at_curve, compose and the balances runtime share.
// block=B is block B; entity=E is entity E; line=L is line L; unit=U is
// entity-level, owned by the unit; any other
// member (stress=X) or none is entity-level with no owner.
func MemberOwner(m string) (runner.Level, string) {
	kind, owner, _ := strings.Cut(m, "=")
	switch kind {
	case "block":
		return runner.LevelBlock, owner
	case "entity", "unit":
		return runner.LevelEntity, owner
	case "line":
		return runner.LevelLine, owner
	}
	return runner.LevelEntity, ""
}

// MemberOf is the member a node ID names in its last part ("unit=u",
// "block=b", "entity=e", "line=l", "portfolio=p"), "" when none.
func MemberOf(nodeID string) string {
	parts := strings.Split(nodeID, "/")
	last := parts[len(parts)-1]
	for _, k := range []string{"unit=", "block=", "entity=", "line=", "portfolio="} {
		if strings.HasPrefix(last, k) {
			return last
		}
	}
	return ""
}

// NodeOfMember reports whether a node ID ends with member (unit=u,
// block=b, entity=e): MemberOf's member, or a member whose name holds a
// slash, as a unit of a grouping keyed on more than one field does
// ("unit=spia/female").
func NodeOfMember(nodeID, member string) bool {
	return MemberOf(nodeID) == member || strings.HasSuffix(nodeID, "/"+member)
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

// writesUnits reports whether an IFRS 17 balances write reads a step per
// unit of the issued contracts' rule set: with no cohort it has no source
// of those names (BalancesWrite.NoUnits).
func (c *compiler) writesUnits(fs *fstep, refs []string) bool {
	if fs.b.plan.Regime != reporting.IFRS17Regime {
		return false
	}
	for _, r := range refs {
		t, _ := c.refStep(fs, r)
		if t == nil || t.unit == "" {
			continue
		}
		if e := c.expanders[expanderKey(t)]; e != nil && e.groupStep != nil && !e.groupStep.scope.ceded {
			return true
		}
	}
	return false
}

// cededUnitsOnly reports whether every ref is a step per unit of a rule
// set whose grouping step keeps ceding lines only (scope ceded: true):
// such a write has nothing to write when no line cedes.
func (c *compiler) cededUnitsOnly(fs *fstep, refs []string) bool {
	for _, r := range refs {
		t, _ := c.refStep(fs, r)
		if t == nil || t.unit == "" {
			return false
		}
		e := c.expanders[expanderKey(t)]
		if e == nil || e.groupStep == nil || !e.groupStep.scope.ceded {
			return false
		}
	}
	return len(refs) > 0
}
