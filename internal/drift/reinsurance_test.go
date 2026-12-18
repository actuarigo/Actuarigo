package drift

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Coinsurance and modco at a modco rate equal to the statements' NIER give
// the cedant the same pre-tax income every month, recapture included: on a
// coinsurance recapture the reinsurer pays back the ceded reserve at the end
// of the last ceded month (the recapture payment), against the reserve
// credit falling away; under modco the cedant holds the reserve throughout.
// Before the recapture settlement, the coinsurance run lost the ceded
// reserve in the months the golden preneed line's policies recapture.
func TestCoinsuranceModcoRecaptureSamePretax(t *testing.T) {
	treaty := func(form string) string {
		rate := ""
		if form == "modco" {
			rate = "    modco_rate: 0.05             # the NIER of financials.yaml\n"
		}
		return fmt.Sprintf("format_version: 2\ntreaties:\n  - name: half\n    form: %s\n    quota_share: 0.50\n"+
			"    allowance_pct_of_premium_by_policy_year: [0.30, 0.05]\n    recapture_after_policy_year: 10\n%s", form, rate)
	}
	main := goldenRuns[0]
	only := func(o *runner.Options) { o.Lines = "preneed" }
	pretax := map[string][][]string{}
	for _, form := range []string{"coinsurance", "modco"} {
		v := newVariant(t)
		v.write(t, "reinsurance_preneed.yaml", treaty(form))
		out := v.run(t, main, only)
		rows := readCSVFile(t, filepath.Join(out, "income_statement_monthly.csv"))
		pretax[form] = rows
	}
	co, mo := pretax["coinsurance"], pretax["modco"]
	if len(co) != len(mo) || len(co) < 2 {
		t.Fatalf("%d and %d rows", len(co), len(mo))
	}
	col := -1
	for i, h := range co[0] {
		if h == "pretax_income" {
			col = i
		}
	}
	paid := -1
	for i, h := range co[0] {
		if h == "recapture_payments" {
			paid = i
		}
	}
	if col < 0 || paid < 0 {
		t.Fatalf("no pretax_income or recapture_payments in %v", co[0])
	}
	recaptures := 0
	for r := 1; r < len(co); r++ {
		a, _ := strconv.ParseFloat(co[r][col], 64)
		b, _ := strconv.ParseFloat(mo[r][col], 64)
		if math.Abs(a-b) > 1e-5*math.Max(1, math.Abs(b)) {
			t.Errorf("%s month %s: coinsurance pre-tax income %v, modco %v", co[r][0], co[r][1], a, b)
		}
		if p, _ := strconv.ParseFloat(co[r][paid], 64); p != 0 {
			recaptures++
		}
	}
	if recaptures == 0 {
		t.Error("no recapture in the horizon: the relation tests nothing")
	}
}

// Coinsurance and modco on a line paying a dividend scale are a load error
// (they do not cede the dividends); YRT on the same line loads.
func TestScaleDividendsRefuseCoinsurance(t *testing.T) {
	par := goldenRuns[1]
	for _, form := range []string{"coinsurance", "modco", "yrt"} {
		v := newVariant(t)
		body := "format_version: 2\ntreaties:\n  - name: t\n    form: " + form + "\n    quota_share: 0.5\n"
		switch form {
		case "yrt":
			body += "    rates: {table: yrt_rates_made_up.csv, scalar: 1.0}\n"
		case "modco":
			body += "    allowance_pct_of_premium_by_policy_year: []\n    modco_rate: 0.05\n"
		default:
			body += "    allowance_pct_of_premium_by_policy_year: []\n"
		}
		v.write(t, "reinsurance_scale.yaml", body)
		raw := v.read(t, par.projection)
		const at = "    assumptions: liability_assumptions_wl_par.yaml\n"
		if !strings.Contains(raw, at) {
			t.Fatalf("%s: no wl_par assumptions line", par.projection)
		}
		v.write(t, par.projection, strings.Replace(raw, at, at+"    reinsurance: reinsurance_scale.yaml\n", 1))
		_, err := v.tryRun(t, par, func(o *runner.Options) { o.Lines = "wl_par"; o.Sensitivities = "" })
		switch {
		case form == "yrt" && err != nil:
			t.Errorf("YRT on a dividend scale line: %v", err)
		case form != "yrt" && (err == nil || !strings.Contains(err.Error(), "do not yet cede policyholder dividends")):
			t.Errorf("%s on a dividend scale line: error %v", form, err)
		}
	}
}

