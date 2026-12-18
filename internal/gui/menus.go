package gui

// The top bar's menus: one registry, in bar order, sent to the page in
// /api/state. An item's id is also its route (#/<id>) and the name of the
// page that draws it (pages.register in web/pages/); Also lists the other
// route prefixes the item owns, so the bar marks its menu and the crumbs
// start with it on any page under them. A planned item is kept here, out of
// the page, until its spec turns it on (menus_test.go checks the rest).
//
// Shows says which fields of which documents an item's page draws: the
// pages read it (menus.shows in web/menus.js) instead of a list of their
// own, and the search index (searchindex.go) lands each field on the item
// that shows it. Liability, treaty and sales plan fields are shown per
// line, on the product page, its treaty editor and its Sales card, so no
// item lists them
// (TestShowsCoverEveryField).

// shown is a part of a document an item's page draws: the document kind's
// sections, or its keys (the run and projection files, split by key); both
// empty is the whole document.
type shown struct {
	Kind     docKind  `json:"kind"`
	Sections []string `json:"sections,omitempty"`
	Keys     []string `json:"keys,omitempty"`
}

type menuItem struct {
	ID          string   `json:"id"`          // "liabilities/products": also the route and the page name
	Label       string   `json:"label"`       // "Products and assumptions"
	Description string   `json:"description"` // one line, shown muted under the label
	Also        []string `json:"also"`        // other route prefixes this item owns: "product/", "doc/liability/"
	Shows       []shown  `json:"shows,omitempty"`
	// Conditional: the item is drawn hidden until its status (menus.status
	// in web/menus.js) says to show it: Deals, while the model has one.
	Conditional bool `json:"conditional,omitempty"`
}

type menu struct {
	ID    string     `json:"id"`    // "liabilities"
	Label string     `json:"label"` // "Liabilities"
	Items []menuItem `json:"items"` // in menu order; planned items left out of the JSON
	// Unlisted: a menu the bar never draws. It is in the registry for what
	// a menu gives its items (their routes, the fields their pages show,
	// global search); a page in it marks no menu.
	Unlisted bool `json:"unlisted,omitempty"`
}

