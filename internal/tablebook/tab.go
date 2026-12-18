package tablebook

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Marker is A1's text on a table tab (D8): a tab without it is not a
// table.
const Marker = "Actuarigo table"

// Labels are the settings rows' labels, rows 2 to 12 in column A, in order.
var Labels = [11]string{"Name", "Kind", "For", "Source", "Table date", "Prescribed", "Units", "Between rows", "Past last row", "Past last column", "Notes"}

// The anchor's rows (0-based).
const (
	settingsRow = 1  // row 2
	headerRow   = 13 // row 14
	dataRow     = 14 // row 15
)

// Corner separates the two indexes' words in the grid's corner cell.
const Corner = ` \ `

// gridValue is the value column a grid's cells hold: the standard tables'
// (TB5) rate. A table whose value column has another name is written as
// its columns, so that nothing about it is lost.
const gridValue = "rate"

// maxCellText bounds a cell's text: Excel holds at most 32,767 characters.
const maxCellText = 32767

// settingValues are the settings rows' values, in Labels' order, as a tab
// shows them.
func settingValues(t *Table) [11]string {
	m := t.Metadata
	prescribed := ""
	if m.Prescribed {
		prescribed = "yes"
	}
	return [11]string{m.Name, m.Kind, m.For, m.Source, m.TableDate, prescribed, m.Units, m.Between, m.PastLastRow,
		strings.ReplaceAll(m.PastLastColumn, "_", " "), strings.Join(t.Notes, "\n")}
}

// grid is a table's D3 layout, when it has one: the key columns, the two
// indexes, the second index's values in ascending order, and one row per
// distinct key values and first index, in the order they first appear.
type grid struct {
	keys   int // the key columns, before the first index
	across []float64
	rows   []gridRow
}

type gridRow struct {
	lead  []string           // the keys' and the first index's text
	cells map[float64]string // by the second index's value
}

// gridOf is the table's grid, or nil when its columns are written as they
// are: the last two columns before a rate are indexes (assumptions.
// IsTableIndex), every index and rate is a number, and no two rows are
// the same cell of the grid.
func gridOf(t *Table) *grid {
	n := len(t.Header)
	if n < 3 || strings.ToLower(strings.TrimSpace(t.Header[n-1])) != gridValue ||
		!assumptions.IsTableIndex(t.Header[n-3]) || !assumptions.IsTableIndex(t.Header[n-2]) || len(t.Rows) == 0 {
		return nil
	}
	g := &grid{keys: n - 3}
	at := map[string]int{}
	seen := map[float64]bool{}
	for _, r := range t.Rows {
		if len(r) != n {
			return nil
		}
		if _, ok := asValue(r[n-3]); !ok {
			return nil
		}
		x, ok := asValue(r[n-2])
		if !ok {
			return nil
		}
		if _, ok := asValue(r[n-1]); !ok {
			return nil
		}
		lead := r[:n-2]
		k := strings.Join(lead, "\x00")
		i, ok := at[k]
		if !ok {
			i = len(g.rows)
			at[k] = i
			g.rows = append(g.rows, gridRow{lead: lead, cells: map[float64]string{}})
		}
		if _, dup := g.rows[i].cells[x]; dup {
			return nil
		}
		g.rows[i].cells[x] = r[n-1]
		if !seen[x] {
			seen[x] = true
			g.across = append(g.across, x)
		}
	}
	slices.Sort(g.across)
	return g
}

// cell is a table cell as a tab holds it: a number when its text is one,
// else text; a blank is no cell.
func cell(s string, style xlsx.StyleID) xlsx.Cell {
	if x, ok := asNumber(s); ok {
		return xlsx.Cell{Number: x, IsNum: true, Style: style}
	}
	return xlsx.Cell{Text: s, Style: style}
}

// valueCell is an index's or a rate's cell: a number whenever the engine
// reads its text as one (a policy year written 01 is the number 1), else
// text.
func valueCell(s string) xlsx.Cell {
	if x, ok := asValue(s); ok {
		return xlsx.Cell{Number: x, IsNum: true, Style: xlsx.Default}
	}
	return xlsx.Cell{Text: s, Style: xlsx.Default}
}

// isValueColumn says whether a CSV column holds numbers by its role: an
// index (assumptions.IsTableIndex) or the rate (gridValue).
func isValueColumn(name string) bool {
	return assumptions.IsTableIndex(name) || strings.EqualFold(strings.TrimSpace(name), gridValue)
}

