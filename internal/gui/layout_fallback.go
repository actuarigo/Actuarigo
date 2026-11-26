package gui

// The mechanical fallback: the layout of a product without one of its own
// (productLayouts), from the form's sections as they were (sectionFor,
// blockFor, pageOrder) mapped onto the groups by a fixed table
// (fallbackGroup), every field the product takes shown. Each product's own
// layout spec (SPEC_38b-38j) removes the product from fallbackProducts;
// the one that empties it deletes this file, Sections' role in the form
// and the rules below.

import (
	"slices"
	"strings"
)

// fallbackProducts are the product types the fallback draws: none, since
// SPEC_38j. The fallback still draws a file with no product ("").
var fallbackProducts = []string{}

// fallbackGroup is the page section each form section goes to. Expenses
// and commissions splits: the expenses' rows to Expenses, the
// commissions' to Commissions.
var fallbackGroup = map[string]string{
	"General": secModeling, "Mortality": secMortality, "Lapse": secLapse,
	"Premiums": secPremiums, "Benefits": secFeatures, "Contract": secFeatures,
	"Account value": secCrediting, "Riders and guarantees": secRiders,
	"Expenses and commissions": secExpenses, "Advanced": secModeling,
}

// fallbackLayout lays out every field a product takes ("": every field) by
// its section and block, in page order. A feature's chunk sits at its
// first field in its home section and holds the feature's fields that
// follow it there; its fields elsewhere are shown while it is on.
func fallbackLayout(product string) *pageLayout {
	var fs []assumptionField
	for _, f := range assumptionFields {
		if f.appliesTo(product) {
			fs = append(fs, f)
		}
	}
	slices.SortStableFunc(fs, func(a, b assumptionField) int { return a.Order - b.Order })
	byName := map[string]feature{}
	for _, ft := range features {
		byName[ft.Name] = ft
	}
	home := func(ft feature) string {
		switch {
		case ft.Home != "":
			return ft.Home
		case ft.List:
			return "Riders and guarantees"
		}
		for _, f := range fs {
			if f.Feature == ft.Name {
				return f.Section
			}
		}
		return ""
	}
	blocks := map[string][]layoutBlock{}
	anchored := map[string]bool{}
	var cur *layoutBlock
	var curKey string
	var chunk *layoutItem
	add := func(sec, heading string, it layoutItem) {
		g := fallbackGroup[sec]
		key := sec + "|" + heading
		if cur == nil || curKey != key {
			blocks[g] = append(blocks[g], layoutBlock{Heading: heading, Advanced: sec == advanced})
			cur, curKey, chunk = &blocks[g][len(blocks[g])-1], key, nil
		}
		cur.Items = append(cur.Items, it)
		if it.Kind == itemFeature {
			chunk = &cur.Items[len(cur.Items)-1]
		} else {
			chunk = nil
		}
	}
	for _, f := range fs {
		ft, owned := byName[f.Feature]
		if f.Pick != "" || owned && ft.Pick != "" {
			continue // in its kinds' rows (expensesOn, commissionsSection)
		}
		heading := f.Block
		if heading == "" {
			heading = f.Section
		}
		switch {
		case !owned:
			add(f.Section, heading, field(f.Key))
		case chunk != nil && chunk.Feature == ft.Name && curKey == f.Section+"|"+heading:
			chunk.Items = append(chunk.Items, field(f.Key))
			cur.Items[len(cur.Items)-1] = *chunk
		case !anchored[ft.Name] && home(ft) == f.Section:
			anchored[ft.Name] = true
			add(f.Section, heading, pageSwitch(ft.Name, field(f.Key)))
		default:
			add(f.Section, heading, field(f.Key).when(&shownWhen{Feature: ft.Name}))
		}
	}
	// A feature with no field in its home section: its switch there, first.
	for _, ft := range features {
		if anchored[ft.Name] || ft.Pick != "" || ft.Page != "" || !slices.ContainsFunc(fs, func(f assumptionField) bool { return f.Feature == ft.Name }) {
			continue
		}
		g := fallbackGroup[home(ft)]
		blocks[g] = append([]layoutBlock{{Heading: home(ft), Items: []layoutItem{pageSwitch(ft.Name)}}}, blocks[g]...)
	}
	// The expenses' and commissions' kinds, as groups of rows.
	takes := func(list string) bool {
		for _, p := range picks {
			if p.List != list {
				continue
			}
			if p.Feature != "" && slices.ContainsFunc(fs, func(f assumptionField) bool { return f.Feature == p.Feature }) {
				return true
			}
			if slices.ContainsFunc(fs, func(f assumptionField) bool { return slices.Contains(p.Keys, f.Key) }) {
				return true
			}
		}
		return false
	}
	if takes("expenses") {
		blocks[secExpenses] = append(blocks[secExpenses], expensesOn(product, true).Blocks...)
	}
	if takes("commissions") {
		blocks[secCommissions] = append(blocks[secCommissions], commissionsSection(product, nil).Blocks...)
	}
	var secs []layoutSection
	for _, s := range sectionInfo {
		if len(blocks[s.ID]) > 0 {
			secs = append(secs, section(s.ID, blocks[s.ID]...))
		}
	}
	return &pageLayout{Sections: pageSections(product, secs...)}
}

