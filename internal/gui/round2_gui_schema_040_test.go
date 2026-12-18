package gui

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

func auditStratDir(t *testing.T) string {
	td := copyTree(t)
	return filepath.Join(td, "earned_portfolio", "strategies")
}

// Adding a bond to What it buys on the strategy page writes its coupons a
// year (an int) as a quoted string.

// A field cleared in a strategy that extends another stays the base's.
func TestAuditStrategyOverrideCleared(t *testing.T) {
	dir := auditStratDir(t)
	child := filepath.Join(dir, "child.yaml")
	os.WriteFile(child, []byte("format_version: 3\nextends: starter_fixed.yaml\nmin_trade: 500\ncash: {minimum_pct: 0.02}\n"), 0o644)
	s := &Server{}
	d := apiGetDoc(t, s, docStrategy, child, "")
	t.Logf("opened: cash.minimum_pct=%v overrides=%v extends=%s", d.Values["cash.minimum_pct"], d.Overrides, d.ExtendsPath)
	// The user clears Minimum cash share (blank) and removes corp_bbb_5y
	// from the shares, giving corp_a_10y all of it.
	d.Values["cash.minimum_pct"] = nil
	d.Values["weights"] = map[string]any{"corp_a_10y": 1.0}
	ov := append(d.Overrides, "cash.minimum_pct", "weights")
	out := apiSaveDoc(t, s, docReq{Kind: docStrategy, Path: child, Values: d.Values, Extends: d.ExtendsPath, Overrides: ov})
	after, _ := os.ReadFile(child)
	t.Logf("save: %v\n%s", out, after)
	doc, _, _, err := yamlx.LoadMergedWith(child, yamlx.Options{Operators: true})
	if err != nil {
		t.Fatal(err)
	}
	text, _ := doc.Canonical()
	t.Logf("merged as the loader reads it:\n%s", text)
	if strings.Contains(string(text), "corp_bbb_5y: 0.4") {
		t.Errorf("weight removed on the page still in force from the base")
	}
	if strings.Contains(string(text), "minimum_pct: 0.01") {
		t.Errorf("cash.minimum_pct cleared on the page still the base's 0.01")
	}
	d2 := apiGetDoc(t, s, docStrategy, child, "")
	t.Logf("reopened: cash.minimum_pct=%v weights=%v", d2.Values["cash.minimum_pct"], d2.Values["weights"])
}

func TestInheritedAssetClassMultiplierCleared(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	child := filepath.Join(dir, "child.yaml")
	if err := os.WriteFile(base, []byte("format_version: 3\ndefaults:\n  rate: 0.02\n  scalar_by_projection_year: [1, 2.5, 1]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("format_version: 3\nextends: base.yaml\ninvestment_expense: 0.0015\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := assets.LoadClassAssumptions(child, nil); err != nil {
		t.Fatal(err)
	}
	projectYear2Decrement := func() float64 {
		t.Helper()
		root := "../../testdata/earned_portfolio"
		set, err := projection.LoadSettings(filepath.Join(root, "projection.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		p := set.Portfolios[0]
		c := p.Classes[0]
		pool, err := assets.LoadPool(assets.PoolSpec{
			ValuationDate: set.ValuationDate,
			Portfolios: []assets.PortfolioSpec{{
				Name: p.Name, Assumptions: p.Assumptions,
				Classes: []assets.ClassSpec{{Name: c.Name, Type: c.Type, Assumptions: child,
					Holdings: assets.FileRef{File: c.File, Layout: c.Layout}}},
			}},
		}, assets.LoadOptions{InterestRates: set.InterestRates})
		if err != nil {
			t.Fatal(err)
		}
		pool.Bonds = pool.Bonds[1:2]
		r, err := assets.Project(pool, assets.Options{ValuationDate: pool.ValuationDate, Months: 24, Strategy: assets.NoTrades{}})
		if err != nil {
			t.Fatal(err)
		}
		return 1 - r.Par[23]/r.Par[11]
	}
	// Par decrements at a flat 2% per year. Year 2 writes off 2% × 2.5 = 5%
	// with the inherited multiplier, and 2% × 1 = 2% after clearing it.
	if got := projectYear2Decrement(); math.Abs(got-0.05) > 1e-12 {
		t.Errorf("year 2 with the inherited multiplier = %.12g, want 0.05", got)
	}
	const key = "defaults.scalar_by_projection_year"
	s := &Server{}
	d := apiGetDoc(t, s, docAssetClass, child, "")
	if !sameValue(d.Values[key], []float64{1, 2.5, 1}) {
		t.Fatalf("opened %s = %v", key, d.Values[key])
	}
	req := reqFrom(d, "")
	req.Values[key] = nil
	req.Overrides = append(req.Overrides, key)
	result := apiSaveDoc(t, s, req)
	if result["saved"] != true || result["ok"] != true {
		t.Fatalf("save: %v", result)
	}
	if _, err := assets.LoadClassAssumptions(child, nil); err != nil {
		t.Fatal(err)
	}
	after := apiGetDoc(t, s, docAssetClass, child, "")
	if after.Values[key] != nil {
		t.Errorf("cleared %s remains in force as %v", key, after.Values[key])
	}
	if got := projectYear2Decrement(); math.Abs(got-0.02) > 1e-12 {
		t.Errorf("year 2 after clearing the multiplier = %.12g, want 0.02", got)
	}
	before, err := os.ReadFile(child)
	if err != nil {
		t.Fatal(err)
	}
	if r := apiSaveDoc(t, s, reqFrom(after, "")); r["saved"] != true {
		t.Fatalf("unchanged save: %v", r)
	}
	if raw, err := os.ReadFile(child); err != nil || string(raw) != string(before) {
		t.Fatalf("unchanged save rewrote the removal: %s (%v)", raw, err)
	}
	revert := reqFrom(after, "")
	revert.Overrides = []string{"investment_expense"}
	if r := apiSaveDoc(t, s, revert); r["ok"] != true {
		t.Fatalf("revert: %v", r)
	}
	if got := projectYear2Decrement(); math.Abs(got-0.05) > 1e-12 {
		t.Errorf("year 2 after reverting the override = %.12g, want 0.05", got)
	}
}
