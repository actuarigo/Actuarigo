package gui

// The results workbook's tabs (VX §3): each exhibit as the page lays it
// out (headings, total lines, quieter lines beneath), its amounts at full
// precision, a dash or the page's reason where there is no amount, the
// cell that sets its line's result shaded. A total, and every figure the
// page defines as a sum or difference of figures on the same tab, is a
// formula, written only where the figures it is made of come to the page's
// figure to the cent; elsewhere the figure itself, with a line saying by
// how much it is out (§4).

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// workbookAmountFormat shows an amount as the page writes it: thousands
// separated, two decimals.
const workbookAmountFormat = `#,##0.00;-#,##0.00;0.00`

// exhibitCellLimit is yamlx.MaxExhibitCells (a test lowers it).
var exhibitCellLimit = yamlx.MaxExhibitCells

// workbookCent is the most a formula's value may differ from the page's
// figure and still be written as the formula.
const workbookCent = 0.005

// The tabs' names.
const (
	workbookAmount  = "Amount"
	tabCover        = "Cover"
	tabTP           = "Technical provisions"
	tabSBA          = "SBA scenarios"
	tabChange       = "Analysis of change"
	tabReserve      = "Statutory reserve"
	tabGroups       = "VM-20 by group"
	tabTests        = "Exclusion tests"
	tabAlternative  = "Alternative strategy"
	tabVM20Block    = "VM-20 by block"
	tabPeriod       = "Result of the period"
	tabRollForward  = "Roll-forward"
	tabCohorts      = "Cohorts"
	tabNotes        = "Notes"
	tabReconcile    = "Disc - Reconciliation"
	discTabPrefix   = "Disc - "
	workbookHeadRow = 4 // the rows every tab starts with
)

// discTabs are the Disclosures tables' tabs by the page's table id.
var discTabs = map[string]string{"reconciliation": tabReconcile, "disclosure-0": "Disc - Revenue", "disclosure-1": "Disc - New contracts",
	"disclosure-2": "Disc - CSM recognition", "disclosure-3": "Disc - Risk adjustment"}

// workbook lays the close's exhibits out, the cover first.
func (d *workbookData) workbook() *xlsx.Workbook {
	var tabs []*wbSheet
	var over []string
	r := d.results
	if r != nil && r.Empty == "" {
		switch {
		case len(r.Lines) > 0 || len(r.Scenarios) > 0:
			tabs = append(tabs, d.tpTab())
			if len(r.Scenarios) > 0 {
				tabs = append(tabs, d.sbaTab())
			}
		case len(r.Tables) > 0:
			tabs = append(tabs, d.statementTabs()...)
			if t := d.vm20Tab(); t != nil {
				tabs = append(tabs, t)
			}
		case r.RollForward != nil:
			tabs = append(tabs, d.periodTab(), d.rollTab())
		}
	}
	if d.change != nil {
		tabs = append(tabs, d.changeTab())
	}
	if d.cohorts != nil && d.cohorts.Empty == "" {
		cells := 0
		for _, t := range tabs {
			cells += t.cells()
		}
		cohorts := d.cohortsTab()
		n := cohorts.cells()
		if cells+n > exhibitCellLimit {
			why := yamlx.OverLimit("its cells", cells+n, exhibitCellLimit, "the cohorts are on the Cohorts page and in the close's "+closePagesDecls[d.vc.regime].cohorts).Error()
			cohorts = d.newSheet(tabCohorts, tabCohorts)
			cohorts.text(fmt.Sprintf(workbookOverLimit, why), xlsx.Footnote)
			over = append(over, tabCohorts+": "+why)
		}
		tabs = append(tabs, cohorts)
	}
	if d.disc != nil && d.disc.Empty == "" {
		tabs = append(tabs, d.discTabs()...)
	}
	if n := d.notesTab(); n != nil {
		tabs = append(tabs, n)
	}
	wb := &xlsx.Workbook{AmountFormat: workbookAmountFormat}
	wb.Sheets = append(wb.Sheets, d.coverTab(tabs, over).x)
	for _, t := range tabs {
		wb.Sheets = append(wb.Sheets, t.x)
	}
	return wb
}

// wbSheet is a tab being written: its sheet, the next row.
type wbSheet struct {
	x *xlsx.Sheet
}

