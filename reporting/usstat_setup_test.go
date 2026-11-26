package reporting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// US2b §4: the valuation file's us_stat: key. Blank is every blank meaning
// (the split by opening statutory reserve, each block alone, the tests
// run); an unknown driver or a negative share is a file mistake.
func TestValuationUSStatKeys(t *testing.T) {
	load := func(body string) (Setup, error) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "v.yaml")
		if err := os.WriteFile(path, []byte("format_version: 1\nbasis: us_stat\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		return LoadSetup(path, "v")
	}
	s, err := load("")
	if err != nil || s.USStat.AssetSplit.Driver != SplitStatutoryReserve || s.USStat.Chapters != nil {
		t.Fatalf("blank: %+v %v", s.USStat, err)
	}
	s, err = load("us_stat:\n  asset_split: {driver: ~, shares: {legacy: ~}}\n  vm20:\n    subgroups:\n      - {name: life_pool, blocks: [term_block, ul_block]}\n    exclusion_groups: []\n    elections: {run_set: true, run_det: false}\n")
	if err != nil {
		t.Fatal(err)
	}
	vm20 := s.USStat.Chapters["vm20"]
	if s.USStat.AssetSplit.Driver != SplitStatutoryReserve || s.USStat.AssetSplit.Shares != nil || len(vm20.Subgroups) != 1 || vm20.Subgroups[0].Blocks[1] != "ul_block" ||
		!vm20.Runs("run_set") || vm20.Runs("run_det") || !(ChapterChoices{}).Runs("run_set") {
		t.Fatalf("us_stat %+v", s.USStat)
	}
	for body, want := range map[string]string{
		"us_stat:\n  asset_split: {driver: by_size}\n":             `driver "by_size" is not one of`,
		"us_stat:\n  asset_split: {shares: {legacy: -1}}\n":        "a share is a number 0 or more",
		"us_stat:\n  vm20: {subgroups: [{name: a, block: [x]}]}\n": "block",
	} {
		if _, err := load(body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", body, err)
		}
	}
}

// US4: VM-20's inputs under us_stat: vm20:, each blank its declared meaning
// (no overlay, the built-in asset rules, no NPR rates, nothing supplied,
// not demonstrated); a group listed twice in amounts keeps the first.
func TestValuationVM20Inputs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v.yaml")
	body := "format_version: 1\nbasis: us_stat\nus_stat:\n  vm20:\n    prudent_estimate: overlays/pe.yaml\n    asset_rules: ~\n" +
		"    npr_rates: {series: moodys.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.034, gt20: ~}}\n" +
		"    amounts:\n      - {group: tb/term, additional_amount: 12.5, pimr: ~}\n      - {group: tb/term, pimr: 9}\n      - {group: wl, pimr: -3}\n" +
		"    elections: {alt_strategy_demonstrated: true}\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSetup(path, "v")
	if err != nil {
		t.Fatal(err)
	}
	v := s.USStat.Chapters["vm20"]
	if v.PrudentEstimate != "overlays/pe.yaml" || v.AssetRules != "" || !v.AltDemonstrated {
		t.Errorf("files and election: %+v", v)
	}
	if r := v.NPRRates; r == nil || r.Series != "moodys.csv" || r.SeedYear != 2020 || r.Seed["le10"] != 0.035 || r.Seed["10to20"] != 0.034 || len(r.Seed) != 2 {
		t.Errorf("npr rates %+v", v.NPRRates)
	}
	if v.Amounts["tb/term"] != (GroupAmounts{Additional: 12.5}) || v.Amounts["wl"] != (GroupAmounts{PIMR: -3}) || len(v.Amounts) != 2 {
		t.Errorf("amounts %+v", v.Amounts)
	}
	if err := os.WriteFile(path, []byte("format_version: 1\nbasis: us_stat\nus_stat:\n  vm20: {npr_rates: {series: ~}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err = LoadSetup(path, "v"); err != nil || s.USStat.Chapters["vm20"].NPRRates != nil || s.USStat.Chapters["vm20"].AltDemonstrated {
		t.Errorf("blanks: %+v %v", s.USStat.Chapters["vm20"], err)
	}
}

// UP2b: the prudent estimate names one of the model's sensitivities by its
// name and the sensitivities file, or, as before, a file holding one; a
// name with no file is none; any other key is a file mistake.
func TestValuationPrudentEstimateForms(t *testing.T) {
	load := func(pe string) (ChapterChoices, error) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "v.yaml")
		if err := os.WriteFile(path, []byte("format_version: 1\nbasis: us_stat\nus_stat:\n  vm20:\n    prudent_estimate: "+pe+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := LoadSetup(path, "v")
		return s.USStat.Chapters["vm20"], err
	}
	for pe, want := range map[string][2]string{
		"pe.yaml": {"pe.yaml", ""},
		"{sensitivity: prudent, file: ../sensitivities.yaml}": {"../sensitivities.yaml", "prudent"},
		"{sensitivity: prudent}":                              {"", ""},
		"{file: pe.yaml}":                                     {"pe.yaml", ""},
		"~":                                                   {"", ""},
	} {
		c, err := load(pe)
		if err != nil || c.PrudentEstimate != want[0] || c.PrudentEstimateName != want[1] {
			t.Errorf("%s: %q %q %v, want %q", pe, c.PrudentEstimate, c.PrudentEstimateName, err, want)
		}
	}
	if _, err := load("{sensitivity: prudent, file: s.yaml, name: x}"); err == nil {
		t.Error("an unknown key under prudent_estimate is read")
	}
}
