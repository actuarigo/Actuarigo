package gui

// Preneed's page (SPEC_38d): whole life's (layout_life.go), whose keys it
// takes, with its difference: the face pattern first under Benefits and
// maturity, with preneed's help. Its chargebacks are a switch on
// Commissions, as commissionsSection draws them.

import "github.com/actuarigo/actuarigo/projection"

// preneedDeathBenefitHelp: a preneed face grows by each record's rate
// whether or not the block is set.
const preneedDeathBenefitHelp = "Preneed's growing death benefit is read from each record's face growth rate: leave this off unless the contract's growth differs from the record's (simple rather than compound, at anniversaries, stopped or capped), or the face follows a schedule by policy year."

// preneedLayout is preneed's page.
var preneedLayout = func() pageLayout {
	secs := wholeLifeBlocks(projection.ProductPreneed)
	return pageLayout{
		Header:    []layoutItem{field("basis_name")},
		Sections:  secs,
		NotOnPage: append(lifeNotOnPage(projection.ProductPreneed), retiredKeys(projection.ProductPreneed)...),
	}
}()
