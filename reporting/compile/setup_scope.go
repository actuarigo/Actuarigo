package compile

import (
	"fmt"
	"slices"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// setupScope translates entity selection through the model's declared block
// partition into a line scope. The ordinary scope and dependency keys then act;
// no separate regime-specific filtering or cache identity is needed.
func (c *compiler) setupScope(regime string, top scope) (scope, error) {
	return setupScopeForStructure(c.setup, regime, c.model.Structure(), top)
}

// noEntityHoles says, for every basis, each in-force line its plan's scope
// (top, before the entity selection) keeps that is in no entity (ST1a): its
// records are not valued. No valuation covers a line in no entity (a basis
// scope of every entity never includes it), so it never stops sign-off
// (ACT-53): it is said once as information, "<line>: in no entity, so
// <basis> does not value it".
func (c *compiler) noEntityHoles(b *basis, top scope) error {
	st := c.model.Structure()
	lines := noEntityLines(st)
	if len(lines) == 0 || top.empty {
		return nil
	}
	label := b.plan.Label
	if label == "" {
		label = b.name
	}
	// Every line of the model's file: on a valuation's own lines (PF1d) a
	// line in no entity is not loaded, and is still said.
	for _, l := range c.model.Settings().Lines {
		if l.Inforce == "" || !slices.Contains(lines, l.Name) || !top.keepsLine(l) {
			continue
		}
		c.req.Inputs = append(c.req.Inputs, MissingInput{Basis: b.name, Kind: "not_valued", LeftOut: true, What: l.Name + ": in no entity, so " + label + " does not value it"})
	}
	return nil
}

func (c *compiler) checkScopeRegimes(plans []*plan.Plan) error {
	for name := range c.setup.Scope {
		if !slices.ContainsFunc(plans, func(p *plan.Plan) bool { return p.Regime == name }) {
			return fmt.Errorf("scope: %s is not an active reporting basis", name)
		}
	}
	return nil
}
