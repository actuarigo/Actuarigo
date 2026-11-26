package period

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

func TestStatutoryCloseRefusesGuaranteeWithLoans(t *testing.T) {
	base := unvaluedClose(t, nil)
	c := unvaluedWant{
		unvaluedCase: unvaluedCase{name: "guarantee with loans", block: "a_ulsg", line: "a_ul_loans", add: func(t *testing.T, dir string) {
			copyRecords(t, dir, "testdata/us_stat/fixture_vm20_ulsg.csv", "a_ul_loans.csv", "2021-03-01", 1)
			path := filepath.Join(dir, "inforce", "a_ul_loans.csv")
			csv := strings.Split(strings.TrimSpace(readText(t, path)), "\n")
			csv[1] = strings.Replace(csv[1], "USG_FULL_M45", "UF1E_LOAN", 1)
			write(t, path, csv[0]+",loan_balance\n"+csv[1]+",1000\n")
			write(t, filepath.Join(dir, "ul_loan_layout.yaml"), readText(t, "../../testdata/inforce/actuarigo_ul.yaml")+"  loan_balance: {column: loan_balance}\n")
			write(t, filepath.Join(dir, "ul_loans.yaml"), "format_version: 2\nextends: ../vm20/ulsg.yaml\nbasis_name: ul_loans\n"+
				"policy_loans: {charged_rate: 0.06, credited_rate_on_collateral: 0.04}\nuniversal_life:\n  secondary_guarantees:\n"+
				"    - {name: spec, kind: specified_premium, to_age: 90, specified_premium_annual: 2400, catch_up: not_allowed, loans: subtract}\n")
			addLine(t, dir, "  - {name: a_ul_loans, product: ul, inforce: inforce/a_ul_loans.csv, inforce_layout: ul_loan_layout.yaml, assumptions: ul_loans.yaml}\n")
			path = filepath.Join(dir, "blocks.yaml")
			write(t, path, strings.Replace(readText(t, path), "lines: [a_ulsg]}", "lines: [a_ulsg, a_ul_loans]}", 1))
		}},
		reason: "Actuarigo does not value secondary guarantee tests that include policy loans",
		method: "VM-20", count: 1, valued: 4,
	}
	c.sentence = "1 universal life record issued 2021-03-01 is not valued: " + c.reason + "."
	got := unvaluedClose(t, &c.unvaluedCase)
	checkUnvalued(t, base, got, c, "us_stat", []string{"us_stat/reserve_entity/entity=a", "us_stat/reserve_pre_entity/entity=a"})
}

func TestStatutoryCloseRefusesAG38MethodII(t *testing.T) {
	m, dir := allProducts(t)
	_, base, _ := firstClose(t, m, "us_stat_all")
	basis := "label: {valuation_basis: \"US statutory UL, AG 38 Method II (UF1e fixture)\", regulatory_regime: \"US statutory (NAIC), unvetted\"}\n" +
		"products:\n  ul:\n    bands:\n      - {name: A, issued_from: 2000-01-01, issued_to: 2099-12-31, mortality: ../../../../tables/USA_Mortality/2017_cso_loaded_anb.csv,\n" +
		"         valuation_rate: {fixed: 0.0375}, nonforfeiture_rate: {fixed: 0.05}, options: {method: crvm, table_age_basis: anb, policy_age_basis: anb, ag38_method: method_ii}}\n"
	basisFile := filepath.Join(dir, "refused/ul_method_ii_reserves.yaml")
	write(t, filepath.Join(dir, "refused/ul_method_ii_basis.yaml"), basis)
	write(t, basisFile, "method: us_stat\nvaluation_basis: ul_method_ii_basis.yaml\n")
	addRefused(t, dir, "ag38_method_ii")
	if _, err := runner.LoadModel(runner.Options{Projection: m.Projection, Reserves: "none", Nonforfeiture: "none", Financials: "none"}); err == nil || !strings.Contains(err.Error(), "AG 38 method_ii is not implemented") {
		t.Fatalf("ordinary projection basis load: %v", err)
	}
	// The second folder must not share the first close's date and folder.
	v := filepath.Join(dir, "valuation.yaml")
	write(t, v, strings.Replace(readText(t, v), "closes: closes\n", "closes: method_ii_closes\n", 1))
	_, got, res := firstClose(t, m, "us_stat_all")
	if len(res.Open) != 0 {
		t.Fatalf("open requirements: %v", res.Open)
	}
	const sentence = "1 universal life record issued 2016-06-01 is not valued: Actuarigo values secondary guarantees on AG 38 Method I only."
	count := 0
	for _, line := range informationLines(t, got) {
		if line == sentence {
			count++
		}
	}
	if count != 1 {
		t.Errorf("refusal printed %d times, want one", count)
	}
	for _, node := range []string{"us_stat/reserve/block=ul", "us_stat/reserve_entity/entity=co"} {
		if g, w := scalar(t, got.Dir, node), scalar(t, base.Dir, node); g != w || g <= 0 {
			t.Errorf("%s = %g, want %g", node, g, w)
		}
	}
}

