package gui

// The product page's layout: where each assumption sits, per product type.
// A layout is the page's sections in the ordering rule's order (SPEC_UI_v2
// §3: Policies, Product features, money in, credits, charges, decrements,
// distribution costs, Riders, Reinsurance, Modeling), each shown as a page
// of its own (#/product/<line>/<section>) and listed in the index; a
// section is a list of blocks (a group, its heading above it), each block
// a list of items: a field, a feature's chunk (its switch, or its
// section's master switch, and its items), an in-force line, a read-back,
// a sub-page's row or a crumb. A block with Sub is a sub-page of its section
// (#/product/<line>/<section>/<sub>), a row on the section's page.
// Placement comes only from here; the field table (assumptions.go) says
// what a key is, the layout where it goes and whether a new product starts
// it blank (BlankStart). No input is required (the project rules, "Nothing is
// required, nothing nags"). Served in the schema (schema.layouts, by product
// type) and drawn by form.js.
//
// A product gets its own layout by a file of its own (layout_fda.go) and
// one line in productLayouts; the others are drawn by the mechanical
// fallback (layout_fallback.go) until theirs lands.

import (
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// productLayouts are the products with a layout of their own, one line
// each.
var productLayouts = map[string]*pageLayout{
	projection.ProductFDA:       &fdaLayout,
	projection.ProductFIA:       &fiaLayout,
	projection.ProductEndowment: &endowmentLayout,
	projection.ProductPreneed:   &preneedLayout,
	projection.ProductWholeLife: &wholeLifeLayout,
	projection.ProductTerm:      &termLayout,
	projection.ProductUL:        &ulLayout,
	projection.ProductIUL:       &iulLayout,
	projection.ProductISWL:      &iswlLayout,
	projection.ProductSPIA:      &spiaLayout,
}

// sectionInfo are the section ids a layout may use, in the ordering rule's
// order (SPEC_UI_v2 §3), with their titles: a product lists the ones it
// has, in this order (TestSectionOrder). Policies and Reinsurance are the
// product page's own (the in-force file, Policy details and values, New
// sales; reinsurance.js): their layout sections hold no blocks.
var sectionInfo = []struct{ ID, Title string }{
	{secPolicies, "Policies"},
	{secBalances, "Current balances"},
	{secFeatures, "Product features"},
	{secPremiums, "Premiums"},
	{secCrediting, "Crediting rates"},
	{secFixed, "Fixed account"},
	{secStrategies, "Index strategies"},
	{secDividends, "Dividends"},
	{secCharges, "COI and charges"},
	{secMortality, "Mortality"},
	{secLapse, "Lapse"},
	{secWithdrawals, "Partial withdrawals"},
	{secAnnuitization, "Annuitization"},
	{secLoans, "Loans"},
	{secCommissions, "Commissions"},
	{secExpenses, "Expenses"},
	{secRiders, "Riders"},
	{secReinsurance, "Reinsurance"},
	{secValuation, "Valuation settings"},
	{secModeling, "Modeling"},
}

// The section ids.
const (
	secPolicies      = "policies"
	secBalances      = "balances"
	secFeatures      = "features"
	secPremiums      = "premiums"
	secCrediting     = "crediting"
	secFixed         = "fixed"
	secStrategies    = "strategies"
	secDividends     = "dividends"
	secCharges       = "charges"
	secMortality     = "mortality"
	secLapse         = "lapse"
	secWithdrawals   = "withdrawals"
	secAnnuitization = "annuitization"
	secLoans         = "loans"
	secCommissions   = "commissions"
	secExpenses      = "expenses"
	secRiders        = "riders"
	secReinsurance   = "reinsurance"
	secValuation     = "valuation"
	secModeling      = "modeling"
)

// pageLayout is one product type's page.
type pageLayout struct {
	// Header are the fields beside the product's name (its basis name).
	Header []layoutItem `json:"header,omitempty"`
	// Note is one line at the top of the page (a SPIA's: where its
	// contract terms come from).
	Note     string          `json:"note,omitempty"`
	Sections []layoutSection `json:"sections"`
	// NotOnPage are the keys the product takes that the page does not
	// draw, with why: legacy keys.
	NotOnPage []notOnPage `json:"not_on_page,omitempty"`
}

// notOnPage is a key the page leaves out, and why.
type notOnPage struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// layoutSection is one page of the product: its id (secPremiums, ...),
// title and blocks. Switch names the feature whose master switch heads it
// ("policy_loans", "riders", ...; "" for a section every policy has):
// off, the section shows only its switch, and the index says Off; or a
// switch its page draws itself (pageSwitches: the fixed account, which
// adds or removes a strategy). Listed: its sub-pages are the items of a
// list its widget draws, one each (#/product/<line>/<section>/<n>, n the
// item's place in the list: the index strategies), beside its blocks'.
type layoutSection struct {
	ID     string        `json:"id"`
	Title  string        `json:"title"`
	Switch string        `json:"switch,omitempty"`
	Listed bool          `json:"listed,omitempty"`
	Blocks []layoutBlock `json:"blocks"`
}

// pageSwitches are the section switches a page draws itself, owning no
// keys of their own (no feature of the registry), by the products that
// have them: the fixed account's switch adds a method: fixed strategy and
// removes the fixed strategies (web/indexstrategies.js).
var pageSwitches = map[string][]string{
	"fixed_account": {projection.ProductFIA, projection.ProductIUL},
}

// layoutBlock is a sub-heading ("" for none) and its items: a group on
// its section's page, or, with Sub, a sub-page of its own (its id in the
// route), drawn on the section's page as a row titled Heading.
type layoutBlock struct {
	Heading string `json:"heading,omitempty"`
	Sub     string `json:"sub,omitempty"`
	// Title is a sub-page's title (its row's label and the page's title)
	// when the sub-page is several groups (subPage): every block with the
	// same Sub is one group of that page, under its Heading. Blank: the
	// sub-page is this one block, titled Heading.
	Title string `json:"title,omitempty"`
	// Summary, on a sub-page's first block, names the describer whose
	// words are its row's small line on the section's page (a value
	// summary: "Option from the in-force file · corridor GPT · matures at
	// 121"), given the sub-page's keys' values.
	Summary string `json:"summary,omitempty"`
	// Switch, on a sub-page, names the feature whose master switch heads
	// it (secondary guarantees), as a section's does.
	Switch string `json:"switch,omitempty"`
	// Note is one line under the heading.
	Note string `json:"note,omitempty"`
	// Advanced: drawn only with Advanced on (the fallback's Advanced
	// section).
	Advanced bool         `json:"advanced,omitempty"`
	Items    []layoutItem `json:"items"`
	// Table draws the block as one table (its widget: the commissions'
	// schedule and the expenses in use, commissions.go, over its items).
	Table *blockTable `json:"table,omitempty"`
	// Groups: the block's widget draws its own kit groups (each a heading
	// and a box: the crediting rates' Current rate, Renewal rate, ...), so
	// on a kit page the block has no heading or box of its own; Heading
	// is used while searching, where the widget is not.
	Groups bool `json:"groups,omitempty"`
	// TableOf, on a sub-page, makes it the full-width page of the table
	// file that key names (UI01_3c): the file, what uses it, the block's
	// items (its rate basis), the grid and its read-back. It is reached
	// from the table source field's chevron, not listed as a row.
	TableOf string `json:"table_of,omitempty"`
}

// blockTable draws a block as one table (its widget). Key is the block's
// read-back (a describer in describers). In overrides mode and while
// searching the items are drawn one by one as any block's.
type blockTable struct {
	Widget string `json:"widget"`
	Key    string `json:"key"`
}

// Item kinds.
const (
	itemField   = "field"   // a field, by Key
	itemFeature = "feature" // a feature's chunk: Feature, Master, Items
	itemInforce = "inforce" // a read-only line: an in-force field (Key) the product reads
	// itemSub is a row inside a group leading to a sub-page of the section
	// (Sub): its label, summary, On or Off and chevron, as the sub-page
	// rows are (a whole life's Cash values under Nonforfeiture).
	itemSub = "sub"
	// itemReadBack ends a block in one read-back over several fields: the
	// words of Key's describer for the values of Fields.
	itemReadBack = "read_back"
	// itemView is another page's view of a field placed elsewhere (Key,
	// drawn by Widget): the Fixed account's view of the strategies list.
	// It is no placement of the key (TestLayoutsPlaceEveryKey), search
	// and an old route find the key where its field is.
	itemView = "view"
	// itemCrumb is a muted row naming an input set on another section's
	// page (Label, Sub that section's id): "Premium tax · Set on Premiums ›"
	// (UI01_decisions Rule 7). No placement of a key.
	itemCrumb = "crumb"
	// itemFormula is a group's formula line (an asset class's "After the
	// interest-only months, each payment is level …"): the words of Key's
	// class describer (classDescribers) for the values of Fields, asked
	// again after a change to any, drawn as the kit's formula at the end
	// of its group. No placement of a key.
	itemFormula = "formula"
	// itemElsewhere is a read-only row of a value set on another page (a
	// class's Defaulted principal, the portfolio's default method): its
	// label, its small line (Help) and the value's words and link, which
	// the page gives (ctx.elsewhere(Key)). No placement of a key.
	itemElsewhere = "elsewhere"
)

// layoutItem is one thing in a block.
type layoutItem struct {
	Kind string `json:"kind"`
	Key  string `json:"key,omitempty"`
	// Label and Help replace the field's for this product; Options its
	// choice's option labels.
	Label   string       `json:"label,omitempty"`
	Help    string       `json:"help,omitempty"`
	Options []choiceItem `json:"options,omitempty"`
	// BlankStart: a key a new product leaves out (nothing written) and a
	// file that leaves it out shows blank (blankKeys), not at the field's
	// Default: its blank meaning (the loader's, assumptionField.Blank) is
	// none, not the Default (no deaths, no lapses, no surrender charge, no
	// COI; SPEC_E1b, UI02_2a). Never needed: blank is a value.
	BlankStart bool `json:"blank_start,omitempty"`
	// Muted: a neutral value (a scale's 1, an addition's 0) shown muted
	// until changed.
	Muted bool `json:"muted,omitempty"`
	// Fixed: an asset class's holdings field its class type fixes in the
	// format (Schedule BA debt's statement schedule, AC2b): shown muted
	// with "set by the class type", not set.
	Fixed bool `json:"fixed,omitempty"`
	// ShownWhen: drawn only while a switch or a value holds.
	ShownWhen *shownWhen `json:"shown_when,omitempty"`
	// A feature's chunk: Master when its section's master switch switches
	// it (no switch of its own; drawn while on), else a page switch.
	Feature string       `json:"feature,omitempty"`
	Master  bool         `json:"master,omitempty"`
	Items   []layoutItem `json:"items,omitempty"`
	// Unpicked: a field of a tick list placed on a page of its own (premium
	// tax, on Premiums), drawn whether or not its pick is ticked.
	Unpicked bool `json:"unpicked,omitempty"`
	// Takers, on an every-product sensitivity's page (everyLayout), is a
	// row's tooltip when not every product takes it ("fda, ul; not term").
	Takers string `json:"takers,omitempty"`
	// Subhead, on an item in a chunk, starts a sub-block of the chunk
	// under this heading (post-level term's Premium, Shock lapse, ...).
	Subhead string `json:"subhead,omitempty"`
	// Tags: a word under a block field's inner keys' names, by inner key
	// (the GLWB's Policyholder behavior).
	Tags map[string]string `json:"tags,omitempty"`
	// Parts name the inner keys a block field's widget draws (the
	// crediting's current, new business and renewal rates), each key
	// under the field's: the labels the engine's messages read in
	// (messagewords.go, EM_1).
	Parts []itemPart `json:"parts,omitempty"`
	// GuaranteeYears: a crediting block shows its guarantee period in
	// years while this holds (an FDA's MYGA answer).
	GuaranteeYears *shownWhen `json:"guarantee_years,omitempty"`
	// Widget draws the field with a page of its own in place of its kind's
	// editor (widgetIndexStrategies).
	Widget string `json:"widget,omitempty"`
	// Block: the field is drawn as a block of its own (its name above, its
	// rows under it): set with a widget, and on a V block (readBack).
	Block bool `json:"block,omitempty"`
	// ReadBack: the block ends in its read-back, the words of POST
	// /api/describe for the field's value (a describer in describers),
	// asked again after each change.
	ReadBack bool `json:"read_back,omitempty"`
	// Fields, on a block's read-back (itemReadBack), are the keys whose
	// values its describer reads, asked again after a change to any (on a
	// field with a widget, the other keys its widget reads: the shock
	// grid's surrender charge, lapse.go); Also
	// the keys the block does not draw, listed under "Also set in the
	// file" while the file sets them (the premium's modal factors).
	Fields []string `json:"fields,omitempty"`
	Also   []string `json:"also,omitempty"`
	// Extra, on a block's read-back, names a browser part drawn above the
	// words (editors["extra:<name>"](ctx), web/loans.js: the policy loans'
	// statements choice), which may give the describer more of the page's
	// context than the block's values (its context()).
	Extra string `json:"extra,omitempty"`
	// Formula, on a block's read-back, names the formula block drawn above
	// the words (a browser formula, "formula:<name>", in web/surrender.js),
	// computed again after a change to any of Fields.
	Formula string `json:"formula,omitempty"`
	// Column is the header of a field's value column in its range editor
	// ("Lapse rate per year", "% of account value").
	Column string `json:"column,omitempty"`
	// After is the rest of a number field's sentence, after its box ("of
	// the account value per year, free of the charge").
	After string `json:"after,omitempty"`
	// Draws, on a field with a widget, are the other fields its widget
	// draws (a sentence over three keys): they are not drawn on their own,
	// but while searching, when the widget is not used.
	Draws []string `json:"draws,omitempty"`
	// Varied: a number drawn as a varied input on a kit page (SPEC_UI_v2
	// §4 Varied inputs): "Varies by…" in its source menu opens the field
	// picker; varied by one field it is one row at rest (a summary and a
	// chevron) that expands in place into a source field per value and the
	// fallback last (web/varies.js variedInput); a schedule is one inline
	// grid, a column per value of the one field it varies by (pivotGrid).
	Varied bool `json:"varied,omitempty"`
	// Rows: the field's widget draws its own rows (a row and the sub-rows
	// under it: the scheduled premium and its share's base, the paying
	// period and its age), in place of the field's one row; drawn whether
	// or not the field's depends_on holds (the widget shows both states).
	Rows bool `json:"rows,omitempty"`
	// Groups: the field's widget draws whole groups (each its heading and
	// box: the index strategies' list, allocation and read-back), drawn
	// bare, outside any group of the block's.
	Groups bool `json:"groups,omitempty"`
	// Pick draws a choice, or a number with Options (each option's value
	// the number as text), as the pick-one control (ui.js segmented), its
	// options side by side, in place of a drop-down or a number box.
	Pick bool `json:"pick,omitempty"`
	// ItemGroups, on a list field's item, are the sub-headings its open
	// row groups the item's inputs under, each with its inner keys in
	// order; the keys no group names follow, under none.
	ItemGroups []itemGroup `json:"item_groups,omitempty"`
	// ItemOptions, on a list field, narrow a choice of its items to the
	// options this product takes, by inner key (the bases an expense or
	// commission item can be charged on).
	ItemOptions map[string][]string `json:"item_options,omitempty"`
	// Switches, on a rows widget's field, is the feature whose switch the
	// widget draws in its own rows (the mortality improvement's None):
	// the field is drawn while the feature is off, too.
	Switches string `json:"switches,omitempty"`
	// Max, on a paired input (widgetPaired), is the guaranteed maximum's
	// key, drawn beside the field: a second source field tabbed Max, or a
	// second column of its grid.
	Max string `json:"max,omitempty"`
	// Replaces, on a field, is the key it stands in place of: while the
	// field holds a value of a sensitivity's own, the key is written blank
	// (~), and back on Base with it (the premium load split at target in
	// place of the single load: the loader takes one or the other).
	Replaces string `json:"replaces,omitempty"`
	// TablePage, on a table file (v_path), is the sub-page of its section
	// that shows the table full width (a block with TableOf): the source
	// field's chevron leads there.
	TablePage string `json:"table_page,omitempty"`
	// Unit replaces the field's unit in its unit tab on this page ("$ / mo").
	Unit string `json:"unit,omitempty"`
	// Dropdown draws a choice as a dropdown, whatever its number of options
	// (not the segmented control: options too long to sit side by side).
	Dropdown bool `json:"dropdown,omitempty"`
	// Quiet: no help line under the label on a kit page (UI01 Rule 5: the
	// label says it); it stays the label's tooltip.
	Quiet bool `json:"quiet,omitempty"`
	// Sub, on an itemSub, is the sub-page the row leads to.
	Sub string `json:"sub,omitempty"`
	// Indent draws the field as a sub-row of the row above it (extended
	// term's cover under the election).
	Indent bool `json:"indent,omitempty"`
	// TableFile draws a table file (a path) as the table source field on
	// a kit page, a row like a scalar's (a v_path's always is).
	TableFile bool `json:"table_file,omitempty"`
	// Toggle draws a yes/no as a switch on a kit page (in place of the
	// Yes / No pick-one).
	Toggle bool `json:"toggle,omitempty"`
	// Source, on an in-force line, draws it as a source field on In-force
	// (its column; Unit its unit tab): a value the in-force file gives
	// each policy (the face, the premium-paying years). Its In-force pick
	// maps the field to a column of the line's file format (UI01_6a,
	// web/inforcemap.js).
	Source bool `json:"source,omitempty"`
	// Grid names a schedule's grid in its source menu: an asset class's
	// loanYear (by loan year) or projectionYear (by projection year), the
	// words in kit.js SOURCE_MENU; blank: by policy year.
	Grid string `json:"grid,omitempty"`
	// UnitIf makes the unit tab follow another in-force field's constant
	// (a bond's sink amount: dollars, or a share of original par).
	UnitIf *unitIf `json:"unit_if,omitempty"`
	// Blank is an asset class's in-force row's blank meaning where its home
	// declares one (assetHome.Blank), in place of its record's.
	Blank string `json:"blank,omitempty"`
	// Hint is the gray example an empty field shows in place of its blank
	// meaning (which stays its tooltip): a balloon extension's 0.01 while
	// its switch is on and the trigger is blank. Never a value.
	Hint string `json:"hint,omitempty"`
	// OnlyMapped, on a read-only in-force line (Muted), draws it only
	// while the format reads the field (an asset class's Already
	// extended, written by a rolled snapshot).
	OnlyMapped bool `json:"only_mapped,omitempty"`
	// SubPage and Crumb, on a crumb, are the sub-page of its section it
	// leads to and the words on its right ("Holdings › Prepayment
	// penalties ›"; blank: "Set on <section> ›").
	SubPage string `json:"sub_page,omitempty"`
	Crumb   string `json:"crumb,omitempty"`
}

// itemGroup is a sub-heading of a list item's open row and its inner keys.
// Pick, when set, is a pick-one control at its head choosing which of
// its keys are drawn (a rider's premium: a rate per 1,000 or a share of
// the base premium; picking one clears the others' keys). Own, when set,
// is the choice between the base's values (its keys unset) and the
// item's own (its keys drawn). Needs draws a key only while another is
// set (or while it holds a value itself).
type itemGroup struct {
	Heading string            `json:"heading"`
	Keys    []string          `json:"keys"`
	Pick    *itemPick         `json:"pick,omitempty"`
	Own     *itemOwn          `json:"own,omitempty"`
	Needs   map[string]string `json:"needs,omitempty"`
}

// itemPick is an item group's pick-one control: its label and options,
// each the keys it draws.
type itemPick struct {
	Label   string           `json:"label"`
	Options []itemPickOption `json:"options"`
}

// itemPickOption is one option of an item group's pick-one control.
type itemPickOption struct {
	Label string   `json:"label"`
	Keys  []string `json:"keys"`
}

// itemOwn is an item group's choice between the base's values and its
// own: the two options' words.
type itemOwn struct {
	Off string `json:"off"`
	On  string `json:"on"`
}

// widgetIndexStrategies is the Index strategies page: an FIA's or IUL's
// index strategies, a list row each with a sub-page, the new premium
// allocation and the read-back (web/indexstrategies.js);
// widgetFixedAccount the Fixed account page's view of the same list: its
// method: fixed strategies (one, or a list with a sub-page each).
const (
	widgetIndexStrategies = "index_strategies"
	widgetFixedAccount    = "fixed_account"
)

// choiceItem is a choice's option and its label on this page, and, for a
// pick-one, the line shown under it while chosen.
type choiceItem struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Name is what a closed choice menu reads where the label is longer
	// (pages/valuation_choicemenu.js: an index scenario set's name).
	Name string `json:"name,omitempty"`
}

