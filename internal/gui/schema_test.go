package gui

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Every field has a section from the fixed list, a feature from the
// registry, a valid composite role, and a dependency on a real field; every
// composite has one base.
func TestSchemaConsistent(t *testing.T) {
	for _, err := range checkSchema(assumptionFields, Sections) {
		t.Error(err)
	}
	for _, f := range assumptionFields {
		if f.Name == "" {
			t.Errorf("%s has no name", f.Key)
		}
	}
}

// Every key a feature owns is a key of the document or a block the
// feature table lists for the feature's products.
func TestFeatureKeysAreBlocks(t *testing.T) {
	blocks := projection.FeatureBlocks()
	for _, ft := range features {
		for _, k := range ft.Keys {
			if strings.Contains(k, ".contract.") || strings.HasPrefix(k, "lapse.") {
				continue // the format version 2 keys (step 1.6)
			}
			fieldOrUnder := slices.ContainsFunc(assumptionFields, func(f assumptionField) bool { return f.Key == k || strings.HasPrefix(f.Key, k+".") })
			if !fieldOrUnder {
				t.Errorf("feature %s: %s is no field of the liability assumptions", ft.Name, k)
			}
			if b := fieldBlock(k); b != "" && !slices.Contains(blocks, b) {
				t.Errorf("feature %s: %s is in no block of the feature table", ft.Name, k)
			}
		}
		for _, p := range ft.Products {
			if !slices.Contains(projection.ProductTypes, p) {
				t.Errorf("feature %s: product %s", ft.Name, p)
			}
		}
	}
}

// The fallback's rules place the keys the spec names where it says.
func TestSectionRules(t *testing.T) {
	for key, want := range map[string]string{
		"basis_name": "General", "mortality.scalar": "Mortality", "lapse.scalar": "Lapse", "lapse.dynamic": "Lapse",
		"rpu_election": "Premiums", "rpu_basis": "Premiums", "rpu_min_premium_years": "Premiums", "premium.type": "Premiums", "post_level_term.art_premium_per_1000": "Premiums",
		"post_level_term.shock_lapse_max": "Lapse", "post_level_term.deterioration_effectiveness": "Mortality",
		"death_benefit": "Benefits", "cash_values": "Benefits", "endowment.maturity_pct_of_face": "Benefits", "universal_life.corridor": "Benefits",
		"universal_life.crediting": "Account value", "universal_life.coi.table": "Account value", "fixed_indexed_annuity.strategies": "Account value",
		"universal_life.charges.premium_load_by_policy_year": "Account value", "universal_life.zero_av_charges": "Account value",
		"account_value.contract.surrender_charge_by_policy_year": "Contract", "account_value.contract.market_value_adjustment": "Contract",
		"account_value.contract.free_withdrawal": "Contract", "account_value.contract.minimum_cash_value.rate": "Account value", "fixed_indexed_annuity.contract.policy_fee": "Contract",
		"riders": "Riders and guarantees", "universal_life.secondary_guarantees": "Riders and guarantees", "account_value.contract.glwb": "Riders and guarantees",
		"policy_loans.charged_rate": "Riders and guarantees", "dividends.method": "Riders and guarantees",
		"expenses.items":    "Expenses and commissions",
		"commissions.items": "Expenses and commissions", "commissions.chargebacks.base": "Expenses and commissions",
	} {
		if got := sectionFor(key); got != want {
			t.Errorf("%s: section %s, want %s", key, got, want)
		}
	}
	for _, f := range assumptionFields {
		if f.Key == "universal_life.zero_av_charges" && f.Feature != "secondary_guarantees" {
			t.Errorf("zero_av_charges feature %q", f.Feature)
		}
		if f.Key == "mortality.additive" && (f.Composite != "mortality" || f.Role != roleAdditive || f.Name != "Addition to the rate") {
			t.Errorf("mortality.additive: %+v", f)
		}
	}
}

// pageKeys are the section's keys in page order, for a product.
func pageKeys(section, product string) []string {
	fs := slices.Clone(assumptionFields)
	slices.SortStableFunc(fs, func(a, b assumptionField) int { return a.Order - b.Order })
	var out []string
	for _, f := range fs {
		if f.Section == section && f.appliesTo(product) {
			out = append(out, f.Key)
		}
	}
	return out
}

