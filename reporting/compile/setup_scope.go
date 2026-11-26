package compile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// setupScope translates entity selection through the model's declared block
// partition into a line scope. The ordinary scope and dependency keys then act;
// no separate regime-specific filtering or cache identity is needed.
func (c *compiler) setupScope(regime string, top scope) (scope, error) {
	return setupScopeForStructure(c.setup, regime, c.model.Structure(), top)
}

// noEntityPhrase is the middle of the requirement on a line in no entity.
const noEntityPhrase = " is in no entity, so "

// NoEntityItem is the line a requirement sentence says is in no entity
// (noEntityHoles' sentence, with or without its "<basis>: " lead); ok is
// false for any other requirement.
func NoEntityItem(sentence string) (item string, ok bool) {
	i := strings.Index(sentence, noEntityPhrase)
	if i < 0 || !strings.HasSuffix(sentence, " does not value it") {
		return "", false
	}
	item = sentence[:i]
	if j := strings.LastIndex(item, ": "); j >= 0 {
		item = item[j+2:]
	}
	return item, item != ""
}

// noEntityHoles records, for every basis, each in-force line its plan's
// scope (top, before the entity selection) keeps that is in no entity
// (ST1a): records not valued, a requirement naming the line. A basis whose
// setup names its entities raises it too: the line is in none of them
// because it is in none at all, and sign-off waits until it is given one.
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
		if _, err := c.addHole(MissingInput{Basis: b.name, What: l.Name + noEntityPhrase + label + " does not value it"},
			b.name+"/not_valued/"+l.Name+"/no_entity"); err != nil {
			return err
		}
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