// shownWhen is a switch (Feature on; with Off, Feature off) or a value:
// with Inner, some rule of Key's value sets its inner key Inner to Value
// (a limited death benefit paying accidental deaths the full face);
// without, Key's value (its default when not given) is Value, or one of
// Value's a|b, with Varies also while it varies by policy (extended term
// elected for some plans).
type shownWhen struct {
	Feature string `json:"feature,omitempty"`
	Off     bool   `json:"off,omitempty"`
	Key     string `json:"key,omitempty"`
	Inner   string `json:"inner,omitempty"`
	Value   string `json:"value,omitempty"`
	Varies  bool   `json:"varies,omitempty"`
}

// field, part and the rest build items.
//
// A number the file may leave out (Defaulted, a numeric Default) starts
// blank, as blankStart does (UI02_2d): the page shows it empty with its
// blank meaning in muted text, and a value in ink only when the file holds
// it. A key left out loads at its Default, so the file means the same.
func field(key string) layoutItem {
	return layoutItem{Kind: itemField, Key: key, BlankStart: startsBlankNumber(key)}
}

// startsBlankNumber reports whether key is a number whose blank meaning is
// its Default (the loader reads a key left out as its Default).
func startsBlankNumber(key string) bool {
	f, ok := fieldByKey(key)
	if !ok || !f.Defaulted || (f.Kind != kindNumber && f.Kind != kindVNumber) {
		return false
	}
	switch f.Default.(type) {
	case float64, int:
		return true
	}
	return false
}

