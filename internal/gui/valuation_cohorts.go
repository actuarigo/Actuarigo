package gui

// The pages under Results that read the chosen close's own files (IP2b),
// for a basis whose close writes a file of its cohorts, a reconciliation
// by level and disclosures by level (closePagesDecls): Cohorts, a row per
// cohort the close measured with each legal entity's totals, and its
// cohorts of reinsurance held; and Disclosures, the close's tables for one
// legal entity, block or treaty. Every figure is read from the close's
// files; the server says each cell as the page writes it and the page
// adds nothing up, counts nothing and words nothing. Two figures are sums
// of figures read: a level's liability for remaining coverage on Cohorts
// (its remaining coverage without the loss component plus its loss
// component, as the close's reconciliation closes them) and the Total of
// a step of Disclosures' reconciliation (its three columns).

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The two sections' ids and titles (valuationSectionInfo).
const (
	vsecCohorts     = "cohorts"
	vsecDisclosures = "disclosures"
)

// closePagesDecl is what a basis's close writes that the pages under
// Results read: the cohorts file and its columns, the reconciliation and
// disclosures files, and how a disclosures section names its group.
type closePagesDecl struct {
	cohorts, reconciliation, disclosures string
	// The cohorts file's columns: the cohort's label, its place, its
	// amounts (in the table's order), and whether it is reinsurance held
	// and its loss-recovery component.
	label, entity, block, product, year, profitability string
	amounts                                            []string
	held, heldYes, recovery                            string
	// The reconciliation's tables: the one the Disclosures page draws
	// (the remaining coverage and incurred claims) and the one whose
	// closing gives a level's measurement on Cohorts; the coverage of
	// contracts issued and of reinsurance held.
	reconcile, measure, issued, heldCoverage string
	// sections are the disclosures' groups, each by the close's section
	// names it reads (a prefix), in the page's order.
	sections []disclosureSection
	// chooser is the basis's Results roll-forward, whose For chooser
	// (rollChooser, on the close's statement) Disclosures draws and whose
	// entities and blocks order Cohorts.
	chooser *resultsRollForwardDecl
}

// disclosureSection is one group of Disclosures: its heading for
// contracts issued and for a treaty, the close's sections it reads (by
// the start of their name; for contracts issued the first split of them
// each a column, columns their headings, else one column), the heading
// of its label column, and the item that is its total line.
type disclosureSection struct {
	heading, held string
	from          []string
	split         int
	columns       []string
	label         string
	total         string
}

// closePagesDecls are the bases with pages under Results.
var closePagesDecls = map[string]closePagesDecl{
	"ifrs17": {
		cohorts: compile.IFRS17GroupsFile, reconciliation: compile.IFRS17ReconciliationFile, disclosures: compile.IFRS17DisclosuresFile,
		label: "cohort", entity: "entity", block: "block", product: "product", year: "issue_year", profitability: "profitability",
		amounts: []string{"fcf_current", "ra", "csm", "loss_component", "lrc"}, held: "held", heldYes: "yes", recovery: compile.IFRS17LossRecovery,
		reconcile: compile.IFRS17Reconcile100, measure: compile.IFRS17Reconcile101, issued: compile.IFRS17CoverageIssue, heldCoverage: compile.IFRS17CoverageHeld,
		sections: []disclosureSection{
			{heading: "Insurance revenue", held: "Reinsurance result", from: []string{"Insurance revenue (", "Reinsurance result ("}, label: "Item", total: "Insurance revenue"},
			{heading: "Contracts initially recognized in the period", held: "Cohorts of reinsurance held initially recognized in the period",
				from:  []string{"Contracts initially recognized in the period (107), not onerous", "Contracts initially recognized in the period (107), onerous", "Cohorts of reinsurance held initially recognized in the period ("},
				split: 2, columns: []string{"Not onerous", "Onerous"}, label: "Item"},
			{heading: "Contractual service margin expected to be recognized", held: "Contractual service margin expected to be recognized",
				from: []string{"Expected recognition of the CSM in profit or loss (", "Expected recognition of the CSM of reinsurance held in profit or loss ("}, label: "Expected to be recognized", total: "Total"},
			{heading: "Risk adjustment", held: "Risk adjustment", from: []string{"Risk adjustment for non-financial risk ("}, label: "Item"},
		},
		chooser: ifrs17RollForward,
	},
}