// Sections are the fallback's sections, in their fixed order: today's
// form's, mapped onto the groups (fallbackGroup). The product page's
// Reinsurance and In-force file stay sections of their own after the
// groups.
var Sections = []string{
	"General", "Mortality", "Lapse", "Premiums", "Benefits", "Account value", "Contract",
	"Riders and guarantees", "Reinsurance", "In-force file", "Expenses and commissions", "Advanced",
}

// productBlocks are the blocks whose keys are a product's contract terms.
var productBlocks = []string{"account_value", "universal_life", "fixed_indexed_annuity", "interest_sensitive_whole_life", "indexed_universal_life"}

// sectionFor places a key in a section, by the rules of the GUI rewrite
// spec (SPEC_gui_frontend 1.2), used again for keys that arrive from
// other branches.
func sectionFor(key string) string {
	top, _, _ := strings.Cut(key, ".")
	switch {
	case key == "basis_name" || key == "discount_rate" || key == "lapse_at_horizon":
		return "General"
	case suffixIs(key, "interest_scenarios", "index_scenarios", "scenario"):
		return "Advanced" // named in the projection now (PR #43)
	case top == "mortality", key == "post_level_term.deterioration_effectiveness", key == "post_level_term.deterioration_method",
		key == "post_level_term.flat_multiple", key == "post_level_term.excess_lapse_reference":
		return "Mortality"
	case top == "lapse", top == "paid_up_lapse", strings.HasPrefix(key, "lapse_"), strings.HasPrefix(key, "paid_up_lapse"),
		top == "dynamic_lapse", suffixIs(key, "lapse_when_guaranteed_zero_av_by_policy_year", "lapse_scalar_while_guaranteed"),
		key == "post_level_term.shock_lapse_per_jump_ratio", key == "post_level_term.shock_lapse_max", key == "post_level_term.jump_ratio_lapse",
		key == "post_level_term.shock_lapse_by_jump_ratio", key == "post_level_term.shock_lapse_basis":
		return "Lapse"
	case top == "premium", top == "post_level_term", strings.HasPrefix(key, "rpu_"), strings.HasPrefix(key, "eti_"),
		suffixIs(key, "premium_type", "premium_persistency_by_policy_year", "premium_stop_age"):
		return "Premiums"
	case top == "death_benefit", top == "cash_values", top == "endowment",
		suffixIs(key, "corridor", "maturity_age", "death_benefit_fund_factor"):
		return "Benefits"
	case top == "riders", top == "policy_loans", top == "dividends",
		suffixIs(key, "secondary_guarantees", "test_frequency", "glwb") || strings.Contains(key, ".glwb."):
		return "Riders and guarantees"
	case top == "expenses", top == "commissions", strings.Contains(key, ".commissions_on_premium."):
		return "Expenses and commissions"
	case strings.Contains(key, ".minimum_cash_value"):
		return "Account value" // under Guaranteed minimum, after the crediting floor
	case key == "fixed_indexed_annuity.rider_fee_pct_of_av":
		return "Contract" // with the policy fee, under Fees
	case strings.Contains(key, "surrender_charge"), suffixIs(key, "market_value_adjustment", "free_withdrawal", "annuitization_rate",
		"partial_withdrawal_by_policy_year", "policy_fee", "surrender_value_factor_while_paying", "rpu_on_lapse"),
		strings.Contains(key, ".minimum_cash_value"), strings.Contains(key, ".contract."):
		return "Contract"
	case slices.Contains(productBlocks, top):
		// Crediting, COI, charges, strategies and the rest of a product's
		// own terms.
		return "Account value"
	}
	return "Advanced"
}

// orderFields numbers the fields for the page: by section, in the fixed
// order; within a section the keys pageOrder lists first, in its order, then
// the rest as the table lists them (the file's order, which saving keeps).
func orderFields(fields []assumptionField) {
	for i := range fields {
		f := &fields[i]
		f.Order = (slices.Index(Sections, f.Section)+1)*10000 + 1000 + i
		if j := slices.Index(pageOrder[f.Section], f.Key); j >= 0 {
			f.Order = (slices.Index(Sections, f.Section)+1)*10000 + j
		}
	}
}

