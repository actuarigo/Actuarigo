package runner

// The statements workbook, financial_statements.xlsx: the folder's ALL
// statement (the company in the company and scenario folders, the line in a
// line folder) laid out as an insurer publishes its statements, on the rows
// declared in financials/layout.go: a statement of operations, a statement
// of financial position with the changes in capital and surplus, and notes.
// Periods are columns, calendar years; the balance sheet adds the valuation
// date. Cells hold the exact amounts (the number format scales the display
// to statement_units), subtotals and totals their formulas with the
// amounts cached. Written beside income_statement_annual.csv, wherever that
// is written. No timestamps, so the file is reproducible.

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/projection"
)

// statementWorkbook is the statements workbook's file name.
const statementWorkbook = "financial_statements.xlsx"

// workbookLabel says what a statements workbook presents, for its header
// and notes.
type workbookLabel struct {
	line        string // the line, in a line folder; "" for the company
	scenario    int    // the scenario shown, or 0 for none
	sensitivity string // the sensitivity, or "" in the base run
	version     string // the build's version; "" is "dev"
	// lines are the lines the folder's figures are of, with their product
	// and reserve method as the run log's statements header names them.
	lines []workbookLine
}

type workbookLine struct{ name, product, reserves string }

// workbookLines are the lines of a statements workbook.
func (sh shared) workbookLines(lines []projection.Line) []workbookLine {
	var out []workbookLine
	for _, l := range lines {
		out = append(out, workbookLine{l.Name, string(l.Product), sh.labelsFor(l.Name).reserve})
	}
	return out
}

// workbookLabelFor is the label of a workbook written by the run of sh:
// the company's (line "") or a line's, in scenario sc (0 for none).
func (sh shared) workbookLabelFor(o Options, line string, sc int, lines []projection.Line) workbookLabel {
	if !sh.settings.HasScenarios() {
		sc = 0
	}
	return workbookLabel{line: line, scenario: sc, sensitivity: sh.sensitivity, version: o.Version, lines: sh.workbookLines(lines)}
}

// writeStatementWorkbook writes dir/financial_statements.xlsx from the
// folder's ALL statement in sts.
func writeStatementWorkbook(dir string, sts []*financials.Statement, set projection.Settings, cfg *financials.Config, label workbookLabel) error {
	var s *financials.Statement
	for _, st := range sts {
		if st.Group == projection.TotalGroup {
			s = st
		}
	}
	if s == nil || s.Len() == 0 {
		return nil
	}
	wb := statementsWorkbook(s, set, cfg, label)
	f, err := createOutput(filepath.Join(dir, statementWorkbook))
	if err != nil {
		return err
	}
	if err := wb.Write(f); err != nil {
		f.Abort()
		return err
	}
	return f.Close()
}

// unitsOf are statement_units' number formats and header words.
func unitsOf(units string) (format, words string) {
	switch units {
	case financials.UnitsUnits:
		return xlsx.FormatUnits, ""
	case financials.UnitsMillions:
		return xlsx.FormatMillions, "(in millions)"
	}
	return xlsx.FormatThousands, "(in thousands)"
}

