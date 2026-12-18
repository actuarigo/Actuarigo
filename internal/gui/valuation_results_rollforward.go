package gui

// A valuation's Results drawn as a roll-forward (IP2a, D6, P6, P7): for a
// basis whose close writes a result of the period by level and a
// reconciliation of the measurement components by level (IFRS 17), a
// chooser of what the page shows (a legal entity, one of its blocks, one
// cohort of a block, or one treaty of reinsurance held), the result of the
// period for it, and the steps from the prior close to this one. Every
// figure is read from the chosen close's own files (its statement, its
// reconciliation, its cohorts file and its disclosures); the server
// derives only what those files write no figure for, each said where it
// is done: an entity's result of the period (its blocks' rows summed), a
// cohort's service result (its revenue less its service expenses), the
// finance line (profit or loss and other comprehensive income together),
// a step's Total (its three columns summed), and contracts initially
// recognized shown as Disclosures shows them (their present value without
// the cash flows paid before the close, which follow on a row of their
// own; the loss on onerous contracts named directly beneath the row as an
// "of which" line, part of it and not of the column's sum). The page
// shows what this serves and adds nothing up.
// What a basis shows is declared once, in its valuationResultsDecl's
// rollForward.

import (
	"bytes"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// resultsRollForwardDecl is a basis's Results as a roll-forward: the
// close's files and their columns, the page's words.
type resultsRollForwardDecl struct {
	// The close's files.
	statement, reconciliation, cohorts, disclosures string
	// The chooser: its label, the words of an entity's products in no
	// block, the quiet heading over the treaties, the cohorts' first
	// entry and their search box's words.
	forWord, cohortWord, noBlock, heldWord, allCohorts, search string
	// The files' rows: the statement's row column and its values for a
	// block and a treaty; the coverage column's values for contracts
	// issued and reinsurance held; the reconciliation's level column and
	// its levels, its table column and the table read, its row column.
	rowCol, blockRow, treatyRow            string
	coverageCol, issued, held              string
	levelCol, entityLevel, blockLevel      string
	cohortLevel, treatyLevel               string
	tableCol, table, stepCol               string
	entityCol, blockCol, productCol        string
	yearCol, profitCol, cohortCol, heldCol string
	// The result of the period: its heading, its lines for contracts
	// issued and for a treaty (each a label and the columns summed, or
	// a revenue less expenses), the line of other comprehensive income
	// (drawn only when not 0), and a cohort's quiet line when it has no
	// result of the period.
	periodHeading       string
	issuedLines         []resultsPeriodDecl
	heldLines           []resultsPeriodDecl
	ociLine             resultsPeriodDecl
	recognized, started string
	// The roll-forward: its headings (contracts issued, a treaty), the
	// steps' column heading, the amount columns (their labels and the
	// reconciliation's columns), the Total's heading; the rows that open
	// and close it, and those that tell a cohort's start (started fresh,
	// initially recognized); the sentence where the level has no rows.
	heading, heldHeading, stepWord string
	columns                        []resultsColumnPart
	totalWord                      string
	opening, closing               string
	freshRow, newRow               string
	noRows                         string
	// The page's note where the close has no actuals file: its words, the
	// link's, the section it opens, and the close's information line
	// that says an amount was taken as expected.
	noActuals, actualsWord, actualsSection string
	expected                               *regexp.Regexp
	// Contracts initially recognized (walk 4, 13): the disclosures'
	// section (its start) and item that give the cash flows the contracts
	// paid before the close, the words of their row, the line beneath it,
	// and the "of which" line naming the loss on onerous contracts
	// recognized (a sub-line, not added into the columns).
	newSection, beforeItem, beforeWords, beforeSmall, lossWords string
	// The page's one line beneath its tables (walk 2, 3): what the closes
	// strip and Home count beyond the roll-forward (contracts issued
	// only), and that the page's amounts are rounded separately.
	headline, rounded string
	// This run's order (walk 15): the lines that ask for an input first
	// (action), then the others; the lines the same at every close
	// (standing) once, folded under standingWords.
	action, standing *regexp.Regexp
	standingWords    string
}

// resultsPeriodDecl is a line of the result of the period: its label and
// the columns its amount is the sum of (less: a column taken away).
type resultsPeriodDecl struct {
	label   string
	columns []string
	less    string
}

// resultsColumnPart is one amount column of the roll-forward: its heading
// and the reconciliation's column.
type resultsColumnPart struct {
	label, column string
}

// expectedLine matches the close's information on amounts taken as
// expected: the one note (compile.IFRS17ExpectedNote), or a close's lines
// per product and item from before it.
var expectedLine = compile.IFRS17ExpectedLine

// The words of IFRS 17's Results (IP2a, the overview's Terms), declared once.
var ifrs17RollForward = &resultsRollForwardDecl{
	statement: compile.IFRS17StatementFile, reconciliation: compile.IFRS17ReconciliationFile, cohorts: compile.IFRS17GroupsFile,
	disclosures: compile.IFRS17DisclosuresFile,
	forWord:     "For", cohortWord: "Cohort", noBlock: "No block", heldWord: "Reinsurance held", allCohorts: "All cohorts", search: "Search",
	rowCol: "row", blockRow: compile.IFRS17LevelBlock, treatyRow: compile.IFRS17LevelTreaty,
	coverageCol: "coverage", issued: compile.IFRS17CoverageIssue, held: compile.IFRS17CoverageHeld,
	levelCol: "level", entityLevel: compile.IFRS17LevelEntity, blockLevel: compile.IFRS17LevelBlock,
	cohortLevel: compile.IFRS17LevelCohort, treatyLevel: compile.IFRS17LevelTreaty,
	tableCol: "table", table: compile.IFRS17Reconcile101, stepCol: "row",
	entityCol: "entity", blockCol: "block", productCol: "product", yearCol: "issue_year", profitCol: "profitability", cohortCol: "cohort", heldCol: "held",
	periodHeading: "Result of the period",
	issuedLines: []resultsPeriodDecl{
		{label: "Insurance revenue", columns: []string{"insurance_revenue"}},
		{label: "Insurance service expenses", columns: []string{"insurance_service_expenses"}},
		{label: "Insurance service result", columns: []string{"insurance_service_result"}, less: "insurance_service_expenses"},
		{label: "Insurance finance income or expenses", columns: []string{"insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci"}},
	},
	heldLines: []resultsPeriodDecl{
		{label: "Reinsurance result", columns: []string{"insurance_service_result"}},
		{label: "Finance income or expenses from reinsurance held", columns: []string{"insurance_finance_expenses_profit_or_loss", "insurance_finance_expenses_oci"}},
	},
	ociLine:    resultsPeriodDecl{label: "Of which in other comprehensive income", columns: []string{"insurance_finance_expenses_oci"}},
	recognized: "First recognized at this close", started: "Started fresh at this close",
	heading:     "Liability for remaining coverage, from the prior close to this one",
	heldHeading: "Reinsurance held for remaining coverage, from the prior close to this one",
	stepWord:    "Step",
	columns: []resultsColumnPart{{"Present value of future cash flows", "pv_future_cash_flows"}, {"Risk adjustment", "risk_adjustment"},
		{"Contractual service margin", "csm"}},
	totalWord: "Total", opening: compile.RowOpening, closing: compile.RowClosing,
	freshRow: compile.RowFresh, newRow: compile.RowNewContracts,
	noRows:      "The close measured nothing here.",
	noActuals:   "This close has no actuals file, so the cash flows of the period are taken as expected.",
	actualsWord: "Actuals", actualsSection: "actuals", expected: expectedLine,
	newSection: "Contracts initially recognized in the period (107)", beforeItem: "Cash flows before the close",
	beforeWords:   "Paid before the close",
	beforeSmall:   "Cash received or paid before the close by the contracts recognized: in Cash flows below, so taken off here; not part of the present value.",
	lossWords:     "Of which: loss component of the onerous contracts recognized",
	headline:      "The total in the closes strip and on Home also counts incurred claims, for contracts issued only (not reinsurance held).",
	rounded:       "Amounts on this page are rounded separately, so rows may not add to their totals to the cent.",
	action:        regexp.MustCompile(`\bno .+ (?:is|are) given\b|^No actual|\bstates no\b|\bis not a cohort of this close\b`),
	standing:      regexp.MustCompile(`(?i)\bnot covered by IFRS 17 in this version\b|\bis not valued under IFRS 17\b`),
	standingWords: "What is not covered (the same at every close)",
}

// roundedLine is the quiet line on a results workbook's tab whose rows
// and totals are each rounded to the cent (walk 3, audit 17); Results says
// it for the whole page (resultsRollForwardDecl.rounded).
const roundedLine = "Rows and totals are rounded separately, so the rows may not add to the total to the cent."

// fullWords writes the close's "CSM" in full, as the pages' columns name
// it (walk 19; compile.FullWords).
func fullWords(s string) string { return compile.FullWords(s) }

// resultsRollForward is a roll-forward's Results (GET /api/valuation's
// results.roll_forward): the chooser (its label, the first dropdown's
// entries and the one chosen; the second's, a block's cohorts, only when
// a block is chosen, with its search box's words), the result of the
// period (its heading, its lines, the quiet line beneath them), and the
// roll-forward's group (its heading, its columns, its lines, or the
// sentence in their place).
type resultsRollForward struct {
	For        string          `json:"for"`
	CohortWord string          `json:"cohort_word,omitempty"`
	Choices    []resultsChoice `json:"choices"`
	Chosen     string          `json:"chosen"`
	Cohorts    []resultsChoice `json:"cohorts,omitempty"`
	Cohort     string          `json:"cohort,omitempty"`
	Search     string          `json:"search,omitempty"`
	PeriodHead string          `json:"period_heading"`
	Period     []resultsLine   `json:"period"`
	PeriodLine string          `json:"period_line,omitempty"`
	Heading    string          `json:"heading"`
	Columns    []string        `json:"columns,omitempty"`
	Lines      []resultsLine   `json:"lines,omitempty"`
	Empty      string          `json:"empty,omitempty"`
	// Line is the page's quiet line beneath its tables: what the closes
	// strip counts, and that amounts are rounded separately.
	Line string `json:"line,omitempty"`
}

// resultsChoice is an entry of the chooser: Value the page's address for
// it (the route's query beside ?close=: entity, block, cohort, treaty),
// Label its words, Indent an entry under the one before it (a block under
// its entity), Heading a quiet heading over the entries after it (no
// Value).
type resultsChoice struct {
	Value   string `json:"value,omitempty"`
	Label   string `json:"label"`
	Indent  bool   `json:"indent,omitempty"`
	Heading bool   `json:"heading,omitempty"`
}

// closeTable is one of a close's CSV files: its columns and rows.
type closeTable struct {
	cols map[string]int
	rows [][]string
}

// get is a row's value of the column name ("" when the file has none).
func (t closeTable) get(row []string, name string) string {
	if i, ok := t.cols[name]; ok && i < len(row) {
		return row[i]
	}
	return ""
}

// where are the rows whose columns hold the values given.
func (t closeTable) where(match map[string]string) [][]string {
	var out [][]string
	for _, r := range t.rows {
		ok := true
		for k, v := range match {
			if t.get(r, k) != v {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, r)
		}
	}
	return out
}

// readCloseTable reads one of a close's CSV files (its # lines left out);
// an empty table when the close has no such file.
func (s *Server) readCloseTable(dir, name string) (closeTable, error) {
	t := closeTable{cols: map[string]int{}}
	raw, err := s.files().Read(filepath.Join(dir, name))
	if err != nil {
		if _, statErr := s.files().Stat(filepath.Join(dir, name)); statErr != nil {
			return t, nil
		}
		return t, err
	}
	r := yamlx.NewCSVReader(bytes.NewReader(raw))
	r.Comment = '#'
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return t, fmt.Errorf("%s: %w", name, err)
	}
	if len(rows) == 0 {
		return t, nil
	}
	for i, c := range rows[0] {
		t.cols[c] = i
	}
	t.rows = rows[1:]
	return t, nil
}