// WriteTab is the table as a workbook tab named sheet (D3, the mockup).
// A cell is typed by its column's role: an index or the rate is a number,
// a policy key column (TextKeyColumns: plan_code) keeps its text as it is
// (2.0 stays 2.0), and any other column is a number when its text is one.
func WriteTab(t *Table, sheet string) (*xlsx.Sheet, error) {
	return writeTab(t, sheet, TextKeyColumns(t.Header))
}

// writeTab is the tab with textColumns kept as text; nil gives the
// workbook-rows fingerprint's typing (RowsSHA256), in which a key column's
// text that reads as a number is a number.
func writeTab(t *Table, sheet string, textColumns []bool) (*xlsx.Sheet, error) {
	columnCell := func(i int, v string) xlsx.Cell {
		switch {
		case len(textColumns) != 0 && textColumns[i]:
			return xlsx.Cell{Text: v, Style: xlsx.Default}
		case isValueColumn(t.Header[i]):
			return valueCell(v)
		}
		return cell(v, xlsx.Default)
	}
	s := &xlsx.Sheet{Name: sheet, FreezeRow: dataRow, ShowGridLines: true}
	rows := make([][]xlsx.Cell, headerRow)
	rows[0] = []xlsx.Cell{{Text: Marker, Style: xlsx.SectionHeading}}
	for i, v := range settingValues(t) {
		rows[settingsRow+i] = []xlsx.Cell{{Text: Labels[i], Style: xlsx.MemoLabel}, {Text: v, Style: xlsx.ItemLabel}}
	}
	var header []xlsx.Cell
	words := func(c string) xlsx.Cell { return xlsx.Cell{Text: ColumnWord(c), Style: xlsx.NoteKey} }
	if g := gridOf(t); g != nil {
		n := len(t.Header)
		for _, c := range t.Header[:g.keys] {
			header = append(header, words(c))
		}
		header = append(header, xlsx.Cell{Text: ColumnWord(t.Header[n-3]) + Corner + ColumnWord(t.Header[n-2]), Style: xlsx.NoteKey})
		for _, x := range g.across {
			header = append(header, xlsx.Cell{Number: x, IsNum: true, Style: xlsx.ColumnHeader})
		}
		rows = append(rows, header)
		for _, r := range g.rows {
			var row []xlsx.Cell
			for i, v := range r.lead {
				row = append(row, columnCell(i, v))
			}
			for _, x := range g.across {
				if v, ok := r.cells[x]; ok {
					row = append(row, valueCell(v))
				} else {
					row = append(row, xlsx.Cell{})
				}
			}
			rows = append(rows, row)
		}
		s.FreezeCol = g.keys + 1
	} else {
		for _, c := range t.Header {
			header = append(header, words(c))
		}
		rows = append(rows, header)
		for _, r := range t.Rows {
			row := make([]xlsx.Cell, len(r))
			for i, v := range r {
				row[i] = columnCell(i, v)
			}
			rows = append(rows, row)
		}
		s.FreezeCol = leadingColumns(t)
	}
	for r, row := range rows {
		for c, x := range row {
			if utf8.RuneCountInString(x.Text) > maxCellText {
				return nil, fmt.Errorf("cell %s holds more than %d characters, more than Excel holds in a cell", xlsx.Ref(r, c), maxCellText)
			}
		}
	}
	s.Rows = rows
	s.ColWidths = widths(header)
	return s, nil
}

// leadingColumns are a table written as its columns' leading columns, for
// the frozen pane: through its last index column, or else the columns from
// the left that hold any text (a key), up to the first that holds only
// numbers.
func leadingColumns(t *Table) int {
	last := -1
	for i, c := range t.Header {
		if assumptions.IsTableIndex(c) {
			last = i
		}
	}
	if last >= 0 {
		return min(last+1, len(t.Header)-1)
	}
	n := 0
	for ; n < len(t.Header)-1; n++ {
		text := false
		for _, r := range t.Rows {
			if n < len(r) && strings.TrimSpace(r[n]) != "" {
				if _, num := asNumber(r[n]); !num {
					text = true
					break
				}
			}
		}
		if !text {
			break
		}
	}
	return n
}

// widths fit the columns to their header words; column A also fits the
// settings' labels.
func widths(header []xlsx.Cell) []float64 {
	labels := 0
	for _, l := range Labels {
		labels = max(labels, len(l))
	}
	out := make([]float64, max(len(header), 2))
	for i := range out {
		w := 0
		if i < len(header) {
			w = utf8.RuneCountInString(header[i].Text)
			if header[i].IsNum {
				w = len(xlsx.Number(header[i].Number))
			}
		}
		if i == 0 {
			w = max(w, labels)
		}
		out[i] = float64(max(w, 8) + 2)
	}
	return out
}

