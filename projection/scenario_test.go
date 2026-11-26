package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SetScenario picks the scenario an FDA's crediting reads, in place of the
// basis' account_value.scenario (1); 0 goes back to the basis'. The basis
// renews at the 5-year rate less 1%, and from month 12 scenario 1 is 5%, 2
// is 7% and 3 is 3%. SP7_M60_A renews in months 2 and 14.
func TestSetScenario(t *testing.T) {
	b, err := assumptions.LoadBasis("../testdata/fda_three_scenarios.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(b, s.Config(Line{Product: ProductFDA}))
	if err != nil {
		t.Fatal(err)
	}
	if !e.UsesScenarios() || e.Scenarios() != 3 {
		t.Fatalf("UsesScenarios %v, Scenarios %d; want true, 3", e.UsesScenarios(), e.Scenarios())
	}
	mp := readFile(t, ProductFDA, "../testdata/inforce/actuarigo_fda.yaml", "../testdata/modelpoints_fda.csv")[0]
	renewal := func() float64 { // the rate from the renewal in month 14
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		return r.Flows.CreditedRate[14]
	}
	for _, c := range []struct {
		set, scenario int
		want          float64
	}{{0, 1, 0.04}, {2, 2, 0.06}, {3, 3, 0.02}, {1, 1, 0.04}, {0, 1, 0.04}} {
		if err := e.SetScenario(c.set); err != nil {
			t.Fatal(err)
		}
		if got := e.Scenario(); got != c.scenario {
			t.Errorf("SetScenario(%d): Scenario %d, want %d", c.set, got, c.scenario)
		}
		if got := renewal(); !near(got, c.want, 1e-12) {
			t.Errorf("SetScenario(%d): renewal rate %v, want %v", c.set, got, c.want)
		}
	}
	if err := e.SetScenario(-1); err == nil {
		t.Error("SetScenario(-1): no error")
	}
	if err := e.SetScenario(4); err == nil || !strings.Contains(err.Error(), "interest_scenarios_3.yaml (it has 3)") {
		t.Errorf("SetScenario(4): got %v", err)
	}
}

// A basis that reads no scenario takes any scenario and is unchanged.
func TestSetScenarioNoScenarios(t *testing.T) {
	for _, b := range []*assumptions.Basis{
		basisWith(flatTable(t, 0.01)),
		fdaTestBasis(t, 0, 0, 0.04, nil, assumptions.AVMinimumCashValue{}), // specified rates, no scenario file
	} {
		e, err := NewEngine(b, Config{Product: ProductFDA, HorizonMonths: 12})
		if err != nil {
			t.Fatal(err)
		}
		if e.UsesScenarios() || e.Scenarios() != 0 {
			t.Fatalf("UsesScenarios %v, Scenarios %d; want false, 0", e.UsesScenarios(), e.Scenarios())
		}
		if err := e.SetScenario(5); err != nil || e.Scenario() != 0 {
			t.Fatalf("SetScenario(5): %v, Scenario %d", err, e.Scenario())
		}
	}
}