// cellValue is a cell's amount: nil when blank (not calculated) or not a
// number.
func cellValue(text string) *float64 {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	x, err := yamlx.ParseFinite(strings.TrimSpace(text))
	if err != nil {
		return nil
	}
	return &x
}

// sumCells is the sum of the columns over the rows: nil when no row is
// given or any cell is blank.
func sumCells(t closeTable, rows [][]string, cols []string) *float64 {
	if len(rows) == 0 {
		return nil
	}
	total := 0.0
	for _, r := range rows {
		for _, c := range cols {
			v := cellValue(t.get(r, c))
			if v == nil {
				return nil
			}
			total += *v
		}
	}
	return &total
}

// rollAmount is an amount as the roll-forward writes it: a dash for 0 or
// none (§4.3).
func rollAmount(v *float64) resultsCell {
	if v == nil || *v == 0 {
		return resultsCell{Text: resultsDash}
	}
	return resultsAmount(v)
}

// rollChoice is what the chooser names: an entity, one of its blocks
// (block, or compile.IFRS17NoBlock for its products in no block), a
// cohort of the block (its label), or a treaty.
type rollChoice struct {
	entity, block, cohort, treaty string
}

// value is the choice as the page's address.
func (c rollChoice) value() string {
	q := url.Values{}
	q.Set("entity", c.entity)
	if c.block != "" {
		q.Set("block", c.block)
	}
	if c.cohort != "" {
		q.Set("cohort", c.cohort)
	}
	if c.treaty != "" {
		q.Set("treaty", c.treaty)
	}
	return q.Encode()
}