// blankStart is a key that starts blank and is never needed: left out, it
// loads at its blank meaning (BlankStart).
func blankStart(key string) layoutItem {
	return layoutItem{Kind: itemField, Key: key, BlankStart: true}
}

func (it layoutItem) label(s string) layoutItem { it.Label = s; return it }

// itemPart is an inner key of a block field (Key under the field's key)
// and its label.
type itemPart struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// parts names a block field's inner keys (layoutItem.Parts).
func (it layoutItem) parts(p ...itemPart) layoutItem { it.Parts = p; return it }

func (it layoutItem) help(s string) layoutItem { it.Help = s; return it }

func (it layoutItem) when(w *shownWhen) layoutItem { it.ShownWhen = w; return it }

func (it layoutItem) muted() layoutItem { it.Muted = true; return it }

// varied draws a number as a varied input (Varied).
func (it layoutItem) varied() layoutItem { it.Varied = true; return it }

// unitAs names the field's unit on this page (Unit).
func (it layoutItem) unitAs(u string) layoutItem { it.Unit = u; return it }

// quiet drops the help line under the label (Quiet).
func (it layoutItem) quiet() layoutItem { it.Quiet = true; return it }

// tablePage names a table file's full-width page (TablePage).
func (it layoutItem) tablePage(sub string) layoutItem { it.TablePage, it.Quiet = sub, true; return it }

