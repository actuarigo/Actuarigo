package runner

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// reinsuredRun runs the reinsured test lines (preneed_re with coinsurance
// and YRT, fda_re with modco on three scenarios) next to the unreinsured
// preneed line, with reserves, statements and every scenario.
func reinsuredRun(t *testing.T) string {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	body := mustReadFile(t, td+"/projection.yaml")
	for _, k := range []string{"modelpoints", "inforce/", "liability_", "fda_three", "reserves/", "reinsurance_", "interest_scenarios"} {
		body = strings.ReplaceAll(body, ": "+k, ": "+td+"/"+k)
	}
	p := filepath.Join(t.TempDir(), "projection.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, p)), Lines: "preneed,preneed_re,fda_re", Scenarios: "all",
		Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml", Financials: td + "/financials.yaml", Out: out, Detail: "all",
		PolicySummary: true, Workers: 2}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out
}

// table is a CSV file's rows by column name.
type table struct {
	head map[string]int
	rows [][]string
}

func readTable(t *testing.T, path string) table {
	t.Helper()
	rows := readCSV(t, path)
	tb := table{head: map[string]int{}, rows: rows[1:]}
	for i, h := range rows[0] {
		tb.head[h] = i
	}
	return tb
}

func (tb table) num(t *testing.T, r []string, col string) float64 {
	t.Helper()
	i, ok := tb.head[col]
	if !ok {
		t.Fatalf("no column %s", col)
	}
	x, err := strconv.ParseFloat(r[i], 64)
	if err != nil {
		t.Fatalf("column %s: %v", col, err)
	}
	return x
}

// sum adds columns, each with a sign: "+a", "-b".
func (tb table) sum(t *testing.T, r []string, cols ...string) float64 {
	t.Helper()
	s := 0.0
	for _, c := range cols {
		sign := 1.0
		if c[0] == '-' {
			sign = -1
		}
		s += sign * tb.num(t, r, c[1:])
	}
	return s
}