// rollForwardOf fills out with the roll-forward of the close at dir for
// the choice the request names (vc.view: entity, block, cohort, treaty),
// falling back to the entity where this close does not have it, and to
// the first entity with none named (P7).
func (s *Server) rollForwardOf(out *valuationResults, vc *valuationCtx, d *resultsRollForwardDecl, dir string, entries []period.RequirementEntry) error {
	st, err := s.readCloseTable(dir, d.statement)
	if err != nil {
		return err
	}
	rec, err := s.readCloseTable(dir, d.reconciliation)
	if err != nil {
		return err
	}
	co, err := s.readCloseTable(dir, d.cohorts)
	if err != nil {
		return err
	}
	dis, err := s.readCloseTable(dir, d.disclosures)
	if err != nil {
		return err
	}
	rf := &resultsRollForward{For: d.forWord, PeriodHead: d.periodHeading}
	out.RollForward = rf

	// The chooser: the entities in Structure's order, each with its
	// blocks (and its products in no block, where the close has any),
	// then the treaties the close measured (rollChooser).
	var entities []string
	var blocksOf map[string][]string
	var treaties []rollTreaty
	rf.Choices, entities, blocksOf, treaties = s.rollChooser(vc, d, st, co)
	if len(entities) == 0 {
		rf.Heading, rf.Empty = d.heading, d.noRows
		return nil
	}

	// The choice the request names, where this close has it.
	ask := rollChoice{entity: vc.view.Get("entity"), block: vc.view.Get("block"), cohort: vc.view.Get("cohort"), treaty: vc.view.Get("treaty")}
	cohortRows := func(e, b string) [][]string { return d.issuedCohorts(co, e, b) }
	if !slices.Contains(entities, ask.entity) {
		ask = rollChoice{entity: entities[0]}
	}
	// A cohort named as another close showed it: this close's name for it
	// (shown or sorting's, the rule the actuals use; IF4 I).
	if ask.cohort != "" && ask.block != "" {
		rows := cohortRows(ask.entity, ask.block)
		if !slices.ContainsFunc(rows, func(r []string) bool { return co.get(r, d.cohortCol) == ask.cohort }) {
			for _, r := range rows {
				if compile.IFRS17SameCohortWords(co.get(r, d.cohortCol), ask.cohort) {
					ask.cohort = co.get(r, d.cohortCol)
					break
				}
			}
		}
	}
	switch {
	case ask.treaty != "":
		if ask.block != "" || ask.cohort != "" || !slices.Contains(treaties, rollTreaty{ask.entity, ask.treaty}) {
			ask = rollChoice{entity: ask.entity}
		}
	case ask.block != "":
		if !slices.Contains(blocksOf[ask.entity], ask.block) {
			ask = rollChoice{entity: ask.entity}
		} else if ask.cohort != "" && !slices.ContainsFunc(cohortRows(ask.entity, ask.block), func(r []string) bool { return co.get(r, d.cohortCol) == ask.cohort }) {
			ask = rollChoice{entity: ask.entity}
		}
	default:
		ask = rollChoice{entity: ask.entity}
	}
	rf.Chosen = rollChoice{entity: ask.entity, block: ask.block, treaty: ask.treaty}.value()

	// The second dropdown: a block's cohorts, by their labels, in the
	// file's order (product, issue year, profitability).
	if ask.block != "" {
		all := rollChoice{entity: ask.entity, block: ask.block}
		rf.Cohorts = []resultsChoice{{Value: all.value(), Label: d.allCohorts}}
		for _, r := range cohortRows(ask.entity, ask.block) {
			c := all
			c.cohort = co.get(r, d.cohortCol)
			rf.Cohorts = append(rf.Cohorts, resultsChoice{Value: c.value(), Label: c.cohort})
		}
		rf.CohortWord = d.cohortWord
		rf.Cohort, rf.Search = rollChoice{entity: ask.entity, block: ask.block, cohort: ask.cohort}.value(), d.search
	}

	// The result of the period and the reconciliation's rows for the
	// choice.
	steps := map[string]string{d.tableCol: d.table, d.entityCol: ask.entity}
	lines := d.issuedLines
	rf.Heading = d.heading
	var period func(cols []string) *float64
	switch {
	case ask.treaty != "":
		lines, rf.Heading = d.heldLines, d.heldHeading
		rows := st.where(map[string]string{d.rowCol: d.treatyRow, d.coverageCol: d.held, d.entityCol: ask.entity, d.blockCol: ask.treaty})
		period = func(cols []string) *float64 { return sumCells(st, rows, cols) }
		steps[d.levelCol], steps[d.coverageCol], steps[d.blockCol] = d.treatyLevel, d.held, ask.treaty
	case ask.cohort != "":
		var row []string
		for _, r := range cohortRows(ask.entity, ask.block) {
			if co.get(r, d.cohortCol) == ask.cohort {
				row = r
			}
		}
		period = func(cols []string) *float64 { return sumCells(co, [][]string{row}, cols) }
		steps[d.levelCol], steps[d.coverageCol], steps[d.blockCol] = d.cohortLevel, d.issued, ask.block
		steps[d.productCol], steps[d.yearCol], steps[d.profitCol] = co.get(row, d.productCol), co.get(row, d.yearCol), co.get(row, d.profitCol)
	case ask.block != "":
		rows := st.where(map[string]string{d.rowCol: d.blockRow, d.coverageCol: d.issued, d.entityCol: ask.entity, d.blockCol: ask.block})
		period = func(cols []string) *float64 { return sumCells(st, rows, cols) }
		steps[d.levelCol], steps[d.coverageCol], steps[d.blockCol] = d.blockLevel, d.issued, ask.block
	default:
		// The entity's result of the period: its blocks' rows summed (the
		// statement writes the entity's position, not its result).
		rows := st.where(map[string]string{d.rowCol: d.blockRow, d.coverageCol: d.issued, d.entityCol: ask.entity})
		period = func(cols []string) *float64 { return sumCells(st, rows, cols) }
		steps[d.levelCol], steps[d.coverageCol] = d.entityLevel, d.issued
	}
	stepRows := rec.where(steps)
	has := func(row string) []string {
		for _, r := range stepRows {
			if rec.get(r, d.stepCol) == row {
				return r
			}
		}
		return nil
	}
	// A cohort started fresh at this close has no result of the period:
	// its lines are dashes, the quiet line beneath says so. A cohort
	// measured at initial recognition at this close has the same quiet
	// line; its lines are dashes too unless it has amounts (a cohort
	// recognized onerous shows its loss in its service expenses: IP2a
	// #3, owner's answer).
	none := false
	if ask.cohort != "" {
		opening, recognized := has(d.opening), has(d.newRow)
		switch {
		case has(d.freshRow) != nil:
			rf.PeriodLine, none = d.started, true
		case (opening == nil || isZero(rec, opening, d.columns)) && recognized != nil && !isZero(rec, recognized, d.columns):
			rf.PeriodLine, none = d.recognized, true
			for _, l := range lines {
				if v := period(l.columns); v != nil && *v != 0 {
					none = false
				}
			}
		}
	}
	periodLine := func(l resultsPeriodDecl) resultsLine {
		line := resultsLine{Kind: "block", Name: l.label, Label: l.label}
		if none {
			line.Cells = []resultsCell{{Text: resultsDash}}
			return line
		}
		v := period(l.columns)
		if v == nil && l.less != "" {
			// A cohort's service result: its revenue less its service
			// expenses (the cohorts file writes no result of its own).
			if rev, exp := period([]string{"insurance_revenue"}), period([]string{l.less}); rev != nil && exp != nil && ask.cohort != "" {
				x := *rev - *exp
				v = &x
			}
		}
		line.Cells = []resultsCell{resultsAmount(v)}
		return line
	}
	for _, l := range lines {
		rf.Period = append(rf.Period, periodLine(l))
	}
	if oci := period(d.ociLine.columns); !none && oci != nil && *oci != 0 {
		rf.Period = append(rf.Period, periodLine(d.ociLine))
	}

	// The roll-forward: the reconciliation of the measurement components
	// as the close wrote it for the level, Opening first and Closing its
	// total line; each step's Total its three columns summed.
	if len(stepRows) == 0 {
		rf.Empty = d.noRows
		return nil
	}
	rf.Columns = []string{d.stepWord}
	for _, c := range d.columns {
		rf.Columns = append(rf.Columns, c.label)
	}
	rf.Columns = append(rf.Columns, d.totalWord)
	// stepLine is a step's line: its amounts, a dash for 0 or none, and
	// its Total (a row that moves amounts between columns has a Total of
	// 0, §4.3; a row of nothing a dash); moved says whether it has any
	// amount.
	stepLine := func(name, label, kind string, vals []*float64) (line resultsLine, moved bool) {
		line = resultsLine{Kind: kind, Name: name, Label: label}
		var total float64
		for _, v := range vals {
			line.Cells = append(line.Cells, rollAmount(v))
			if v != nil {
				total += *v
				moved = moved || *v != 0
			}
		}
		switch {
		case !moved:
			line.Cells = append(line.Cells, resultsCell{Text: resultsDash})
		default:
			if total < 0.005 && total > -0.005 {
				total = 0
			}
			line.Cells = append(line.Cells, resultsAmount(&total))
		}
		return line, moved
	}
	// The cash flows contracts recognized at this close paid before it, as
	// the close's disclosures give them for the entity or block (walk 4):
	// the reconciliation's present value of contracts initially recognized
	// takes them as expected, so the page shows that present value without
	// them, as Disclosures does, and them on a row of their own; the rows
	// still add to the closing. Disclosures has no cohort or treaty level,
	// so there the close's figures stand.
	var before float64
	if ask.cohort == "" && ask.treaty == "" {
		match := map[string]string{d.levelCol: steps[d.levelCol], d.entityCol: ask.entity, d.coverageCol: d.issued, "item": d.beforeItem}
		if ask.block != "" {
			match[d.blockCol] = ask.block
		}
		for _, r := range dis.where(match) {
			if !strings.HasPrefix(dis.get(r, "section"), d.newSection) {
				continue
			}
			if v := cellValue(dis.get(r, "value")); v != nil {
				before += *v
			}
		}
	}
	pv := slices.IndexFunc(d.columns, func(c resultsColumnPart) bool { return c.column == "pv_future_cash_flows" })
	for _, r := range stepRows {
		name := rec.get(r, d.stepCol)
		kind := "block"
		if name == d.closing {
			kind = "total"
		}
		vals := make([]*float64, len(d.columns))
		for i, c := range d.columns {
			vals[i] = cellValue(rec.get(r, c.column))
		}
		if name != d.newRow || pv < 0 {
			line, moved := stepLine(name, fullWords(name), kind, vals)
			// A step with nothing at this level is not drawn (walk 23);
			// Opening and Closing always are.
			if moved || name == d.opening || name == d.closing {
				rf.Lines = append(rf.Lines, line)
			}
			continue
		}
		// Contracts initially recognized: the loss on those recognized
		// onerous is the row's Total as the close writes it (non-onerous
		// contracts' margin takes up the rest: walk 13, IP2a #3).
		var loss float64
		for _, v := range vals {
			if v != nil {
				loss += *v
			}
		}
		if before != 0 && vals[pv] != nil {
			x := *vals[pv] + before
			vals[pv] = &x
		}
		if line, moved := stepLine(name, fullWords(name), kind, vals); moved {
			rf.Lines = append(rf.Lines, line)
		}
		if ask.treaty == "" && (loss >= 0.005 || loss <= -0.005) {
			// An "of which" line, directly beneath contracts initially
			// recognized: the loss is already in that row's amounts (with
			// the cash flows paid before the close, on their row below),
			// so it is a sub-line of the row and not part of any column's
			// sum (owner's decision).
			line := resultsLine{Kind: "quiet", Name: d.lossWords, Label: d.lossWords, Sub: true}
			for range d.columns {
				line.Cells = append(line.Cells, resultsCell{Text: resultsDash})
			}
			line.Cells = append(line.Cells, resultsAmount(&loss))
			rf.Lines = append(rf.Lines, line)
		}
		if before != 0 {
			cash := make([]*float64, len(d.columns))
			x := -before
			cash[pv] = &x
			line, _ := stepLine(d.beforeWords, d.beforeWords, "block", cash)
			line.Small = d.beforeSmall
			rf.Lines = append(rf.Lines, line)
		}
	}
	rf.Line = d.rounded
	if ask.treaty == "" {
		rf.Line = d.headline + " " + d.rounded
	}
	return nil
}

