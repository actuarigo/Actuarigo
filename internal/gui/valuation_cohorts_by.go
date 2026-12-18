package gui

// IFRS 17's Covered business (IP2c §1): under each legal entity covered,
// "<Entity> · cohorts", one table with a line per block of the entity in
// Structure's order and, last, "No block" for the entity's products in
// none (P2): the product types of the block's products in scope, the
// block's "Cohorts by" (the valuation file's ifrs17: blocks: <block>:
// cohorts_by; the blank, Product type, saved as no key; "No block" reads
// Product type, not chosen) and the cohorts the current close measured
// (its ifrs17_cohorts.csv), opening Cohorts on the block. Beneath, while a
// block's choice is not the one its cohorts were formed by (the latest close
// that measured cohorts: after New close… the one before it),
// one quiet line: the change applies to contracts first recognized from
// the next run on (IP1 §4.5). The server reads, counts and words every
// cell; the page draws them (web/pages/valuation_choicetable.js, kind
// choice_table). The place is vinBlock/vkChoiceTable.

import (
	"fmt"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// vkChoiceTable is a table of a group's members, a line each: columns the
// server words, one of them the row's choice for the member (a dropdown of
// the row's options), a member whose choice is not given read only in its
// words, and a cell that may open a page. Any basis could use it.
const vkChoiceTable = "choice_table"

// The cohorts table's words.
const (
	cohortsBlock       = "Block"
	cohortsTypes       = "Product types in it"
	cohortsBy          = "Cohorts by"
	cohortsAtClose     = "Cohorts at this close"
	cohortsNoBlock     = "No block"
	cohortsOne         = "1 cohort"
	cohortsMany        = "%d cohorts"
	cohortsNotMeasured = "—"
	cohortsChanged     = "A change to \"Cohorts by\" applies to contracts first recognized from the next run on; the contracts already in a cohort keep it."
	// cohortsPageHref is Results › Cohorts on one block (IP2b), addressed as
	// IP2a's chooser addresses it (rollChoice: entity=, block=,
	// compile.IFRS17NoBlock for its products in no block).
	cohortsPageHref = "#/valuation/%s/cohorts?%s"
)

// The choices of "Cohorts by": the blank, Product type, and Whole block.
var cohortsByOptions = []choiceItem{
	{Value: reporting.IFRS17CohortsByBlank, Label: "Product type"},
	{Value: reporting.IFRS17WholeBlock, Label: "Whole block"},
}

// choiceTable is a choice table row's value: its columns' headings, the
// column holding the choice (Choice), a line per member and the quiet
// line beneath the table ("" for none).
type choiceTable struct {
	Columns []string     `json:"columns"`
	Choice  int          `json:"choice"`
	Lines   []choiceLine `json:"lines"`
	Foot    string       `json:"foot,omitempty"`
}

// choiceLine is a member's line: Name the member the choice is saved for
// ("" for a line with no choice), Value its saved choice ("" blank), Fixed
// the words shown read only in the choice's place, and its cells' words
// (the choice's cell empty).
type choiceLine struct {
	Name  string       `json:"name,omitempty"`
	Value string       `json:"value,omitempty"`
	Fixed string       `json:"fixed,omitempty"`
	Cells []choiceCell `json:"cells"`
}

// choiceCell is a cell's words and the page it opens ("" for none).
type choiceCell struct {
	Text string `json:"text"`
	Href string `json:"href,omitempty"`
}

var cohortsByPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, _ string) any {
		return lookupEntries(p.fileDoc(), h.Key)
	},
	Row: func(p *plainReader, h valuationHome, entity string, _ any, r *valuationRow) {
		r.Value, r.Refresh = p.s.cohortsTableOf(p.vc, entity), true
	},
	SaveMembers: func(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error {
		blocks := map[string]bool{}
		members, _ := sv.s.valuationEntities(sv.vc)
		for _, m := range members {
			if m.Covered {
				for _, b := range cohortBlocks(sv.vc, m.Name) {
					blocks[b.Name] = true
				}
			}
		}
		for _, b := range slices.Sorted(maps.Keys(byMember)) {
			v, _ := byMember[b].(string)
			if !blocks[b] {
				sv.Refuse(in, fmt.Sprintf(textOutside, h.Label, b, "a block of the valuation's legal entities"), false)
				continue
			}
			switch v {
			case "", reporting.IFRS17CohortsByBlank:
				putPath(sv.file, h.Key+"."+b, nil)
			case reporting.IFRS17WholeBlock:
				putPath(sv.file, h.Key+"."+b, map[string]any{"cohorts_by": v})
			default:
				sv.Refuse(in, fmt.Sprintf(textNotRate, h.Label, v), false)
			}
		}
		return nil
	},
}

// cohortBlocks are the blocks of entity whose cohorts are keyed by the
// block (compile's cohortPlace: a block the structure declares or a
// deal's), in Structure's order.
func cohortBlocks(vc *valuationCtx, entity string) []projection.Block {
	var out []projection.Block
	for _, b := range cohortBlocksAll(vc) {
		if b.Entity == entity {
			out = append(out, b)
		}
	}
	return out
}

// cohortBlocksAll are every entity's such blocks.
func cohortBlocksAll(vc *valuationCtx) []projection.Block {
	st := vc.set.Structure
	if st == nil {
		return nil
	}
	var out []projection.Block
	for _, b := range st.Blocks {
		if b.Entity != "" && !builtBlock(b) {
			out = append(out, b)
		}
	}
	return out
}

