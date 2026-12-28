package drift

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// cellScenarios are scenario files with the tenors and indexes the test
// products read.
var cellScenarios = sync.OnceValues(func() (o assumptions.LoadOptions, err error) {
	r, err := scenarios.LoadInterestRates(filepath.Join("../../testdata", "golden/inputs/interest_scenarios_3.yaml"))
	if err != nil {
		return o, err
	}
	l, err := scenarios.LoadIndexLevels(filepath.Join("../../testdata", "golden/inputs/index_scenarios.yaml"))
	o.InterestRates, o.IndexLevels = &r, &l
	return o, err
})

// blankCell reports the error a record gives whose cell is blank in the
// in-force column the file at path reads a number from (column cell), with
// no value given for a blank one; nil: it runs on.
func blankCell(t *testing.T, path string, product string) error {
	t.Helper()
	o, err := cellScenarios()
	if err != nil {
		t.Fatal(err)
	}
	o.Blocks = projection.ProductBlocks(product)
	basis, err := assumptions.LoadBasisWith(path, o)
	if err != nil {
		t.Fatal(err)
	}
	p := assumptions.Policy{Sex: assumptions.Male, IssueAge: 60, Attrs: map[string]string{"cell": ""}}
	if err := assumptions.AttributeUsesOf(basis).Check(p); err != nil {
		return err
	}
	if _, err := basis.For(p); err != nil && strings.Contains(err.Error(), "attribute cell") {
		return err
	}
	return nil
}

// stopsOnBlankCell are the numbers where a record whose in-force cell is
// blank stops the run, named, unless the file gives a value for a blank
// cell: what the page offers ("Stop the run and list them") and saves.
// They are the numbers inside a block that varies by policy, a rider and
// a guarantee, and the keys whose blank is none or another input's value.
// Every other number runs such a record at its blank.
var stopsOnBlankCell = strings.Fields(`
account_value.contract.glwb.benefit_base_bonus_months
account_value.contract.glwb.benefit_base_bonus_pct
account_value.contract.glwb.efficiency
account_value.contract.glwb.fee_pct
account_value.contract.glwb.fee_years
account_value.contract.glwb.utilization_by_policy_year
account_value.contract.market_value_adjustment.cap
account_value.contract.market_value_adjustment.floor
account_value.contract.market_value_adjustment.market_rate.rate
account_value.contract.market_value_adjustment.market_rate.scalar
account_value.contract.market_value_adjustment.market_rate.spread
account_value.crediting.ceiling
account_value.crediting.floor
account_value.crediting.guarantee_months
account_value.crediting.renewal.rate
account_value.crediting.renewal.scalar
account_value.crediting.renewal.spread
account_value.crediting.stub.rate
account_value.crediting.stub.scalar
account_value.crediting.stub.spread
commissions.items[].from_policy_year
commissions.items[].to_policy_year
dividends.terminal_dividend_scalar
expenses.items[].from_policy_year
expenses.items[].to_policy_year
fixed_indexed_annuity.contract.market_value_adjustment.period_months
fixed_indexed_annuity.contract.market_value_adjustment.reference_rate
fixed_indexed_annuity.strategies[].cap_by_policy_year
fixed_indexed_annuity.strategies[].ceiling
fixed_indexed_annuity.strategies[].credit_by_policy_year
fixed_indexed_annuity.strategies[].floor
fixed_indexed_annuity.strategies[].index.dividend_yield
fixed_indexed_annuity.strategies[].monthly_cap_by_policy_year
fixed_indexed_annuity.strategies[].option_budget_pct_by_policy_year
fixed_indexed_annuity.strategies[].renewal.limit
fixed_indexed_annuity.strategies[].spread
fixed_indexed_annuity.strategies[].spread_by_policy_year
fixed_indexed_annuity.strategies[].term_months
fixed_indexed_annuity.strategies[].trigger_level
fixed_indexed_annuity.strategies[].trigger_rate_by_policy_year
indexed_universal_life.charges.guaranteed.pct_of_av_annual
indexed_universal_life.charges.guaranteed.per_1000_face_monthly_by_policy_year
indexed_universal_life.charges.guaranteed.per_premium_charge
indexed_universal_life.charges.guaranteed.policy_fee_monthly
indexed_universal_life.charges.guaranteed.premium_load_by_policy_year
indexed_universal_life.charges.guaranteed.premium_load_excess_by_policy_year
indexed_universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year
indexed_universal_life.deficit_interest_rate
lapse.dynamic.cap
lapse.dynamic.floor
lapse.dynamic.market_rate.rate
lapse.dynamic.market_rate.scalar
lapse.dynamic.market_rate.spread
lapse.dynamic.sensitivity
lapse.when_guaranteed_zero_av_by_policy_year
mortality.improvement.base_year
mortality.improvement.last_year
mortality.improvement.rate
mortality.improvement.years
policy_loans.credited_rate_on_collateral
post_level_term.art_modal_factors.annual
post_level_term.art_modal_factors.monthly
post_level_term.art_policy_fee_annual
post_level_term.art_premium_per_1000.start_age
post_level_term.level_policy_fee_annual
premium.modal_factors.annual
premium.modal_factors.monthly
premium.modal_factors.quarterly
riders[].claim_cost_per_1000.scalar
riders[].claim_rate.scalar
riders[].commission_pct_of_premium
riders[].expense_pct_of_premium
riders[].incidence.scalar
riders[].mortality.scalar
riders[].premium_pct_of_base_premium
riders[].premium_per_1000.scalar
riders[].premium_years
riders[].term_years
riders[].to_age
universal_life.charges.guaranteed.pct_of_av_annual
universal_life.charges.guaranteed.per_1000_face_monthly_by_policy_year
universal_life.charges.guaranteed.per_premium_charge
universal_life.charges.guaranteed.policy_fee_monthly
universal_life.charges.guaranteed.premium_load_by_policy_year
universal_life.charges.guaranteed.premium_load_excess_by_policy_year
universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year
universal_life.deficit_interest_rate
universal_life.secondary_guarantees[].interest_rate
universal_life.secondary_guarantees[].negative_balance_rate
universal_life.secondary_guarantees[].per_1000_face_monthly_by_policy_year
universal_life.secondary_guarantees[].premium_load_by_policy_year
`)
