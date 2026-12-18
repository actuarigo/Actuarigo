// Package xlsx writes a minimal Office Open XML workbook (.xlsx) with the
// standard library only: inline strings, numbers, two forms of formula with
// their cached values, a fixed set of styles (styles.go), merged header
// spans, column widths, frozen panes and print setup.
//
// The output is deterministic: the same workbook gives the same bytes
// (every zip entry dated 1980-01-01 00:00:00 and deflated, the entries in a
// fixed order, numbers in Go's shortest round-trip form, no timestamps and
// no docProps/core.xml), so output folders can be compared file by file.
package xlsx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Workbook is a set of sheets.
type Workbook struct {
	Sheets []*Sheet
	// AmountFormat is the number format of the amount styles (Amount,
	// SubtotalAmount, TotalAmount, MemoAmount); "" is FormatThousands.
	AmountFormat string
}

// Sheet is one worksheet.
type Sheet struct {
	Name      string    // at most 31 characters, none of []:*?/\
	ColWidths []float64 // in Excel character units, from column A; 0 leaves a column at the default
	Rows      [][]Cell  // from row 1; an empty row is left blank
	// FreezeRow and FreezeCol are the rows above and the columns left of
	// the frozen panes (0 for none).
	FreezeRow, FreezeCol int
	Print                PrintSetup
	// ShowGridLines shows the sheet's grid lines on screen.
	ShowGridLines bool
	// AutoFilter is the range the sheet's filter buttons are on ("A5:I30"),
	// "" for none.
	AutoFilter string
	// Names are the sheet's own defined names (scoped to the sheet), in
	// the order given, after its print titles.
	Names []DefinedName
}

// DefinedName is a defined name: its name and the formula it stands for,
// without the "=" (TextFormula makes a text constant's). Hidden names are
// kept out of Excel's Name Manager.
type DefinedName struct {
	Name    string
	Formula string
	Hidden  bool
}

// TextFormula is the formula of a text constant: the text in double
// quotes, a quote inside doubled ("say ""hi""").
func TextFormula(text string) string { return `"` + strings.ReplaceAll(text, `"`, `""`) + `"` }

// Text is the text a defined name stands for when its formula is a text
// constant (TextFormula's form), and whether it is one.
func (n DefinedName) Text() (string, bool) {
	f := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(n.Formula), "="))
	if len(f) < 2 || f[0] != '"' || f[len(f)-1] != '"' {
		return "", false
	}
	inner := f[1 : len(f)-1]
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '"' {
			if i+1 >= len(inner) || inner[i+1] != '"' {
				return "", false // a lone quote: two constants and an operator, not one
			}
			i++
		}
		b.WriteByte(inner[i])
	}
	return b.String(), true
}

// maxNameText bounds a text constant in a defined name: Excel refuses a
// text constant in a formula over 255 characters.
const maxNameText = 255

// CheckDefinedName reports whether n can be written: a name of letters,
// digits, _ and . starting with a letter or _, at most 255 characters,
// not a cell reference and not one of Excel's own (_xlnm.), and a formula
// that is not blank, a text constant at most 255 characters long.
func CheckDefinedName(n DefinedName) error {
	switch {
	case !nameRE.MatchString(n.Name) || len(n.Name) > 255:
		return fmt.Errorf("defined name %q must be letters, digits, _ and . starting with a letter or _, at most 255 characters", n.Name)
	case cellRefRE.MatchString(n.Name) || rcRefRE.MatchString(n.Name):
		return fmt.Errorf("defined name %q looks like a cell reference", n.Name)
	case strings.HasPrefix(strings.ToLower(n.Name), "_xlnm."):
		return fmt.Errorf("defined name %q is one of Excel's own", n.Name)
	case strings.TrimSpace(n.Formula) == "":
		return fmt.Errorf("defined name %s has no formula", n.Name)
	}
	if t, ok := n.Text(); ok && utf8.RuneCountInString(t) > maxNameText {
		return fmt.Errorf("defined name %s: its text is over %d characters", n.Name, maxNameText)
	}
	return nil
}

