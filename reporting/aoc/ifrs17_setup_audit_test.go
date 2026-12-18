package aoc

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// A $50,000 whole life policy with no projected deaths or lapses provides
// $50,000 of death cover per month. The first close's future units are
// $50,000 × 24 = $1,200,000 at a flat zero curve. With $100 per month and no
// outgo, CSM starts at $100 received plus $2,400 future. The next close
// releases $2,500 × 3 / (3 + 24) = $277.78 for three months of coverage.
func TestAuditIFRS17ZeroMortalityCoverageUnits(t *testing.T) {
	c := newCSMChain(t, false, func(t *testing.T, d string) {
		write(t, filepath.Join(d, "projection.yaml"), `valuation_date: 2026-01-31
horizon_years: 10
time_step: monthly
valuations: [{name: ifrs17, file: valuations/ifrs17.yaml}]
structure: {entities: entities.yaml, blocks: blocks.yaml}
lines_of_business:
  - {name: wl, product: whole_life, inforce: inforce/wl.csv, inforce_layout: inforce/life_layout.yaml, assumptions: assumptions/wl.yaml}
`)
		write(t, filepath.Join(d, "blocks.yaml"), "blocks: [{name: general, entity: ifrs_co, fungibility: pooled, lines: [wl]}]\n")
		write(t, filepath.Join(d, "inforce", "wl.csv"), `id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort
W1,WL,M,51,2026-01-01,50000,0,1,monthly,49,100,N,,,N,,,,standard,nonsmoker,ifrs
`)
		write(t, filepath.Join(d, "assumptions", "wl.yaml"), `format_version: 2
basis_name: audit
discount_rate: 0.05
lapse: {rates_by_policy_year: [0]}
mortality: {table: ../../../../tables/USA_Mortality/2015_preneed_basic_alb.csv, scalar: 0}
`)
		write(t, filepath.Join(d, "valuations", "ifrs17.yaml"), `basis: ifrs17
first_valuation_date: 2026-01-31
horizon_years: 2
closes: closes
settings: {current_curve: ifrs_rf}
at_close:
  2026-01-31: {market: ../market/2026-01-31.yaml}
`)
		write(t, filepath.Join(d, "market", "2026-01-31.yaml"), `valuation_date: 2026-01-31
curves: [{name: ifrs_rf, source: test, values: {1m: 0, 1y: 0, 5y: 0}}]
`)
	})
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2})
	first := csvRows(t, filepath.Join(c.ps[0].Dir, compile.IFRS17GroupsFile))
	second := csvRows(t, filepath.Join(c.ps[1].Dir, compile.IFRS17GroupsFile))
	if len(first) != 1 || len(second) != 1 {
		t.Fatalf("cohort counts %d and %d, want one at each close", len(first), len(second))
	}
	for _, q := range []struct {
		row  map[string]string
		key  string
		want float64
	}{{first[0], "csm", 2500}, {first[0], "cu_future", 1200000},
		{second[0], "release", 2500.0 / 9}, {second[0], "insurance_revenue", 2500.0 / 9}} {
		if got := num(t, q.row[q.key]); math.Abs(got-q.want) > 0.005 {
			t.Errorf("%s = %.6f, want %.6f", q.key, got, q.want)
		}
	}
}
