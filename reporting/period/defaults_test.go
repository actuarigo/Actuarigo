package period

import (
	"path/filepath"
	"testing"
)

// TestNewRunnerDefaultsFromSetup (VB01_13b, Q76): a period's
// nonforfeiture and financials not given to New ("") are the reporting
// setup's, else none; never config/. A given value wins.
func TestNewRunnerDefaultsFromSetup(t *testing.T) {
	m, setup := fixture(t, testPlan)
	td, _ := filepath.Abs("../../testdata")
	fin := filepath.Join(filepath.Dir(m.Projection), "financials.yaml")
	copyFile(t, filepath.Join(td, "financials.yaml"), fin)
	setup.Financials = fin
	m.Nonforfeiture, m.Financials = "", ""
	p, err := open(t, setup, m).New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Meta.Model; got.Financials != fin || got.Nonforfeiture != "none" {
		t.Errorf("model files %+v", got)
	}
	in, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range in {
		found = found || x.File == fin
	}
	if !found {
		t.Errorf("the setup's financials file is not snapshotted: %+v", in)
	}
}