// builtBlock: the block holds the lines no declared block holds (the
// built default, a deal's remainder, the unassigned): its lines are in no
// block of their entity.
func builtBlock(b projection.Block) bool {
	return b.LinesFrom == projection.LinesDefault || b.LinesFrom == projection.LinesNotCeded || b.LinesFrom == projection.LinesUnassigned
}

// inScope are the lines of names in the valuation's IFRS 17 scope (not
// marked out of it, not a new-sales line), in the model's order.
func inScope(vc *valuationCtx, names []string) []projection.Line {
	var out []projection.Line
	for _, l := range vc.set.Lines {
		if slices.Contains(names, l.Name) && l.NewSalesOf == "" && !vc.setup.IFRS17.Line(l.Name).OutOfScope {
			out = append(out, l)
		}
	}
	return out
}

// productTypes are the lines' product types in words, each once, in the
// model's order.
func productTypes(lines []projection.Line) string {
	var out []string
	for _, l := range lines {
		if w := compile.IFRS17ProductWords(l.Product); w != "" && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return strings.Join(out, ", ")
}

// closeCohort is a cohort of the current close's ifrs17_cohorts.csv: its
// label in words (as the actuals file names it within its block), entity,
// block and whether it is of one product type.
type closeCohort struct {
	Name, Entity, Block string
	ByProduct           bool
}

// closeCohorts are the cohorts of insurance contracts the current close
// measured (its ifrs17_cohorts.csv); measured false before the close has
// run.
func (s *Server) closeCohorts(vc *valuationCtx) (out []closeCohort, measured bool) {
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil || len(idx.Periods) == 0 {
		return nil, false
	}
	cur := idx.Periods[len(idx.Periods)-1]
	if cur.Date != vc.date {
		return nil, false
	}
	return s.cohortsIn(cur.Dir)
}

// formedCohorts are the cohorts of the latest of the valuation's closes
// that measured any (the current close, else the one before it that ran):
// how the cohorts are formed now, which a new close that has not run yet
// keeps until it runs.
func (s *Server) formedCohorts(vc *valuationCtx) []closeCohort {
	idx, err := period.Scan(vc.setup.Periods)
	if err != nil {
		return nil
	}
	for i := len(idx.Periods) - 1; i >= 0; i-- {
		if out, ok := s.cohortsIn(idx.Periods[i].Dir); ok {
			return out
		}
	}
	return nil
}

// cohortsIn are the cohorts of insurance contracts of the close at dir
// (its ifrs17_cohorts.csv, reinsurance held left out); false when it has
// none.
func (s *Server) cohortsIn(dir string) (out []closeCohort, measured bool) {
	f, err := s.files().Open(filepath.Join(dir, compile.IFRS17GroupsFile))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	cr := yamlx.NewCSVReader(f)
	cr.Comment = '#'
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, false
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[strings.TrimSpace(h)] = i
	}
	get := func(r []string, k string) string {
		if i, ok := col[k]; ok && i < len(r) {
			return strings.TrimSpace(r[i])
		}
		return ""
	}
	for _, r := range rows[1:] {
		if get(r, "held") == "yes" {
			continue
		}
		out = append(out, closeCohort{Name: get(r, "cohort"), Entity: get(r, "entity"), Block: get(r, "block"), ByProduct: get(r, "product") != ""})
	}
	return out, true
}

// cohortsTableOf is entity's table of blocks and their cohorts.
func (s *Server) cohortsTableOf(vc *valuationCtx, entity string) choiceTable {
	out := choiceTable{Columns: []string{cohortsBlock, cohortsTypes, cohortsBy, cohortsAtClose}, Choice: 2}
	cohorts, measured := s.closeCohorts(vc)
	count := func(block string) choiceCell {
		if !measured {
			return choiceCell{Text: cohortsNotMeasured}
		}
		n := 0
		for _, c := range cohorts {
			if c.Entity == entity && c.Block == block {
				n++
			}
		}
		text := cohortsOne
		if n != 1 {
			text = fmt.Sprintf(cohortsMany, n)
		}
		return choiceCell{Text: text, Href: fmt.Sprintf(cohortsPageHref, url.PathEscape(vc.name), rollChoice{entity: entity, block: block}.value())}
	}
	changed := false
	formed := s.formedCohorts(vc)
	for _, b := range cohortBlocks(vc, entity) {
		choice := vc.setup.IFRS17.Blocks[b.Name].CohortsBy
		out.Lines = append(out.Lines, choiceLine{Name: b.Name, Value: choice,
			Cells: []choiceCell{{Text: b.Name}, {Text: productTypes(inScope(vc, b.Lines))}, {}, count(b.Name)}})
		whole := vc.setup.IFRS17.CohortsBy(b.Name) == reporting.IFRS17WholeBlock
		for _, c := range formed {
			if c.Entity == entity && c.Block == b.Name && c.ByProduct == whole {
				changed = true
			}
		}
	}
	// The entity's products in no block: keyed by compile.IFRS17NoBlock
	// (P2), by product type.
	var loose []string
	if st := vc.set.Structure; st != nil {
		for _, b := range st.Blocks {
			if b.Entity == entity && builtBlock(b) {
				loose = append(loose, b.Lines...)
			}
		}
	}
	if lines := inScope(vc, loose); len(lines) > 0 {
		out.Lines = append(out.Lines, choiceLine{Fixed: cohortsByOptions[0].Label,
			Cells: []choiceCell{{Text: cohortsNoBlock}, {Text: productTypes(lines)}, {}, count(compile.IFRS17NoBlock)}})
	}
	if changed {
		out.Foot = cohortsChanged
	}
	return out
}
