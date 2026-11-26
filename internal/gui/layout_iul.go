package gui

// The indexed universal life's page (SPEC_38g): UL's layout through its
// shared blocks (layout_ul.go) under indexed_universal_life., with no
// crediting guarantees (each strategy's floor is in its own terms), index
// strategies in place of the credited rate, the charge source and the new
// premium allocation.

import "github.com/actuarigo/actuarigo/projection"

// iulPrefix is IUL's block prefix.
const iulPrefix = iulKeys + "."

// iulLayout is IUL's page.
var iulLayout = pageLayout{
	Header: []layoutItem{field("basis_name")},
	Sections: pageSections(projection.ProductIUL,
		section(secFeatures, ulFeaturesBlocks(iulPrefix)...),
		section(secPremiums, premiumsSection(projection.ProductIUL)...),
		fixedAccountSection(iulPrefix),
		strategiesSection(iulPrefix, iulPrefix+"account_value_bonus_pct_by_policy_year"),
		section(secCharges, ulChargesSection(iulPrefix)...),
		mortalitySection(false),
		lapseSection(projection.ProductIUL),
		withdrawalsSection(iulPrefix),
		loansSection(projection.ProductIUL),
		commissionsSection(projection.ProductIUL, nil),
		expensesSection(projection.ProductIUL),
		ridersSection(),
		section(secModeling, lifeModelingBlock()),
	),
	NotOnPage: append(legacyScenarioKeys(projection.ProductIUL), append(retiredKeys(projection.ProductIUL), append(loanNotOnPage(projection.ProductIUL), towardNotOnPage(projection.ProductIUL)...)...)...),
}