// statementsWorkbook lays the workbook out.
func statementsWorkbook(s *financials.Statement, set projection.Settings, cfg *financials.Config, label workbookLabel) *xlsx.Workbook {
	format, _ := unitsOf(cfg.StatementUnits)
	years := s.Annual()
	// Partial years (fewer than 12 months) are footnoted, numbered in order.
	marks := map[int]int{}
	var partial []financials.Year
	for _, y := range years {
		if y.Months < 12 {
			partial = append(partial, y)
			marks[y.Year] = len(partial)
		}
	}
	yearHeader := func(y financials.Year) string {
		if n, ok := marks[y.Year]; ok {
			return fmt.Sprintf("%d (%d)", y.Year, n)
		}
		return strconv.Itoa(y.Year)
	}
	var isCols, bsCols []financials.Column
	for _, y := range years {
		isCols = append(isCols, financials.Column{Year: y})
	}
	bsCols = append([]financials.Column{{Year: s.OpeningYear(), Opening: true}}, isCols...)

	notes := footnotes(s, cfg, partial, label.version)
	income := statementSheet("Income statement", "Projected Statement of Operations", s, set, cfg, label,
		financials.IncomeStatementRows(), isCols, notes, func(c financials.Column) string { return yearHeader(c.Year) },
		[]span{{"Years ended December 31", 0, len(isCols)}})
	valDate := set.ValuationDate.Format("January 2")
	balance := statementSheet("Balance sheet", "Projected Statement of Financial Position", s, set, cfg, label,
		financials.BalanceSheetRows(), bsCols, notes, func(c financials.Column) string {
			if c.Opening {
				return strconv.Itoa(set.ValuationDate.Year())
			}
			return yearHeader(c.Year)
		}, []span{{valDate, 0, 1}, {"December 31", 1, len(bsCols)}})
	return &xlsx.Workbook{AmountFormat: format, Sheets: []*xlsx.Sheet{income, balance, notesSheet(s, set, cfg, label, years)}}
}

// span is a spanning column header over the columns [from, to) of the
// periods.
type span struct {
	text     string
	from, to int
}

// headerRows are the header block's rows (company, title, basis, the
// italic line with its rule below) and a blank row.
func headerRows(title string, set projection.Settings, cfg *financials.Config, label workbookLabel, width int) [][]xlsx.Cell {
	merged := func(text string, style xlsx.StyleID) []xlsx.Cell {
		return []xlsx.Cell{{Text: text, Style: style, Merge: width - 1}}
	}
	var rows [][]xlsx.Cell
	if cfg.CompanyName != "" {
		// Excel has no small capitals: the name is set in capitals.
		rows = append(rows, merged(strings.ToUpper(cfg.CompanyName), xlsx.Company))
	}
	rows = append(rows, merged(title, xlsx.Title), merged("Net of reinsurance · statutory basis (simplified)", xlsx.Subtitle))
	parts := []string{"Valuation date " + set.ValuationDate.Format("January 2, 2006")}
	if label.scenario > 0 {
		parts = append(parts, fmt.Sprintf("Scenario %d", label.scenario))
	}
	if label.sensitivity != "" {
		parts = append(parts, "Sensitivity: "+label.sensitivity)
	}
	if label.line != "" {
		parts = append(parts, "Line: "+label.line)
	}
	if _, words := unitsOf(cfg.StatementUnits); words != "" {
		parts = append(parts, words)
	}
	return append(rows, merged(strings.Join(parts, " · "), xlsx.HeaderNote), nil)
}

// statementSheet is one statement: the header block, the column headers,
// the rows that are shown and the footnotes.
func statementSheet(name, title string, s *financials.Statement, set projection.Settings, cfg *financials.Config, label workbookLabel,
	rows []financials.Row, cols []financials.Column, notes [][]xlsx.Cell, head func(financials.Column) string, spans []span) *xlsx.Sheet {
	width := 1 + len(cols)
	sheet := &xlsx.Sheet{Name: name, ColWidths: []float64{58}}
	for range cols {
		sheet.ColWidths = append(sheet.ColWidths, 13)
	}
	sheet.Rows = headerRows(title, set, cfg, label, width)
	spanRow := make([]xlsx.Cell, width)
	for _, sp := range spans {
		spanRow[1+sp.from] = xlsx.Cell{Text: sp.text, Style: xlsx.ColumnSpan, Merge: sp.to - sp.from - 1}
	}
	yearRow := []xlsx.Cell{{}}
	for _, c := range cols {
		yearRow = append(yearRow, xlsx.Cell{Text: head(c), Style: xlsx.ColumnHeader})
	}
	sheet.Rows = append(sheet.Rows, spanRow, yearRow)
	top := len(sheet.Rows)
	sheet.FreezeRow, sheet.FreezeCol = top, 1
	sheet.Print = xlsx.PrintSetup{Landscape: true, FitHeight: 1, RepeatRows: top, RepeatCols: 1, Footer: "Page &P of &N"}

	lines := financials.Present(rows, s, cols)
	at := make([]int, len(lines)) // each line's sheet row
	memo := false
	for i, l := range lines {
		afterSpacer := i > 0 && lines[i-1].Kind == financials.Spacer
		switch {
		case l.Kind == financials.Heading && i > 0 && !afterSpacer, l.Kind == financials.Memo && !memo:
			sheet.Rows = append(sheet.Rows, nil)
		}
		memo = memo || l.Kind == financials.Memo
		at[i] = len(sheet.Rows)
		if l.Kind == financials.Spacer {
			sheet.Rows = append(sheet.Rows, nil)
			continue
		}
		labelStyle, amountStyle := lineStyles(l)
		row := []xlsx.Cell{{Text: l.Label, Style: labelStyle}}
		if l.Kind != financials.Heading {
			for c, x := range l.Amounts {
				if math.IsNaN(x) {
					row = append(row, xlsx.Cell{})
					continue
				}
				cell := xlsx.Cell{Number: x, IsNum: true, Style: amountStyle}
				if len(l.Terms) > 0 {
					cell.Formula = formula(l.Terms, at, xlsx.ColName(1+c))
				}
				row = append(row, cell)
			}
		}
		sheet.Rows = append(sheet.Rows, row)
	}
	sheet.Rows = append(sheet.Rows, nil)
	sheet.Rows = append(sheet.Rows, notes...)
	return sheet
}

