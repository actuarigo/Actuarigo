package compile

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// TestIndexPathsVM20Set: a US statutory VM-20 run on a prescribed scenario
// set reads that set's own index paths (the user chose the set; owner,
// 2026-12-13, decision 6), so the valuation's named index set, whatever its
// paths, neither stops nor reaches it; a run on any other set reads the
// valuation's and stops on a count that does not match.
func TestIndexPathsVM20Set(t *testing.T) {
	dir, _ := filepath.Abs("../../testdata/reporting/index_scenarios")
	m, err := runner.LoadModel(runner.Options{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none", Workers: 1,
		Valuation: true, StatutoryValuation: true, ValuationIndex: &runner.ValuationIndex{File: filepath.Join(dir, "index_three.yaml")}})
	if err != nil {
		t.Fatal(err)
	}
	c := &compiler{model: m}
	sets := func(index runner.ScenarioIndex, n int) *scenarioSet {
		s := &scenarioSet{index: index}
		for i := 1; i <= n; i++ {
			s.scenarios = append(s.scenarios, i)
		}
		return s
	}
	for _, index := range []runner.ScenarioIndex{runner.ScenarioIndexPair, runner.ScenarioIndexClear} {
		if err := c.checkIndexPaths(&fstep{}, sets(index, 10)); err != nil {
			t.Errorf("a prescribed set (%d) stops: %v", index, err)
		}
	}
	if err := c.checkIndexPaths(&fstep{}, sets(runner.ScenarioIndexInherit, 10)); err == nil || err.Error() != IndexPathsText("index_three", 3, 10) {
		t.Errorf("another set of 10: %v", err)
	}
	if err := c.checkIndexPaths(&fstep{}, sets(runner.ScenarioIndexInherit, 3)); err != nil {
		t.Errorf("another set of 3: %v", err)
	}
}
