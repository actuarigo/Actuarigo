package gui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
)

// The fixed earned rate from a table (PJ1c, drawn by PJ3b): the statements
// document reads {from_table: file} as nier's value and saves it back as
// written; a number still saves as a number; the file loads either way.
func TestNIERTableSaves(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	fin := filepath.Join(dir, "financials.yaml")
	os.MkdirAll(filepath.Join(dir, "tables"), 0o755)
	os.WriteFile(filepath.Join(dir, "tables", "earned_rate.csv"), []byte("projection_year,value\n1,0.05\n2,0.045\n"), 0o644)
	os.WriteFile(fin, []byte("format_version: 3\n\ninvestment_income: nier\nnier: 0.05\ninitial_surplus: 0\n"), 0o644)
	s := &Server{}

	d := apiGetDoc(t, s, docFinancials, fin, "")
	req := reqFrom(d, "")
	req.Values["nier"] = map[string]any{"from_table": filepath.Join(dir, "tables", "earned_rate.csv")}
	if r := apiSaveDoc(t, s, req); r["saved"] != true || r["ok"] != true {
		t.Fatalf("a table: %v", r)
	}
	raw, _ := os.ReadFile(fin)
	if !strings.Contains(string(raw), "nier: {from_table: tables/earned_rate.csv}") {
		t.Errorf("saved:\n%s", raw)
	}
	cfg, err := financials.LoadConfig(fin)
	if err != nil || cfg.NIERTable == "" || cfg.NIERSchedule == nil {
		t.Fatalf("loads %v: table %q, schedule %v", err, cfg.NIERTable, cfg.NIERSchedule)
	}
	if got := apiGetDoc(t, s, docFinancials, fin, "").Values["nier"]; numberTableFile(got) != "tables/earned_rate.csv" {
		t.Errorf("read back %#v", got)
	}

	// The table page's own write: the one rule it sets on a field.
	req = reqFrom(apiGetDoc(t, s, docFinancials, fin, ""), "")
	req.Values["nier"] = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "tables/earned_rate.csv"}}}
	if r := apiSaveDoc(t, s, req); r["saved"] != true || r["ok"] != true {
		t.Fatalf("the table page's rule: %v", r)
	}
	if raw, _ := os.ReadFile(fin); !strings.Contains(string(raw), "nier: {from_table: tables/earned_rate.csv}") {
		t.Errorf("saved from the table page:\n%s", raw)
	}

	// A number again: a number.
	req = reqFrom(apiGetDoc(t, s, docFinancials, fin, ""), "")
	req.Values["nier"] = 0.04
	if r := apiSaveDoc(t, s, req); r["saved"] != true || r["ok"] != true {
		t.Fatalf("a number: %v", r)
	}
	if raw, _ := os.ReadFile(fin); !strings.Contains(string(raw), "nier: 0.04\n") {
		t.Errorf("saved a number:\n%s", raw)
	}
}

// numberTableFile is a page value's {from_table} file ("" for none).
func numberTableFile(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["from_table"].(string)
	return s
}

// The table page's input for nier is its schema row's: by projection year
// alone, one rate a row.
func TestNIERTableInput(t *testing.T) {
	in := inputOf("nier", false, "")
	if !slices.Equal(in.Indexes, []string{"projection_year"}) || in.Default != "projection_year" || !in.OneIndex || !in.IndexesOnly || in.Value != "value" || !in.Generic || !in.Writable {
		t.Errorf("nier's table input: %+v", in)
	}
	// A liability assumption keeps its own.
	if in := inputOf("lapse.table", false, ""); slices.Equal(in.Indexes, []string{"projection_year"}) || in.IndexesOnly {
		t.Errorf("lapse.table's input took nier's: %+v", in)
	}
}

// Home reads the rate's table: the table's name in place of a rate.
func TestHomeNIERTable(t *testing.T) {
	s, model := homeModel(t)
	os.WriteFile(filepath.Join(model, "fin_nier.yaml"), []byte("investment_income: nier\nnier: {from_table: tables/earned_rate.csv}\n"), 0o644)
	var run homeProjection
	for _, p := range getHomeOf(t, s).Projections {
		if p.Name == "run" {
			run = p
		}
	}
	if a := run.Assets; a.Income != "nier" || a.NIERRate != nil || a.NIERTable != "earned_rate" {
		t.Errorf("Home's assets: %+v", a)
	}
}

// The loader's refusals of nier reach a page in plain words: no key, no
// YAML form, no column names.
func TestNIERMessagesPlain(t *testing.T) {
	for _, msg := range []string{
		"financials.yaml: nier: give a rate (a decimal, e.g. 0.05) or a table of rates by projection year ({from_table: file})",
		"financials.yaml: nier: table tables/x.csv: give the rates by projection year alone (columns projection_year and value): the earned rate varies by nothing else",
	} {
		got := uiMessage(errors.New(msg)).Text
		for _, bad := range []string{"nier", "from_table", "projection_year", "{"} {
			if strings.Contains(got, bad) {
				t.Errorf("%q reads %q (has %q)", msg, got, bad)
			}
		}
	}
}