// rows: the item's widget draws its own rows (Rows).
func (it layoutItem) rows(widget string, draws ...string) layoutItem {
	it.Widget, it.Rows, it.Draws = widget, true, draws
	return it
}

// switches: the item's rows widget draws feature's switch (Switches).
func (it layoutItem) switches(feature string) layoutItem { it.Switches = feature; return it }

// groups: the item's widget draws whole groups (Groups), and the other
// fields named.
func (it layoutItem) groups(widget string, draws ...string) layoutItem {
	it.Widget, it.Groups, it.Draws = widget, true, draws
	return it
}

// view is another page's view of a field placed elsewhere, drawn by a
// widget (itemView).
func view(key, widget string) layoutItem {
	return layoutItem{Kind: itemView, Key: key, Widget: widget, Groups: true}
}

func (it layoutItem) subhead(s string) layoutItem { it.Subhead = s; return it }

func (it layoutItem) widget(s string) layoutItem { it.Widget, it.Block = s, true; return it }

// readBack makes a field a V block: drawn as a block of its own, ending in
// its read-back (its key needs a describer, TestDescriberCoverage).
func (it layoutItem) readBack() layoutItem { it.Block, it.ReadBack = true, true; return it }

// column names a field's value column in its range editor.
func (it layoutItem) column(s string) layoutItem { it.Column = s; return it }