// The pages' words.
const (
	cohortsTitle      = "Cohorts"
	disclosuresTitle  = "Disclosures"
	cohortsHeading    = "Cohorts at %s"
	cohortsHeldHead   = "Reinsurance held at %s"
	cohortsShow       = "Show"
	cohortsEvery      = "Every block"
	cohortsSearch     = "Search cohorts"
	cohortsAll        = "All products"
	cohortsFootText   = "A row opens Results on that cohort."
	cohortsAllTerm    = "All products:"
	cohortsAllWords   = "the block's cohorts are by whole block, chosen on"
	cohortsCovered    = "Covered business"
	cohortsAfter      = "."
	closePageNeverRun = "This valuation has not been run yet. Run it to see its %s."
	closePageNotRun   = "The %s close has not been run yet. Run it to see its %s."
	closePageRunning  = "The valuation is running. Its %s show here when the run ends."
	closePageNone     = "The %s close measured no cohort."
	// Disclosures.
	discReconcile     = "Remaining coverage and incurred claims, from the prior close to this one"
	discStep          = "Step"
	discNoLC          = "Remaining coverage without the loss component"
	discLC            = "Loss component"
	discNoLRC         = "Remaining coverage without the loss-recovery component"
	discLRC           = "Loss-recovery component"
	discIncurred      = "Incurred claims"
	discTotal         = "Total"
	discAmount        = "Amount"
	discDetail        = "Detail"
	discMethodFor     = "Method for %s"
	discNotDrawn      = "The %s close wrote no disclosures for %s."
	engineMethodFor   = "Method for the line " // the close's words for a product's method
	engineConfidence  = "Confidence level"
	cohortsColBlock   = "Block"
	cohortsColTreaty  = "Treaty"
	cohortsColProduct = "Product"
	cohortsColYear    = "Issue year"
	cohortsColProf    = "Profitability"
)

// engineWords rewords what the close's disclosures write in a word the
// overview's Terms do not use: "line" for a product (the Terms say product).
var engineWords = strings.NewReplacer("the treaty's lines", "the treaty's products")

// cohortsColumns are the amounts' headings, in the declaration's order,
// for contracts issued and for reinsurance held.
var (
	cohortsColumns     = []string{"Present value of future cash flows", "Risk adjustment", "Contractual service margin", "Loss component", "Liability for remaining coverage"}
	cohortsHeldColumns = []string{"Present value of future cash flows", "Risk adjustment", "Contractual service margin", "Loss-recovery component", "Reinsurance held for remaining coverage"}
)

// closePagesTitles are the titles of the sections under Results.
var closePagesTitles = map[string]string{vsecCohorts: cohortsTitle, vsecDisclosures: disclosuresTitle}

// closePageUnder is the section a section under Results is drawn under
// in the rail and the crumb ("" for any other section).
func closePageUnder(regime, id string) string {
	if _, ok := closePagesDecls[regime]; ok && (id == vsecCohorts || id == vsecDisclosures) {
		return vsecResults
	}
	return ""
}

// cohortsPage is GET /api/valuation's pages.cohorts: Empty its one
// sentence when there is nothing to show; else the Show line (its label,
// its entries, the search box's words), the table (its heading, columns,
// which hold amounts, its lines: each with the Show values it is drawn
// under, Shows, and what the search reads, Find), the line beneath it,
// and the table of reinsurance held.
type cohortsPage struct {
	Empty   string          `json:"empty,omitempty"`
	Show    string          `json:"show,omitempty"`
	Choices []resultsChoice `json:"choices,omitempty"`
	Search  string          `json:"search,omitempty"`
	Table   *cohortsTable   `json:"table,omitempty"`
	Foot    *cohortsFoot    `json:"foot,omitempty"`
	Held    *cohortsTable   `json:"held,omitempty"`
}

