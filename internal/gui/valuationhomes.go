package gui

import (
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The valuation page's placement table (VP1): where every input of a
// valuation lives, beside assetHomes and of its shape. Each row places one
// input: a key of the valuation's own file (its entities and horizon, read
// on every basis), a setting the built-in basis declares (its plan's
// settings:), a key of the valuation's SBA asset rules file (for the bases
// that read one), or a per-close value (a setting the plan declares
// per_close, read and written at the current close only, D12). It is the
// only place a label, small print or a blank's meaning for a valuation
// input is written: the page (web/pages/valuation.js) draws each section
// from it alone. TestValuationInputsPlaced checks every setting of
// regimes/ebs/plan.yaml and every key the SBA asset rules accept has a row
// or is on valuationHomeless with its reason, and that no row names an
// input that no longer exists.

// The valuation page's sections, in D3's order. Results is always listed;
// a section no row of the valuation's basis places is not; the Analysis of
// change (CL1b), under Results, for a basis whose Results it follows;
// Cohorts and Disclosures (IP2b, valuation_cohorts.go), indented under
// Results, for a basis that declares them (closePagesDecls).
const (
	vsecResults      = "results"
	vsecChange       = "change"
	vsecCovered      = "covered"
	vsecActuals      = "actuals" // IP2c: a basis's actual cash flows of the period
	vsecMethodology  = "methodology"
	vsecLiabilities  = "liabilities"
	vsecRisk         = "risk" // IP2d: a basis's risk adjustment
	vsecAssets       = "assets"
	vsecReinvestment = "reinvestment"
	vsecScenarios    = "scenarios"
	vsecCapital      = "capital"
)

// valuationSectionInfo are the sections in D3's order, with their titles.
var valuationSectionInfo = []struct{ ID, Title string }{
	{vsecResults, "Results"},
	{vsecCohorts, cohortsTitle},
	{vsecDisclosures, disclosuresTitle},
	{vsecChange, changeTitle},
	{vsecCovered, "Covered business"},
	{vsecActuals, "Actuals"},
	{vsecMethodology, "Methodology"},
	{vsecLiabilities, "Liabilities"},
	{vsecRisk, "Risk adjustment"},
	{vsecAssets, "Assets"},
	{vsecReinvestment, "Reinvestment"},
	{vsecScenarios, "Scenarios and rates"},
	{vsecCapital, "Capital"},
}

// Where an input is saved (P2): the valuation's own file (a top-level
// key), its standing settings, its SBA asset rules file, or the current
// close's entry.
const (
	vinFile    = "file"    // a key of the valuation's file: Key
	vinSetting = "setting" // a basis setting: Key its name (per_close ones too)
	vinRules   = "rules"   // a key of the SBA asset rules file: Key its dotted path
	vinClose   = "close"   // a fact of the current close: its date (read only), the nine scenarios' source and file (VP2d)
	vinSee     = "see"     // a read-only pointer to an input placed elsewhere: Key the input it shows (VP2d; a setting's name, or "<in>:<key>")
	// UP1a: what a US statutory valuation needs, each a place any basis
	// could save an input in.
	vinBlock      = "block"       // a key under the valuation file's own block for its basis: Key its dotted path ("us_stat.vm20.npr_rates.series")
	vinMarket     = "market"      // an entry of the current close's market file: Key "shock_sets.<name>" (a scenario set by its name), "curves.<reader>" (the close's curve that reader takes)
	vinCloseTable = "close_table" // a table of the current close the basis's asset rules read: Key the asset rules key naming it
	vinComputed   = "computed"    // read only, its value the server's (a count): Key what it computes
	vinText       = "text"        // no input: a line of the basis's text, or words a read-only row says (Fixed): Key its name
)

// The kinds a row is drawn as: the standard field's (number, rate,
// integer, choice, bool, text, table) or a read-only date; Per draws it as
// a table of the valuation's blocks or entities, and the entities' own row
// is a table of ticks.
const (
	vkNumber   = "number"
	vkRate     = "rate"
	vkInteger  = "integer"
	vkChoice   = "choice"
	vkBool     = "bool"
	vkText     = "text"
	vkTable    = "table"
	vkDate     = "date"
	vkEntities = "entities"
	vkRatings  = "ratings"  // a table of rating and annual rate (a map)
	vkStrategy = "strategy" // each block's own, or one of the model's strategies
	// VP2d: the nine scenarios' source (the kit's two-way choice), the
	// scenario file (the model's scenario import), and a read-only row
	// pointing to an input placed elsewhere.
	vkScenarios    = "scenarios"
	vkScenarioFile = "scenario_file"
	vkSee          = "see"
	// UP1a: the kinds a US statutory valuation's rows are drawn as, each a
	// kind any basis could use. Until a page spec draws one (its drawing
	// registered in a file of its own, web/pages/valuation_kinds.js), its
	// rows are Plain.
	vkItemSwitch  = "item_switch"  // a switch per member: a list setting holds Item or not
	vkCounts      = "counts"       // a read-only table of counts the server reads (records by reserve method)
	vkProducts    = "products"     // read only: products counted, opening a list of them
	vkSensitivity = "sensitivity"  // one of the model's sensitivities, by name
	vkRateLine    = "rate_line"    // one line of cells (Parts), each a key under the row's
	vkBlockGroups = "block_groups" // named groups of the valuation's blocks (a list of {name, blocks})
	vkGroupMarks  = "group_marks"  // the groups a list names (certified, not material), a mark per group
	vkLine        = "line"         // a line of text (Note), no input
)

// valuationHome is one input's home on a valuation's page.
type valuationHome struct {
	// Basis is the regime the input is for ("" for every basis: the
	// valuation file's own keys).
	Basis string
	// In and Key name the input: where it is saved and its key there.
	In, Key string
	// Expand replaces a row template with the inputs present in this valuation.
	Expand func(*Server, *valuationCtx, valuationHome) []valuationHome
	// Section, Group and Order place it: Order sorts the rows of a group,
	// and the groups of a section by their first row. Sub is the subpage
	// of the section it is drawn on (valuationSubs), "" for the section's
	// own page.
	Section, Group string
	Order          int
	Sub            string
	// Label and Small are the row's words; Unit its unit tab; Note a line
	// of the basis's text drawn beneath the row.
	Label, Small, Unit, Note string
	// Notes are the line beneath by the row's own value ("" blank), in
	// place of Note (the cost method's: each method's own text).
	Notes map[string]string
	// Kind is how it is drawn; Per "block" or "entity" draws it as a table
	// of the valuation's members (Column its value column's heading;
	// OnlySBA: only the blocks on the scenario-based approach); PerClose
	// reads and writes the current close's entry only, its group headed
	// "<Group> at <date>".
	Kind     string
	Per      string
	Column   string
	OnlySBA  bool
	PerClose bool
	// CloseCarry names what this row carries in the New close dialog.
	CloseCarry string
	// SeeAlso gives additional inputs on the same destination section.
	SeeAlso []string
	// Blank is what a blank means, in words ("0, so the risk margin is
	// zero").
	Blank string
	// Options are a choice's values and labels; BlankValue the choice a
	// blank runs as (shown chosen while blank).
	Options    []choiceItem
	BlankValue any
	// ReadOnly: shown, not set here; Fixed the words a read-only row shows.
	ReadOnly bool
	Fixed    string
	// BlankDefault: a blank is the basis's own declared default (its
	// plan's default:, the shipped lapse shocks), said as the value.
	BlankDefault bool
	// Ask and AskSmall are the words "New valuation" asks the input with
	// (VP2a), where they are not Label and Small.
	Ask, AskSmall string
	// AskBlank is what a blank means in New valuation, where it is not
	// Blank; the server fills %s with the fact it names (the model's date).
	AskBlank string
	// Joined: the group's per-member rows are one table, a column each, in
	// their order (the lapse cost subpage's Sigma and two shocks).
	Joined bool
	// Where lists only the members whose own value of another per-member
	// setting (Where[0]) is Where[1], the file's default where it gives
	// none (the lapse inputs: the scenario-based blocks only).
	Where [2]string
	// Fungibility: each block's member says "Standalone" or "Pooled"
	// beneath its name.
	Fungibility bool
	// Action is a dialog the row opens beside its value ("new_close": New
	// close…, valuation_close.go).
	Action string
	// AtDate: the row's group is headed "<Group> at <date>" (the current
	// close's), as a per-close row's is: its value is the close's own,
	// though the input is not a per-close setting (a curve: the close's
	// curves file gives it).
	AtDate bool
	// Decimal: a value of 1 or more is taken for a percent and refused
	// (the cost of capital rate).
	Decimal bool
	// BlankSaves is the value a blank is saved as (the cost of capital
	// rate's 0, D31 and the answer to question 27: no engine
	// default), and written on the page's next save of any input while the
	// file gives none, so the page and the run agree (a file giving none
	// is shown as a blank).
	BlankSaves any
	// Table is a table input's declared shape (tableSpread, tableCost,
	// tableCurve): the standard table field and its table page.
	Table string
	// ShowWhen: the row is drawn only while another input's value (its
	// edit, else its saved value; blank "") is one of Values.
	ShowWhen *valuationWhen
	// DrawnIf: the row is on the page only while the server's condition of
	// that name holds (valuationConditions, valuation_places.go), "" for
	// always: what the valuation holds decides, not an input.
	DrawnIf string
	// Needs: the row is read only, saying the first blank need's words,
	// while one of these inputs is blank (the engine reads it only with
	// them: a long-term spread table only with a current one).
	Needs []valuationNeed
	// UP1a. Item: the value of a list setting the row switches (its input
	// "<in>:<key>=<item>": two rows of one setting, a VM-20 and a VM-22
	// election). GroupPer "entity": the group is drawn once for each legal
	// entity the valuation covers, headed "<entity> · <Group>", its rows
	// that entity's. Parts: a line's cells (Kind vkRateLine), each a key
	// under the row's Key and its heading. Plain: drawn as a plain read-only
	// row saying its saved value in words (valuationRow.Words), until a
	// page spec draws its kind; the input still saves as its place says.
	Item     string
	GroupPer string
	Parts    []choiceItem
	Plain    bool
	// NamedBy: the key of the valuation's file (a dotted path) giving the
	// name a close's curve row reads in the close's market file.
	NamedBy string
	// (IP2d) Cell: the kind of value a member table's column or a member
	// field holds (rate, number, choice, bool), the row's Kind being how
	// it is drawn (valuation_members.go). CellWhen: a member's cell is
	// quiet (read only) unless the member's value of another input (its
	// edit, else its own, else what its blank runs as) is one of Values.
	Cell     string
	CellWhen *valuationWhen
}

// homeID is a row's input: "<in>:<key>", "=<item>" for one value of a
// list setting.
func homeID(h valuationHome) string {
	if h.Item != "" {
		return h.In + ":" + h.Key + "=" + h.Item
	}
	return h.In + ":" + h.Key
}

// valuationWhen is a row's condition on another input's value.
type valuationWhen struct {
	Input  string   `json:"input"`
	Values []string `json:"values"`
}

// valuationNeed is an input a row is read only without (blank; with
// Values, holding none of them: "" blank), and what the row says then.
type valuationNeed struct {
	Input  string   `json:"input"`
	Values []string `json:"values,omitempty"`
	Blank  string   `json:"blank"`
}

// valuationSub is a subpage of a valuation's section: its row on the
// section's page (Group, Order, Label, Small; on the right the count of
// the row Counts names, or, with no Counts, what the subpage holds in
// words, subWords; Note a line of the basis's text beneath the row), its
// title, the one line beneath its table (Foot) and the sentence it shows
// when it lists no member (Empty).
type valuationSub struct {
	Basis, Section, ID string
	Group              string
	Order              int
	Label, Small       string
	Title, Subtitle    string
	Foot, Empty        string
	// Counts names the row whose members the section's row counts
	// ("<in>:<key>"), and Unit what it counts ("block").
	Counts, Unit string
	Note         string
	// Lead: its row heads its section's page, its group the first (UP2b:
	// Legacy formula reserves above VM-20's inputs).
	Lead bool
}

// valuationSubs are the valuation page's subpages.
var valuationSubs = []valuationSub{
	// Liabilities › Lapse cost (P6): a line per scenario-based block. Its
	// foot line is the basis's own account of lapse cost (regimes/ebs/
	// README.md, Lapse cost; Schedule XXVI paragraph 29), in words.
	{Basis: "ebs", Section: vsecLiabilities, ID: "lapse_cost", Group: "Lapse cost", Order: 10, Label: "Lapse cost",
		Small: "Sigma and the two shocks, for each scenario-based block", Title: "Lapse cost", Counts: vinSetting + ":lapse_sigma", Unit: "block",
		Foot: "Each scenario-based block is valued again with its lapse rates raised by the increase shock and again with them lowered by the decrease shock. " +
			"The larger rise in its best estimate liability, never below zero, times sigma over that shock is the block's lapse cost.",
		Empty: "No block is on the scenario-based approach, so no block has a lapse cost."},
	// Assets › Default and downgrade costs (P7) and Reinvestment ›
	// Reinvestment strategy (P8): what each holds, in words (subWords).
	{Basis: "ebs", Section: vsecAssets, ID: subCosts, Group: "Credit", Order: 10, Label: "Default and downgrade costs",
		Small: "Expected loss and cost of downgrade tables, by rating and year", Title: "Default and downgrade costs"},
	{Basis: "ebs", Section: vsecReinvestment, ID: subStrategy, Group: "Strategy", Order: 10, Label: "Reinvestment strategy",
		Small: "What is bought: asset type, rating and years to maturity", Title: "Reinvestment strategy",
		Note: "A block's own strategy is set in Structure › Entities. The program does not check a strategy against the BMA's allocation and tenor rules."},
	// UP2b: Liabilities' products on legacy formula reserves, each with its
	// reserve basis (read only), on the row Reserve basis with their count.
	{Basis: "us_stat", Section: vsecLiabilities, ID: subLegacyProducts, Group: "Legacy formula reserves", Order: 10, Label: "Reserve basis",
		Small: "Each product's own, set in its Valuation settings. Nothing is entered here.", Title: "Reserve basis",
		Counts: vinComputed + ":legacy_products", Unit: "product", Lead: true},
	// UP1a: Liabilities' VM-20 groups (D4), each a subpage UP2c builds.
	{Basis: "us_stat", Section: vsecLiabilities, ID: subExclusionGroups, Group: "VM-20 groups", Order: 10, Label: "Exclusion test groups",
		Small: "The business each test is run on", Title: "Exclusion test groups",
		Subtitle: "Nothing needs entering here. Left alone, each reserving category in each block is tested on its own and both tests run.",
		// UP2c §1.6: the line beneath the groups' table.
		Foot: "A group that passes a test, or is certified as passing it, has no reserve of that kind calculated. A group that fails has the deterministic or stochastic reserve calculated."},
	{Basis: "us_stat", Section: vsecLiabilities, ID: subAggregation, Group: "VM-20 groups", Order: 20, Label: "Stochastic reserve aggregation",
		Small: "Blocks whose stochastic reserve is calculated together", Title: "Stochastic reserve aggregation"},
	{Basis: "us_stat", Section: vsecLiabilities, ID: subAmounts, Group: "VM-20 groups", Order: 30, Label: "Amounts by group",
		Small: "Additional amount for the stochastic reserve and allocated PIMR", Title: "Amounts by group"},
}

// The subpages' ids.
const (
	subCosts    = "costs"
	subStrategy = "strategy"
	// UP1a: US statutory's.
	subExclusionGroups = "exclusion_groups"
	subAggregation     = "aggregation"
	subAmounts         = "amounts"
)

// valuationSubsFor are a basis's subpages.
func valuationSubsFor(regime string) []valuationSub {
	var out []valuationSub
	for _, s := range valuationSubs {
		if s.Basis == "" || s.Basis == regime {
			out = append(out, s)
		}
	}
	return out
}

// The words the Covered business section writes: an entity another
// valuation on the basis values (P5), a block's fungibility, the entity a
// model with none declared has, the line at the foot on the products in
// no legal entity and where it leads.
const (
	heldWords          = "In %s"
	standaloneWords    = "Standalone"
	pooledWords        = "Pooled"
	impliedEntityLabel = "Company" // Structure › Mapping's word for the built entity
	noEntityOne        = "1 product is in no legal entity, so no valuation covers it."
	noEntityMany       = "%d products are in no legal entity, so no valuation covers them."
	noEntityLink       = "Structure › Mapping"
	noEntityHref       = "#/structure/mapping"
	blockHref          = "#/structure/entities"
)

// The rules blocks the engine replaces whole: a later file giving any key
// of one replaces the earlier file's block and each portfolio's own
// (assets.MergeOverlays, Overlay.Apply). The page's rows of such a block
// are saved together, the block written whole (valuation_rules.go), so
// every row still means what it says after any save.
const (
	ruleDefaults  = "replace.defaults"
	ruleSpreads   = "replace.spreads"
	ruleStrategy  = "replace.strategy"
	ruleTemplates = "replace.templates"
)

// ruleBlockOf is the whole-replaced block a rules key is saved with, ""
// for a key saved alone.
func ruleBlockOf(key string) string {
	switch {
	case strings.HasPrefix(key, ruleDefaults+"."):
		return ruleDefaults
	case strings.HasPrefix(key, ruleSpreads+"."):
		return ruleSpreads
	case key == ruleStrategy:
		return ruleStrategy
	}
	return ""
}

// The cost methods a valuation offers (P7), and the blank's.
const (
	methodTables  = "nominal_by_year"
	methodRatings = "par_decrement"
)

// The words the pages and their answers say, declared once (VP2c QA):
// refusals, the strategy choice's lines, the page's own labels.
const (
	textRefused      = "The asset rules on Assets and Reinvestment cannot be saved: "
	textNoInput      = "This valuation has no such input"
	textNotEntered   = "%s is not entered here"
	textPercent      = "%s: %s looks like a percent; enter %s"
	textNotRate      = "%s: %s is not a rate it takes"
	textTableShape   = "%s: %s is not a table of %s"
	textTablePercent = "%s: %s holds %s, which looks like a percent; enter rates as decimals (%s is %s)"
	textOutside      = "%s: %s is not a value it takes (%s)"
	textStrategy     = "Reinvestment strategy"
	textCosts        = "Default and downgrade costs"
	textSpreads      = "Spreads on new purchases"
	textCostsRating  = "Annual default rate by rating"
	textPhaseInLabel = "Downgrade cost phase-in"
	textShareRange   = "%s for %s: %s must be from 0 to 1"
	textShareNotSBA  = "%s: %s is not on the scenario-based approach, so no phase-in is read for it"

	textPortfolioOwn = "Each portfolio's own"
	// textSolveTolerance is the solve tolerance row's small print (PF3; the
	// decision of 2026-11-24 on 0 or less).
	textSolveTolerance = "How close to zero the lowest month-end asset value must be for a scenario's solve to stop. Blank: 1,000. 0 or less: 0.01."
	textBlockOwn       = "Each block's own"
	textGradeBlank     = "1 month: the long-term spreads from the first month on"
	textKept           = "The strategy the asset rules give, kept as it is"
	textKeptShort      = "The asset rules' own"
	textNotOffered     = "Not offered: %s."
	textCantRead       = "its file cannot be read"
	textUniverse       = "it buys from a purchase universe, which the asset rules cannot name"
	textCopyNote       = "Copy replaces every input on Assets and Reinvestment, and their tables, with a copy of the chosen valuation's; each block's downgrade cost phase-in is copied for the blocks of the same name."
)

// valuationSubtitles are the sections' subtitles by basis, under their
// titles; %s the current close's date where a section's inputs are the
// close's (VP2d).
var valuationSubtitles = map[string]map[string]string{
	"ebs": {
		vsecAssets:       "Rules for the assets a block holds at the valuation date. They apply to blocks on the scenario-based approach.",
		vsecReinvestment: "What a scenario-based solve buys with a block's cash, and at what spread.",
		vsecScenarios:    textScenariosSubtitle,
		vsecCapital:      "What the risk margin is calculated from. The program does not calculate the BSCR.",
	},
	// IP2c §2.1, IP2d §4.
	"ifrs17": {
		vsecActuals:   "The cash received and paid in the period ending %s. A new close starts with none.",
		vsecScenarios: textScenariosSubtitle,
	},
	// UP1a §4.
	"us_stat": {
		vsecLiabilities:  "Legacy formula reserves are each product's own. The inputs here are VM-20's.",
		vsecAssets:       "What VM-20's projections assume about the assets a block holds at the valuation date.",
		vsecReinvestment: "What VM-20's projections buy with a block's cash, and at what spread.",
		vsecScenarios:    textScenariosSubtitle,
	},
}

// textScenariosSubtitle is Scenarios and rates' subtitle, every basis's.
const textScenariosSubtitle = "The scenarios and curves for the current close, %s. A new close gets its own."

// valuationPageWords are the words the page draws of its own, declared
// once here and served with the page (valuationPage.Words).
var valuationPageWords = map[string]string{
	"copy_button":    "Copy from another valuation…",
	"new_close_link": newCloseLink, // Results' footer (VP3b)
	"copy_title":     "Copy from another valuation",
	"copy_from":      "Copy from",
	"copy":           "Copy",
	"cancel":         "Cancel",
	"copied":         "Copied",
	"open_strategy":  "Open %s ›",
	"rating":         "Rating",
	"rating_n":       "rating %d",
	"add_rating":     "Add a rating",
	"remove":         "Remove",
	// VP2d: a curve's table page saving a new table, a table page with no
	// curve row, the scenario file's row before a file is chosen.
	"new_table_saved": "Saved as a new table of this close's.",
	"no_table":        "No table here.",
	"choose_file":     "Choose a file",
	// CL1a: Results' foot for the close chosen in its strip, and what an
	// action leaves said.
	"sign_button":   "Sign off…",
	"check_button":  "Check",
	"reopen_button": "Re-open…",
	// VX3: the chosen close's results workbook.
	"open_workbook": "Open in Excel",
	"show_workbook": "Show in folder",
	"signed":        "Signed off",
	"reopened":      "Re-opened",
}

// shippedTableWords name the tables a built-in basis ships, by file name,
// in words: a shipped table's page never names the program's own file.
var shippedTableWords = map[string]string{
	"dd_sr_unsecured_expected_loss.csv": "BMA Sr. Unsecured Bonds, expected loss",
	"dd_sr_unsecured_downgrade.csv":     "BMA Sr. Unsecured Bonds, cost of downgrade",
	"dd_rating_columns.csv":             "BMA cost tables, the row each rating reads",
}

// textShippedTable is a shipped table's Table row line; textCostRows the
// line under a cost table's Rows (D33); the cost table's rows' name.
const (
	textShippedTable = "Shipped with the program, read only"
	textCostRows     = "An asset held at the valuation date reads the tables by projection year; an asset bought during the projection reads them by the year since its purchase."
	textCostRowsName = "Year"
)

// tableHolds is what a table of each declared shape holds, in words.
var tableHolds = map[string]string{
	tableSpread: "spreads by rating and years to maturity",
	tableCost:   "rates by rating and year",
}

// The basis's text the rows' lines say.
const (
	textMethod1B = "Method 1.B, the BMA's \"adjusting nominal amount\": each holding's nominal amount is written down, month by month, by the expected loss and the cost of downgrade for its rating and year, whatever default rate the holding carries."
	textCostYear = "An asset held at the valuation date reads the tables by projection year; an asset bought during the projection reads them by the year since its purchase. A table of your own replaces the shipped one; Default returns to it."
	textPhaseIn  = "Each block takes this share of the cost of downgrade table. The table itself does not change, and the expected loss table is always taken in full."
	textRatings  = "One rate for each rating: each holding's nominal amount is written down, month by month, at the annual rate for its rating; a rating the table does not list takes the rate for any other rating. A holding that carries its own default rate keeps it, and there is no cost of downgrade."
)

// The SBA asset rules file's setting: the file is the valuation's own,
// never shown or picked on a page (VP1 §6, D14).
const sbaAssetRulesSetting = "sba_asset_rules"

// valuationHomes is the placement table.
// vinList is the model's valuations: list: a valuation's name, asked only
// by New valuation (VP2a), never a row of the valuation's page.
const vinList = "list"

// newValuationHomes are the inputs New valuation asks that are no row of a
// valuation's page: its name (the model's list) and its basis (the file's
// basis:, fixed once made). Its legal entities and first valuation date
// are their valuationHomes rows' (Ask, AskSmall, AskBlank).
var newValuationHomes = []valuationHome{
	{In: vinList, Key: "name", Label: "Name", Kind: vkText, Blank: "the basis's name"},
	{In: vinFile, Key: "basis", Label: "Basis", Kind: vkChoice, Blank: "the first basis offered"},
}

var valuationHomes = []valuationHome{
	// Covered business: the legal entities the valuation covers.
	{In: vinFile, Key: "entities", Section: vsecCovered, Group: "Legal entities", Order: 10, Label: "Legal entities", Kind: vkEntities,
		Small: "An entity can be in one valuation on each basis", Blank: "every legal entity"},

	// Methodology: the valuation date (the current close's, read only, D10)
	// and the projection horizon (D16).
	{In: vinClose, Key: "date", Section: vsecMethodology, Group: "Dates", Order: 10, Label: "Valuation date", Kind: vkDate, ReadOnly: true,
		Small: "The current close's date", Action: "new_close", Ask: "First valuation date", AskSmall: "A month end",
		AskBlank: "no valuation date: a valuation's dates are its own"},
	{In: vinFile, Key: "horizon_years", Section: vsecMethodology, Group: "Dates", Order: 20, Label: "Projection horizon", Unit: "years", Kind: vkInteger,
		Small: "Blank: " + strconv.Itoa(reporting.DefaultHorizonYears) + " years", Blank: strconv.Itoa(reporting.DefaultHorizonYears) + " years"},

	// Liabilities: each block's best estimate liability method (D17) and
	// lapse cost's inputs.
	{Basis: "ebs", In: vinSetting, Key: "bel_method", Section: vsecLiabilities, Group: "Best estimate liability", Order: 10, Label: "Method", Kind: vkChoice, Per: "block",
		Options: []choiceItem{{Value: "sba", Label: "Scenario-based"}, {Value: "standard", Label: "Standard"}},
		Blank:   "no best estimate liability for the block", Fungibility: true},
	{Basis: "ebs", In: vinSetting, Key: "lapse_sigma", Section: vsecLiabilities, Sub: "lapse_cost", Group: "Scenario-based blocks", Order: 10, Label: "Sigma", Kind: vkRate, Per: "block",
		Blank: "no lapse cost for the block", Joined: true, Where: [2]string{"bel_method", "sba"}},
	{Basis: "ebs", In: vinSetting, Key: "lapse_shock_up", Section: vsecLiabilities, Sub: "lapse_cost", Group: "Scenario-based blocks", Order: 20, Label: "Lapse increase shock", Kind: vkRate, Per: "block",
		BlankDefault: true, Joined: true, Where: [2]string{"bel_method", "sba"}},
	{Basis: "ebs", In: vinSetting, Key: "lapse_shock_down", Section: vsecLiabilities, Sub: "lapse_cost", Group: "Scenario-based blocks", Order: 30, Label: "Lapse decrease shock", Kind: vkRate, Per: "block",
		BlankDefault: true, Joined: true, Where: [2]string{"bel_method", "sba"}},

	// Assets (D18): default and downgrade costs under Credit (the row into
	// their subpage, valuationSubs, and each scenario-based block's
	// phase-in), transaction costs, investment expense, cash (P4).
	{Basis: "ebs", In: vinSetting, Key: "dd_downgrade_share", Section: vsecAssets, Group: "Credit", Order: 20, Label: "Downgrade cost phase-in", Kind: vkRate, Per: "block",
		OnlySBA: true, Column: "Share of the downgrade cost", Blank: "1, the whole table", Note: textPhaseIn,
		Needs: []valuationNeed{{Input: "rules:replace.defaults.method", Values: []string{"", methodTables}, Blank: "Not read: one rate for each rating has no cost of downgrade table to scale"}}},
	{Basis: "ebs", In: vinRules, Key: "replace.transaction_costs_bps", Section: vsecAssets, Group: "Costs", Order: 10, Label: "Transaction costs", Unit: "basis points", Kind: vkNumber,
		Small: "On every sale and purchase", Blank: textPortfolioOwn},
	{Basis: "ebs", In: vinRules, Key: "replace.investment_expense", Section: vsecAssets, Group: "Costs", Order: 20, Label: "Investment expense", Unit: "a year", Kind: vkRate,
		Small: "A share of assets a year", Blank: textPortfolioOwn},
	{Basis: "ebs", In: vinRules, Key: "cash.rate", Section: vsecAssets, Group: "Cash", Order: 10, Label: "Rate cash earns", Unit: "a year", Kind: vkRate,
		Blank: textPortfolioOwn},
	{Basis: "ebs", In: vinRules, Key: "cash.minimum_pct", Section: vsecAssets, Group: "Cash", Order: 20, Label: "Minimum cash share", Unit: "share", Kind: vkRate,
		Small: "A share of assets", Blank: textPortfolioOwn},
	{Basis: "ebs", In: vinRules, Key: "cash.maximum_pct", Section: vsecAssets, Group: "Cash", Order: 30, Label: "Maximum cash share", Unit: "share", Kind: vkRate,
		Small: "A share of assets", Blank: textPortfolioOwn},
	{Basis: "ebs", In: vinRules, Key: "cash.minimum", Section: vsecAssets, Group: "Cash", Order: 40, Label: "Minimum cash amount", Kind: vkNumber,
		Blank: textPortfolioOwn},
	{Basis: "ebs", In: vinRules, Key: "cash.borrowing_limit_pct", Section: vsecAssets, Group: "Cash", Order: 50, Label: "Borrowing", Kind: vkText, ReadOnly: true,
		Small: "Not allowed in a scenario-based solve. Nothing is entered here.", Fixed: "None"},
	// The run-off solves' tolerance (PF3, D9): a flat amount, its own group.
	{Basis: "ebs", In: vinSetting, Key: "solve_tolerance", Section: vsecAssets, Group: "Solve", Order: 10, Label: "Solve tolerance", Unit: "currency units", Kind: vkNumber,
		Small: textSolveTolerance, BlankDefault: true},

	// Assets › Default and downgrade costs (P7): the method; with the
	// tables, the two tables (the shipped ones by default); with one rate
	// for each rating, the rates.
	{Basis: "ebs", In: vinRules, Key: "replace.defaults.method", Section: vsecAssets, Sub: subCosts, Group: "Method", Order: 10, Label: "Method", Kind: vkChoice,
		Options: []choiceItem{{Value: methodTables, Label: "BMA tables, method 1.B"}, {Value: methodRatings, Label: "One rate for each rating"}},
		Blank:   "BMA tables, method 1.B", BlankValue: methodTables, Notes: map[string]string{"": textMethod1B, methodTables: textMethod1B, methodRatings: textRatings}},
	{Basis: "ebs", In: vinRules, Key: "replace.defaults.expected_loss_table", Section: vsecAssets, Sub: subCosts, Group: "Tables", Order: 10, Label: "Expected loss", Kind: vkTable, Table: tableCost,
		Blank: "Shipped BMA table", ShowWhen: &valuationWhen{Input: "rules:replace.defaults.method", Values: []string{"", methodTables}}},
	{Basis: "ebs", In: vinRules, Key: "replace.defaults.downgrade_table", Section: vsecAssets, Sub: subCosts, Group: "Tables", Order: 20, Label: "Cost of downgrade", Kind: vkTable, Table: tableCost,
		Blank: "Shipped BMA table", Note: textCostYear,
		ShowWhen: &valuationWhen{Input: "rules:replace.defaults.method", Values: []string{"", methodTables}}},
	{Basis: "ebs", In: vinRules, Key: "replace.defaults.by_rating", Section: vsecAssets, Sub: subCosts, Group: "Rates", Order: 10, Label: "Annual default rate by rating", Kind: vkRatings,
		Column: "Annual rate", Blank: "no rating has a rate of its own", ShowWhen: &valuationWhen{Input: "rules:replace.defaults.method", Values: []string{methodRatings}}},
	{Basis: "ebs", In: vinRules, Key: "replace.defaults.rate", Section: vsecAssets, Sub: subCosts, Group: "Rates", Order: 20, Label: "Any other rating", Unit: "a year", Kind: vkRate,
		Small: "A rating the table does not list", Blank: "0", ShowWhen: &valuationWhen{Input: "rules:replace.defaults.method", Values: []string{methodRatings}}},

	// Reinvestment (D19): the strategy (its subpage, P8), spreads and the
	// grade-in period. A spread table is VP1b's field (meta.Table).
	{Basis: "ebs", In: vinRules, Key: ruleStrategy, Section: vsecReinvestment, Sub: subStrategy, Group: "Strategy", Order: 10, Label: "Reinvestment strategy", Kind: vkStrategy,
		Blank: textBlockOwn},
	{Basis: "ebs", In: vinRules, Key: "replace.spreads.table", Section: vsecReinvestment, Group: "Spreads on new purchases", Order: 10, Label: "Current spreads", Kind: vkTable, Table: tableSpread,
		Blank: textPortfolioOwn},
	{Basis: "ebs", In: vinRules, Key: "replace.spreads.long_term_table", Section: vsecReinvestment, Group: "Spreads on new purchases", Order: 20, Label: "Long-term spreads", Kind: vkTable, Table: tableSpread,
		Blank: "None: the current spreads hold throughout", Needs: []valuationNeed{{Input: "rules:replace.spreads.table", Blank: "Each portfolio's own"}}},
	{Basis: "ebs", In: vinRules, Key: "replace.spreads.grade_months", Section: vsecReinvestment, Group: "Spreads on new purchases", Order: 30, Label: "Grade-in period", Unit: "months", Kind: vkInteger,
		Small: "Time for current spreads to reach the long-term spreads", Blank: textGradeBlank,
		Needs: []valuationNeed{{Input: "rules:replace.spreads.table", Blank: "Each portfolio's own"}, {Input: "rules:replace.spreads.long_term_table", Blank: "Read with long-term spreads"}}},

	// Scenarios and rates (D20): the nine scenarios first, built from the
	// risk-free curve or read from a scenario file (EF1c: a shock set of the
	// close's curves file); then the three curves, each a table in the
	// close's curves file under a name the page owns (P3, VP2d). The
	// choice's Note is said while the nine are built; the file's while it
	// is drawn.
	{Basis: "ebs", In: vinClose, Key: "scenarios", Section: vsecScenarios, Group: "Scenario-based approach scenarios", Order: 10, Label: "The nine scenarios", CloseCarry: "scenarios", Kind: vkScenarios,
		Options: []choiceItem{{Value: scenariosBuilt, Label: "Built from the risk-free curve"}, {Value: scenariosFile, Label: "From a scenario file"}},
		Blank:   "built from the risk-free curve",
		Note:    "The program rolls the risk-free curve forward for the base scenario and applies the BMA's eight shifts to it. Nothing else is entered."},
	{Basis: "ebs", In: vinClose, Key: "scenario_file", Section: vsecScenarios, Group: "Scenario-based approach scenarios", Order: 20, Label: "Scenario file", Kind: vkScenarioFile,
		Blank:    "no scenario file, so the nine are built from the risk-free curve",
		Note:     "The nine scenarios are read from the file as given. The standard approach still projects on the risk-free curve.",
		ShowWhen: &valuationWhen{Input: vinClose + ":scenarios", Values: []string{scenariosFile}}},
	indexHome("ebs", "Scenario-based approach scenarios", 30, false, ""),
	// Each curve's small print: %s the server's words on the table ("Spot
	// rates · 5 tenors").
	{Basis: "ebs", In: vinSetting, Key: "sba_curve", Section: vsecScenarios, Group: "Curves", Order: 10, Label: "Risk-free curve", CloseCarry: "curves", Kind: vkTable, Table: tableCurve, AtDate: true,
		Small: "%s · the base scenario follows its forward rates", Blank: "no scenario-based or standard approach value"},
	{Basis: "ebs", In: vinSetting, Key: "sa_curve", Section: vsecScenarios, Group: "Curves", Order: 20, Label: "Standard approach discount curve", CloseCarry: "curves", Kind: vkTable, Table: tableCurve, AtDate: true,
		Small: "%s", Blank: "no standard approach value"},
	{Basis: "ebs", In: vinSetting, Key: "rm_curve", Section: vsecScenarios, Group: "Curves", Order: 30, Label: "Risk margin curve", Kind: vkTable, CloseCarry: "curves", Table: tableCurve, AtDate: true,
		Small: "Risk-free, with no illiquidity premium · %s", Blank: "no risk margin",
		Note: "The standard approach projects cash flows on the risk-free curve's forward rates and discounts them at the standard approach discount curve, " +
			"so it is expected to differ from the scenario-based approach's base scenario."},

	// Capital (D21): the cost of capital rate (D31: no value ships, a blank
	// is 0), the risk margin curve read only (set in Scenarios and rates)
	// and each entity's modified ECR at the current close.
	{Basis: "ebs", In: vinSetting, Key: "coc_rate", Section: vsecCapital, Group: "Risk margin", Order: 10, Label: "Cost of capital rate", Unit: "a year", Kind: vkRate, Decimal: true,
		Small: "Blank: 0, so the risk margin is zero", Blank: "0, so the risk margin is zero", BlankSaves: 0.0},
	{Basis: "ebs", In: vinSee, Key: "rm_curve", Section: vsecCapital, Group: "Risk margin", Order: 20, Label: "Risk margin curve", Kind: vkSee, ReadOnly: true,
		Small: "Set in Scenarios and rates"},
	{Basis: "ebs", In: vinSetting, Key: "ecr", Section: vsecCapital, Group: "Modified ECR", Order: 10, Label: "Modified ECR", CloseCarry: "modified ECR", Kind: vkNumber, Per: "entity", PerClose: true,
		Blank: "no risk margin for the entity",
		Note: "Enter the modified ECR, not the full ECR: the capital requirement without the market risk that could be avoided. The full ECR overstates the risk margin. " +
			"It runs off in proportion to the entity's best estimate liability, and each year's amount is charged at the cost of capital rate and discounted on the risk margin curve."},

	// US statutory (UP1a: UP_overview's placement table, its words
	// exactly). Every row is Plain until the page spec named beside it
	// draws its kind; Capital has no row, so the rail does not list it (D7).
	//
	// Covered business (UP2a): under each covered entity its elections
	// (methods.csv's elections, a list per entity) and its records counted
	// by reserve method.
	{Basis: "us_stat", In: vinSetting, Key: "elections", Item: "vm20_early", Section: vsecCovered, Group: "elections", GroupPer: "entity", Order: 10,
		Label: "Value 2017 to 2019 issues under VM-20", Small: "Off: those issues stay on legacy formula reserves", Kind: vkItemSwitch, Per: "entity",
		Blank: "Off"},
	{Basis: "us_stat", In: vinSetting, Key: "elections", Item: "vm22_early", Section: vsecCovered, Group: "elections", GroupPer: "entity", Order: 20,
		Label: "Value 2026 to 2028 annuity issues under VM-22", Small: "VM-22 is not available in this version. Those issues stay on legacy formula reserves.",
		Kind: vkText, Per: "entity", ReadOnly: true, Fixed: "Not available in this version", Plain: true},
	{Basis: "us_stat", In: vinComputed, Key: "records_by_method", Section: vsecCovered, Group: "records by reserve method", GroupPer: "entity", Order: 10,
		Label: "Records by reserve method", Small: "Counts of records at %s, not amounts. Nothing is entered here.", Kind: vkCounts, ReadOnly: true,
		Parts: []choiceItem{{Value: "legacy", Label: "On legacy formula reserves"}, {Value: "vm20", Label: "On VM-20"}}},

	// Liabilities (UP2b, valuation_place_liabilities.go; the three VM-20
	// groups are subpages, valuationSubs, UP2c). The products on legacy
	// formula reserves are listed on a subpage of their own, whose row on
	// Liabilities is Reserve basis with their count.
	{Basis: "us_stat", In: vinComputed, Key: "legacy_products", Section: vsecLiabilities, Sub: subLegacyProducts, Group: "Legacy formula reserves", Order: 10, Label: "Reserve basis",
		Small: "Each product's own, set in its Valuation settings. Nothing is entered here.", Kind: vkProducts, ReadOnly: true},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.npr_rates.series", Section: vsecLiabilities, Group: "VM-20 net premium reserve", Order: 10,
		Label: "Moody's monthly average yields", Small: "The published series the interest rate is set from", Kind: vkTable, Table: tableAverages,
		Blank: "The net premium reserve is not calculated"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.npr_rates.seed", Section: vsecLiabilities, Group: "VM-20 net premium reserve", Order: 20,
		Label: "Starting interest rates", Small: "The rates in force in the starting year, by length of the guarantee", Kind: vkRateLine,
		Parts: []choiceItem{{Value: "year", Label: "Starting year"}, {Value: "le10", Label: "10 years or less"}, {Value: "10to20", Label: "Over 10, up to 20 years"}, {Value: "gt20", Label: "Over 20 years"}},
		Blank: "Year blank: the net premium reserve is not calculated. A rate blank: 0"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.prudent_estimate", Section: vsecLiabilities, Group: "VM-20 prudent estimate", Order: 10,
		Label: "Prudent-estimate assumptions", Small: "Mortality grading and lapse and expense margins. One of the model's sensitivities.", Kind: vkSensitivity,
		Blank: "No margins: each product's own assumptions"},
	// Liabilities › Exclusion test groups (UP2c): its opening line, the
	// two tests, then the groups' table (the business tested together,
	// each test's certification, the secondary guarantee's materiality).
	// A test not run (compile's exclusion_ratio and det_net_premium_test):
	// no group passes it by the test, so each group not certified as
	// passing it has the reserve it would excuse calculated (and, the
	// stochastic test not run, the deterministic reserve too: VM-20
	// 6.B.1.a, plan.yaml's dr gate "not set_ok or not det_ok").
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.elections.run_set", Section: vsecLiabilities, Sub: subExclusionGroups, Group: "Tests", Order: 10,
		Label: "Stochastic exclusion ratio test", Small: "Not run: each group not certified as passing it has its stochastic and deterministic reserves calculated",
		Kind: vkYesNo, Options: textRunOptions, Blank: "Run", BlankValue: "true"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.elections.run_det", Section: vsecLiabilities, Sub: subExclusionGroups, Group: "Tests", Order: 20,
		Label: "Deterministic exclusion test", Small: "Not run: each group not certified as passing it has its deterministic reserve calculated",
		Kind: vkYesNo, Options: textRunOptions, Blank: "Run", BlankValue: "true"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.exclusion_groups.blocks", Section: vsecLiabilities, Sub: subExclusionGroups, Group: "Groups", Order: 10,
		Label: "Business tested together", Kind: vkGroupTable, Blank: "Each reserving category in each block"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.elections.set_certified", Section: vsecLiabilities, Sub: subExclusionGroups, Group: "Groups", Order: 20,
		Label: "Stochastic exclusion ratio test", Kind: vkGroupMarks, Options: textCertifiedOptions, Blank: "Run"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.elections.det_certified", Section: vsecLiabilities, Sub: subExclusionGroups, Group: "Groups", Order: 30,
		Label: "Deterministic exclusion test", Kind: vkGroupMarks, Options: textCertifiedOptions, Blank: "Run"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.elections.non_material_sg", Section: vsecLiabilities, Sub: subExclusionGroups, Group: "Groups", Order: 40,
		Label: "Secondary guarantee", Kind: vkGroupMarks, Options: []choiceItem{{Value: "", Label: "Material"}, {Value: "marked", Label: "Not material"}},
		Blank: "Material"},
	// Liabilities › Stochastic reserve aggregation and › Amounts by group
	// (UP2c; the amounts the valuation's, not the close's, P6). The line
	// beneath the sets is the basis's own limitation (regimes/us_stat/
	// README.md, Simplifications).
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.subgroups.blocks", Section: vsecLiabilities, Sub: subAggregation, Group: "Sets of blocks", Order: 10,
		Label: "Blocks calculated together", Kind: vkBlockGroups, Blank: "Each block alone",
		Note: "A set is calculated together only where an exclusion test group covers the same blocks."},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.amounts.additional_amount", Section: vsecLiabilities, Sub: subAmounts, Group: "Groups", Order: 10,
		Label: textAdditional, Kind: vkGroupNumbers, Blank: "None: 0"},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.amounts.pimr", Section: vsecLiabilities, Sub: subAmounts, Group: "Groups", Order: 20,
		Label: textPIMR, Kind: vkGroupNumbers, Blank: "None: 0"},

	// Assets (UP2d): Table A of the close, the spreads it reads (set on
	// Reinvestment), Table K's line; the split of a block's starting assets
	// between reserve methods (drawn only where a block holds both, UP2d).
	{Basis: "us_stat", In: vinCloseTable, Key: "replace.defaults.baseline_table", Section: vsecAssets, Group: "Default costs", Order: 10, AtDate: true,
		Label: "Baseline default costs, NAIC Table A", CloseCarry: "NAIC Table A", Small: "Published each quarter", Kind: vkTable, Table: tableCostWAL, Blank: "That part of the default cost is zero"},
	{Basis: "us_stat", In: vinSee, Key: vinCloseTable + ":replace.defaults.current_spread_table", Section: vsecAssets, Group: "Default costs", Order: 20, AtDate: true,
		Label: "Spreads the default cost reads", Small: "NAIC Tables F and G and Tables H and I, entered on Reinvestment", Kind: vkSee, ReadOnly: true,
		SeeAlso: []string{vinCloseTable + ":replace.defaults.long_term_spread_table"}},
	{Basis: "us_stat", In: vinText, Key: "table_k", Section: vsecAssets, Group: "Default costs", Order: 30, AtDate: true,
		Kind: vkLine, ReadOnly: true, Note: "The maximum net spread adjustment factors (Table K) are the program's."},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.asset_split.driver", Section: vsecAssets, Group: "Starting assets", Order: 10,
		Label: "Split between reserve methods", Small: "How a block's starting assets are divided between its legacy and VM-20 records", Kind: vkChoice,
		Options: []choiceItem{{Value: reporting.SplitStatutoryReserve, Label: "By statutory reserve"}, {Value: reporting.SplitPVLiability, Label: "By present value of liabilities"}, {Value: reporting.SplitSpecified, Label: "Typed shares"}},
		Blank:   "By statutory reserve", BlankValue: reporting.SplitStatutoryReserve, DrawnIf: condMixedBlocks},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.asset_split.shares.legacy", Section: vsecAssets, Group: "Starting assets", Order: 20,
		Label: "Share for legacy formula reserves", Small: "In proportion", Kind: vkNumber, Blank: "A method given none has none", DrawnIf: condMixedBlocks,
		ShowWhen: &valuationWhen{Input: vinBlock + ":us_stat.asset_split.driver", Values: []string{reporting.SplitSpecified}}},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.asset_split.shares.vm20", Section: vsecAssets, Group: "Starting assets", Order: 30,
		Label: "Share for VM-20", Small: "In proportion", Kind: vkNumber, Blank: "A method given none has none", DrawnIf: condMixedBlocks,
		ShowWhen: &valuationWhen{Input: vinBlock + ":us_stat.asset_split.driver", Values: []string{reporting.SplitSpecified}}},
	// (UP2d §2.3) By present value of liabilities: the curve it reads, on
	// Scenarios and rates, and what a blank one means.
	{Basis: "us_stat", In: vinSee, Key: vinMarket + ":" + marketSplitCurve, Section: vsecAssets, Group: "Starting assets", Order: 40,
		Label: "Curve for the starting asset split", Small: "Set in Scenarios and rates. While it is blank, the split falls back to statutory reserve.", Kind: vkSee, ReadOnly: true,
		DrawnIf: condMixedBlocks, ShowWhen: &valuationWhen{Input: vinBlock + ":us_stat.asset_split.driver", Values: []string{reporting.SplitPVLiability}}},

	// Reinvestment (UP2d): Tables F and G, H and I of the close; the
	// company strategy, read only; the alternative investment strategy
	// (P8).
	{Basis: "us_stat", In: vinCloseTable, Key: "replace.defaults.current_spread_table", Section: vsecReinvestment, Group: "Spreads", Order: 10, AtDate: true,
		Label: "Current spreads, NAIC Tables F and G", CloseCarry: "Tables F and G", Small: "Published each quarter", Kind: vkTable, Table: tableSpreadWAL, Blank: "Each block's own spreads; the default cost's spread part is zero"},
	{Basis: "us_stat", In: vinCloseTable, Key: "replace.defaults.long_term_spread_table", Section: vsecReinvestment, Group: "Spreads", Order: 20, AtDate: true,
		Label: "Long-term spreads, NAIC Tables H and I", CloseCarry: "Tables H and I", Small: "Published each quarter", Kind: vkTable, Table: tableSpreadWAL, Blank: "Each block's own spreads; the default cost's spread part is zero",
		Needs: []valuationNeed{{Input: vinCloseTable + ":" + closeCurrentTable, Blank: "Reinvestment uses each block’s own spreads while current spreads are blank."}}},
	{Basis: "us_stat", In: vinText, Key: "company_strategy", Section: vsecReinvestment, Group: "Strategy", Order: 10,
		Label: "Company strategy", Small: "Each block's own, set in Structure › Entities", Kind: vkLinked, ReadOnly: true, Fixed: textBlockOwn},
	{Basis: "us_stat", In: vinBlock, Key: "us_stat.vm20.elections.alt_strategy_demonstrated", Section: vsecReinvestment, Group: "Strategy", Order: 20,
		Label: "Alternative investment strategy", Small: "The prescribed alternative buys public non-callable corporate bonds, half A and half AA, at the company strategy's weighted average life",
		Kind: vkChoice, Options: []choiceItem{{Value: "false", Label: "Run both and hold the larger"}, {Value: "true", Label: "Demonstrated: the company's strategy only"}},
		Blank: "Run both and hold the larger", BlankValue: "false"},

	// Scenarios and rates (UP2e): the close's three scenario sets by their
	// names in its market file (the plan's market.<set>); the curve the
	// starting asset split discounts at, drawn only while it is by present
	// value of liabilities.
	{Basis: "us_stat", In: vinMarket, Key: "shock_sets.vm20_exclusion", Section: vsecScenarios, Group: "Scenarios", Order: 10, AtDate: true,
		Label: "Exclusion test scenarios", Small: "The 16 prescribed scenarios", Kind: vkDatedScenarios, Blank: "The stochastic exclusion ratio test is not calculated"},
	{Basis: "us_stat", In: vinMarket, Key: "shock_sets.vm20_deterministic", Section: vsecScenarios, Group: "Scenarios", Order: 20, AtDate: true,
		Label: "Deterministic reserve scenario", Small: "Scenario 12. Usually in the exclusion test file.", Kind: vkDatedScenarios, Blank: "The deterministic reserve is not calculated",
		Options: []choiceItem{{Value: vinMarket + ":shock_sets.vm20_exclusion", Label: "Same file as the exclusion test scenarios"}}},
	{Basis: "us_stat", In: vinMarket, Key: "shock_sets.vm20_stochastic", Section: vsecScenarios, Group: "Scenarios", Order: 30, AtDate: true,
		Label: "Stochastic scenarios", Small: "The prescribed stochastic set", Kind: vkDatedScenarios, Blank: "The stochastic reserve is not calculated"},
	indexHome("us_stat", "Scenarios", 40, true, textIndexVM20),
	{Basis: "us_stat", In: vinBlock, Key: vm20IndexFundsKey, Section: vsecScenarios, Group: "Indices", Order: 10,
		Label: "Index", Kind: vkChoice, Blank: vm20IndexBlank, Small: vm20IndexHint, BlankValue: "", Expand: valuationIndexRows},
	{Basis: "us_stat", In: vinCloseOption, Key: vm20RiskFreeKey, Section: vsecScenarios, Group: "Option pricing", Order: 10, AtDate: true,
		Label: "Risk-free rate", Small: "Prices the indexed credit above the floor in the net premium reserve.", Kind: vkRate,
		Blank: vm20OptionBlank, CloseCarry: "option pricing", Expand: valuationOptionRows},
	{Basis: "us_stat", In: vinMarket, Key: marketSplitCurve, NamedBy: "us_stat.asset_split.curve", Section: vsecScenarios, Group: "Curves", Order: 10, AtDate: true,
		Label: "Curve for the starting asset split", Kind: vkTable, CloseCarry: "starting asset split curve", Table: tableCurve, Blank: "The split falls back to statutory reserve",
		ShowWhen: &valuationWhen{Input: vinBlock + ":us_stat.asset_split.driver", Values: []string{reporting.SplitPVLiability}}},

	// IFRS 17 (IP2c: IP_overview's placement table, Covered business and
	// Actuals). Covered business: each entity's blocks and how their
	// cohorts are formed (valuation_cohorts_by.go).
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.blocks", Section: vsecCovered, Group: "cohorts", GroupPer: "entity", Order: 10,
		Label: "Cohorts by", Small: "A cohort carries one contractual service margin. The program forms the cohorts; only \"Cohorts by\" is chosen here.",
		Kind: vkChoiceTable, Options: cohortsByOptions, Blank: "Product type", BlankValue: reporting.IFRS17CohortsByBlank,
		Note: "Product type (the blank): a cohort is the contracts of one product type issued in one fiscal year, split by profitability when first recognized. " +
			"Whole block: every product in the block shares the cohort of its issue year, as for a deal measured as one contract. A cohort never holds contracts of two blocks."},
	// Actuals: the current close's actuals file, never carried to a new
	// close.
	{Basis: "ifrs17", In: vinClose, Key: reporting.ActualsKey, Section: vsecActuals, Group: "Actuals", Order: 10, AtDate: true,
		Label: "Actuals file", Small: "The cash received and paid since the prior close, by product.", Kind: vkFile, Blank: "Every amount is taken as expected"},
	{Basis: "ifrs17", In: vinText, Key: actualsTemplateKey, Section: vsecActuals, Group: "Actuals", Order: 20, AtDate: true, ReadOnly: true,
		Label: "A blank file to fill in", Small: "One row for each product and item of this valuation", Kind: vkSaveFile, Blank: "Save a template…"},
	{Basis: "ifrs17", In: vinComputed, Key: actualsGivenKey, Section: vsecActuals, Group: "What the file gives", Order: 30, ReadOnly: true,
		Label: "What the file gives", Small: "Read from the file. Nothing is entered here.", Kind: vkAmounts,
		Note: "A dash is an amount the file does not give: it is taken as expected."},
	// Opening at the first close (P8): only while the first close is the
	// valuation's only close and is not signed off (valuation_opening.go).
	{Basis: "ifrs17", In: vinBlock, Key: openingKey, Section: vsecActuals, Group: "Opening at the first close", Order: 10, DrawnIf: condFirstClose,
		Label: "Contracts already in force", Kind: vkChoice,
		Options: []choiceItem{{Value: reporting.IFRS17OpeningBlank, Label: "Start fresh"}, {Value: "given", Label: "Imported balances"}},
		Blank:   "Start fresh", BlankValue: reporting.IFRS17OpeningBlank,
		Notes: map[string]string{"": textStartFresh, reporting.IFRS17OpeningBlank: textStartFresh}},
	{Basis: "ifrs17", In: vinCloseInput, Key: period.RoleOpening, Section: vsecActuals, Group: "Opening at the first close", Order: 20, DrawnIf: condFirstClose,
		Label: "Opening balances file", Small: "Each cohort's contractual service margin, loss component and locked-in curve",
		Kind: vkFile, Blank: "Start fresh",
		ShowWhen: &valuationWhen{Input: vinBlock + ":" + openingKey, Values: []string{"given"}}},

	// IFRS 17 (IP2d: IP_overview's placement table, Methodology,
	// Liabilities, Risk adjustment, Scenarios and rates; the basis's own
	// facts in valuation_ifrs17_inputs.go). Methodology: the contractual
	// service margin's two choices, after the frame's date and horizon.
	{Basis: "ifrs17", In: vinSetting, Key: "premium_experience", Section: vsecMethodology, Group: "Contractual service margin", Order: 10,
		Label: "Premiums received that differ from those expected", Small: "Whether the difference relates to future service or to the period", Kind: vkChoice,
		Options:      []choiceItem{{Value: "future_service", Label: "Adjust the contractual service margin"}, {Value: "current_service", Label: "Count in the period's result"}},
		BlankDefault: true, BlankValue: "future_service"},
	{Basis: "ifrs17", In: vinSetting, Key: "coverage_units_discount", Section: vsecMethodology, Group: "Contractual service margin", Order: 20,
		Label: "Coverage units", Small: "How future service is weighed when the margin is released", Kind: vkChoice,
		Options:      []choiceItem{{Value: "locked_in", Label: "Discounted at the locked-in curve"}, {Value: "none", Label: "Not discounted"}},
		BlankDefault: true, BlankValue: "locked_in"},
	// Liabilities: two tables of the valuation's products (kind
	// member_table, valuation_members.go), the margin, each treaty's
	// non-performance.
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.lines.*.in_scope", Section: vsecLiabilities, Group: "Measurement, by product", Order: 10,
		Label: "In scope", Small: "A blank is the program's choice for the product type.", Kind: vkMemberTable, Cell: vkBool, Per: "line",
		Blank: "In scope", BlankValue: true},
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.lines.*.coverage_units", Section: vsecLiabilities, Group: "Measurement, by product", Order: 20,
		Label: "Coverage units", Kind: vkMemberTable, Cell: vkChoice, Per: "line", Options: ifrs17CoverageUnitOptions,
		Blank: "The product type's own", CellWhen: ifrs17InScope},
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.lines.*.investment_component", Section: vsecLiabilities, Group: "Measurement, by product", Order: 30,
		Label: "Investment component", Kind: vkMemberTable, Cell: vkChoice, Per: "line", Options: ifrs17InvestmentOptions,
		Blank: "The product type's own", CellWhen: ifrs17InScope},
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.lines.*.illiquidity_premium", Section: vsecLiabilities, Group: "Measurement, by product", Order: 40,
		Label: "Illiquidity premium", Kind: vkMemberTable, Cell: vkRate, Per: "line", Blank: "0", BlankValue: 0.0, CellWhen: ifrs17InScope},
	{Basis: "ifrs17", In: vinSetting, Key: "maintenance_expense_share", Section: vsecLiabilities, Group: "Expenses, finance income and the onerous test, by product", Order: 10,
		Label: "Maintenance expenses that count", Small: "The two expense columns are shares from 0 to 1. Blank: all of them.", Kind: vkMemberTable, Cell: vkRate, Per: "line",
		Blank: "1: all of them"},
	{Basis: "ifrs17", In: vinSetting, Key: "acquisition_expense_share", Section: vsecLiabilities, Group: "Expenses, finance income and the onerous test, by product", Order: 20,
		Label: "Acquisition expenses that count", Kind: vkMemberTable, Cell: vkRate, Per: "line", Blank: "1: all of them"},
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.lines.*.finance_income", Section: vsecLiabilities, Group: "Expenses, finance income and the onerous test, by product", Order: 30,
		Label: "Finance income or expenses", Kind: vkMemberTable, Cell: vkChoice, Per: "line", Options: ifrs17FinanceOptions,
		Blank: "Profit or loss", BlankValue: reporting.IFRS17FinanceIncomeBlank},
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.lines.*.onerous_ra_load", Section: vsecLiabilities, Group: "Expenses, finance income and the onerous test, by product", Order: 40,
		Label: "Onerous test load", Kind: vkMemberTable, Cell: vkRate, Per: "line", Blank: "Prior close: the product's ratio of risk adjustment to outflows at the prior close",
		Note: textIFRS17Commissions},
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.groups.no_significant_risk_margin", Section: vsecLiabilities, Group: "Profitability when first recognized", Order: 10,
		Label: "Margin for no significant possibility of becoming onerous", Small: "A share of the present value of premiums.", Unit: "share", Kind: vkRate,
		Blank: "No contract is put in that profitability"},
	{Basis: "ifrs17", In: vinBlock, Key: "ifrs17.treaties.*.non_performance", Section: vsecLiabilities, Group: "Reinsurance held", Order: 10,
		Label: "Reinsurer's non-performance", Small: "The share of expected recoveries not expected to be paid.", Unit: "share", Kind: vkRate, Blank: "0",
		Expand: ifrs17TreatyRows},
	// Risk adjustment (a section of its own): each product's method, each
	// entity's stresses, the cost of capital rate, the confidence level.
	{Basis: "ifrs17", In: vinSetting, Key: "ra_method", Section: vsecRisk, Group: "Method", Order: 10,
		Label: "Method", Small: textIFRS17RAMethod, Kind: vkMemberTable, Cell: vkChoice, Per: "line",
		Options: ifrs17RAMethodOptions, BlankDefault: true},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_supplied", Section: vsecRisk, Group: "Method", Order: 20,
		Label: "Supplied risk adjustment", Kind: vkMemberTable, Cell: vkNumber, Per: "line",
		Parts: []choiceItem{{Value: "share", Label: "Supplied share of outflows"}, {Value: "amount", Label: "Supplied amount"}},
		Blank: "None: under Supplied, a product given neither has no risk adjustment", Note: textIFRS17Calibrate,
		CellWhen: &valuationWhen{Input: vinSetting + ":ra_method", Values: []string{"supplied"}}},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_mortality_shock", Section: vsecRisk, Group: "stresses", GroupPer: "entity", Order: 10,
		Label: "Mortality increase", Small: textIFRS17Shock, Unit: "share", Kind: vkMemberField, Cell: vkRate, Per: "entity", Blank: textIFRS17ShockBlank},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_longevity_shock", Section: vsecRisk, Group: "stresses", GroupPer: "entity", Order: 20,
		Label: "Longevity (mortality decrease)", Small: textIFRS17Shock, Unit: "share", Kind: vkMemberField, Cell: vkRate, Per: "entity", Blank: textIFRS17ShockBlank},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_lapse_up_shock", Section: vsecRisk, Group: "stresses", GroupPer: "entity", Order: 30,
		Label: "Lapse increase", Small: textIFRS17Shock, Unit: "share", Kind: vkMemberField, Cell: vkRate, Per: "entity", Blank: textIFRS17ShockBlank},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_lapse_down_shock", Section: vsecRisk, Group: "stresses", GroupPer: "entity", Order: 40,
		Label: "Lapse decrease", Small: textIFRS17Shock, Unit: "share", Kind: vkMemberField, Cell: vkRate, Per: "entity", Blank: textIFRS17ShockBlank},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_expense_shock", Section: vsecRisk, Group: "stresses", GroupPer: "entity", Order: 50,
		Label: "Expense increase", Small: textIFRS17Shock, Unit: "share", Kind: vkMemberField, Cell: vkRate, Per: "entity", Blank: textIFRS17ShockBlank},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_correlation", Section: vsecRisk, Group: "stresses", GroupPer: "entity", Order: 60,
		Label: "Correlations between the stresses", Small: "A table over the five stresses", Kind: vkFile, Per: "entity",
		Blank: "The larger of the two lapse losses, plus the larger of mortality and longevity, plus expenses"},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_coc_rate", Section: vsecRisk, Group: "Cost of capital", Order: 10,
		Label: "Cost of capital rate", Small: "Read under the cost of capital method only", Unit: "a year", Kind: vkRate,
		Blank: "Under that method the risk adjustment is not calculated"},
	{Basis: "ifrs17", In: vinSetting, Key: "ra_confidence_level", Section: vsecRisk, Group: "Disclosure", Order: 10,
		Label: "Confidence level", Small: "Given, never calculated", Unit: "share", Kind: vkRate, Blank: "The disclosure says it is not given"},
	// Scenarios and rates: the current close's curve (EBS's curve table)
	// and its stochastic scenarios (the frame's scenario file, under the
	// basis's set, ifrs17_stochastic).
	{Basis: "ifrs17", In: vinSetting, Key: "current_curve", Section: vsecScenarios, Group: "Curves", Order: 10, AtDate: true,
		Label: "Current discount curve", Small: "%s · each product's illiquidity premium is added to it (Liabilities)", CloseCarry: "curves",
		Kind: vkTable, Table: tableCurve, Blank: "Nothing is measured"},
	{Basis: "ifrs17", In: vinClose, Key: "scenario_file", Section: vsecScenarios, Group: "Scenarios", Order: 10, AtDate: true,
		Label: "Stochastic scenarios", Small: "Used in place of the one path on the curve's own forward rates", Kind: vkScenarioFile,
		Blank: "One path on the curve's forward rates"},
	indexHome("ifrs17", "Scenarios", 20, true, ""),
}

