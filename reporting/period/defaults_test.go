package period

import (
	"path/filepath"
	"testing"
)

// TestNewRunnerDefaultsFromSetup (VB01_13b, Q76): a period's reserves,
// nonforfeiture and financials not given to New ("") are the reporting
// setup's, else none; never config/. A given value wins.
func TestNewRunnerDefaultsFromSetup(t *testing.T) {
	m, setup := fixture(t, testPlan)
	td, _ := filepath.Abs("../../testdata")
	res := filepath.Join(filepath.Dir(m.Projection), "reserves.yaml")
	copyFile(t, filepath.Join(td, "reserves", "reserves.yaml"), res)
	setup.Reserves = res
	m.Reserves, m.Nonforfeiture, m.Financials = "", "", ""
	p, err := open(t, setup, m).New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Meta.Model; got.Reserves != res || got.Nonforfeiture != "none" || got.Financials != "none" {
		t.Errorf("model files %+v", got)
	}
	in, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, x := range in {
		found = found || x.File == res
	}
	if !found {
		t.Errorf("the setup's reserves file is not snapshotted: %+v", in)
	}
}
