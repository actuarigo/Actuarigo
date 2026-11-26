package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeULProjection writes a projection YAML with one UL line on the UL
// test fixtures, holding the account value as its reserve. With scenarios
// set, its basis reads interest_scenarios_3 (base, up and down).
func writeULProjection(t *testing.T, scenarios bool) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join(td, "liability_assumptions_ul.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	basis := strings.NewReplacer("../tables/", filepath.Join(td, "../tables")+"/", "table: ul_", "table: "+td+"/ul_",
		"interest_scenarios: interest_scenarios.yaml", "interest_scenarios: "+td+"/interest_scenarios.yaml").Replace(string(src))
	if scenarios {
		basis = strings.Replace(basis, "/interest_scenarios.yaml", "/interest_scenarios_3.yaml", 1)
	}
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("basis.yaml", basis)
	write("reserves_av.yaml", "method: account_value\n")
	return write("projection.yaml", `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - name: ul
    product: ul
    inforce: `+filepath.Join(td, "modelpoints_ul.csv")+`
    inforce_layout: `+filepath.Join(td, "inforce/actuarigo_ul.yaml")+`
    assumptions: basis.yaml
    reserves: reserves_av.yaml
`)
}

// A UL line runs end to end with the account value as its reserve and the
// financial statements (NIER), and its detail file has the UL columns.
func TestRunULLine(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeULProjection(t, false), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "UL_A_M50_CORRIDOR", PolicySummary: true}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	// The opening reserve is the in-force account value.
	rows := readCSV(t, filepath.Join(out, "ul", "aggregate_summary.csv"))
	col := func(rows [][]string, name string) int {
		for i, h := range rows[0] {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s in %v", name, rows[0])
		return 0
	}
	want := 0.0
	for _, mp := range readCSV(t, "../../testdata/modelpoints_ul.csv")[1:] {
		n, _ := strconv.ParseFloat(mp[6], 64)
		av, _ := strconv.ParseFloat(mp[10], 64)
		want += n * av
	}
	all := rows[len(rows)-1] // the line total, after its plan codes
	if all[0] != "ALL" {
		t.Fatalf("last group %s, want ALL", all[0])
	}
	if got, _ := strconv.ParseFloat(all[col(rows, "opening_reserve")], 64); got != want {
		t.Fatalf("opening reserve %v, want the in-force account value %v", got, want)
	}
	detail := readCSV(t, filepath.Join(out, "ul", "UL_A_M50_CORRIDOR_cashflows.csv"))
	if v := detail[1][col(detail, "corridor_binding")]; v != "1.0000000000" {
		t.Fatalf("corridor_binding %s in the first month, want 1", v)
	}
	if detail[1][col(detail, "reserve_eom")] != detail[1][col(detail, "account_value_eom")] {
		t.Fatal("the reserve should be the account value")
	}
	for _, name := range []string{"income_statement_annual.csv", "balance_sheet_monthly.csv", "ul/policy_summary.csv"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Error(err)
		}
	}
}

// A UL line whose crediting reads the scenario runs once per scenario, and
// scenario 1 is byte for byte a single run.
func TestRunULScenarios(t *testing.T) {
	base := Options{Projection: writeULProjection(t, true), Reserves: "none", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Detail: "UL_B_F40", PolicySummary: true}
	single := base
	single.Out = t.TempDir()
	if err := Run(context.Background(), single); err != nil {
		t.Fatal(err)
	}
	multi := base
	multi.Out, multi.Scenarios = t.TempDir(), "all"
	if err := Run(context.Background(), multi); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"aggregate_cashflows.csv", "income_statement_annual.csv", "ul/policy_summary.csv", "ul/UL_B_F40_cashflows.csv"} {
		x, err1 := os.ReadFile(filepath.Join(single.Out, name))
		y, err2 := os.ReadFile(filepath.Join(multi.Out, "scenario_1", name))
		if err1 != nil || err2 != nil || !bytes.Equal(x, y) {
			t.Errorf("%s: scenario 1 differs from a single run (%v, %v)", name, err1, err2)
		}
	}
	rows := readCSV(t, filepath.Join(multi.Out, "scenario_summary.csv"))
	if len(rows) != 1+3*2 {
		t.Fatalf("%d rows in scenario_summary.csv, want a header and 3 scenarios × (ul + ALL)", len(rows))
	}
	pvs := map[string]bool{}
	for _, r := range rows[1:] {
		if r[1] == "ul" {
			pvs[strings.Join(r[2:], ",")] = true
		}
	}
	if len(pvs) != 3 {
		t.Fatal("the three scenarios should give three different results")
	}
}

// On the net cash value trigger a policy just issued (the UL fixture's
// UL_A_M35_NEW, issued on the valuation date, with its first premium, 2,400,
// as its account value: its surrender charge is above it) lapses in its
// first policy months with an account value above 0: the run log warns,
// naming the line, the cell and the key; with the trigger from policy year
// 11 it does not.
func TestEarlyNetCashValueLapseWarning(t *testing.T) {
	for _, c := range []struct {
		keys string
		warn bool
	}{
		{"  lapse_trigger: net_cash_value\n  grace_period_months: 2\n", true},
		{"  lapse_trigger: net_cash_value\n  grace_period_months: 2\n  net_cash_value_trigger_from_policy_year: 11\n", false},
	} {
		proj := writeULProjection(t, false)
		basis := filepath.Join(filepath.Dir(proj), "basis.yaml")
		src, err := os.ReadFile(basis)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(basis, []byte(strings.Replace(string(src), "\nuniversal_life:\n", "\nuniversal_life:\n"+c.keys, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		mps, err := os.ReadFile("../../testdata/modelpoints_ul.csv")
		if err != nil {
			t.Fatal(err)
		}
		const newRow = "UL_A_M35_NEW,UL1,M,35,2026-01-31,250000,40,annual,65,2400,0,"
		if !strings.Contains(string(mps), newRow) {
			t.Fatal("test setup: no UL_A_M35_NEW row")
		}
		inforce := filepath.Join(filepath.Dir(proj), "inforce.csv")
		if err := os.WriteFile(inforce, []byte(strings.Replace(string(mps), newRow, strings.TrimSuffix(newRow, "0,")+"2400,", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		pj, err := os.ReadFile(proj)
		if err != nil {
			t.Fatal(err)
		}
		abs, _ := filepath.Abs("../../testdata/modelpoints_ul.csv")
		if err := os.WriteFile(proj, []byte(strings.Replace(string(pj), abs, inforce, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		if err := Run(context.Background(), Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: t.TempDir(), Log: &log}); err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(log.String(), "lapsed through the net cash value trigger")
		if got != c.warn {
			t.Fatalf("%q: warning %v, want %v; log:\n%s", c.keys, got, c.warn, log.String())
		}
		if c.warn {
			for _, want := range []string{"warning     ul: 38.80 policies in 1 cell (UL_A_M35_NEW) lapsed", "universal_life.net_cash_value_trigger_from_policy_year"} {
				if !strings.Contains(log.String(), want) {
					t.Errorf("log lacks %q:\n%s", want, log.String())
				}
			}
		}
	}
}