// The IFRS 17 rows' words (IP2d).
const (
	textIFRS17Shock      = "Each stress changes one assumption by this share. Blank: that stress is not run and adds nothing."
	textIFRS17ShockBlank = "That stress is not run and adds nothing"
)

// ifrs17InScope: a product's cell is quiet while the product is not in
// scope.
var ifrs17InScope = &valuationWhen{Input: vinBlock + ":ifrs17.lines.*.in_scope", Values: []string{"true"}}

// marketSplitCurve is the close's curve the starting asset split
// discounts at (its name the valuation file's us_stat.asset_split.curve,
// NamedBy).
const marketSplitCurve = "curves.asset_split"

// The two-way choices of the exclusion tests: run (the blank) or not, and
// a group's certification.
var (
	textRunOptions       = []choiceItem{{Value: "true", Label: "Run"}, {Value: "false", Label: "Do not run"}}
	textCertifiedOptions = []choiceItem{{Value: "", Label: "Run"}, {Value: "marked", Label: "Certified"}}
)

// valuationHomeless are the inputs deliberately not shown on a valuation's
// page, by basis and input ("<in>:<key>"), with why.
var valuationHomeless = map[string]map[string]string{
	"ebs": {
		"setting:" + sbaAssetRulesSetting: "the SBA asset rules file is the valuation's own: the page writes it and never shows it (D14)",
		"close:market":                    "the close's curves file: its curves are tables on Scenarios and rates (P3, VP2d)",
		"market:shock_sets.shocks":        "the nine scenarios: built from the risk-free curve or read from a scenario file, the rows The nine scenarios and Scenario file (VP2d)",

		"rules:asset_overlay":                              "the file's own name, written by the program",
		"rules:label":                                      "the file's own label, written by the program",
		"rules:forbid":                                     "the program's rules forbid borrowing; a valuation adds no restriction (P4)",
		"rules:cash.borrowing_rate":                        "borrowing is forbidden in a scenario-based solve (P4)",
		"rules:replace.templates":                          "what a strategy buys goes with it: the reinvestment strategy's choice writes both (P8)",
		"rules:replace.realized_gains":                     "how gains are booked is the statements', not an SBA rule",
		"rules:replace.defaults.rating_columns":            "which row of the cost tables a rating reads: the shipped tables' own, carried with them; not offered (P7)",
		"rules:replace.defaults.replaces_holding_rates":    "the tables replace every holding's own default rate, as the shipped rules do; carried with the tables, not offered (P7)",
		"rules:replace.defaults.scalar_by_projection_year": "a flat rate's multiplier by year is not offered on an EBS valuation (P7)",
		"rules:replace.defaults.expected_loss_annualized":  "the shipped tables' own form; not offered (P7)",
		"rules:replace.defaults.downgrade_annualized":      "the shipped tables' own form; not offered (P7)",
		"rules:replace.defaults.downgrade_share":           "each block's downgrade cost phase-in replaces it (Assets › Credit)",
		"rules:replace.defaults.pbr_rating_table":          "VM-20's, not read by EBS's methods",
		"rules:replace.defaults.baseline_table":            "VM-20's, not read by EBS's methods",
		"rules:replace.defaults.current_spread_table":      "VM-20's, not read by EBS's methods",
		"rules:replace.defaults.long_term_spread_table":    "VM-20's, not read by EBS's methods",
		"rules:replace.spreads.method":                     "VM-20's spread method, not EBS's",
		"rules:replace.spreads.pbr_rating_table":           "VM-20's, not read by EBS's spreads",
		"rules:replace.spreads.rating_columns":             "VM-20's, not read by EBS's spreads",
		"rules:reinvest_as.label":                          "VM-20's alternative investment strategy, not EBS's",
		"rules:reinvest_as.frequency":                      "VM-20's alternative investment strategy, not EBS's",
		"rules:reinvest_as.mix":                            "VM-20's alternative investment strategy, not EBS's",
	},
	// IP2d §0.1.
	"ifrs17": {
		"market:shock_sets.ifrs17_stochastic": "the stochastic scenarios: a scenario file given in their place, the row Stochastic scenarios (Scenarios and rates)",
	},
	// UP1a §3.
	"us_stat": {
		"block:us_stat.asset_adequacy":                     "configured in the valuation file until ACT-115 adds the asset adequacy controls",
		"block:us_stat.asset_split.curve":                  "the curve's name: the page offers the close's one curve (Scenarios and rates)",
		"block:us_stat.vm20.asset_rules":                   "the company's VM-20 asset rules file: the program writes it from the close's tables and never shows it (P2)",
		"block:us_stat.vm20.subgroups.name":                "a set of blocks' name: the page writes it",
		"block:us_stat.vm20.exclusion_groups.name":         "an exclusion test group's name: the page writes it",
		"block:us_stat.vm20.amounts.group":                 "the exclusion test group the amounts are for: the page writes it, a line per group",
		"close_table:replace.spreads.table":                "the same NAIC Tables F and G as current spreads: written with them",
		"close_table:replace.spreads.long_term_table":      "the same NAIC Tables H and I as long-term spreads: written with them",
		"close_table:replace.defaults.pbr_rating_table":    "VM-20 Table K: the program's (Assets says so in a line)",
		"close_table:replace.spreads.pbr_rating_table":     "VM-20 Table K: the program's (Assets says so in a line)",
		"close_table:replace.spreads.rating_columns":       "which row a PBR credit rating reads: the program's",
		"close_table:replace.defaults.rating_columns":      "the BMA cost tables' rows by rating: not read by VM-20's default costs",
		"close_table:replace.defaults.expected_loss_table": "a BMA cost table: not read by VM-20's default costs",
		"close_table:replace.defaults.downgrade_table":     "a BMA cost table: not read by VM-20's default costs",
	},
}

// valuationHomesFor are the rows a basis's valuation shows, in the table's
// order (regime "" for a valuation with no basis: its file's own keys).
func valuationHomesFor(regime string) []valuationHome {
	var out []valuationHome
	for _, h := range valuationHomes {
		if h.Basis == "" || h.Basis == regime {
			out = append(out, h)
		}
	}
	return out
}

// basisReadsRules: the basis has rows in its SBA asset rules file.
func basisReadsRules(regime string) bool {
	for _, h := range valuationHomesFor(regime) {
		if h.In == vinRules {
			return true
		}
	}
	return false
}
