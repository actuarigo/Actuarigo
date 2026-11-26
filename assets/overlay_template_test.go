package assets

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// A blank key (null, empty, or a map of blanks) is not overridden, exactly
// like an omitted key: the overlaid config is the segment's own, and the
// overlay names the blank keys in plain words.
func TestOverlayTemplateEmptyKeys(t *testing.T) {
	c := overlayBase(t)
	for _, tc := range []struct {
		body  string
		blank []string
		text  string
	}{
		{"replace: null\nforbid: [borrowing]\n", []string{"replace"}, "asset assumptions"},
		{"cash: null\nforbid: [borrowing]\n", []string{"cash"}, "cash rules"},
		{"replace:\n  defaults:\nforbid: [borrowing]\n", []string{"replace.defaults"}, "default costs"},
		{"replace:\n  defaults: {rate: null}\n  spreads: {table: , grade_months: ~}\nforbid: [borrowing]\n", []string{"replace.defaults", "replace.spreads"}, "default costs and reinvestment spreads"},
		{"cash: {borrowing_limit_pct: ~}\nforbid: [borrowing]\n", []string{"cash.borrowing_limit_pct"}, "borrowing limit"},
		{"replace:\n  templates:\n  strategy:\n  transaction_costs_bps:\ncash: {rate: , borrowing_limit_pct: }\nforbid: [borrowing]\n", []string{"replace.templates", "replace.strategy", "replace.transaction_costs_bps", "cash.rate", "cash.borrowing_limit_pct"}, "reinvestment assets, reinvestment strategy, transaction costs, cash interest rate and borrowing limit"},
	} {
		path := filepath.Join(t.TempDir(), "template.yaml")
		if err := os.WriteFile(path, []byte("format_version: 1\nasset_overlay: synthetic\n"+tc.body), 0644); err != nil {
			t.Fatal(err)
		}
		o, err := LoadOverlay(path)
		if err != nil {
			t.Fatalf("%q: a blank key refused: %v", tc.body, err)
		}
		if !slices.Equal(o.Blank, tc.blank) || o.BlankText() != tc.text {
			t.Fatalf("%q: blank %v %q, want %v %q", tc.body, o.Blank, o.BlankText(), tc.blank, tc.text)
		}
		cp, err := o.Apply(c)
		if err != nil {
			t.Fatalf("%q: %v", tc.body, err)
		}
		if !reflect.DeepEqual(c.Strategy, cp.Strategy) || !reflect.DeepEqual(c.Templates, cp.Templates) || !reflect.DeepEqual(c.Cash, cp.Cash) ||
			c.DefaultRate != cp.DefaultRate || !reflect.DeepEqual(c.DefaultsByRating, cp.DefaultsByRating) || !reflect.DeepEqual(c.Spreads, cp.Spreads) || c.TransactionCostsBps != cp.TransactionCostsBps {
			t.Errorf("%q: a blank key overrode the segment's own value", tc.body)
		}
		if !reflect.DeepEqual(projectOverlay(t, c), projectOverlay(t, cp)) {
			t.Errorf("%q: a blank key moved the projection", tc.body)
		}
	}
}

// A blank key and a filled one are different files: the overlay's hash, in
// the solve's key, tells them apart.
func TestOverlayBlankHashDiffers(t *testing.T) {
	dir := t.TempDir()
	blank, err := LoadOverlay(writeOverlay(t, dir, "replace:\n  transaction_costs_bps:\nforbid: [borrowing]\n"))
	if err != nil {
		t.Fatal(err)
	}
	filled, err := LoadOverlay(writeOverlay(t, dir, "replace:\n  transaction_costs_bps: 10\nforbid: [borrowing]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if blank.SHA256() == filled.SHA256() || len(filled.Blank) != 0 {
		t.Errorf("blank %s filled %s (blank keys %v)", blank.SHA256(), filled.SHA256(), filled.Blank)
	}
}

// The shipped SBA template, every key blank, loads and keeps the segment's
// own assumptions; its forbid check stays.
func TestShippedSBATemplateLoads(t *testing.T) {
	o, err := LoadOverlay("../regimes/ebs/overlays/sba.asset.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// The program's own rules forbid borrowing and give the default cost
	// tables; the template, applied after them, leaves every rule blank
	// (EB2b §1.2-1.3).
	base, err := LoadOverlay("../regimes/ebs/overlays/sba.base.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Blank) == 0 || len(o.Forbid) != 0 || !slices.Contains(o.Blank, "replace.investment_expense") {
		t.Fatalf("shipped template blank %v forbid %v", o.Blank, o.Forbid)
	}
	m := MergeOverlays(base, o)
	if !slices.Contains(m.Forbid, ForbidBorrowing) || !m.DefaultCostTables() || slices.Contains(m.Blank, "replace.defaults") || len(m.Tables) != 3 {
		t.Fatalf("the program's rules and the template: blank %v forbid %v tables %v", m.Blank, m.Forbid, m.Tables)
	}
}

func TestOverlayOmittedInheritance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "overlay.yaml")
	if err := os.WriteFile(path, []byte("asset_overlay: synthetic\nforbid: [borrowing]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOverlay(path); err != nil {
		t.Fatalf("omitted replacements no longer inherit: %v", err)
	}
}