// ErrNotTableTab is the reason a tab with no marker in A1 is not a table
// (D8).
var ErrNotTableTab = errors.New("not a table tab (A1 does not hold \"" + Marker + "\")")

// CellError is a table tab refused at one of its cells.
type CellError struct {
	Cell string // its A1 reference
	Why  string
}

func (e *CellError) Error() string { return "cell " + e.Cell + ": " + e.Why }

func refuse(row, col int, format string, a ...any) error {
	return &CellError{Cell: xlsx.Ref(row, col), Why: fmt.Sprintf(format, a...)}
}

// tabReader reads one tab's cells.
type tabReader struct{ s *xlsx.BookSheet }

// text is a cell's text: a number in its shortest decimal form, a date as
// YYYY-MM-DD, TRUE or FALSE; an error value or a formula with no saved
// value refuses the tab. A formula's "" is blank.
func (r tabReader) text(row, col int) (string, error) {
	v, ok := r.s.At(row, col)
	if !ok {
		return "", nil
	}
	switch v.Kind {
	case xlsx.KindError:
		return "", refuse(row, col, "holds the error %s", v.Text)
	case xlsx.KindNoValue:
		return "", refuse(row, col, "holds a formula with no saved value (open and save the workbook in Excel so its formulas are calculated)")
	case xlsx.KindNumber:
		return numberText(v.Number), nil
	case xlsx.KindDate:
		if v.Date.Hour() == 0 && v.Date.Minute() == 0 && v.Date.Second() == 0 {
			return v.Date.Format(yamlx.DateLayout), nil
		}
		return v.String(), nil
	}
	return v.String(), nil
}

// number is a cell that must be a number or blank (an index, a rate).
func (r tabReader) number(row, col int, what string) (string, error) {
	v, ok := r.s.At(row, col)
	if ok && v.Kind == xlsx.KindText && strings.TrimSpace(v.Text) != "" {
		if x, num := asValue(v.Text); num {
			return numberText(x), nil // a number stored as text (01 as 1)
		}
		return "", refuse(row, col, "holds the text %q where %s is a number", v.Text, what)
	}
	if ok && (v.Kind == xlsx.KindBool || v.Kind == xlsx.KindDate) {
		return "", refuse(row, col, "holds %s where %s is a number", v.String(), what)
	}
	return r.text(row, col)
}

// lastCol is the last column with a cell in row, -1 for none.
func (r tabReader) lastCol(row int) int {
	last := -1
	for _, c := range r.s.Cells {
		if c.Row == row && c.Col > last {
			if t, err := r.text(c.Row, c.Col); err != nil || t != "" {
				last = c.Col
			}
		}
	}
	return last
}

