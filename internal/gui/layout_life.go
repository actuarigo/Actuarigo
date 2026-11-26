package gui

// The traditional life page's shared pieces (SPEC_38d, for SPEC_38c to
// reuse): whole life's layout shape, which preneed takes with its
// differences (layout_preneed.go), on the life chunks in layout.go
// (loansSection, ...; dividendsBlock in dividends.go), and the Nonforfeiture options
// (eti_election).

// etiElected: shown while extended term is elected (eti_election 1), or
// the election varies by policy (extended term for some plans).
func etiElected() *shownWhen { return &shownWhen{Key: "eti_election", Value: "1", Varies: true} }

// lifeNotOnPage are a traditional life product's keys not on its page:
// the legacy scenario keys and the premium's modal factors.
func lifeNotOnPage(product string) []notOnPage {
	return append(append(append(legacyScenarioKeys(product), premiumNotOnPage(product)...), loanNotOnPage(product)...), towardNotOnPage(product)...)
}

// lifeMaturityHelp is a life product's maturity age's help.
const lifeMaturityHelp = "The attained age at whose policy anniversary a policy matures and is paid its face (100 on older tables, for example). Blank: none, a policy runs to the end of the mortality table."

// wholeLifeBlocks are whole life's page for a product taking its keys,
// block by group: a product sharing them (preneed) takes them and changes
// what differs.
func wholeLifeBlocks(product string) []layoutSection {
	return pageSections(product,
		section(secFeatures, wholeLifeFeatures(product)...),
		section(secPremiums, premiumsSection(product)...),
		section(secDividends, dividendsSection(product)...).switched("dividends"),
		mortalitySection(true),
		lapseSection(product),
		loansSection(product),
		commissionsSection(product, nil),
		expensesSection(product),
		ridersSection(),
		section(secModeling, lifeModelingBlock()),
	)
}
