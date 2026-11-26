package compile

import (
	"fmt"
	"maps"
	"slices"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// BlockChapters are, for each block of the model, the chapters its
// lines' in-force records fall in under the basis's rule table (p's
// methods:, the entities' elections the setup's settings for the basis),
// sorted; nil when the plan declares no rule table. It is the rule table's
// own reading (methodTable.chapters), read without a close: a page saying
// whether a block holds records of more than one chapter before any close
// has counted them (UP2d's starting asset split). A line whose records
// cannot be read gives none.
func BlockChapters(setup reporting.Setup, p *plan.Plan, model *runner.Model) (map[string][]string, error) {
	if p == nil || p.Methods == nil || model == nil {
		return nil, nil
	}
	st := model.Structure()
	t, err := loadMethods(p.Methods, setup.Settings[p.Regime], st, model)
	if err != nil {
		return nil, fmt.Errorf("%s: methods: %w", p.File, err)
	}
	out := map[string][]string{}
	if st == nil {
		return out, nil
	}
	lines := model.Lines()
	for _, b := range st.Blocks {
		var chapters []string
		for _, name := range b.Lines {
			i := slices.IndexFunc(lines, func(l projection.Line) bool { return l.Name == name })
			if i < 0 {
				continue
			}
			for _, ch := range t.chapters(lines[i]) {
				if !slices.Contains(chapters, ch) {
					chapters = append(chapters, ch)
				}
			}
		}
		slices.Sort(chapters)
		out[b.Name] = chapters
	}
	return out, nil
}

// VM20OptionIndices are the named indices of the covered indexed universal
// life lines with VM-20 records under the plan's method table.
func VM20OptionIndices(setup reporting.Setup, p *plan.Plan, model *runner.Model, members ScopeMembers) ([]string, error) {
	if p == nil || p.Methods == nil || members.Empty || model.Structure() == nil {
		return nil, nil
	}
	t, err := loadMethods(p.Methods, setup.Settings[p.Regime], model.Structure(), model)
	if err != nil {
		return nil, err
	}
	indices := map[string]bool{}
	for _, line := range model.Lines() {
		if !projection.ProductTakesIndexedULOptionPricing(line.Product) {
			continue
		}
		block := model.Structure().BlockOf(line.Name)
		if block == nil || !slices.Contains(members.Blocks, block.Name) || !slices.Contains(t.chapters(line), "vm20") {
			continue
		}
		names, err := model.IndexNames(line.Name)
		if err == nil {
			for _, index := range names {
				indices[index] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(indices)), nil
}
