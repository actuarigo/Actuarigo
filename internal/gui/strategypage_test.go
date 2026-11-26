package gui

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
)

// strategyYAMLOnly are the strategy keys the strategy page does not show:
// they load from the file and show in the YAML view (spec 20b). Adding a
// strategy key means choosing: the page, or this list.
var strategyYAMLOnly = []string{"realised_gains", "target", "tolerance_years", "tenors"}

// Every strategy key is shown by the page: drawn by strategies.js (its key
// written there), or by the form in one of the sections the page mounts
// under Advanced; else it is listed as YAML only, in that section.
func TestStrategyKeysOnThePage(t *testing.T) {
	raw, err := os.ReadFile("web/pages/strategies.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(raw)
	for _, sec := range strategyFormSections {
		if !strings.Contains(js, `"`+sec+`"`) {
			t.Errorf("the page does not mount the form's section %q", sec)
		}
	}
	sch := documentSchemas[docStrategy]
	for _, f := range sch.Fields {
		yamlOnly := slices.Contains(strategyYAMLOnly, f.Key)
		if yamlOnly != (f.Section == secStratYAML) {
			t.Errorf("%s: in section %q, YAML only %v", f.Key, f.Section, yamlOnly)
		}
		switch {
		case yamlOnly:
		case slices.Contains(strategyFormSections, f.Section):
			if !strings.Contains(js, `"`+f.Key+`"`) {
				t.Errorf("%s is drawn by the form under Advanced: list it in FORM_KEYS (strategies.js)", f.Key)
			}
		case !strings.Contains(js, `"`+f.Key+`"`):
			t.Errorf("%s is not on the strategy page (strategies.js) nor YAML only", f.Key)
		}
		for _, it := range f.Item {
			if !regexp.MustCompile(`\b` + regexp.QuoteMeta(it.Key) + `\b`).MatchString(js) {
				t.Errorf("%s[].%s is not on the strategy page", f.Key, it.Key)
			}
		}
	}
}

// shippedStrategies are the strategy files that ship: the starter's, and
// those actuarigo upgrade writes from the legacy asset files of the tests
// (testdata/upgrade_assets, the same files as testdata/assets).
func shippedStrategies(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("cp", "-R", "../../testdata/upgrade_assets", "../../testdata/examples_legacy/alm", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	files := []string{filepath.Join(dir, "alm", "strategies", "starter_fixed.yaml")}
	for _, m := range []string{"alm", "trading", "scaled"} {
		md := filepath.Join(dir, "upgrade_assets", m)
		changes, err := upgrade.SplitAssets(upgrade.ModelAssets{Model: filepath.Join(md, "projection.yaml"), Financials: []string{filepath.Join(md, "financials.yaml")}, Runs: []string{filepath.Join(md, "run.yaml")}})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range changes {
			if c.Old == nil {
				if err := c.WriteNew(); err != nil {
					t.Fatal(err)
				}
				if c.Kind == upgrade.KindStrategy {
					files = append(files, c.Path)
				}
			}
		}
	}
	if len(files) < 5 {
		t.Fatalf("shipped strategies: %v", files)
	}
	return files
}

// Each shipped strategy opens with every value it sets on the page
// (realised_gains: immediate, its only value, aside), and saves unchanged
// when nothing is edited: the same bytes.
func TestShippedStrategiesRoundTrip(t *testing.T) {
	s := &Server{}
	for _, p := range shippedStrategies(t) {
		before, _ := os.ReadFile(p)
		d := apiGetDoc(t, s, docStrategy, p, "")
		for k, v := range d.Values {
			if v != nil && slices.Contains(strategyYAMLOnly, k) && !(k == "realised_gains" && v == "immediate") {
				t.Errorf("%s sets %s, which the page does not show", filepath.Base(p), k)
			}
		}
		out := apiSaveDoc(t, s, reqFrom(d, ""))
		if out["saved"] != true {
			t.Errorf("%s: not saved: %v", p, out["errors"])
			continue
		}
		if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
			t.Errorf("%s: open and save changed the file:\n%s", filepath.Base(p), firstDiff(before, after))
		}
	}
}