var (
	nameRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
	cellRefRE = regexp.MustCompile(`^[A-Za-z]{1,3}[0-9]+$`)
	rcRefRE   = regexp.MustCompile(`^(?i:r[0-9]*c[0-9]*|r|c)$`)
)

// PrintSetup is a sheet's page setup.
type PrintSetup struct {
	Landscape bool
	// FitWidth and FitHeight fit the sheet to that many pages wide and tall
	// (0 for as many as it takes); both 0 prints at 100%.
	FitWidth, FitHeight int
	// RepeatRows and RepeatCols are the rows from the top and the columns
	// from the left printed on every page (0 for none).
	RepeatRows, RepeatCols int
	// Footer is the center footer, in Excel's codes ("Page &P of &N").
	Footer string
}

// Cell is one cell. A cell with neither text nor a number is blank (its
// style still applies: a rule over an empty cell).
type Cell struct {
	Text   string  // string cell (written inline: t="inlineStr")
	Number float64 // numeric cell when IsNum
	IsNum  bool
	// Formula is optional, with or without its "=": written with Number as
	// its cached value, so that a viewer that does not recalculate still
	// shows the amount.
	Formula string
	Style   StyleID
	Merge   int // columns merged to the right (a header span)
}

// ColName is the column letters of a 0-based column index (0 → A).
func ColName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

// Ref is the A1 reference of a 0-based row and column.
func Ref(row, col int) string { return ColName(col) + strconv.Itoa(row+1) }

// CheckSheetName reports whether name is a valid sheet name: not blank, at
// most 31 characters, none of []:*?/\ and not starting or ending with '.
func CheckSheetName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("a sheet name is blank")
	case utf8.RuneCountInString(name) > 31:
		return fmt.Errorf("sheet name %q is over 31 characters", name)
	case strings.ContainsAny(name, `[]:*?/\`):
		return fmt.Errorf(`sheet name %q holds one of []:*?/\`, name)
	case strings.HasPrefix(name, "'") || strings.HasSuffix(name, "'"):
		return fmt.Errorf("sheet name %q starts or ends with an apostrophe", name)
	}
	return nil
}

// Escape is the one escape of text written into the XML: & < > " ' as
// entities, and control characters other than tab and newline (which XML
// cannot hold, or holds only as entities Excel rejects) and invalid UTF-8
// removed.
func Escape(s string) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "") {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case r == '\'':
			b.WriteString("&apos;")
		case r == '\t' || r == '\n':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f || r == 0xfffe || r == 0xffff:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Number is a number as written: Go's shortest round-trip form, with −0
// written as 0.
func Number(x float64) string {
	if x == 0 {
		x = 0 // −0 becomes 0
	}
	return strconv.FormatFloat(x, 'g', -1, 64)
}

// zipEpoch is every entry's modification time: the earliest a zip can hold.
var zipEpoch = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// Write writes the workbook as an .xlsx file.
func (w *Workbook) Write(out io.Writer) error {
	if len(w.Sheets) == 0 {
		return errors.New("a workbook needs a sheet")
	}
	seen := map[string]bool{}
	for _, s := range w.Sheets {
		if err := CheckSheetName(s.Name); err != nil {
			return err
		}
		if k := strings.ToLower(s.Name); seen[k] {
			return fmt.Errorf("two sheets are named %q", s.Name)
		} else {
			seen[k] = true
		}
		names := map[string]bool{}
		for _, n := range s.Names {
			if err := CheckDefinedName(n); err != nil {
				return fmt.Errorf("sheet %s: %w", s.Name, err)
			}
			if k := strings.ToLower(n.Name); names[k] {
				return fmt.Errorf("sheet %s: two defined names are %q", s.Name, n.Name)
			} else {
				names[k] = true
			}
		}
	}
	type part struct {
		name string
		body []byte
	}
	parts := []part{
		{"[Content_Types].xml", w.contentTypes()},
		{"_rels/.rels", []byte(xmlHeader + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
			`</Relationships>`)},
		{"docProps/app.xml", []byte(xmlHeader + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">` +
			`<Application>Actuarigo</Application></Properties>`)},
		{"xl/workbook.xml", w.workbook()},
		{"xl/_rels/workbook.xml.rels", w.workbookRels()},
		{"xl/styles.xml", w.styles()},
	}
	for i, s := range w.Sheets {
		body, err := s.xml()
		if err != nil {
			return fmt.Errorf("sheet %s: %w", s.Name, err)
		}
		parts = append(parts, part{fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), body})
	}
	z := zip.NewWriter(out)
	for _, p := range parts {
		f, err := z.CreateHeader(&zip.FileHeader{Name: p.name, Method: zip.Deflate, Modified: zipEpoch})
		if err != nil {
			return err
		}
		if _, err := f.Write(p.body); err != nil {
			return err
		}
	}
	return z.Close()
}

const xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

func (w *Workbook) contentTypes() []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
		`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
		`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>`)
	for i := range w.Sheets {
		fmt.Fprintf(&b, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i+1)
	}
	b.WriteString(`</Types>`)
	return b.Bytes()
}

// quoteSheet is a sheet name as a formula or defined name refers to it.
func quoteSheet(name string) string { return "'" + strings.ReplaceAll(name, "'", "''") + "'" }

func (w *Workbook) workbook() []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<bookViews><workbookView/></bookViews><sheets>`)
	for i, s := range w.Sheets {
		fmt.Fprintf(&b, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, Escape(s.Name), i+1, i+1)
	}
	b.WriteString(`</sheets>`)
	var names []string
	for i, s := range w.Sheets {
		var refs []string
		q := quoteSheet(s.Name)
		if n := s.Print.RepeatCols; n > 0 {
			refs = append(refs, fmt.Sprintf("%s!$A:$%s", q, ColName(n-1)))
		}
		if n := s.Print.RepeatRows; n > 0 {
			refs = append(refs, fmt.Sprintf("%s!$1:$%d", q, n))
		}
		if len(refs) > 0 {
			names = append(names, fmt.Sprintf(`<definedName name="_xlnm.Print_Titles" localSheetId="%d">%s</definedName>`, i, Escape(strings.Join(refs, ","))))
		}
		for _, n := range s.Names {
			hidden := ""
			if n.Hidden {
				hidden = ` hidden="1"`
			}
			names = append(names, fmt.Sprintf(`<definedName name="%s" localSheetId="%d"%s>%s</definedName>`, Escape(n.Name), i, hidden, Escape(strings.TrimPrefix(strings.TrimSpace(n.Formula), "="))))
		}
	}
	if len(names) > 0 {
		b.WriteString(`<definedNames>` + strings.Join(names, "") + `</definedNames>`)
	}
	b.WriteString(`</workbook>`)
	return b.Bytes()
}

func (w *Workbook) workbookRels() []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i := range w.Sheets {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
	}
	fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, len(w.Sheets)+1)
	b.WriteString(`</Relationships>`)
	return b.Bytes()
}

