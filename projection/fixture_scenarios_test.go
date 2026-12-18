package projection

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The scenario files a test hands a product loaded on its own (TD1b): a
// product file names none, the projection names them for every line.

// fixtureScenarios are the scenario files (interest, index) of testdata's
// products that read a tenor or an index, by file name: the files the
// projections that run them name (scenarios:).
var fixtureScenarios = map[string][2]string{
	"liability_assumptions_fda.yaml":        {"interest_scenarios.yaml", ""},
	"liability_assumptions_fda_flex.yaml":   {"interest_scenarios.yaml", ""},
	"liability_assumptions_ul.yaml":         {"interest_scenarios.yaml", ""},
	"liability_assumptions_ulsg.yaml":       {"interest_scenarios_3.yaml", ""},
	"liability_assumptions_ulsg_loans.yaml": {"interest_scenarios_3.yaml", ""},
	"liability_assumptions_iswl.yaml":       {"interest_scenarios_3.yaml", ""},
	"liability_assumptions_fia.yaml":        {"interest_scenarios_3.yaml", "index_scenarios.yaml"},
	"liability_assumptions_iul.yaml":        {"interest_scenarios_3.yaml", "index_scenarios.yaml"},
	"fda_three_scenarios.yaml":              {"interest_scenarios_3.yaml", ""},
	"fda_trading_scenarios.yaml":            {"assets/interest_scenarios_trading.yaml", ""},
	"wl_loans_variable.yaml":                {"interest_scenarios_3.yaml", ""},
}

// fixtureBasisNames are fixtureScenarios' files by basis_name, for a test
// that writes a copy of the fixture's text (fda_illustrative_v1 is also
// fda_three_scenarios.yaml's).
var fixtureBasisNames = map[string]string{
	"fda_illustrative_v1": "liability_assumptions_fda.yaml", "fda_flex_illustrative_v1": "liability_assumptions_fda_flex.yaml",
	"ul_illustrative_v1": "liability_assumptions_ul.yaml", "ulsg_illustrative_v1": "liability_assumptions_ulsg.yaml",
	"ulsg_loans_illustrative_v1": "liability_assumptions_ulsg_loans.yaml", "iswl_illustrative_v1": "liability_assumptions_iswl.yaml",
	"fia_illustrative_v1": "liability_assumptions_fia.yaml", "iul_illustrative_v1": "liability_assumptions_iul.yaml",
	"fda_trading_scenarios_v1": "fda_trading_scenarios.yaml", "whole_life_loans_variable": "wl_loans_variable.yaml",
}

var (
	extendsLine   = regexp.MustCompile(`(?m)^extends:[ \t]*["']?([^"'\s#]+)`)
	basisNameLine = regexp.MustCompile(`(?m)^basis_name:[ \t]*["']?([^"'\s#]+)`)
)

// fixtureOptions are the loader's options for a testdata product loaded on
// its own, as the projection that runs it hands them: the scenario files of
// the nearest file in its extends chain that fixtureScenarios lists, by
// name or (a copy of its text) by basis_name; none when no file is one.
func fixtureOptions(t testing.TB, path string) assumptions.LoadOptions {
	t.Helper()
	for p, n := path, 0; p != "" && n < 20; n++ {
		raw, err := os.ReadFile(p)
		name := filepath.Base(p)
		if m := basisNameLine.FindSubmatch(raw); m != nil && fixtureScenarios[name] == [2]string{} {
			if f, ok := fixtureBasisNames[string(m[1])]; ok {
				name = f
			}
		}
		if f, ok := fixtureScenarios[name]; ok {
			var opts assumptions.LoadOptions
			if r, err := scenarios.LoadInterestRates(filepath.Join("../testdata", f[0])); err != nil {
				t.Fatal(err)
			} else {
				opts.InterestRates = &r
			}
			if f[1] != "" {
				l, err := scenarios.LoadIndexLevels(filepath.Join("../testdata", f[1]))
				if err != nil {
					t.Fatal(err)
				}
				opts.IndexLevels = &l
			}
			return opts
		}
		m := extendsLine.FindSubmatch(raw)
		if err != nil || m == nil {
			break
		}
		p = yamlx.Rel(p, string(m[1]))
	}
	return assumptions.LoadOptions{}
}

// loadFixture loads a liability file as assumptions.LoadBasis does, with
// the scenario files of the testdata product it is or extends
// (fixtureOptions).
func loadFixture(t testing.TB, path string) (*assumptions.Basis, error) {
	t.Helper()
	return assumptions.LoadBasisWith(path, fixtureOptions(t, path))
}

// onScenario puts a loaded FIA's or IUL's blocks on scenario n of the files
// they were handed, as a projection's scenarios.run picks it for a run (a
// product file no longer gives its own scenario number).
func onScenario(b *assumptions.Basis, n int) {
	if f := b.FixedIndexedAnnuity; f != nil {
		f.Scenario = n
	}
	if u := b.IndexedUniversalLife; u != nil {
		u.UL.Scenario, u.Indexed.Scenario = n, n
	}
}
