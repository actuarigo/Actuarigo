package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// horizonLines are test lines on every product family, each a basis that
// extends a fixture with lapse_at_horizon set by the run: name, product,
// in-force file, layout, basis, reserves ("" for the run's: pv_cash_flows)
// and treaties ("" for none).
var horizonLines = [][7]string{
	{"preneed_re", "preneed", "modelpoints.csv", "actuarigo_standard.yaml", "liability_assumptions.yaml", "", "reinsurance_preneed.yaml"},
	{"term", "term", "modelpoints_term.csv", "actuarigo_standard.yaml", "liability_assumptions_term.yaml", "", ""},
	{"spia", "spia", "modelpoints_spia.csv", "actuarigo_spia.yaml", "liability_assumptions_spia.yaml", "", ""},
	{"fda", "fda", "modelpoints_fda.csv", "actuarigo_fda.yaml", "liability_assumptions_fda.yaml", "", ""},
	{"fia_glwb", "fia", "modelpoints_fia_glwb.csv", "actuarigo_fia_glwb.yaml", "fia_glwb.yaml", "av", ""},
	{"ul_loans", "ul", "modelpoints_ul_loans.csv", "actuarigo_ul_loans.yaml", "ul_loans.yaml", "av", ""},
	{"ulsg", "ul", "modelpoints_ulsg.csv", "actuarigo_ulsg.yaml", "liability_assumptions_ulsg.yaml", "av", ""},
	{"iul", "iul", "modelpoints_iul.csv", "actuarigo_iul.yaml", "liability_assumptions_iul.yaml", "av", ""},
	{"iswl", "iswl", "modelpoints_iswl.csv", "actuarigo_iswl.yaml", "liability_assumptions_iswl.yaml", "cv", ""},
	{"wl_loans", "whole_life", "modelpoints_wl_loans.csv", "actuarigo_loans.yaml", "wl_loans.yaml", "", ""},
	{"wl_par", "whole_life", "modelpoints_wl_par.csv", "actuarigo_par.yaml", "liability_assumptions_wl_par.yaml", "", ""},
	{"wl_bonus", "whole_life", "modelpoints_bonus_wl.csv", "actuarigo_par.yaml", "bonus_wl.yaml", "", ""},
	{"riders_wl", "whole_life", "modelpoints_riders_wl.csv", "actuarigo_riders.yaml", "riders_wl.yaml", "", ""},
	{"endowment", "endowment", "modelpoints_endowment.csv", "actuarigo_standard.yaml", "liability_assumptions_endowment.yaml", "", ""},
}

// writeHorizonProjection writes the horizon test lines' bases (extending
// the fixtures, with lapse_at_horizon: on) and a projection over them of
// years years; it returns the projection's path.
func writeHorizonProjection(t *testing.T, dir string, years int, on bool) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "valuation_date: 2026-01-31\nhorizon_years: %d\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n", years)
	for _, l := range horizonLines {
		basis := filepath.Join(dir, l[0]+"_basis.yaml")
		if err := os.WriteFile(basis, []byte(fmt.Sprintf("extends: %s\nlapse_at_horizon: %v\n", filepath.Join(td, l[4]), on)), 0o644); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "  - name: %s\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n",
			l[0], l[1], filepath.Join(td, l[2]), filepath.Join(td, "inforce", l[3]), basis)
		if l[5] != "" {
			fmt.Fprintf(&b, "    reserve_method: %s\n", map[string]string{"av": "account_value", "cv": "cash_value"}[l[5]])
		}
		if l[6] != "" {
			fmt.Fprintf(&b, "    reinsurance: %s\n", filepath.Join(td, l[6]))
		}
	}
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return withFixtureScenarios(t, p)
}

