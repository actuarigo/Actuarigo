package reporting

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// a plan folder, for a basis that is not a built-in (P10).
func planFolder(t *testing.T, dir, name, regime string) {
	t.Helper()
	write(t, dir, filepath.Join(name, "plan.yaml"), "format_version: 1\nregime: "+regime+"\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce}\n")
}

func TestLoadSetup(t *testing.T) {
	dir := t.TempDir()
	planFolder(t, filepath.Join(dir, "valuations"), "regimes/a", "aa")
	p := write(t, dir, "valuations/re.yaml", "format_version: 1\nbasis: regimes/a\nentities: [re]\nhorizon_years: 30\ncloses: closes\nsettings: {x: 1}\n")
	s, err := LoadSetup(p, "re_a")
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "re_a" || s.Basis() != filepath.Join(dir, "valuations", "regimes", "a") || s.Regime != "aa" ||
		s.Periods != filepath.Join(dir, "valuations", "closes") || s.HorizonYears != 30 || s.Settings["aa"]["x"] != uint64(1) && s.Settings["aa"]["x"] != 1 ||
		len(s.Scope["aa"].Entities) != 1 || s.Scope["aa"].Entities[0] != "re" {
		t.Errorf("got %+v", s)
	}
	// Every valuation uses the model's store (EB2a §4).
	if got, want := s.StoreFolder(filepath.Join(dir, "m", "projection.yaml")), filepath.Join(dir, "m", "store"); got != want {
		t.Errorf("store folder %q, want %q", got, want)
	}
}

// Nothing is required: a blank file is a valuation of no basis, every
// entity, horizon 50, its closes <name>/closes beside the file.
func TestLoadSetupBlanks(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "v.yaml", "format_version: 1\n")
	s, err := LoadSetup(p, "life")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Bases) != 0 || s.Regime != "" || s.Scope != nil || s.HorizonYears != DefaultHorizonYears || s.Periods != filepath.Join(dir, "life", "closes") {
		t.Errorf("got %+v", s)
	}
	s, err = LoadSetup(write(t, dir, "w.yaml", "basis: ebs\nentities:\n"), "w")
	if err != nil || s.Basis() != "ebs" || s.Regime != "ebs" || s.Scope != nil || s.HorizonGiven {
		t.Errorf("entities left blank is every entity: %+v %v", s, err)
	}
	// An empty list is no entity, never every one (a scope emptied by a
	// removal stays empty).
	s, err = LoadSetup(write(t, dir, "x.yaml", "basis: ebs\nentities: []\nhorizon_years: 20\n"), "x")
	if err != nil || s.Scope["ebs"].Entities == nil || len(s.Scope["ebs"].Entities) != 0 || !s.HorizonGiven || s.HorizonYears != 20 {
		t.Errorf("an empty entity list: %+v %v", s, err)
	}
}

// A blank horizon is the projection key's own blank, declared once on the
// loader's field (blank:"50").
func TestHorizonBlankDeclared(t *testing.T) {
	f, ok := reflect.TypeOf(setupFile{}).FieldByName("Horizon")
	if !ok || f.Tag.Get("blank") != strconv.Itoa(DefaultHorizonYears) || f.Tag.Get("yaml") != "horizon_years" {
		t.Fatalf("horizon_years's blank tag %q, DefaultHorizonYears %d", f.Tag.Get("blank"), DefaultHorizonYears)
	}
}