// Gross − ceded + reinsurance premiums = net in every file the reinsured
// run writes, and the ceded columns are 0 on the unreinsured line.
func TestReinsuranceNetIdentities(t *testing.T) {
	out := reinsuredRun(t)
	checks := 0
	eq := func(file string, row int, what string, got, want float64) {
		t.Helper()
		checks++
		if math.Abs(got-want) > 1e-5*math.Max(1, math.Abs(want)) {
			t.Errorf("%s row %d: %s = %v, want %v", file, row+2, what, got, want)
		}
	}
	walk := func(name string, f func(path string, tb table)) int {
		n := 0
		filepath.Walk(out, func(path string, info os.FileInfo, err error) error {
			if err == nil && filepath.Base(path) == name {
				f(path, readTable(t, path))
				n++
			}
			return nil
		})
		return n
	}
	ceded := []string{"ceded_premiums", "allowances", "ceded_death_benefits", "ceded_surrenders", "ceded_annuity_payments", "yrt_premiums", "modco_adjustment", "ceded_reserves",
		"modco_reserve_held"}
	if n := walk("aggregate_cashflows.csv", func(path string, tb table) {
		for i, r := range tb.rows {
			eq(path, i, "net_premiums", tb.num(t, r, "net_premiums"), tb.sum(t, r, "+premiums", "-ceded_premiums", "-yrt_premiums"))
			eq(path, i, "net_death_benefits", tb.num(t, r, "net_death_benefits"), tb.sum(t, r, "+death_benefits", "-ceded_death_benefits"))
			eq(path, i, "net_surrenders", tb.num(t, r, "net_surrenders"), tb.sum(t, r, "+surrenders", "-ceded_surrenders"))
			eq(path, i, "reserve_net_of_all_reinsurance", tb.num(t, r, "reserve_net_of_all_reinsurance"), tb.sum(t, r, "+reserve_eom", "-ceded_reserves"))
			if _, ok := tb.head["net_reserves"]; ok {
				t.Fatalf("%s: aggregate_cashflows.csv still has net_reserves", path)
			}
			eq(path, i, "net_cash_flow_after_reinsurance", tb.num(t, r, "net_cash_flow_after_reinsurance"),
				tb.sum(t, r, "+net_cash_flow", "-ceded_premiums", "+allowances", "+ceded_death_benefits", "+ceded_surrenders", "+ceded_annuity_payments", "-yrt_premiums", "+modco_adjustment"))
			if strings.Contains(path, string(filepath.Separator)+"preneed"+string(filepath.Separator)) {
				for _, c := range ceded {
					if tb.num(t, r, c) != 0 {
						t.Fatalf("%s: %s is not 0 on the unreinsured line", path, c)
					}
				}
			}
		}
	}); n < 4 {
		t.Fatalf("%d aggregate_cashflows.csv files", n)
	}
	walk("aggregate_summary.csv", func(path string, tb table) {
		for i, r := range tb.rows {
			eq(path, i, "pv_net_after_reinsurance", tb.num(t, r, "pv_net_after_reinsurance"),
				tb.sum(t, r, "+pv_outgo_less_premiums", "-pv_ceded_death_benefits", "-pv_ceded_surrenders", "-pv_ceded_annuity_payments", "-pv_allowances",
					"+pv_ceded_premiums", "+pv_yrt_premiums", "-pv_modco_adjustment"))
			eq(path, i, "pv_net_premiums", tb.num(t, r, "pv_net_premiums"), tb.sum(t, r, "+pv_premiums", "-pv_ceded_premiums", "-pv_yrt_premiums"))
			eq(path, i, "pv_net_death_benefits", tb.num(t, r, "pv_net_death_benefits"), tb.sum(t, r, "+pv_death_benefits", "-pv_ceded_death_benefits"))
			eq(path, i, "pv_net_surrenders", tb.num(t, r, "pv_net_surrenders"), tb.sum(t, r, "+pv_surrenders", "-pv_ceded_surrenders"))
			eq(path, i, "pv_net_expenses", tb.num(t, r, "pv_net_expenses"), tb.sum(t, r, "+pv_expenses", "-pv_allowances"))
			eq(path, i, "opening_reserve_net_of_all_reinsurance", tb.num(t, r, "opening_reserve_net_of_all_reinsurance"), tb.sum(t, r, "+opening_reserve", "-opening_ceded_reserve"))
		}
	})
	walk("policy_summary.csv", func(path string, tb table) {
		for i, r := range tb.rows {
			eq(path, i, "pv_net_after_reinsurance", tb.num(t, r, "pv_net_after_reinsurance"),
				tb.sum(t, r, "+pv_outgo_less_premiums", "-pv_ceded_outgo_less_premiums", "+pv_reinsurance_premiums"))
		}
	})
	// The treaties add up to the line's ceded totals.
	if n := walk("reinsurance_cashflows.csv", func(path string, re table) {
		agg := readTable(t, filepath.Join(filepath.Dir(path), "aggregate_cashflows.csv"))
		type key struct{ group, month string }
		got := map[key][]float64{}
		for _, r := range re.rows {
			k := key{r[re.head["group"]], r[re.head["month"]]}
			v := got[k]
			if v == nil {
				v = make([]float64, 4)
			}
			v[0] += re.num(t, r, "ceded_premiums")
			v[1] += re.num(t, r, "ceded_death_benefits")
			v[2] += re.num(t, r, "ceded_reserve_eom")
			v[3] += re.num(t, r, "net_effect")
			got[k] = v
		}
		for i, r := range agg.rows {
			v := got[key{r[agg.head["group"]], r[agg.head["month"]]}]
			if v == nil {
				t.Fatalf("%s: no treaty rows for group %s", path, r[agg.head["group"]])
			}
			eq(path, i, "ceded_premiums", v[0], agg.num(t, r, "ceded_premiums"))
			eq(path, i, "ceded_death_benefits", v[1], agg.num(t, r, "ceded_death_benefits"))
			eq(path, i, "ceded_reserves", v[2], agg.num(t, r, "ceded_reserves"))
			eq(path, i, "net_effect", v[3], agg.sum(t, r, "+net_cash_flow_after_reinsurance", "-net_cash_flow"))
		}
	}); n != 4 { // preneed_re once, fda_re in each of three scenarios
		t.Fatalf("%d reinsurance_cashflows.csv files, want 4", n)
	}
	walk("income_statement_monthly.csv", func(path string, tb table) {
		for i, r := range tb.rows {
			eq(path, i, "net_premiums", tb.num(t, r, "net_premiums"), tb.sum(t, r, "+premiums", "-ceded_premiums", "-yrt_premiums"))
			eq(path, i, "net_benefits", tb.num(t, r, "net_benefits"),
				tb.sum(t, r, "+death_benefits", "+surrenders", "+annuity_payments", "-ceded_death_benefits", "-ceded_surrenders", "-ceded_annuity_payments"))
			eq(path, i, "pretax_income", tb.num(t, r, "pretax_income"),
				tb.sum(t, r, "+net_premiums", "+investment_income", "-net_benefits", "-expenses", "+allowances", "-commissions", "+modco_adjustment", "-increase_in_reserves"))
		}
	})
	walk("balance_sheet_monthly.csv", func(path string, tb table) {
		for i, r := range tb.rows {
			eq(path, i, "net_reserves", tb.num(t, r, "net_reserves"), tb.sum(t, r, "+gross_reserves", "-ceded_reserve_credit"))
			eq(path, i, "reserves", tb.num(t, r, "reserves"), tb.num(t, r, "net_reserves"))
			eq(path, i, "capital_and_surplus", tb.num(t, r, "capital_and_surplus"), tb.sum(t, r, "+assets", "-net_reserves"))
			if strings.Contains(path, "fda_re") && tb.num(t, r, "ceded_reserve_credit") != 0 {
				t.Fatalf("%s: modco takes no reserve credit", path)
			}
		}
	})
	// Monthly detail: a policy's ceded columns per treaty.
	head := readCSV(t, filepath.Join(out, "preneed_re", "MP5M_M50_cashflows.csv"))[0]
	if !strings.Contains(strings.Join(head, ","), "coins_mp5_50_ceded_premiums") || !strings.Contains(strings.Join(head, ","), "yrt_xs_600_ceded_nar_bom") {
		t.Errorf("detail header %v", head)
	}
	// The modco line differs by scenario; the scenario summary carries it.
	sc := readTable(t, filepath.Join(out, "scenario_summary.csv"))
	net := map[string]bool{}
	for _, r := range sc.rows {
		if r[sc.head["group"]] == "fda_re" {
			net[r[sc.head["pv_net_after_reinsurance"]]] = true
		}
	}
	if len(net) != 3 {
		t.Errorf("fda_re net after reinsurance in the three scenarios: %v", net)
	}
	if checks < 10000 {
		t.Fatalf("only %d values checked", checks)
	}
}