// ReadTab reads a table tab back as a table: ErrNotTableTab when A1 holds
// no marker, a *CellError when a cell refuses it.
func ReadTab(s *xlsx.BookSheet) (*Table, error) {
	r := tabReader{s}
	a1, err := r.text(0, 0)
	if err != nil || !strings.EqualFold(strings.TrimSpace(a1), Marker) {
		return nil, ErrNotTableTab
	}
	t := &Table{}
	for i, label := range Labels {
		row := settingsRow + i
		got, err := r.text(row, 0)
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(strings.TrimSpace(got), label) {
			if strings.TrimSpace(got) == "" {
				return nil, refuse(row, 0, "is blank where the row's label %q belongs (rows 2 to 12 are the eleven settings, in order)", label)
			}
			return nil, refuse(row, 0, "reads %q where the row's label %q belongs (rows 2 to 12 are the eleven settings, in order)", got, label)
		}
		value, err := r.text(row, 1)
		if err != nil {
			return nil, err
		}
		value = strings.TrimSpace(value)
		switch label {
		case "Notes":
			if value != "" {
				t.Notes = strings.Split(strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n"), "\n")
			}
			continue
		case "Past last column":
			value = strings.Join(strings.Fields(value), "_")
		case "Name", "For", "Source":
			if strings.ContainsAny(value, "\r\n") {
				return nil, refuse(row, 1, "holds more than one line; the %s fits on one", strings.ToLower(label))
			}
		}
		if err := t.Metadata.Set(label, value); err != nil {
			return nil, refuse(row, 1, "%v", err)
		}
	}
	width := r.lastCol(headerRow)
	if width < 0 {
		return nil, refuse(headerRow, 0, "is blank where the table's header row begins (row 14)")
	}
	words := make([]string, width+1)
	corner := -1
	for c := range words {
		w, err := r.text(headerRow, c)
		if err != nil {
			return nil, err
		}
		words[c] = w
		if corner < 0 && strings.Contains(w, Corner) {
			corner = c
		}
	}
	// The data rows that hold a cell, in order: the rows read, so that the
	// work is the cells held, not the rectangle they span.
	held := map[int]bool{}
	for _, c := range s.Cells {
		if c.Row >= dataRow {
			if t, err := r.text(c.Row, c.Col); err != nil || t != "" {
				held[c.Row] = true
				if c.Col > width {
					if err != nil {
						return nil, err
					}
					return nil, refuse(c.Row, c.Col, "is right of the table's last column (row 14's header ends at %s)", xlsx.Ref(headerRow, width))
				}
			}
		}
	}
	if n := len(held) * (width + 1); n > yamlx.MaxSheetCells {
		return nil, yamlx.OverLimit("the table's cells ("+strconv.Itoa(len(held))+" rows by "+strconv.Itoa(width+1)+" columns)", n, yamlx.MaxSheetCells, "split the table")
	}
	rows := slices.Sorted(maps.Keys(held))
	if corner >= 0 {
		err = readGrid(r, t, words, corner, rows)
	} else {
		err = readColumns(r, t, words, rows)
	}
	if err != nil {
		return nil, err
	}
	return t, nil
}

// readColumns reads a tab whose row 14 is plain columns (D4): one row per
// row of cells (rows, those holding one); an index column and the rate
// (the value column, gridValue) hold numbers.
func readColumns(r tabReader, t *Table, words []string, rows []int) error {
	for _, w := range words {
		t.Header = append(t.Header, ColumnName(w))
	}
	for _, row := range rows {
		rec := make([]string, len(words))
		blank := true
		for c := range words {
			var v string
			var err error
			switch {
			case assumptions.IsTableIndex(t.Header[c]):
				v, err = r.number(row, c, "the index "+strings.ToLower(ColumnWord(t.Header[c])))
			case strings.EqualFold(strings.TrimSpace(t.Header[c]), gridValue):
				v, err = r.number(row, c, "a rate")
			default:
				v, err = r.text(row, c)
			}
			if err != nil {
				return err
			}
			rec[c] = v
			blank = blank && strings.TrimSpace(v) == ""
		}
		if !blank {
			t.Rows = append(t.Rows, rec)
		}
	}
	return nil
}

// readGrid reads D3's grid: the key columns, the corner (the first index
// down, the second across), the second index's values, and one long row
// per cell that is not blank, in row then column order (rows, those
// holding a cell).
func readGrid(r tabReader, t *Table, words []string, corner int, rows []int) error {
	first, second, _ := strings.Cut(words[corner], Corner)
	if strings.TrimSpace(first) == "" || strings.TrimSpace(second) == "" {
		return refuse(headerRow, corner, "names no index on one side of \\ (write the first index, \\, then the second: Issue age \\ Policy year)")
	}
	for _, w := range words[:corner] {
		t.Header = append(t.Header, ColumnName(w))
	}
	t.Header = append(t.Header, ColumnName(first), ColumnName(second), gridValue)
	across := make([]string, len(words))
	for c := corner + 1; c < len(words); c++ {
		v, err := r.number(headerRow, c, "the "+strings.ToLower(strings.TrimSpace(second))+" across the grid")
		if err != nil {
			return err
		}
		if v == "" {
			return refuse(headerRow, c, "is blank where a %s across the grid belongs", strings.ToLower(strings.TrimSpace(second)))
		}
		across[c] = v
	}
	for _, row := range rows {
		lead := make([]string, corner+1)
		blank := true
		for c := 0; c < corner; c++ {
			v, err := r.text(row, c)
			if err != nil {
				return err
			}
			lead[c] = v
			blank = blank && strings.TrimSpace(v) == ""
		}
		idx, err := r.number(row, corner, "the index "+strings.ToLower(strings.TrimSpace(first)))
		if err != nil {
			return err
		}
		lead[corner] = idx
		var cells [][]string
		for c := corner + 1; c < len(words); c++ {
			v, err := r.number(row, c, "a rate")
			if err != nil {
				return err
			}
			if v == "" {
				continue
			}
			cells = append(cells, append(append(slices.Clone(lead), across[c]), v))
		}
		if blank && idx == "" && len(cells) == 0 {
			continue // a blank row
		}
		if idx == "" {
			return refuse(row, corner, "is blank where the row's %s belongs", strings.ToLower(strings.TrimSpace(first)))
		}
		t.Rows = append(t.Rows, cells...)
	}
	return nil
}