// newSheet is a tab with its first rows: the valuation and the tab's title,
// the basis and the close, the unvetted note, a blank row.
func (d *workbookData) newSheet(name, title string) *wbSheet {
	s := &wbSheet{x: &xlsx.Sheet{Name: name, ColWidths: []float64{56, 20, 20, 20, 20, 20, 20, 20, 20, 20},
		Print: xlsx.PrintSetup{Landscape: true, FitWidth: 1}}}
	s.text(d.vc.name+" · "+title, xlsx.SectionHeading)
	s.text(d.basis+" · close "+d.date, xlsx.ItemLabel)
	s.add(xlsx.Cell{Text: d.notice, Style: xlsx.FootnoteItalic}) // blank for a vetted basis: the rows stay where they are
	s.blank()
	return s
}

func (s *wbSheet) next() int { return len(s.x.Rows) }

func (s *wbSheet) add(cells ...xlsx.Cell) int {
	s.x.Rows = append(s.x.Rows, cells)
	return len(s.x.Rows) - 1
}

func (s *wbSheet) blank() { s.add() }

// text is a row of one text cell; none for a blank text.
func (s *wbSheet) text(t string, style xlsx.StyleID) {
	if strings.TrimSpace(t) != "" {
		s.add(xlsx.Cell{Text: t, Style: style})
	}
}

func (s *wbSheet) cells() int {
	n := 0
	for _, r := range s.x.Rows {
		n += len(r)
	}
	return n
}

// coverTab is the cover: what the workbook is of and its tabs.
func (d *workbookData) coverTab(tabs []*wbSheet, over []string) *wbSheet {
	s := &wbSheet{x: &xlsx.Sheet{Name: tabCover, ColWidths: []float64{24, 100}, Print: xlsx.PrintSetup{FitWidth: 1}}}
	s.text(workbookTitle, xlsx.Title)
	s.blank()
	kv := func(k, v string) {
		if v != "" {
			s.add(xlsx.Cell{Text: k, Style: xlsx.NoteKey}, xlsx.Cell{Text: v, Style: xlsx.NoteValue})
		}
	}
	kv("Valuation", d.vc.name)
	kv("Basis", d.basis)
	kv("Legal entities", strings.Join(d.entities, ", "))
	kv("Close", d.date)
	kv("Prior close", d.prior)
	kv("Status", d.status)
	kv("Ran with", d.engine)
	kv("Run started", d.started)
	kv("Note", d.notice)
	if r := d.results; r != nil {
		kv("Results", r.Empty)
		for i, m := range r.Missing {
			k := ""
			if i == 0 {
				k = "Not calculated"
			}
			s.add(xlsx.Cell{Text: k, Style: xlsx.NoteKey}, xlsx.Cell{Text: m.Text, Style: xlsx.NoteValue})
		}
	}
	for _, o := range over {
		kv("Over the limit", o)
	}
	s.blank()
	s.text("Tabs", xlsx.SectionHeading)
	for _, t := range tabs {
		s.add(xlsx.Cell{}, xlsx.Cell{Text: t.x.Name, Style: xlsx.NoteValue})
	}
	return s
}

// wbGrid is a table written on a tab: the sheet row of each of its lines,
// its columns, and the lines on figures that are out.
type wbGrid struct {
	s       *wbSheet
	lines   []resultsLine
	rows    []int
	columns []string
	outBy   []string
}

