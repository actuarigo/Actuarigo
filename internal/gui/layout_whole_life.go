package gui

// Whole life's page (SPEC_38c): the traditional life page
// (wholeLifeBlocks, layout_life.go) as it stands.

import "github.com/actuarigo/actuarigo/projection"

// wholeLifeLayout is whole life's page.
var wholeLifeLayout = pageLayout{
	Header:    []layoutItem{field("basis_name")},
	Sections:  wholeLifeBlocks(projection.ProductWholeLife),
	NotOnPage: append(lifeNotOnPage(projection.ProductWholeLife), retiredKeys(projection.ProductWholeLife)...),
}