// lineStyles are a shown row's label and amount styles.
func lineStyles(l financials.Line) (label, amount xlsx.StyleID) {
	indent := l.Indent > 0
	pick := func(plain, indented xlsx.StyleID) xlsx.StyleID {
		if indent {
			return indented
		}
		return plain
	}
	switch l.Kind {
	case financials.Heading:
		return xlsx.SectionHeading, xlsx.Default
	case financials.Subtotal:
		return pick(xlsx.SubtotalLabel, xlsx.SubtotalLabelIndent), xlsx.SubtotalAmount
	case financials.Total:
		return pick(xlsx.TotalLabel, xlsx.TotalLabelIndent), xlsx.TotalAmount
	case financials.Memo:
		return xlsx.MemoLabel, xlsx.MemoAmount
	}
	return pick(xlsx.ItemLabel, xlsx.ItemLabelIndent), xlsx.Amount
}

// formula is a total's formula in column col: its terms by sheet row,
// consecutive rows added as a SUM over their range, the rest one cell each
// with its sign ("SUM(B9:B12)+B14-B30").
func formula(terms []financials.Term, at []int, col string) string {
	type term struct {
		row  int
		sign float64
	}
	ts := make([]term, len(terms))
	for i, t := range terms {
		ts[i] = term{at[t.Line], t.Sign}
	}
	sort.SliceStable(ts, func(i, j int) bool { return ts[i].row < ts[j].row })
	var b strings.Builder
	for i := 0; i < len(ts); {
		j := i
		for ts[i].sign > 0 && j+1 < len(ts) && ts[j+1].sign > 0 && ts[j+1].row == ts[j].row+1 {
			j++
		}
		switch {
		case ts[i].sign < 0:
			b.WriteString("-")
		case b.Len() > 0:
			b.WriteString("+")
		}
		if j > i {
			fmt.Fprintf(&b, "SUM(%s%d:%s%d)", col, ts[i].row+1, col, ts[j].row+1)
		} else {
			fmt.Fprintf(&b, "%s%d", col, ts[i].row+1)
		}
		i = j + 1
	}
	return b.String()
}

var monthWords = []string{"", "One month", "Two months", "Three months", "Four months", "Five months", "Six months",
	"Seven months", "Eight months", "Nine months", "Ten months", "Eleven months"}

