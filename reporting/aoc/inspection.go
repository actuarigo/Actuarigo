package aoc

// These are views of existing engine inputs, component levels and key-diff
// costs. Capturing them performs no valuation, roll or financial arithmetic.
import (
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func inputReadback(current InputSet, prior *InputSet) []period.LadderInput {
	paths := make([]string, 0, len(current.files))
	for path := range current.files {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	out := make([]period.LadderInput, 0, len(paths))
	for _, path := range paths {
		entry := current.files[path]
		roles := slices.Clone(entry.roles)
		slices.Sort(roles)
		changed := false
		if prior != nil {
			old, ok := prior.files[path]
			changed = !ok || old.hash != entry.hash
		}
		out = append(out, period.LadderInput{File: path, Hash: entry.hash, Roles: roles, Changed: changed})
	}
	return out
}

func ladderReadback(p *plan.Plan, rungs []RungGraph, levels []period.LadderLevel, costs []Cost) period.LadderReadback {
	out := period.LadderReadback{Basis: p.Regime, Label: p.Label, Rungs: []period.LadderRung{}}
	mapping, _ := mappingOf(p) // The runner already validated this exact mapping.
	for i, r := range rungs {
		names := mapping.names[r.Rung.Name]
		name := strings.Join(names, " / ")
		if name == "" {
			name = r.Rung.Name
		}
		var prior *InputSet
		if i > 0 {
			prior = &rungs[i-1].Inputs
		}
		row := period.LadderRung{Row: r.Rung.Name, Name: name, Prefix: r.Prefix, Inputs: inputReadback(r.Inputs, prior), Notes: slices.Clone(r.Notes), Omitted: slices.Clone(r.Omitted)}
		for _, role := range r.Rung.Changes {
			row.SelectedRoles = append(row.SelectedRoles, string(role))
		}
		if prior != nil {
			for _, role := range Differs(*prior, r.Inputs) {
				row.ChangedRoles = append(row.ChangedRoles, string(role))
			}
		}
		for _, level := range levels {
			if level.Rung == r.Rung.Name {
				row.Levels = append(row.Levels, level)
			}
		}
		for _, cost := range costs {
			if cost.Rung == r.Rung.Name {
				row.Cost = &period.LadderCost{Projections: cost.Projections, Solves: cost.Solves, Reused: cost.Reused, Lines: slices.Clone(cost.Lines), CachedLines: slices.Clone(cost.CachedLines), Omitted: slices.Clone(cost.Omitted)}
			}
		}
		out.Rungs = append(out.Rungs, row)
	}
	return out
}

func componentLevelReadback(lv *ladderValues) []period.LadderLevel {
	out := []period.LadderLevel{}
	for _, component := range lv.comps {
		for i, rung := range lv.rungs {
			level := period.LadderLevel{Rung: rung, Step: component.step, Component: component.name, Entity: component.own.entity, Block: component.own.block, Unit: component.own.unit, Node: component.node, EndpointOnly: component.end, Recomposed: component.recomposed, CarriedEndpoint: component.carriedEndpoint}
			if rung == Closing {
				level.Residual = component.residual
			}
			if i > 0 && i < len(lv.rungs)-1 {
				level.Note = component.recompositionNote
			}
			if i < len(component.has) && component.has[i] {
				value := component.vals[i]
				level.Value = &value
			}
			if i < len(component.bind) && component.bind[i] >= 0 {
				binding := component.bind[i]
				level.Binding = &binding
			}
			out = append(out, level)
		}
	}
	return out
}