// runHorizon runs the horizon test lines with lapse_at_horizon on or off,
// over years years, and returns the output folder and the run log.
func runHorizon(t *testing.T, years int, on, seriatim bool) (string, string) {
	t.Helper()
	p := writeHorizonProjection(t, t.TempDir(), years, on)
	out := t.TempDir()
	var log strings.Builder
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, p)), Nonforfeiture: "../../testdata/nonforfeiture/preneed_us_snfl.yaml",
		Financials: "../../testdata/financials.yaml", Out: out, Seriatim: seriatim, Log: &log}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out, log.String()
}

// rowsOf is a CSV's rows for one group, as maps.
func rowsOf(t *testing.T, path, group string) []map[string]float64 {
	t.Helper()
	rows := readCSV(t, path)
	var out []map[string]float64
	for _, r := range rows[1:] {
		m := map[string]float64{}
		for i, h := range rows[0] {
			if h == "group" && r[i] != group {
				m = nil
				break
			}
			var x float64
			fmt.Sscan(r[i], &x)
			m[h] = x
		}
		if m != nil {
			out = append(out, m)
		}
	}
	return out
}

// hnear compares two values read from the output files (rounded to 6
// decimals).
func hnear(a, b, tol float64) bool { return mathAbs(a-b) <= 3e-6+tol*(mathAbs(a)+mathAbs(b)) }

