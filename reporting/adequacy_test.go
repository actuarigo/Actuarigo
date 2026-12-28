package reporting

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/adequacy"
)

func TestAdequacyElection(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "parent")
	write(t, parent, "base.yaml", `format_version: 1
basis: us_stat
us_stat:
  asset_adequacy:
    a:
      enabled: true
      sets: [ny7, imported]
      pools: {p: {blocks: [x]}}
      aggregates: {both: [p]}
      detail: true
    b: {enabled: false}
at_close:
  2026-01-31:
    asset_adequacy: {a: {ledger: ledger.csv}}
`)
	path := write(t, dir, "valuation.yaml", "format_version: 1\nextends: parent/base.yaml\n")
	s, err := LoadSetup(path, "v")
	if err != nil {
		t.Fatal(err)
	}
	e := s.USStat.AssetAdequacy["a"]
	if !e.Enabled || !e.Detail || len(s.USStat.AssetAdequacy) != 1 || !slices.Equal(e.Sets, []string{"ny7", "imported"}) {
		t.Fatal(e)
	}
	if file := s.AdequacyFiles["2026-01-31"]["a"]["ledger"]; file != filepath.Join(parent, "ledger.csv") {
		t.Fatal(file)
	}
	if len(s.CloseValues("2026-02-28")) != 0 || len(s.AdequacyFiles["2026-02-28"]) != 0 {
		t.Fatal("carried paths")
	}
	for _, bad := range []string{"us_stat: {asset_adequacy: {a: {unknown: true}}}", "us_stat: {asset_adequacy: {a: {sets: [ny7, ny7]}}}", "at_close: {2026-01-31: {asset_adequacy: {a: {typo: x}}}}", "at_close: {2026-01-31: {asset_adequacy: {a: {ledger: [x]}}}}"} {
		if _, err := LoadSetup(write(t, dir, "bad.yaml", "format_version: 1\nbasis: us_stat\n"+bad+"\n"), "v"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestAdequacyDescriptors(t *testing.T) {
	var keys []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[adequacy.Election]()) {
		keys = append(keys, strings.Split(f.Tag.Get("yaml"), ",")[0])
	}
	var described []string
	for _, field := range adequacy.Settings {
		if field.Blank == "" || field.Label == "" || field.Unit == "" {
			t.Fatal(field)
		}
		described = append(described, field.Name)
	}
	if !slices.Equal(keys, described) {
		t.Fatal(keys)
	}
	for k := range adequacy.Headers {
		if !slices.Contains(SetupPathKeys, "at_close.*.asset_adequacy.*."+k) {
			t.Fatal(k)
		}
	}
}

func TestAdequacyRequiresUSStat(t *testing.T) {
	for _, basis := range []string{"ebs", "ifrs17"} {
		t.Run(basis, func(t *testing.T) {
			dir := t.TempDir()
			load := func(enabled string) (Setup, error) {
				return LoadSetup(write(t, dir, "valuation.yaml", "format_version: 1\nbasis: "+basis+"\nus_stat: {asset_adequacy: {a: {enabled: "+enabled+"}}}\n"), "v")
			}
			if s, err := load("false"); err != nil || s.USStat.AssetAdequacy != nil {
				t.Fatalf("disabled election: %v, %v", s.USStat.AssetAdequacy, err)
			}
			if _, err := load("true"); err == nil || !strings.Contains(err.Error(), "asset_adequacy") {
				t.Fatalf("expected an unsupported election error, got %v", err)
			}
		})
	}
}
