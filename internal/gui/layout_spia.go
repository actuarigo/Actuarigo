package gui

// The payout annuity's page (SPEC_38j): SPIA and DIA. Its contract
// (annuity form, certain period, refund, COLA, deferral) is per record, in
// the in-force file; its basis holds no contract terms and no features,
// so it has no setup questions, no Contractual terms and no Features and
// riders: one line at the top says where the contract comes from.

import "github.com/actuarigo/actuarigo/projection"

// spiaLayout is the SPIA's page.
var spiaLayout = pageLayout{
	Header:    []layoutItem{field("basis_name")},
	NotOnPage: towardNotOnPage(projection.ProductSPIA),
	Note:      "A payout annuity's contract terms (annuity form, certain period, refund, COLA) come from each record in the in-force file.",
	Sections: pageSections(projection.ProductSPIA,
		settlementMortalitySection(),
		commissionsSection(projection.ProductSPIA, nil),
		expensesSection(projection.ProductSPIA),
		section(secModeling, layoutBlock{Items: []layoutItem{
			modelingDiscount(),
			modelingHorizon("Lapse everything at the horizon"),
		}}),
	),
}

// settlementMortalitySection keeps the shared mortality controls and adds
// the experience-only rating grade-off for payout annuities.
func settlementMortalitySection() layoutSection {
	s := mortalitySection(false)
	s.Blocks = append(s.Blocks, layoutBlock{Heading: "Rated ages", Items: []layoutItem{
		field("mortality.rated_age_grade_off.start_age").label("Grade off from true age").varied(),
		field("mortality.rated_age_grade_off.end_age").label("Reach true age at").varied(),
	}})
	return s
}
