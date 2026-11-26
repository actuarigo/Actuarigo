package gui

// A sensitivity's own groups on the product page (UP1b): inputs a
// product's own page leaves out (its layout's NotOnPage) because set there
// every projection of the product would run on them, which a sensitivity's
// page of the product draws. Any basis can declare such a group: a
// sensitivityBlock names its section and the group it follows, and the
// server splices it into the layout a sensitivity's page draws
// (everyLayout, GET /api/layout/every), never into the product page's
// (schema.page_layouts). Today the one such group is prudent-estimate
// mortality, VM-20's grading toward an industry table (mortality.toward,
// US1d), which was decided to be one of the model's sensitivities
// (UP_overview D1, D2).

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// sensitivityBlock is a group a sensitivity's page adds to a section of a
// product's: Section its id, After the heading of the group it follows
// (blank: the section's end), Block the group.
type sensitivityBlock struct {
	Section string      `json:"section"`
	After   string      `json:"after,omitempty"`
	Block   layoutBlock `json:"block"`
}

// The prudent-estimate mortality keys.
const (
	towardTable       = optionalToward + ".table"
	towardTableDate   = optionalToward + ".table_date"
	towardExpDate     = optionalToward + ".experience_date"
	towardCredibility = optionalToward + ".credibility"
	towardMethod      = optionalToward + ".credibility_method"
	towardClaims      = optionalToward + ".claims_duration"
	towardCompanyTo   = optionalToward + ".company_to"
	towardGradeTo     = optionalToward + ".grade_to"
	towardMargins     = optionalToward + ".margins"
	towardWeights     = optionalToward + ".weights"
	// towardReadBack is the group's read-back (describers).
	towardReadBack = optionalToward
)

// towardKeys are the group's keys its read-back reads, in the page's order.
var towardKeys = []string{towardTable, towardTableDate, towardExpDate, towardCredibility, towardMethod, towardClaims, towardCompanyTo, towardGradeTo, towardMargins}

// towardBlocks are the prudent-estimate mortality's groups on a
// sensitivity's Mortality, after the improvement: the grading's rows and
// its read-back, then its weights behind Advanced.
func towardBlocks() []sensitivityBlock {
	group := layoutBlock{Heading: "Graded toward an industry table", Items: []layoutItem{
		field(towardTable).label("Industry table").help("The company rates are this product's own mortality table").tableFile(),
		field(towardTableDate).label("Date of the industry table").help("Its rates are improved from this year"),
		field(towardExpDate).label("Central date of the company experience").help("The company rates are improved from this year"),
		field(towardCredibility).label("Credibility").help("Typed, not calculated. Under 0.20: the industry table alone.").unitAs("share"),
		field(towardMethod).label("Credibility method").help("Picks the margin table for the company rates").
			options(choiceItem{Value: "buhlmann", Label: "Bühlmann"}, choiceItem{Value: "limited_fluctuation", Label: "Limited fluctuation"}),
		field(towardClaims).label("Last duration with 50 or more claims").unitAs("policy year").quiet(),
		field(towardCompanyTo).label("Company rates alone through").help("The last policy year on the company rates only").unitAs("policy year"),
		field(towardGradeTo).label("Grading ends at").help("The industry table alone after this policy year").unitAs("policy year"),
		field(towardMargins).label("Margins").help("VM-20's prescribed margins on both sets of rates").
			options(choiceItem{Value: "vm20", Label: "Prescribed"}, choiceItem{Value: "none", Label: "None"}),
		blockReadBack(towardReadBack, towardKeys...),
	}}
	weights := layoutBlock{Heading: "Grading weights", Advanced: true, Items: []layoutItem{
		field(towardWeights).label("Weights").help("VM-20's grading, or a table of the weight on the company rates by policy year"),
	}}
	return []sensitivityBlock{
		{Section: secMortality, After: "Improvement", Block: group},
		{Section: secMortality, After: group.Heading, Block: weights},
	}
}

// sensitivityBlocks are the groups a sensitivity's page of a product adds:
// each declared group whose keys the product takes (it takes all of a
// group's or none).
func sensitivityBlocks(product string) []sensitivityBlock {
	var out []sensitivityBlock
	for _, b := range towardBlocks() {
		if hasField(b.Block.Items) && productTakes(b.Block.Items[0].Key, product) {
			out = append(out, b)
		}
	}
	return out
}

