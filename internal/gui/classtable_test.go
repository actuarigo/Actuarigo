package gui

import (
	"os"
	"path/filepath"
	"testing"
)

// The coverage check of a class key's table (TB1b): the starter bonds class
// reading investment_expense from a table with no row for AA and AAA has 3
// holdings without a row, by rating; a key that does not vary by holding
// is refused.
func TestClassTableCheck(t *testing.T) {
	s, dir := almModel(t)
	ps, _, err := modelAssets(s.files(), filepath.Join(dir, "projection.yaml"))
	if err != nil || len(ps) != 1 || len(ps[0].Classes) != 1 {
		t.Fatalf("portfolios %+v: %v", ps, err)
	}
	p, k := ps[0], ps[0].Classes[0]
	cls := resolve(dir, k.Assumptions)
	os.WriteFile(filepath.Join(filepath.Dir(cls), "inv_exp.csv"), []byte("rating,value\nA,0.001\nBBB,0.002\nBB,0.003\n"), 0o644)
	os.WriteFile(cls, []byte("format_version: 3\ninvestment_expense: {from_table: inv_exp.csv}\ndefaults: {rate: 0.001}\n"), 0o644)
	got, err := s.checkRateTable(rateTableCheckReq{Portfolio: p.Name, Class: k.Name, Key: "investment_expense", File: "inv_exp.csv"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Errors) != 0 || !got.Checked || got.Records != 12 || got.Missing != 3 || len(got.Combos) != 2 ||
		got.Combos[0].Combo != "rating AA" || got.Combos[0].Records != 2 || got.Combos[1].Combo != "rating AAA" {
		t.Fatalf("check %+v", got)
	}
	if got, err := s.checkRateTable(rateTableCheckReq{Portfolio: p.Name, Class: k.Name, Key: "defaults.rate"}); err != nil || got.Missing != 0 || !got.Checked {
		t.Fatalf("a key with no table: %+v, %v", got, err)
	}
	if _, err := s.checkRateTable(rateTableCheckReq{Portfolio: p.Name, Class: k.Name, Key: "defaults.method"}); err == nil {
		t.Fatal("a portfolio-wide key accepted")
	}
	// A missing table file is the load's one error, in plain words.
	os.Remove(filepath.Join(filepath.Dir(cls), "inv_exp.csv"))
	if got, _ := s.checkRateTable(rateTableCheckReq{Portfolio: p.Name, Class: k.Name, Key: "investment_expense"}); len(got.Errors) == 0 || got.Checked {
		t.Fatalf("missing table: %+v", got)
	}
}
