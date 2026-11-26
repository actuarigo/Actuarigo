package assets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestOverlayVM20 is US2a §6: one asset rules file carries VM-20's default
// costs and reinvestment spreads (defaults.method and spreads.method vm20
// and their tables, relative to it). Its tables are among the files it
// reads and in its hash; Apply sets the holdings' and templates' PBR
// ratings on the copy, reads the segment's OAS (A1 has one, B1 not: left
// out, counted) and leaves the original alone; a rating_columns row sends
// AA (PBR 3) to the PBR 6 rows; a blank key keeps the segment's own.
func TestOverlayVM20(t *testing.T) {
	d := newPoolDir(t)
	head := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,rating,oas\n"
	spec := d.spec(oldSpec(oldPortfolio{Name: "a", Assumptions: d.write("a.yaml", flatAssumptions), Holdings: []FileRef{d.holdings("a", RecordBondHoldings,
		head+"A1,fixed,1000000,980000,990000,0.05,2,2031-08-31,A,0.012\nB1,fixed,500000,520000,515000,0.06,2,2036-03-15,BBB,\n")}}))
	d.write("u.csv", "name,term_years,frequency,rating,spread,weight,bucket\ns5,5,2,BBB,,0.5,short\nl30,30,2,AA,,0.5,long\n")
	file := d.write("mix.yaml", "kind: target_mix\nuniverse: {file: u.csv, layout: "+BuiltinPurchaseUniverse+"}\nshortfall: sell_shortest\n"+
		"targets: {short: 0.5, long: 0.5}\nbuckets: [{name: short, term_band: [0, 5]}, {name: long, term_band: [12, 100]}]\ntolerance: 0.05\n"+
		"cash: {rate: 0.02}\nspreads: {table: spreads.csv}\nbought_assets: {investment_expense: 0.001, defaults: {rate: 0.002}}\n")
	d.write("spreads.csv", "rating,years_to_maturity,value\nBBB,5,0.015\nBBB,30,0.02\nAA,5,0.008\nAA,30,0.01\n")
	spec.Strategy = &StrategyRef{Name: "mix", File: file}
	c, err := LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	tk, err := os.ReadFile(tableKPath)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"table_k.csv": string(tk), "a.csv": vmTableA, "f.csv": vmTableF, "h.csv": vmTableH, "rows.csv": "rating,column\nPBR3,PBR6\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := writeOverlay(t, dir, "replace:\n"+
		"  defaults: {method: vm20, pbr_rating_table: table_k.csv, baseline_table: a.csv, current_spread_table: f.csv, long_term_spread_table: h.csv, rating_columns: rows.csv}\n"+
		"  spreads: {method: vm20, table: f.csv, long_term_table: h.csv, pbr_rating_table: table_k.csv, rating_columns: rows.csv}\n"+
		"  investment_expense:\n")
	o, err := LoadOverlay(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Tables) != 9 || !slices.Contains(o.Tables, filepath.Join(dir, "a.csv")) {
		t.Errorf("the overlay's tables %q", o.Tables)
	}
	if o.BlankText() != "investment expense" {
		t.Errorf("blank %q", o.BlankText())
	}
	cp, err := o.Apply(c)
	if err != nil {
		t.Fatal(err)
	}
	if cp.DefaultMethod != DefaultVM20 || cp.Bonds[0].pbr != 6 || cp.Bonds[1].pbr != 9 || cp.Templates[0].pbr != 9 || cp.Templates[1].pbr != 3 {
		t.Fatalf("method %q, PBR ratings %d %d, templates %d %d", cp.DefaultMethod, cp.Bonds[0].pbr, cp.Bonds[1].pbr, cp.Templates[0].pbr, cp.Templates[1].pbr)
	}
	if c.Bonds[0].pbr != 0 || c.DefaultCosts != nil {
		t.Error("the original config took the overlay's ratings")
	}
	if !strings.Contains(strings.Join(cp.DefaultCosts.Notes(), "\n"), "from 1 starting asset; 1 asset has no option adjusted spread and is left out") {
		t.Errorf("notes %q", cp.DefaultCosts.Notes())
	}
	if s, ok := cp.Spreads.At("AA", 30); !ok || s != 0.0120 {
		t.Errorf("AA reads PBR 6's current spread: %v %v", s, ok)
	}
	for _, f := range o.Tables {
		if !slices.Contains(cp.TableFiles(), f) {
			t.Errorf("TableFiles %q lacks %s", cp.TableFiles(), f)
		}
	}
	r, err := Project(cp, Options{ValuationDate: poolVal, Months: 48, OpeningCash: 100000, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	if sum(r.DefaultLosses) <= 0 {
		t.Error("no default losses under the VM-20 factors")
	}
	// A changed Table A changes the hash.
	if err := os.WriteFile(filepath.Join(dir, "a.csv"), []byte(strings.Replace(vmTableA, "0.0020", "0.0021", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if o2, err := LoadOverlay(p); err != nil || o2.SHA256() == o.SHA256() {
		t.Errorf("a changed Table A left the hash as it was (%v)", err)
	}
}