// A line's treaties are checked when it loads: against the product, the
// scenarios a tenor modco rate reads, and the fields the layout maps.
func TestReinsuranceLoadErrors(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pv := true // the line on present value reserves
	check := func(product, inforce, layout, assumptions, treaties string) error {
		re := write("re.yaml", treaties)
		proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n"+
			"  - {name: x, product: "+product+", inforce: "+td+"/"+inforce+", inforce_layout: "+td+"/inforce/"+layout+
			", assumptions: "+td+"/"+assumptions+", reinsurance: "+re+"}\n")
		if pv {
			proj = withPVReserves(t, proj)
		}
		return Check(Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none"})
	}
	yrt := "treaties:\n  - {name: y, form: yrt, quota_share: 0.5, rates: {table: " + td + "/yrt_rates_made_up.csv, scalar: 1}}\n"
	if err := check("spia", "modelpoints_spia.csv", "actuarigo_spia.yaml", "liability_assumptions_spia.yaml", yrt); err == nil ||
		!strings.Contains(err.Error(), "product spia does not take yrt reinsurance") {
		t.Errorf("spia yrt: %v", err)
	}
	modco := "treaties:\n  - {name: m, form: modco, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: [], modco_rate: {tenor: 10y}}\n"
	if err := check("preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", modco); err == nil ||
		!strings.Contains(err.Error(), "treaty m: modco_rate reads tenor 10y, but the line reads no interest rate scenarios: name the file as projection.scenarios.interest") {
		t.Errorf("preneed tenor modco: %v", err)
	}
	if err := check("fda", "modelpoints_fda.csv", "actuarigo_fda.yaml", "fda_three_scenarios.yaml", strings.Replace(modco, "10y", "30y", 1)); err == nil ||
		!strings.Contains(err.Error(), "tenor 30y is not in") {
		t.Errorf("fda tenor not in the scenarios: %v", err)
	}
	field := "treaties:\n  - {name: c, form: coinsurance, quota_share: [{uw_class: preferred, value: 0.5}, {value: 0}], allowance_pct_of_premium_by_policy_year: [], applies_to_treaty_field: true}\n"
	err := check("fda", "modelpoints_fda.csv", "actuarigo_fda.yaml", "fda_three_scenarios.yaml", field)
	if err == nil || !strings.Contains(err.Error(), "reads in-force field uw_class") || !strings.Contains(err.Error(), "reads in-force field treaty") {
		t.Errorf("fields not in the layout: %v", err)
	}
	if err := check("preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", "treaties:\n  - {name: c, form: coinsurance, excess_of_retention: 600, allowance_pct_of_premium_by_policy_year: []}\n"); err != nil {
		t.Errorf("preneed coinsurance in excess of retention: %v", err)
	}
	// Coinsurance and modco cede a share of the reserve, so they need one;
	// YRT does not.
	pv = false
	coins := "treaties:\n  - {name: c, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}\n"
	if err := check("preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", coins); err == nil ||
		!strings.Contains(err.Error(), "treaty c: coinsurance cedes a share of the gross reserve, but the line holds no reserves") {
		t.Errorf("coinsurance without reserves: %v", err)
	}
	if err := check("fda", "modelpoints_fda.csv", "actuarigo_fda.yaml", "fda_three_scenarios.yaml", modco); err == nil ||
		!strings.Contains(err.Error(), "treaty m: modco cedes a share of the gross reserve") {
		t.Errorf("modco without reserves: %v", err)
	}
	if err := check("preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", yrt); err != nil {
		t.Errorf("yrt without reserves: %v", err)
	}
}

