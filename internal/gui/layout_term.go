package gui

// The term product's page (SPEC_38b): its layout, on the life page's
// shared pieces (layout.go, layout_life.go).

import "github.com/actuarigo/actuarigo/projection"

// termLayout is term's page.
var termLayout = pageLayout{
	Header: []layoutItem{field("basis_name")},
	Sections: pageSections(projection.ProductTerm,
		section(secFeatures, termFeatures()...),
		section(secPremiums, premiumsSection(projection.ProductTerm)...),
		mortalitySection(false),
		lapseSection(projection.ProductTerm),
		commissionsSection(projection.ProductTerm, nil),
		expensesSection(projection.ProductTerm),
		ridersSection(),
		section(secModeling, lifeModelingBlock()),
	),
	NotOnPage: append(lifeNotOnPage(projection.ProductTerm), retiredKeys(projection.ProductTerm)...),
}