var menus = []menu{
	{ID: "liabilities", Label: "Liabilities", Items: []menuItem{
		{ID: "liabilities/products", Label: "Products and assumptions", Description: "The products this model projects and their assumptions",
			Also: []string{"product/", "doc/liability/", "doc/reinsurance/", "newsales/"},
			// The model's lines; each line's own files are on its product
			// page (searchindex.go's lineKeyHomes).
			Shows: []shown{{Kind: docProjection, Keys: []string{"lines_of_business"}}}},
		{ID: "liabilities/inforce", Label: "In-force files", Description: "The policy records each product projects"},
		{ID: "liabilities/formats", Label: "File formats", Description: "How each in-force file's columns are read"},
		// A deal's treaties are shown with each product it covers (the
		// treaty fields are per line, on the product page).
		{ID: "liabilities/deals", Label: "Deals", Description: "Reinsurance deals shared by several products", Conditional: true},
		// The Tables view (CL4b): one page, also an item of Assets.
		{ID: "liabilities/tables", Label: "Tables", Description: "Every table this model uses, where each is used, and the library"},
	}},
	{ID: "assets", Label: "Assets", Items: []menuItem{
		{ID: "assets/classes", Label: "Asset classes and assumptions", Description: "The asset classes this model holds and their assumptions",
			Also: []string{"asset/", "doc/asset_class/"},
			// The model's asset classes; each one's assumptions file and
			// holdings format on its page (#/asset/<class>/<section>).
			Shows: []shown{{Kind: docAssetClass}}},
		{ID: "assets/portfolios", Label: "Portfolios", Description: "What each portfolio holds and its portfolio-wide settings",
			Also: []string{"portfolio/", "doc/portfolio/"},
			// The model's portfolios; each one's portfolio-wide settings
			// on its page (#/portfolio/<name>).
			Shows: []shown{{Kind: docPortfolio}, {Kind: docProjection, Keys: []string{"asset_portfolios"}}}},
		{ID: "assets/holdings", Label: "Holdings files", Description: "The files each portfolio's assets are read from"},
		{ID: "assets/formats", Label: "File formats", Description: "How each asset file's columns are read",
			Also: []string{"assets/formats/"}},
		{ID: "assets/strategies", Label: "Reinvestment strategies", Description: "What each projection buys with its cash",
			Also:  []string{"strategy/", "doc/strategy/"},
			Shows: []shown{{Kind: docStrategy}, {Kind: docProjection, Keys: []string{"asset_strategies"}}}},
		// The Tables view (CL4b): the same page as Liabilities › Tables.
		{ID: "assets/tables", Label: "Tables", Description: "Every table this model uses, where each is used, and the library"},
	}},
	// Structure (ST2a): which entity and block each product and portfolio
	// belongs to, always shown (with or without a reporting: key). The
	// structure files are drawn on Mapping (the entities file also on
	// Entities, ST2b).
	{ID: "structure", Label: "Structure", Items: []menuItem{
		{ID: "structure/mapping", Label: "Mapping", Description: "Which entity and block each product and portfolio belongs to",
			Also: []string{"structure/block/"},
			Shows: []shown{{Kind: docProjection, Keys: []string{"structure.entities", "structure.blocks", "structure.segments"}},
				{Kind: docEntities}, {Kind: docBlocks}, {Kind: docSegments}}},
		{ID: "structure/entities", Label: "Entities", Description: "The group, its legal entities and their blocks"},
	}},
	{ID: "economics", Label: "Economics", Items: []menuItem{
		// The sets themselves; each projection picks its own on Settings.
		{ID: "economics/sets", Label: "Scenario sets", Description: "The scenario sets in this model's folder, and which projections read each"},
		{ID: "economics/generators", Label: "Generators", Description: "Generate scenario sets: AIRG, forward curve, custom deterministic sets",
			Also:  []string{"doc/generator/"},
			Shows: []shown{{Kind: docGenerator}}},
	}},
	{ID: "sensitivities", Label: "Sensitivities", Items: []menuItem{
		{ID: "sensitivities/all", Label: "All sensitivities", Description: "Each sensitivity, and what it changes",
			Also:  []string{"sensitivity/", "sensitivities/override/", "sensitivities/portfolio/", "sensitivities/strategy/"},
			Shows: []shown{{Kind: docSensitivities}, {Kind: docPortfolioStress}}},
		{ID: "sensitivities/new", Label: "New sensitivity", Description: "Change one thing against the base"},
	}},
	{ID: "outputs", Label: "Outputs", Items: []menuItem{
		{ID: "outputs/runs", Label: "All runs", Description: "Every output folder, newest first", Also: []string{"outputs/run/"}},
	}},
	// The pages no menu lists: a projection's page (#/projection/<name>),
	// reached from Home, where its Check and Run are (the run panel,
	// web/shell.js, follows the run on every page); the current
	// projection's last run (#/outputs/latest: the reinsurance deal link and
	// the results page open it).
	{ID: "pages", Label: "Pages", Unlisted: true, Items: []menuItem{
		{ID: "projection", Label: "Projection", Description: "A projection's liabilities, dates, assets, scenarios, statements and output",
			Also: []string{"projection/", "doc/financials/", "doc/projection/", "doc/run/"},
			// Each key is on one section of the page (PJ2a; an old link's
			// ?s=field-<key> lands there, projection_sections.js). The run
			// file's Advanced keys are under Advanced, but what the run
			// writes (policy_summary, detail, load_report, seriatim), on
			// Output with Advanced on; the financials' investment income on
			// Assets, their statement settings (their Statements section) on
			// Statements, the rest on doc/financials/, which it owns. Its
			// Scenarios: the scenario sets (own or the model's) and the run
			// file's scenarios to run. The model's created_with, read only,
			// on Advanced.
			Shows: []shown{{Kind: docProjection, Keys: []string{"valuation_date", "horizon_years", "time_step", "cash_flow_timing", "scenarios.interest", "scenarios.index", "scenarios.run", "created_with"}},
				{Kind: docRun, Keys: []string{"entities", "blocks", "lines", "portfolios", "strategy", "nonforfeiture", "financials", "out", "sensitivities_run", "projection", "scenarios", "sensitivities", "reject_rows",
					"workers", "seriatim", "detail", "policy_summary", "load_report", "store"}},
				{Kind: docFinancials}}},
		{ID: "outputs/latest", Label: "Latest run", Description: "The files the current projection's last run wrote"},
	}},
}

// shownMenus is the bar as the page draws it: planned items and those the
// build's scope hides (scope.go) left out, and a menu with no item left is
// not drawn. A model's valuations have no menu (VP3c, D1): each is on
// Home and on its own page.
func shownMenus() []menu {
	var out []menu
	for _, m := range menus {
		shown := m
		shown.Items = nil
		for _, it := range m.Items {
			if !hiddenItem(it.ID) {
				shown.Items = append(shown.Items, it)
			}
		}
		if len(shown.Items) > 0 {
			out = append(out, shown)
		}
	}
	return out
}