// The reinsurance audit's end-to-end check on the UL block (SPEC_R0's "CLI
// reconciliation"): four UL lines on the UL test block over 40 years, the
// account value as the reserve, with statements. ul_gross has no treaties;
// ul_pool a pool of 50%, 30% and 20% above 100,000 at rate scalars 1.0, 1.1
// and 0.9; ul_single one 100% treaty above 100,000; ul_base_pool 40%
// coinsurance recaptured after year 10 with, on the retained NAR, 60% and
// 40% of the band from 75,000 to 150,000 and all of it above 150,000 with
// a fee; every YRT treaty on the death benefit less the account value. The
// audit records neither the horizon nor the nar_basis; 40 years and less
// the account value reproduce its totals to its printed precision, summed
// as it summed them, over every row of reinsurance_cashflows.csv (the block
// is all plan UL1, so its UL1 group repeats ALL: each is twice the ALL
// total): ceded NAR 4,302,430,697 on the pool and the single treaty, pool
// YRT premiums 2,221,733.78 (the single treaty's × the blended scalar
// 1.01) and the pool's net effect 7,765,062.15. The reinsured lines' gross
// columns are ul_gross's; each line's treaties add up to its ceded columns
// and net effect; the statements reconcile. The audit's year-1 changes in
// pre-tax income (169,121.34 on ul_pool, 194,264.82 on ul_base_pool) are
// not reproduced (merge-R1.md, Deviations): the test asserts this set-up's
// own, with the audit's breakdowns.
//
// USL02_1 Phase 2 put UL's premium and deductions at the monthiversary
// (the audit's figures were on the mid-month step, cash_flow_timing 0.5),
// which moves the account value and so the NAR: the totals asserted are now
// this engine's own, no longer the audit's: ceded NAR 4,301,182,400 (the
// audit's 4,302,430,697, −0.029%), pool YRT premiums 2,218,376.80
// (2,221,733.78, −0.15%), the pool's net effect 7,755,868.39 (7,765,062.15,
// −0.12%); the relations between the lines (pool = single, premiums × 1.01)
// and the statements' reconciliation are unchanged.
func TestReinsuranceULReconciliation(t *testing.T) {
	proj := writeULProjection(t, false)
	dir := filepath.Dir(proj)
	td, _ := filepath.Abs("../../testdata")
	rates := "rates: {table: " + td + "/yrt_rates_made_up.csv, scalar: "
	yrt := func(name string, share, retention float64, scalar string, extra string) string {
		return "  - {name: " + name + ", form: yrt, nar_basis: death_benefit_less_account_value, quota_share: " + strconv.FormatFloat(share, 'f', -1, 64) +
			", excess_of_retention: " + strconv.FormatFloat(retention, 'f', -1, 64) + extra + ", " + rates + scalar + "}}\n"
	}
	files := map[string]string{
		"ul_pool":   "treaties:\n" + yrt("pool_a", 0.5, 1e5, "1.0", "") + yrt("pool_b", 0.3, 1e5, "1.1", "") + yrt("pool_c", 0.2, 1e5, "0.9", ""),
		"ul_single": "treaties:\n" + yrt("single", 1, 1e5, "1.0", ""),
		"ul_base_pool": "treaties:\n  - {name: coins, form: coinsurance, quota_share: 0.4, allowance_pct_of_premium_by_policy_year: [0.5, 0.05], recapture_after_policy_year: 10}\n" +
			yrt("band_a", 0.6, 75000, "1.0", ", layer_limit: 150000, applies_to_retained: true") + yrt("band_b", 0.4, 75000, "1.0", ", layer_limit: 150000, applies_to_retained: true") +
			yrt("top", 1, 150000, "1.0", ", applies_to_retained: true, per_policy_annual: 24"),
	}
	body := strings.Replace(mustReadFile(t, proj), "horizon_years: 50", "horizon_years: 40", 1)
	line := body[strings.Index(body, "  - name: ul\n"):]
	body = strings.Replace(body, "  - name: ul\n", "  - name: ul_gross\n", 1)
	for _, name := range []string{"ul_pool", "ul_single", "ul_base_pool"} {
		p := filepath.Join(dir, name+".yaml")
		if err := os.WriteFile(p, []byte(files[name]), 0o644); err != nil {
			t.Fatal(err)
		}
		body += strings.Replace(line, "  - name: ul\n", "  - name: "+name+"\n", 1) + "    reinsurance: " + p + "\n"
	}
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := Run(context.Background(), Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: td + "/financials.yaml", Out: out, Workers: 2}); err != nil {
		t.Fatal(err)
	}
	agg := func(line string) table { return readTable(t, filepath.Join(out, line, "aggregate_cashflows.csv")) }
	gross := agg("ul_gross")
	allRows := func(tb table) [][]string {
		var rows [][]string
		for _, r := range tb.rows {
			if r[tb.head["group"]] == "ALL" {
				rows = append(rows, r)
			}
		}
		return rows
	}
	gr := allRows(gross)
	for _, name := range []string{"ul_pool", "ul_single", "ul_base_pool"} {
		tb := agg(name)
		rows := allRows(tb)
		if len(rows) != len(gr) || len(rows) == 0 {
			t.Fatalf("%s: %d months, ul_gross %d", name, len(rows), len(gr))
		}
		for i, r := range rows {
			for _, c := range []string{"premiums", "death_benefits", "surrenders", "net_cash_flow", "reserve_eom", "account_value_eom"} {
				if r[tb.head[c]] != gr[i][gross.head[c]] {
					t.Fatalf("%s month %d: gross %s %s, ul_gross %s", name, i+1, c, r[tb.head[c]], gr[i][gross.head[c]])
				}
			}
		}
		// The treaties add up to the line's ceded columns and net effect.
		re := readTable(t, filepath.Join(out, name, "reinsurance_cashflows.csv"))
		sums := map[string][]float64{}
		for _, r := range re.rows {
			if r[re.head["group"]] != "ALL" {
				continue
			}
			m, _ := strconv.Atoi(r[re.head["month"]])
			for _, c := range []string{"ceded_premiums", "ceded_death_benefits", "yrt_premiums", "net_effect"} {
				if sums[c] == nil {
					sums[c] = make([]float64, len(rows))
				}
				sums[c][m-1] += re.num(t, r, c)
			}
		}
		for i, r := range rows {
			for _, c := range []string{"ceded_premiums", "ceded_death_benefits", "yrt_premiums"} {
				if want := tb.num(t, r, c); math.Abs(sums[c][i]-want) > 1e-6*math.Max(1, math.Abs(want)) {
					t.Fatalf("%s month %d: treaties' %s %v, line %v", name, i+1, c, sums[c][i], want)
				}
			}
			if want := tb.sum(t, r, "+net_cash_flow_after_reinsurance", "-net_cash_flow"); math.Abs(sums["net_effect"][i]-want) > 1e-6*math.Max(1, math.Abs(want)) {
				t.Fatalf("%s month %d: treaties' net effect %v, line %v", name, i+1, sums["net_effect"][i], want)
			}
		}
	}
	// The pool against the single treaty: the same NAR, premiums × 1.01.
	nar := func(line string) (n, prem []float64) {
		re := readTable(t, filepath.Join(out, line, "reinsurance_cashflows.csv"))
		for _, r := range re.rows {
			if r[re.head["group"]] != "ALL" {
				continue
			}
			m, _ := strconv.Atoi(r[re.head["month"]])
			for len(n) < m {
				n, prem = append(n, 0), append(prem, 0)
			}
			n[m-1] += re.num(t, r, "ceded_nar_bom")
			prem[m-1] += re.num(t, r, "yrt_premiums")
		}
		return n, prem
	}
	pn, pp := nar("ul_pool")
	sn, sp := nar("ul_single")
	ceded := 0.0
	for m := range sn {
		ceded += sn[m]
		if math.Abs(pn[m]-sn[m]) > 1e-6*math.Max(1, sn[m]) || math.Abs(pp[m]-1.01*sp[m]) > 1e-6*math.Max(1, sp[m]) {
			t.Fatalf("month %d: pool NAR %v premiums %v; single NAR %v premiums × 1.01 %v", m+1, pn[m], pp[m], sn[m], 1.01*sp[m])
		}
	}
	if ceded == 0 {
		t.Fatal("the single treaty cedes nothing")
	}
	// The totals, over every row of the file (the audit's before USL02_1).
	total := func(line, col string) float64 {
		re := readTable(t, filepath.Join(out, line, "reinsurance_cashflows.csv"))
		s := 0.0
		for _, r := range re.rows {
			s += re.num(t, r, col)
		}
		return s
	}
	for _, c := range []struct {
		line, col string
		cents     bool
		want      float64
	}{
		{"ul_single", "ceded_nar_bom", false, 4301182400},
		{"ul_pool", "ceded_nar_bom", false, 4301182400},
		{"ul_pool", "yrt_premiums", true, 2218376.80},
		{"ul_pool", "net_effect", true, 7755868.39},
	} {
		got := total(c.line, c.col)
		if r := math.Round(got); c.cents {
			r = math.Round(got*100) / 100
			if math.Abs(r-c.want) > 1e-6 {
				t.Errorf("%s %s over the file: %.2f, want %.2f", c.line, c.col, got, c.want)
			}
		} else if r != c.want {
			t.Errorf("%s %s over the file: %.2f, want %.0f", c.line, c.col, got, c.want)
		}
	}
	// Year 1 (the first row of the annual statement, 11 months): the change
	// in pre-tax income against ul_gross is the change in investment
	// income, plus the treaties' net effect in those months (on ul_pool,
	// the recoveries less the YRT premiums), less the change in the
	// increase in reserves.
	is := readTable(t, filepath.Join(out, "income_statement_annual.csv"))
	first := map[string][]string{}
	for _, r := range is.rows {
		if first[r[0]] == nil {
			first[r[0]] = r
		}
	}
	g := first["ul_gross"]
	for _, c := range []struct {
		line                         string
		pretax, ii, cash, reserveInc float64
	}{
		{"ul_pool", 225522.75, 458.00, 225064.74, 0},
		{"ul_base_pool", 252755.18, -22755.99, 495186.12, 219674.95},
	} {
		r := first[c.line]
		d := func(col string) float64 { return is.num(t, r, col) - is.num(t, g, col) }
		months := int(is.num(t, r, "months"))
		re := readTable(t, filepath.Join(out, c.line, "reinsurance_cashflows.csv"))
		cash := 0.0
		for _, row := range re.rows {
			if m, _ := strconv.Atoi(row[re.head["month"]]); row[re.head["group"]] == "ALL" && m <= months {
				cash += re.num(t, row, "net_effect")
			}
		}
		if c.line == "ul_pool" {
			if rec := is.num(t, r, "ceded_death_benefits") - is.num(t, r, "yrt_premiums"); math.Abs(rec-cash) > 1e-4 {
				t.Errorf("ul_pool year 1: recoveries less YRT premiums %.2f, net effect %.2f", rec, cash)
			}
		}
		for _, x := range []struct {
			what      string
			got, want float64
		}{
			{"change in pre-tax income", d("pretax_income"), c.pretax},
			{"change in investment income", d("investment_income"), c.ii},
			{"net effect", cash, c.cash},
			{"change in the increase in reserves", d("increase_in_reserves"), c.reserveInc},
			{"pre-tax change less its parts", d("pretax_income") - (d("investment_income") + cash - d("increase_in_reserves")), 0},
		} {
			if math.Abs(math.Round(x.got*100)/100-x.want) > 0.005 {
				t.Errorf("%s year 1: %s %.2f, want %.2f", c.line, x.what, x.got, x.want)
			}
		}
	}
	// The statements reconcile on every line: the surplus moves by the
	// month's pre-tax income, and the assets are the liabilities plus the
	// surplus.
	for _, line := range []string{"ul_gross", "ul_pool", "ul_single", "ul_base_pool"} {
		is := statementRows(t, filepath.Join(out, line, "income_statement_monthly.csv"), "ALL")
		bs := statementRows(t, filepath.Join(out, line, "balance_sheet_monthly.csv"), "ALL")
		if len(bs) < 2 {
			t.Fatalf("%s: %d balance sheet rows", line, len(bs))
		}
		for m := 1; m < len(bs); m++ {
			ds, pretax := num(t, bs[m]["capital_and_surplus"])-num(t, bs[m-1]["capital_and_surplus"]), num(t, is[m-1]["pretax_income"])
			if math.Abs(ds-pretax) > 1e-6*math.Max(1, math.Abs(pretax)) {
				t.Fatalf("%s month %d: surplus moves %v, pre-tax income %v", line, m, ds, pretax)
			}
			if a, l := num(t, bs[m]["assets"]), num(t, bs[m]["total_liabilities"])+num(t, bs[m]["capital_and_surplus"]); math.Abs(a-l) > 1e-6*math.Max(1, math.Abs(a)) {
				t.Fatalf("%s month %d: assets %v, liabilities and surplus %v", line, m, a, l)
			}
		}
	}
}