func (w *Workbook) styles() []byte {
	format := w.AmountFormat
	if format == "" {
		format = FormatThousands
	}
	var b bytes.Buffer
	b.WriteString(xmlHeader + `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	fmt.Fprintf(&b, `<numFmts count="1"><numFmt numFmtId="%d" formatCode="%s"/></numFmts>`, amountFmtID, Escape(format))
	fmt.Fprintf(&b, `<fonts count="%d">`, len(fonts))
	for _, f := range fonts {
		b.WriteString(`<font>`)
		if f.bold {
			b.WriteString(`<b/>`)
		}
		if f.italic {
			b.WriteString(`<i/>`)
		}
		fmt.Fprintf(&b, `<sz val="%s"/>`, f.size)
		if f.color != "" {
			fmt.Fprintf(&b, `<color rgb="%s"/>`, f.color)
		}
		b.WriteString(`<name val="Georgia"/><family val="1"/></font>`)
	}
	shaded := w.usesExtra()
	if shaded {
		b.WriteString(`</fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>` +
			`<fill><patternFill patternType="solid"><fgColor rgb="FFE8EEF5"/><bgColor indexed="64"/></patternFill></fill></fills>`)
	} else {
		b.WriteString(`</fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>`)
	}
	fmt.Fprintf(&b, `<borders count="%d">`, len(borders))
	for _, br := range borders {
		b.WriteString(`<border><left/><right/>`)
		for _, side := range []struct{ tag, style string }{{"top", br.top}, {"bottom", br.bottom}} {
			if side.style == "" {
				fmt.Fprintf(&b, `<%s/>`, side.tag)
			} else {
				fmt.Fprintf(&b, `<%s style="%s"><color auto="1"/></%s>`, side.tag, side.style, side.tag)
			}
		}
		b.WriteString(`<diagonal/></border>`)
	}
	b.WriteString(`</borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>`)
	shown := styles[:firstExtra]
	if shaded {
		shown = styles
	}
	fmt.Fprintf(&b, `<cellXfs count="%d">`, len(shown))
	for _, s := range shown {
		fmtID := 0
		if s.amount {
			fmtID = amountFmtID
		}
		fmt.Fprintf(&b, `<xf numFmtId="%d" fontId="%d" fillId="%d" borderId="%d" xfId="0" applyNumberFormat="1" applyFont="1" applyBorder="1"`, fmtID, s.font, s.fill, s.border)
		if s.fill > 0 {
			b.WriteString(` applyFill="1"`)
		}
		if s.align == "" && s.indent == 0 && !s.wrapText {
			b.WriteString(`/>`)
			continue
		}
		b.WriteString(` applyAlignment="1"><alignment`)
		if s.align != "" {
			fmt.Fprintf(&b, ` horizontal="%s"`, s.align)
		}
		if s.indent > 0 {
			fmt.Fprintf(&b, ` indent="%d"`, s.indent)
		}
		if s.wrapText {
			b.WriteString(` wrapText="1"`)
		}
		b.WriteString(`/></xf>`)
	}
	b.WriteString(`</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`)
	return b.Bytes()
}

// xml is the sheet's worksheet part.
func (s *Sheet) xml() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xmlHeader + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	if s.Print.FitWidth > 0 || s.Print.FitHeight > 0 {
		b.WriteString(`<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`)
	}
	lastRow, lastCol := 0, 0
	for r, row := range s.Rows {
		for c, cell := range row {
			if cell.Merge > 0 || cell.IsNum || cell.Text != "" || cell.Style != Default {
				lastRow, lastCol = max(lastRow, r), max(lastCol, c+cell.Merge)
			}
		}
	}
	fmt.Fprintf(&b, `<dimension ref="A1:%s"/>`, Ref(lastRow, lastCol))
	b.WriteString(`<sheetViews><sheetView workbookViewId="0"`)
	if !s.ShowGridLines {
		b.WriteString(` showGridLines="0"`)
	}
	if s.FreezeRow > 0 || s.FreezeCol > 0 {
		pane := "bottomRight"
		switch {
		case s.FreezeCol == 0:
			pane = "bottomLeft"
		case s.FreezeRow == 0:
			pane = "topRight"
		}
		b.WriteString(`><pane`)
		if s.FreezeCol > 0 {
			fmt.Fprintf(&b, ` xSplit="%d"`, s.FreezeCol)
		}
		if s.FreezeRow > 0 {
			fmt.Fprintf(&b, ` ySplit="%d"`, s.FreezeRow)
		}
		fmt.Fprintf(&b, ` topLeftCell="%s" activePane="%s" state="frozen"/><selection pane="%s"/></sheetView>`, Ref(s.FreezeRow, s.FreezeCol), pane, pane)
	} else {
		b.WriteString(`/>`)
	}
	b.WriteString(`</sheetViews><sheetFormatPr defaultRowHeight="15"/>`)
	if len(s.ColWidths) > 0 {
		b.WriteString(`<cols>`)
		for i, wd := range s.ColWidths {
			if wd > 0 {
				fmt.Fprintf(&b, `<col min="%d" max="%d" width="%s" customWidth="1"/>`, i+1, i+1, Number(wd))
			}
		}
		b.WriteString(`</cols>`)
	}
	b.WriteString(`<sheetData>`)
	var merges []string
	for r, row := range s.Rows {
		// The cells of the row, with a merge's covered cells filled in with
		// its style so that its rules run across.
		cells := map[int]Cell{}
		width := len(row)
		for c, cell := range row {
			cells[c] = cell
			if cell.Merge > 0 {
				merges = append(merges, Ref(r, c)+":"+Ref(r, c+cell.Merge))
				for k := c + 1; k <= c+cell.Merge; k++ {
					if k >= len(row) || isBlank(row[k]) {
						cells[k] = Cell{Style: cell.Style}
					}
				}
				width = max(width, c+cell.Merge+1)
			}
		}
		var rb bytes.Buffer
		for c := 0; c < width; c++ {
			cell, ok := cells[c]
			if !ok || (isBlank(cell) && cell.Style == Default) {
				continue
			}
			if err := writeCell(&rb, Ref(r, c), cell); err != nil {
				return nil, fmt.Errorf("cell %s: %w", Ref(r, c), err)
			}
		}
		if rb.Len() > 0 {
			fmt.Fprintf(&b, `<row r="%d">`, r+1)
			b.Write(rb.Bytes())
			b.WriteString(`</row>`)
		}
	}
	b.WriteString(`</sheetData>`)
	if s.AutoFilter != "" {
		fmt.Fprintf(&b, `<autoFilter ref="%s"/>`, Escape(s.AutoFilter))
	}
	if len(merges) > 0 {
		fmt.Fprintf(&b, `<mergeCells count="%d">`, len(merges))
		for _, m := range merges {
			fmt.Fprintf(&b, `<mergeCell ref="%s"/>`, m)
		}
		b.WriteString(`</mergeCells>`)
	}
	b.WriteString(`<pageMargins left="0.5" right="0.5" top="0.75" bottom="0.75" header="0.3" footer="0.3"/>`)
	p := s.Print
	b.WriteString(`<pageSetup`)
	if p.Landscape {
		b.WriteString(` orientation="landscape"`)
	}
	if p.FitWidth > 0 || p.FitHeight > 0 {
		fmt.Fprintf(&b, ` fitToWidth="%d" fitToHeight="%d"`, p.FitWidth, p.FitHeight)
	}
	b.WriteString(`/>`)
	if p.Footer != "" {
		fmt.Fprintf(&b, `<headerFooter><oddFooter>&amp;C%s</oddFooter></headerFooter>`, Escape(p.Footer))
	}
	b.WriteString(`</worksheet>`)
	return b.Bytes(), nil
}

func isBlank(c Cell) bool { return !c.IsNum && c.Text == "" && c.Formula == "" }

func writeCell(b *bytes.Buffer, ref string, c Cell) error {
	switch {
	case c.IsNum:
		if math.IsNaN(c.Number) || math.IsInf(c.Number, 0) {
			return fmt.Errorf("%v is not a finite number", c.Number)
		}
		fmt.Fprintf(b, `<c r="%s" s="%d">`, ref, c.Style)
		if f := strings.TrimPrefix(c.Formula, "="); f != "" {
			fmt.Fprintf(b, `<f>%s</f>`, Escape(f))
		}
		fmt.Fprintf(b, `<v>%s</v></c>`, Number(c.Number))
	case c.Formula != "":
		return errors.New("a formula needs its cached value (IsNum)")
	case c.Text != "":
		space := ""
		if strings.TrimSpace(c.Text) != c.Text {
			space = ` xml:space="preserve"`
		}
		fmt.Fprintf(b, `<c r="%s" s="%d" t="inlineStr"><is><t%s>%s</t></is></c>`, ref, c.Style, space, Escape(c.Text))
	default:
		fmt.Fprintf(b, `<c r="%s" s="%d"/>`, ref, c.Style)
	}
	return nil
}