// rollTreaty is a treaty of reinsurance held and the entity holding it.
type rollTreaty struct{ entity, name string }

// rollChooser is the For chooser of a close whose statement is st and
// cohorts file co (IP2a §2.2; Disclosures draws it too, and Cohorts' Show
// lists its blocks): the entities in Structure's order, each with the
// blocks the close measured (measuredBlocks; and its products in no
// block, where the close has any), then the treaties the close measured;
// and those entities, blocks and treaties.
func (s *Server) rollChooser(vc *valuationCtx, d *resultsRollForwardDecl, st, co closeTable) (choices []resultsChoice, entities []string, blocksOf map[string][]string, treaties []rollTreaty) {
	entities, blocksOf, labels := s.rollStructure(vc, st)
	blocksOf = d.measuredBlocks(co, blocksOf)
	for _, r := range st.where(map[string]string{d.rowCol: d.treatyRow, d.coverageCol: d.held}) {
		t := rollTreaty{st.get(r, d.entityCol), st.get(r, d.blockCol)}
		if !slices.Contains(treaties, t) {
			treaties = append(treaties, t)
		}
	}
	for _, e := range entities {
		choices = append(choices, resultsChoice{Value: rollChoice{entity: e}.value(), Label: labels[e]})
		for _, b := range blocksOf[e] {
			label := b
			if b == compile.IFRS17NoBlock {
				label = d.noBlock
			}
			choices = append(choices, resultsChoice{Value: rollChoice{entity: e, block: b}.value(), Label: label, Indent: true})
		}
	}
	if len(treaties) > 0 {
		choices = append(choices, resultsChoice{Label: d.heldWord, Heading: true})
		names := map[string]int{}
		for _, t := range treaties {
			names[t.name]++
		}
		for _, t := range treaties {
			label := t.name
			if names[t.name] > 1 {
				label += " · " + labels[t.entity]
			}
			choices = append(choices, resultsChoice{Value: rollChoice{entity: t.entity, treaty: t.name}.value(), Label: label, Indent: true})
		}
	}
	return choices, entities, blocksOf, treaties
}