// The reversionary bonus lines, whose bonuses are sum assured ceded with the
// death benefit, reconcile under coinsurance: 100% coinsured with no
// allowances, the cedant keeps its expenses and commissions only. On the
// pv_cash_flows reserve the ceded reserve is the PV of the flows ceded
// (SPEC_G2b), so the cedant's net reserve is the PV of its expenses and
// commissions; at the discount rate (5%) equal to the NIER (5%) the net
// reserve pays them as they fall due and pre-tax income is 0 every month.
// The net reserve is never negative. So they are not refused with the
// dividend scale lines. (Before SPEC_G2b the reserve credit was the whole
// gross reserve, and pre-tax income was −(expenses + commissions) every
// month.)
func TestBonusLinesFullCoinsurance(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	re := filepath.Join(dir, "re100.yaml")
	if err := os.WriteFile(re, []byte("format_version: 2\ntreaties:\n  - name: all\n    form: coinsurance\n    quota_share: 1.0\n"+
		"    allowance_pct_of_premium_by_policy_year: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nlines_of_business:\n"
	lines := []struct{ name, product, inforce, basis string }{
		{"endowment_uk", "endowment", "modelpoints_bonus_endowment.csv", "bonus_endowment_uk.yaml"},
		{"money_back", "endowment", "modelpoints_bonus_money_back.csv", "bonus_money_back.yaml"},
		{"wl_bonus", "whole_life", "modelpoints_bonus_wl.csv", "bonus_wl.yaml"},
	}
	for _, l := range lines {
		proj += fmt.Sprintf("  - name: %s\n    product: %s\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n    reinsurance: %s\n    reserve_method: pv_cash_flows\n",
			l.name, l.product, filepath.Join(td, l.inforce), filepath.Join(td, "inforce/actuarigo_par.yaml"), filepath.Join(td, l.basis), re)
	}
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	o := runner.Options{Projection: p, Nonforfeiture: filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml"),
		Financials: filepath.Join(td, "financials.yaml"), Out: out, Workers: 1, Log: io.Discard}
	if err := run(o); err != nil {
		t.Fatal(err)
	}
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, l := range lines {
		is := readCSVFile(t, filepath.Join(out, l.name, "income_statement_monthly.csv"))
		bs := readCSVFile(t, filepath.Join(out, l.name, "balance_sheet_monthly.csv"))
		col := func(head []string, name string) int {
			i := slices.Index(head, name)
			if i < 0 {
				t.Fatalf("%s: no column %s", l.name, name)
			}
			return i
		}
		pre, exp, com := col(is[0], "pretax_income"), col(is[0], "expenses"), col(is[0], "commissions")
		kept := 0.0
		for _, r := range is[1:] {
			kept += num(r[exp]) + num(r[com])
			if math.Abs(num(r[pre])) > 1e-5 {
				t.Fatalf("%s %s month %s: pre-tax income %s, want 0", l.name, r[0], r[1], r[pre])
			}
		}
		if kept == 0 {
			t.Fatalf("%s: no expenses or commissions, so the test tests nothing", l.name)
		}
		net := col(bs[0], "net_reserves")
		for _, r := range bs[1:] {
			if num(r[net]) < -1e-6 {
				t.Fatalf("%s %s month %s: reserves carried %s, negative", l.name, r[0], r[1], r[net])
			}
		}
	}
}

// The review's preneed case (F2), on the reinsured preneed test line's YRT
// treaty (a retention of 600 on the NAR the 50% coinsurance of plan MP5
// leaves, the NAR less the cash value, recapture after policy year 10).
// The preneed faces grow, so with no retention_basis the retention is held
// constant on the NAR, to the byte as retention_basis: constant; an
// explicit proportional differs and is warned of. Recomputed here from each
// policy's detail file, with no engine code: the ceded NAR is max(0,
// retained × max(0, death benefit − the cash value at the start of the
// month) − 600) per policy, retained = 1 − the coinsurance share, the
// premium the table's rate on it plus the 1.00 fee while something is
// ceded.
func TestConstantRetentionPreneed(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(td, "reinsurance_preneed.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const at = "    excess_of_retention: 600\n"
	if !strings.Contains(string(src), at) || !strings.Contains(string(src), "applies_to_retained: true") {
		t.Fatal("reinsurance_preneed.yaml: no retention of 600 on the retained NAR")
	}
	treaty := strings.ReplaceAll(string(src), "yrt_rates_made_up.csv", filepath.Join(td, "yrt_rates_made_up.csv"))
	runWith := func(basis string, log io.Writer) string {
		dir := t.TempDir()
		body := treaty
		if basis != "" {
			body = strings.Replace(treaty, at, at+"    retention_basis: "+basis+"\n", 1)
		}
		re := filepath.Join(dir, "re.yaml")
		proj := filepath.Join(dir, "projection.yaml")
		files := map[string]string{re: body, proj: fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\n"+
			"lines_of_business:\n  - name: preneed_re\n    product: preneed\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n    reinsurance: %s\n    reserve_method: pv_cash_flows\n",
			filepath.Join(td, "modelpoints.csv"), filepath.Join(td, "inforce/actuarigo_standard.yaml"), filepath.Join(td, "liability_assumptions.yaml"), re)}
		for p, b := range files {
			if err := os.WriteFile(p, []byte(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out := filepath.Join(dir, "out")
		if err := run(runner.Options{Projection: proj,
			Nonforfeiture: filepath.Join(td, "nonforfeiture/preneed_us_snfl.yaml"), Financials: "none", Detail: "all", PolicySummary: true,
			Out: out, Workers: 1, Log: log}); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(out, "preneed_re")
	}
	var log strings.Builder
	absent, proportional, constant := runWith("", io.Discard), runWith("proportional", &log), runWith("constant", io.Discard)
	for _, f := range []string{"reinsurance_cashflows.csv", "aggregate_cashflows.csv", "policy_summary.csv"} { // aggregate_summary.csv records the file's SHA-256
		a, _ := os.ReadFile(filepath.Join(absent, f))
		b, _ := os.ReadFile(filepath.Join(constant, f))
		c, _ := os.ReadFile(filepath.Join(proportional, f))
		if len(a) == 0 || string(a) != string(b) {
			t.Errorf("%s: retention_basis constant differs from the key absent", f)
		}
		if string(a) == string(c) {
			t.Errorf("%s: retention_basis proportional is the key absent", f)
		}
	}
	for _, want := range []string{"treaty yrt_xs_600: retention_basis proportional with applies_to_retained", "treaty yrt_xs_600: retention_basis proportional on a line whose death benefit can differ from the face"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the run log does not warn %q:\n%s", want, log.String())
		}
	}

	// Read the YRT coordinates independently of the production accessor.
	f, err := os.Open(filepath.Join(td, "yrt_rates_made_up.csv"))
	if err != nil {
		t.Fatal(err)
	}
	_, body, _, err := yamlx.TableMetadataReader(f)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	rows, err := yamlx.NewCSVReader(body).ReadAll()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	rates := make(map[[2]int]float64)
	lastYear := 0
	for _, row := range rows[1:] {
		age, _ := strconv.Atoi(row[0])
		year, _ := strconv.Atoi(row[1])
		x, err := strconv.ParseFloat(row[2], 64)
		if err != nil {
			t.Fatal(err)
		}
		rates[[2]int{age, year}] = x
		lastYear = max(lastYear, year)
	}
	rate := func(issueAge, py int) float64 {
		if py > lastYear {
			issueAge, py = issueAge+py-lastYear, lastYear
		}
		return rates[[2]int{issueAge, py}]
	}
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	var pvPrem, pvRec, enginePrem, engineRec float64
	pols := readCSVFile(t, filepath.Join(constant, "policy_summary.csv"))
	pc := func(name string) int {
		i := slices.Index(pols[0], name)
		if i < 0 {
			t.Fatalf("policy_summary.csv: no column %s", name)
		}
		return i
	}
	id, age, count, opening := pc("id"), pc("issue_age"), pc("policy_count"), pc("opening_cash_value_total")
	for _, p := range pols[1:] {
		issueAge, _ := strconv.Atoi(p[age])
		cvBOM := num(p[opening]) / num(p[count]) // the valuation date's, per policy
		rows := readCSVFile(t, filepath.Join(constant, p[id]+"_cashflows.csv"))
		c := func(name string) int {
			i := slices.Index(rows[0], name)
			if i < 0 {
				t.Fatalf("no column %s", name)
			}
			return i
		}
		py, db, cv, inf, deaths := c("policy_year"), c("death_benefit_per_policy"), c("cash_value_per_policy_eom"), c("inforce_bom"), c("deaths")
		// Every flow is paid at τ, discounted at discount_factor_mid.
		mid, ePrem, eRec := c("discount_factor_mid"), c("yrt_xs_600_yrt_premiums"), c("yrt_xs_600_ceded_death_benefits")
		coins := c("coins_mp5_50_share")
		for _, r := range rows[1:] {
			enginePrem += num(r[ePrem]) * num(r[mid])
			engineRec += num(r[eRec]) * num(r[mid])
			year, _ := strconv.Atoi(r[py])
			nar := math.Max(0, num(r[db])-cvBOM)
			// The month-end cash value is the next month's start.
			cvBOM = num(r[cv])
			if year > 10 { // recaptured
				continue
			}
			ceded := math.Max(0, (1-num(r[coins]))*nar-600)
			if ceded > 0 {
				pvPrem += num(r[inf]) * (ceded*rate(issueAge, year)/1000 + 1) / 12 * num(r[mid])
			}
			pvRec += num(r[deaths]) * ceded * num(r[mid])
		}
	}
	summary := readCSVFile(t, filepath.Join(constant, "aggregate_summary.csv"))
	pvYRT := num(summary[len(summary)-1][slices.Index(summary[0], "pv_yrt_premiums")])
	if summary[len(summary)-1][0] != "ALL" {
		t.Fatalf("last row %v, want ALL", summary[len(summary)-1][0])
	}
	// The detail files are written to 10 decimals: agreement to about 1e-7.
	if math.Abs(pvYRT-pvPrem) > 1e-6*pvPrem || math.Abs(enginePrem-pvPrem) > 1e-6*pvPrem || math.Abs(engineRec-pvRec) > 1e-6*pvRec {
		t.Errorf("PV YRT premiums: engine %v (from the detail %v), recomputed %v; PV recoveries: engine %v, recomputed %v", pvYRT, enginePrem, pvPrem, engineRec, pvRec)
	}
	if pvPrem <= 0 || pvRec <= 0 {
		t.Errorf("PV YRT premiums %v, recoveries %v: nothing ceded, so the check tests nothing", pvPrem, pvRec)
	}
}

// A coinsurance treaty effective at the valuation date: the opening
// statements are gross (no reserve credit), month 1 carries the initial
// premium and the ceding commission, and reinsurance_cashflows.csv has
// their columns.
func TestEffectiveValuationDateStatements(t *testing.T) {
	v := newVariant(t)
	v.write(t, "reinsurance_preneed.yaml", "format_version: 2\ntreaties:\n  - name: half\n    form: coinsurance\n    quota_share: 0.50\n"+
		"    allowance_pct_of_premium_by_policy_year: [0.30, 0.05]\n    effective: valuation_date\n    initial_ceding_commission_pct_of_ceded_reserve: 0.05\n")
	out := v.run(t, goldenRuns[0], func(o *runner.Options) { o.Lines = "preneed" })
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	bs := readCSVFile(t, filepath.Join(out, "balance_sheet_monthly.csv"))
	is := readCSVFile(t, filepath.Join(out, "income_statement_monthly.csv"))
	re := readCSVFile(t, filepath.Join(out, "preneed", "reinsurance_cashflows.csv"))
	credit, gross := slices.Index(bs[0], "ceded_reserve_credit"), slices.Index(bs[0], "gross_reserves")
	ip, comm := slices.Index(is[0], "initial_premiums"), slices.Index(is[0], "ceding_commissions")
	if ip < 0 || comm < 0 || !slices.Contains(re[0], "initial_premium") || !slices.Contains(re[0], "ceding_commission") {
		t.Fatalf("no settlement columns: %v / %v", is[0], re[0])
	}
	for _, r := range bs[1:] {
		if r[0] != "ALL" || r[1] != "0" {
			continue
		}
		if num(r[credit]) != 0 || num(r[gross]) == 0 {
			t.Errorf("opening: reserve credit %s, gross %s", r[credit], r[gross])
		}
	}
	for _, r := range is[1:] {
		if r[0] != "ALL" {
			continue
		}
		p, c := num(r[ip]), num(r[comm])
		if r[1] == "1" && (p == 0 || math.Abs(c-0.05*p) > 1e-5) {
			t.Errorf("month 1: initial premium %v, commission %v (want 5%% of it)", p, c)
		}
		if r[1] != "1" && (p != 0 || c != 0) {
			t.Errorf("month %s: initial premium %v, commission %v", r[1], p, c)
		}
	}
}

// aggregate_cashflows.csv's reserve_net_of_all_reinsurance is the reserve less every
// ceded reserve, modco's included; modco_reserve_held is the modco ceded
// reserve the cedant still carries. Together they are the balance sheet's
// net_reserves, every month, on the modco test line (fda_re); on the
// coinsurance one (fda_glwb_re) modco_reserve_held is 0.
func TestReservesNetOfCededModco(t *testing.T) {
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	in := func(f string) string { return filepath.Join(td, f) }
	// The three-scenario file, run 1 (its level path is the one-scenario
	// file's, which fda_glwb.yaml's lines read in the glwb run).
	proj := fmt.Sprintf("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\ncash_flow_timing: 0.5\nscenarios: {interest: %s, run: 1}\nlines_of_business:\n"+
		"  - name: fda_re\n    product: fda\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n    reinsurance: %s\n    reserve_method: pv_cash_flows\n"+
		"  - name: fda_glwb_re\n    product: fda\n    inforce: %s\n    inforce_layout: %s\n    assumptions: %s\n    reinsurance: %s\n    reserve_method: pv_cash_flows\n",
		in("interest_scenarios_3.yaml"),
		in("modelpoints_fda.csv"), in("inforce/actuarigo_fda.yaml"), in("fda_three_scenarios.yaml"), in("reinsurance_fda.yaml"),
		in("modelpoints_fda_glwb.csv"), in("inforce/actuarigo_fda_glwb.yaml"), in("fda_glwb.yaml"), in("reinsurance_fda_glwb.yaml"))
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := run(runner.Options{Projection: p, Nonforfeiture: in("nonforfeiture/preneed_us_snfl.yaml"),
		Financials: in("financials.yaml"), Out: out, Workers: 1, Log: io.Discard}); err != nil {
		t.Fatal(err)
	}
	num := func(s string) float64 {
		x, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, line := range []string{"fda_re", "fda_glwb_re"} {
		cf := readCSVFile(t, filepath.Join(out, line, "aggregate_cashflows.csv"))
		bs := readCSVFile(t, filepath.Join(out, line, "balance_sheet_monthly.csv"))
		if slices.Contains(cf[0], "net_reserves") {
			t.Fatalf("%s: aggregate_cashflows.csv still has net_reserves", line)
		}
		net, held := slices.Index(cf[0], "reserve_net_of_all_reinsurance"), slices.Index(cf[0], "modco_reserve_held")
		bsNet := slices.Index(bs[0], "net_reserves")
		if net < 0 || held < 0 || bsNet < 0 {
			t.Fatalf("%s: columns %v / %v", line, cf[0], bs[0])
		}
		carried := map[string]float64{}
		for _, r := range bs[1:] {
			carried[r[0]+"/"+r[1]] = num(r[bsNet])
		}
		modco := 0.0
		for _, r := range cf[1:] {
			want, ok := carried[r[0]+"/"+r[1]]
			if !ok {
				t.Fatalf("%s: no balance sheet for %s month %s", line, r[0], r[1])
			}
			if got := num(r[net]) + num(r[held]); math.Abs(got-want) > 2e-6*math.Max(1, math.Abs(want)) {
				t.Errorf("%s %s month %s: reserve_net_of_all_reinsurance + modco_reserve_held = %v, balance sheet net_reserves %v", line, r[0], r[1], got, want)
			}
			modco = math.Max(modco, math.Abs(num(r[held])))
		}
		if line == "fda_re" && modco == 0 {
			t.Errorf("%s: no modco reserve held", line)
		}
		if line == "fda_glwb_re" && modco != 0 {
			t.Errorf("%s: coinsurance holds a modco reserve of %v", line, modco)
		}
	}
}