// The fallback's Mortality and Lapse sections keep their order
// (SPEC_gui_assumption_layout item 2) as fields are
// added: the table, its improvement, scale and addition, conversion; the
// lapse rates, scale and addition, their shape, paid-up surrenders, dynamic
// lapse last.
func TestDecrementOrder(t *testing.T) {
	for _, c := range []struct {
		section, product string
		want             []string
	}{
		{"Mortality", projection.ProductWholeLife, []string{"mortality.table", "mortality.improvement", "mortality.scalar", "mortality.additive", "mortality.monthly_conversion",
			"mortality.toward.table", "mortality.toward.weights", "mortality.toward.credibility", "mortality.toward.claims_duration",
			"mortality.toward.company_to", "mortality.toward.grade_to", "mortality.toward.margins", "mortality.toward.credibility_method",
			"mortality.toward.experience_date", "mortality.toward.table_date",
			"accidental_death_share"}},
		{"Mortality", projection.ProductTerm, []string{"mortality.table", "mortality.improvement", "mortality.scalar", "mortality.additive", "mortality.monthly_conversion",
			"post_level_term.deterioration_effectiveness", "post_level_term.deterioration_method", "post_level_term.flat_multiple",
			"post_level_term.excess_lapse_reference",
			"mortality.toward.table", "mortality.toward.weights", "mortality.toward.credibility", "mortality.toward.claims_duration",
			"mortality.toward.company_to", "mortality.toward.grade_to", "mortality.toward.margins", "mortality.toward.credibility_method",
			"mortality.toward.experience_date", "mortality.toward.table_date"}},
		{"Lapse", projection.ProductWholeLife, []string{"lapse.rates_by_policy_year", "lapse.rates_table", "lapse.scalar", "lapse.additive", "lapse.skew_by_policy_year", "lapse.monthly_conversion",
			"lapse.on_due_date", "paid_up_lapse.rates_by_policy_year", "paid_up_lapse.scalar", "paid_up_lapse.additive"}},
		{"Lapse", projection.ProductFDA, []string{"lapse.rates_by_policy_year", "lapse.rates_table", "lapse.scalar", "lapse.additive", "lapse.skew_by_policy_year", "lapse.monthly_conversion",
			"lapse.dynamic"}},
		{"Lapse", projection.ProductUL, []string{"lapse.rates_by_policy_year", "lapse.rates_table", "lapse.scalar", "lapse.additive", "lapse.skew_by_policy_year",
			"lapse.when_guaranteed_zero_av_by_policy_year", "lapse.scalar_while_guaranteed", "lapse.monthly_conversion", "lapse.dynamic"}},
	} {
		if got := pageKeys(c.section, c.product); !slices.Equal(got, c.want) {
			t.Errorf("%s (%s):\n got %v\nwant %v", c.section, c.product, got, c.want)
		}
	}
	for _, f := range assumptionFields {
		if f.Key == "lapse.dynamic" && (f.Section != "Lapse" || f.Composite != "") {
			t.Errorf("lapse.dynamic: section %q, composite %q: want Lapse, on its own", f.Section, f.Composite)
		}
	}
}

// Every checklist entry names fields (or a feature) of the Expenses and
// commissions section; the item lists and the maintenance scale are on
// the pages always, on no checklist entry.
func TestPicks(t *testing.T) {
	for _, p := range picks {
		if (len(p.Keys) == 0) == (p.Feature == "") {
			t.Errorf("pick %s: keys or a feature, not both", p.ID)
		}
		for _, k := range p.Keys {
			i := slices.IndexFunc(assumptionFields, func(f assumptionField) bool { return f.Key == k })
			if i < 0 || assumptionFields[i].Section != "Expenses and commissions" || assumptionFields[i].Pick != p.ID {
				t.Errorf("pick %s: %s is not a field it shows", p.ID, k)
			}
		}
	}
	for _, f := range assumptionFields {
		always := f.Key == expenseItemsKey || f.Key == commissionItemsKey
		if f.Section == "Expenses and commissions" && f.Pick == "" && f.Feature == "" && !always {
			t.Errorf("%s: in Expenses and commissions but on no checklist entry", f.Key)
		}
	}
}