type cohortsTable struct {
	Heading string        `json:"heading"`
	Columns []string      `json:"columns"`
	Numeric []bool        `json:"numeric"`
	Lines   []cohortsLine `json:"lines"`
}

// cohortsLine is a line of a table of cohorts: a cohort (opening Results
// on it, Href) or a total; Shows the Show values it is drawn under, Find
// what the search reads ("" for a total, always drawn).
type cohortsLine struct {
	resultsLine
	Href  string   `json:"href,omitempty"`
	Shows []string `json:"shows,omitempty"`
	Find  string   `json:"find,omitempty"`
}

// cohortsFoot is the line beneath the table: what a row does, and, where
// a block's cohorts are by whole block, what "All products" means with a
// link to Covered business.
type cohortsFoot struct {
	Text  string `json:"text"`
	Term  string `json:"term,omitempty"`
	Words string `json:"words,omitempty"`
	Link  string `json:"link,omitempty"`
	Href  string `json:"href,omitempty"`
	After string `json:"after,omitempty"`
}

// disclosuresPage is GET /api/valuation's pages.disclosures: Empty its
// one sentence when there is nothing to show; else the For line (its
// label and entries: Results' chooser, each entry's value its address,
// entity, block or treaty) and one view per entry, by that value: its tables (each a group:
// its heading, columns, which hold amounts, its lines and the line
// beneath it), or its one sentence.
type disclosuresPage struct {
	Empty   string            `json:"empty,omitempty"`
	For     string            `json:"for,omitempty"`
	Choices []resultsChoice   `json:"choices,omitempty"`
	Views   []disclosuresView `json:"views,omitempty"`
}

type disclosuresView struct {
	Key    string         `json:"key"`
	Tables []resultsTable `json:"tables"`
	Empty  string         `json:"empty,omitempty"`
}

// closeCSV is a close file's rows by column, nil (and no error) when the
// close has no such file.
func (s *Server) closeCSV(dir, file string) ([]map[string]string, error) {
	t, err := s.readCloseTable(dir, file)
	if err != nil {
		return nil, err
	}
	return t.maps(), nil
}

// maps are the table's rows by column, nil when it has none.
func (t closeTable) maps() []map[string]string {
	var out []map[string]string
	for _, r := range t.rows {
		m := make(map[string]string, len(t.cols))
		for c := range t.cols {
			m[c] = t.get(r, c)
		}
		out = append(out, m)
	}
	return out
}

// closeAmount is a file's amount as the pages write it: as the
// roll-forward writes it (thousands separated, a blank or zero a dash).
func closeAmount(text string) resultsCell { return rollAmount(cellValue(text)) }

// closePagesOf are the pages under Results of the close idx.Periods
// [chosen] (idx may be empty), row the valuation's status: nil for a
// basis with none.
func (s *Server) closePagesOf(vc *valuationCtx, row homeValuation, idx *period.Index, chosen int) (map[string]any, error) {
	decl, ok := closePagesDecls[vc.regime]
	if !ok {
		return nil, nil
	}
	empty := func(what string) string {
		switch {
		case len(idx.Periods) == 0:
			return fmt.Sprintf(closePageNeverRun, what)
		case chosen == len(idx.Periods)-1 && row.State == valRunning:
			return fmt.Sprintf(closePageRunning, what)
		}
		e := idx.Periods[chosen]
		if _, ran := s.closeRan(e); !ran {
			if len(idx.Periods) == 1 {
				return fmt.Sprintf(closePageNeverRun, what)
			}
			return fmt.Sprintf(closePageNotRun, e.Date, what)
		}
		return ""
	}
	cohorts, disclosures := &cohortsPage{}, &disclosuresPage{}
	out := map[string]any{vsecCohorts: cohorts, vsecDisclosures: disclosures}
	cohorts.Empty, disclosures.Empty = empty("cohorts"), empty("disclosures")
	if cohorts.Empty != "" {
		return out, nil
	}
	e := idx.Periods[chosen]
	co, err := s.readCloseTable(e.Dir, decl.cohorts)
	if err != nil {
		return nil, err
	}
	rows := co.maps()
	recon, err := s.closeCSV(e.Dir, decl.reconciliation)
	if err != nil {
		return nil, err
	}
	disc, err := s.closeCSV(e.Dir, decl.disclosures)
	if err != nil {
		return nil, err
	}
	st, err := s.readCloseTable(e.Dir, decl.chooser.statement)
	if err != nil {
		return nil, err
	}
	choices, entities, blocksOf, _ := s.rollChooser(vc, decl.chooser, st, co)
	if len(rows) == 0 {
		cohorts.Empty = fmt.Sprintf(closePageNone, e.Date)
		disclosures.Empty = cohorts.Empty
		return out, nil
	}
	current := chosen == len(idx.Periods)-1
	// Results' address (IP2a): the close, the entity, then its block
	// (compile.IFRS17NoBlock for its products in no block) or the treaty, and
	// the cohort's label.
	resultsHref := func(entity, key, value, cohort string) string {
		q := url.Values{}
		if !current {
			q.Set("close", e.Date)
		}
		q.Set("entity", entity)
		q.Set(key, value)
		if cohort != "" {
			q.Set("cohort", cohort)
		}
		return "#/valuation/" + vc.name + "/" + vsecResults + "?" + q.Encode()
	}
	*cohorts = cohortsPageOf(vc, decl, e.Date, rows, recon, choices, entities, blocksOf, resultsHref)
	*disclosures = disclosuresOf(decl, e.Date, recon, disc, choices)
	return out, nil
}