// With lapse_at_horizon, every line's policies still in force at the horizon
// lapse in its last month: none is in force at the end; the month's lapses
// rise by the policies in force then and its surrenders by their account
// value (or cash value, with a participating policy's terminal dividend);
// no expense, commission or premium tax moves; every earlier month's cash
// flows are unchanged; every reserve is 0 at the horizon; coinsurance cedes
// its share of the payment; and the statements still tie.
func TestLapseAtHorizon(t *testing.T) {
	off, offLog := runHorizon(t, 10, false, false)
	on, onLog := runHorizon(t, 10, true, false)
	for _, l := range horizonLines {
		name := l[0]
		t.Run(name, func(t *testing.T) {
			so := rowsOf(t, filepath.Join(off, name, "aggregate_summary.csv"), "ALL")[0]
			sn := rowsOf(t, filepath.Join(on, name, "aggregate_summary.csv"), "ALL")[0]
			if sn["end_inforce"] != 0 || sn["end_rpu_inforce"] != 0 {
				t.Errorf("end_inforce %v, end_rpu_inforce %v with the lapse at the horizon, want 0", sn["end_inforce"], sn["end_rpu_inforce"])
			}
			if so["horizon_inforce"] <= 0 || so["horizon_inforce"] != sn["horizon_inforce"] || so["horizon_account_value"] != sn["horizon_account_value"] {
				t.Errorf("horizon_inforce %v / %v, horizon_account_value %v / %v (off / on): want the same, in force", so["horizon_inforce"], sn["horizon_inforce"],
					so["horizon_account_value"], sn["horizon_account_value"])
			}
			co := rowsOf(t, filepath.Join(off, name, "aggregate_cashflows.csv"), "ALL")
			cn := rowsOf(t, filepath.Join(on, name, "aggregate_cashflows.csv"), "ALL")
			last := len(cn) - 1
			for m := 0; m < last; m++ {
				for _, k := range []string{"inforce_bom", "deaths", "lapses", "premiums", "death_benefits", "surrenders", "expenses", "commissions"} {
					if co[m][k] != cn[m][k] {
						t.Fatalf("month %d: %s %v (off) vs %v (on): only the last month moves", m+1, k, co[m][k], cn[m][k])
					}
				}
			}
			o, n := co[last], cn[last]
			if d := n["lapses"] - o["lapses"]; !hnear(d, so["horizon_inforce"], 1e-9) {
				t.Errorf("last month's lapses rise by %v, want the %v in force", d, so["horizon_inforce"])
			}
			d := n["surrenders"] - o["surrenders"]
			if v := so["horizon_account_value"]; name == "wl_par" || name == "wl_bonus" {
				if d < v-1e-6 {
					t.Errorf("last month's surrenders rise by %v, want at least the %v of value in force (with terminal dividends)", d, v)
				}
			} else if !hnear(d, v, 1e-9) {
				t.Errorf("last month's surrenders rise by %v, want the %v of value in force", d, v)
			}
			for _, k := range []string{"premiums", "expenses", "commissions", "acquisition_expenses", "premium_tax", "deaths", "death_benefits"} {
				if o[k] != n[k] {
					t.Errorf("last month's %s moved: %v (off) vs %v (on)", k, o[k], n[k])
				}
			}
			if n["reserve_eom"] != 0 || n["account_value_eom"] != 0 {
				t.Errorf("reserve %v, account value %v at the horizon, want 0", n["reserve_eom"], n["account_value_eom"])
			}
			if l[6] != "" { // coinsurance: share × the payment, by group
				coinsured := 0
				for _, r := range readCSV(t, filepath.Join(on, name, "aggregate_summary.csv"))[1:] {
					g := r[0]
					if g == projection.TotalLabel {
						continue // a mix of shares
					}
					go1, gn := rowsOf(t, filepath.Join(off, name, "aggregate_cashflows.csv"), g), rowsOf(t, filepath.Join(on, name, "aggregate_cashflows.csv"), g)
					paid := gn[last]["surrenders"] - go1[last]["surrenders"]
					ceded := gn[last]["ceded_surrenders"] - go1[last]["ceded_surrenders"]
					if paid > 0 && !hnear(ceded, 0, 1e-12) && !hnear(ceded, 0.5*paid, 1e-9) {
						t.Errorf("group %s: ceded %v of the %v paid at the horizon, want the 50%% coinsurance share or none", g, ceded, paid)
					}
					if ceded > 0 {
						coinsured++
					}
				}
				if coinsured == 0 {
					t.Error("no group ceded any of the payment at the horizon")
				}
			}
			if l[0] == "ul_loans" || l[0] == "wl_loans" {
				if n["loan_balance_eom"] != 0 || !(n["loan_netting"] > o["loan_netting"]) {
					t.Errorf("loan balance %v, netting %v (off %v) at the horizon: want 0 and the balance netted", n["loan_balance_eom"], n["loan_netting"], o["loan_netting"])
				}
			}
			bs := rowsOf(t, filepath.Join(on, name, "balance_sheet_monthly.csv"), "ALL")
			is := rowsOf(t, filepath.Join(on, name, "income_statement_monthly.csv"), "ALL")
			if len(bs) != len(is)+1 { // the balance sheet opens at the valuation date
				t.Fatalf("%d balance sheet rows for %d months", len(bs), len(is))
			}
			if r := bs[len(bs)-1]; r["total_liabilities"] != 0 {
				t.Errorf("liabilities %v at the horizon, want 0", r["total_liabilities"])
			}
			for m := range is {
				if ds := bs[m+1]["capital_and_surplus"] - bs[m]["capital_and_surplus"]; !hnear(ds, is[m]["pretax_income"], 1e-9) {
					t.Errorf("month %d: surplus moves %v, pre-tax income %v", m+1, ds, is[m]["pretax_income"])
				}
			}
			if !strings.Contains(onLog, "horizon     "+name) {
				t.Errorf("no horizon line for %s in the run log", name)
			}
			if !strings.Contains(offLog, "warning     "+name) || !strings.Contains(offLog, "still in force at the horizon") {
				t.Errorf("no horizon warning for %s in the run log", name)
			}
		})
	}
	// Grouped = seriatim.
	seriatim, _ := runHorizon(t, 10, true, true)
	for _, l := range horizonLines {
		g, s := rowsOf(t, filepath.Join(on, l[0], "aggregate_cashflows.csv"), "ALL"), rowsOf(t, filepath.Join(seriatim, l[0], "aggregate_cashflows.csv"), "ALL")
		last := len(g) - 1
		for _, k := range []string{"lapses", "surrenders", "reserve_eom", "inforce_bom"} {
			if !hnear(g[last][k], s[last][k], 1e-9) {
				t.Errorf("%s: last month's %s %v grouped, %v seriatim", l[0], k, g[last][k], s[last][k])
			}
		}
	}
}

