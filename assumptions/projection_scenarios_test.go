package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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

func td(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("../testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func loadRates(t *testing.T, name string) *scenarios.InterestRates {
	t.Helper()
	r, err := scenarios.LoadInterestRates(td(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return &r
}

func loadLevels(t *testing.T, name string) *scenarios.IndexLevels {
	t.Helper()
	l, err := scenarios.LoadIndexLevels(td(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return &l
}

// withoutScenarioKeys writes a file extending the fixture with its scenario
// keys removed, as a product file in the new shape.
func withoutScenarioKeys(t *testing.T, fx scenarioFixture) string {
	t.Helper()
	body := "extends: " + filepath.ToSlash(td(t, fx.file)) + "\n" + fx.block + ":\n  interest_scenarios: ~\n  scenario: ~\n"
	if fx.index != "" {
		body += "  index_scenarios: ~\n"
	}
	p := filepath.Join(t.TempDir(), "moved.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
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

func TestScenariosFromProjection(t *testing.T) {
	for _, fx := range scenarioFixtures {
		t.Run(fx.block, func(t *testing.T) {
			// Today's shape, on its own files: one deprecation warning per
			// key, naming its replacement.
			legacy, err := LoadBasis(td(t, fx.file))
			if err != nil {
				t.Fatal(err)
			}
			if n := countContaining(legacy.Warnings, fx.block+".interest_scenarios is deprecated: name the interest rate scenario file once, as projection.scenarios.interest"); n != 1 {
				t.Errorf("legacy: %d interest_scenarios warnings in %q", n, legacy.Warnings)
			}
			if n := countContaining(legacy.Warnings, fx.block+".scenario is deprecated: give the scenarios to run as projection.scenarios.run"); fx.scenarioKey && n != 1 {
				t.Errorf("legacy: %d scenario warnings in %q", n, legacy.Warnings)
			}
			if fx.index != "" {
				if n := countContaining(legacy.Warnings, fx.block+".index_scenarios is deprecated"); n != 1 {
					t.Errorf("legacy: %d index_scenarios warnings in %q", n, legacy.Warnings)
				}
				if n := countContaining(legacy.Warnings, "index: {scenario: NAME} is deprecated: write index: NAME"); n != 1 {
					t.Errorf("legacy: %d index alias warnings in %q", n, legacy.Warnings)
				}
			}
			if legacy.ScenariosFromProjection {
				t.Error("legacy basis says it reads the projection's files")
			}

			opts := LoadOptions{InterestRates: loadRates(t, fx.interest), ScenarioFromProjection: true}
			if fx.index != "" {
				opts.IndexLevels = loadLevels(t, fx.index)
			}

			// The new shape: no key, the injected files.
			moved, err := LoadBasisWith(withoutScenarioKeys(t, fx), opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := interestOf(moved, fx.block); got != opts.InterestRates {
				t.Errorf("moved: interest rates %p, want the injected %p", got, opts.InterestRates)
			}
			if countContaining(moved.Warnings, "interest_scenarios") != 0 || countContaining(moved.Warnings, ".scenario is") != 0 {
				t.Errorf("moved: warnings %q", moved.Warnings)
			}
			if fx.index != "" {
				if l, _ := moved.IndexScenarios(); l != opts.IndexLevels {
					t.Errorf("moved: index levels %p, want the injected %p", l, opts.IndexLevels)
				}
			}
			if !moved.ScenariosFromProjection {
				t.Error("moved basis does not say it reads the projection's files")
			}

			// The old shape in projection mode, naming the same files: one
			// warning per key, the injected files.
			same, err := LoadBasisWith(td(t, fx.file), opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := interestOf(same, fx.block); got != opts.InterestRates {
				t.Errorf("matching key: interest rates %p, want the injected %p", got, opts.InterestRates)
			}
			if n := countContaining(same.Warnings, fx.block+".interest_scenarios is deprecated and ignored"); n != 1 {
				t.Errorf("matching key: %d interest warnings in %q", n, same.Warnings)
			}
			if n := countContaining(same.Warnings, fx.block+".scenario is deprecated and ignored"); fx.scenarioKey && n != 1 {
				t.Errorf("matching key: %d scenario warnings in %q", n, same.Warnings)
			}
			if fx.index != "" && countContaining(same.Warnings, fx.block+".index_scenarios is deprecated and ignored") != 1 {
				t.Errorf("matching key: index warnings %q", same.Warnings)
			}

			// A different file than the projection's: never a silent change
			// of world.
			other := "interest_scenarios_3.yaml"
			if fx.interest == other {
				other = "interest_scenarios.yaml"
			}
			diff := opts
			diff.InterestRates = loadRates(t, other)
			diff.IndexLevels = nil
			_, err = LoadBasisWith(td(t, fx.file), diff)
			want := fx.block + ".interest_scenarios is " + td(t, fx.interest) + " but the projection reads " + td(t, other) + " (projection.scenarios.interest); remove the key"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("different file: err = %v, want %q", err, want)
			}
			// No interest file in the projection at all.
			none := opts
			none.InterestRates = nil
			if _, err := LoadBasisWith(td(t, fx.file), none); err == nil || !strings.Contains(err.Error(), "but the projection names no interest rate scenario file") {
				t.Errorf("no projection file: err = %v", err)
			}
		})
	}
}

// A tenor with no file anywhere names the projection's key first.
func TestScenariosFromProjectionMissing(t *testing.T) {
	fx := scenarioFixtures[0]
	_, err := LoadBasisWith(withoutScenarioKeys(t, fx), LoadOptions{ScenarioFromProjection: true})
	want := "so give projection.scenarios.interest (or the deprecated account_value.interest_scenarios)"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %q", err, want)
	}
	fia := scenarioFixtures[3]
	_, err = LoadBasisWith(withoutScenarioKeys(t, fia), LoadOptions{InterestRates: loadRates(t, fia.interest), ScenarioFromProjection: true})
	want = "reads index SP500 from the index scenarios, so give projection.scenarios.index (or the deprecated fixed_indexed_annuity.index_scenarios)"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %q", err, want)
	}
	other := LoadOptions{InterestRates: loadRates(t, fia.interest), IndexLevels: loadLevels(t, fia.index), ScenarioFromProjection: true}
	other.IndexLevels.DataSHA256 = "something else"
	_, err = LoadBasisWith(td(t, fia.file), other)
	if err == nil || !strings.Contains(err.Error(), "fixed_indexed_annuity.index_scenarios is "+td(t, fia.index)+" but the projection reads") {
		t.Fatalf("different index file: err = %v", err)
	}
}

// A block's scenario number is ignored in projection mode: the run picks
// the scenarios.
func TestScenarioNumberIgnoredFromProjection(t *testing.T) {
	b, err := LoadBasisWith(td(t, "wl_loans_variable.yaml"), LoadOptions{InterestRates: loadRates(t, "interest_scenarios_3.yaml"), ScenarioFromProjection: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, n := b.InterestScenarios(); n != 1 {
		t.Fatalf("scenario %d, want 1 (the file's scenario: 3 is ignored)", n)
	}
}

// A dividends block in projection mode reads the projection's file.
func TestDividendsFromProjection(t *testing.T) {
	body := strings.Replace(dividendsYAML, "accumulation_rate: 0.03", "accumulation_rate: {tenor: 5y}", 1)
	rates := loadRates(t, "interest_scenarios_3.yaml")
	b, err := LoadBasisWith(writeParBasis(t, body), LoadOptions{InterestRates: rates, ScenarioFromProjection: true})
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
	mapped, err := LoadBasis(write("mapped.yaml", text))
	if err != nil {
		t.Fatal(err)
	}
	named := strings.ReplaceAll(strings.ReplaceAll(text, "index: {scenario: SP500}", "index: SP500"), "index: {scenario: NDX}", "index: NDX")
	if named == text {
		t.Fatal("the fixture has no index: {scenario: ...}")
	}
	byName, err := LoadBasis(write("named.yaml", named))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(mapped.FixedIndexedAnnuity.Strategies, byName.FixedIndexedAnnuity.Strategies) {
		t.Fatal("index: NAME and index: {scenario: NAME} load different strategies")
	}
	if countContaining(byName.Warnings, "index: {scenario: NAME}") != 0 || countContaining(mapped.Warnings, "index: {scenario: NAME}") != 1 {
		t.Fatalf("alias warnings: named %q, mapped %q", byName.Warnings, mapped.Warnings)
	}
	if _, err := LoadBasis(write("blank.yaml", strings.Replace(named, "index: SP500", "index: ''", 1))); err == nil || !strings.Contains(err.Error(), "index: name an index of the index scenarios") {
		t.Fatalf("blank name: %v", err)
	}
	if _, err := LoadBasis(write("typo.yaml", strings.Replace(text, "index: {scenario: SP500}", "index: {scenaro: SP500}", 1))); err == nil || !strings.Contains(err.Error(), "scenaro") {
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
