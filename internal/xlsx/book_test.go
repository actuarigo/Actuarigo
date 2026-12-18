package xlsx

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

const fixtures = "../../testdata/xlsx"

func readFixture(t *testing.T, name string) *Book {
	t.Helper()
	b, err := ReadBook(filepath.Join(fixtures, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// cellIs checks one cell's kind and its value as text.
func cellIs(t *testing.T, s *BookSheet, ref string, kind ValueKind, want string) Value {
	t.Helper()
	r, c, err := ParseRef(ref)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := s.At(r, c)
	if !ok {
		t.Errorf("%s!%s: no cell, want %q", s.Name, ref, want)
		return v
	}
	if v.Kind != kind || v.String() != want {
		t.Errorf("%s!%s: kind %d %q, want kind %d %q", s.Name, ref, v.Kind, v.String(), kind, want)
	}
	return v
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// The hand-built workbook of Excel's structure (README.md): shared strings,
// rich text, phonetic guides, numbers in 17 digits, shared formulas,
// string formulas, every error, booleans, dates in a built-in and a custom
// format, manual calculation, an external link, defined names.
func TestReadExcelStructure(t *testing.T) {
	for _, c := range []struct {
		file   string
		d1904  bool
		serial float64
	}{{"handbuilt_excel_structure.xlsx", false, 42186}, {"handbuilt_excel_structure_1904.xlsx", true, 40724}} {
		b := readFixture(t, c.file)
		if !b.ManualCalc || !b.ExternalLinks || b.Date1904 != c.d1904 {
			t.Errorf("%s: manual %v, links %v, 1904 %v", c.file, b.ManualCalc, b.ExternalLinks, b.Date1904)
		}
		if len(b.Sheets) != 2 || b.Sheets[0].Name != "2015 VBT ANB" || b.Sheets[1].Name != "Notes" {
			t.Fatalf("%s: sheets %+v", c.file, b.Sheets)
		}
		s := &b.Sheets[0]
		if !s.ExternalRefs || b.Sheets[1].ExternalRefs {
			t.Errorf("%s: external refs %v, %v", c.file, s.ExternalRefs, b.Sheets[1].ExternalRefs)
		}
		cellIs(t, s, "A1", KindText, "Actuarigo table")
		cellIs(t, s, "B2", KindText, "Issue age")
		cellIs(t, s, "C2", KindText, "年齢")
		cellIs(t, s, "D2", KindText, " padded ")
		cellIs(t, s, "B3", KindNumber, "0.00035")
		if v := cellIs(t, s, "C3", KindNumber, "0.0007"); v.Formula != "B3*2" || !v.HasFormula {
			t.Errorf("C3 formula %q", v.Formula)
		}
		if v := cellIs(t, s, "D3", KindNumber, "0.0014"); v.Formula != "" || !v.HasFormula {
			t.Errorf("D3 (a shared formula's child) formula %q %v", v.Formula, v.HasFormula)
		}
		cellIs(t, s, "A4", KindText, "NS")
		cellIs(t, s, "B4", KindText, "")
		cellIs(t, s, "C4", KindError, "#N/A")
		cellIs(t, s, "D4", KindError, "#DIV/0!")
		for _, ref := range []string{"B5", "C5"} {
			v := cellIs(t, s, ref, KindDate, "2015-07-01")
			if !v.Date.Equal(date(2015, 7, 1)) || v.Number != c.serial {
				t.Errorf("%s %s: date %v serial %v", c.file, ref, v.Date, v.Number)
			}
		}
		cellIs(t, s, "D5", KindNumber, "0.25") // a percent format is no date
		cellIs(t, s, "A6", KindBool, "TRUE")
		cellIs(t, s, "B6", KindBool, "FALSE")
		cellIs(t, s, "C6", KindNumber, "42")
		cellIs(t, s, "D6", KindError, "#REF!")
		cellIs(t, s, "A7", KindError, "#VALUE!")
		cellIs(t, s, "B7", KindError, "#NAME?")
		cellIs(t, s, "C7", KindError, "#NUM!")
		cellIs(t, s, "D7", KindError, "#NULL!")
		if _, ok := s.At(8, 0); ok {
			t.Error("A9, a styled blank, is read as a cell")
		}
		cellIs(t, s, "B9", KindText, "Smoker")
		if len(s.Names) != 1 || s.Names[0].Name != "actuarigo_file" || !s.Names[0].Hidden {
			t.Fatalf("sheet names %+v", s.Names)
		}
		if text, ok := s.Names[0].Text(); !ok || text != "tables/2015_vbt_anb.csv" {
			t.Errorf("name text %q %v", text, ok)
		}
		if len(b.Names) != 1 || b.Names[0].Name != "Rates" {
			t.Errorf("workbook names %+v", b.Names)
		}
		if _, ok := b.Names[0].Text(); ok {
			t.Error("a range reads as a text constant")
		}
	}
}

// Workbooks LibreOffice 24.2 saved (README.md).
func TestReadLibreOffice(t *testing.T) {
	b := readFixture(t, "libreoffice_values.xlsx")
	if b.ManualCalc || b.ExternalLinks || b.Date1904 {
		t.Errorf("facts %+v", b)
	}
	if len(b.Sheets) != 2 || b.Sheets[0].Name != "Values" || b.Sheets[1].Name != "Notes" {
		t.Fatalf("sheets %+v", b.Sheets)
	}
	s := &b.Sheets[0]
	cellIs(t, s, "A1", KindText, "Actuarigo table")
	cellIs(t, s, "B2", KindText, "Smoker")
	cellIs(t, s, "B3", KindNumber, "0.00035")
	cellIs(t, s, "B4", KindNumber, "0.0007")
	cellIs(t, s, "B5", KindText, "NS")
	cellIs(t, s, "B6", KindText, "")
	cellIs(t, s, "B7", KindError, "#N/A")
	cellIs(t, s, "B8", KindError, "#DIV/0!")
	cellIs(t, s, "B9", KindBool, "TRUE")
	cellIs(t, s, "B10", KindDate, "2015-07-01")
	cellIs(t, s, "B11", KindText, "Smoker")

	b = readFixture(t, "libreoffice_1904.xlsx")
	if !b.Date1904 {
		t.Error("the 1904 workbook is not read as 1904")
	}
	cellIs(t, &b.Sheets[0], "B10", KindDate, "2015-07-01")

	b = readFixture(t, "libreoffice_external_link.xlsx")
	if !b.ExternalLinks || !b.Sheets[0].ExternalRefs || b.Sheets[1].ExternalRefs {
		t.Errorf("links %v, refs %v %v", b.ExternalLinks, b.Sheets[0].ExternalRefs, b.Sheets[1].ExternalRefs)
	}
	cellIs(t, &b.Sheets[0], "B2", KindNumber, "42")
}

// The hand-built workbook of a Google Sheets export's structure.
func TestReadGoogleSheetsStructure(t *testing.T) {
	b := readFixture(t, "handbuilt_google_sheets_structure.xlsx")
	if b.ManualCalc || b.ExternalLinks || b.Date1904 || len(b.Sheets) != 2 {
		t.Fatalf("%+v", b)
	}
	s := &b.Sheets[0]
	cellIs(t, s, "A1", KindText, "Actuarigo table")
	cellIs(t, s, "B3", KindNumber, "60")
	cellIs(t, s, "A4", KindText, "male")
	cellIs(t, s, "B4", KindNumber, "61")
	cellIs(t, s, "A5", KindText, "")
	cellIs(t, s, "B5", KindDate, "2015-07-01")
	cellIs(t, s, "C5", KindNumber, "0.00061")
}

// A workbook a script wrote (openpyxl): formulas with no saved value.
func TestReadNoSavedValue(t *testing.T) {
	b := readFixture(t, "openpyxl_no_saved_values.xlsx")
	s := &b.Sheets[0]
	cellIs(t, s, "A1", KindText, "Actuarigo table")
	cellIs(t, s, "B3", KindNumber, "0.00035")
	if v := cellIs(t, s, "C3", KindNoValue, ""); v.Formula != "B3*2" {
		t.Errorf("C3 formula %q", v.Formula)
	}
	cellIs(t, s, "D3", KindNoValue, "")
}

// An encrypted file, an old .xls and a file that is no workbook: one plain
// error each, wrapping ErrNotWorkbook.
func TestReadNotWorkbook(t *testing.T) {
	dir := t.TempDir()
	csv := filepath.Join(dir, "table.xlsx")
	os.WriteFile(csv, []byte("age,rate\n0,0.1\n"), 0o644)
	docx := filepath.Join(dir, "doc.xlsx")
	var zb bytes.Buffer
	z := zip.NewWriter(&zb)
	w, _ := z.Create("word/document.xml")
	w.Write([]byte("<document/>"))
	z.Close()
	os.WriteFile(docx, zb.Bytes(), 0o644)
	for _, c := range []struct{ path, want string }{
		{filepath.Join(fixtures, "libreoffice_encrypted.xlsx"), "password-protected"},
		{filepath.Join(fixtures, "libreoffice_old.xls"), "old Excel workbook (.xls)"},
		{csv, "not an Excel workbook"},
		{docx, "not an Excel workbook"},
	} {
		_, err := ReadBook(c.path)
		if err == nil || !errors.Is(err, ErrNotWorkbook) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", filepath.Base(c.path), err, c.want)
		}
	}
	if _, err := ReadBook(filepath.Join(dir, "missing.xlsx")); err == nil || !strings.Contains(err.Error(), "cannot be found") {
		t.Errorf("a missing file: %v", err)
	}
}

// zipOf is a workbook of the given parts (name, body), deflated.
func zipOf(t *testing.T, parts ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		w, err := z.Create(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(parts[i+1]))
	}
	z.Close()
	return b.Bytes()
}

const wbOneSheet = `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets></workbook>`
const wbRels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`

// bomb is a zip whose sheet part inflates to more than n bytes of
// spaces: a deflate stream of repeated blocks, built without inflating it.
// stated is the uncompressed size its header claims.
func bomb(t *testing.T, n int64, stated uint64) []byte {
	t.Helper()
	const block = 1 << 20
	var first, rest bytes.Buffer
	fw, _ := flate.NewWriter(&first, flate.BestCompression)
	zeros := bytes.Repeat([]byte(" "), block) // spaces: XML a decoder reads on, unlike NUL
	fw.Write(zeros)
	fw.Flush()
	head := append([]byte(nil), first.Bytes()...)
	first.Reset()
	fw.Write(zeros)
	fw.Flush()
	again := append([]byte(nil), first.Bytes()...)
	first.Reset()
	fw.Close()
	tail := first.Bytes()
	rest.Write(head)
	for k := int64(block); k <= n; k += block {
		rest.Write(again)
	}
	rest.Write(tail)
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range [][2]string{{"xl/workbook.xml", wbOneSheet}, {"xl/_rels/workbook.xml.rels", wbRels}} {
		w, _ := z.Create(p[0])
		w.Write([]byte(p[1]))
	}
	w, err := z.CreateRaw(&zip.FileHeader{Name: "xl/worksheets/sheet1.xml", Method: zip.Deflate, CompressedSize64: uint64(rest.Len()), UncompressedSize64: stated})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(rest.Bytes())
	z.Close()
	return b.Bytes()
}

// Each limit (yamlx.MaxWorkbookBytes, MaxWorkbookPartBytes,
// MaxWorkbookSheets, MaxSheetCells) stops the read before what it bounds
// grows, with yamlx.OverLimit's message.
func TestBookLimits(t *testing.T) {
	over := func(name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "is over the limit") {
			t.Errorf("%s: %v, want an over-limit error", name, err)
		}
	}
	// The file's size: a sparse file one byte over.
	big := filepath.Join(t.TempDir(), "big.xlsx")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	f.Truncate(yamlx.MaxWorkbookBytes + 1)
	f.Close()
	_, err = ReadBook(big)
	over("file size", err)

	// A part's size, as its header states it, and as it inflates while
	// its header claims a few bytes (a zip bomb).
	data := bomb(t, yamlx.MaxWorkbookPartBytes, uint64(yamlx.MaxWorkbookPartBytes)+1)
	_, err = ReadBookFrom(bytes.NewReader(data), int64(len(data)))
	over("part size stated", err)
	data = bomb(t, yamlx.MaxWorkbookPartBytes, 100)
	if len(data) > 1<<20 {
		t.Fatalf("the bomb is %d bytes", len(data))
	}
	// archive/zip stops a part that inflates past its stated size, so the
	// lie reads as a damaged file; one stating its true size stops at the
	// limit as it inflates (TestPartLimitWhileInflating).
	_, err = ReadBookFrom(bytes.NewReader(data), int64(len(data)))
	if !errors.Is(err, ErrNotWorkbook) || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("part size inflated past its header: %v", err)
	}

	// Sheets per workbook, before any is read.
	var sheets strings.Builder
	for i := 0; i <= yamlx.MaxWorkbookSheets; i++ {
		fmt.Fprintf(&sheets, `<sheet name="S%d" sheetId="%d" r:id="rId%d"/>`, i, i+1, i+1)
	}
	data = zipOf(t, "xl/workbook.xml", strings.Replace(wbOneSheet, `<sheet name="S" sheetId="1" r:id="rId1"/>`, sheets.String(), 1))
	_, err = ReadBookFrom(bytes.NewReader(data), int64(len(data)))
	over("sheets", err)

	// Cells per sheet, counted as they are read (cells with no reference
	// follow on from the one before).
	var cells bytes.Buffer
	cells.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	row := strings.Repeat("<c><v>1</v></c>", 1000)
	for i := 0; i <= yamlx.MaxSheetCells/1000; i++ {
		cells.WriteString("<row>" + row + "</row>")
	}
	cells.WriteString(`</sheetData></worksheet>`)
	data = zipOf(t, "xl/workbook.xml", wbOneSheet, "xl/_rels/workbook.xml.rels", wbRels, "xl/worksheets/sheet1.xml", cells.String())
	_, err = ReadBookFrom(bytes.NewReader(data), int64(len(data)))
	over("cells", err)
}

// Cells written with no reference follow on from the one before, rows from
// the row before.
func TestReadCellsWithoutReferences(t *testing.T) {
	sheet := `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` +
		`<row><c t="inlineStr"><is><t>a</t></is></c><c><v>2</v></c></row><row r="4"><c><v>3</v></c><c r="D4"><v>4</v></c><c><v>5</v></c></row></sheetData></worksheet>`
	data := zipOf(t, "xl/workbook.xml", wbOneSheet, "xl/_rels/workbook.xml.rels", wbRels, "xl/worksheets/sheet1.xml", sheet)
	b, err := ReadBookFrom(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	s := &b.Sheets[0]
	cellIs(t, s, "A1", KindText, "a")
	cellIs(t, s, "B1", KindNumber, "2")
	cellIs(t, s, "A4", KindNumber, "3")
	cellIs(t, s, "D4", KindNumber, "4")
	cellIs(t, s, "E4", KindNumber, "5")
}

// A workbook this package wrote reads back through the general reader too,
// its hidden sheet names with it.
func TestReadOwnWorkbook(t *testing.T) {
	w := sample()
	w.Sheets[1].Names = []DefinedName{{Name: "actuarigo_file", Formula: TextFormula(`tables/a "b".csv`), Hidden: true}, {Name: "actuarigo_rows", Formula: TextFormula("abc")}}
	data := write(t, w)
	b, err := ReadBookFrom(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	cellIs(t, &b.Sheets[0], "B5", KindNumber, "1234.5000001")
	cellIs(t, &b.Sheets[0], "A1", KindText, "Title")
	n := b.Sheets[1].Names
	if len(b.Sheets[0].Names) != 1 || b.Sheets[0].Names[0].Name != "_xlnm.Print_Titles" || len(n) != 2 {
		t.Fatalf("names %+v / %+v", b.Sheets[0].Names, n)
	}
	if text, ok := n[0].Text(); !ok || text != `tables/a "b".csv` || !n[0].Hidden || n[1].Hidden {
		t.Errorf("names %+v (%q)", n, text)
	}
}

func TestDefinedNamesChecked(t *testing.T) {
	for _, n := range []DefinedName{
		{Name: "", Formula: `"x"`}, {Name: "1abc", Formula: `"x"`}, {Name: "A1", Formula: `"x"`}, {Name: "R1C1", Formula: `"x"`},
		{Name: "has space", Formula: `"x"`}, {Name: "_xlnm.Print_Area", Formula: `"x"`}, {Name: "ok", Formula: ""},
		{Name: "long", Formula: TextFormula(strings.Repeat("x", 256))},
	} {
		w := &Workbook{Sheets: []*Sheet{{Name: "S", Names: []DefinedName{n}}}}
		if err := w.Write(&bytes.Buffer{}); err == nil {
			t.Errorf("defined name %+v is written", n)
		}
	}
	w := &Workbook{Sheets: []*Sheet{{Name: "S", Names: []DefinedName{{Name: "a", Formula: `"x"`}, {Name: "A", Formula: `"y"`}}}}}
	if err := w.Write(&bytes.Buffer{}); err == nil {
		t.Error("two names that differ in case only are written")
	}
	if err := (&Workbook{Sheets: []*Sheet{{Name: "S", Names: []DefinedName{{Name: "actuarigo.file_1", Formula: TextFormula(strings.Repeat("x", 255))}}}}}).Write(&bytes.Buffer{}); err != nil {
		t.Error(err)
	}
}

func TestIsDateFormat(t *testing.T) {
	for code, want := range map[string]bool{
		"yyyy-mm-dd": true, `yyyy\-mm\-dd;@`: true, "d-mmm-yy": true, "h:mm AM/PM": true, "[h]:mm:ss": true, `[$-409]mmmm d, yyyy;@`: true,
		"General": false, "0.00": false, "#,##0": false, `0.00"days"`: false, "0.00E+00": false, `#,##0;[Red]-#,##0`: false, "0%": false, `_(* #,##0_)`: false,
	} {
		if got := IsDateFormat(code); got != want {
			t.Errorf("IsDateFormat(%q) = %v, want %v", code, got, want)
		}
	}
}