// The warning: on a line with 1% or more of its policies still in force at
// the horizon, with the value an account value or a cash value or none
// (a payout annuity); none on a line whose policies have all left.
func TestHorizonNotes(t *testing.T) {
	starts := []time.Time{time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
	agg := func(policies, inForce, value float64) *projection.Aggregate {
		return &projection.Aggregate{Policies: policies, Horizon: projection.HorizonTotals{InForce: inForce, Value: value}}
	}
	ul, spia := projection.Line{Name: "ul", Product: projection.ProductUL}, projection.Line{Name: "spia", Product: projection.ProductSPIA}
	if n := horizonNotes(ul, agg(100, 0.99, 50), starts, false, 0); len(n) != 0 {
		t.Errorf("0.99%% in force: %q, want no warning", n)
	}
	if n := horizonNotes(ul, agg(100, 0, 0), starts, false, 0); len(n) != 0 {
		t.Errorf("none in force: %q, want no warning", n)
	}
	n := horizonNotes(ul, agg(100, 1, 50), starts, false, 2)
	if len(n) != 1 || !strings.Contains(n[0], "ul, scenario 2: 1.00 policies (1.0%") || !strings.Contains(n[0], "2026-03-31 with an account value of 50.00") ||
		!strings.Contains(n[0], "What they would be paid after that date is not in this projection.") {
		t.Errorf("1%% in force: %q", n)
	}
	n = horizonNotes(spia, agg(100, 30, 0), starts, true, 0)
	if len(n) != 2 || !strings.HasPrefix(n[0], "horizon     spia: ") || strings.Contains(n[1], " with a") {
		t.Errorf("payout annuity: %q, want the lapse line and a warning on in force alone", n)
	}
}

func TestHorizonOutflowWarning(t *testing.T) {
	starts := make([]time.Time, 13)
	for i := range starts {
		starts[i] = time.Date(2026, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC)
	}
	line := projection.Line{Name: "deferred annuity", Product: projection.ProductFDA}
	for _, tc := range []struct {
		name          string
		inForce, paid float64
		lapses, warns bool
		wantOutflow   float64
	}{
		{name: "one hundred small policies out of twenty thousand", inForce: 100, paid: 100, wantOutflow: 90},
		{name: "amount exactly at 0.1 percent", inForce: 1, paid: 110, warns: true, wantOutflow: 100},
		{name: "fully run off", paid: 110},
		{name: "settled at the horizon", inForce: 100, paid: 90000, lapses: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := projection.NewAggregate(len(starts))
			a.Policies = 20_000
			a.Horizon.InForce = tc.inForce
			a.Surrenders[0] = 100_010 - tc.paid // just outside the final 12 months
			a.Premiums[1] = 10                  // offsets part of the final year's payments
			a.Surrenders[12] = tc.paid
			if tc.lapses {
				a.Horizon.Lapsed, a.Horizon.Paid = tc.inForce, tc.paid
				a.Horizon.Value = tc.paid
			}
			f, ok := horizonFacts(line, a, starts, tc.lapses, 0)
			if !ok || f.FinalYearOutflow != tc.wantOutflow || (f.WarningRank() > 0) != tc.warns {
				t.Fatalf("facts %+v, warning rank %g, want final-year outflow %g and warn=%v", f, f.WarningRank(), tc.wantOutflow, tc.warns)
			}
			var warning []string
			for _, n := range horizonNotes(line, a, starts, tc.lapses, 0) {
				if strings.HasPrefix(n, "warning ") {
					warning = append(warning, n)
				}
			}
			if tc.warns {
				if len(warning) != 1 || !strings.Contains(warning[0], "100.00 in net cash outflow (0.100% of the projected total)") {
					t.Errorf("want one warning with the amount and share, got %q", warning)
				}
			} else if len(warning) != 0 {
				t.Errorf("unexpected warning %q", warning)
			}
		})
	}
}

