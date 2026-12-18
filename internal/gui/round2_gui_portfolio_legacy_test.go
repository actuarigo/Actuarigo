//go:build audit

package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Historical probe: these per-holding portfolio keys now belong to asset
// classes. TestInheritedAssetClassMultiplierCleared uses the current schema.
// A portfolio sensitivity file based on the portfolio's own: the recession
// multiplier cleared on the page stays the base's.
func TestAuditPortfolioOverrideCleared(t *testing.T) {
	td := copyTree(t)
	dir := filepath.Join(td, "earned_portfolio", "assets")
	base := filepath.Join(dir, "portfolio_assumptions.yaml")
	raw, _ := os.ReadFile(base)
	os.WriteFile(base, append(raw, []byte("  scalar_by_projection_year: [1, 2.5, 1]\n")...), 0o644)
	child := filepath.Join(dir, "child.yaml")
	os.WriteFile(child, []byte("format_version: 3\nextends: portfolio_assumptions.yaml\ninvestment_expense: 0.0015\n"), 0o644)
	s := &Server{}
	d := apiGetDoc(t, s, docPortfolio, child, "")
	t.Logf("opened: scalar=%v overrides=%v", d.Values["defaults.scalar_by_projection_year"], d.Overrides)
	d.Values["defaults.scalar_by_projection_year"] = nil
	ov := append(d.Overrides, "defaults.scalar_by_projection_year")
	out := apiSaveDoc(t, s, docReq{Kind: docPortfolio, Path: child, Values: d.Values, Extends: d.ExtendsPath, Overrides: ov})
	after, _ := os.ReadFile(child)
	t.Logf("save: ok=%v saved=%v mode=%v\n%s", out["ok"], out["saved"], out["mode"], after)
	doc, _, _, err := yamlx.LoadMergedWith(child, yamlx.Options{Operators: true})
	if err != nil {
		t.Fatal(err)
	}
	text, _ := doc.Canonical()
	if strings.Contains(string(text), "2.5") {
		t.Errorf("multiplier cleared on the page still the base's [1, 2.5, 1]:\n%s", text)
	}
}
