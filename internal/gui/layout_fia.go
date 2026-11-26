package gui

// The fixed indexed annuity's page (SPEC_38i): its layout. FDA's page (layout_fda.go) with index strategies in place of the
// declared rate, on FDA's blocks over the FIA's contract block. Keys are
// under fixed_indexed_annuity. unless shown otherwise.

import "github.com/actuarigo/actuarigo/projection"

// fiaContract is the FIA's contract block.
const fiaContract = "fixed_indexed_annuity.contract."

// fiaLayout is the FIA's page.
var fiaLayout = pageLayout{
	Header: []layoutItem{field("basis_name")},
	Sections: pageSections(projection.ProductFIA,
		section(secFeatures, deferredFeatures(fiaContract, surrenderChargeRow(fiaContract), mvaRow(fiaContract), minimumCashValueRow(fiaContract))...),
		section(secPremiums, premiumsSection(projection.ProductFIA)...),
		fixedAccountSection("fixed_indexed_annuity."),
		strategiesSection("fixed_indexed_annuity."),
		section(secCharges, feesBlock(fiaContract, field("fixed_indexed_annuity.rider_fee_pct_of_av").label("Rider fee").unitAs("rate / yr").varied().quiet().
			help("Annual share of the account value deducted monthly for riders, beside a GLWB's fee on its benefit base. "+blankNone))).titled("Fees"),
		mortalitySection(false),
		lapseSection(projection.ProductFIA),
		withdrawalsSection(fiaContract),
		annuitizationSection(fiaContract),
		commissionsSection(projection.ProductFIA, deferredCommissions(projection.ProductFIA)),
		expensesSection(projection.ProductFIA),
		deferredRidersSection(fiaContract),
		deferredValuationSection(fiaContract),
		section(secModeling, modelingBlock()),
	),
	NotOnPage: append([]notOnPage{
		{"fixed_indexed_annuity.interest_scenarios", "legacy: the scenario files are named in the projection"},
		{"fixed_indexed_annuity.index_scenarios", "legacy: the scenario files are named in the projection"},
		{"fixed_indexed_annuity.scenario", "legacy: the projection picks the scenarios"},
	}, towardNotOnPage(projection.ProductFIA)...),
}

// fixedAccountSection is the Fixed account (UI01_3b): the method: fixed
// strategies of prefix's strategies list, under the switch that adds or
// removes them (pageSwitches), drawn by the strategies list's second view
// (web/indexstrategies.js fixedAccount). Shared by the FIA and the IUL.
func fixedAccountSection(prefix string) layoutSection {
	return section(secFixed, layoutBlock{Items: []layoutItem{view(prefix+"strategies", widgetFixedAccount)}}).switched("fixed_account").listed()
}

// strategiesSection is Index strategies (UI01_3b): the list of index
// strategies, a sub-page each, then the new premium allocation, for an
// IUL the account value bonus (more, the keys after the list, each drawn
// by the list's widget in its own group), and Hedging (OB2: the hedge's
// two keys, drawn by the widget as one group). Shared by the FIA and the
// IUL.
func strategiesSection(prefix string, more ...string) layoutSection {
	alloc := prefix + "default_premium_allocation"
	more = append(more, prefix+"hedge.cash_flows", prefix+"hedge.term_in_progress_payoff")
	items := []layoutItem{blankStart(prefix+"strategies").groups(widgetIndexStrategies, append([]string{alloc}, more...)...),
		field(alloc).label("New premium allocation, by strategy")}
	for _, k := range more {
		items = append(items, field(k))
	}
	return section(secStrategies, layoutBlock{Items: items}).listed()
}