// A multi-scenario run's scenario is the single run of that scenario, and a
// sensitivity that turns lapse_at_horizon on through extends is the run of
// the hand-edited basis, with the lapse at the horizon.
func TestLapseAtHorizonScenariosAndSensitivity(t *testing.T) {
	root := copyTree(t)
	td := filepath.Join(root, "testdata")
	raw, err := os.ReadFile(filepath.Join(td, "fda_three_scenarios.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// The hand-edited basis, beside the fixture (its paths are relative).
	if err := os.WriteFile(filepath.Join(td, "fda_three_horizon.yaml"), append(raw, []byte("\nlapse_at_horizon: true\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(td, "fda_three_horizon_sens.yaml"), []byte("extends: fda_three_scenarios.yaml\nlapse_at_horizon: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(td, "sensitivities_horizon.yaml"), []byte("sensitivities:\n  - name: horizon\n    lines:\n      fda_3: fda_three_horizon_sens.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	projection := func(basis string) string {
		p := filepath.Join(t.TempDir(), "projection.yaml")
		body := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n" +
			"scenarios: {interest: " + filepath.Join(td, "interest_scenarios_3.yaml") + "}\nlines_of_business:\n" + // the three-scenario FDA's
			"  - {name: fda_3, product: fda, inforce: " + filepath.Join(td, "modelpoints_fda.csv") + ", inforce_layout: " + filepath.Join(td, "inforce/actuarigo_fda.yaml") +
			", assumptions: " + filepath.Join(td, basis) + "}\n"
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	run := func(proj, scen, sens string) string {
		o := Options{Projection: withPVReserves(t, proj), Nonforfeiture: filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml"),
			Financials: filepath.Join(td, "financials.yaml"), Out: t.TempDir(), Scenarios: scen, Sensitivities: sens, Log: &strings.Builder{}}
		if err := Check(o); err != nil {
			t.Fatal(err)
		}
		if err := Run(context.Background(), o); err != nil {
			t.Fatal(err)
		}
		return o.Out
	}
	edited := projection("fda_three_horizon.yaml")
	all, two := run(edited, "all", ""), run(edited, "2", "")
	a := readCSV(t, filepath.Join(all, "scenario_2", "fda_3", "aggregate_cashflows.csv"))
	s := readCSV(t, filepath.Join(two, "scenario_2", "fda_3", "aggregate_cashflows.csv"))
	if len(a) != len(s) {
		t.Fatalf("%d rows in the multi-scenario run's scenario 2, %d in the single run", len(a), len(s))
	}
	for i := range a {
		if strings.Join(a[i], ",") != strings.Join(s[i], ",") {
			t.Fatalf("row %d: %v (scenario 2 of all) vs %v (single)", i, a[i], s[i])
		}
	}
	single := rowsOf(t, filepath.Join(two, "scenario_2", "fda_3", "aggregate_summary.csv"), "ALL")[0]
	if single["end_inforce"] != 0 || single["horizon_inforce"] <= 0 {
		t.Fatalf("end_inforce %v, horizon_inforce %v", single["end_inforce"], single["horizon_inforce"])
	}

	sens := run(projection("fda_three_scenarios.yaml"), "2", filepath.Join(td, "sensitivities_horizon.yaml"))
	rows := readCSV(t, filepath.Join(sens, "sensitivity_summary.csv"))
	found := false
	for _, r := range rows[1:] {
		if r[0] != "horizon" || r[2] != "fda_3" {
			continue
		}
		found = true
		for _, c := range []string{"pv_surrenders", "pv_outgo_less_premiums", "opening_reserve"} {
			want := c
			var got float64
			fmt.Sscan(r[column(t, rows, c)], &got)
			if !hnear(got, single[want], 1e-12) {
				t.Errorf("sensitivity %s %v, hand-edited run %v", c, got, single[want])
			}
		}
	}
	if !found {
		t.Fatalf("no horizon row for fda_3 in %v", rows)
	}
}

// An index file whose levels end before the horizon is warned of once in the
// run log, naming its shortest scenario (here scenario 2, cut to 24 rows);
// a file reaching the horizon is not.
func TestIndexFileShorterThanHorizon(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	full, err := os.ReadFile(filepath.Join(td, "index_scenarios.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows := strings.Split(string(full), "\n")
	for _, c := range []struct {
		name  string
		rows  int // data rows of scenario 2 kept; 0 for all of it
		warns bool
	}{{"short", 24, true}, {"full", 0, false}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			var csv strings.Builder
			csv.WriteString(rows[0] + "\n")
			n := 0
			for _, r := range rows[1:] {
				if r == "" {
					continue
				}
				if !strings.HasPrefix(r, "2,") {
					csv.WriteString(r + "\n")
				} else if c.rows == 0 || n < c.rows {
					csv.WriteString(r + "\n")
					n++
				}
			}
			os.WriteFile(filepath.Join(dir, "index.csv"), []byte(csv.String()), 0o644)
			os.WriteFile(filepath.Join(dir, "index.yaml"), []byte("name: test\nfile:\n  path: index.csv\nscenario: {column: scenario}\ntime: {column: month}\n"+
				"indices:\n  - {index: SP500, column: SP500}\n  - {index: NDX, column: NDX}\n"), 0o644)
			p := filepath.Join(dir, "projection.yaml")
			os.WriteFile(p, []byte(fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
				"scenarios:\n  interest: %s\n  index: index.yaml\n  run: 1\nlines_of_business:\n"+
				"  - name: fia\n    product: fia\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n",
				filepath.Join(td, "interest_scenarios_3.yaml"), filepath.Join(td, "modelpoints_fia.csv"),
				filepath.Join(td, "inforce", "actuarigo_fia.yaml"), filepath.Join(td, "run_scenarios", "fia.yaml"))), 0o644)
			var log strings.Builder
			o := Options{Projection: withFixtureScenarios(t, p), Nonforfeiture: "none", Financials: "none", Out: t.TempDir(), Log: &log}
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			want := "warning     index scenarios " + filepath.Join(dir, "index.yaml") + ": scenario 2 gives levels to month 23, but the projection runs 60 months (5 years); " +
				"later months repeat the last level, so no index return is credited after month 23\n"
			if got := strings.Count(log.String(), "index scenarios"); c.warns && (got != 1 || !strings.Contains(log.String(), want)) || !c.warns && got != 0 {
				t.Errorf("log:\n%s\nwant the warning %v:\n%s", log.String(), c.warns, want)
			}
		})
	}
}

// The boundary: a term ending in the last month of a 72-month horizon reads
// the level at month 72, so a file to month 71 is short and one to 72 is
// not.
func TestIndexLengthWarningBoundary(t *testing.T) {
	levels := func(last int) *scenarios.IndexLevels {
		rows := make([][]float64, last+1)
		for i := range rows {
			rows[i] = []float64{100}
		}
		return &scenarios.IndexLevels{Indices: []string{"SP500"}, Scenarios: []scenarios.IndexScenario{{Number: 1, Levels: rows}}, LayoutFile: "index.yaml"}
	}
	if w := indexLengthWarning(levels(71), 72); !strings.Contains(w, "gives levels to month 71, but the projection runs 72 months") {
		t.Errorf("a file to month 71 on a 72-month horizon: warning %q", w)
	}
	if w := indexLengthWarning(levels(72), 72); w != "" {
		t.Errorf("a file to month 72 on a 72-month horizon: warning %q, want none", w)
	}
}