// reconClosing is a level's closing row of a reconciliation table.
func reconClosing(recon []map[string]string, table, level, entity, block, coverage string) map[string]string {
	var last map[string]string
	for _, r := range recon {
		if r["level"] == level && r["entity"] == entity && r["block"] == block && r["coverage"] == coverage && r["table"] == table {
			last = r // the closing is a table's last row
		}
	}
	return last
}

// levelLRC is a level's liability for remaining coverage: its closing
// remaining coverage without the loss component plus its loss component
// (the reconciliation's own closing), blank when either is.
func levelLRC(closing map[string]string) string {
	if closing == nil {
		return ""
	}
	a, errA := yamlx.ParseFinite(closing["lrc_excluding_loss_component"])
	b, errB := yamlx.ParseFinite(closing["loss_component"])
	if errA != nil || errB != nil {
		return ""
	}
	return fmt.Sprintf("%.6f", a+b)
}

// cohortsPageOf is the Cohorts page of a close that measured cohorts.
func cohortsPageOf(vc *valuationCtx, decl closePagesDecl, date string, rows, recon []map[string]string, choices []resultsChoice, entities []string, blocksOf map[string][]string,
	resultsHref func(entity, key, value, cohort string) string) cohortsPage {
	var issued, held []map[string]string
	for _, r := range rows {
		if r[decl.held] == decl.heldYes {
			held = append(held, r)
		} else {
			issued = append(issued, r)
		}
	}
	// The entities and blocks the close measured, in the chooser's order
	// (Structure's, with its blocks the close measured: rollChooser,
	// measuredBlocks), any it does not list after them.
	var named []string
	mine := map[string][]string{}
	add := func(list []string, x string) []string {
		if !slices.Contains(list, x) {
			list = append(list, x)
		}
		return list
	}
	for _, e := range entities {
		for _, r := range rows {
			if r[decl.entity] == e {
				named = add(named, e)
				break
			}
		}
		mine[e] = slices.Clone(blocksOf[e])
	}
	for _, r := range rows {
		named = add(named, r[decl.entity])
	}
	for _, r := range issued {
		mine[r[decl.entity]] = add(mine[r[decl.entity]], r[decl.block])
	}
	// An entity's words, as the chooser says them.
	label := func(e string) string {
		for _, c := range choices {
			if c.Value == (rollChoice{entity: e}).value() {
				return c.Label
			}
		}
		return e
	}
	blockWords := func(e, b string) string {
		if b == compile.IFRS17NoBlock {
			return decl.chooser.noBlock
		}
		return b
	}
	blockKey := func(e, b string) string { return rollChoice{entity: e, block: b}.value() }
	page := cohortsPage{Show: cohortsShow, Search: cohortsSearch}
	page.Choices = []resultsChoice{{Value: "", Label: cohortsEvery}}
	several := len(named) > 1
	for _, en := range named {
		if len(mine[en]) == 0 {
			continue
		}
		if several {
			page.Choices = append(page.Choices, resultsChoice{Label: label(en), Heading: true})
		}
		for _, b := range mine[en] {
			page.Choices = append(page.Choices, resultsChoice{Value: blockKey(en, b), Label: blockWords(en, b), Indent: several})
		}
	}
	amounts := func(r map[string]string, cols []string) []resultsCell {
		var out []resultsCell
		for _, c := range cols {
			out = append(out, closeAmount(r[c]))
		}
		return out
	}
	word := func(text string) resultsCell { return resultsCell{Text: text} }
	t := &cohortsTable{Heading: fmt.Sprintf(cohortsHeading, shownDate(date)),
		Columns: append([]string{cohortsColBlock, cohortsColProduct, cohortsColYear, cohortsColProf}, cohortsColumns...),
		Numeric: []bool{false, false, false, false, true, true, true, true, true}}
	wholeBlock := false
	for _, en := range named {
		if len(mine[en]) == 0 {
			continue
		}
		for _, b := range mine[en] {
			for _, r := range issued {
				if r[decl.entity] != en || r[decl.block] != b {
					continue
				}
				product := r[decl.product]
				if product == "" {
					product, wholeBlock = cohortsAll, true
				}
				find := strings.Join([]string{blockWords(en, b), product, r[decl.year], r[decl.profitability]}, " ")
				cells := append([]resultsCell{word(product), word(r[decl.year]), word(r[decl.profitability])}, amounts(r, decl.amounts)...)
				t.Lines = append(t.Lines, cohortsLine{resultsLine: resultsLine{Kind: "block", Name: blockKey(en, b) + "|" + r[decl.label], Label: blockWords(en, b), Cells: cells},
					Href: resultsHref(en, "block", b, r[decl.label]), Shows: []string{"", blockKey(en, b)}, Find: find})
			}
			// The block's totals, drawn while it is shown alone.
			t.Lines = append(t.Lines, levelTotal(decl, recon, "block", en, b, decl.issued, blockWords(en, b), []string{blockKey(en, b)}))
		}
		// The entity's totals, drawn under Every block.
		t.Lines = append(t.Lines, levelTotal(decl, recon, "entity", en, "", decl.issued, label(en), []string{""}))
	}
	if len(issued) > 0 {
		page.Table = t
		page.Foot = &cohortsFoot{Text: cohortsFootText}
		if wholeBlock {
			page.Foot.Term, page.Foot.Words, page.Foot.Link, page.Foot.Href, page.Foot.After = cohortsAllTerm, cohortsAllWords, cohortsCovered, "#/valuation/"+vc.name+"/"+vsecCovered, cohortsAfter
		}
	}
	if len(held) > 0 {
		ht := &cohortsTable{Heading: fmt.Sprintf(cohortsHeldHead, shownDate(date)), Columns: append([]string{cohortsColTreaty, cohortsColYear}, cohortsHeldColumns...),
			Numeric: []bool{false, false, true, true, true, true, true}}
		heldCols := append(slices.Clone(decl.amounts[:3]), decl.recovery, decl.amounts[4])
		for _, en := range named {
			any := false
			for _, r := range held {
				if r[decl.entity] != en {
					continue
				}
				any = true
				treaty := r[decl.block]
				cells := append([]resultsCell{word(r[decl.year])}, amounts(r, heldCols)...)
				ht.Lines = append(ht.Lines, cohortsLine{resultsLine: resultsLine{Kind: "block", Name: treaty + "|" + r[decl.label], Label: treaty, Cells: cells},
					Href: resultsHref(en, "treaty", treaty, "")})
			}
			if any {
				tot := levelTotal(decl, recon, "entity", en, "", decl.heldCoverage, label(en), nil)
				tot.Cells = tot.Cells[2:] // no product or profitability column
				ht.Lines = append(ht.Lines, tot)
			}
		}
		page.Held = ht
	}
	return page
}