// after ends a number field's sentence after its box.
func (it layoutItem) after(s string) layoutItem { it.After = s; return it }

// draws names the other fields a widget draws.
func (it layoutItem) draws(keys ...string) layoutItem { it.Draws = keys; return it }

// replaces: the field stands in place of key (layoutItem.Replaces).
func (it layoutItem) replaces(key string) layoutItem { it.Replaces = key; return it }

// blockReadBack ends a block in its read-back: key's describer given the
// values of keys (the block's fields).
func blockReadBack(key string, keys ...string) layoutItem {
	return layoutItem{Kind: itemReadBack, Key: key, Fields: keys, ReadBack: true}
}

// formula draws a formula block above a block's read-back.
func (it layoutItem) formula(name string) layoutItem { it.Formula = name; return it }

// itemOptions narrows a choice of the list's items (inner key) to vals.
func (it layoutItem) itemOptions(key string, vals []string) layoutItem {
	if it.ItemOptions == nil {
		it.ItemOptions = map[string][]string{}
	}
	it.ItemOptions[key] = vals
	return it
}

// options labels a choice's options on this page.
func (it layoutItem) options(o ...choiceItem) layoutItem { it.Options = o; return it }

// pick draws a choice as the pick-one control.
func (it layoutItem) pick() layoutItem { it.Pick = true; it.BlankStart = false; return it } // a pick shows its chosen option, never blank

