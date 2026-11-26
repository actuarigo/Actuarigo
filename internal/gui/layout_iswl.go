package gui

// Interest-sensitive whole life's page (SPEC_38h): its layout. Keys are
// under interest_sensitive_whole_life. unless shown otherwise. Its COI table is the guaranteed basis and its premium
// load, policy fee and % of fund charge the fund's guaranteed charges, so
// they are contract terms; only the accumulation rate is company set.

import "github.com/actuarigo/actuarigo/projection"

// iswlLayout is ISWL's page.
var iswlLayout = pageLayout{
	Header: []layoutItem{field("basis_name")},
	Sections: pageSections(projection.ProductISWL,
		section(secFeatures, iswlFeatures()...),
		section(secPremiums, premiumsSection(projection.ProductISWL)...),
		section(secCrediting, creditingSection("interest_sensitive_whole_life.accumulation_rate", nil, []string{iswlGuaranteedRateKey})...),
		section(secCharges,
			layoutBlock{Heading: "Cost of insurance", Items: []layoutItem{
				blankStart("interest_sensitive_whole_life.coi.table").label("COI rates").tablePage(subCOITable).unitAs("per 1,000"),
				field("interest_sensitive_whole_life.coi.scalar").label("COI scalar").unitAs("× table").varied(),
				coiAdditiveItem("interest_sensitive_whole_life.coi.additive"),
			}},
			layoutBlock{Heading: "Charges", Items: []layoutItem{
				blankStart("interest_sensitive_whole_life.premium_load_by_policy_year").label("Premium load, by policy year").column("Premium load").varied().quiet(),
				blankStart("interest_sensitive_whole_life.policy_fee_monthly").label("Policy fee").unitAs("$ / mo").varied(),
				blankStart("interest_sensitive_whole_life.pct_of_fund_annual").label("Charge on the fund").unitAs("rate / yr").varied(),
			}},
			layoutBlock{Heading: "COI rates", Sub: subCOITable, TableOf: "interest_sensitive_whole_life.coi.table"}),
		mortalitySection(false),
		lapseSection(projection.ProductISWL),
		loansSection(projection.ProductISWL),
		commissionsSection(projection.ProductISWL, nil),
		expensesSection(projection.ProductISWL),
		ridersSection(),
		section(secModeling, lifeModelingBlock(),
			layoutBlock{Heading: "How the policy form calculates", Items: []layoutItem{field("interest_sensitive_whole_life.conversion")}}),
	),
	NotOnPage: append([]notOnPage{
		{"interest_sensitive_whole_life.rpu_on_lapse", "legacy: not available for interest-sensitive whole life, a lapse takes the cash value"},
	}, append(legacyScenarioKeys(projection.ProductISWL), append(retiredKeys(projection.ProductISWL), append(loanNotOnPage(projection.ProductISWL), towardNotOnPage(projection.ProductISWL)...)...)...)...),
}
