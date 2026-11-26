package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// planALLResult is a line with plan A (opening reserve 200) and a plan
// coded ALL (opening reserve 50), each its own group, and the total.
func planALLResult() projection.RunResult {
	res := projection.RunResult{Groups: map[string]*projection.Aggregate{}}
	a := projection.NewAggregate(3)
	a.OpeningReserve = 200
	copy(a.Reserves, []float64{210, 190, 150})
	x := projection.NewAggregate(3) // the policies whose plan_code is "ALL"
	x.OpeningReserve = 50
	copy(x.Reserves, []float64{40, 30, 20})
	all := projection.NewAggregate(3)
	all.Merge(a)
	all.Merge(x)
	res.Groups["A"], res.Groups["ALL"], res.Groups[projection.TotalGroup] = a, x, all
	return res
}

// nf-03 (SPEC_F2e): the policies of a plan coded ALL keep their reserve in
// the anchored total, and a ledger's row ALL is the total, not the plan.
func TestAuditAnchorPlanCodeALL(t *testing.T) {
	for _, body := range []string{"group,reserve\nA,240\n", "group,reserve\nA,240\nALL,999\n"} {
		res := planALLResult()
		factors, err := anchorReserves(&res, ledgerOf(t, body), true, nil)
		if err != nil {
			t.Fatal(err)
		}
		if factors["ALL"] != 1 {
			t.Errorf("%q: plan ALL factor %v, want 1 (unscaled: the ledger's ALL is the total)", body, factors["ALL"])
		}
		if got := res.Groups[projection.TotalGroup].OpeningReserve; !near(got, 290, 1e-12) {
			t.Errorf("%q: total opening reserve after anchoring %v, want 290 (240 + 50 unscaled)", body, got)
		}
		if got := res.Groups[projection.TotalGroup].Reserves[0]; !near(got, 1.2*210+40, 1e-12) {
			t.Errorf("%q: total reserve month 1 after anchoring %v, want %v", body, got, 1.2*210+40)
		}
	}
	res := planALLResult()
	_, err := anchorReserves(&res, ledgerOf(t, "group,reserve\nA,240\nALL,290\n"), false, nil)
	if err == nil || !strings.Contains(err.Error(), `group "ALL" is in the projection but has no reserve`) || !strings.Contains(err.Error(), "is the projection's total") {
		t.Errorf("plan ALL missing from the ledger: %v", err)
	}
	led := ledgerOf(t, "group,reserve\nA,240\nALL,290\n")
	if !led.HasGroup(projection.TotalGroup) || led.HasGroup("ALL") {
		t.Error("a ledger's row ALL is read as the total")
	}
}

// A line with a plan coded ALL: aggregate_summary.csv has a row for each
// plan, the plan ALL among them, and the total last, their sum; the run log
// warns once.
func TestRunPlanCodeALL(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mps, err := os.ReadFile(filepath.Join(td, "modelpoints.csv"))
	if err != nil {
		t.Fatal(err)
	}
	inforce := filepath.Join(dir, "modelpoints.csv")
	if err := os.WriteFile(inforce, bytes.ReplaceAll(mps, []byte(",MP3,"), []byte(",ALL,")), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, "projection.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: preneed\n    product: preneed\n" +
		"    inforce: " + inforce + "\n" +
		"    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_standard.yaml") + "\n" +
		"    assumptions: " + filepath.Join(td, "liability_assumptions_ledger.yaml") + "\n"
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none", Financials: "none",
		Out: filepath.Join(dir, "out"), Workers: 1, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(o.Out, "preneed", "aggregate_summary.csv"))
	var groups []string
	for _, r := range rows[1:] {
		groups = append(groups, r[0])
	}
	if strings.Join(groups, " ") != "A1 ALL MP10 MP5 SP ALL" {
		t.Fatalf("groups %v, want the plans (ALL among them) and the total ALL last", groups)
	}
	col := func(name string) int {
		for i, h := range rows[0] {
			if h == name {
				return i
			}
		}
		t.Fatalf("no column %s", name)
		return -1
	}
	for _, name := range []string{"records", "policies", "opening_reserve"} {
		c, sum := col(name), 0.0
		for _, r := range rows[1 : len(rows)-1] {
			sum += num(t, r[c])
		}
		if total := num(t, rows[len(rows)-1][c]); !near(total, sum, 1e-9) {
			t.Errorf("%s: total %v, want the sum of the plans %v", name, total, sum)
		}
	}
	if plan := rows[2]; num(t, plan[col("records")]) != 6 {
		t.Errorf("plan ALL row %v, want MP3's 6 records", plan)
	}
	if n := strings.Count(log.String(), `plan code "ALL" is also the label of the projection's total`); n != 1 {
		t.Errorf("warned %d times, want once:\n%s", n, log.String())
	}

	// No plan coded ALL: no warning.
	log.Reset()
	o.Projection, o.Out = anchoredProjection(t, ""), filepath.Join(dir, "plain")
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "label of the projection's total") {
		t.Errorf("warned without a plan coded ALL:\n%s", log.String())
	}
}