// indented draws a field as a sub-row (Indent).
func (it layoutItem) indented() layoutItem { it.Indent = true; return it }

// quietAll makes every field of blocks quiet (Quiet), but keep's, whose
// help is the row's note on the page; chunks' fields too.
func quietAll(blocks []layoutBlock, keep ...string) []layoutBlock {
	var rec func(items []layoutItem) []layoutItem
	rec = func(items []layoutItem) []layoutItem {
		out := slices.Clone(items)
		for i, it := range out {
			if it.Kind == itemField && !slices.Contains(keep, it.Key) {
				out[i].Quiet = true
			}
			if len(it.Items) > 0 {
				out[i].Items = rec(it.Items)
			}
		}
		return out
	}
	out := slices.Clone(blocks)
	for i := range out {
		out[i].Items = rec(out[i].Items)
	}
	return out
}

// dropdown draws a short choice as a dropdown (Dropdown).
func (it layoutItem) dropdown() layoutItem { it.Dropdown = true; return it }

// tableFile draws a path as the table source field (TableFile).
func (it layoutItem) tableFile() layoutItem { it.TableFile = true; return it }

// toggle draws a yes/no as a switch (Toggle).
func (it layoutItem) toggle() layoutItem { it.Toggle = true; return it }

// crumb is a muted row for an input set on section's page (itemCrumb).
func crumb(label, section string) layoutItem {
	return layoutItem{Kind: itemCrumb, Label: label, Sub: section}
}

// subRow is a row in a group leading to the section's sub-page id.
func subRow(id string) layoutItem { return layoutItem{Kind: itemSub, Sub: id} }

// balance is an in-force balance (the face, the account value): a source
// field on In-force, in dollars, mapped to a column on its page.
func balance(key, label string) layoutItem { return inforceSource(key, label, "$") }

// inforceSource is an in-force field the page maps (Source): a source
// field on In-force, its unit tab unit.
func inforceSource(key, label, unit string) layoutItem {
	return layoutItem{Kind: itemInforce, Key: key, Label: label, Source: true, Unit: unit}
}

// itemGroups groups a list field's item inputs under sub-headings.
func (it layoutItem) itemGroups(g ...itemGroup) layoutItem { it.ItemGroups = g; return it }

func pageSwitch(feature string, items ...layoutItem) layoutItem {
	return layoutItem{Kind: itemFeature, Feature: feature, Items: items}
}

// masterChunk is a feature's chunk switched by its section's master
// switch (layoutSection.Switch): no switch of its own.
func masterChunk(feature string, items ...layoutItem) layoutItem {
	return layoutItem{Kind: itemFeature, Feature: feature, Master: true, Items: items}
}

// valueIs: shown while key's value is value (or one of a|b).
func valueIs(key, value string) *shownWhen { return &shownWhen{Key: key, Value: value} }

// unpicked draws a tick list's field on a page of its own.
func (it layoutItem) unpicked() layoutItem { it.Unpicked = true; return it }

// section is a layout section by id, with the id's title.
func section(id string, blocks ...layoutBlock) layoutSection {
	title := id
	for _, s := range sectionInfo {
		if s.ID == id {
			title = s.Title
		}
	}
	return layoutSection{ID: id, Title: title, Blocks: blocks}
}

// switched: the section headed by feature's master switch.
func (s layoutSection) switched(feature string) layoutSection { s.Switch = feature; return s }

// listed: the section's sub-pages are its list's items (Listed).
func (s layoutSection) listed() layoutSection { s.Listed = true; return s }

// titled: the section under another title on this product's page (an
// FDA's Fees).
func (s layoutSection) titled(t string) layoutSection { s.Title = t; return s }

// sub makes a block a sub-page of its section.
func (b layoutBlock) sub(id string) layoutBlock { b.Sub = id; return b }

// switched: the sub-page headed by feature's master switch.
func (b layoutBlock) switched(feature string) layoutBlock { b.Switch = feature; return b }

// summary names the describer of a sub-page's row's small line.
func (b layoutBlock) summary(key string) layoutBlock { b.Summary = key; return b }

// subPage is a sub-page of several groups: each block a group under its
// heading, all with Sub id and the page's title; the first carries the
// summary and, with switch, the master switch.
func subPage(id, title, summary, switchFeature string, blocks ...layoutBlock) []layoutBlock {
	out := make([]layoutBlock, len(blocks))
	for i, b := range blocks {
		b.Sub, b.Title = id, title
		if i == 0 {
			b.Summary, b.Switch = summary, switchFeature
		}
		out[i] = b
	}
	return out
}

// readBackBlock is a page's last group: its read-back, key's describer
// given keys' values.
func readBackBlock(key string, keys ...string) layoutBlock {
	return layoutBlock{Heading: "Read-back", Items: []layoutItem{blockReadBack(key, keys...)}}
}

