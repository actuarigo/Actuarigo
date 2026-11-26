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

// usStatSpiaLine writes a us_stat valuation basis and reserve config for a
// spia line (the 2012 IAR generational, 4.50% immediate and 4.00% deferred,
// options extra), a small in-force file (an immediate life annuity, a DIA,
// an AG IX-A impaired life) and its layout, and returns the line's entry for
// a projection YAML's lines_of_business.
func usStatSpiaLine(t *testing.T, dir, options string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(td)
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("basis.yaml", "label: {valuation_basis: runner test, regulatory_regime: \"US statutory (NAIC), unvetted\"}\nproducts:\n  spia:\n    bands:\n"+
		"      - {name: S, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: "+filepath.Join(root, "tables/USA_Mortality/2012_iam_period_anb.csv")+
		", valuation_rate: {fixed: 0.045}, deferred_valuation_rate: {fixed: 0.04}, ix_c_rate: {fixed: 0.045}, options: {mortality_improvement: {scale: "+
		filepath.Join(root, "tables/USA_Improvements/scale_g2_anb.csv")+", base_year: 2012}, fractional_ages: udd"+options+"}}\n")
	res := write("reserves_us_stat.yaml", "method: us_stat\nvaluation_basis: basis.yaml\n")
	inforce := write("spia_stat.csv", "id,sex,issue_age,issue_date,policy_count,modal_premium,annuity_form,annuity_payment,annuity_frequency,first_payment_date,impairment_basis,underwritten_life_expectancy,medical_le_reduction\n"+
		"A1,M,65,2026-01-01,10,150000,life,10000,annual,,,,\n"+
		"DIA,M,55,2026-01-01,5,100000,life,10000,annual,2036-01-01,,,\n"+
		"IXA,M,40,2026-01-01,1,300000,life,24000,annual,,ix_a,25,\n")
	layout := write("spia_stat_layout.yaml", "name: us_stat test\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+
		"  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date, date_format: YYYY-MM-DD}\n"+
		"  policy_count: {column: policy_count}\n  modal_premium: {column: modal_premium}\n  face: {value: 0}\n  premium_mode: {value: single}\n  pay_years: {value: 1}\n"+
		"  annuity_form: {column: annuity_form}\n  annuity_payment: {column: annuity_payment}\n  annuity_frequency: {column: annuity_frequency}\n"+
		"  first_payment_date: {column: first_payment_date, date_format: YYYY-MM-DD}\n  impairment_basis: {column: impairment_basis}\n"+
		"  underwritten_life_expectancy: {column: underwritten_life_expectancy}\n  medical_le_reduction: {column: medical_le_reduction}\n")
	return "  - {name: spia_stat, product: spia, inforce: " + inforce + ", inforce_layout: " + layout + ", assumptions: " +
		filepath.Join(td, "liability_assumptions_spia.yaml") + ", reserves: " + res + "}\n"
}

// A us_stat payout line's run log carries its model points' AG IX
// classifications, recorded by the reserve's own valuation, once per line:
// in a multi-scenario run with a sensitivity, the base run logs them once,
// however many scenarios project the line.
func TestUSStatRunLogAG9(t *testing.T) {
	dir := t.TempDir()
	proj := writeScenarioProjection(t, "fda_three_scenarios.yaml")
	body, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proj, append(body, usStatSpiaLine(t, dir, "")...), 0o644); err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../../testdata")
	sens := filepath.Join(dir, "sens.yaml")
	if err := os.WriteFile(sens, []byte("sensitivities:\n  - name: mort_down_10\n    lines:\n      spia_stat: "+td+"/sens/spia_mort_down_10.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out"),
		Scenarios: "1-3", Sensitivities: sens, Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, l := range strings.Split(log.String(), "\n") {
		if strings.HasPrefix(l, "us_stat     spia_stat: ") {
			notes = append(notes, l)
		}
	}
	want := []string{
		"us_stat     spia_stat: AG IX: 1 model points (1.00 policies): immediate annuity on valuation_rate, impaired (AG IX-A)",
		"us_stat     spia_stat: AG IX: 1 model points (10.00 policies): immediate annuity on valuation_rate, standard life",
		"us_stat     spia_stat: AG IX: 1 model points (5.00 policies): not an immediate annuity on deferred_valuation_rate, standard life",
		"us_stat     spia_stat: model point A1: AG IX: immediate annuity",
		"us_stat     spia_stat: model point DIA: AG IX: not an immediate annuity: first payment in policy month 120, after 13 months; rate 4.0000% (deferred_valuation_rate, band S)",
		"us_stat     spia_stat: model point IXA: AG IX: immediate annuity",
	}
	if len(notes) != len(want) {
		t.Fatalf("%d us_stat notes, want %d, once across 3 scenarios and a sensitivity:\n%s", len(notes), len(want), strings.Join(notes, "\n"))
	}
	for i, w := range want {
		if !strings.HasPrefix(notes[i], w) {
			t.Errorf("note %d:\n %s\nwant it to start\n %s", i, notes[i], w)
		}
	}
	if !strings.Contains(notes[5], "impaired life (AG IX-A): constant extra death rate 0.03006887") {
		t.Errorf("IXA note: %s", notes[5])
	}
	if strings.Index(log.String(), "== sensitivity mort_down_10") < strings.LastIndex(log.String(), "us_stat     spia_stat: ") {
		t.Error("the sensitivity logged the notes again")
	}
}