// issuedCohorts are the rows of the close's cohorts file co for the
// cohorts of contracts issued of the entity e's block b.
func (d *resultsRollForwardDecl) issuedCohorts(co closeTable, e, b string) [][]string {
	return slices.DeleteFunc(co.where(map[string]string{d.entityCol: e, d.blockCol: b}), func(r []string) bool { return co.get(r, d.heldCol) == "yes" })
}

// measuredBlocks are the blocks of blocksOf in which the close (its
// cohorts file co) measured a cohort of contracts issued, in blocksOf's
// order: the one rule for the blocks the For chooser and Cohorts' Show
// list, so a block the valuation does not cover is on neither.
func (d *resultsRollForwardDecl) measuredBlocks(co closeTable, blocksOf map[string][]string) map[string][]string {
	out := map[string][]string{}
	for e, bs := range blocksOf {
		for _, b := range bs {
			if len(d.issuedCohorts(co, e, b)) > 0 {
				out[e] = append(out[e], b)
			}
		}
	}
	return out
}

// isZero reports whether a reconciliation row's amount columns are all 0
// or blank.
func isZero(rec closeTable, row []string, cols []resultsColumnPart) bool {
	for _, c := range cols {
		if v := cellValue(rec.get(row, c.column)); v != nil && *v != 0 {
			return false
		}
	}
	return true
}

