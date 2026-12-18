package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// nbPreneed loads the preneed line's layout and basis, for plans.
func nbPreneed(t *testing.T) (*projection.InforceLayout, *assumptions.Basis) {
	t.Helper()
	l, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis("../../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return l, b
}

// writePlan writes a plan YAML (and cells CSV, when given) to a temp
// folder; cells: in the plan names nb_cells.csv there, or the shipped
// preneed cells when cells is "".
func writePlan(t *testing.T, plan, cells string) string {
	t.Helper()
	dir := t.TempDir()
	if cells == "" {
		td, _ := filepath.Abs("../../testdata")
		cells = mustReadFile(t, td+"/nb_cells_preneed.csv")
	}
	if err := os.WriteFile(filepath.Join(dir, "nb_cells.csv"), []byte(cells), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "plan.yaml")
	if err := os.WriteFile(p, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// monthStarts are the first days of n projection months from February
// 2026 (the test valuation date is 2026-01-31).
func monthStarts(n int) []time.Time {
	out := make([]time.Time, n)
	for m := range out {
		out[m] = time.Date(2026, 2+time.Month(m), 1, 0, 0, 0, 0, time.UTC)
	}
	return out
}

func planIssues(t *testing.T, plan, cells string, months int) ([]projection.ModelPoint, []string, *Plan) {
	t.Helper()
	l, b := nbPreneed(t)
	p, err := LoadPlan(writePlan(t, plan, cells), l, projection.ProductPreneed, b)
	if err != nil {
		t.Fatal(err)
	}
	starts := monthStarts(months)
	issues, warns, err := p.schedule(starts)
	if err != nil {
		t.Fatal(err)
	}
	return p.modelPoints(issues, starts), warns, p
}

// Counts: per month, or per year × seasonality, × growth by year from the
// period's from, × the cell's normalized weight; one model point per cell
// per month, id <row>_<YYYYMM>, dated the first of the projection month,
// cohort the issue year unless the cell gives one.
func TestPlanCounts(t *testing.T) {
	season := "[0.08, 0.07, 0.08, 0.08, 0.09, 0.09, 0.08, 0.08, 0.09, 0.09, 0.08, 0.09]"
	mps, warns, p := planIssues(t, `cells: nb_cells.csv
issues:
  - {from: 2026-02, to: 2026-12, policies_per_month: 150}
  - {from: 2027-01, to: 2030-12, policies_per_year: 2400, growth_per_year: 0.03}
seasonality: `+season+"\n", "", 600)
	if len(warns) != 0 {
		t.Errorf("warnings: %v", warns)
	}
	if len(mps) != 59*4 {
		t.Fatalf("%d model points, want %d", len(mps), 59*4)
	}
	seasonality := []float64{0.08, 0.07, 0.08, 0.08, 0.09, 0.09, 0.08, 0.08, 0.09, 0.09, 0.08, 0.09}
	weights := []float64{0.35, 0.30, 0.20, 0.15}
	total := 0.0
	for i, mp := range mps {
		cell, month := i%4, i/4
		d := time.Date(2026, 2+time.Month(month), 1, 0, 0, 0, 0, time.UTC)
		want := 150.0
		if d.Year() >= 2027 {
			want = 2400 * seasonality[d.Month()-1] * math.Pow(1.03, float64(d.Year()-2027))
		}
		want *= weights[cell]
		if !mp.IssueDate.Equal(d) || math.Abs(mp.PolicyCount-want) > 1e-9 {
			t.Fatalf("%s: %v, %v policies, want %v, %v", mp.ID, mp.IssueDate, mp.PolicyCount, d, want)
		}
		if id := d.Format("200601"); mp.ID != string(rune('1'+cell))+"_"+id || mp.Cohort != d.Format("2006") {
			t.Fatalf("model point %d: id %s, cohort %s", i, mp.ID, mp.Cohort)
		}
		total += mp.PolicyCount
	}
	want := 150*11 + 2400*(1+1.03+1.03*1.03+1.03*1.03*1.03)
	if math.Abs(total-want) > 1e-6 {
		t.Errorf("issued %v, want %v", total, want)
	}
	if p.Cells[0].ModelPoint.Face != 8000 || p.Cells[3].ModelPoint.Attrs["graded_schedule"] != "0.25|0.50|0.75" { // its limited death benefit's schedule (SPEC_L2)
		t.Errorf("cells: %+v", p.Cells)
	}
}

// planCell is the index in p.Cells of the cell an issue's id (<row>_YYYYMM)
// names.
func planCell(t *testing.T, p *Plan, id string) int {
	t.Helper()
	row, err := strconv.Atoi(strings.SplitN(id, "_", 2)[0])
	i := slices.IndexFunc(p.Cells, func(c projection.Cell) bool { return c.Row == row })
	if err != nil || i < 0 {
		t.Fatalf("%s: no cell", id)
	}
	return i
}

// size annual_premium and face put the plan in dollars: each cell's
// policies are its dollars over its annual premium (a single premium as
// it is) or face, so the issues' annual premium (or face) adds up to the
// plan's.
func TestPlanSizes(t *testing.T) {
	for _, size := range []string{sizeAnnualPremium, sizeFace} {
		mps, _, p := planIssues(t, `cells: nb_cells.csv
issues: [{from: 2026-03, to: 2026-05, policies_per_month: 1000000}]
size: `+size+"\n", "", 24)
		dollars := 0.0
		for _, mp := range mps {
			dollars += mp.PolicyCount * p.cellSize(planCell(t, p, mp.ID), &mp)
			if !strings.HasSuffix(mp.ID, "_202603") && !strings.HasSuffix(mp.ID, "_202604") && !strings.HasSuffix(mp.ID, "_202605") {
				t.Errorf("%s: id", mp.ID)
			}
		}
		if math.Abs(dollars-3e6) > 1e-6 {
			t.Errorf("%s: %v dollars, want 3,000,000", size, dollars)
		}
	}
	// Cell 3 pays 160 a month, so 1,920 a year.
	if s := (&Plan{Size: sizeAnnualPremium}).cellSize(0, &projection.ModelPoint{PremiumMode: projection.Monthly, ModalPremium: 160}); s != 1920 {
		t.Errorf("annual premium %v", s)
	}
}

// Months past the horizon are dropped with a warning (months before the
// projection start too: TestPlanMonthsBeforeStart).
func TestPlanHorizon(t *testing.T) {
	mps, warns, _ := planIssues(t, "cells: nb_cells.csv\nissues: [{from: 2027-11, to: 2028-04, policies_per_month: 10}]\n", "", 24)
	if len(mps) != 3*4 || len(warns) != 1 || !strings.Contains(warns[0], "3 months past the projection horizon") {
		t.Errorf("%d model points, warnings %v", len(mps), warns)
	}
}

// A plan loads strictly, and its cells are policies at issue in the line's
// layout.
func TestPlanErrors(t *testing.T) {
	good := "cells: nb_cells.csv\nissues: [{from: 2026-02, to: 2026-04, policies_per_month: 10}]\n"
	header := "plan_code,sex,issue_age,face,face_growth,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort"
	row := "A1,M,55,8000,0.02,single,1,6200,N,,,N,,,,standard,nonsmoker,"
	cases := map[string]struct{ plan, cells string }{
		"give one of policies_per_month and policies_per_year":   {"cells: nb_cells.csv\nissues: [{from: 2026-02, to: 2026-04}]\n", ""},
		"must be a month, YYYY-MM":                               {"cells: nb_cells.csv\nissues: [{from: 2026-02-01, to: 2026-04, policies_per_month: 1}]\n", ""},
		"is before from":                                         {"cells: nb_cells.csv\nissues: [{from: 2026-05, to: 2026-04, policies_per_month: 1}]\n", ""},
		"overlaps issues[0]":                                     {"cells: nb_cells.csv\nissues: [{from: 2026-02, to: 2026-06, policies_per_month: 1}, {from: 2026-06, to: 2026-08, policies_per_month: 1}]\n", ""},
		"seasonality has 3 shares":                               {good + "seasonality: [0.5, 0.25, 0.25]\n", ""},
		"seasonality shares sum to":                              {good + "seasonality: [0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.2]\n", ""},
		`issue_day "mid" must be first`:                          {good + "issue_day: mid\n", ""},
		"issues[0].growth_per_year = -1 must be greater than -1": {"cells: nb_cells.csv\nissues: [{from: 2026-02, to: 2026-04, policies_per_month: 10, growth_per_year: -1}]\n", ""},
		"issues[0].policies_per_year = -5 must not be negative":  {"cells: nb_cells.csv\nissues: [{from: 2026-02, to: 2026-04, policies_per_year: -5}]\n", ""},
		"seasonality[11] = -0.1 must not be negative":            {good + "seasonality: [0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1, 0.2, -0.1]\n", ""},
		`size "count" must be`:                                   {good + "size: count\n", ""},
		"unknown field":                                          {good + "growth: 0.03\n", ""},
		"has no weight column":                                   {good, header + "\n" + row + "\n"},
		"(id): a cell has none":                                  {good, "id," + header + ",weight\nX," + row + ",1\n"},
		"(issue_date): the plan sets the issue dates":            {good, "issue_date," + header + ",weight\n2026-01-01," + row + ",1\n"},
		"weight = -1 must not be negative":                       {good, header + ",weight\n" + row + ",-1\n"},
		"the weights add up to 0":                                {good, header + ",weight\n" + row + ",0\n"},
		"cells line 2":                                           {good, header + ",weight\nA1,X,55,8000,0.02,single,1,6200,N,,,N,,,,standard,nonsmoker,,1\n"},
	}
	l, b := nbPreneed(t)
	for want, c := range cases {
		if _, err := LoadPlan(writePlan(t, c.plan, c.cells), l, projection.ProductPreneed, b); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v", want, err)
		}
	}
	// No cells and no mix: one cell, every field at its blank meaning
	// (UI02_2c); with no parent to inherit from, a blank sex is male and a
	// blank issue age 0 (decided 2026-11-05). A sex code
	// given and wrong is still refused ("cells line 2" above).
	p, err := LoadPlan(writePlan(t, "issues: [{from: 2026-02, to: 2026-04, policies_per_month: 10}]\n", ""), l, projection.ProductPreneed, b)
	if err != nil {
		t.Fatalf("a plan with no cells: %v", err)
	}
	if len(p.Cells) != 1 || p.Cells[0].ModelPoint.Sex != assumptions.Male || p.Cells[0].ModelPoint.IssueAge != 0 {
		t.Errorf("a plan with no cells: %d cells, %+v", len(p.Cells), p.Cells)
	}
	// A value at the valuation date has no place in a cell.
	fl, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fb, err := loadFixture(t, "../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../../testdata")
	fda := strings.SplitN(mustReadFile(t, td+"/modelpoints_fda.csv"), "\n", 3)
	cells := strings.Replace(fda[0], "id,", "", 1)
	cells = strings.Replace(cells, "issue_date,", "", 1) + ",weight\n"
	rec := strings.Split(fda[1], ",")
	head := strings.Split(fda[0], ",")
	var vals []string
	for i, h := range head {
		if h != "id" && h != "issue_date" {
			vals = append(vals, rec[i])
		}
	}
	if _, err := LoadPlan(writePlan(t, good, cells+strings.Join(vals, ",")+",1\n"), fl, projection.ProductFDA, fb); err == nil || !strings.Contains(err.Error(), "account_value describes a policy already in force") {
		t.Errorf("account value in a cell: err = %v", err)
	}
	// A credited rate is the first period's rate of a policy in force: a
	// cell's comes from the issue path.
	rated := strings.Replace(cells, ",weight", ",credited_rate,weight", 1)
	vals[slices.Index(head, "account_value")-2] = ""
	rl, err := projection.ParseInforceLayout([]byte(mustReadFile(t, td+"/inforce/actuarigo_fda.yaml")+"  credited_rate: {column: credited_rate}\n"), "fda with credited_rate")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPlan(writePlan(t, good, rated+strings.Join(vals, ",")+",0.04,1\n"), rl, projection.ProductFDA, fb); err == nil || !strings.Contains(err.Error(), "credited_rate describes a policy already in force") {
		t.Errorf("credited rate in a cell: err = %v", err)
	}
	// size annual_premium needs the cells' premiums.
	fb.Premium = &assumptions.Premium{}
	if _, err := LoadPlan(writePlan(t, good+"size: annual_premium\n", ""), l, projection.ProductPreneed, fb); err == nil || !strings.Contains(err.Error(), "sets premiums") {
		t.Errorf("annual premium with a premium block: err = %v", err)
	}
}

// The old form: an in-force line with new_business gets its linked line
// <name>_nb after it, and a note; -lines picks either; the name must be
// free.
func TestOldFormLines(t *testing.T) {
	lines, notes, err := oldFormLines([]projection.Line{{Name: "a", NewBusiness: "p.yaml", Inforce: "a.csv", Ledger: "l.csv"}, {Name: "b", Inforce: "b.csv"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 || lines[0].NewBusiness != "" || lines[1].Name != "a_nb" || lines[1].NewSalesOf != "a" || lines[1].Inforce != "" || lines[1].Ledger != "" || lines[1].NewBusiness != "p.yaml" || !lines[1].SalesOnly() {
		t.Fatalf("lines %+v", lines)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "a: new_business on an in-force line is the old form; it runs as the linked new-sales line a_nb") {
		t.Errorf("notes %q", notes)
	}
	if sel, err := selectLines(lines, "a_nb"); err != nil || len(sel) != 1 || sel[0].Name != "a_nb" {
		t.Errorf("-lines a_nb: %v, %v", sel, err)
	}
	if _, _, err := oldFormLines([]projection.Line{{Name: "a", NewBusiness: "p.yaml", Inforce: "a.csv"}, {Name: "a_nb"}}); err == nil || !strings.Contains(err.Error(), "already in the projection YAML") {
		t.Errorf("collision: err = %v", err)
	}
}

// nbProjection writes a projection YAML with the preneed line carrying the
// shipped plan.
func nbProjection(t *testing.T, plan string) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: preneed\n    product: preneed\n    inforce: " + td + "/modelpoints.csv\n    inforce_layout: " + td + "/inforce/actuarigo_standard.yaml\n" +
		"    assumptions: " + td + "/liability_assumptions.yaml\n"
	if plan != "" {
		body += "    new_business: " + plan + "\n"
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// A run with a plan projects the _nb line beside the in-force one, never
// grouped, with its own folder and load report listing the plan.
func TestNewBusinessRun(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	out := t.TempDir()
	var log strings.Builder
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, nbProjection(t, td+"/nb_preneed.yaml"))), Nonforfeiture: "none",
		Financials: "none", Out: out, LoadReport: true, PolicySummary: true, Workers: 2, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"preneed/aggregate_summary.csv", "preneed_nb/aggregate_summary.csv", "preneed_nb/load_report.csv", "preneed_nb/policy_summary.csv"} {
		if _, err := os.Stat(filepath.Join(out, f)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "preneed_nb/model_point_groups.csv")); err == nil {
		t.Error("new issues were grouped")
	}
	rep := reportValues(t, filepath.Join(out, "preneed_nb/load_report.csv"))
	if rep["about/plan"] != td+"/nb_preneed.yaml" || rep["period=2/policies_issued"] != "10040.704800" || rep["cell=4/weight"] == "" {
		t.Errorf("load report: %v", rep)
	}
	if !strings.Contains(log.String(), "loaded      236 new issues from the plan (4 cells)") {
		t.Errorf("log:\n%s", log.String())
	}
	if err := Check(o); err != nil {
		t.Errorf("check: %v", err)
	}
}

// A plan may extend another: "sales down 20%" is the base plan with its
// issues restated, the cells path still the base's file.
func TestPlanExtends(t *testing.T) {
	base := writePlan(t, "cells: nb_cells.csv\nissues: [{from: 2026-02, to: 2026-04, policies_per_month: 100}]\n", "")
	down := filepath.Join(t.TempDir(), "down.yaml")
	if err := os.WriteFile(down, []byte("extends: "+base+"\nissues: [{from: 2026-02, to: 2026-04, policies_per_month: 80}]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, b := nbPreneed(t)
	p, err := LoadPlan(down, l, projection.ProductPreneed, b)
	if err != nil {
		t.Fatal(err)
	}
	if p.Periods[0].PerMonth != 80 || p.CellsFile != filepath.Join(filepath.Dir(base), "nb_cells.csv") || len(p.Sources) != 2 {
		t.Errorf("plan %+v", p)
	}
}

// nbRun runs the new business test lines (preneed, reinsured term and the
// three-scenario FDA, each with its plan) with statements, every scenario
// and the sales-down-20% sensitivity.
func nbRun(t *testing.T) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	body := mustReadFile(t, td+"/projection_nb.yaml")
	for _, k := range []string{"modelpoints", "inforce/", "liability_", "fda_three", "reserves/", "reinsurance_", "nb_", "interest_scenarios"} {
		body = strings.ReplaceAll(body, ": "+k, ": "+td+"/"+k)
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, p)), Scenarios: "all", Sensitivities: td + "/sensitivities_nb.yaml",
		Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml", Financials: td + "/financials.yaml", Out: out,
		PolicySummary: true, LoadReport: true, Workers: 2}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out
}

// The new business columns: in a new business line's files and the
// company's, not in an in-force line's; new_issues adds up to issues, and
// new_business_premium is the issue month's premiums of the month's new
// issues; policy_summary.csv carries the issue month.
func checkNewBusinessOutputs(t *testing.T, out string) {
	if h := readCSV(t, filepath.Join(out, "preneed/aggregate_cashflows.csv"))[0]; strings.Contains(strings.Join(h, ","), "new_issues") {
		t.Error("an in-force line's file has the new business columns")
	}
	if h := readCSV(t, filepath.Join(out, "preneed/aggregate_summary.csv"))[0]; strings.Contains(strings.Join(h, ","), "issue_months") {
		t.Error("an in-force line's summary has the new business columns")
	}
	cf := readTable(t, filepath.Join(out, "preneed_nb/aggregate_cashflows.csv"))
	issued, first := 0.0, 0.0
	for _, r := range cf.rows {
		if r[cf.head["group"]] != "ALL" {
			continue
		}
		issued += cf.num(t, r, "new_issues")
		first += cf.num(t, r, "new_business_premium")
		if m := r[cf.head["month"]]; m == "1" && (cf.num(t, r, "new_issues") != 150 || cf.num(t, r, "inforce_bom") != 150) {
			t.Errorf("month 1: %v", r)
		}
	}
	sum := readTable(t, filepath.Join(out, "preneed_nb/aggregate_summary.csv"))
	for _, r := range sum.rows {
		if r[sum.head["group"]] == "ALL" {
			if !near(sum.num(t, r, "issues"), issued, 1e-12) || !near(issued, 11690.7048, 1e-12) || r[sum.head["issue_months"]] != "2026-02-01;2030-12-01" {
				t.Errorf("summary: issues %v (new_issues add up to %v), months %s", sum.num(t, r, "issues"), issued, r[sum.head["issue_months"]])
			}
		}
	}
	// Every preneed cell pays a premium in its issue month: the modal premium.
	ps := readTable(t, filepath.Join(out, "preneed_nb/policy_summary.csv"))
	want := 0.0
	for _, r := range ps.rows {
		want += ps.num(t, r, "policy_count") * ps.num(t, r, "modal_premium")
		id, m := r[ps.head["id"]], r[ps.head["issue_month"]]
		if id == "1_202602" && m != "1" || id == "4_203012" && m != "59" {
			t.Errorf("%s: issue_month %s", id, m)
		}
	}
	if !near(first, want, 1e-9) { // policy_summary.csv rounds the counts
		t.Errorf("new_business_premium adds up to %v, want %v", first, want)
	}
	// Identity 4: a plan in dollars issues its dollars. The FDA plan is in
	// single premiums (5m a month in 2026, then 50m a year growing 5%), all
	// paid in the issue month; the term plan in face (40m a month for three
	// years).
	for _, sc := range []string{"1", "2", "3"} {
		fda := allRows(readTable(t, filepath.Join(out, "scenario_"+sc, "fda_3_nb/aggregate_cashflows.csv")))
		dollars := 0.0
		for _, r := range fda.rows {
			dollars += fda.num(t, r, "new_business_premium")
		}
		if want := 5e6*11 + 50e6*(1+1.05); !near(dollars, want, 1e-12) {
			t.Errorf("scenario %s: the FDA plan issued %v of premium, want %v", sc, dollars, want)
		}
	}
	if face := num(t, reportValues(t, filepath.Join(out, "term_re_nb/load_report.csv"))["totals/face"]); !near(face, 40e6*36, 1e-12) {
		t.Errorf("the term plan issued %v of face, want %v", face, 40e6*36)
	}
	// The company files have the columns; ALL's issues are the new lines'.
	co := readTable(t, filepath.Join(out, "scenario_1/aggregate_summary.csv"))
	got := map[string]float64{}
	for _, r := range co.rows {
		got[r[co.head["group"]]] = co.num(t, r, "issues")
	}
	if got["preneed"] != 0 || !near(got["ALL"], got["preneed_nb"]+got["term_re_nb"]+got["fda_3_nb"], 1e-12) {
		t.Errorf("company issues %v", got)
	}
}

// ALL is the in-force lines plus the new business lines, month by month;
// the FDA's new business reads the scenarios (its results move with them)
// and the preneed's does not.
func checkNewBusinessCompanyAndScenarios(t *testing.T, out string) {
	co := readTable(t, filepath.Join(out, "scenario_2/aggregate_cashflows.csv"))
	byMonth := map[string]map[string][]string{}
	for _, r := range co.rows {
		m := r[co.head["month"]]
		if byMonth[m] == nil {
			byMonth[m] = map[string][]string{}
		}
		byMonth[m][r[co.head["group"]]] = r
	}
	for m, groups := range byMonth {
		for _, col := range []string{"premiums", "death_benefits", "surrenders", "reserve_eom", "ceded_premiums", "net_cash_flow_after_reinsurance"} {
			total := 0.0
			for _, g := range []string{"preneed", "preneed_nb", "term_re", "term_re_nb", "fda_3", "fda_3_nb"} {
				total += co.num(t, groups[g], col)
			}
			// Every value is written to 6 decimals: the six lines' sum carries
			// up to six half-units of the last of them.
			if all := co.num(t, groups["ALL"], col); !near(all, total, 1e-9) && math.Abs(all-total) > 3.5e-6 {
				t.Fatalf("month %s, %s: ALL %v, lines %v", m, col, co.num(t, groups["ALL"], col), total)
			}
		}
	}
	sc := readTable(t, filepath.Join(out, "scenario_summary.csv"))
	pv := map[string]map[string]string{}
	for _, r := range sc.rows {
		k := r[sc.head["group"]]
		if pv[k] == nil {
			pv[k] = map[string]string{}
		}
		pv[k][r[sc.head["scenario"]]] = r[sc.head["pv_outgo_less_premiums"]]
	}
	if len(pv["fda_3_nb"]) != 3 || pv["fda_3_nb"]["1"] == pv["fda_3_nb"]["2"] || pv["preneed_nb"]["1"] != pv["preneed_nb"]["2"] {
		t.Errorf("scenario summary: fda_3_nb %v, preneed_nb %v", pv["fda_3_nb"], pv["preneed_nb"])
	}
}

// Sales down 20% is one entry per new business line: those lines'
// results scale by 0.8 (counts are expected values), the others are reused.
func checkNewBusinessSensitivity(t *testing.T, out string) {
	ss := readTable(t, filepath.Join(out, "sensitivity_summary.csv"))
	policies := map[string]float64{}
	for _, r := range ss.rows {
		if r[ss.head["sensitivity"]] == "base" {
			policies[r[ss.head["scenario"]]+"/"+r[ss.head["line"]]] = ss.num(t, r, "policies")
		}
	}
	for _, r := range ss.rows {
		if r[ss.head["sensitivity"]] != "sales_down_20" {
			continue
		}
		line := r[ss.head["line"]]
		nb := strings.HasSuffix(line, "_nb")
		if (r[ss.head["reprojected"]] == "Y") != (nb || line == "ALL") {
			t.Errorf("%s: reprojected %s", line, r[ss.head["reprojected"]])
		}
		if nb {
			if base := policies[r[ss.head["scenario"]]+"/"+line]; !near(ss.num(t, r, "policies"), 0.8*base, 1e-12) {
				t.Errorf("%s: %v policies, base %v", line, ss.num(t, r, "policies"), base)
			}
			for _, col := range []string{"pv_premiums_delta_pct", "pv_death_benefits_delta_pct", "pv_outgo_less_premiums_delta_pct"} {
				if x := ss.num(t, r, col); !near(x, -0.2, 1e-9) {
					t.Errorf("scenario %s, %s: %s %v, want -0.2", r[ss.head["scenario"]], line, col, x)
				}
			}
		}
	}
}

// One run of the new business test lines, checked for its outputs, the
// company totals and scenarios, and the sensitivity.
func TestNewBusinessFullRun(t *testing.T) {
	out := nbRun(t)
	t.Run("outputs", func(t *testing.T) { checkNewBusinessOutputs(t, out) })
	t.Run("company_and_scenarios", func(t *testing.T) { checkNewBusinessCompanyAndScenarios(t, out) })
	t.Run("sensitivity", func(t *testing.T) { checkNewBusinessSensitivity(t, out) })
}

// A sensitivity line takes a file, or a mapping of assumptions and
// new_business; new_business only on a new business line.
func TestSensitivityPlanOverride(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "s.yaml")
	write := func(body string) {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("sensitivities:\n  - name: a\n    lines:\n      x: over.yaml\n      x_nb: {new_business: plan.yaml, assumptions: over_nb.yaml}\n      y_nb: {new_business: plan2.yaml}\n")
	s, err := LoadSensitivities(p)
	if err != nil {
		t.Fatal(err)
	}
	if s[0].Lines["x"] != filepath.Join(dir, "over.yaml") || s[0].Lines["x_nb"] != filepath.Join(dir, "over_nb.yaml") || s[0].Plans["x_nb"] != filepath.Join(dir, "plan.yaml") ||
		s[0].Plans["y_nb"] == "" || len(s[0].LineOrder) != 3 {
		t.Errorf("sensitivity %+v", s[0])
	}
	write("sensitivities:\n  - name: a\n    lines:\n      x: {plan: p.yaml}\n")
	if _, err := LoadSensitivities(p); err == nil || !strings.Contains(err.Error(), "unknown key plan") {
		t.Errorf("unknown key: err = %v", err)
	}
	td, _ := filepath.Abs("../../testdata")
	write("sensitivities:\n  - name: a\n    lines:\n      preneed: {new_business: " + td + "/nb_preneed_down_20.yaml}\n")
	o := Options{Projection: withFixtureScenarios(t, nbProjection(t, td+"/nb_preneed.yaml")), Sensitivities: p, Nonforfeiture: "none", Financials: "none"}
	if err := Check(o); err == nil || !strings.Contains(err.Error(), "preneed is an in-force line") {
		t.Errorf("plan on an in-force line: err = %v", err)
	}
}

// nbFixtureProjection writes projection_nb.yaml with absolute paths, the
// new_business keys left out when plans is false.
func nbFixtureProjection(t *testing.T, plans bool) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	var b strings.Builder
	for _, line := range strings.SplitAfter(mustReadFile(t, td+"/projection_nb.yaml"), "\n") {
		if !plans && strings.Contains(line, "new_business:") {
			continue
		}
		b.WriteString(line)
	}
	body := b.String()
	for _, k := range []string{"modelpoints", "inforce/", "liability_", "fda_three", "reserves/", "reinsurance_", "nb_", "interest_scenarios"} {
		body = strings.ReplaceAll(body, ": "+k, ": "+td+"/"+k)
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// Identity 1: every file of every in-force line is the same with and
// without the plans, with statements and every scenario, but for the
// projection YAML's own SHA-256 in aggregate_summary.csv (the file is not
// the same: it names the plans).
func TestNewBusinessLeavesInForceUnchanged(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	run := func(plans bool) string {
		out := t.TempDir()
		o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, nbFixtureProjection(t, plans))), Scenarios: "all",
			Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml", Financials: td + "/financials.yaml", Out: out,
			PolicySummary: true, LoadReport: true, Detail: "all", Workers: 2}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return out
	}
	without, with := run(false), run(true)
	var shaWithout, shaWith string
	compared := 0
	err := filepath.Walk(without, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(without, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) < 2 || !strings.HasPrefix(parts[len(parts)-2], "preneed") && !strings.HasPrefix(parts[len(parts)-2], "term_re") && !strings.HasPrefix(parts[len(parts)-2], "fda_3") {
			return nil // company files hold the new lines too
		}
		a, b := mustReadFile(t, path), mustReadFile(t, filepath.Join(with, rel))
		if parts[len(parts)-1] == "aggregate_summary.csv" {
			ra, rb := readCSV(t, path), readCSV(t, filepath.Join(with, rel))
			col := colOf(t, ra[0], "projection_sha256")
			shaWithout, shaWith = ra[1][col], rb[1][col]
			a, b = strings.ReplaceAll(a, shaWithout, "SHA"), strings.ReplaceAll(b, shaWith, "SHA")
		}
		if a != b {
			t.Errorf("%s differs", rel)
		}
		compared++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if compared < 30 || shaWithout == shaWith {
		t.Errorf("compared %d files; projection SHA-256s %s / %s", compared, shaWithout, shaWith)
	}
}

// Identity 3, the explicit calendar check: a plan of one cell issued in
// one month, projection month 12, is the same plan seen from a valuation
// date 12 months later (the issue in projection month 1), with the
// scenario file rewritten to start 12 months later (since SPEC_42 an
// in-force record issued on the valuation date is in force, not a sale): month for month from issue, in every
// scenario (the FDA's renewal rates read them, and they step each year).
// Expense inflation is 0 on both, so the expense index does not
// differ; PVs differ by the discount over the 12 months.
func TestNewBusinessCalendarIdentity(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Three scenarios stepping each year (so that every renewal reads a
	// rate of its own), and the same file 12 months on: each scenario's
	// rates from month 12.
	var rates, shifted strings.Builder
	rates.WriteString("scenario,time,3m,5y,10y\n")
	shifted.WriteString("scenario,time,3m,5y,10y\n")
	for sc := 1; sc <= 3; sc++ {
		for y := 0; y <= 60; y++ {
			r := strconv.FormatFloat(0.02+0.004*float64(sc)*float64(y%9), 'f', -1, 64)
			row := strconv.Itoa(12*y) + "," + r + "," + r + "," + r + "\n"
			rates.WriteString(strconv.Itoa(sc) + "," + row)
			if y >= 1 {
				shifted.WriteString(strconv.Itoa(sc) + "," + strconv.Itoa(12*(y-1)) + "," + r + "," + r + "," + r + "\n")
			}
		}
	}
	write("rates.csv", rates.String())
	write("rates_12.csv", shifted.String())
	layout := mustReadFile(t, td+"/interest_scenarios_3.yaml")
	write("rates.yaml", strings.Replace(layout, "path: interest_scenarios_3.csv", "path: rates.csv", 1))
	write("rates_12.yaml", strings.Replace(layout, "path: interest_scenarios_3.csv", "path: rates_12.csv", 1))
	// The base's expense items without inflation (a list replaces its
	// base's whole).
	noInflation := "expenses:\n  items:\n" +
		"    - {name: Acquisition per policy, counts_as: acquisition, charged_on: per_policy, rate: 150.00}\n" +
		"    - {name: Acquisition share of first-year premium, counts_as: acquisition, charged_on: premium, rate: 0.01}\n" +
		"    - {name: Maintenance per policy, charged_on: per_policy, rate: 75.00}\n" +
		"    - {name: Maintenance share of account value, charged_on: account_value, rate: 0.0010}\n"
	write("basis.yaml", "extends: "+td+"/fda_three_scenarios.yaml\n"+noInflation)
	write("basis_12.yaml", "extends: "+td+"/fda_three_scenarios.yaml\n"+noInflation)
	write("cells.csv", "plan_code,sex,issue_age,premium_mode,pay_years,modal_premium,cohort,weight\nSPDA7,M,60,single,1,100000.00,,1\n")
	write("plan.yaml", "cells: cells.csv\nissues: [{from: 2027-02, to: 2027-02, policies_per_month: 10}]\n")
	empty := write("empty.csv", "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort\n")
	line := func(inforce, basis, extra string) string {
		return "  - name: fda\n    product: fda\n    inforce: " + inforce + "\n    inforce_layout: " + td + "/inforce/actuarigo_fda.yaml\n    assumptions: " + filepath.Join(dir, basis) + "\n" + extra
	}
	// Each projection names its rates (rates.yaml, and rates_12.yaml a year on).
	nb := write("nb.yaml", "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nscenarios: {interest: rates.yaml}\nlines_of_business:\n"+line(empty, "basis.yaml", "    new_business: "+filepath.Join(dir, "plan.yaml")+"\n"))
	in := write("in.yaml", "valuation_date: 2027-01-31\nhorizon_years: 49\ntime_step: monthly\nscenarios: {interest: rates_12.yaml}\nlines_of_business:\n"+line(empty, "basis_12.yaml", "    new_business: "+filepath.Join(dir, "plan.yaml")+"\n"))
	run := func(projection string) string {
		out := t.TempDir()
		o := Options{Projection: withPVReserves(t, projection), Scenarios: "all", Nonforfeiture: "none", Financials: "none",
			Out: out, PolicySummary: true, Workers: 1}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return out
	}
	outNB, outIn := run(nb), run(in)
	v := math.Pow(1.045, -1) // the discount over the 12 months (discount_rate 0.045)
	for _, sc := range []string{"1", "2", "3"} {
		a := allRows(readTable(t, filepath.Join(outNB, "scenario_"+sc, "fda_nb/aggregate_cashflows.csv")))
		b := allRows(readTable(t, filepath.Join(outIn, "scenario_"+sc, "fda_nb/aggregate_cashflows.csv")))
		if len(a.rows) != 600 || len(b.rows) != 588 {
			t.Fatalf("rows %d / %d", len(a.rows), len(b.rows))
		}
		for i, rb := range b.rows {
			ra := a.rows[i+12]
			if ra[a.head["period_start"]] != rb[b.head["period_start"]] {
				t.Fatalf("scenario %s, row %d: %s / %s", sc, i, ra[a.head["period_start"]], rb[b.head["period_start"]])
			}
			for col := range b.head {
				if col == "month" || col == "period_start" || col == "group" {
					continue
				}
				if x, y := a.num(t, ra, col), b.num(t, rb, col); !near(x, y, 1e-9) {
					t.Fatalf("scenario %s, %s, %s: %v, in force %v", sc, ra[a.head["period_start"]], col, x, y)
				}
			}
		}
		for i := 0; i < 12; i++ {
			if a.num(t, a.rows[i], "inforce_bom") != 0 || a.num(t, a.rows[i], "premiums") != 0 {
				t.Fatalf("scenario %s: month %d before issue has flows", sc, i+1)
			}
		}
		sa := allRows(readTable(t, filepath.Join(outNB, "scenario_"+sc, "fda_nb/aggregate_summary.csv")))
		sb := allRows(readTable(t, filepath.Join(outIn, "scenario_"+sc, "fda_nb/aggregate_summary.csv")))
		for _, col := range []string{"pv_premiums", "pv_death_benefits", "pv_surrenders", "pv_expenses", "pv_total_outgo"} {
			if x, y := sa.num(t, sa.rows[0], col), sb.num(t, sb.rows[0], col)*v; !near(x, y, 1e-9) {
				t.Errorf("scenario %s, %s: %v, want %v", sc, col, x, y)
			}
		}
	}
}

// allRows is a table's ALL rows.
func allRows(tb table) table {
	out := table{head: tb.head}
	for _, r := range tb.rows {
		if r[tb.head["group"]] == "ALL" {
			out.rows = append(out.rows, r)
		}
	}
	return out
}

// TestGLWBLayoutServesNewBusiness: one FDA layout mapping the GLWB fields
// reads the in-force file and the plan's cells, whose GLWB columns are
// absent (or blank): blank glwb_withdrawals_started is N (A7 item 6).
func TestGLWBLayoutServesNewBusiness(t *testing.T) {
	l, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_fda_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadFixture(t, "../../testdata/fda_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := LoadPlan("../../testdata/nb_fda.yaml", l, projection.ProductFDA, b)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range plan.Cells {
		if c.ModelPoint.AccountValue.GLWB.WithdrawalsStarted {
			t.Errorf("cell %d: withdrawals started", c.Row)
		}
	}
	inforce := mustReadFile(t, "../../testdata/modelpoints_fda_glwb.csv")
	lines := strings.Split(strings.TrimRight(inforce, "\n"), "\n")
	head := strings.Split(lines[0], ",")
	started := slices.Index(head, "glwb_withdrawals_started")
	row := strings.Split(lines[1], ",")
	row[started] = ""
	mps, err := projection.ReadInforce(strings.NewReader(lines[0]+"\n"+strings.Join(row, ",")+"\n"), l, projection.ProductFDA)
	if err != nil || len(mps) != 1 || mps[0].AccountValue.GLWB.WithdrawalsStarted {
		t.Fatalf("blank glwb_withdrawals_started in force: %v", err)
	}
}

// TestIULPlanCells: an IUL plan's cells leave out the in-force state
// columns the layout maps, and a cell chooses its own premium allocation
// through strategy_premium_allocation (A7 item 10).
func TestIULPlanCells(t *testing.T) {
	l, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadFixture(t, "../../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := LoadPlan("../../testdata/nb_iul.yaml", l, projection.ProductIUL, b)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Cells) != 2 {
		t.Fatalf("%d cells", len(plan.Cells))
	}
	if f := plan.Cells[0].ModelPoint.FIA; !slices.Equal(f.Strategies, []string{"FIXED", "SP500_CAP"}) || !slices.Equal(f.Values, []float64{0, 0}) || !slices.Equal(f.PremiumAllocation, []float64{0.4, 0.6}) {
		t.Errorf("cell 1's strategies: %+v", f)
	}
	// A blank policy_count is as a left-out column: the plan sets the counts.
	l2, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := loadFixture(t, "../../testdata/liability_assumptions.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cells := strings.Split(strings.TrimRight(mustReadFile(t, "../../testdata/nb_cells_preneed.csv"), "\n"), "\n")
	if !strings.Contains(cells[0], "policy_count") {
		cells[0] = strings.Replace(cells[0], ",weight", ",policy_count,weight", 1)
		for i := 1; i < len(cells); i++ {
			k := strings.LastIndex(cells[i], ",")
			cells[i] = cells[i][:k] + "," + cells[i][k:]
		}
	}
	if _, err := LoadPlan(writePlan(t, strings.Replace(mustReadFile(t, "../../testdata/nb_preneed.yaml"), "nb_cells_preneed.csv", "nb_cells.csv", 1), strings.Join(cells, "\n")+"\n"), l2, projection.ProductPreneed, pb); err != nil {
		t.Errorf("blank policy_count: %v", err)
	}
	// The plan runs as the line's new business: its policies credit on the
	// cells' own allocation, or the basis' default.
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	proj := filepath.Join(dir, "projection.yaml")
	body := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - name: iul\n    product: iul\n    inforce: " +
		filepath.Join(td, "modelpoints_iul.csv") + "\n    inforce_layout: " + filepath.Join(td, "inforce/actuarigo_iul.yaml") +
		"\n    assumptions: " + filepath.Join(td, "liability_assumptions_iul.yaml") + "\n    new_business: " + filepath.Join(td, "nb_iul.yaml") + "\n"
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out"), Scenarios: "1"}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	agg := readCSV(t, filepath.Join(o.Out, "scenario_1", "iul_nb", "aggregate_cashflows.csv"))
	for _, c := range []string{"premiums", "av_FIXED", "av_SP500_CAP"} {
		i, total := column(t, agg, c), 0.0
		for _, r := range agg[1:] {
			x, _ := strconv.ParseFloat(r[i], 64)
			total += x
		}
		if total <= 0 {
			t.Errorf("the plan's %s total %v", c, total)
		}
	}
}

// A plan in premium dollars on a rate_per_1000 basis: each cell's annual
// premium comes from the rate table (the policy year 1 rate × face ÷ 1,000
// + fee, on the annual mode's factor), so the cells give no modal_premium
// and each count is the plan's dollars over it. Under fixed_pct the plan is
// still refused.
func TestPlanAnnualPremiumOnRateTable(t *testing.T) {
	l, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasis("../../testdata/liability_assumptions_term_rates.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const cells = "plan_code,sex,issue_age,face,face_growth,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,weight\n" +
		"T10,M,35,250000,0.00,monthly,10,,N,,,N,,10,,standard,nonsmoker,,1\n"
	plan := "cells: nb_cells.csv\nissues: [{from: 2026-02, to: 2026-02, policies_per_month: 117000}]\nsize: annual_premium\n"
	p, err := LoadPlan(writePlan(t, plan, cells), l, projection.ProductTerm, b)
	if err != nil {
		t.Fatal(err)
	}
	starts := monthStarts(12)
	issues, _, err := p.schedule(starts)
	if err != nil {
		t.Fatal(err)
	}
	mps := p.modelPoints(issues, starts)
	// term_premium_rates.csv: M, nonsmoker, 35: 0.93 per 1,000; fee 60; the annual factor 1.
	if want := 117000 / ((0.93*250 + 60) * 1); len(mps) != 1 || math.Abs(mps[0].PolicyCount-want) > 1e-9 {
		t.Fatalf("issues %+v, want %v policies", mps, want)
	}
	b.Premium.Type = assumptions.FixedPct
	if _, err := LoadPlan(writePlan(t, plan, strings.Replace(cells, "10,,N", "10,30,N", 1)), l, projection.ProductTerm, b); err == nil ||
		!strings.Contains(err.Error(), "type fixed_pct") {
		t.Errorf("fixed_pct: err = %v, want the refusal naming the type", err)
	}
}

// A plan's cells_layout: builtin:standard reads columns named as the
// in-force fields; the same cells in actuarigo_fda.yaml's columns read to
// the same model points. Without either layout, the plan is refused.
func TestStandardCellsLayout(t *testing.T) {
	l, err := projection.LoadInforceLayout("../../testdata/inforce/actuarigo_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := loadFixture(t, "../../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../../testdata")
	plan := strings.Replace(mustReadFile(t, td+"/nb_fda.yaml"), "cells: nb_cells_fda.csv", "cells: nb_cells.csv", 1)
	want, err := LoadPlan(writePlan(t, plan, mustReadFile(t, td+"/nb_cells_fda.csv")), l, projection.ProductFDA, b)
	if err != nil {
		t.Fatal(err)
	}
	std := "sex,issue_age,plan_code,premium_mode,pay_years,modal_premium,face,weight\n" +
		"M,60,SPDA7,single,1,100000.00,0,0.5\nF,55,SPDA7,single,1,50000.00,0,0.3\nM,70,SPDA5,single,1,75000.00,0,0.2\n"
	got, err := LoadPlan(writePlan(t, plan+"cells_layout: builtin:standard\n", std), nil, projection.ProductFDA, b)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Layout.Standard() || len(got.Cells) != len(want.Cells) {
		t.Fatalf("cells %d, want %d", len(got.Cells), len(want.Cells))
	}
	for i := range want.Cells {
		if !reflect.DeepEqual(got.Cells[i], want.Cells[i]) {
			t.Errorf("cell %d:\n got %+v\nwant %+v", i+1, got.Cells[i], want.Cells[i])
		}
	}
	// The plan's own layout wins over the line's.
	if p, err := LoadPlan(writePlan(t, plan+"cells_layout: builtin:standard\n", std), l, projection.ProductFDA, b); err != nil || !p.Layout.Standard() {
		t.Errorf("cells_layout over the line's: %v", err)
	}
	_, err = loadLinePlan(projection.Line{Name: "spda_2028", Product: projection.ProductFDA, NewBusiness: writePlan(t, plan, std)}, b, nil)
	if err == nil || !strings.Contains(err.Error(), "spda_2028's sales plan has no layout for its cells: give cells_layout in the plan (builtin:standard reads columns named as the in-force fields) or inforce_layout on the line") {
		t.Errorf("no layout: err = %v", err)
	}
}