// ix_c_qualifying_table pricing reads the line's best-estimate mortality: a
// line whose assumptions have none is refused when it loads (checkLineBasis
// through reserves.Basis.CheckMortality), before any projection.
func TestUSStatPricingTableNeedsMortality(t *testing.T) {
	dir := t.TempDir()
	td, _ := filepath.Abs("../../testdata")
	line := usStatSpiaLine(t, dir, ", ix_c_qualifying_table: pricing")
	run := func(assumptions, out string) error {
		l := line
		if assumptions != "" {
			l = strings.Replace(line, filepath.Join(td, "liability_assumptions_spia.yaml"), assumptions, 1)
		}
		proj := filepath.Join(dir, "projection.yaml")
		if err := os.WriteFile(proj, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n"+l), 0o644); err != nil {
			t.Fatal(err)
		}
		return Run(context.Background(), Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, out)})
	}
	if err := run("", "out_ok"); err != nil {
		t.Fatalf("with best-estimate mortality: %v", err)
	}
	// The same assumptions without their mortality block.
	body, err := os.ReadFile(filepath.Join(td, "liability_assumptions_spia.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	i := strings.Index(text, "\nmortality:")
	if i < 0 {
		t.Fatal("no mortality block in the fixture")
	}
	j := i + 1 + strings.Index(text[i+1:], "\n") // the block's lines are indented
	for j+1 < len(text) && (text[j+1] == ' ' || text[j+1] == '#' || text[j+1] == '\n') {
		j += 1 + strings.Index(text[j+1:], "\n")
	}
	none := filepath.Join(dir, "no_mortality.yaml")
	if err := os.WriteFile(none, []byte(text[:i]+text[j:]), 0o644); err != nil {
		t.Fatal(err)
	}
	err = run(none, "out")
	if err == nil || !strings.Contains(err.Error(), "ix_c_qualifying_table pricing reads the line's best-estimate mortality") {
		t.Fatalf("a line with no best-estimate mortality: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(dir, "out", "spia_stat")); serr == nil {
		t.Error("the refused line was projected")
	}
}

// AG IX-B through the runner: the line's in-force is read once for the
// block test before it is projected, and the run log gives each issue
// year's block (Appendix A P14's two-issue-year book: A, B, C issued 2026,
// D 2027; C's growth and D's balloons as lump_sums).
func TestUSStatRunLogAG9BBlocks(t *testing.T) {
	dir := t.TempDir()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(td)
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("basis.yaml", "label: {valuation_basis: runner test, regulatory_regime: \"US statutory (NAIC), unvetted\"}\n"+
		"rate_tables:\n  plan_a: "+filepath.Join(td, "us_stat/ag9b_plan_a.csv")+"\nproducts:\n  spia:\n    bands:\n"+
		"      - {name: S, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: "+filepath.Join(root, "tables/USA_Mortality/2012_iam_period_anb.csv")+
		", valuation_rate: {fixed: 0.0525}, deferred_valuation_rate: {table: plan_a}, options: {ag9b_method: split}}\n")
	res := write("reserves_us_stat.yaml", "method: us_stat\nvaluation_basis: basis.yaml\n")
	var growth []string
	g := 2000.0
	for k := 2; k <= 20; k++ {
		if k <= 10 {
			g *= 1.2
		}
		growth = append(growth, strconv.Itoa(12*k)+":"+strconv.FormatFloat(g-2000, 'f', -1, 64))
	}
	inforce := write("ss.csv", "id,sex,issue_age,issue_date,modal_premium,certain_years,annuity_payment,lump_sums\n"+
		"A,M,45,2026-01-01,150000,20,10000,\n"+
		"B,M,45,2026-01-01,75000,20,5000,\n"+
		"C,M,45,2026-01-01,50000,20,2000,"+strings.Join(growth, ";")+"\n"+
		"D,M,45,2027-01-01,250000,20,10000,60:40000;120:40000;180:40000;240:40000\n")
	layout := write("ss_layout.yaml", "name: ag9b test\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+
		"  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date, date_format: YYYY-MM-DD}\n"+
		"  policy_count: {value: 1}\n  modal_premium: {column: modal_premium}\n  face: {value: 0}\n  premium_mode: {value: single}\n  pay_years: {value: 1}\n"+
		"  annuity_form: {value: certain}\n  certain_years: {column: certain_years}\n  annuity_payment: {column: annuity_payment}\n  annuity_frequency: {value: annual}\n"+
		"  lump_sums: {column: lump_sums}\n")
	proj := write("projection.yaml", "valuation_date: 2027-12-31\nhorizon_years: 30\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"+
		"  - {name: ss, product: spia, inforce: "+inforce+", inforce_layout: "+layout+", assumptions: "+filepath.Join(td, "liability_assumptions_spia.yaml")+", reserves: "+res+"}\n")
	var log bytes.Buffer
	o := Options{Projection: proj, Reserves: "none", Nonforfeiture: "none", Financials: "none", Out: filepath.Join(dir, "out"), Log: &log}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	s := log.String()
	for _, w := range []string{
		"us_stat     ss: AG IX-B block (band S, issued 2026): 3 model points (3.00 policies) in the 110% test, 0 left out (payments not at least annual or under five years); worst ratio 1.072879 in calendar year 2036: passes",
		"us_stat     ss: AG IX-B block (band S, issued 2027): 1 model points (1.00 policies) in the 110% test, 0 left out (payments not at least annual or under five years); worst ratio 5.000000 in calendar year 2032: fails",
		"model point C: AG IX: not an immediate annuity", "valuation_rate (AG IX-B block passes)",
		"model point D: AG IX: not an immediate annuity", "AG IX-B: block fails; split",
	} {
		if !strings.Contains(s, w) {
			t.Errorf("run log lacks %q:\n%s", w, s)
		}
	}
	if strings.Count(s, "AG IX-B block (band S, issued") != 2 {
		t.Errorf("block lines: %d, want 2", strings.Count(s, "AG IX-B block (band S, issued"))
	}
}
