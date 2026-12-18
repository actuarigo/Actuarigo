package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestRecordIndexNames: a record uses the named index of a strategy it
// holds funds in or allocates premium to, and not of one it lists with
// neither or the basis offers and it does not list (UA1e). The fixed
// indexed annuity cases; the indexed universal life ones run on the
// all-products close (reporting/period/ua1e_test.go).
func TestRecordIndexNames(t *testing.T) {
	src := "../../testdata/examples_legacy/fia"
	tables, err := filepath.Abs("../../tables")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"projection.yaml", "inforce_layout.yaml", "index_scenarios.yaml", "liability_assumptions.yaml"} {
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		switch name {
		case "projection.yaml":
			text = strings.Replace(text, "    reserve_method: account_value\n", "", 1)
		case "liability_assumptions.yaml":
			text = strings.ReplaceAll(text, "../../../tables", tables)
			text = strings.Replace(text, "  default_premium_allocation: {FIXED: 0.10, SP500_CAP: 0.40, SP500_TRIGGER: 0.50}",
				"    - name: NDX_CAP\n      method: cap\n      term_months: 12\n      index: NDX\n      cap_by_policy_year: [0.07]\n      option_budget_pct_by_policy_year: [0.03]\n"+
					"  default_premium_allocation: {FIXED: 0.10, SP500_CAP: 0.40, SP500_TRIGGER: 0.50, NDX_CAP: 0}", 1)
		case "index_scenarios.yaml":
			text = strings.Replace(text, "  - {index: SP500, column: SP500}", "  - {index: SP500, column: SP500}\n  - {index: NDX, column: NDX}", 1)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	levels, err := os.ReadFile(filepath.Join(src, "index_scenarios.csv"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for i, row := range strings.Split(strings.TrimSpace(string(levels)), "\n") {
		cells := strings.Split(row, ",")
		if i == 0 {
			rows = append(rows, row+",NDX")
		} else {
			rows = append(rows, row+","+cells[2])
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index_scenarios.csv", strings.Join(rows, "\n")+"\n")
	write("inforce.csv", "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,strategies,strategy_values,strategy_premium_allocation\n"+
		"UNLISTED,FIA7,M,60,2024-06-15,1,single,1,100000,,FIXED|SP500_CAP,10000|40000,\n"+
		"HELD,FIA7,M,60,2024-06-15,1,single,1,100000,,FIXED|NDX_CAP,10000|5000,\n"+
		"ALLOCATED,FIA7,M,60,2024-06-15,1,single,1,100000,,FIXED|SP500_CAP|NDX_CAP,10000|40000|0,0.5|0.4|0.1\n"+
		"EMPTY,FIA7,M,60,2024-06-15,1,single,1,100000,,FIXED|SP500_CAP|NDX_CAP,10000|40000|0,0.6|0.4|0\n"+
		"NEW,FIA7,M,60,2026-01-31,1,single,1,100000,0,FIXED|SP500_CAP|NDX_CAP,0|0|0,\n")
	m, err := LoadModel(Options{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"})
	if err != nil {
		t.Fatal(err)
	}
	if all, err := m.IndexNames("fia"); err != nil || !slices.Equal(all, []string{"NDX", "SP500"}) {
		t.Fatalf("the basis's indices = %v, %v", all, err)
	}
	read, err := m.RecordIndexNames("fia")
	if err != nil || read == nil {
		t.Fatalf("RecordIndexNames: %v", err)
	}
	want := map[string][]string{
		"UNLISTED":  {"SP500"},        // the basis's NDX strategy unused
		"HELD":      {"NDX"},          // a value in it
		"ALLOCATED": {"NDX", "SP500"}, // nothing in it today, a share of premium
		"EMPTY":     {"SP500"},        // listed with no value and no share
		"NEW":       {"SP500"},        // the default allocation gives it none
	}
	got := map[string][]string{}
	rejected, err := m.Records("fia", func(mp *projection.ModelPoint) error {
		got[mp.ID] = read(mp)
		return nil
	})
	if err != nil || len(rejected) != 0 {
		t.Fatalf("records: %v, rejected %v", err, rejected)
	}
	for id, w := range want {
		if !slices.Equal(got[id], w) {
			t.Errorf("%s uses %v, want %v", id, got[id], w)
		}
	}
}
