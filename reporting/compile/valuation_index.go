package compile

// A valuation's index scenarios (owner, 2026-12-13): each valuation names
// its own set on its Scenarios and rates page (reporting.IndexScenariosKey);
// blank is a flat index, 0% returns. The model loads it in place of the
// projection's (runner.ValuationIndex, ValuationIndex). Here: the stop for a
// set whose paths do not match a run's scenarios (checkIndexPaths) and the
// close's one note on an index the set does not have (indexNoteNode).

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// IndexSetName is an index scenario set's name as the pages show it
// (scenarios.SetName).
func IndexSetName(path string) string { return scenarios.SetName(path) }

// PathsWords is a count of paths: "1 path", "3 paths".
func PathsWords(n int) string {
	if n == 1 {
		return "1 path"
	}
	return fmt.Sprintf("%d paths", n)
}

// IndexPathsText is the close's stop when the index scenario set chosen on
// the valuation's Scenarios and rates page has index paths and the close's
// scenarios have runs.
func IndexPathsText(set string, index, runs int) string {
	return fmt.Sprintf("The index scenario set %s has %s and this close's scenarios have %s. "+
		"On Scenarios and rates, choose an index scenario set with %s under Index scenarios, or leave it blank for a flat index.",
		set, PathsWords(index), PathsWords(runs), PathsWords(runs))
}

// IndexMissingText is the close's one note when the chosen set has none of
// the indices named: the strategies crediting from them run flat.
func IndexMissingText(set string, indices []string) string {
	if len(indices) == 1 {
		return fmt.Sprintf("Index %s is not in the index scenario set %s, so the strategies crediting from it use a flat index, 0%% returns.", indices[0], set)
	}
	return fmt.Sprintf("Indexes %s and %s are not in the index scenario set %s, so the strategies crediting from them use a flat index, 0%% returns.",
		strings.Join(indices[:len(indices)-1], ", "), indices[len(indices)-1], set)
}

// IndexMissingLine matches the close's note (IndexMissingText), for a page
// that says it.
var IndexMissingLine = regexp.MustCompile(`^Index(?:es)? .+ (?:is|are) not in the index scenario set .+, so the strategies crediting from (?:it|them) use a flat index, 0% returns\.$`)

// chosenIndex is the index scenario set the valuation chose (nil for none:
// a flat index, or a model not loaded as a valuation's).
func (c *compiler) chosenIndex() *scenarios.IndexLevels {
	l := c.model.ValuationIndexLevels()
	if l == nil || l.LayoutFile == "" {
		return nil
	}
	return l
}

// checkIndexPaths is the stop for a run step: its runs read the chosen
// index set's path k with scenario k of its scenarios (set's, or with none
// built the projection's interest file's), so the counts must agree, or each run
// would be refused. nil with no set chosen (a flat index takes any count),
// for a set that reads its own index paths (a VM-20 prescribed set,
// ScenarioIndexPair or ScenarioIndexClear), when the step reads no
// scenario file, or when no line the step values reads the index
// (readsIndex).
func (c *compiler) checkIndexPaths(fs *fstep, set *scenarioSet) error {
	chosen := c.chosenIndex()
	if chosen == nil {
		return nil
	}
	settings := c.model.Settings()
	runs := settings.ScenarioCount()
	if set != nil {
		if set.index != runner.ScenarioIndexInherit {
			return nil
		}
		runs = len(set.scenarios)
	}
	if runs == 0 || runs == len(chosen.Scenarios) || !c.readsIndex(fs) {
		return nil
	}
	return errors.New(IndexPathsText(IndexSetName(chosen.LayoutFile), len(chosen.Scenarios), runs))
}

// readsIndex reports whether a line the step values credits a strategy
// from an index on the scenarios (a named index: never fixed growth,
// returns by policy year, a declared rate or an option budget), as the
// runner reads the index scenarios for it (Model.IndexNames). With none,
// the set is not read and its paths do not matter: the runner reads a flat
// index of the step's paths in its place (runner.valuationIndexLevels).
func (c *compiler) readsIndex(fs *fstep) bool {
	for _, l := range c.model.Lines() {
		if !fs.scope.keepsLine(l) || !projection.ProductTakesStrategies(l.Product) {
			continue
		}
		if names, err := c.model.IndexNames(l.Name); err != nil || len(names) > 0 {
			return true // a line that does not load stops on its own: not here
		}
	}
	return false
}

// indexNoteNode is the basis's one note on the indices the chosen set does
// not have that a strategy of the valuation's lines credits from: those
// strategies run flat (scenarios.IndexLevels.Flat). None with no set
// chosen, or when the set has every index named.
func (c *compiler) indexNoteNode(b *basis) error {
	chosen := c.chosenIndex()
	if chosen == nil {
		return nil
	}
	var missing []string
	for _, l := range c.model.Lines() {
		if !projection.ProductTakesStrategies(l.Product) {
			continue
		}
		names, err := c.model.IndexNames(l.Name)
		if err != nil {
			continue // the line's own load says why
		}
		for _, n := range names {
			if !slices.Contains(chosen.Indices, n) && !slices.Contains(missing, n) {
				missing = append(missing, n)
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	line := IndexMissingText(IndexSetName(chosen.LayoutFile), missing)
	_, err := c.g.Add(rungraph.Node{ID: c.prefix + b.name + "/index_scenarios", Key: hashText("index scenarios note", line), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
		return &Result{Information: []string{line}}, nil
	}})
	return err
}