func TestLoadSetupRefusals(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"unknown key":      {"basis: ebs\nbogus: 1\n", "bogus"},
		"old bases":        {"bases: [ebs]\n", "bases"},
		"old periods":      {"periods: p\n", "periods"},
		"old store":        {"store: s\n", "store"},
		"old scope":        {"scope: {ebs: {entities: [re]}}\n", "scope"},
		"newer version":    {"format_version: 2\n", "format_version"},
		"far newer":        {"format_version: 9\n", "format_version"},
		"unknown built-in": {"basis: nope\n", "nope"},
		"history_from":     {"basis: ebs\nhistory_from: 2020-13-01\n", "history_from"},
		"horizon":          {"basis: ebs\nhorizon_years: 0\n", "horizon_years"},
		"entities twice":   {"basis: ebs\nentities: [re, re]\n", "entities"},
		"at_close date":    {"basis: ebs\nat_close: {2026-13-31: {ecr: 1}}\n", "at_close"},
	} {
		t.Run(name, func(t *testing.T) {
			p := write(t, t.TempDir(), "setup.yaml", c.body)
			_, err := LoadSetup(p, "v")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want it to name %q", err, c.want)
			}
		})
	}
}

func TestLoadSetupExtends(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "base/setup.yaml", "basis: ebs\ncloses: closes\nat_close:\n  2026-09-30: {market: curves/sep.yaml}\n")
	p := write(t, dir, "child/setup.yaml", "extends: ../base/setup.yaml\nhorizon_years: 20\n")
	s, err := LoadSetup(p, "v")
	if err != nil {
		t.Fatal(err)
	}
	if s.Basis() != "ebs" || s.Periods != filepath.Join(dir, "base", "closes") || s.HorizonYears != 20 {
		t.Errorf("got %+v", s)
	}
	if m, from := s.Market("2026-12-31"); m != filepath.Join(dir, "base", "curves", "sep.yaml") || from != "2026-09-30" {
		t.Errorf("market %q from %q", m, from)
	}
}

// A built-in's file setting (EBS's sba_asset_rules) written in an extends
// base in another folder is relative to the base, as the file's other
// paths are (kickback 1 of EB1a): the loader rewrites it relative to the
// child, whose folder the compiler resolves it against. A built-in's name is
// kept.
func TestLoadSetupExtendsFileSetting(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "base/setup.yaml", "basis: ebs\nsettings:\n  sba_asset_rules: rules/sba.yaml\n  bel_method: sba\n")
	p := write(t, dir, "child/deep/setup.yaml", "extends: ../../base/setup.yaml\nhorizon_years: 10\n")
	s, err := LoadSetup(p, "v")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Settings["ebs"]["sba_asset_rules"].(string)
	if want := filepath.Join(dir, "base", "rules", "sba.yaml"); yamlxResolve(filepath.Dir(p), got) != want {
		t.Errorf("sba_asset_rules %q resolves to %s, want %s", got, yamlxResolve(filepath.Dir(p), got), want)
	}
	if s.Settings["ebs"]["bel_method"] != "sba" || len(s.Bases) != 1 || s.Bases[0] != "ebs" {
		t.Errorf("other settings or bases moved: %v %v", s.Settings, s.Bases)
	}
	// In the file itself, it is relative to that file, unchanged.
	q := write(t, dir, "own/setup.yaml", "basis: ebs\nsettings: {sba_asset_rules: rules/sba.yaml}\n")
	if s, err = LoadSetup(q, "v"); err != nil || s.Settings["ebs"]["sba_asset_rules"] != "rules/sba.yaml" {
		t.Fatalf("%v %v", s.Settings, err)
	}
}

func yamlxResolve(dir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(dir, p)
}

// settings: the basis's, read as given (the compiler checks them, VB01_5a),
// filed under the basis's regime.
func TestLoadSetupSettings(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "setup.yaml", "basis: ebs\nsettings: {bel_method: sba, coc_rate: 0.06}\n")
	s, err := LoadSetup(p, "v")
	if err != nil {
		t.Fatal(err)
	}
	if s.Settings["ebs"]["bel_method"] != "sba" || s.Settings["ebs"]["coc_rate"] != 0.06 || s.Standing()["bel_method"] != "sba" {
		t.Errorf("settings %v", s.Settings)
	}
}

