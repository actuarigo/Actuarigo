package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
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
			if r, err := scenarios.LoadInterestRates(filepath.Join("../../testdata", f[0])); err != nil {
				t.Fatal(err)
			} else {
				opts.InterestRates = &r
			}
			if f[1] != "" {
				l, err := scenarios.LoadIndexLevels(filepath.Join("../../testdata", f[1]))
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

// fixtureRun is the scenario number a fixture's lines run on (scenarios.run)
// where it is not 1: the falling path of wl_loans_variable.yaml.
var fixtureRun = map[string]int{"wl_loans_variable.yaml": 3}

// fixtureFiles are the scenario files (interest, index) and run of the
// testdata product at path or that it extends (fixtureOptions' lookup);
// ok is false when it reads none.
func fixtureFiles(path string) (files [2]string, run int, ok bool) {
	for p, n := path, 0; p != "" && n < 20; n++ {
		raw, err := os.ReadFile(p)
		name := filepath.Base(p)
		if m := basisNameLine.FindSubmatch(raw); m != nil && fixtureScenarios[name] == [2]string{} {
			if f, ok := fixtureBasisNames[string(m[1])]; ok {
				name = f
			}
		}
		if f, ok := fixtureScenarios[name]; ok {
			return f, max(1, fixtureRun[name]), true
		}
		m := extendsLine.FindSubmatch(raw)
		if err != nil || m == nil {
			break
		}
		p = yamlx.Rel(p, string(m[1]))
	}
	return files, 0, false
}

var (
	assumptionsLine = regexp.MustCompile(`(?m)(?:^[ \t-]+|[{,][ \t]*)assumptions:[ \t]*["']?([^"'\s#,}]+)`)
	scenariosBlock  = regexp.MustCompile(`(?m)^scenarios:`)
)

// withFixtureScenarios gives a projection file a test wrote, with no
// scenarios: block, the block naming the scenario files and run its lines'
// testdata products read (fixtureFiles), as the files' own keys did before
// a product file stopped naming them; the file is rewritten in place and
// its path returned. Lines on the one-scenario level file and the
// three-scenario file take the three-scenario file (its scenario 1 is the
// same level path); any other mix is the test's to give.
func withFixtureScenarios(t testing.TB, proj string) string {
	t.Helper()
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	for p, n := proj, 0; n < 20; n++ { // a block in the file or a base it extends
		b, err := os.ReadFile(p)
		if err != nil {
			break
		}
		if scenariosBlock.Match(b) {
			return proj
		}
		m := extendsLine.FindSubmatch(b)
		if m == nil {
			break
		}
		p = yamlx.Rel(p, string(m[1]))
	}
	var bases []string
	for _, m := range assumptionsLine.FindAllSubmatch(raw, -1) {
		bases = append(bases, yamlx.Rel(proj, string(m[1])))
	}
	block := fixtureBlock(t, bases...)
	if block == "" {
		return proj
	}
	if abs, _ := filepath.Abs(proj); !strings.HasPrefix(abs, os.TempDir()) {
		t.Fatalf("%s reads scenario files and names none: give the fixture its scenarios: block", proj)
	}
	text := string(raw)
	i := strings.Index(text, "lines_of_business:")
	if i < 0 || i > 0 && text[i-1] != '\n' {
		t.Fatalf("%s: no lines_of_business:", proj)
	}
	if err := os.WriteFile(proj, []byte(text[:i]+block+text[i:]), 0o644); err != nil {
		t.Fatal(err)
	}
	return proj
}

// fixtureBlock is the scenarios: block (a line, "" for none) naming the
// scenario files and run the testdata products at bases read
// (fixtureFiles). Lines on the one-scenario level file and the
// three-scenario file take the three-scenario file (its scenario 1 is the
// same level path); any other mix is the test's to give.
func fixtureBlock(t testing.TB, bases ...string) string {
	t.Helper()
	interest, index, runs := map[string]bool{}, map[string]bool{}, map[int]bool{}
	for _, b := range bases {
		if f, run, ok := fixtureFiles(b); ok {
			interest[f[0]], runs[run] = true, true
			if f[1] != "" {
				index[f[1]] = true
			}
		}
	}
	if len(interest) == 0 {
		return ""
	}
	if interest["interest_scenarios.yaml"] && interest["interest_scenarios_3.yaml"] {
		delete(interest, "interest_scenarios.yaml")
	}
	if len(interest) > 1 || len(index) > 1 || len(runs) > 1 {
		t.Fatalf("%v read different scenario files or runs (%v, %v, %v): give the projection its scenarios: block", bases, interest, index, runs)
	}
	td, _ := filepath.Abs("../../testdata")
	block := "scenarios: {interest: " + filepath.Join(td, firstKey(interest))
	if len(index) == 1 {
		block += ", index: " + filepath.Join(td, firstKey(index))
	}
	for run := range runs {
		block += fmt.Sprintf(", run: %d}\n", run)
	}
	return block
}

func firstKey(m map[string]bool) string {
	for k := range m {
		return k
	}
	return ""
}
