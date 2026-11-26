package projection

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// settingsHead is a projection file's controls and one line, for the
// scenarios: tests. %s takes the testdata folder.
const settingsHead = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: fda, product: fda, inforce: %[1]s/modelpoints_fda.csv, inforce_layout: %[1]s/inforce/actuarigo_fda.yaml, assumptions: %[1]s/liability_assumptions_fda.yaml}
`

func writeSettings(t *testing.T, dir, name, body string) string {
	t.Helper()
	td, _ := filepath.Abs("../testdata")
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(strings.ReplaceAll(body, "%[1]s", filepath.ToSlash(td))), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSettingsScenarios(t *testing.T) {
	td, _ := filepath.Abs("../testdata")
	three := filepath.ToSlash(filepath.Join(td, "interest_scenarios_3.yaml"))
	index := filepath.ToSlash(filepath.Join(td, "index_scenarios.yaml"))
	one := filepath.ToSlash(filepath.Join(td, "interest_scenarios.yaml"))
	dir := t.TempDir()

	// No block: the lines read their own files, as before.
	s, err := LoadSettings(writeSettings(t, dir, "none.yaml", settingsHead))
	if err != nil {
		t.Fatal(err)
	}
	if s.HasScenarios() || s.InterestRates != nil || s.IndexLevels != nil || s.ScenarioNums != nil {
		t.Fatalf("no scenarios block: got %+v", s)
	}

	cases := map[string]struct {
		block string
		want  []int
	}{
		"default run":    {"scenarios:\n  interest: " + three + "\n", []int{1}},
		"all":            {"scenarios:\n  interest: " + three + "\n  run: all\n", []int{1, 2, 3}},
		"number":         {"scenarios:\n  interest: " + three + "\n  run: 2\n", []int{2}},
		"list":           {"scenarios:\n  interest: " + three + "\n  run: 3,1-2\n", []int{3, 1, 2}},
		"index only":     {"scenarios:\n  index: " + index + "\n  run: all\n", []int{1, 2, 3}},
		"interest+index": {"scenarios: {interest: " + three + ", index: " + index + ", run: all}\n", []int{1, 2, 3}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s, err := LoadSettings(writeSettings(t, dir, "p.yaml", settingsHead+c.block))
			if err != nil {
				t.Fatal(err)
			}
			if !s.HasScenarios() || !slices.Equal(s.ScenarioNums, c.want) {
				t.Fatalf("ScenarioNums = %v (run %q), want %v", s.ScenarioNums, s.ScenarioRun, c.want)
			}
			if strings.Contains(c.block, "interest") && (s.InterestRates == nil || len(s.InterestRates.Scenarios) != 3) {
				t.Fatalf("interest rates not loaded: %+v", s.InterestRates)
			}
			if strings.Contains(c.block, "index") && (s.IndexLevels == nil || len(s.IndexLevels.Scenarios) != 3) {
				t.Fatalf("index levels not loaded: %+v", s.IndexLevels)
			}
		})
	}

	bad := map[string]struct{ block, want string }{
		"run 0":          {"scenarios:\n  interest: " + three + "\n  run: 0\n", `projection.scenarios.run: "0" must be a scenario number`},
		"run 1-0":        {"scenarios:\n  interest: " + three + "\n  run: 1-0\n", `projection.scenarios.run: "0" must be a scenario number`},
		"run backwards":  {"scenarios:\n  interest: " + three + "\n  run: 3-1\n", "projection.scenarios.run: range 3-1 runs backwards"},
		"run too high":   {"scenarios:\n  interest: " + three + "\n  run: 4\n", "projection.scenarios.run: scenario 4 is not in " + three + " (it has 3)"},
		"run blank":      {"scenarios:\n  interest: " + three + "\n  run: ''\n", "projection.scenarios.run is blank"},
		"missing file":   {"scenarios:\n  interest: nowhere.yaml\n", "projection.scenarios.interest: "},
		"missing index":  {"scenarios:\n  index: nowhere.yaml\n", "projection.scenarios.index: "},
		"no file":        {"scenarios:\n  run: all\n", "projection.scenarios names no scenario file"},
		"counts differ":  {"scenarios: {interest: " + one + ", index: " + index + "}\n", "have 1 scenarios and the index scenarios"},
		"unknown key":    {"scenarios:\n  interest: " + three + "\n  scenario: 1\n", "scenario"},
		"run not scalar": {"scenarios:\n  interest: " + three + "\n  run: [1, 2]\n", "projection.scenarios.run"},
	}
	for name, c := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := LoadSettings(writeSettings(t, dir, "p.yaml", settingsHead+c.block))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want mention of %q", err, c.want)
			}
		})
	}
}

// A projection file extends a base: three worlds are three small files
// over one base, each changing only its scenarios block.
func TestSettingsExtends(t *testing.T) {
	td, _ := filepath.Abs("../testdata")
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "runs"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The base names its files relative to itself (the testdata folder,
	// through a relative path), so the rewrite is exercised.
	rel, err := filepath.Rel(dir, td)
	if err != nil {
		t.Fatal(err)
	}
	rel = filepath.ToSlash(rel)
	base := strings.ReplaceAll(settingsHead, "%[1]s", rel) + "scenarios:\n  interest: " + rel + "/interest_scenarios_3.yaml\n  run: all\n"
	basePath := filepath.Join(dir, "base.yaml")
	if err := os.WriteFile(basePath, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	child := "extends: ../base.yaml\nscenarios:\n  run: 2\n"
	childPath := filepath.Join(dir, "runs", "two.yaml")
	if err := os.WriteFile(childPath, []byte(child), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := LoadSettings(basePath)
	if err != nil {
		t.Fatal(err)
	}
	c, err := LoadSettings(childPath)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b.ScenarioNums, []int{1, 2, 3}) || !slices.Equal(c.ScenarioNums, []int{2}) {
		t.Fatalf("base runs %v, child %v; want [1 2 3] and [2]", b.ScenarioNums, c.ScenarioNums)
	}
	// The child keeps the base's file and lines, their paths resolved from
	// the base's folder.
	if c.InterestRates == nil || c.InterestRates.DataSHA256 != b.InterestRates.DataSHA256 {
		t.Fatalf("child does not read the base's interest file: %+v", c.InterestRates)
	}
	if len(c.Lines) != 1 || filepath.Clean(c.Lines[0].Assumptions) != filepath.Join(td, "liability_assumptions_fda.yaml") {
		t.Fatalf("child's line = %+v", c.Lines)
	}
	if len(c.SourceFiles) != 2 || c.SourceFiles[0] != childPath {
		t.Fatalf("SourceFiles = %v", c.SourceFiles)
	}
	if c.SourceSHA256 == b.SourceSHA256 {
		t.Fatal("the child hashes as its base")
	}
	// A plain file still hashes as its bytes on disk, as before.
	raw, _ := os.ReadFile(basePath)
	if sum := sha256.Sum256(raw); b.SourceSHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("a file that extends nothing no longer hashes as its bytes")
	}
}
