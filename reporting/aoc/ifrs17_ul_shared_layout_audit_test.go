package aoc

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/period"
)

func TestAuditIFRS17SharedUniversalLifeLayout(t *testing.T) {
	// Three separate in-force files have the same columns and share a
	// format. Only the column mapping is shared; the policies are distinct.
	// Each block has one cohort and the layout is not a financial input.
	// Like byte-identical layout copies for each product, one shared
	// layout must allow both January and April to run and sign, with the
	// same results as the copies give.
	shared := sharedULLayoutChain(t, false)
	copies := sharedULLayoutChain(t, true)
	for _, name := range []string{"ifrs17_cohorts.csv", "ifrs17_statement.csv", "ifrs17_reconciliation.csv", "ifrs17_disclosures.csv", period.MovementsFile} {
		a, errA := os.ReadFile(filepath.Join(shared.ps[1].Dir, name))
		b, errB := os.ReadFile(filepath.Join(copies.ps[1].Dir, name))
		if errA != nil || errB != nil {
			t.Fatalf("April %s: shared layout %v, layout copies %v", name, errA, errB)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("April %s differs between one shared layout and a copy for each product:\nshared:\n%s\ncopies:\n%s", name, a, b)
		}
	}
}

// sharedULLayoutChain runs and signs January and April on three universal
// life products reading one layout file, or with copies a byte-identical
// copy of it for each product.
func sharedULLayoutChain(t *testing.T, copies bool) *csmChain {
	t.Helper()
	c := newCSMChain(t, false, func(t *testing.T, dir string) {
		for path, body := range map[string]string{
			"projection.yaml": `valuation_date: 2026-01-31
horizon_years: 1
time_step: monthly
cash_flow_timing: 0.5
valuations:
- name: ifrs17
  file: valuations/ifrs17.yaml
structure:
  entities: entities.yaml
  blocks: blocks.yaml
lines_of_business:
- name: level
  product: ul
  inforce: level.csv
  inforce_layout: shared_layout.yaml
  assumptions: level.yaml
- name: increasing
  product: ul
  inforce: increasing.csv
  inforce_layout: shared_layout.yaml
  assumptions: increasing.yaml
- name: guaranteed
  product: ul
  inforce: guaranteed.csv
  inforce_layout: shared_layout.yaml
  assumptions: guaranteed.yaml
`,
			"entities.yaml": `format_version: 1
entities: [{name: life_co, year_end: 12-31}]
`,
			"blocks.yaml": `format_version: 1
blocks:
- name: level
  entity: life_co
  fungibility: pooled
  lines:
  - level
- name: increasing
  entity: life_co
  fungibility: pooled
  lines:
  - increasing
- name: guaranteed
  entity: life_co
  fungibility: pooled
  lines:
  - guaranteed
`,
			"shared_layout.yaml": `name: UL audit
file:
  type: delimited
  delimiter: ','
  header: true
fields:
  id:
    column: id
  plan_code:
    column: plan_code
  sex:
    column: sex
  issue_age:
    column: issue_age
  issue_date:
    column: issue_date
    date_format: YYYY-MM-DD
  face:
    column: face
  policy_count:
    column: policy_count
  premium_mode:
    column: premium_mode
  pay_years:
    column: pay_years
  modal_premium:
    column: modal_premium
  account_value:
    column: account_value
  credited_rate:
    column: credited_rate
  db_option:
    column: db_option
  loan_balance:
    column: loan_balance
  loan_rate:
    column: loan_rate
  premiums_paid:
    column: premiums_paid
`,
			"coi.csv": `issue_age,policy_year,rate
40,1,0
41,1,0
`,
			"mort.csv": `sex,issue_age,policy_year,rate
M,40,1,0.12
M,41,1,0.12
`,
			"surrender.csv": `issue_age,policy_year,rate
40,1,200
41,1,200
`,
			"market/2026-01-31.yaml": `format_version: 1
valuation_date: '2026-01-31'
curves:
- name: risk_free
  values:
    1m: 0.03
    1y: 0.03
`,
			"market/2026-04-30.yaml": `format_version: 1
valuation_date: '2026-04-30'
curves:
- name: risk_free
  values:
    1m: 0.04
    1y: 0.04
`,
			"level.csv": `id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,loan_balance,loan_rate,premiums_paid
level,AUD,M,40,2026-01-01,10000,100,monthly,2,300,6000,0,A,0,0,6500
`,
			"level.yaml": `format_version: 2
discount_rate: 0.03
mortality:
  table: mort.csv
lapse:
  rates_by_policy_year:
  - 0.12
expenses:
  items:
  - name: Maintenance
    counts_as: maintenance
    charged_on: per_policy
    rate: 12
  - name: Acquisition
    counts_as: acquisition
    charged_on: per_policy
    rate: 25
policy_loans:
  charged_rate: 0
  credited_rate_on_collateral: 0
universal_life:
  crediting:
    guarantee_months: 12
    stub:
      rate: 0
    issue:
      rate: 0
    renewal:
      rate: 0
  coi:
    table: coi.csv
  corridor: none
  maturity_age: 41
  surrender_charge_per_1000:
    table: surrender.csv
  charges:
    premium_load_by_policy_year:
    - 0.25
    policy_fee_monthly: 10
`,
			"increasing.csv": `id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,loan_balance,loan_rate,premiums_paid
increasing,AUD,M,40,2026-01-01,10000,100,monthly,2,300,6000,0,B,3000,0,6500
`,
			"increasing.yaml": `format_version: 2
discount_rate: 0.03
mortality:
  table: mort.csv
lapse:
  rates_by_policy_year:
  - 0.12
expenses:
  items:
  - name: Maintenance
    counts_as: maintenance
    charged_on: per_policy
    rate: 12
  - name: Acquisition
    counts_as: acquisition
    charged_on: per_policy
    rate: 25
policy_loans:
  charged_rate: 0
  credited_rate_on_collateral: 0
universal_life:
  crediting:
    guarantee_months: 12
    stub:
      rate: 0
    issue:
      rate: 0
    renewal:
      rate: 0
  coi:
    table: coi.csv
  corridor: none
  maturity_age: 41
  surrender_charge_per_1000:
    table: surrender.csv
  charges:
    premium_load_by_policy_year:
    - 0.25
    policy_fee_monthly: 10
`,
			"guaranteed.csv": `id,plan_code,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,credited_rate,db_option,loan_balance,loan_rate,premiums_paid
guaranteed,AUD,M,40,2026-01-01,10000,100,monthly,2,0,0,0,A,0,0,0
`,
			"guaranteed.yaml": `format_version: 2
discount_rate: 0.03
mortality:
  table: mort.csv
lapse:
  rates_by_policy_year:
  - 0.12
expenses:
  items:
  - name: Maintenance
    counts_as: maintenance
    charged_on: per_policy
    rate: 12
  - name: Acquisition
    counts_as: acquisition
    charged_on: per_policy
    rate: 25
policy_loans:
  charged_rate: 0
  credited_rate_on_collateral: 0
universal_life:
  crediting:
    guarantee_months: 12
    stub:
      rate: 0
    issue:
      rate: 0
    renewal:
      rate: 0
  coi:
    table: coi.csv
  corridor: none
  maturity_age: 41
  surrender_charge_per_1000:
    table: surrender.csv
  charges:
    premium_load_by_policy_year:
    - 0.25
    policy_fee_monthly: 10
  secondary_guarantees:
  - name: floor
    kind: specified_premium
    to_age: 42
    specified_premium_annual: 0
    catch_up: allowed
`,
			"valuations/ifrs17.yaml": `format_version: 1
basis: ifrs17
first_valuation_date: '2026-01-31'
horizon_years: 1
closes: closes
settings:
  current_curve: risk_free
  ra_mortality_shock: 0.25
at_close:
  '2026-01-31':
    market: ../market/2026-01-31.yaml
  '2026-04-30':
    market: ../market/2026-04-30.yaml
  '2026-07-31':
    market: ../market/2026-07-31.yaml
`,
		} {
			write(t, filepath.Join(dir, path), body)
		}
		if copies {
			layout, err := os.ReadFile(filepath.Join(dir, "shared_layout.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			model := filepath.Join(dir, "projection.yaml")
			raw, err := os.ReadFile(model)
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)
			for _, line := range []string{"level", "increasing", "guaranteed"} {
				write(t, filepath.Join(dir, line+"_layout.yaml"), string(layout))
				text = strings.Replace(text, "inforce: "+line+".csv\n  inforce_layout: shared_layout.yaml", "inforce: "+line+".csv\n  inforce_layout: "+line+"_layout.yaml", 1)
			}
			if strings.Contains(text, "shared_layout.yaml") {
				t.Fatal("the control still reads the shared layout")
			}
			write(t, model, text)
		}
	})
	c.closes(t, csmClose{date: "2026-01-31"}, csmClose{date: "2026-04-30"})
	return c
}