func TestStatutoryCloseContinuesWithoutFailedBlock(t *testing.T) {
	base := unvaluedClose(t, nil)
	m, dir := twoEntities(t)
	shortened(t, dir)
	if err := os.Remove(filepath.Join(dir, "assets", "holdings_a_term.csv")); err != nil {
		t.Fatal(err)
	}
	_, p, res := firstClose(t, m, "a_stat")
	if len(res.Open) == 0 {
		t.Error("the failed block should prevent sign-off")
	}
	bad := nodeOut(t, p.Dir, "us_stat/reserve/block=a_term")
	if !strings.Contains(bad.NotComputed, "holdings_a_term.csv") {
		t.Errorf("failed block reserve: %+v", bad)
	}
	total := 0.0
	for _, block := range []string{"a_ulsg", "a_wl"} {
		node := "us_stat/reserve/block=" + block
		g, w := scalar(t, p.Dir, node), scalar(t, base.p.Dir, node)
		if g != w || g <= 0 {
			t.Errorf("%s = %g, want %g", block, g, w)
		}
		total += g
	}
	entity := nodeOut(t, p.Dir, "us_stat/reserve_entity/entity=a")
	if len(entity.Scalars) != 1 || entity.Scalars[0].Value != total ||
		!slices.Contains(entity.Notes, "Sum of the blocks valued. Reserve unavailable for a_term.") {
		t.Errorf("entity reserve: %+v, want %g", entity, total)
	}
}

func TestStatutoryCloseRefusesOneCoupledRecord(t *testing.T) {
	run := func(t *testing.T, withRefusal bool) (*Period, *RunResult) {
		t.Helper()
		m, dir := twoEntities(t)
		write(t, filepath.Join(dir, "financials.yaml"), "format_version: 3\ninvestment_income: asset_portfolio\ninitial_surplus: 0\n")
		m.Financials = filepath.Join(dir, "financials.yaml")
		write(t, filepath.Join(dir, "a/valuation.yaml"), "format_version: 1\nbasis: ../custom_stat\nentities: [a]\nhorizon_years: 3\ncloses: closes\n")
		if err := os.Mkdir(filepath.Join(dir, "custom_stat"), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "custom_stat/plan.yaml"), "format_version: 1\nregime: us_stat\nscope: {line: [a_ulsg]}\nsteps:\n"+
			"  - {id: run, kind: run, per: block}\n")
		write(t, filepath.Join(dir, "ul_coupled.yaml"), "format_version: 2\nextends: ../vm20/ulsg.yaml\nbasis_name: ul_coupled\n"+
			"universal_life:\n"+
			"  crediting:\n    renewal: {tenor: ~, earned_rate: portfolio}\n  secondary_guarantees:\n"+
			"    - {name: shadow, kind: shadow_account, to_age: 48, credited_rate_by_policy_year: [0.04], negative_balance_rate: 0.05, coi: {table: ../../ulsg_coi.csv}, catch_up: not_allowed}\n")
		base := strings.Split(strings.TrimSpace(readText(t, "../../testdata/us_stat/fixture_ul.csv")), "\n")
		// The survivor was already older than the guarantee age at issue.
		survivor := strings.Replace(base[3], ",F,40,", ",F,55,", 1)
		body := base[0] + "\n" + survivor + "\n"
		if withRefusal {
			refused := strings.Replace(base[1], "2018-03-01", "2011-03-01", 1)
			body = base[0] + "\n" + refused + "\n" + survivor + "\n"
		}
		write(t, filepath.Join(dir, "inforce/coupled.csv"), body)
		proj := filepath.Join(dir, "projection.yaml")
		p := readText(t, proj)
		p = strings.Replace(p, "inforce: ../../us_stat/fixture_vm20_ulsg.csv", "inforce: inforce/coupled.csv", 1)
		p = strings.Replace(p, "assumptions: ../vm20/ulsg.yaml", "assumptions: ul_coupled.yaml\n    reserves: ../../us_stat/fixture_reserves.yaml", 1)
		write(t, proj, p)
		_, close, res := firstClose(t, m, "a_stat")
		if len(res.Open) > 0 {
			t.Errorf("close requirements: %v", res.Open)
		}
		return close, res
	}
	_, base := run(t, false)
	close, got := run(t, true)
	projected := func(res *RunResult) *projection.Aggregate {
		t.Helper()
		const node = "us_stat/run/block=a_ulsg"
		solved, _ := res.Report.Output(node + "/solve/block=a_ulsg")
		if r, _ := solved.(*compile.Result); r == nil || r.Solve == nil || !r.Solve.Settled {
			t.Fatalf("missing settled coupled solve: %+v", solved)
		}
		out, ok := res.Report.Output(node)
		if !ok {
			t.Fatalf("missing coupled block run %s", node)
		}
		r := out.(*compile.Result)
		values := r.Lines["a_ulsg"]
		if r.NotComputed != "" || len(values) != 1 || values[0].Total().Records != 1 {
			t.Fatalf("coupled block run: %s, values %+v", r.NotComputed, values)
		}
		return values[0].Total()
	}
	want, result := projected(base), projected(got)
	if want.OpeningReserve <= 0 || !reflect.DeepEqual(result, want) {
		t.Errorf("coupled survivor's projection differs: opening reserve %g, want %g", result.OpeningReserve, want.OpeningReserve)
	}
	t.Logf("survivor's coupled opening reserve %.12f in both closes", want.OpeningReserve)
	const reason = "1 universal life record issued 2011-03-01 is not valued: Actuarigo does not value this shadow account charge or credit design."
	if !slices.Contains(informationLines(t, close), reason) {
		t.Errorf("missing shadow account refusal: %v", informationLines(t, close))
	}
}