// history_from: the basis's, a date (VB01_7b).
func TestLoadSetupHistoryFrom(t *testing.T) {
	p := write(t, t.TempDir(), "setup.yaml", "basis: ebs\nhistory_from: 2021-01-01\n")
	s, err := LoadSetup(p, "v")
	if err != nil {
		t.Fatal(err)
	}
	if s.HistoryFrom["ebs"] != "2021-01-01" {
		t.Errorf("history_from %v", s.HistoryFrom)
	}
}

// nonforfeiture and financials (VB01_13b, Q76): a close's runner defaults,
// paths relative to the file (rewritten through extends), none when absent
// or none. reserves is no longer a setting here (PJ1b): the reserve method
// is set on each product.
func TestLoadSetupRunnerDefaults(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "base/setup.yaml", "nonforfeiture: none\n")
	s, err := LoadSetup(write(t, dir, "child/setup.yaml", "extends: ../base/setup.yaml\n"), "v")
	if err != nil {
		t.Fatal(err)
	}
	if s.Nonforfeiture != "none" || s.Financials != "none" {
		t.Errorf("got nonforfeiture %q, financials %q", s.Nonforfeiture, s.Financials)
	}
	old := write(t, dir, "old/setup.yaml", "reserves: res/reserves.yaml\n")
	if _, err := LoadSetup(old, "v"); err == nil || !strings.Contains(err.Error(), "reserves is no longer a setting here: the reserve method is set on each product (reserve_method)") {
		t.Errorf("a setup naming reserves: %v", err)
	}
}

// A close reads each per-close value from its own date's entry, else the
// latest earlier entry giving it; a later entry is not read (EB2a §3.2).
func TestCloseValues(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "v.yaml", "basis: ebs\nat_close:\n  2026-09-30: {market: curves/2026-09-30.yaml, ecr: {entities: {reinsurer_a: 5000}}}\n  2026-12-31: {market: curves/2026-12-31.yaml}\n  2027-03-31: {ecr: 7000}\n")
	s, err := LoadSetup(p, "v")
	if err != nil {
		t.Fatal(err)
	}
	dec := s.CloseValues("2026-12-31")
	if dec["ecr"].From != "2026-09-30" || dec[MarketKey].From != "2026-12-31" || dec[MarketKey].Value != filepath.Join(dir, "curves", "2026-12-31.yaml") {
		t.Errorf("December reads %+v", dec)
	}
	if v := s.CloseValues("2026-06-30"); len(v) != 0 {
		t.Errorf("a close before every entry reads %v", v)
	}
	if v := s.CloseValues("2027-03-31"); v["ecr"].From != "2027-03-31" || v[MarketKey].From != "2026-12-31" {
		t.Errorf("March reads %+v", v)
	}
}

// SetCloseMarket writes the curves file into its date's entry, relative to
// the file, keeping the rest (EB2a §3.7).
func TestSetCloseMarket(t *testing.T) {
	dir := t.TempDir()
	p := write(t, dir, "v.yaml", "# keep me\nbasis: ebs\nat_close:\n  2026-09-30: {ecr: 1}\n")
	if err := SetCloseMarket(p, "2026-09-30", filepath.Join(dir, "curves", "sep.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := SetCloseMarket(p, "2026-12-31", filepath.Join(dir, "curves", "dec.yaml")); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	s, err := LoadSetup(p, "v")
	if err != nil {
		t.Fatal(err, string(raw))
	}
	if !strings.Contains(string(raw), "# keep me") || s.AtClose["2026-09-30"]["ecr"] == nil {
		t.Errorf("the rest of the file moved:\n%s", raw)
	}
	if m, _ := s.Market("2026-09-30"); m != filepath.Join(dir, "curves", "sep.yaml") {
		t.Errorf("September %q\n%s", m, raw)
	}
	if m, _ := s.Market("2026-12-31"); m != filepath.Join(dir, "curves", "dec.yaml") {
		t.Errorf("December %q\n%s", m, raw)
	}
	if !strings.Contains(string(raw), "market: curves/dec.yaml") {
		t.Errorf("not relative:\n%s", raw)
	}
}