// A line's treaty set is checked band by band when the lines load, before
// any policy is read; every line's errors come back together, each naming
// its line, from Check and from Run.
func TestReinsuranceBandErrorsByLine(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rates := "rates: {table: " + td + "/yrt_rates_made_up.csv, scalar: 1}"
	pool := write("pool.yaml", "treaties:\n  - {name: pool_a, form: yrt, excess_of_retention: 1000000, quota_share: 0.5, "+rates+"}\n"+
		"  - {name: pool_b, form: yrt, excess_of_retention: 1000000, quota_share: 0.3, "+rates+"}\n"+
		"  - {name: pool_c, form: yrt, excess_of_retention: 1000000, quota_share: 0.25, "+rates+"}\n")
	coins := write("coins.yaml", "treaties:\n  - {name: coins, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}\n")
	whole := write("whole.yaml", "treaties:\n  - {name: top, form: yrt, excess_of_retention: 2000000, "+rates+"}\n")
	line := func(name, files string) string {
		return "  - {name: " + name + ", product: preneed, inforce: " + td + "/modelpoints.csv, inforce_layout: " + td + "/inforce/actuarigo_standard.yaml" +
			", assumptions: " + td + "/liability_assumptions.yaml, reinsurance: " + files + "}\n"
	}
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n"+
		line("one", pool)+line("two", "["+coins+", "+whole+"]")+line("fine", coins))
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, proj)), Nonforfeiture: "none", Financials: "none", Out: t.TempDir()}
	for name, err := range map[string]error{"Check": Check(o), "Run": Run(context.Background(), o)} {
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		for _, want := range []string{
			`Line "one": the treaties cede more than all of the net amount at risk from 1,000,000 up — 105% in total (pool_a 50%, pool_b 30%, pool_c 25%).`,
			`Line "two": the treaties cede more than all of the net amount at risk from 2,000,000 up — 150% in total (coins 50%, top 100%).`,
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q does not say %q", name, err, want)
			}
		}
		if strings.Contains(err.Error(), `"fine"`) {
			t.Errorf("%s: error %q names the line that fits", name, err)
		}
	}
}

