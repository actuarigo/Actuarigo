package assets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestOverlayDefaultCosts (EB1b §4): an SBA asset rules file takes method
// nominal_by_year. Its tables, relative to the overlay, are among the files
// it reads and in its hash; Apply puts them onto the holdings and bought
// assets carrying their own class assumptions; a downgrade share given from
// outside replaces the file's and is in the hash.
func TestOverlayDefaultCosts(t *testing.T) {
	d := newPoolDir(t)
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", flatAssumptions), Holdings: []FileRef{d.holdings("a", RecordBondHoldings, bondHead+bondA+bondB)}}))
	d.write("u.csv", "name,term_years,frequency,rating,spread,weight,bucket\ns5,5,2,BBB,0.01,0.5,short\nl30,30,2,AA,0.01,0.5,long\n")
	file := d.write("mix.yaml", "kind: target_mix\nuniverse: {file: u.csv, layout: "+BuiltinPurchaseUniverse+"}\nshortfall: sell_shortest\n"+
		"targets: {short: 0.5, long: 0.5}\nbuckets: [{name: short, term_band: [0, 5]}, {name: long, term_band: [12, 100]}]\ntolerance: 0.05\n"+
		"cash: {rate: 0.02}\nbought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n")
	spec.Strategy = &StrategyRef{Name: "mix", File: file}
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tables := filepath.Join(dir, "tables")
	if err := os.MkdirAll(tables, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"dd_sr_unsecured_expected_loss.csv", "dd_sr_unsecured_downgrade.csv", "dd_rating_columns.csv"} {
		body, err := os.ReadFile(ddTables + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tables, f), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := writeOverlay(t, dir, "replace:\n  defaults:\n    method: nominal_by_year\n    expected_loss_table: tables/dd_sr_unsecured_expected_loss.csv\n"+
		"    downgrade_table: tables/dd_sr_unsecured_downgrade.csv\n    downgrade_share: 0.8\n    rating_columns: tables/dd_rating_columns.csv\n")
	o, err := LoadOverlay(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Tables) != 3 || !slices.Contains(o.Tables, filepath.Join(tables, "dd_rating_columns.csv")) {
		t.Errorf("the overlay's tables %q", o.Tables)
	}
	cp, err := o.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if cp.DefaultMethod != DefaultNominalByYear || cp.DefaultCosts == nil || cp.DefaultCosts.Share != 0.8 {
		t.Fatalf("method %q, costs %+v", cp.DefaultMethod, cp.DefaultCosts)
	}
	for _, x := range []*holdingAssumptions{cp.Bonds[0].assumed, cp.Bonds[1].assumed, cp.Templates[0].assumed} {
		if x == nil || x.costs != cp.DefaultCosts {
			t.Errorf("assumed %+v, want the overlay's default cost tables", x)
		}
	}
	if c.Bonds[0].assumed.costs != nil || c.DefaultCosts != nil {
		t.Error("the original config took the overlay's tables")
	}
	for _, f := range o.Tables {
		if !slices.Contains(cp.TableFiles(), f) {
			t.Errorf("TableFiles %q lacks %s", cp.TableFiles(), f)
		}
	}
	// The bought assets read the tables too: the pool's defaults move.
	run := func(c *Config) *Result {
		t.Helper()
		liab := make([]float64, 48)
		for k := range liab {
			liab[k] = 15000
		}
		r, err := Project(c, Options{ValuationDate: poolVal, Months: 48, LiabilityCashFlow: liab, OpeningCash: 100000, MarketValues: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	base, tab := run(c), run(cp)
	if sum(tab.DefaultLosses) == sum(base.DefaultLosses) {
		t.Error("the default cost tables did not move the pool's default losses")
	}
	// A share from outside: a copy, its own hash, replacing the file's.
	half := o.WithDowngradeShare(0.5)
	if half.SHA256() == o.SHA256() || o.WithDowngradeShare(0.5).SHA256() != half.SHA256() || o.WithDowngradeShare(0.6).SHA256() == half.SHA256() {
		t.Error("the share is not in the overlay's hash")
	}
	hp, err := half.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if hp.DefaultCosts.Share != 0.5 || o.defaults().DowngradeShare == nil || *o.defaults().DowngradeShare != 0.8 {
		t.Errorf("share %v, the original's %v", hp.DefaultCosts.Share, *o.defaults().DowngradeShare)
	}
	if _, err := o.WithDowngradeShare(1.5).Apply(c); err == nil || !strings.Contains(err.Error(), "downgrade_share") {
		t.Errorf("a share of 1.5: %v", err)
	}
	// A changed table changes the hash.
	if err := os.WriteFile(filepath.Join(tables, "dd_rating_columns.csv"), []byte("rating,column\nNR,B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o2, err := LoadOverlay(p)
	if err != nil {
		t.Fatal(err)
	}
	if o2.SHA256() == o.SHA256() {
		t.Error("a changed rating_columns table left the hash as it was")
	}
}