// withSensitivity is a copy of a product's layout with its sensitivity
// groups spliced in, each after the group it names (or at its section's
// end): the layout a sensitivity's page of the product draws.
func withSensitivity(l *pageLayout, product string) *pageLayout {
	out := copyLayout(l)
	for _, sb := range sensitivityBlocks(product) {
		i := slices.IndexFunc(out.Sections, func(s layoutSection) bool { return s.ID == sb.Section })
		if i < 0 {
			continue
		}
		blocks := out.Sections[i].Blocks
		at := len(blocks)
		if j := slices.IndexFunc(blocks, func(b layoutBlock) bool { return sb.After != "" && b.Heading == sb.After && b.Sub == "" }); j >= 0 {
			at = j + 1
		}
		out.Sections[i].Blocks = slices.Insert(blocks, at, sb.Block)
	}
	return out
}

// sensitivityPlace is the section a key only a sensitivity's page draws
// is on ({id, title}; ok false for any other key): where a sensitivity's
// change of it links.
func sensitivityPlace(key string) (id, title string, ok bool) {
	for _, sb := range towardBlocks() {
		found := false
		one := pageLayout{Sections: []layoutSection{{Blocks: []layoutBlock{sb.Block}}}}
		one.walk(func(it layoutItem, _ string) {
			if it.Kind == itemField && it.Key == key {
				found = true
			}
		})
		if found {
			return sb.Section, section(sb.Section).Title, true
		}
	}
	return "", "", false
}

// towardUnvetted is the grading's unvetted note (assumptions/prudentmortality.go's):
// the one sentence, yamlx.UnvettedNote, and what it is on.
const towardUnvetted = yamlx.UnvettedNote + " The weights and margins are VM-20's."

// shippedIndustryTables are the shipped industry mortality tables a
// prudent estimate grades toward: each one's file under the program's
// tables folder and its name in words. The Industry table row picks one
// by name (layoutItem.Shipped); any other table is named by its file.
var shippedIndustryTables = []struct{ File, Words string }{
	{"USA_Mortality/2015_vbt_anb.csv", "2015 VBT"},
}

// industryTableWords is an industry table's name in words.
func industryTableWords(path string) string {
	base := filepath.Base(filepath.ToSlash(strings.TrimSpace(path)))
	for _, t := range shippedIndustryTables {
		if base == filepath.Base(t.File) {
			return t.Words
		}
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// shippedTablesNear are the shipped industry tables where this install
// has them: the tables folder beside the folder dir is in, or beside one
// of its parents (a model's config/ beside the program's tables/; the
// starter model under the repository's), the nearest first. None when
// no such folder has them: the row is the table field.
func shippedTablesNear(files Files, dir string) []shippedPickTable {
	for d := filepath.Clean(dir); ; {
		var out []shippedPickTable
		for _, t := range shippedIndustryTables {
			f := filepath.Join(d, "tables", filepath.FromSlash(t.File))
			if fi, err := files.Stat(f); err == nil && fi.Mode().IsRegular() {
				out = append(out, shippedPickTable{Label: t.Words, File: f})
			}
		}
		if len(out) > 0 {
			return out
		}
		up := filepath.Dir(d)
		if up == d {
			return nil
		}
		d = up
	}
}

// withShippedPicks gives the Industry table row of a sensitivity's layout
// the shipped tables near dir (the run's folder), picked by name.
func withShippedPicks(l *pageLayout, files Files, dir string) {
	tables := shippedTablesNear(files, dir)
	if len(tables) == 0 {
		return
	}
	for i := range l.Sections {
		for j := range l.Sections[i].Blocks {
			items := l.Sections[i].Blocks[j].Items
			for k := range items {
				if items[k].Kind == itemField && items[k].Key == towardTable {
					items[k].Shipped = tables
				}
			}
		}
	}
}

// describeToward is the prudent-estimate mortality group's read-back:
// "Mortality graded toward 2015 VBT, credibility 0.96.", with the
// unvetted note VM-20's weights and margins carry (the project rules: a basis not
// yet vetted says so in the GUI), or, with no industry table,
// the company rates as given.
func describeToward(req describeRequest) described {
	m, _ := req.Value.(map[string]any)
	text := func(k string) string {
		v, _ := pageOne(m[k])
		if v == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(v))
	}
	table := text(towardTable)
	if table == "" {
		return described{Text: "No grading: the company rates as given.", Errors: []describeError{}}
	}
	cred := "0"
	if v, _ := pageOne(m[towardCredibility]); v != nil {
		if x, err := num(v); err == nil {
			cred = fmtNum(x)
		}
	}
	return described{Text: "Mortality graded toward " + industryTableWords(table) + ", credibility " + cred + ". " + towardUnvetted, Errors: []describeError{}}
}