// rollStructure are the chooser's entities in Structure's order (the
// valuation's own, and any the close's statement names), each one's
// blocks in Structure's order with compile.IFRS17NoBlock last where the
// close has products of it in no block (P2), and each entity's words.
func (s *Server) rollStructure(vc *valuationCtx, st closeTable) (entities []string, blocksOf map[string][]string, labels map[string]string) {
	blocksOf, labels = map[string][]string{}, map[string]string{}
	add := func(list []string, xs ...string) []string {
		for _, x := range xs {
			if x != "" && !slices.Contains(list, x) {
				list = append(list, x)
			}
		}
		return list
	}
	var named []string
	for _, r := range st.rows {
		named = add(named, st.get(r, "entity"))
	}
	own := slices.Clone(named)
	if vc.membersKnown {
		own = add(own, vc.members.Entities...)
	}
	own = add(own, vc.setup.Scope[vc.regime].Entities...)
	if stc := vc.set.Structure; stc != nil {
		for _, e := range stc.Entities {
			if slices.Contains(own, e.Name) {
				entities = add(entities, e.Name)
				labels[e.Name] = e.Label
			}
		}
		for _, b := range stc.Blocks {
			if builtBlock(b) {
				continue // its lines are in no block: keyed compile.IFRS17NoBlock, below
			}
			if slices.Contains(own, b.Entity) {
				blocksOf[b.Entity] = add(blocksOf[b.Entity], b.Name)
			}
		}
	}
	entities = add(entities, own...)
	for _, e := range entities {
		if labels[e] == "" {
			labels[e] = e
		}
	}
	// Products of an entity in no block: keyed by compile.IFRS17NoBlock
	// in the block's place, listed only where the close has any (P2).
	for _, r := range st.rows {
		e, b := st.get(r, "entity"), st.get(r, "block")
		if b == compile.IFRS17NoBlock && st.get(r, "row") == compile.IFRS17LevelBlock {
			blocksOf[e] = add(blocksOf[e], b)
		}
	}
	return entities, blocksOf, labels
}

