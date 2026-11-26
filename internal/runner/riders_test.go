package runner

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// writeRiderProjection writes a projection YAML with the four rider test
// lines: preneed (ADB and WP), term (spouse and insured term riders, ADB;
// coinsured and YRT), whole life (accelerated CI) and UL (ADB).
func writeRiderProjection(t *testing.T) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "reserves_av.yaml"), []byte("method: account_value\n"), 0o644)
	var b strings.Builder
	b.WriteString("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n")
	line := func(name, product, csv, layout, basis, extra string) {
		b.WriteString("  - name: " + name + "\n    product: " + product + "\n    inforce: " + filepath.Join(td, csv) +
			"\n    inforce_layout: " + filepath.Join(td, "inforce", layout) + "\n    assumptions: " + filepath.Join(td, basis) + "\n" + extra)
	}
	line("riders_preneed", "preneed", "modelpoints_riders_preneed.csv", "actuarigo_riders.yaml", "riders_preneed.yaml", "")
	line("riders_term", "term", "modelpoints_riders_term.csv", "actuarigo_riders.yaml", "riders_term.yaml",
		"    reinsurance: "+filepath.Join(td, "reinsurance_riders_term.yaml")+"\n")
	line("riders_wl", "whole_life", "modelpoints_riders_wl.csv", "actuarigo_riders.yaml", "riders_wl.yaml", // elects reduced paid-up
		"    nonforfeiture: "+filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml")+"\n")
	line("riders_ul", "ul", "modelpoints_riders_ul.csv", "actuarigo_ul_riders.yaml", "riders_ul.yaml", "    reserves: reserves_av.yaml\n")
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The four rider lines run end to end with reserves, reinsurance and
// statements: the aggregates add up the policies' rider columns, the
// statements take the living rider claims as benefits, and coinsurance
// cedes the rider death claims with the base's.
func TestRunRiderLines(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeRiderProjection(t), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Detail: "all"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	num := func(s string) float64 { x, _ := strconv.ParseFloat(s, 64); return x }
	riderCols := []string{"rider_premiums", "rider_death_claims", "rider_claims", "ci_claims", "residual_inforce_bom"}
	for line, ids := range map[string][]string{
		"riders_preneed": {"RP5_M50_A", "RP5_M50_A_B", "RP10_F55_M", "RP10_M45_A", "RP3_M60_Q", "RP10_F62_A"},
		"riders_term":    {"RT20_M35_M", "RT10_F45_M", "RT20_F40_A", "RT30_F30_M"},
		"riders_wl":      {"RW20_M35_A", "RWP_F45_A", "RW65_M40_S", "RW20_M50_A"},
		"riders_ul":      {"RU_A_M35_NEW", "RU_B_F40", "RU_A_M55_PREF", "RU_A_M45_NONE"},
	} {
		agg := readCSV(t, filepath.Join(out, line, "aggregate_cashflows.csv"))
		details := map[string][][]string{}
		for _, id := range ids {
			details[id] = readCSV(t, filepath.Join(out, line, id+"_cashflows.csv"))
		}
		totals := map[string]float64{}
		for _, r := range agg[1:] {
			if r[column(t, agg, "group")] != "ALL" {
				continue
			}
			m, _ := strconv.Atoi(r[column(t, agg, "month")])
			for _, c := range riderCols {
				sum := 0.0
				for _, d := range details {
					if strings.Contains(strings.Join(d[0], ","), c) {
						sum += num(d[m][column(t, d, c)])
					}
				}
				if got := num(r[column(t, agg, c)]); mathAbs(got-sum) > 1e-4*max(1, mathAbs(sum)) {
					t.Fatalf("%s month %d: %s %v, the policies' sum %v", line, m, c, got, sum)
				}
				totals[c] += sum
			}
		}
		if totals["rider_premiums"] <= 0 {
			t.Errorf("%s: no rider premiums", line)
		}
		switch line {
		case "riders_wl":
			if totals["ci_claims"] <= 0 || totals["ci_claims"] != totals["rider_claims"] || totals["residual_inforce_bom"] <= 0 {
				t.Errorf("%s: totals %v", line, totals)
			}
		case "riders_preneed":
			if totals["rider_claims"] <= 0 || totals["rider_death_claims"] <= 0 {
				t.Errorf("%s: totals %v", line, totals)
			}
		default:
			if totals["rider_death_claims"] <= 0 || totals["rider_claims"] != 0 {
				t.Errorf("%s: totals %v", line, totals)
			}
		}
		// The statements: rider claims in net benefits, and off income.
		is := readCSV(t, filepath.Join(out, line, "income_statement_monthly.csv"))
		for _, r := range is[1:] {
			v := func(c string) float64 { return num(r[column(t, is, c)]) }
			benefits := v("death_benefits") + v("surrenders") + v("annuity_payments") + v("rider_claims") -
				v("ceded_death_benefits") - v("ceded_surrenders") - v("ceded_annuity_payments") - v("ceded_rider_claims")
			if mathAbs(v("net_benefits")-benefits) > 1e-4 {
				t.Fatalf("%s month %s: net benefits %v, want %v", line, r[1], v("net_benefits"), benefits)
			}
			income := v("premiums") + v("investment_income") - v("death_benefits") - v("surrenders") - v("expenses") - v("commissions") -
				v("increase_in_reserves") - v("annuity_payments") - v("rider_claims") -
				v("ceded_premiums") - v("yrt_premiums") + v("allowances") + v("ceded_death_benefits") + v("ceded_surrenders") + v("ceded_annuity_payments") + v("ceded_rider_claims") + v("modco_adjustment")
			if mathAbs(v("pretax_income")-income) > 1e-3 {
				t.Fatalf("%s month %s: pretax income %v, want %v", line, r[1], v("pretax_income"), income)
			}
		}
	}
	// Coinsurance cedes 30% of every death benefit, the riders' included,
	// and of the living rider claims.
	agg := readCSV(t, filepath.Join(out, "riders_term", "aggregate_cashflows.csv"))
	re := readCSV(t, filepath.Join(out, "riders_term", "reinsurance_cashflows.csv"))
	gross, living := map[string]float64{}, map[string]float64{}
	for _, r := range agg[1:] {
		if r[column(t, agg, "group")] == "ALL" {
			gross[r[column(t, agg, "month")]] = num(r[column(t, agg, "death_benefits")])
			living[r[column(t, agg, "month")]] = num(r[column(t, agg, "rider_claims")])
			if got, want := num(r[column(t, agg, "ceded_rider_claims")]), 0.3*living[r[column(t, agg, "month")]]; mathAbs(got-want) > 1e-4*max(1, want) {
				t.Fatalf("month %s: aggregate ceded rider claims %v, want %v", r[column(t, agg, "month")], got, want)
			}
		}
	}
	checked := 0
	for _, r := range re[1:] {
		if r[column(t, re, "treaty")] != "coins_30" || r[column(t, re, "group")] != "ALL" {
			continue
		}
		g := gross[r[column(t, re, "month")]]
		if got := num(r[column(t, re, "ceded_death_benefits")]); mathAbs(got-0.3*g) > 1e-4*max(1, g) {
			t.Fatalf("month %s: ceded death benefits %v, want 30%% of %v", r[column(t, re, "month")], got, g)
		}
		if l := living[r[column(t, re, "month")]]; mathAbs(num(r[column(t, re, "ceded_rider_claims")])-0.3*l) > 1e-4*max(1, l) {
			t.Fatalf("month %s: ceded rider claims %v, want 30%% of %v", r[column(t, re, "month")], r[column(t, re, "ceded_rider_claims")], l)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no coinsurance rows")
	}
	summary := readCSV(t, filepath.Join(out, "riders_wl", "aggregate_summary.csv"))
	if num(summary[len(summary)-1][column(t, summary, "pv_rider_claims")]) <= 0 {
		t.Error("no PV of rider claims")
	}
}

// A sensitivity on the accelerated CI incidence moves the whole life rider
// line's PVs.
func TestRiderSensitivity(t *testing.T) {
	out := t.TempDir()
	o := Options{Projection: writeRiderProjection(t), Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: out, Sensitivities: "../../testdata/sensitivities_riders.yaml"}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	s := readCSV(t, filepath.Join(out, "sensitivity_summary.csv"))
	found := false
	for _, r := range s[1:] {
		if r[column(t, s, "sensitivity")] == "riders_ci_incidence_up_20" && r[column(t, s, "line")] == "riders_wl" {
			found = true
			if d, _ := strconv.ParseFloat(r[column(t, s, "pv_outgo_less_premiums_delta")], 64); d == 0 {
				t.Error("the CI incidence sensitivity does not move pv_outgo_less_premiums")
			}
		}
	}
	if !found {
		t.Fatal("no riders_wl row for the CI sensitivity")
	}
}

// riderCodesLine writes a preneed rider line whose in-force file holds
// each policy's riders in two code columns, R1 and R2 (ADB, WP, and CHILD,
// a rider the basis does not have), read with the riders field as given
// (rest: its code table and ignore or leave_out); the projection's path.
func riderCodesLine(t *testing.T, rest string) (proj, inforce, layoutPath string) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	rows := readCSV(t, filepath.Join(td, "modelpoints_riders_preneed.csv"))
	ri := column(t, rows, "riders")
	codes := map[string][2]string{"RP5_M50_A": {"ADB", "CHILD"}, "RP10_M45_A": {"CHILD", "WP"}}
	var b strings.Builder
	for i, r := range rows {
		c, ok := codes[r[0]]
		if i > 0 && !ok {
			continue
		}
		if i == 0 {
			c = [2]string{"R1", "R2"}
		}
		b.WriteString(strings.Join(append(append(slices.Clone(r[:ri]), r[ri+1:]...), c[0], c[1]), ",") + "\n")
	}
	inforce = filepath.Join(dir, "riders.csv")
	os.WriteFile(inforce, []byte(b.String()), 0o644)
	lay, err := os.ReadFile(filepath.Join(td, "inforce", "actuarigo_riders.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	layoutPath = filepath.Join(dir, "riders_layout.yaml")
	os.WriteFile(layoutPath, []byte(strings.Replace(string(lay), `riders:               {column: riders, separator: "|"}`, "riders: {columns: [R1, R2], values: {ADB: \"ADB=10000\", WP: WP}, "+rest+"}", 1)), 0o644)
	proj = filepath.Join(dir, "projection.yaml")
	os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - name: riders\n    product: preneed\n    inforce: "+inforce+
		"\n    inforce_layout: "+layoutPath+"\n    assumptions: "+filepath.Join(td, "riders_preneed.yaml")+"\n"), 0o644)
	return proj, inforce, layoutPath
}

// A rider code mapped to ignore drops that entry and keeps the record: a
// record with ADB and CHILD reads with ADB only, and the load report
// counts the entry ignored. The same code in leave_out rejects the row.
func TestRiderCodeIgnored(t *testing.T) {
	proj, inforce, layoutPath := riderCodesLine(t, "ignore: [CHILD]")
	l, err := projection.LoadInforceLayout(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(inforce)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ir, err := projection.NewInforceReader(f, l)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct("preneed"); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, a := range mp.Riders.Attached {
			names = append(names, a.Name)
		}
		got[mp.ID] = strings.Join(names, ",")
	}
	if got["RP5_M50_A"] != "ADB" || got["RP10_M45_A"] != "WP" || len(got) != 2 {
		t.Errorf("riders read %v", got)
	}
	if ig := ir.Ignored(); len(ig) != 1 || ig[0] != (projection.IgnoredEntry{Field: "riders", Value: "CHILD", Entries: 2}) {
		t.Errorf("ignored %+v", ig)
	}

	o := Options{Projection: proj, Reserves: "../../testdata/reserves/reserves.yaml", Nonforfeiture: "none",
		Financials: "../../testdata/financials.yaml", Out: t.TempDir(), LoadReport: true, RejectRows: true, Workers: 1}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rep := reportValues(t, filepath.Join(o.Out, "riders", "load_report.csv"))
	if rep["ignored/riders:CHILD"] != "2" || rep["records/accepted"] != "2" || rep["records/rejected"] != "0" {
		t.Errorf("load report: ignored %q, accepted %q, rejected %q", rep["ignored/riders:CHILD"], rep["records/accepted"], rep["records/rejected"])
	}

	proj, _, _ = riderCodesLine(t, "leave_out: [CHILD]")
	o.Projection, o.Out = proj, t.TempDir()
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rep = reportValues(t, filepath.Join(o.Out, "riders", "load_report.csv"))
	if _, ok := rep["ignored/riders:CHILD"]; ok || rep["records/accepted"] != "0" || rep["records/rejected"] != "2" {
		t.Errorf("leave_out: accepted %q, rejected %q, %v", rep["records/accepted"], rep["records/rejected"], rep)
	}
}
