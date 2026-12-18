package period

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/goccy/go-yaml"
)

func TestAF2ValuationLeavesOutTermReserveRefusals(t *testing.T) {
	run := func(mixed bool) (requirementsFile, *projection.Aggregate) {
		t.Helper()
		model, setup, dir := ebsFixture(t)
		root := filepath.Join(dir, "../../..")
		table := "tables/USA_Mortality/2017_cso_loaded_anb.csv"
		copyFile(t, filepath.Join("../..", table), filepath.Join(root, table))
		write(t, filepath.Join(dir, "term_reserve_basis.yaml"), `label: {valuation_basis: "Term NPR, unvetted", regulatory_regime: "US statutory"}
products:
  term:
    bands:
      - {name: V, issued_from: 2020-01-01, issued_to: 2099-12-31,
         mortality: ../../../tables/USA_Mortality/2017_cso_loaded_anb.csv,
         valuation_rate: {fixed: 0.045},
         options: {method: vm20_npr, table_age_basis: anb, policy_age_basis: anb}}
`)
		term := filepath.Join(dir, "term.yaml")
		write(t, filepath.Join(dir, "af_term.yaml"), readText(t, term)+`
cash_values:
  - {plan: SURRENDER, value: {pct_of_face: {by_policy_year: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0.1]}}}
  - {value: {pct_of_face: {by_policy_year: [0]}}}
riders:
  - {name: COVER, kind: term, life: insured, term_years: 20, premium_years: 1, premium_pct_of_base_premium: 0.1}
`)
		projectionPath := filepath.Join(dir, "projection.yaml")
		raw := readText(t, projectionPath)
		// The line is reinsured (modco, which reads the reserve), so the EBS
		// valuation projects it on its own reserve_method and that method's
		// refusals apply; an EBS valuation holds no reserve for a line
		// without such a treaty.
		raw = strings.Replace(raw, "asset_portfolios:\n", "  - {name: af_term, product: term, inforce: inforce/af_term.csv, inforce_layout: inforce/af_term_layout.yaml, assumptions: af_term.yaml, reinsurance: deal_7.yaml, reserve_method: us_stat, statutory_basis: term_reserve_basis.yaml}\nasset_portfolios:\n", 1)
		write(t, projectionPath, raw)
		blocks := filepath.Join(dir, "blocks.yaml")
		write(t, blocks, strings.Replace(readText(t, blocks), "lines: [term, wl]}", "lines: [term, wl, af_term]}", 1))
		layout := readText(t, filepath.Join(dir, "inforce/layout.yaml"))
		write(t, filepath.Join(dir, "inforce/af_term_layout.yaml"), layout+"  riders: {column: riders}\n")
		path := filepath.Join(dir, "inforce/term.csv")
		lines := strings.Split(readText(t, path), "\n")
		healthy := strings.Replace(lines[2], ",10,,standard", ",20,,standard", 1)
		raw = lines[0] + ",riders\n" + healthy + ",\n"
		if mixed {
			raw += strings.Replace(healthy, "T10_F45_M,T10", "AF2_CASH,SURRENDER", 1) + ",\n"
			raw += strings.Replace(healthy, "T10_F45_M", "AF2_RIDER", 1) + ",COVER=10000\n"
		}
		write(t, filepath.Join(dir, "inforce/af_term.csv"), raw)
		folder := open(t, setup, model)
		p, err := folder.New(model, "2026-01-31", "")
		if err != nil {
			t.Fatal(err)
		}
		result, err := p.Run(context.Background())
		if err != nil || len(result.Open) > 0 || len(result.Failed) > 0 {
			t.Fatalf("close did not value the healthy record: %+v (%v)", result, err)
		}
		var requirements requirementsFile
		if err := yaml.Unmarshal([]byte(readText(t, filepath.Join(p.Dir, RequirementsFile))), &requirements); err != nil {
			t.Fatal(err)
		}
		var line *projection.Aggregate
		for _, node := range result.Report.Nodes {
			if !strings.HasPrefix(node.ID, "lcf/af_term/scenario=0") {
				continue
			}
			output, ok := result.Report.Output(node.ID)
			if !ok {
				continue
			}
			if value, ok := output.(*compile.Result); ok && value.Line != nil {
				if line != nil {
					t.Fatal("more than one AF2 Term line output")
				}
				line = value.Line.Total()
			}
		}
		if line == nil || line.Records != 1 || line.OpeningReserve <= 0 {
			t.Fatalf("expected a positive opening reserve for the single eligible record, got %+v", line)
		}
		if err := p.Sign("A. Actuary"); err != nil {
			t.Fatal(err)
		}
		return requirements, line
	}
	_, healthy := run(false)
	requirements, mixed := run(true)
	if !reflect.DeepEqual(mixed, healthy) {
		t.Fatal("the valued line aggregate differs from the healthy-record control")
	}
	for _, expected := range []struct{ method, feature string }{
		{"VM-20 net premium reserve", "cash surrender values"},
		{"US statutory reserve", "an attached term rider"},
	} {
		reason := "Actuarigo has no " + expected.method + " for term life with " + expected.feature
		note := "1 term life record issued 2021-07-01 is not valued: " + reason + "."
		notes, count := 0, 0
		for _, e := range requirements.Entries {
			if e.Kind == "not_valued" && e.Text == note {
				notes++
			}
		}
		for _, row := range requirements.Records {
			for _, refused := range row.NotValued {
				if refused.Reason == reason {
					count += refused.Count
				}
			}
		}
		if notes != 1 || count != 1 {
			t.Errorf("%s: %d notes, %d records; want one each", expected.feature, notes, count)
		}
	}
}