// table writes a table: its heading, its column headings (numeric says
// which hold amounts; nil: every column after the label's, and after a
// Method column) and its lines, each line's small print beneath it.
func (s *wbSheet) table(heading string, columns []string, numeric []bool, lines []resultsLine) *wbGrid {
	g := &wbGrid{s: s, lines: lines, columns: columns}
	s.text(heading, xlsx.SectionHeading)
	isNum := func(i int) bool {
		if numeric != nil {
			return i < len(numeric) && numeric[i]
		}
		return i > 0 && columns[i] != resultsMethod
	}
	if len(columns) > 0 {
		head := make([]xlsx.Cell, len(columns))
		for i, c := range columns {
			head[i] = xlsx.Cell{Text: c, Style: xlsx.SectionHeading}
			if isNum(i) {
				head[i].Style = xlsx.ColumnHeader
			}
		}
		s.add(head...)
	}
	for _, l := range lines {
		label, amount := xlsx.ItemLabel, xlsx.Amount
		switch l.Kind {
		case "entity":
			label = xlsx.SectionHeading
		case "total":
			label, amount = xlsx.TotalLabel, xlsx.TotalAmount
		case "quiet":
			label, amount = xlsx.MemoLabel, xlsx.MemoAmount
			if l.Sub {
				// An "of which" line: an item indented under the line it is
				// part of, label and amount alike plain (no indented italic
				// style exists).
				label, amount = xlsx.ItemLabelIndent, xlsx.Amount
			}
		}
		width := max(len(columns), len(l.Cells)+1)
		row := make([]xlsx.Cell, width)
		row[0] = xlsx.Cell{Text: l.Label, Style: label}
		off := width - len(l.Cells)
		if off >= 2 && l.Method != "" {
			row[1] = xlsx.Cell{Text: l.Method, Style: xlsx.ItemLabel}
		}
		for i, c := range l.Cells {
			row[off+i] = workbookCell(c, amount, isNum(off+i))
		}
		g.rows = append(g.rows, s.add(row...))
		s.text(l.Small, xlsx.MemoLabel)
	}
	return g
}

// workbookCell is a page's cell: its amount (an amount the page writes as
// money in the amount format, any other number as it is), else its words,
// right in a column of amounts; shaded where it sets its line's result.
func workbookCell(c resultsCell, amount xlsx.StyleID, numeric bool) xlsx.Cell {
	if c.Value != nil {
		st := amount
		if !moneyText.MatchString(c.Text) {
			st = xlsx.Default
		}
		if c.Sets {
			st = xlsx.ShadedAmount
		}
		return xlsx.Cell{Number: *c.Value, IsNum: true, Style: st}
	}
	if c.Text == "" {
		return xlsx.Cell{}
	}
	st := xlsx.RightText
	if !numeric {
		st = xlsx.ItemLabel
	}
	if c.Sets {
		st = xlsx.ShadedText
	}
	return xlsx.Cell{Text: c.Text, Style: st}
}

// moneyText is an amount as the pages write money: thousands separated,
// two decimals ("-68,999.35").
var moneyText = regexp.MustCompile(`^-?\d{1,3}(,\d{3})*\.\d{2}$`)

// cell is the line li's cell in column ci (nil when the row has none).
func (g *wbGrid) cell(li, ci int) *xlsx.Cell {
	row := g.s.x.Rows[g.rows[li]]
	if ci < 0 || ci >= len(row) {
		return nil
	}
	return &row[ci]
}

// value is the line li's amount in column ci, nil when it is not a number.
func (g *wbGrid) value(li, ci int) *float64 {
	if c := g.cell(li, ci); c != nil && c.IsNum {
		v := c.Number
		return &v
	}
	return nil
}

func (g *wbGrid) ref(li, ci int) string { return xlsx.Ref(g.rows[li], ci) }

// formula writes the line li's figure in column ci as expr where the
// figures it is made of come to it (got) to the cent; where they do not,
// the figure stays and the table says by how much it is out. A figure
// that is not a number, or a formula with none of its figures numbers
// (ok false), is left as it is.
func (g *wbGrid) formula(li, ci int, expr string, got float64, ok bool) {
	c := g.cell(li, ci)
	if c == nil || !c.IsNum || !ok {
		return
	}
	if math.Abs(got-c.Number) <= workbookCent {
		c.Formula = expr
		return
	}
	col := ""
	if ci < len(g.columns) {
		col = g.columns[ci]
	}
	g.outBy = append(g.outBy, fmt.Sprintf(workbookOutBy, g.lines[li].Label, col, reinsurance.FormatMoney(got), reinsurance.FormatMoney(c.Number), reinsurance.FormatMoney(c.Number-got)))
}

