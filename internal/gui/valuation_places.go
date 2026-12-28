package gui

// The places a valuation's input can be saved in beyond the frame's own
// (UP1a): how each is read and written. A row's place is its In (a key
// under the valuation file's own block, an entry of the close's market
// file, a table of the close, a value the server computes), or its In and
// Kind where one In is read or written more than one way (a switch per
// value of a list setting). The frame looks the place up (valuationPlaceOf) where
// it reads a row (plainReader.row) and where it saves one (saveValuation);
// a place with no Save refuses a change to its rows, read only, as before
// a page spec builds its saving.
//
// A page spec adds or fills its own place in a file of its own
// (valuation_place_<name>.go) and adds one line to valuationPlaces. Two
// specs never edit the same function: the frame's code stays as it is.

import "github.com/actuarigo/actuarigo/internal/yamlx"

// valuationPlace is how one place is read and written. Every field may be
// nil.
type valuationPlace struct {
	// Read is the input's saved value as the row reads it (member: the
	// legal entity of a group drawn per entity, "" for none). Nil: none.
	Read func(p *plainReader, h valuationHome, member string) any
	// Row fills what the row says beyond its value (a table of counts, a
	// list of products, its words), after Read gave raw.
	Row func(p *plainReader, h valuationHome, member string, raw any, r *valuationRow)
	// Save writes a row's value sent (checked first as every value is:
	// valuationValue, decimalProblem). Nil: the row's change is refused,
	// "nothing is entered here".
	Save func(sv *valuationSaving, h valuationHome, in string, v any) error
	// SaveMembers writes a row's values sent for each member (legal entity
	// or block, by name). Nil: refused as Save.
	SaveMembers func(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error
}

// valuationPlaces are the places beside the frame's own, by In, or by
// "<In>/<Kind>" where an In has several. One line each.
var valuationPlaces = map[string]valuationPlace{
	vinCloseOption:                  vm20OptionPlace, // UF2d: valuation_place_options.go
	vinBlock:                        blockPlace,      // UP1a: valuation_place_block.go
	vinMarket:                       marketPlace,     // UP2e: valuation_place_market.go
	vinCloseTable:                   closeTablePlace, // UP2d: valuation_place_closetable.go
	vinSetting + "/" + vkItemSwitch: itemSwitchPlace, // UP2a: valuation_place_item.go
	vinComputed + "/" + vkCounts:    countsPlace,     // UP2a: valuation_place_counts.go

	// UP2c: valuation_place_groups.go (the groups' subpages).
	vinBlock + "/" + vkYesNo:        yesNoPlace,
	vinBlock + "/" + vkGroupTable:   groupTablePlace,
	vinBlock + "/" + vkGroupMarks:   groupMarksPlace,
	vinBlock + "/" + vkBlockGroups:  blockGroupsPlace,
	vinBlock + "/" + vkGroupNumbers: groupNumbersPlace,
	// UP2b: valuation_place_liabilities.go (Liabilities).
	vinBlock + "/" + vkTable:       fileTablePlace,
	vinBlock + "/" + vkRateLine:    rateLinePlace,
	vinBlock + "/" + vkSensitivity: sensitivityPickPlace,
	vinComputed + "/" + vkProducts: productsPlace,
	// UP2d: valuation_place_see.go, valuation_place_linked.go.
	vinSee + "/" + vkSee:     seePlace,
	vinText + "/" + vkLinked: linkedPlace,
	// IP2c: valuation_place_file.go (a file row), valuation_cohorts_by.go.
	vinClose + "/" + vkFile:        closeFilePlace,
	vinClose + "/" + vkChoiceMenu:  indexPlace, // valuation_place_index.go
	vinBlock + "/" + vkChoiceTable: cohortsByPlace,
	vinCloseInput + "/" + vkFile:   closeInputPlace, // valuation_opening.go
	vinBlock + ":" + openingKey:    openingChoicePlace,
	vinText + "/" + vkSaveFile:     saveFilePlace, // valuation_place_save.go
	vinComputed + "/" + vkAmounts:  amountsPlace,
	// IP2d: valuation_members.go (a member table, a member's field, a file
	// per legal entity).
	vinSetting + "/" + vkMemberTable: memberTablePlace(nil),
	vinBlock + "/" + vkMemberTable:   memberTablePlace(nil),
	vinSetting + "/" + vkMemberField: memberTablePlace(nil),
	vinSetting + "/" + vkFile:        memberFilePlace,
	// IP2d: IFRS 17's columns (valuation_ifrs17_inputs.go).
	"block:ifrs17.lines.*.coverage_units":       memberTablePlace(ifrs17ProductChoice("coverage_units")),
	"block:ifrs17.lines.*.investment_component": memberTablePlace(ifrs17ProductChoice("investment_component")),
	"block:ifrs17.lines.*.finance_income":       memberTablePlace(ifrs17FinanceIncome),
}

// valuationSubSummaries say, by subpage id, what a subpage holds in one
// line of words, for its row on its section's page (subWords): a page spec
// adds its subpages' in a file of its own and one line here.
var valuationSubSummaries = map[string]func(s *Server, vc *valuationCtx) string{
	// UP2b: valuation_place_liabilities.go (Liabilities' VM-20 groups).
	subExclusionGroups: exclusionGroupsSummary,
	subAggregation:     aggregationSummary,
	subAmounts:         amountsSummary,
}

// valuationConditions are the server's conditions a row may be drawn
// only while (valuationHome.DrawnIf), by name. One line each.
var valuationConditions = map[string]func(s *Server, vc *valuationCtx) bool{
	condMixedBlocks: mixedBlocks,    // UP2d: valuation_split.go
	condFirstClose:  firstCloseOnly, // IP2c: valuation_opening.go
}

// valuationPlaceOf is h's place: by its input ("<In>:<Key>", a row
// whose saving does more than its In's), else by its In and Kind, else by
// its In.
func valuationPlaceOf(h valuationHome) (valuationPlace, bool) {
	if p, ok := valuationPlaces[homeID(h)]; ok {
		return p, true
	}
	if p, ok := valuationPlaces[h.In+"/"+h.Kind]; ok {
		return p, true
	}
	p, ok := valuationPlaces[h.In]
	return p, ok
}

// valuationSaving is one save's state, as a place's Save writes into it:
// the valuation's file, its basis settings, the close's curves file, the
// refused changes, and any further file written with the rest (all
// through one atomic file set, after every check).
type valuationSaving struct {
	s     *Server
	vc    *valuationCtx
	homes map[string]valuationHome // the basis's rows by input
	known map[string][]string      // the members the page listed, by input (valuationSave.Known)

	file         map[string]any // keys of the valuation's file (a block's key by its path, putPath)
	setting      func(h valuationHome, v any)
	market       *marketSave
	marketInputs *[]string
	refused      *[]valuationRefusal
	changes      []yamlx.FileChange // further files, written with the rest
	after        []func() error     // what is done once the files are written
	made         *[]string          // files made for this save, removed if it is refused

	closeTableEdits map[string]string // accepted edits, empty string clears a table
}

// Refuse refuses one row's change alone, in plain words (file: a file that
// cannot be found or read); the rest of the save is written.
func (sv *valuationSaving) Refuse(in, text string, file bool) {
	*sv.refused = append(*sv.refused, valuationRefusal{Input: in, Text: text, File: file})
}

// Write adds a further file to the save, written with the rest.
func (sv *valuationSaving) Write(path string, data []byte) {
	sv.changes = append(sv.changes, yamlx.FileChange{Path: path, Data: data})
}

// After adds what is done once the save's files are written (a close's
// own inputs, which the close stores itself), in the order added.
func (sv *valuationSaving) After(do func() error) {
	sv.after = append(sv.after, do)
}

// Made records a file made for this save, removed again if it is refused.
func (sv *valuationSaving) Made(path string) {
	*sv.made = append(*sv.made, path)
}
