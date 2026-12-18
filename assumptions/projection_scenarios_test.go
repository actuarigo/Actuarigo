package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// scenarioFixture is a shipped basis with scenario keys in one block, and
// the files they name.
type scenarioFixture struct {
	file, block     string
	interest, index string // testdata files; "" for none
	scenarioKey     bool   // the block gives scenario:
}

var scenarioFixtures = []scenarioFixture{
	{"liability_assumptions_fda.yaml", "account_value", "interest_scenarios.yaml", "", true},
	{"liability_assumptions_ul.yaml", "universal_life", "interest_scenarios.yaml", "", true},
	{"liability_assumptions_iswl.yaml", "interest_sensitive_whole_life", "interest_scenarios_3.yaml", "", true},
	{"liability_assumptions_fia.yaml", "fixed_indexed_annuity", "interest_scenarios_3.yaml", "index_scenarios.yaml", true},
	{"liability_assumptions_iul.yaml", "indexed_universal_life", "interest_scenarios_3.yaml", "index_scenarios.yaml", true},
	{"wl_loans_variable.yaml", "policy_loans", "interest_scenarios_3.yaml", "", true},
}

func td(t testing.TB, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("../testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func loadRates(t testing.TB, name string) *scenarios.InterestRates {
	t.Helper()
	r, err := scenarios.LoadInterestRates(td(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return &r
}

func loadLevels(t testing.TB, name string) *scenarios.IndexLevels {
	t.Helper()
	l, err := scenarios.LoadIndexLevels(td(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return &l
}

// scenarioOptions are the loader's options with testdata's scenario files
// interest and index ("" for none), as a projection's scenarios: block
// hands them to every line: how a test loads a product that reads a tenor
// or an index on its own.
func scenarioOptions(t testing.TB, interest, index string) LoadOptions {
	t.Helper()
	var opts LoadOptions
	if interest != "" {
		opts.InterestRates = loadRates(t, interest)
	}
	if index != "" {
		opts.IndexLevels = loadLevels(t, index)
	}
	return opts
}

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
// fda_three_scenarios.yaml's, which no test here copies).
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
func fixtureOptions(t testing.TB, path string) LoadOptions {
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
			return scenarioOptions(t, f[0], f[1])
		}
		m := extendsLine.FindSubmatch(raw)
		if err != nil || m == nil {
			break
		}
		p = yamlx.Rel(p, string(m[1]))
	}
	return LoadOptions{}
}

// loadFixture loads a liability file as LoadBasis does, with the scenario
// files of the testdata product it is or extends (fixtureOptions).
func loadFixture(t testing.TB, path string) (*Basis, error) {
	t.Helper()
	return LoadBasisWith(path, fixtureOptions(t, path))
}

func countContaining(xs []string, sub string) int {
	n := 0
	for _, x := range xs {
		if strings.Contains(x, sub) {
			n++
		}
	}
	return n
}

// interestOf is the interest rate scenarios a basis' block holds.
func interestOf(b *Basis, block string) *scenarios.InterestRates {
	switch block {
	case "policy_loans":
		return b.PolicyLoans.InterestRates
	case "fixed_indexed_annuity":
		return b.FixedIndexedAnnuity.InterestRates
	case "indexed_universal_life":
		return b.IndexedUniversalLife.UL.InterestRates
	}
	r, _ := b.InterestScenarios()
	return r
}

// Each block reads the scenario files the loader is handed (LoadOptions,
// the projection's), and nothing else.
func TestScenariosFromProjection(t *testing.T) {
	for _, fx := range scenarioFixtures {
		t.Run(fx.block, func(t *testing.T) {
			opts := scenarioOptions(t, fx.interest, fx.index)
			b, err := LoadBasisWith(td(t, fx.file), opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := interestOf(b, fx.block); got != opts.InterestRates {
				t.Errorf("interest rates %p, want the injected %p", got, opts.InterestRates)
			}
			if countContaining(b.Warnings, "interest_scenarios") != 0 || countContaining(b.Warnings, ".scenario is") != 0 {
				t.Errorf("warnings %q", b.Warnings)
			}
			if fx.index != "" {
				if l, _ := b.IndexScenarios(); l != opts.IndexLevels {
					t.Errorf("index levels %p, want the injected %p", l, opts.IndexLevels)
				}
				if n := countContaining(b.Warnings, "index: {scenario: NAME} is deprecated: write index: NAME"); n != 1 {
					t.Errorf("%d index alias warnings in %q", n, b.Warnings)
				}
			}
		})
	}
}

// A tenor with no file names the projection's key.
func TestScenariosFromProjectionMissing(t *testing.T) {
	fx := scenarioFixtures[0]
	_, err := LoadBasisWith(td(t, fx.file), LoadOptions{})
	want := "so give projection.scenarios.interest"
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "deprecated") {
		t.Fatalf("err = %v, want %q", err, want)
	}
	fia := scenarioFixtures[3]
	_, err = LoadBasisWith(td(t, fia.file), scenarioOptions(t, fia.interest, ""))
	want = "reads index SP500 from the index scenarios, so give projection.scenarios.index"
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "deprecated") {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// Each of the old scenario keys, in each block that took one, is an
// unknown key: refused by the loader's ordinary message.
func TestScenarioKeysUnknown(t *testing.T) {
	for _, fx := range scenarioFixtures {
		keys := []string{"interest_scenarios: interest_scenarios.yaml", "scenario: 1"}
		if fx.index != "" {
			keys = append(keys, "index_scenarios: index_scenarios.yaml")
		}
		for _, kv := range keys {
			key, _, _ := strings.Cut(kv, ":")
			t.Run(fx.block+"."+key, func(t *testing.T) {
				body := "extends: " + filepath.ToSlash(td(t, fx.file)) + "\n" + fx.block + ":\n  " + kv + "\n"
				p := filepath.Join(t.TempDir(), "old.yaml")
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
				_, err := LoadBasisWith(p, scenarioOptions(t, fx.interest, fx.index))
				want := "unknown key " + fx.block + "." + key
				if err == nil || !strings.Contains(err.Error(), "unknown") || !strings.Contains(err.Error(), key) {
					t.Fatalf("err = %v, want %q", err, want)
				}
			})
		}
	}
	// The dividends block, on a participating basis.
	for _, kv := range []string{"interest_scenarios: interest_scenarios.yaml", "scenario: 1"} {
		key, _, _ := strings.Cut(kv, ":")
		_, err := LoadBasis(writeParBasis(t, dividendsYAML+"  "+kv+"\n"))
		if err == nil || !strings.Contains(err.Error(), "unknown") || !strings.Contains(err.Error(), key) {
			t.Fatalf("dividends.%s: err = %v", key, err)
		}
	}
}

// A basis that reads no scenario, loaded with none, loads as it does with
// the projection's files: nothing in it reads them.
func TestNoScenarioBasisLoadsWithNone(t *testing.T) {
	for _, f := range []string{"liability_assumptions.yaml", "liability_assumptions_wl.yaml", "liability_assumptions_term.yaml", "liability_assumptions_spia.yaml"} {
		alone, err := LoadBasis(td(t, f))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if r, _ := alone.InterestScenarios(); r != nil || alone.ReadsScenario() || alone.ProjectionInterestRates != nil {
			t.Fatalf("%s reads a scenario file alone", f)
		}
		with, err := LoadBasisWith(td(t, f), scenarioOptions(t, "interest_scenarios_3.yaml", ""))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		with.ProjectionInterestRates = nil
		if !reflect.DeepEqual(alone, with) {
			t.Fatalf("%s loads differently with the projection's files", f)
		}
	}
}

// A block's scenario number is 1: the run picks the scenarios.
func TestScenarioNumberFromProjection(t *testing.T) {
	b, err := LoadBasisWith(td(t, "wl_loans_variable.yaml"), scenarioOptions(t, "interest_scenarios_3.yaml", ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, n := b.InterestScenarios(); n != 1 {
		t.Fatalf("scenario %d, want 1", n)
	}
}

// A dividends block in projection mode reads the projection's file.
func TestDividendsFromProjection(t *testing.T) {
	body := strings.Replace(dividendsYAML, "accumulation_rate: 0.03", "accumulation_rate: {tenor: 5y}", 1)
	rates := loadRates(t, "interest_scenarios_3.yaml")
	b, err := LoadBasisWith(writeParBasis(t, body), LoadOptions{InterestRates: rates})
	if err != nil {
		t.Fatal(err)
	}
	if b.Dividends.InterestRates != rates || !b.ReadsScenario() {
		t.Fatalf("dividends do not read the injected file: %+v", b.Dividends.InterestRates)
	}
}

// index: NAME is index: {scenario: NAME}, bit for bit.
func TestIndexByName(t *testing.T) {
	raw, err := os.ReadFile(td(t, "liability_assumptions_fia.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.ToSlash(td(t, "."))
	text := strings.ReplaceAll(string(raw), "../tables/", abs+"/../tables/")
	for _, f := range []string{"interest_scenarios_3.yaml", "index_scenarios.yaml"} {
		text = strings.ReplaceAll(text, ": "+f, ": "+abs+"/"+f)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mapped, err := loadFixture(t, write("mapped.yaml", text))
	if err != nil {
		t.Fatal(err)
	}
	named := strings.ReplaceAll(strings.ReplaceAll(text, "index: {scenario: SP500}", "index: SP500"), "index: {scenario: NDX}", "index: NDX")
	if named == text {
		t.Fatal("the fixture has no index: {scenario: ...}")
	}
	byName, err := loadFixture(t, write("named.yaml", named))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mapped.FixedIndexedAnnuity.Strategies, byName.FixedIndexedAnnuity.Strategies) {
		t.Fatal("index: NAME and index: {scenario: NAME} load different strategies")
	}
	if countContaining(byName.Warnings, "index: {scenario: NAME}") != 0 || countContaining(mapped.Warnings, "index: {scenario: NAME}") != 1 {
		t.Fatalf("alias warnings: named %q, mapped %q", byName.Warnings, mapped.Warnings)
	}
	if _, err := loadFixture(t, write("blank.yaml", strings.Replace(named, "index: SP500", "index: ''", 1))); err == nil || !strings.Contains(err.Error(), "index: name an index of the index scenarios") {
		t.Fatalf("blank name: %v", err)
	}
	if _, err := loadFixture(t, write("typo.yaml", strings.Replace(text, "index: {scenario: SP500}", "index: {scenaro: SP500}", 1))); err == nil || !strings.Contains(err.Error(), "scenaro") {
		t.Fatalf("typo in the mapping: %v", err)
	}
}

func TestFIAMVAScenarioDependency(t *testing.T) {
	rates, err := scenarios.LoadInterestRates(td(t, "interest_scenarios_3.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	fia := &FixedIndexedAnnuity{ContractTerms: ContractTerms{InterestRates: &rates}}
	b := Basis{FixedIndexedAnnuity: fia}
	for _, test := range []struct {
		name string
		mva  *AVMarketValueAdjustment
		want bool
	}{
		{"no market rate", nil, false},
		{"fixed market rate", &AVMarketValueAdjustment{Market: scenarios.RateSource{Rate: 0.04, Scalar: 1}}, false},
		{"scenario market rate", &AVMarketValueAdjustment{Market: scenarios.RateSource{Tenor: "5y", Scalar: 1}}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fia.MVA = Flat(test.mva)
			if got := b.ReadsScenario(); got != test.want {
				t.Errorf("reads scenario = %t, want %t", got, test.want)
			}
		})
	}
}