// footnotes are the statements' footnotes: one per partial year, the
// basis, the presentation and the provenance.
func footnotes(s *financials.Statement, cfg *financials.Config, partial []financials.Year, version string) [][]xlsx.Cell {
	note := func(text string, style xlsx.StyleID) []xlsx.Cell { return []xlsx.Cell{{Text: text, Style: style}} }
	var rows [][]xlsx.Cell
	for i, y := range partial {
		end := y.AsOf
		start := time.Date(end.Year(), end.Month(), 1, 0, 0, 0, 0, end.Location()).AddDate(0, 1-y.Months, 0)
		rows = append(rows, note(fmt.Sprintf("(%d) %s, %s to %s.", i+1, monthWords[y.Months], start.Format("January 2"), y.AsOf.Format("January 2, 2006")), xlsx.Footnote))
	}
	basis := fmt.Sprintf("Net investment income is earned at a fixed rate of %.2f%% a year on reserves carried at the start of the month and on the month's net cash flow from when it is paid.", cfg.NIER*100)
	if own := cfg.NIERByLine; len(own) > 0 {
		var parts []string
		for _, l := range slices.Sorted(maps.Keys(own)) {
			parts = append(parts, fmt.Sprintf("%s at %.2f%%", l, own[l]*100))
		}
		basis += " Lines earning their own rate: " + strings.Join(parts, ", ") + "; the company total earns the sum of its lines' income."
	}
	if cfg.InvestmentIncome == financials.IncomeAssetPortfolio {
		basis = "Net investment income is from the projected asset portfolio."
	}
	if version == "" {
		version = "dev"
	}
	return append(rows,
		note(basis+" Income taxes are not projected.", xlsx.Footnote),
		note("Lines that are nil in every period are omitted. Amounts are shown rounded; totals may not add due to rounding.", xlsx.Footnote),
		note("Projection output, not a valuation. Generated by Actuarigo "+version+".", xlsx.FootnoteItalic))
}

// notesSheet is the plain list of what the statements are of.
func notesSheet(s *financials.Statement, set projection.Settings, cfg *financials.Config, label workbookLabel, years []financials.Year) *xlsx.Sheet {
	sheet := &xlsx.Sheet{Name: "Notes", ColWidths: []float64{34, 100}, ShowGridLines: false}
	add := func(key, value string) {
		sheet.Rows = append(sheet.Rows, []xlsx.Cell{{Text: key, Style: xlsx.NoteKey}, {Text: value, Style: xlsx.NoteValue}})
	}
	add("Valuation date", set.ValuationDate.Format("January 2, 2006"))
	horizon := fmt.Sprintf("%d years (%d months)", set.HorizonYears, s.Len())
	if len(years) > 0 {
		horizon += fmt.Sprintf(", to %s", years[len(years)-1].AsOf.Format("January 2, 2006"))
	}
	add("Horizon", horizon)
	add("Time step", set.TimeStep)
	switch {
	case label.scenario > 0:
		add("Scenario", strconv.Itoa(label.scenario))
	case set.HasScenarios():
		add("Scenario", "none: the figures do not depend on the scenario")
	}
	if label.sensitivity != "" {
		add("Sensitivity", label.sensitivity)
	} else {
		add("Sensitivity", "none (base run)")
	}
	for i, l := range label.lines {
		key := ""
		if i == 0 {
			key = "Lines"
			if label.line != "" {
				key = "Line"
			}
		}
		add(key, fmt.Sprintf("%s: product %s; reserves %s", l.name, l.product, l.reserves))
	}
	add("Investment income", cfg.IncomeBasis())
	if tax := cfg.TaxBasis(); tax != "" {
		add("Income tax", tax)
	}
	surplus := strconv.FormatFloat(cfg.InitialSurplus, 'f', 2, 64)
	if label.line != "" {
		surplus = "0 in a line's statements (the initial surplus, " + surplus + ", is held at company level)"
	}
	add("Initial surplus", surplus)
	add("Policy loans", cfg.PolicyLoans)
	units := cfg.StatementUnits
	if units == "" {
		units = financials.UnitsThousands
	}
	add("Units", units+"; the cells hold exact amounts")
	add("Same figures, to six decimals", "income_statement_annual.csv, balance_sheet_annual.csv (and the monthly files)")
	sheet.Rows = append(sheet.Rows, nil, []xlsx.Cell{{Text: "Figures are the folder's ALL group; plan code groups are in the CSV files.", Style: xlsx.NoteValue}})
	return sheet
}
