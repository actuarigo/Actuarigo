package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// UP2d §1.4 and UF1a: all six orders of saving the tables, and repeated
// requests containing all three, keep the same rules. Reinvestment uses
// each block's own spreads while the current table is blank.
func TestUP2dSpreadsEveryOrder(t *testing.T) {
	s, dir := usStatServer(t)
	naic := filepath.Join(dir, "naic", "2027-01-31")
	a := filepath.Join(naic, "table_a.csv")
	fg, hi := filepath.Join(naic, "tables_f_g.csv"), filepath.Join(naic, "tables_h_i.csv")
	own := filepath.Join(dir, "a", "a_stat", "asset_rules", "2026-01-31.yaml")
	const (
		inA  = vinCloseTable + ":" + closeCostTable
		inFG = vinCloseTable + ":" + closeCurrentTable
		inHI = vinCloseTable + ":" + closeLongTable
	)
	save := func(values map[string]any) {
		t.Helper()
		up2eSave(t, s, values)
	}
	rulesDoc := func() map[string]any {
		t.Helper()
		// The rules the close reads (none: the chapter's built-in rules).
		vc, err := s.valuationContext("a_stat")
		if err != nil {
			t.Fatal(err)
		}
		rules, _ := s.closeRules(vc)
		if rules == "" {
			return nil
		}
		if filepath.Dir(rules) != filepath.Dir(own) {
			t.Fatalf("the close reads %s", rules)
		}
		raw, err := os.ReadFile(rules)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := yamlx.Decode(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	check := func(order string) {
		t.Helper()
		doc := rulesDoc()
		for key, want := range map[string]any{
			"replace.defaults.method": "vm20", "replace.spreads.method": "vm20",
			closeCostTable:                    "../../../naic/2027-01-31/table_a.csv",
			closeCurrentTable:                 "../../../naic/2027-01-31/tables_f_g.csv",
			closeLongTable:                    "../../../naic/2027-01-31/tables_h_i.csv",
			"replace.spreads.table":           "../../../naic/2027-01-31/tables_f_g.csv",
			"replace.spreads.long_term_table": "../../../naic/2027-01-31/tables_h_i.csv",
		} {
			if got := lookupPath(doc, key); got != want {
				t.Errorf("%s: %s = %v, want %v", order, key, got, want)
			}
		}
	}
	blank := func() {
		t.Helper()
		save(map[string]any{inA: nil, inFG: nil, inHI: nil})
		if doc := rulesDoc(); doc != nil {
			t.Fatalf("every table blank: the rules %v", doc)
		}
	}
	values := map[string]any{inA: a, inFG: fg, inHI: hi}
	for _, order := range [][3]string{
		{inA, inFG, inHI}, {inA, inHI, inFG},
		{inFG, inA, inHI}, {inFG, inHI, inA},
		{inHI, inA, inFG}, {inHI, inFG, inA},
	} {
		blank()
		for _, input := range order {
			save(map[string]any{input: values[input]})
		}
		check(fmt.Sprint(order))
	}
	for i := range 50 {
		blank()
		save(values)
		check(fmt.Sprintf("all three together, save %d", i+1))
	}
	// F and G blank again: H and I stay set for default costs and
	// reinvestment starts reading them again when F and G are saved.
	save(map[string]any{inFG: nil})
	doc := rulesDoc()
	if lookupPath(doc, "replace.spreads") != nil || lookupPath(doc, closeLongTable) != "../../../naic/2027-01-31/tables_h_i.csv" {
		t.Errorf("F and G blank: the rules %v", doc)
	}
	save(map[string]any{inFG: fg})
	check("F and G blanked and saved again")
}

// The first market write adds its close entry alongside the first table
// write. Both paths are read from the saved valuation and their files.
func TestUF1aTableAndScenarioSave(t *testing.T) {
	s, dir := usStatServer(t)
	setup := filepath.Join(dir, "a", "valuation.yaml")
	raw, err := os.ReadFile(setup)
	if err != nil {
		t.Fatal(err)
	}
	raw, err = patchLeaves(raw, map[string]any{"at_close": nil})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(setup, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	table := filepath.Join(dir, "naic", "2027-01-31", "table_a.csv")
	scenario := filepath.Join(dir, "goes", "2026-01-31", "goes_stochastic_20260131.csv")
	page := up2eSave(t, s, map[string]any{vinCloseTable + ":" + closeCostTable: table, inStochastic: scenario})
	if got := usStatRow(t, page, vinCloseTable+":"+closeCostTable)["value"]; got != table {
		t.Errorf("Table A = %v, want %s", got, table)
	}
	vc, err := s.valuationContext("a_stat")
	if err != nil {
		t.Fatal(err)
	}
	market, _, own := vc.closeMarket()
	if !own {
		t.Fatal("the close has no market file of its own")
	}
	snap, err := scenarios.LoadSnapshot(market)
	if err != nil {
		t.Fatal(err)
	}
	if set, _ := snap.ShockSet("vm20_stochastic"); set == nil || set.GOESFile != scenario {
		t.Errorf("the stochastic set = %+v, want %s", set, scenario)
	}
}