// sum writes the line li's figure in column ci as the sum of the lines lis.
func (g *wbGrid) sum(li, ci int, lis []int) {
	var refs []string
	got, any := 0.0, false
	for _, k := range lis {
		if v := g.value(k, ci); v != nil {
			got, any = got+*v, true
		}
		refs = append(refs, g.ref(k, ci))
	}
	if len(refs) == 0 || len(refs) > 200 {
		return
	}
	expr := "SUM(" + strings.Join(refs, ",") + ")"
	if contiguous(g.rows, lis) {
		expr = "SUM(" + refs[0] + ":" + refs[len(refs)-1] + ")"
	}
	g.formula(li, ci, expr, got, any)
}

// contiguous says whether the lines lis are on rows one after another.
func contiguous(rows []int, lis []int) bool {
	for i := 1; i < len(lis); i++ {
		if rows[lis[i]] != rows[lis[i-1]]+1 {
			return false
		}
	}
	return true
}

// across writes the line li's figure in column ci as the sum of its
// columns cis.
func (g *wbGrid) across(li, ci int, cis []int) {
	var refs []string
	got, any := 0.0, false
	for _, k := range cis {
		if v := g.value(li, k); v != nil {
			got, any = got+*v, true
		}
		refs = append(refs, g.ref(li, k))
	}
	if len(refs) > 0 {
		g.formula(li, ci, "SUM("+strings.Join(refs, ",")+")", got, any)
	}
}

// diff writes the figure at (li, ci) as the figure at a less the one at b
// (each a line and a column); both must be numbers.
func (g *wbGrid) diff(li, ci int, a, b [2]int) {
	va, vb := g.value(a[0], a[1]), g.value(b[0], b[1])
	if va == nil || vb == nil {
		return
	}
	g.formula(li, ci, g.ref(a[0], a[1])+"-"+g.ref(b[0], b[1]), *va-*vb, true)
}

// plus writes the figure at (li, ci) as the sum of the figures at a and b.
func (g *wbGrid) plus(li, ci int, a, b [2]int) {
	va, vb := g.value(a[0], a[1]), g.value(b[0], b[1])
	if va == nil || vb == nil {
		return
	}
	g.formula(li, ci, g.ref(a[0], a[1])+"+"+g.ref(b[0], b[1]), *va+*vb, true)
}

// amountCols are the table's columns from first on.
func (g *wbGrid) amountCols(first int) []int {
	var out []int
	for i := first; i < len(g.columns); i++ {
		out = append(out, i)
	}
	return out
}

// totalsOfBlocks writes each total line of kind "total" as the sum of the
// lines of kind "block" since the last line that is not one, in the
// columns cis.
func (g *wbGrid) totalsOfBlocks(cis []int) {
	var run []int
	for li, l := range g.lines {
		switch l.Kind {
		case "block":
			run = append(run, li)
		case "total":
			if len(run) > 0 {
				for _, ci := range cis {
					g.sum(li, ci, run)
				}
			}
			run = nil
		default:
			run = nil
		}
	}
}

// done writes the lines on figures that are out, then a blank row.
func (g *wbGrid) done() {
	for _, o := range g.outBy {
		g.s.text(o, xlsx.Footnote)
	}
	g.s.blank()
}

// tpTab is EBS's Technical provisions: by block, each line's last column
// the sum of its others, each entity's total the sum of its blocks.
func (d *workbookData) tpTab() *wbSheet {
	r := d.results
	s := d.newSheet(tabTP, r.Heading)
	g := s.table(r.Heading, r.Columns, nil, r.Lines)
	if n := len(r.Columns); n >= 4 {
		for li, l := range r.Lines {
			if l.Kind != "entity" {
				g.across(li, n-1, g.amountCols(2)[:n-3])
			}
		}
		g.totalsOfBlocks(g.amountCols(2))
	}
	g.done()
	return s
}

// sbaTab is EBS's Scenario-based approach: each block's scenarios, the
// binding one shaded and marked.
func (d *workbookData) sbaTab() *wbSheet {
	r := d.results
	s := d.newSheet(tabSBA, r.ScenarioHeading)
	cols := append(slices.Clone(r.ScenarioColumns), "")
	for _, sc := range r.Scenarios {
		var lines []resultsLine
		for _, x := range sc.Rows {
			c := resultsCell{Value: x.Value, Text: x.Text, Sets: x.Binding}
			mark := resultsCell{}
			if x.Binding {
				mark = resultsCell{Text: r.Binding}
			}
			lines = append(lines, resultsLine{Kind: "block", Label: x.Name, Cells: []resultsCell{c, mark}})
		}
		g := s.table(sc.Heading, cols, []bool{false, true, false}, lines)
		s.text(sc.Line, xlsx.Footnote)
		s.text(sc.Holdings, xlsx.Footnote)
		g.done()
	}
	return s
}

