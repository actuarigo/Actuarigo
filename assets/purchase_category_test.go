package assets

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"unsafe"
)

// Exercise ordinary invest-new-money purchases from both owned input forms,
// then reload the actual rolled holdings and apply the ordinary SBA filter.
func TestNormalPurchaseCategoryRollReloadFilter(t *testing.T) {
	for _, universe := range []bool{false, true} {
		t.Run(fmt.Sprint("universe=", universe), func(t *testing.T) {
			d := newPoolDir(t)
			assume := d.write("a.yaml", "ratings: {scheme: letters}\ninvestment_expense: 0.001\ndefaults: {method: par_decrement, rate: 0.002}\n")
			spec := d.spec(oldSpec(oldPortfolio{Name: "owned", Assumptions: assume, Holdings: []FileRef{d.holdings("bonds", RecordBondHoldings, bondHead+bondA+bondB)}}))
			common := "kind: invest_new_money\nweights: {tag: 0.5, blank: 0.5}\nshortfall: sell_shortest\ncash: {rate: 0.02}\ntransaction_costs_bps: 10\n"
			input := func(category string) string {
				if universe {
					d.write("universe.csv", "name,term_years,frequency,rating,spread,sba_category\ntag,5,2,A,0.01,"+category+"\nblank,10,2,BBB,0.015,\n")
					return common + "universe: {file: universe.csv, layout: " + BuiltinPurchaseUniverse + "}\n"
				}
				return common + "templates:\n  - {name: tag, term_years: 5, frequency: 2, rating: A, spread: 0.01, sba_category: " + category + "}\n  - {name: blank, term_years: 10, frequency: 2, rating: BBB, spread: 0.015}\n"
			}
			path := d.write("strategy.yaml", input("acceptable"))
			spec.Strategy = &StrategyRef{Name: "s", File: path}
			load := func() (*Config, error) { return LoadPool(spec, LoadOptions{InterestRates: tradingRates(t)}) }
			c, err := load()
			if err != nil {
				t.Fatal(err)
			}
			if c.Templates[0].SBACategory != SBAAcceptable || c.Templates[1].SBACategory != SBAUncategorised {
				t.Fatal("explicit/blank template classification lost")
			}
			r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 2, OpeningCash: 1e6, MarketValues: true, SnapshotMonths: []int{2}})
			if err != nil {
				t.Fatal(err)
			}
			for _, month := range []int{1, 2} {
				found := false
				for _, h := range r.Snapshots[0].Holdings {
					if h.Template == "tag" && strings.HasPrefix(h.ID, fmt.Sprintf("tag@%d", month)) {
						found = true
						if h.SBACategory != SBAAcceptable {
							t.Fatal("purchase snapshot tag lost")
						}
					}
				}
				if !found {
					t.Fatalf("normal strategy did not buy tagged template in month%d", month)
				}
			}
			files, err := RolledHoldings(r, 2)
			if err != nil {
				t.Fatal(err)
			}
			hf, lf, _ := RolledHoldingsFiles(2)
			var body, layout []byte
			for _, f := range files {
				if f.Name == hf {
					body = f.Body
				}
				if f.Name == lf {
					layout = f.Body
				}
			}
			l, err := ParseLayout(layout, lf)
			if err != nil {
				t.Fatal(err)
			}
			bonds, _, err := ReadBondHoldings(bytes.NewReader(body), l, nil)
			if err != nil {
				t.Fatal(err)
			}
			cp := *c
			cp.Bonds = bonds
			filtered, selection, err := cp.FilterHoldings(&HoldingsFilter{Field: "sba_category", Keep: []string{"acceptable"}})
			if err != nil {
				t.Fatal(err)
			}
			if len(filtered.Bonds) < 2 || selection.BlankCount == 0 {
				t.Fatalf("rolled selection %+v", selection)
			}
			for _, b := range filtered.Bonds {
				if !strings.HasPrefix(b.ID, "tag@") || b.SBACategory != SBAAcceptable {
					t.Fatalf("misclassified rolled purchase %s", b.ID)
				}
			}
			// Classification remains a real input dependency, never an ID-side registry.
			d.write("strategy.yaml", input("limited"))
			changed, err := load()
			if err != nil {
				t.Fatal(err)
			}
			if universe {
				if changed.Pool.Strategy.Universe.SHA256 == c.Pool.Strategy.Universe.SHA256 {
					t.Fatal("universe category change missing from provenance")
				}
			} else if changed.Pool.Strategy.SourceSHA256 == c.Pool.Strategy.SourceSHA256 {
				t.Fatal("template category change missing from provenance")
			}
			if changed.Templates[0].SBACategory != SBALimited {
				t.Fatal("changed explicit category lost")
			}
			d.write("strategy.yaml", input("inferred"))
			if _, err := load(); err == nil || !strings.Contains(err.Error(), "sba_category") {
				t.Fatalf("invalid category accepted: %v", err)
			}
		})
	}
	if unsafe.Sizeof(Bond{}) != 592 || unsafe.Sizeof(HoldingRow{}) != 432 {
		t.Fatal("holding stride changed")
	}
}
