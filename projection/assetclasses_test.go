package projection

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC1: a portfolio's classes: each a holdings file with its name (any
// text, trimmed, unique in the model in any case; blank: the file's name as
// it is, AC1b), type, assumptions, companions and cash flows; names unique
// in the model; the old holdings: and cashflows: keys are errors saying
// what replaced them.
func TestAssetClassEntries(t *testing.T) {
	load := func(portfolios string) (Settings, error) {
		dir := t.TempDir()
		p := filepath.Join(dir, "projection.yaml")
		body := "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n  - {name: l, product: term, inforce: a.csv, inforce_layout: l.yaml, assumptions: x.yaml}\nasset_portfolios:\n" + portfolios
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return LoadSettings(p)
	}
	s, err := load(`  - name: core
    assumptions: p.yaml
    classes:
      - name: "  CML 2026 Q3 "
        type: CML
        file: assets/cml q3.csv
        layout: formats/cml.yaml
        assumptions: cml.yaml
        companions: [{file: pen.csv, layout: formats/pen.yaml}]
      - {file: assets/ext.csv, layout: formats/ext.yaml, cashflows: [{file: flows.parquet, layout: formats/flows.yaml}]}
  - name: other
    assumptions: p.yaml
    classes:
      - {file: "assets/cml 2025.csv", layout: builtin:legacy_holdings}
`)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Portfolios[0].Classes
	if len(c) != 2 || c[0].Name != "CML 2026 Q3" || c[0].Type != "cml" || !strings.HasSuffix(c[0].Assumptions, "cml.yaml") || len(c[0].Companions) != 1 ||
		c[1].Name != "ext" || c[1].Type != "" || c[1].Assumptions != "" || len(c[1].Cashflows) != 1 {
		t.Fatalf("classes %+v", c)
	}
	if o := s.Portfolios[1].Classes[0]; o.Name != "cml 2025" || o.Layout != "builtin:legacy_holdings" {
		t.Fatalf("a blank name, a built-in layout: %+v", o)
	}
	for name, c := range map[string]struct{ body, want string }{
		"old holdings": {"  - name: a\n    assumptions: p.yaml\n    holdings: [{file: a.csv, layout: l.yaml}]\n    cashflows: [{file: f.csv, layout: f.yaml}]\n",
			"holdings: is now classes: (one entry per holdings file, with its name, type and assumptions)"},
		"old cashflows": {"  - name: a\n    assumptions: p.yaml\n    cashflows: [{file: f.csv, layout: f.yaml}]\n", "cashflows: is now an external class's own"},
		"twice in the model": {"  - name: a\n    assumptions: p.yaml\n    classes: [{name: CML Q3, file: a.csv, layout: l.yaml}]\n" +
			"  - name: b\n    assumptions: p.yaml\n    classes: [{file: cml q3.csv, layout: l.yaml}]\n", `asset class name "cml q3" is used twice (class names are unique in the model, in any case)`},
		"control character": {"  - name: a\n    assumptions: p.yaml\n    classes: [{name: \"CML\\tQ3\", file: a.csv, layout: l.yaml}]\n", "has a line break, tab or other control character"},
		"blank file name":   {"  - name: a\n    assumptions: p.yaml\n    classes: [{name: \" \", file: assets/.csv, layout: l.yaml}]\n", "give the asset class a name"},
		"type":              {"  - name: a\n    assumptions: p.yaml\n    classes: [{type: loans, file: a.csv, layout: l.yaml}]\n", "type"},
		"no file":           {"  - name: a\n    assumptions: p.yaml\n    classes: [{name: x, layout: l.yaml}]\n", "classes[0].file"},
	} {
		if _, err := load(c.body); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}