// statementTabs are US statutory's tables, a tab for each kind (the
// statutory reserve, VM-20 by group, the exclusion tests) with each
// entity's table on it, and the line on the alternative strategy.
func (d *workbookData) statementTabs() []*wbSheet {
	r := d.results
	byID := map[string]*wbSheet{}
	var out []*wbSheet
	names := map[string]string{"reserve": tabReserve, "groups": tabGroups, "tests": tabTests}
	for _, t := range r.Tables {
		s := byID[t.ID]
		if s == nil {
			name := names[t.ID]
			if name == "" {
				name = sheetName(t.Heading)
			}
			s = d.newSheet(name, t.Heading)
			byID[t.ID] = s
			out = append(out, s)
		}
		g := s.table(t.Heading, t.Columns, t.Numeric, t.Lines)
		switch t.ID {
		case "reserve":
			reserveFormulas(g)
		case "groups":
			g.totalsOfBlocks(g.amountCols(1))
		}
		s.text(t.Line, xlsx.Footnote)
		g.done()
	}
	if r.Alternative != "" {
		s := d.newSheet(tabAlternative, r.AlternativeHeading)
		s.text(r.AlternativeHeading, xlsx.SectionHeading)
		s.text(r.Alternative, xlsx.ItemLabel)
		out = append(out, s)
	}
	return out
}

// reserveFormulas: the statutory reserve the sum of the legacy and VM-20
// reserves on each line, the entity's total the sum of its blocks, the
// credit for reinsurance the reserve before less after.
func reserveFormulas(g *wbGrid) {
	n := len(g.columns)
	if n < 3 {
		return
	}
	total := -1
	for li, l := range g.lines {
		if l.Kind != "entity" {
			g.across(li, n-1, g.amountCols(1)[:n-2])
		}
		if l.Kind == "total" {
			total = li
		}
	}
	g.totalsOfBlocks(g.amountCols(1))
	credit, before := -1, -1
	for li, l := range g.lines {
		if l.Kind == "quiet" && l.Name == "credit" {
			credit = li
		}
		if l.Kind == "quiet" && l.Name == "before" {
			before = li
		}
	}
	if total >= 0 && credit >= 0 && before >= 0 {
		for _, ci := range g.amountCols(1) {
			g.diff(credit, ci, [2]int{before, ci}, [2]int{total, ci})
		}
	}
}

// vm20Tab is the VM-20 reserves by block and group (an extra, VX D10):
// the close's reserves by policy summed, one line per block and group,
// with the total.
func (d *workbookData) vm20Tab() *wbSheet {
	t := d.vm20
	if len(t.rows) == 0 {
		return nil
	}
	cols := []struct{ col, label string }{{"minimum_npr", "Net premium reserve"}, {"allocated_excess", "Allocated excess"}, {"reserve", "VM-20 reserve"},
		{"npr_pre_reinsurance", "Net premium reserve before reinsurance"}, {"allocated_excess_pre_reinsurance", "Allocated excess before reinsurance"},
		{"reserve_pre_reinsurance", "VM-20 reserve before reinsurance"}}
	type key struct{ block, group string }
	var keys []key
	sums := map[key][]float64{}
	for _, row := range t.rows {
		k := key{t.get(row, "block"), t.get(row, "group")}
		if _, ok := sums[k]; !ok {
			keys = append(keys, k)
			sums[k] = make([]float64, len(cols))
		}
		for i, c := range cols {
			if v := cellValue(t.get(row, c.col)); v != nil {
				sums[k][i] += *v
			}
		}
	}
	slices.SortStableFunc(keys, func(a, b key) int { return strings.Compare(a.block+"\x00"+a.group, b.block+"\x00"+b.group) })
	head := []string{"Block · group"}
	for _, c := range cols {
		head = append(head, c.label)
	}
	var lines []resultsLine
	for _, k := range keys {
		l := resultsLine{Kind: "block", Label: k.block + " · " + k.group}
		for i := range cols {
			v := sums[k][i]
			l.Cells = append(l.Cells, resultsAmount(&v))
		}
		lines = append(lines, l)
	}
	total := resultsLine{Kind: "total", Label: resultsTotal}
	for i := range cols {
		v := 0.0
		for _, k := range keys {
			v += sums[k][i]
		}
		total.Cells = append(total.Cells, resultsAmount(&v))
	}
	lines = append(lines, total)
	heading := fmt.Sprintf(workbookVM20Head, valuationResultsDecls[d.vc.regime].statement.groups.file)
	s := d.newSheet(tabVM20Block, heading)
	g := s.table(heading, head, nil, lines)
	g.totalsOfBlocks(g.amountCols(1))
	g.done()
	return s
}

