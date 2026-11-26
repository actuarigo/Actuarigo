package gui

// The endowment's page (SPEC_38e): its layout.
// Whole life's keys without the maturity age, reduced paid-up, extended
// term and paid-up lapse, plus the endowment block.

import "github.com/actuarigo/actuarigo/projection"

// widgetSurvivalBenefits is the survival benefits' payment table, a table
// per varies-by rule (web/endowment.js).
const widgetSurvivalBenefits = "survival_benefits"

// endowmentLayout is the endowment's page.
var endowmentLayout = pageLayout{
	Header: []layoutItem{field("basis_name")},
	Sections: pageSections(projection.ProductEndowment,
		section(secFeatures, endowmentFeatures()...),
		section(secPremiums, premiumsSection(projection.ProductEndowment)...),
		section(secDividends, dividendsSection(projection.ProductEndowment)...).switched("dividends"),
		mortalitySection(false),
		lapseSection(projection.ProductEndowment),
		loansSection(projection.ProductEndowment),
		commissionsSection(projection.ProductEndowment, nil),
		expensesSection(projection.ProductEndowment),
		ridersSection(),
		section(secModeling, lifeModelingBlock()),
	),
	NotOnPage: append(lifeNotOnPage(projection.ProductEndowment), retiredKeys(projection.ProductEndowment)...),
}