// levelTotal is a level's totals line, read from the close's
// reconciliation: the present value of future cash flows, the risk
// adjustment and the margin at the measurement's closing, the loss (or
// loss-recovery) component and the liability for remaining coverage at
// the remaining coverage's closing; a dash where the close gives none.
func levelTotal(decl closePagesDecl, recon []map[string]string, level, entity, block, coverage, label string, shows []string) cohortsLine {
	m := reconClosing(recon, decl.measure, level, entity, block, coverage)
	r := reconClosing(recon, decl.reconcile, level, entity, block, coverage)
	get := func(row map[string]string, col string) resultsCell {
		if row == nil {
			return resultsCell{Text: resultsDash}
		}
		return closeAmount(row[col])
	}
	blank := resultsCell{Text: ""}
	cells := []resultsCell{blank, blank, blank, get(m, "pv_future_cash_flows"), get(m, "risk_adjustment"), get(m, "csm"), get(r, "loss_component"), closeAmount(levelLRC(r))}
	return cohortsLine{resultsLine: resultsLine{Kind: "total", Name: level + ":" + entity + "/" + block, Label: label, Cells: cells}, Shows: shows}
}

// disclosuresOf is the Disclosures page of a close that measured cohorts:
// Results' chooser (choices) and a view for each of its entries.
func disclosuresOf(decl closePagesDecl, date string, recon, disc []map[string]string, choices []resultsChoice) disclosuresPage {
	page := disclosuresPage{For: decl.chooser.forWord, Choices: choices}
	for _, c := range choices {
		if c.Heading {
			continue
		}
		q, _ := url.ParseQuery(c.Value)
		entity, block, treaty := q.Get("entity"), q.Get("block"), q.Get("treaty")
		level, coverage := compile.IFRS17LevelEntity, decl.issued
		switch {
		case treaty != "":
			level, block, coverage = compile.IFRS17LevelTreaty, treaty, decl.heldCoverage
		case block != "":
			level = compile.IFRS17LevelBlock
		}
		mine := func(rows []map[string]string) []map[string]string {
			var out []map[string]string
			for _, r := range rows {
				if r["level"] == level && r["entity"] == entity && r["block"] == block && r["coverage"] == coverage {
					out = append(out, r)
				}
			}
			return out
		}
		v := disclosuresView{Key: c.Value, Tables: []resultsTable{}}
		held := treaty != ""
		if t, ok := reconcileTable(decl, mine(recon), held); ok {
			v.Tables = append(v.Tables, t)
		}
		for i, sec := range decl.sections {
			if t, ok := disclosureTable(sec, i, mine(disc), held); ok {
				v.Tables = append(v.Tables, t)
			}
		}
		if len(v.Tables) == 0 {
			name := c.Label
			v.Empty = fmt.Sprintf(discNotDrawn, shownDate(date), name)
		}
		page.Views = append(page.Views, v)
	}
	return page
}