// wholeCloseNotes are the notes on what a close left not calculated, for a
// Results whose figures all follow from the whole close (a roll-forward):
// each cause that has an input on a valuation page, linked to it. The
// run's count is theirs (valuationRun.notes).
func (s *Server) wholeCloseNotes(vc *valuationCtx, causes []closeCause) []resultsMissing {
	var out []resultsMissing
	for _, c := range causes {
		if m, ok := s.resultsMissingOf(vc, c, nil); ok {
			out = append(out, m)
		}
	}
	return out
}

// rollForwardResults are the Results of the close cur as a roll-forward:
// the page's one note (what was not calculated, else the close's missing
// actuals file), the roll-forward, and the run's other lines (first, the
// lines said before every other: sameInforceLines).
func (s *Server) rollForwardResults(vc *valuationCtx, d *resultsRollForwardDecl, cur period.Entry, first []string) (*valuationResults, error) {
	entries, err := closeEntries(cur.Dir)
	if err != nil {
		return nil, err
	}
	out := &valuationResults{Shape: "roll_forward"}
	if err := s.rollForwardOf(out, vc, d, cur.Dir, entries); err != nil {
		return nil, err
	}
	info, causes := vc.words.closeCauses(entries)
	out.Missing = s.wholeCloseNotes(vc, causes)
	// A close that formed no cohorts, for no input left blank: its one
	// line is This run's (owner, 2026-12-13), the page's only line on it
	// (a blank input's is the note's, linked to where it is entered).
	for _, c := range causes {
		if _, inNote := s.resultsMissingOf(vc, c, nil); c.wholeClose && !inNote && !slices.Contains(info, c.text) {
			info = append(info, c.text)
		}
	}
	// No actuals file, and the close took an amount of the period as
	// expected (none is expected at a first close whose every cohort
	// started fresh or was recognized with its premiums on its in-force
	// file): the note says so, linking to Actuals.
	if len(out.Missing) == 0 {
		if _, err := s.files().Stat(filepath.Join(cur.Dir, period.ActualsFile)); err != nil && slices.ContainsFunc(entries, func(e period.RequirementEntry) bool {
			return e.Category == "information" && d.expected.MatchString(e.Text)
		}) {
			out.Missing = append(out.Missing, resultsMissing{Text: d.noActuals, Href: "#/valuation/" + vc.name + "/" + d.actualsSection, Link: fmt.Sprintf(resultsLinkWords, d.actualsWord)})
		}
	}
	notice := ""
	if on, text := reportingNotice(vc.plan); on {
		notice = strings.ToLower(strings.TrimSpace(text))
	}
	// The close's words written in full, as the page's columns are (walk
	// 19): its lines on what is not calculated and its run's lines.
	for i := range out.Missing {
		out.Missing[i].Text = fullWords(out.Missing[i].Text)
	}
	for i := range info {
		info[i] = fullWords(info[i])
	}
	return thisRunOrder(resultsThisRunOf(out, info, notice), d, first), nil
}

// thisRunOrder orders a roll-forward's This run (walk 15): first, then the
// lines that ask for an input, then the others, each in the run's order;
// the lines the same at every close are moved beneath, folded.
func thisRunOrder(out *valuationResults, d *resultsRollForwardDecl, first []string) *valuationResults {
	action, other := slices.Clone(first), []string(nil)
	for _, line := range out.ThisRun {
		switch {
		case d.standing != nil && d.standing.MatchString(line):
			out.ThisRunStanding = append(out.ThisRunStanding, line)
		case d.action != nil && d.action.MatchString(line):
			action = append(action, line)
		default:
			other = append(other, line)
		}
	}
	out.ThisRun = append(action, other...)
	if len(out.ThisRunStanding) > 0 {
		out.ThisRunStandingHeading = d.standingWords
	}
	if len(out.ThisRun) > 0 || len(out.ThisRunStanding) > 0 {
		out.ThisRunHeading = resultsThisRun
	}
	return out
}