// changeTab is the Analysis of change: each entry's steps (the entity's
// total, then each block), each amount after a step the one before plus
// the step's change, the whole change the closing less the opening.
func (d *workbookData) changeTab() *wbSheet {
	c := d.change
	s := d.newSheet(tabChange, tabChange)
	if c.Empty != "" {
		s.text(c.Empty, xlsx.ItemLabel)
		return s
	}
	labels := map[string]string{}
	for _, ch := range c.Choices {
		labels[ch.Value] = ch.Label
	}
	for _, v := range c.Views {
		heading := c.Heading
		if l := labels[v.Key]; l != "" {
			heading = l + " · " + c.Heading
		}
		g := s.table(heading, c.Columns, nil, v.Lines)
		if n := len(v.Lines); n >= 2 && len(c.Columns) >= 3 {
			for li := 1; li < n-1; li++ {
				g.plus(li, 2, [2]int{li - 1, 2}, [2]int{li, 1})
			}
			last := n - 1
			if v.Lines[last].Kind == "total" {
				g.formula(last, 2, g.ref(last-1, 2), valueOr(g.value(last-1, 2)), g.value(last-1, 2) != nil)
				g.diff(last, 1, [2]int{last, 2}, [2]int{0, 2})
			}
		}
		for _, b := range v.Bindings {
			s.text(b, xlsx.Footnote)
		}
		s.text(v.Foot, xlsx.Footnote)
		g.done()
	}
	return s
}