// A line's YRT treaties are checked as a set when the lines load, with the
// line's product (SPEC_R2a, projection.CheckTreatySet): every line's errors
// (a missing nar_basis, two bases, the account value basis on a traditional
// line, a YRT treaty on the whole NAR beside coinsurance) come back
// together, each naming its line, from Check and from Run. One
// treaty file with no nar_basis, joined onto a preneed line and a UL line,
// loads on preneed (death_benefit, the default) and is refused on UL (an
// account value product has no default).
func TestTreatySetErrorsByLine(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	rates := "rates: {table: " + td + "/yrt_rates_made_up.csv, scalar: 1}"
	shared := write("shared.yaml", "treaties:\n  - {name: pool_a, form: yrt, quota_share: 0.5, "+rates+"}\n")
	mixed := write("mixed.yaml", "treaties:\n  - {name: pool_a, form: yrt, excess_of_retention: 50000, quota_share: 0.5, nar_basis: death_benefit_less_account_value, "+rates+"}\n"+
		"  - {name: pool_b, form: yrt, excess_of_retention: 50000, quota_share: 0.5, nar_basis: death_benefit, "+rates+"}\n")
	avOnWL := write("excess.yaml", "treaties:\n  - {name: excess, form: yrt, excess_of_retention: 1000, nar_basis: death_benefit_less_account_value, "+rates+"}\n")
	whole := write("whole.yaml", "treaties:\n  - {name: coins, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}\n"+
		"  - {name: excess_pool, form: yrt, excess_of_retention: 2000000, quota_share: 0.5, nar_basis: death_benefit_less_account_value, "+rates+"}\n")
	preneed := func(name, files string) string {
		return "  - {name: " + name + ", product: preneed, inforce: " + td + "/modelpoints.csv, inforce_layout: " + td + "/inforce/actuarigo_standard.yaml" +
			", assumptions: " + td + "/liability_assumptions.yaml, reinsurance: " + files + "}\n"
	}
	ul := func(name, files string) string {
		return "  - {name: " + name + ", product: ul, inforce: " + td + "/modelpoints_ul.csv, inforce_layout: " + td + "/inforce/actuarigo_ul.yaml" +
			", assumptions: " + td + "/liability_assumptions_ul.yaml, reinsurance: " + files + "}\n"
	}
	proj := write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n"+
		preneed("trad", shared)+ul("ul_shared", shared)+ul("ul_pool", mixed)+preneed("wl_base", avOnWL)+ul("ul_base_pool", whole))
	o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none", Out: t.TempDir()}
	for name, err := range map[string]error{"Check": Check(o), "Run": Run(context.Background(), o)} {
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		for _, want := range []string{
			`Line "ul_shared", treaty pool_a: set nar_basis. On a UL product the net amount at risk is usually the death benefit less the account value (death_benefit_less_account_value). Use death_benefit only if the treaty really cedes the whole death benefit.`,
			`Line "ul_pool": the YRT treaties measure the net amount at risk differently — pool_a uses death_benefit_less_account_value, pool_b uses death_benefit. Use the same nar_basis on every YRT treaty on the line.`,
			`Line "wl_base", treaty excess: nar_basis is death_benefit_less_account_value, but preneed has no account value. Use death_benefit, or leave nar_basis out.`,
			`Line "ul_base_pool": excess_pool cedes from the whole net amount at risk, but the line also has coinsurance (coins, 50%), which already cedes 50% of every dollar. Set applies_to_retained: true on excess_pool so it cedes from what the company keeps after coinsurance.`,
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q does not say %q", name, err, want)
			}
		}
		if strings.Contains(err.Error(), `"trad"`) {
			t.Errorf("%s: error %q names the preneed line, which loads", name, err)
		}
	}
	// The preneed line alone runs, on the shared file.
	proj = write("projection.yaml", "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n"+preneed("trad", shared))
	if err := Check(Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "none"}); err != nil {
		t.Errorf("preneed alone: %v", err)
	}
}
