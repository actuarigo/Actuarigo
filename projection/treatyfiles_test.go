package projection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const treatyLine = "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
	"  - name: a\n    product: whole_life\n    inforce: in.csv\n    inforce_layout: l.yaml\n    assumptions: a.yaml\n"

func loadTreatyLine(t *testing.T, dir, reinsurance string) (Settings, error) {
	t.Helper()
	p := filepath.Join(dir, "p.yaml")
	if err := os.WriteFile(p, []byte(treatyLine+reinsurance), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadSettings(p)
}

// A line's reinsurance is one file or a list: paths and {file,
// allowance_overrides}, in list order; none, blank or an empty list is not
// reinsured.
func TestTreatyFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := loadTreatyLine(t, dir, "    reinsurance:\n      - deals/closed.yaml\n      - file: own.yaml\n        allowance_overrides:\n          fw: [0.05]\n          by_plan:\n            - {plan: A, value: [0.1]}\n            - {value: [0.2]}\n")
	if err != nil {
		t.Fatal(err)
	}
	l := s.Lines[0]
	if strings.Join(l.ReinsurancePaths(), ",") != filepath.Join(dir, "deals", "closed.yaml")+","+filepath.Join(dir, "own.yaml") || l.ReinsuranceFile() != "" {
		t.Fatalf("paths %v", l.ReinsurancePaths())
	}
	if len(l.Reinsurance[0].AllowanceOverrides) != 0 || len(l.Reinsurance[1].AllowanceOverrides) != 2 {
		t.Fatalf("overrides %+v", l.Reinsurance)
	}
	// Each override's canonical text (OverrideText), what the LCF key holds.
	if got := l.Reinsurance[1].OverrideText; got["fw"] != "[0.05]" || got["by_plan"] != `[{"plan":"A","value":[0.1]},{"value":[0.2]}]` || l.Reinsurance[0].OverrideText != nil {
		t.Errorf("override text %q, %q", got, l.Reinsurance[0].OverrideText)
	}
	s, err = loadTreatyLine(t, dir, "    reinsurance: re.yaml\n")
	if err != nil || s.Lines[0].ReinsuranceFile() != filepath.Join(dir, "re.yaml") {
		t.Fatalf("one file: %v %v", s.Lines, err)
	}
	for _, none := range []string{"    reinsurance: none\n", "    reinsurance:\n", "    reinsurance: []\n", ""} {
		if s, err := loadTreatyLine(t, dir, none); err != nil || s.Lines[0].Reinsurance != nil {
			t.Errorf("%q: %v %v", none, s.Lines, err)
		}
	}
	for body, want := range map[string]string{
		"    reinsurance:\n      - none\n":                                          `reinsurance[0]: "none" is not a treaty file`,
		"    reinsurance:\n      - {allowance_overrides: {fw: [0.1]}}\n":            "reinsurance[0]: file is missing",
		"    reinsurance:\n      - {file: re.yaml, quota_share: 0.5}\n":             "quota_share",
		"    reinsurance:\n      - {file: re.yaml, allowance_overrides: {fw: x}}\n": "fw",
	} {
		if _, err := loadTreatyLine(t, dir, body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}

// A base's list of treaty files is read relative to the base.
func TestTreatyFilesExtends(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "p.yaml"), []byte(treatyLine+"    reinsurance:\n      - deal.yaml\n      - {file: own.yaml}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(dir, "child.yaml")
	if err := os.WriteFile(child, []byte("extends: base/p.yaml\nhorizon_years: 5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(child)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.Lines[0].ReinsurancePaths(), ","); got != filepath.Join(base, "deal.yaml")+","+filepath.Join(base, "own.yaml") {
		t.Errorf("paths %s", got)
	}
}