// pageSections are the product page's own sections (Policies, Current
// balances, Reinsurance) around product's sections, in the rule's order.
// Current balances (CB1, balances.go) follows Policies on every product
// that reads one of its fields. Reinsurance is listed:
// a treaty's page is reinsurance/<n> (web/pages/reinsurance.js). Valuation
// settings follows it on every product: the layout's own valuationSection,
// else the empty one: every product's page draws its reserve method and
// the "Belongs to" group there (PJ2b, ST3a, web/pages/product.js), so
// none is empty.
func pageSections(product string, secs ...layoutSection) []layoutSection {
	out := []layoutSection{section(secPolicies)}
	if b, ok := balancesSection(product); ok {
		out = append(out, b)
	}
	valuation := valuationSection()
	for _, s := range secs {
		if s.ID == secValuation {
			valuation = s
		}
	}
	tail := func() {
		out = append(out, section(secReinsurance).listed(), valuation)
	}
	placed := false
	for _, s := range secs {
		if s.ID == secValuation {
			continue
		}
		if s.ID == secModeling {
			tail()
			placed = true
		}
		out = append(out, s)
	}
	if !placed {
		tail()
	}
	return out
}

// valuationSection is Valuation settings (UI02_3b): how the product is
// reserved and valued. The page draws the product's reserve method (the
// reserve a projection holds) and its legacy US statutory settings file
// first, keys of the model's file (PJ2b, web/pages/reserverows.js), and
// the "Belongs to" group last; between them, the layout's blocks, inputs
// only a valuation basis reads, never the projection. One function every
// layout composes; a layout passes its blocks (a heading and note saying
// which basis reads them), none adds nothing between the page's groups.
// New items are added as blocks, not as a new section.
func valuationSection(blocks ...layoutBlock) layoutSection {
	return section(secValuation, blocks...)
}

// switchOn and switchOff: shown while a feature is on, or off.
func switchOn(feature string) *shownWhen { return &shownWhen{Feature: feature} }

func switchOff(feature string) *shownWhen { return &shownWhen{Feature: feature, Off: true} }

// The shared pieces, included by the products' layouts.

// widgetImprovement draws the mortality improvement's rows (UI01_4b,
// web/mortality.js): Improvement None / Generational / Static (None its
// feature off), Improves by (a flat rate or a scale), From base year and
// Improvement runs (without end, to a calendar year, for N years from
// valuation).
const widgetImprovement = "improvement"

// subMortalityTable is the mortality table's full-width page.
const subMortalityTable = "table"

// mortalitySection is the Mortality section on every product (UI01_4b):
// the base table (a table source field with its page, the scale and
// addition varied), the improvement's rows (its feature's switch drawn by
// the widget), how deaths fall within the year (moved from Modeling),
// accidental deaths when accidental (whole life, preneed: shown while the
// limited death benefit pays accidental deaths the full face), the
// read-back (describers["mortality"]), then the table's page.
func mortalitySection(accidental bool) layoutSection {
	blocks := []layoutBlock{
		{Heading: "Base table", Items: []layoutItem{
			blankStart(mTable).label("Mortality table").tablePage(subMortalityTable).unitAs("rate / year"),
			field(mScalar).label("Scale").unitAs("× table").varied().quiet(),
			field(mAdditive).label("Addition").unitAs("rate / year").varied().quiet(),
		}},
		{Heading: "Improvement", Items: []layoutItem{
			field(mImprove).label("Improvement").rows(widgetImprovement).switches("improvement").quiet(),
		}},
		{Heading: "Within the year", Items: []layoutItem{
			field(mConversion).label("Deaths within the year").options(deathsWithinYear...).quiet(),
		}},
	}
	if accidental {
		blocks = append(blocks, layoutBlock{Heading: "Accidental deaths", Items: []layoutItem{accidentalItem().quiet()}})
	}
	blocks = append(blocks, readBackBlock("mortality", mTable, mScalar, mAdditive, mImprove),
		layoutBlock{Heading: "Mortality table", Sub: subMortalityTable, TableOf: mTable})
	return section(secMortality, blocks...)
}

// deathsWithinYear are the mortality monthly conversion's options on the
// Mortality page.
var deathsWithinYear = []choiceItem{{Value: "exponential", Label: "Exponential"}, {Value: "udd", Label: "UDD"}}

// monthlyOptions are the monthly conversions' options in the page's words.
var monthlyOptions = []choiceItem{{Value: "exponential", Label: "Constant rate in the year"}, {Value: "udd", Label: "Spread evenly (UDD)"}}

// modelingBlock: the discount rate and surrender at the horizon (the
// mortality's monthly conversion is on Mortality, the lapse mechanics on
// Lapse: lapseSection).
func modelingBlock() layoutBlock {
	return layoutBlock{Items: []layoutItem{
		modelingDiscount(),
		modelingHorizon("Surrender everything at the horizon"),
	}}
}

// modelingDiscount and modelingHorizon are Modeling's two rows every
// product keeps (UI01_4d, mockup ul_modeling_page): the discount rate, and
// lapsing everything at the horizon, a switch. The mortality's monthly
// conversion is on Mortality (UI01_4b), the lapse mechanics on Lapse
// (UI01_4a); UL's policy form mechanics stay on Modeling.
func modelingDiscount() layoutItem {
	return field("discount_rate").unitAs("rate / yr").help("For present values")
}

func modelingHorizon(label string) layoutItem {
	return field("lapse_at_horizon").label(label).toggle().quiet()
}

// loansSection: the Loans section (loans.go), under its master switch.
// Shared by every product with loans.
func loansSection(product string) layoutSection {
	return section(secLoans, policyLoansBlocks(product)...).switched("policy_loans")
}

