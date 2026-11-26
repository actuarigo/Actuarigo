package gui

// The fixed deferred annuity's page (SPEC_38a): its layout. Keys are under account_value. unless shown otherwise.

import (
	"errors"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// fdaPolicyholder are the GLWB's inner keys that are policyholder
// behaviour rather than the rider's terms.
var fdaPolicyholder = map[string]string{
	"utilisation_by_age": "Policyholder behaviour", "utilisation_by_policy_year": "Policyholder behaviour",
	"efficiency": "Policyholder behaviour", "lapse_factor_by_moneyness": "Policyholder behaviour",
}

// blankNone is the help line of an input whose blank means none.
const blankNone = "Blank: none."

// fdaLayout is the FDA's page.
var fdaLayout = pageLayout{
	Header: []layoutItem{field("basis_name")},
	Sections: pageSections(projection.ProductFDA,
		section(secFeatures, deferredFeatures(fdaContract, surrenderChargeRow(fdaContract), mvaRow(fdaContract), minimumCashValueRow(fdaContract))...),
		section(secPremiums, premiumsSection(projection.ProductFDA)...),
		section(secCrediting, creditingSection("account_value.crediting", nil, nil)...),
		section(secCharges, feesBlock(fdaContract)).titled("Fees"),
		mortalitySection(false),
		lapseSection(projection.ProductFDA),
		withdrawalsSection(fdaContract),
		annuitizationSection(fdaContract),
		commissionsSection(projection.ProductFDA, deferredCommissions(projection.ProductFDA)),
		expensesSection(projection.ProductFDA),
		deferredRidersSection(fdaContract),
		deferredValuationSection(fdaContract),
		section(secModeling, modelingBlock()),
	),
	NotOnPage: append([]notOnPage{
		{"account_value.interest_scenarios", "legacy: the scenario files are named in the projection"},
		{"account_value.scenario", "legacy: the projection picks the scenarios"},
	}, towardNotOnPage(projection.ProductFDA)...),
}

// The deferred annuities' blocks, shared by the FDA's page and the FIA's
// (layout_fia.go): c is the block holding the contract's terms, with its
// dot (fdaContract, fiaContract).

// fdaContract is the FDA's contract block.
const fdaContract = "account_value.contract."

// surrenderBlockKeys are the keys of What a surrender pays in the contract
// block c, in the block's order.
func surrenderBlockKeys(c string) []string {
	keys := []string{c + "surrender_charge_by_policy_year", c + "free_withdrawal", c + "free_withdrawal_on_full_surrender"}
	keys = append(keys, c+"market_value_adjustment")
	return append(keys, c+"minimum_cash_value.premium_pct", c+"minimum_cash_value.rate", c+"minimum_cash_value.annual_fee")
}

// feesBlock: the policy fee, the items in fees (an FIA's rider fee), the
// maturity age.
func feesBlock(c string, fees ...layoutItem) layoutBlock {
	items := []layoutItem{blankStart(c + "policy_fee").label("Policy fee").unitAs("$ / yr").varied().quiet().help("Per contract per year, taken off the account value. Blank: none.")}
	items = append(items, fees...)
	return layoutBlock{Heading: "Fees and maturity", Items: append(items,
		blankStart("maturity_age").label("Maturity age").unitAs("age").varied().quiet().help("The attained age at which the contract matures and its account value is paid. Blank: none."))}
}

// deferredPremiumType is a deferred annuity's premium type key.
func deferredPremiumType(product string) string {
	if product == projection.ProductFIA {
		return "fixed_indexed_annuity.premium_type"
	}
	return "account_value.premium_type"
}

// deferredCommissions: the trail commission with flexible premiums only.
func deferredCommissions(product string) map[string]*shownWhen {
	return map[string]*shownWhen{"trail": valueIs(deferredPremiumType(product), "flexible")}
}

// deferredRidersSection: Riders, the lifetime income riders under the
// glwb master switch, a list row each with a sub-page (riders/<n>). The
// MVA and the minimum cash value are rows of Product features.
func deferredRidersSection(c string) layoutSection {
	return section(secRiders, layoutBlock{Heading: "Lifetime income riders", Items: []layoutItem{
		masterChunk("glwb", layoutItem{Kind: itemField, Key: c + "glwb", BlankStart: true, Tags: fdaPolicyholder}.groups(widgetIncomeRiders)),
	}}).switched("glwb").listed()
}

// annuitizationKey is the Annuitization page's read-back
// (describeAnnuitization).
const annuitizationKey = "annuitization"

// annuitizationSection is Annuitization (UI01_4d, mockup
// fia_annuitization_page) over the contract block c: the annuitization
// rate and the read-back. An FDA's and an FIA's statutory valuation terms
// are on Valuation settings (deferredValuationSection, UI02_3b).
func annuitizationSection(c string) layoutSection {
	rate := c + "annuitization_rate"
	blocks := []layoutBlock{{Items: []layoutItem{field(rate).unitAs("rate / yr").varied().help("The share of contracts that annuitize each year")}}}
	return section(secAnnuitization, append(blocks, readBackBlock(annuitizationKey, rate))...)
}

// deferredValuationSection is an FDA's or an FIA's Valuation settings
// (UI02_3b) over the contract block c: the annuitization purchase basis
// (mortality, rate, current rates if better) and the rates guaranteed on
// future premiums, read only by the us_stat reserve (CARVM, AG33/AG35).
// The keys are where they are in the file; only the page showing them moved.
func deferredValuationSection(c string) layoutSection {
	return valuationSection(layoutBlock{
		Heading: "US statutory reserve (CARVM)",
		Note:    "Read only by the US statutory reserve; the projection does not read them.",
		Items: []layoutItem{
			field(c + "annuitization_purchase.mortality").tableFile().unitAs("table").quiet(),
			field(c + "annuitization_purchase.rate").unitAs("rate / yr").varied().quiet(),
			field(c + "annuitization_purchase.current_rates_if_better").toggle().quiet(),
			field(c + "future_premium_rate_guarantee").toggle().quiet(),
		}})
}

// describeAnnuitization is the Annuitization page's read-back, in the
// settled wording (annuitization is one fixed annual rate; the account
// value is paid out, no payout annuity is projected): "0.01 of contracts
// annuitize each year; their account value is paid out that month as an
// annuitization benefit. No payout annuity is projected."
func describeAnnuitization(req describeRequest) described {
	values, _ := req.Value.(map[string]any)
	r := &blockReader{values: values, product: req.Product}
	c := fiaContract
	if req.Product == projection.ProductFDA {
		c = fdaContract
	}
	var text []string
	switch x, err := r.number(c + "annuitization_rate"); {
	case errors.Is(err, errVaries):
		text = append(text, "The annuitization rate varies by policy; the annuitizing contracts' account value is paid out that month as an annuitization benefit.")
	case err != nil:
	case x == 0:
		text = append(text, "No contracts annuitize.")
	default:
		text = append(text, shareWord(x)+" of contracts annuitize each year; their account value is paid out that month as an annuitization benefit.")
	}
	if len(text) > 0 {
		text = append(text, "No payout annuity is projected.")
	}
	return described{Text: strings.Join(text, " "), Errors: emptyErrs(r.errs)}
}

// withdrawalsSection is Partial withdrawals (UI01_4d, mockup
// ul_withdrawals_page) over the block c (with its dot): one standard grid,
// the share of the account value withdrawn by policy year, varied by
// policy as any schedule; its toolbar's Import CSV makes the row the table
// file it names (SPEC_E2b, ratetable.go), clearing the table brings the
// grid back, never both keys (web/ratetable.js, the withdrawals widget).
// The table's own item is drawn only while searching. Then the page's
// read-back (describeWithdrawals).
func withdrawalsSection(c string) layoutSection {
	key, table := c+"partial_withdrawal_by_policy_year", c+"partial_withdrawal_table"
	return section(secWithdrawals,
		layoutBlock{Heading: "Withdrawals", Items: []layoutItem{masterChunk("partial_withdrawals",
			field(key).label("Share of account value withdrawn, by policy year").column("Share withdrawn").varied().rows(widgetWithdrawals, table),
			field(table).label("Partial withdrawals from a table"))}},
		readBackBlock(key, key, table)).switched("partial_withdrawals")
}
