package reporting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UP2d §1.2: a close's at_close entry names a chapter's asset rules; a
// close reads its own entry's, else the latest earlier one's, else the
// standing one-file form (which still loads); a blank in an entry is the
// chapter's built-in rules from that close on. A setup with no entry
// giving any reads exactly as before.
func TestCloseAssetRules(t *testing.T) {
	dir := t.TempDir()
	load := func(body string) (Setup, error) {
		t.Helper()
		path := filepath.Join(dir, "v.yaml")
		if err := os.WriteFile(path, []byte("format_version: 1\nbasis: us_stat\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		return LoadSetup(path, "v")
	}
	s, err := load("us_stat:\n  vm20: {asset_rules: standing.yaml}\nat_close:\n  2026-01-31: {market: m.yaml}\n")
	if err != nil {
		t.Fatal(err)
	}
	if s.USStat.CloseRules != nil {
		t.Fatalf("no entry gives asset rules: %+v", s.USStat.CloseRules)
	}
	if got := s.AtDate("2026-01-31"); got.USStat.Chapters["vm20"].AssetRules != "standing.yaml" {
		t.Errorf("the one-file form at the close: %+v", got.USStat.Chapters)
	}

	s, err = load("us_stat:\n  vm20: {asset_rules: standing.yaml, prudent_estimate: pe.yaml}\nat_close:\n" +
		"  2026-01-31: {market: m.yaml}\n" +
		"  2026-06-30:\n    us_stat:\n      vm20: {asset_rules: v/asset_rules/2026-06-30.yaml}\n" +
		"  2026-12-31:\n    us_stat:\n      vm20: {asset_rules: ~}\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		date, want, from string
		given            bool
	}{
		{"2026-01-31", "standing.yaml", "", false},
		{"2026-06-30", filepath.Join(dir, "v/asset_rules/2026-06-30.yaml"), "2026-06-30", true},
		{"2026-09-30", filepath.Join(dir, "v/asset_rules/2026-06-30.yaml"), "2026-06-30", true},
		{"2026-12-31", "", "2026-12-31", true},
	} {
		p, from, given := s.CloseAssetRules(c.date, "vm20")
		at := s.AtDate(c.date)
		if given != c.given || given && (p != c.want || from != c.from) || at.USStat.Chapters["vm20"].AssetRules != c.want {
			t.Errorf("%s: %q from %q given %v, at the close %q; want %q from %q", c.date, p, from, given, at.USStat.Chapters["vm20"].AssetRules, c.want, c.from)
		}
		if at.USStat.Chapters["vm20"].PrudentEstimate != "pe.yaml" {
			t.Errorf("%s: the chapter's other choices: %+v", c.date, at.USStat.Chapters["vm20"])
		}
	}
	if s.USStat.Chapters["vm20"].AssetRules != "standing.yaml" {
		t.Errorf("AtDate changed the setup it was called on: %+v", s.USStat.Chapters)
	}

	// With no standing block, an entry still gives the chapter its rules.
	s, err = load("at_close:\n  2026-06-30:\n    us_stat: {vm20: {asset_rules: r.yaml}}\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.AtDate("2026-06-30").USStat.Chapters["vm20"].AssetRules; got != filepath.Join(dir, "r.yaml") {
		t.Errorf("no standing block: %q", got)
	}
	if s.AtDate("2026-01-31").USStat.Chapters != nil {
		t.Errorf("before the entry: %+v", s.AtDate("2026-01-31").USStat.Chapters)
	}

	for body, want := range map[string]string{
		"at_close:\n  2026-06-30:\n    us_stat: {vm22: {asset_rules: r.yaml}}\n":       "vm22 is not a chapter",
		"at_close:\n  2026-06-30:\n    us_stat: {vm20: {prudent_estimate: pe.yaml}}\n": "prudent_estimate is not given for each close",
		"at_close:\n  2026-06-30:\n    us_stat: r.yaml\n":                              "a chapter's values",
		"at_close:\n  2026-06-30:\n    us_stat: {vm20: {asset_rules: [a, b]}}\n":       "the asset rules file's path",
	} {
		if _, err := load(body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}