// ridersSection: the Riders section, under its master switch: its riders
// as list rows, a sub-page each (riders/<n>).
func ridersSection() layoutSection {
	return section(secRiders, layoutBlock{Items: []layoutItem{masterChunk("riders", ridersItem())}}).switched("riders").listed()
}

// lifeModelingBlock: the discount rate and lapse at the horizon (the
// mortality's monthly conversion is on Mortality, the lapse mechanics on
// Lapse: lapseSection).
func lifeModelingBlock() layoutBlock {
	return layoutBlock{Items: []layoutItem{
		modelingDiscount(),
		modelingHorizon("Lapse everything at the horizon"),
	}}
}

// retiredKeys are the keys the product takes that the loader accepts only
// at their none values (reduced paid-up's, assumptions.NoReducedPaidUp;
// policy loans' new loans and by-year rates, assumptions.NoNewLoans), not
// on its page: an older file's value is in Also set in the file. They are
// the legacy keys left out at their default; a key only left out at its
// default (the guaranteed renewable term scale) is drawn on its page.
func retiredKeys(product string) []notOnPage {
	var out []notOnPage
	for _, f := range assumptionFields {
		if f.Legacy && f.OmitDefault && productTakes(f.Key, product) {
			out = append(out, notOnPage{f.Key, retiredWhy(f.Key)})
		}
	}
	return out
}

// retiredWhy is a retired key's reason, as Also set in the file shows it.
func retiredWhy(key string) string {
	switch {
	case strings.HasPrefix(key, loansKey+".") && strings.HasSuffix(key, "_by_policy_year") && !strings.HasPrefix(key, loanUtilizationKey):
		return "legacy: loan rates are constant; give one rate"
	case strings.HasPrefix(key, loansKey+"."):
		return "legacy: new loans are not modeled; only balances at the valuation date are projected"
	}
	return "legacy: reduced paid-up is not supported; a lapse takes the cash value or extended term"
}

// towardNotOnPage are the prudent-estimate mortality keys (mortality.toward,
// US1d) the product takes, not on its page: set there, every projection of
// the product would run on them; a sensitivity's page draws them
// (layout_sensitivity.go, UP1b).
func towardNotOnPage(product string) []notOnPage {
	var out []notOnPage
	for _, f := range assumptionFields {
		if f.Group == optionalToward && productTakes(f.Key, product) {
			out = append(out, notOnPage{f.Key, "set in a sensitivity: prudent-estimate mortality"})
		}
	}
	return out
}

// featureItems are a feature's fields the product takes, in the table's
// order, without reduced paid-up's. Read from the table and the
// feature registry directly: layouts are built before the fields are
// placed (init).
func featureItems(name, product string) []layoutItem {
	var out []layoutItem
	for _, f := range assumptionFields {
		if featureOf(f.Key) == name && productTakes(f.Key, product) && !f.OmitDefault {
			out = append(out, field(f.Key))
		}
	}
	return out
}

// productTakes reports whether a product takes a key (the feature table).
func productTakes(key, product string) bool {
	ps := productsTaking(fieldBlock(key))
	return len(ps) == 0 || slices.Contains(ps, product)
}

// layoutFor is a product type's layout: its own, else the fallback's.
func layoutFor(product string) *pageLayout {
	if l, ok := productLayouts[product]; ok {
		return l
	}
	return fallbackLayout(product)
}

// layouts are every product type's layout, and the fallback's for no
// product ("": a file opened on its own, an all-lines file), as the schema
// serves them.
func layouts() map[string]*pageLayout {
	out := map[string]*pageLayout{"": fallbackLayout("")}
	for _, p := range projection.ProductTypes {
		out[p] = layoutFor(p)
	}
	return out
}

// walk calls fn on every item of a layout, chunks' items included, with
// the feature chunk it is inside ("" for none).
func (l *pageLayout) walk(fn func(it layoutItem, feature string)) {
	var rec func(items []layoutItem, feature string)
	rec = func(items []layoutItem, feature string) {
		for _, it := range items {
			fn(it, feature)
			if it.Kind == itemFeature {
				rec(it.Items, it.Feature)
			}
		}
	}
	for _, sec := range l.Sections {
		for _, b := range sec.Blocks {
			rec(b.Items, "")
		}
	}
}

// sectionOf is the title of the section a key is placed in ("" when none).
func (l *pageLayout) sectionOf(key string) string {
	for _, sec := range l.Sections {
		found := false
		ls := pageLayout{Sections: []layoutSection{sec}}
		ls.walk(func(it layoutItem, _ string) {
			if it.Key == key && it.Kind != itemView {
				found = true
			}
		})
		if found {
			return sec.Title
		}
	}
	return ""
}

// sectionIDOf is the id of the section a key is placed in ("" when none):
// the route of its page (CL4b's Used by links).
func (l *pageLayout) sectionIDOf(key string) string {
	if l == nil {
		return ""
	}
	t := l.sectionOf(key)
	for _, sec := range l.Sections {
		if t != "" && sec.Title == t {
			return sec.ID
		}
	}
	return ""
}

// labelOf is a key's label on this page, "" when the layout gives none.
func (l *pageLayout) labelOf(key string) string {
	label := ""
	l.walk(func(it layoutItem, _ string) {
		if it.Key == key && it.Kind == itemField && it.Label != "" {
			label = it.Label
		}
	})
	return label
}
