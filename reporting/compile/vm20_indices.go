package compile

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

func isVM20ScenarioSet(name string) bool {
	_, ok := scenarios.GOESReservedSets[name]
	return ok
}

func vm20ScenarioIndex(useSet, hasFunds bool) runner.ScenarioIndex {
	switch {
	case !useSet:
		return runner.ScenarioIndexInherit
	case hasFunds:
		return runner.ScenarioIndexPair
	default:
		return runner.ScenarioIndexClear
	}
}

// vm20SetIndexFunds keeps the mappings this published file can supply. A
// missing fund is handled per group, while the set keeps its interest rates.
func vm20SetIndexFunds(path string, mapping map[string]string) (map[string]string, error) {
	if len(mapping) == 0 {
		return nil, nil
	}
	funds, err := generate.GOESFundNames(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for index, fund := range mapping {
		if i := slices.IndexFunc(funds, func(candidate string) bool { return strings.EqualFold(candidate, fund) }); i >= 0 {
			out[index] = funds[i]
		}
	}
	return out, nil
}

func vm20IndexKey(set store.Hash, funds map[string]string) store.Hash {
	parts := []string{"VM-20 GOES price returns", string(set)}
	for _, index := range slices.Sorted(maps.Keys(funds)) {
		parts = append(parts, index, funds[index])
	}
	return hashText(parts...)
}

// vm20ScopedIndexNames are the named indices each line of scope sc needs a
// scenario column for: those of the strategies its records in the scope's
// chapter hold or will receive funds in (methodTable.indexNames). A
// strategy no such record uses needs none (UA1e). A scope with no chapter
// needs every index its lines' bases read.
func (c *compiler) vm20ScopedIndexNames(sc scope) map[string][]string {
	need := map[string][]string{}
	for _, line := range c.model.Lines() {
		if !sc.keepsLine(line) {
			continue
		}
		var names []string
		if sc.chapter != "" && sc.methods != nil {
			names = sc.methods.indexNames(line, sc.chapter)
		} else {
			names, _ = c.model.IndexNames(line.Name)
		}
		if len(names) > 0 {
			need[line.Name] = names
		}
	}
	return need
}

func (c *compiler) vm20ScenarioFundMappings(fs *fstep) map[string]string {
	configured := c.setup.USStat.Chapters["vm20"].IndexFunds
	if len(configured) == 0 {
		return nil
	}
	mapping := map[string]string{}
	for _, indices := range c.vm20ScopedIndexNames(fs.scope) {
		for _, index := range indices {
			if fund := configured[index]; fund != "" {
				mapping[index] = fund
			}
		}
	}
	return mapping
}

// vm20IndexRefusals leaves out business with no index mapping before
// grouping so the NPR and modeled reserves share the same population.
func (c *compiler) vm20IndexRefusals(n *fstep) {
	if n.b.plan.Regime != "us_stat" || n.scope.chapter != "vm20" {
		return
	}
	mapping := c.setup.USStat.Chapters["vm20"].IndexFunds
	need := c.vm20ScopedIndexNames(n.scope)
	for _, line := range slices.Sorted(maps.Keys(need)) {
		for _, index := range need[line] {
			if mapping[index] != "" {
				continue
			}
			c.refused = append(c.refused, &refusal{b: n.b, plan: n, orig: n.scope, line: line, index: index})
			break
		}
	}
}

const noVM20IndexColumn = "no scenario column is given for the index "

func vm20IndexOmission(why string) bool {
	return strings.HasPrefix(why, "not computed: "+noVM20IndexColumn)
}

// vm20IndexRunNode leaves a group's scenario-dependent result unavailable
// when that set lacks a fund the group reads. Gate dependencies still turn
// off a result that was not needed.
func (c *compiler) vm20IndexRunNode(fs *fstep, m string, u *unitCtx) (rungraph.Node, bool) {
	if fs.set == nil || fs.set.index == runner.ScenarioIndexInherit {
		return rungraph.Node{}, false
	}
	var missing []string
	need := c.vm20ScopedIndexNames(fs.scope)
	for _, line := range c.runLines(fs, m, u) {
		for _, index := range need[line.Name] {
			if fs.set.indexFunds[index] == "" && !slices.Contains(missing, index) {
				missing = append(missing, index)
			}
		}
	}
	if len(missing) == 0 {
		return rungraph.Node{}, false
	}
	slices.Sort(missing)
	id := nodeID(fs, m)
	var info []string
	const sentence = "Products crediting on this index are not valued under VM-20 for the affected scenario set"
	for _, index := range missing {
		info = append(info, sentence+": "+noVM20IndexColumn+index+".")
	}
	return rungraph.Node{ID: id, Deps: fs.gates, Keep: keepForRequirements, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{NotComputed: "not computed: " + noVM20IndexColumn + strings.Join(missing, ", "), Information: info}, nil
	}}, true
}
