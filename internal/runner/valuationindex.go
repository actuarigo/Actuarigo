package runner

// A valuation's index scenarios (owner, 2026-12-13): a valuation never takes
// index scenarios from the model's file or from a projection. Each names
// its own set (Options.ValuationIndex, from its Scenarios and rates page);
// none is a flat index, every level constant and a 0% return
// (scenarios.FlatIndexLevels). In either, an index the set does not have
// reads flat (scenarios.IndexLevels.Flat). A load with Valuation puts the
// valuation's index in place of the projection's (loadWithAssetState), so
// every run of a close, on the projection's scenarios or a named set's,
// reads it; a named set built for a VM-20 prescribed scenario set keeps its
// own paths (ScenarioIndexPair, ScenarioIndexClear).

import (
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// ValuationIndex is the index scenario set a valuation names: File, the
// set's layout YAML ("" for none: a flat index).
type ValuationIndex struct {
	File string
}

// valuationIndexLevels is the index a valuation's model reads in place of
// the projection's (own): the named set, flat for any index it does not
// have, else a flat index on as many paths as the projection's interest
// file numbers (one when it names none). base is what the runs on the
// projection's own scenarios read: own, or a flat index of their count when
// a named set's count differs (the close then stops before any such run:
// compile's checkIndexPaths); a named interest set's runs read own
// (interestScenarios).
func valuationIndexLevels(v *ValuationIndex, set *projection.Settings) (own, base *scenarios.IndexLevels, err error) {
	n := set.ScenarioCount()
	if v == nil || v.File == "" {
		own = scenarios.FlatIndexLevels(max(n, 1))
		return own, own, nil
	}
	l, err := scenarios.LoadIndexLevels(v.File)
	if err != nil {
		return nil, nil, err
	}
	l.Flat = true
	if n != 0 && len(l.Scenarios) != n {
		return &l, scenarios.FlatIndexLevels(n), nil
	}
	return &l, &l, nil
}

// valuationIndexOn is a valuation's own index for runs on n paths: the
// set it names when its paths are n, else a flat index of n paths. A run
// on other paths reads no index of the set: the reporting compiler stops a
// close any of whose lines reads it there (compile's checkIndexPaths), so
// a line that credits from it never runs flat in its place.
func valuationIndexOn(l *scenarios.IndexLevels, n int) *scenarios.IndexLevels {
	if l.LayoutFile != "" && len(l.Scenarios) != n {
		return scenarios.FlatIndexLevels(n)
	}
	return l
}

// flatOn is l on n paths when l is a flat index of no index of its own (a
// valuation naming none): a named interest set of another count takes the
// same flat index on its own paths. Any other l is returned as it is.
func flatOn(l *scenarios.IndexLevels, n int) *scenarios.IndexLevels {
	if l == nil || !l.Flat || len(l.Indices) != 0 || len(l.Scenarios) == n {
		return l
	}
	return scenarios.FlatIndexLevels(n)
}

// ValuationIndexLevels is the index the model's valuation runs read (nil
// for a model not loaded as a valuation's): the set it names, or a flat
// index.
func (m *Model) ValuationIndexLevels() *scenarios.IndexLevels {
	return m.sh.valuationIndex
}