func valueOr(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// periodTab is IFRS 17's result of the period for each entry of the For
// chooser: the insurance service result the revenue less the expenses.
func (d *workbookData) periodTab() *wbSheet {
	first := d.results.RollForward
	s := d.newSheet(tabPeriod, first.PeriodHead)
	d2 := ifrs17RollForward
	for _, v := range d.views {
		g := s.table(v.label+" · "+v.rf.PeriodHead, []string{"", workbookAmount}, []bool{false, true}, v.rf.Period)
		idx := func(label string) int {
			return slices.IndexFunc(v.rf.Period, func(l resultsLine) bool { return l.Label == label })
		}
		rev, exp, res := idx(d2.issuedLines[0].label), idx(d2.issuedLines[1].label), idx(d2.issuedLines[2].label)
		if rev >= 0 && exp >= 0 && res >= 0 {
			g.diff(res, 1, [2]int{rev, 1}, [2]int{exp, 1})
		}
		s.text(v.rf.PeriodLine, xlsx.Footnote)
		g.done()
	}
	s.text(roundedLine, xlsx.Footnote)
	return s
}

// rollTab is IFRS 17's roll-forward for each entry of the For chooser:
// each step's total the sum of its components, the closing the sum of the
// lines above it.
func (d *workbookData) rollTab() *wbSheet {
	s := d.newSheet(tabRollForward, d.results.RollForward.Heading)
	for _, v := range d.views {
		rf := v.rf
		if rf.Empty != "" || len(rf.Lines) == 0 {
			s.text(v.label+" · "+rf.Heading, xlsx.SectionHeading)
			s.text(rf.Empty, xlsx.ItemLabel)
			s.blank()
			continue
		}
		g := s.table(v.label+" · "+rf.Heading, rf.Columns, nil, rf.Lines)
		rollFormulas(g)
		g.done()
	}
	s.text(roundedLine, xlsx.Footnote)
	return s
}

// rollFormulas: a table of steps whose last column is the Total of the
// others and whose last line (a total) closes the lines above it (a quiet
// line, such as an "of which" line that says what part of the line above
// it is, left out).
func rollFormulas(g *wbGrid) {
	n := len(g.columns)
	if n < 3 {
		return
	}
	if g.columns[n-1] == resultsTotal {
		for li := range g.lines {
			g.across(li, n-1, g.amountCols(1)[:n-2])
		}
	}
	last := len(g.lines) - 1
	if last > 0 && g.lines[last].Kind == "total" {
		var above []int
		for i := range last {
			if g.lines[i].Kind != "quiet" {
				above = append(above, i)
			}
		}
		for _, ci := range g.amountCols(1) {
			g.sum(last, ci, above)
		}
	}
}

// cohortsTab is IFRS 17's Cohorts: one row per cohort (filter buttons on
// the table), each block's and the entity's totals, then reinsurance held,
// then every amount the close's cohorts file holds (an extra, VX D10).
func (d *workbookData) cohortsTab() *wbSheet {
	c := d.cohorts
	s := d.newSheet(tabCohorts, tabCohorts)
	for i, t := range []*cohortsTable{c.Table, c.Held} {
		if t == nil {
			continue
		}
		lines := make([]resultsLine, len(t.Lines))
		for k, l := range t.Lines {
			lines[k] = l.resultsLine
		}
		top := s.next() + 1
		g := s.table(t.Heading, t.Columns, t.Numeric, lines)
		if i == 0 && len(g.rows) > 0 {
			s.x.AutoFilter = xlsx.Ref(top, 0) + ":" + xlsx.Ref(g.rows[len(g.rows)-1], len(t.Columns)-1)
			s.x.FreezeRow = top + 1
		}
		cohortFormulas(g, t.Columns)
		g.done()
	}
	if f := c.Foot; f != nil && f.Term != "" {
		s.text(f.Term+" "+f.Words, xlsx.Footnote)
	}
	s.text(roundedLine, xlsx.Footnote)
	if t := d.cohortCSV; len(t.rows) > 0 {
		cols := make([]string, len(t.cols))
		for name, i := range t.cols {
			if i < len(cols) {
				cols[i] = name
			}
		}
		s.blank()
		s.text(fmt.Sprintf(workbookCohortsCSV, closePagesDecls[d.vc.regime].cohorts), xlsx.SectionHeading)
		head := make([]xlsx.Cell, len(cols))
		for i, name := range cols {
			head[i] = xlsx.Cell{Text: name, Style: xlsx.SectionHeading}
		}
		s.add(head...)
		for _, row := range t.rows {
			cells := make([]xlsx.Cell, len(row))
			for i, v := range row {
				if x, err := yamlx.ParseFinite(strings.TrimSpace(v)); err == nil && strings.TrimSpace(v) != "" && !looksLikeYear(cols, i) {
					cells[i] = xlsx.Cell{Number: x, IsNum: true}
				} else {
					cells[i] = xlsx.Cell{Text: v, Style: xlsx.ItemLabel}
				}
			}
			s.add(cells...)
		}
	}
	return s
}

// looksLikeYear says whether column i of a cohorts file is a word column
// written as digits (its issue year).
func looksLikeYear(cols []string, i int) bool {
	return i < len(cols) && cols[i] == closePagesDecls["ifrs17"].year
}

// cohortFormulas: each cohort's liability for remaining coverage the sum
// of its present value, risk adjustment and CSM; each block's total the
// sum of its cohorts; the entity's the sum of its blocks' totals.
func cohortFormulas(g *wbGrid, columns []string) {
	pv := slices.Index(columns, cohortsColumns[0])
	if pv < 0 || pv+4 >= len(columns) {
		return
	}
	for li := range g.lines {
		g.across(li, pv+4, []int{pv, pv + 1, pv + 2})
	}
	var cohorts, blocks []int
	for li, l := range g.lines {
		switch {
		case l.Kind == "block":
			cohorts = append(cohorts, li)
		case l.Kind == "total" && strings.HasPrefix(l.Name, "block:"):
			for ci := pv; ci < len(columns); ci++ {
				g.sum(li, ci, cohorts)
			}
			blocks, cohorts = append(blocks, li), nil
		case l.Kind == "total":
			parts := blocks
			if len(parts) == 0 {
				parts = cohorts
			}
			for ci := pv; ci < len(columns); ci++ {
				g.sum(li, ci, parts)
			}
			blocks, cohorts = nil, nil
		}
	}
}

// discTabs are IFRS 17's Disclosures: a tab for each table, with each
// entry of the For chooser's table on it.
func (d *workbookData) discTabs() []*wbSheet {
	disc := d.disc
	labels := map[string]string{}
	entity, held := "", ""
	for _, ch := range disc.Choices {
		switch {
		case ch.Heading:
			held = ch.Label
		case ch.Value == "":
		case !ch.Indent:
			entity, held = ch.Label, ""
			labels[ch.Value] = ch.Label
		case held != "":
			labels[ch.Value] = entity + " · " + held + " · " + ch.Label
		default:
			labels[ch.Value] = entity + " · " + ch.Label
		}
	}
	decl := closePagesDecls[d.vc.regime]
	ids := []string{"reconciliation"}
	for i := range decl.sections {
		ids = append(ids, "disclosure-"+strconv.Itoa(i))
	}
	var out []*wbSheet
	for i, id := range ids {
		name := discTabs[id]
		if name == "" {
			continue
		}
		s := d.newSheet(name, strings.TrimPrefix(name, discTabPrefix))
		amounts := false // a table of amounts on the tab: its rounded line
		for _, v := range disc.Views {
			label := labels[v.Key]
			k := slices.IndexFunc(v.Tables, func(t resultsTable) bool { return t.ID == id })
			if k < 0 {
				s.text(label, xlsx.SectionHeading)
				s.text(firstNonEmpty(v.Empty, workbookNotDrawn), xlsx.ItemLabel)
				s.blank()
				continue
			}
			t := v.Tables[k]
			amounts = amounts || slices.Contains(t.Numeric, true)
			g := s.table(label+" · "+t.Heading, t.Columns, t.Numeric, t.Lines)
			switch {
			case id == "reconciliation":
				rollFormulas(g)
			case i > 0 && decl.sections[i-1].total != "" && !strings.Contains(v.Key, "treaty="):
				// A treaty's total is the page's own (its premiums are
				// netted, not added): written as the figure.
				g.totalsOfBlocks(g.amountCols(1))
			}
			s.text(t.Line, xlsx.Footnote)
			g.done()
		}
		if amounts {
			s.text(roundedLine, xlsx.Footnote)
		}
		out = append(out, s)
	}
	return out
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// notesTab is every line the close's run left that the pages show (an
// extra, VX D10): what is not calculated and why, and the run's other
// lines; none when there are none.
func (d *workbookData) notesTab() *wbSheet {
	r := d.results
	if r == nil {
		return nil
	}
	var missing []string
	for _, m := range r.Missing {
		missing = append(missing, m.Text)
	}
	if len(missing) == 0 && len(r.ThisRun) == 0 && len(r.ThisRunStanding) == 0 {
		return nil
	}
	s := d.newSheet(tabNotes, tabNotes)
	if len(missing) > 0 {
		s.text("Not calculated", xlsx.SectionHeading)
		for _, m := range missing {
			s.text(m, xlsx.ItemLabel)
		}
		s.blank()
	}
	if len(r.ThisRun) > 0 {
		s.text(firstNonEmpty(r.ThisRunHeading, resultsThisRun), xlsx.SectionHeading)
		for _, line := range r.ThisRun {
			s.text(line, xlsx.ItemLabel)
		}
	}
	// The lines the same at every close, beneath under their words, as
	// the page folds them.
	if len(r.ThisRunStanding) > 0 {
		if len(r.ThisRun) == 0 {
			s.text(firstNonEmpty(r.ThisRunHeading, resultsThisRun), xlsx.SectionHeading)
		}
		s.text(r.ThisRunStandingHeading, xlsx.ItemLabel)
		for _, line := range r.ThisRunStanding {
			s.text(line, xlsx.ItemLabel)
		}
	}
	return s
}

// sheetName is a heading cut to a sheet name (31 characters, none of
// []:*?/\).
func sheetName(heading string) string {
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return '-'
		}
		return r
	}, heading)
	if r := []rune(name); len(r) > 31 {
		name = string(r[:31])
	}
	return name
}
