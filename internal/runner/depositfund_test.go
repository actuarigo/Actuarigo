package runner

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The fund by deposit year through a run (UC2f): a line on the
// change-in-fund basis with no file is valued as on the issue-year basis,
// its run log saying once how many records that was; a line naming the file
// values a two-cohort record on its two years' rates.
func TestFundByDepositYearRun(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tables := filepath.ToSlash(filepath.Join(td, "..", "tables"))
	// Table rates by year: surrender 4.25% and Plan A 5% for every year
	// from 2000 to 2030 but 2024, 3.75% and 4.5% for 2024, at every
	// guarantee duration.
	rateTable := func(name string, r, r24 float64) string {
		var b strings.Builder
		b.WriteString("issue_year,duration_band,rate\n")
		for y := 2000; y <= 2030; y++ {
			v := r
			if y == 2024 {
				v = r24
			}
			for _, d := range []string{"le10", "10to20", "gt20"} {
				fmt.Fprintf(&b, "%d,%s,%v\n", y, d, v)
			}
		}
		return write(name, b.String())
	}
	surrender, planA := rateTable("surrender.csv", 0.0425, 0.0375), rateTable("plan_a.csv", 0.05, 0.045)
	reserves := func(name, basis string) string {
		b := write(name+"_basis.yaml", "label: {valuation_basis: cif test, regulatory_regime: \"US statutory (NAIC), unvetted\"}\n"+
			"rate_tables:\n  surrender: "+surrender+"\n  plan_a: "+planA+"\nproducts:\n  fda:\n    bands:\n"+
			"      - {name: D, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: "+tables+"/USA_Mortality/2012_iam_period_anb.csv,\n"+
			"         surrender_rate: {table: surrender}, plan_a_rate: {table: plan_a}, annuity_rate_basis: "+basis+",\n"+
			"         options: {stream_horizon_years: 30}}\n")
		return write(name+"_reserves.yaml", "method: us_stat\nvaluation_basis: "+b+"\n")
	}
	issueYear, cif := reserves("issue", "issue_year"), reserves("cif", "change_in_fund")
	us := filepath.Join(td, "us_stat")
	projection := func(name, res, fund string) string {
		body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
			"  - name: us_fda\n    product: fda\n    inforce: " + filepath.Join(us, "fixture_fda.csv") +
			"\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fda.yaml") +
			"\n    assumptions: " + filepath.Join(us, "d1_fda.yaml") + "\n    reserves: " + res + "\n"
		if fund != "" {
			body += "    fund_by_deposit_year: " + write(name+"_fund.csv", fund) + "\n"
		}
		return write(name+".yaml", body)
	}
	run := func(name, proj string) (map[string]float64, string) {
		t.Helper()
		out := filepath.Join(dir, name)
		var log bytes.Buffer
		o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", PolicySummary: true, Workers: 1, Batch: 100, Out: out, Log: &log}
		if err := Run(t.Context(), o); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, log.String())
		}
		f, err := os.Open(filepath.Join(out, "us_fda", "policy_summary.csv"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		col := map[string]int{}
		for i, h := range rows[0] {
			col[h] = i
		}
		got := map[string]float64{}
		for _, r := range rows[1:] {
			v, err := strconv.ParseFloat(r[col["opening_reserve"]], 64)
			if err != nil {
				t.Fatal(err)
			}
			got[r[col["id"]]] = v
		}
		return got, log.String()
	}
	const blankNote, scaledNote = "records have no fund by deposit year and are valued with their whole fund from the issue year", "shares did not sum to 1 and were scaled to 1"

	base, baseLog := run("issue", projection("issue", issueYear, ""))
	if strings.Contains(baseLog, blankNote) {
		t.Errorf("issue-year basis: the change-in-fund note is in the run log:\n%s", baseLog)
	}
	// §3.3: no file on the change-in-fund basis: the issue-year values, and
	// the one line.
	noFile, log := run("nofile", projection("nofile", cif, ""))
	for id, v := range base {
		if noFile[id] != v {
			t.Errorf("no file: %s opening reserve %v, want the issue-year basis's %v", id, noFile[id], v)
		}
	}
	if n := strings.Count(log, blankNote); n != 1 || !strings.Contains(log, "us_fda: change-in-fund basis: 4 "+blankNote) {
		t.Errorf("no file: the note %d times, want once for 4 records:\n%s", n, log)
	}
	if strings.Contains(log, "fund_by_deposit_year") {
		t.Errorf("the run log names the key:\n%s", log)
	}

	// A line naming the file: MYGA_F60 (issued 2022) has 60% of its fund
	// from 2022 and 40% from 2024, given as 0.9 and 0.6 (scaled); D1_M65
	// and the other two records have no rows.
	two, log := run("two", projection("two", cif, "id,deposit_year,fund_share\nMYGA_F60,2022,0.9\nMYGA_F60,2024,0.6\n"))
	all22, _ := run("all22", projection("all22", cif, "id,deposit_year,fund_share\nMYGA_F60,2022,1\n"))
	all24, _ := run("all24", projection("all24", cif, "id,deposit_year,fund_share\nMYGA_F60,2024,1\n"))
	if all22["MYGA_F60"] != base["MYGA_F60"] || two["D1_M65"] != base["D1_M65"] {
		t.Errorf("all from the issue year %v and the record with no rows %v, want the issue-year basis's %v and %v",
			all22["MYGA_F60"], two["D1_M65"], base["MYGA_F60"], base["D1_M65"])
	}
	if v := two["MYGA_F60"]; !(all22["MYGA_F60"] < v && v < all24["MYGA_F60"]) {
		t.Errorf("two cohorts: %v, want between all 2022's %v and all 2024's %v", v, all22["MYGA_F60"], all24["MYGA_F60"])
	}
	if !strings.Contains(log, "3 "+blankNote) || !strings.Contains(log, "1 records' deposit year "+scaledNote) {
		t.Errorf("two cohorts: the run log's note:\n%s", log)
	}
}
