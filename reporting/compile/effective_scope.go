package compile

import (
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// ScopeMembers are actual expanded membership, independent of whether any
// setting varies by member. Explicit none has empty lists and Empty true.
type ScopeMembers struct {
	Entities, Blocks []string
	All, Empty       bool
}

func setupScopeForStructure(setup reporting.Setup, regime string, st *projection.Structure, top scope) (scope, error) {
	if out := setup.LinesOutOfScope(regime); len(out) > 0 {
		// The lines the valuation file marks out of the basis's scope
		// (IF1a §4.1): left out of every step.
		top = top.intersect(scope{outLines: out})
	}
	selected, ok := setup.Scope[regime]
	if len(setup.HeldElsewhere) > 0 && st != nil {
		// An entity an earlier valuation on the basis lists is left out
		// here (EB2a §5, P4): the valuation's entities less those.
		names := selected.Entities
		if !ok || names == nil {
			names = nil
			for _, e := range st.Entities {
				names = append(names, e.Name)
			}
		}
		kept := []string{}
		for _, n := range names {
			if _, held := setup.HeldElsewhere[n]; !held {
				kept = append(kept, n)
			}
		}
		selected, ok = reporting.BasisScope{Entities: kept}, true
	}
	if !ok || selected.Entities == nil {
		// All entities: every declared entity, never the lines in none
		// (ST1a).
		return withoutNoEntity(st, top), nil
	}
	if st == nil {
		return top, fmt.Errorf("scope: %s: the model has no entities", regime)
	}
	for _, name := range selected.Entities {
		if !slices.ContainsFunc(st.Entities, func(e projection.Entity) bool { return e.Name == name }) {
			return top, fmt.Errorf("scope: %s: unknown entity %s", regime, name)
		}
	}
	lines := []string{}
	for _, block := range st.Blocks {
		if slices.Contains(selected.Entities, block.Entity) {
			lines = append(lines, block.Lines...)
		}
	}
	return top.intersect(scope{lines: lines, empty: len(lines) == 0}), nil
}

// noEntityLines are the lines in no entity (the unassigned block of a model
// of two or more entities, ST1a), in block order; nil for none.
func noEntityLines(st *projection.Structure) []string {
	if st == nil {
		return nil
	}
	var out []string
	for i := range st.Blocks {
		if st.Blocks[i].InNoEntity() {
			out = append(out, st.Blocks[i].Lines...)
		}
	}
	return out
}

// withoutNoEntity is top less the lines in no entity: top itself when there
// are none.
func withoutNoEntity(st *projection.Structure, top scope) scope {
	if len(noEntityLines(st)) == 0 {
		return top
	}
	lines := []string{}
	for _, block := range st.Blocks {
		if !block.InNoEntity() {
			lines = append(lines, block.Lines...)
		}
	}
	return top.intersect(scope{lines: lines, empty: len(lines) == 0})
}

// EffectiveScope uses the compiler's scope parser and setup selection. Supply
// declared lines for product scopes (available from projection.Settings); no
// policy or assumption file is read. The snapshot inspector supplies them too.
func EffectiveScope(setup reporting.Setup, p *plan.Plan, st *projection.Structure, declared ...[]projection.Line) (ScopeMembers, error) {
	out := ScopeMembers{Entities: []string{}, Blocks: []string{}, Empty: true}
	settings, err := resolveSettings(p, setup.Settings[p.Regime], nil, nil)
	if err != nil {
		return out, err
	}
	top, _, err := parseScope(p.Scope, withoutMemberSettings(p, settings))
	if err != nil {
		return out, err
	}
	top, err = setupScopeForStructure(setup, p.Regime, st, top)
	if err != nil {
		return out, err
	}
	if st == nil || top.empty {
		return out, nil
	}
	lines := []projection.Line{}
	if len(declared) > 0 {
		lines = declared[0]
	} else {
		if top.products != nil {
			return out, fmt.Errorf("scope: %s: declared line types are needed for product scope", p.Regime)
		}
		for _, block := range st.Blocks {
			for _, name := range block.Lines {
				lines = append(lines, projection.Line{Name: name})
			}
		}
	}
	entities := map[string]bool{}
	for _, block := range st.Blocks {
		if slices.ContainsFunc(lines, func(line projection.Line) bool { return slices.Contains(block.Lines, line.Name) && top.keepsLine(line) }) {
			out.Blocks = append(out.Blocks, block.Name)
			entities[block.Entity] = true
		}
	}
	for _, entity := range st.Entities {
		if entities[entity.Name] {
			out.Entities = append(out.Entities, entity.Name)
		}
	}
	out.Empty = len(out.Blocks) == 0
	// All: every block of an entity (the blocks in no entity are never in
	// a basis's scope, ST1a).
	inEntity := 0
	for i := range st.Blocks {
		if !st.Blocks[i].InNoEntity() {
			inEntity++
		}
	}
	out.All = len(out.Blocks) == inEntity && !out.Empty
	return out, nil
}