// A part that states no more than the limit but inflates past it stops at
// the limit (the reader's own count, whatever the header says), shown with
// a small limit.
func TestPartLimitWhileInflating(t *testing.T) {
	data := bomb(t, 8<<20, 4<<20)
	lim := defaultLimits
	lim.part = 4 << 20
	_, err := readBook(bytes.NewReader(data), int64(len(data)), lim)
	if err == nil || !strings.Contains(err.Error(), "is over the limit") {
		t.Errorf("%v, want an over-limit error", err)
	}
}

// amplified is a small workbook whose part name holds head, then unit n
// times, then tail (a few kilobytes deflated, tens of megabytes inflated);
// parts are the workbook's other parts.
func amplified(t *testing.T, name, head, unit, tail string, n int, parts ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		w, _ := z.Create(parts[i])
		w.Write([]byte(parts[i+1]))
	}
	z.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) { return flate.NewWriter(out, flate.BestSpeed) })
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(head))
	chunk := []byte(strings.Repeat(unit, 1<<16/len(unit)+1))
	per := len(chunk) / len(unit)
	for k := 0; k < n; k += per {
		w.Write(chunk)
	}
	w.Write([]byte(tail))
	z.Close()
	return b.Bytes()
}

// A count limit (sheets, defined names, shared strings, cell and number
// formats, relationships) stops the read at the limit, as the elements are
// read: a small zip of a million and a half repeated elements is refused on
// its count, not on the part's size after decoding it whole. Read again
// with each count limit at 1,000, the refusal comes having allocated a few
// megabytes: what is read stops at the limit, whatever the part holds.
func TestCountLimitsStopEarly(t *testing.T) {
	const ns = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	const n = 1_500_000 // tens of megabytes inflated, far over every count limit
	rels := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/sharedStrings" Target="sharedStrings.xml"/>` +
		`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`
	sheet := `<worksheet ` + ns + `><sheetData/></worksheet>`
	sst := `<sst ` + ns + `><si><t>a</t></si></sst>`
	styles := `<styleSheet ` + ns + `><cellXfs><xf numFmtId="0"/></cellXfs></styleSheet>`
	others := func(skip string) []string {
		var out []string
		for _, p := range [][2]string{{"xl/workbook.xml", wbOneSheet}, {"xl/_rels/workbook.xml.rels", rels}, {"xl/worksheets/sheet1.xml", sheet}, {"xl/sharedStrings.xml", sst}, {"xl/styles.xml", styles}} {
			if p[0] != skip {
				out = append(out, p[0], p[1])
			}
		}
		return out
	}
	for _, c := range []struct{ what, part, head, unit, tail string }{
		{"the workbook's sheets", "xl/workbook.xml", `<workbook ` + ns + `><sheets>`, `<sheet name="S" sheetId="1" r:id="rId1"/>`, `</sheets></workbook>`},
		{"the workbook's defined names", "xl/workbook.xml", `<workbook ` + ns + `><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets><definedNames>`, `<definedName name="n">"x"</definedName>`, `</definedNames></workbook>`},
		{"the workbook's shared strings", "xl/sharedStrings.xml", `<sst ` + ns + `>`, `<si><t>a</t></si>`, `</sst>`},
		{"the workbook's cell formats", "xl/styles.xml", `<styleSheet ` + ns + `><cellXfs>`, `<xf numFmtId="0"/>`, `</cellXfs></styleSheet>`},
		{"the workbook's number formats", "xl/styles.xml", `<styleSheet ` + ns + `><numFmts>`, `<numFmt numFmtId="164" formatCode="0"/>`, `</numFmts></styleSheet>`},
		{"the relationships of xl/_rels/workbook.xml.rels", "xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`, `<Relationship Id="rId9" Type="x" Target="y"/>`, `</Relationships>`},
	} {
		data := amplified(t, c.part, c.head, c.unit, c.tail, n, others(c.part)...)
		if len(data) > 1<<20 {
			t.Fatalf("%s: the zip is %d bytes", c.what, len(data))
		}
		_, err := ReadBookFrom(bytes.NewReader(data), int64(len(data)))
		if err == nil || !strings.HasPrefix(err.Error(), c.what+" = more than") || !strings.Contains(err.Error(), "is over the limit") {
			t.Errorf("%s: %v", c.what, err)
		}
		small := defaultLimits
		small.sheets, small.names, small.shared, small.styles, small.rels = 1000, 1000, 1000, 1000, 1000
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		_, err = readBook(bytes.NewReader(data), int64(len(data)), small)
		runtime.ReadMemStats(&after)
		if err == nil || !strings.HasPrefix(err.Error(), c.what+" = more than 1000") {
			t.Errorf("%s at 1,000: %v", c.what, err)
		}
		if grown := after.TotalAlloc - before.TotalAlloc; grown > 16<<20 {
			t.Errorf("%s: %d MB allocated before the refusal", c.what, grown>>20)
		}
	}
}