// pageOrder is the order of the page within a section, where it is not
// the file's: simplest first, each optional block after what it changes.
// Mortality: the table, its projection (improvement), the scale and
// addition, then the conversion. Lapse: the rates, scale and addition, their
// shape, the paid-up surrenders, dynamic lapse last. Account value and
// Contract (FDA, FIA): credited rate, guaranteed minimum, surrender
// charges, withdrawals, annuitization, fees, MVA.
var pageOrder = map[string][]string{
	"Mortality": {"mortality.table", "mortality.improvement", "mortality.scalar", "mortality.additive", "mortality.monthly_conversion",
		"post_level_term.deterioration_effectiveness", "post_level_term.deterioration_method", "post_level_term.flat_multiple",
		"post_level_term.excess_lapse_reference"},
	"Lapse": {"lapse.rates_by_policy_year", "lapse.rates_table", "lapse.scalar", "lapse.additive", "lapse.skew_by_policy_year",
		"lapse.when_guaranteed_zero_av_by_policy_year", "lapse.scalar_while_guaranteed",
		"post_level_term.shock_lapse_by_jump_ratio", "post_level_term.shock_lapse_basis",
		"post_level_term.shock_lapse_per_jump_ratio", "post_level_term.shock_lapse_max", "post_level_term.jump_ratio_lapse",
		"lapse.monthly_conversion", "lapse.on_due_date",
		"paid_up_lapse.rates_by_policy_year", "paid_up_lapse.scalar", "paid_up_lapse.additive",
		"lapse.dynamic"},
	"Account value": {"account_value.crediting", "account_value.contract.minimum_cash_value.premium_pct", "account_value.contract.minimum_cash_value.rate",
		"account_value.contract.minimum_cash_value.annual_fee",
		"fixed_indexed_annuity.strategies", "fixed_indexed_annuity.default_premium_allocation", "fixed_indexed_annuity.contract.minimum_cash_value.premium_pct",
		"fixed_indexed_annuity.contract.minimum_cash_value.rate", "fixed_indexed_annuity.contract.minimum_cash_value.annual_fee",
		// IUL: its strategies first, as an FIA's; the charges together.
		"indexed_universal_life.strategies", "indexed_universal_life.default_premium_allocation"},
	"Contract": {"account_value.contract.surrender_charge_by_policy_year", "account_value.contract.free_withdrawal",
		"account_value.contract.free_withdrawal_on_full_surrender", "account_value.contract.partial_withdrawal_by_policy_year", "account_value.contract.partial_withdrawal_table", "account_value.contract.annuitization_rate",
		"account_value.contract.policy_fee", "account_value.contract.market_value_adjustment",
		"fixed_indexed_annuity.contract.surrender_charge_by_policy_year", "fixed_indexed_annuity.contract.free_withdrawal",
		"fixed_indexed_annuity.contract.free_withdrawal_on_full_surrender", "fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", "fixed_indexed_annuity.contract.partial_withdrawal_table", "fixed_indexed_annuity.contract.annuitization_rate",
		"fixed_indexed_annuity.contract.policy_fee", "fixed_indexed_annuity.rider_fee_pct_of_av"},
	"Expenses and commissions": {"expenses.per_policy_annual", "expenses.pct_of_premium", "expenses.pct_of_av", "expenses.premium_tax",
		"expenses.acquisition.per_policy", "expenses.acquisition.per_1000_face", "expenses.acquisition.pct_of_first_year_premium", "expenses.inflation"},
}

// blockFor is the sub-heading of an account value product's own keys
// (Account value and Contract), "" for the rest.
func blockFor(key string) string {
	top, _, _ := strings.Cut(key, ".")
	switch {
	case !slices.Contains(productBlocks, top):
		return ""
	case suffixIs(key, "crediting", "accumulation_rate"):
		return "Credited rate"
	case suffixIs(key, "strategies", "default_premium_allocation"):
		return "Index strategies"
	case strings.Contains(key, ".minimum_cash_value."), key == "interest_sensitive_whole_life.guaranteed_rate":
		return "Guaranteed minimum"
	case strings.Contains(key, ".coi."), suffixIs(key, "nar_discount_rate"):
		return "Cost of insurance"
	case strings.Contains(key, ".charges."), suffixIs(key, "premium_load_by_policy_year", "policy_fee_monthly", "pct_of_fund_annual", "charge_source", "zero_av_charges", "deficit_interest_rate"):
		return "Charges"
	case top == "interest_sensitive_whole_life" && (suffixIs(key, "increase", "conversion") || strings.Contains(key, ".pua_")):
		return "Excess interest"
	case !strings.HasPrefix(key, "account_value.") && !strings.HasPrefix(key, "fixed_indexed_annuity."):
		return ""
	case suffixIs(key, "surrender_charge_by_policy_year"):
		return "Surrender charges"
	case suffixIs(key, "free_withdrawal", "free_withdrawal_on_full_surrender", "partial_withdrawal_by_policy_year"):
		return "Free withdrawals and partial withdrawals"
	case suffixIs(key, "annuitization_rate", "future_premium_rate_guarantee"), strings.Contains(key, ".annuitization_purchase."):
		return "Annuitization"
	case suffixIs(key, "policy_fee", "rider_fee_pct_of_av"):
		return "Fees"
	case suffixIs(key, "market_value_adjustment"):
		return "Market value adjustment"
	}
	return ""
}