// reconcileTable is the reconciliation of the remaining coverage and
// incurred claims for a level's rows: the steps down (a step with no
// amount left out), its three columns and their total, Opening first and
// Closing the total line; the close's
// lines that are no step (reinsurance held's sign) beneath it.
func reconcileTable(decl closePagesDecl, rows []map[string]string, held bool) (resultsTable, bool) {
	cols := []string{discStep, discNoLC, discLC, discIncurred, discTotal}
	if held {
		cols[1], cols[2] = discNoLRC, discLRC
	}
	t := resultsTable{ID: "reconciliation", Heading: discReconcile, Columns: cols, Numeric: []bool{false, true, true, true, true}}
	var notes []string
	for _, r := range rows {
		switch r["table"] {
		case decl.reconcile:
		case "":
			notes = append(notes, r["row"])
			continue
		default:
			continue
		}
		parts := []string{r["lrc_excluding_loss_component"], r["loss_component"], r["liability_for_incurred_claims"]}
		var cells []resultsCell
		sum, whole, moved := 0.0, true, false
		for _, p := range parts {
			cells = append(cells, closeAmount(p))
			x, err := yamlx.ParseFinite(p)
			if err != nil {
				whole = false
				continue
			}
			sum += x
			moved = moved || x != 0
		}
		// A step with nothing at this level is not drawn (walk 23);
		// Opening and Closing always are.
		if !moved && r["row"] != compile.RowOpening && r["row"] != compile.RowClosing {
			continue
		}
		total := resultsCell{Text: resultsDash}
		if whole {
			total = closeAmount(fmt.Sprintf("%.6f", sum))
		}
		kind := "block"
		if r["row"] == compile.RowClosing {
			kind = "total"
		}
		t.Lines = append(t.Lines, resultsLine{Kind: kind, Name: r["row"], Label: r["row"], Cells: append(cells, total)})
	}
	t.Line = strings.Join(notes, " ")
	return t, len(t.Lines) > 0
}

// disclosureTable is a level's group of Disclosures from the close's
// sections it reads: each item a line (in the close's order; several
// sections each a column), the section's total item its total line, a
// figure a dash where the close gives none, an item the close gives in
// words (the risk adjustment's method, a confidence level not given) its
// words; none when the close wrote none of its sections for the level.
func disclosureTable(sec disclosureSection, i int, rows []map[string]string, held bool) (resultsTable, bool) {
	var from []int // which of sec.from each row's section is
	var mine []map[string]string
	for _, r := range rows {
		for j, prefix := range sec.from {
			if strings.HasPrefix(r["section"], prefix) {
				mine, from = append(mine, r), append(from, j)
				break
			}
		}
	}
	if len(mine) == 0 {
		return resultsTable{}, false
	}
	heading := sec.heading
	if held {
		heading = sec.held
	}
	t := resultsTable{ID: fmt.Sprintf("disclosure-%d", i), Heading: heading}
	// The columns: for contracts issued, one for each of the first split
	// sections (whichever the close wrote); else one, of amounts or of
	// words.
	split := !held && sec.split > 0
	words := false
	for _, r := range mine {
		if strings.TrimSpace(r["value"]) == "" && r["note"] != "" {
			words = true
		}
	}
	t.Columns = []string{sec.label}
	if split {
		t.Columns = append(t.Columns, sec.columns...)
	} else if words {
		t.Columns = append(t.Columns, discDetail)
	} else {
		t.Columns = append(t.Columns, discAmount)
	}
	t.Numeric = []bool{false}
	for range t.Columns[1:] {
		t.Numeric = append(t.Numeric, !words)
	}
	var items []string
	cells := map[string][]resultsCell{}
	small := map[string]string{}
	for k, r := range mine {
		item := r["item"]
		if !slices.Contains(items, item) {
			items = append(items, item)
			cells[item] = make([]resultsCell, len(t.Columns)-1)
			for c := range cells[item] {
				cells[item][c] = resultsCell{Text: resultsDash}
			}
		}
		col := 0
		if split && from[k] < len(sec.columns) {
			col = from[k]
		}
		switch {
		case words:
			text := r["note"]
			if strings.TrimSpace(r["value"]) != "" {
				if x, err := yamlx.ParseFinite(r["value"]); err == nil && item == engineConfidence {
					text = shareWord(x)
				} else {
					text = r["value"]
				}
			}
			cells[item][col] = resultsCell{Text: engineWords.Replace(text)}
		default:
			cells[item][col] = closeAmount(r["value"])
			if r["note"] != "" {
				small[item] = engineWords.Replace(r["note"])
			}
		}
	}
	for _, item := range items {
		label := item
		if rest, ok := strings.CutPrefix(item, engineMethodFor); ok {
			label = fmt.Sprintf(discMethodFor, rest)
		}
		kind := "block"
		if sec.total != "" && item == sec.total || held && strings.EqualFold(item, sec.held) {
			kind = "total"
		}
		note := small[item]
		if kind == "total" && note != "" {
			// A total's note says how the table was made: the quiet line
			// under the table, not small print in the Total line.
			t.Line, note = note, ""
		}
		t.Lines = append(t.Lines, resultsLine{Kind: kind, Name: item, Label: label, Cells: cells[item], Small: note})
	}
	return t, true
}
