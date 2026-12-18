package xlsx

// The general reader (XL1a, D13): a workbook as Excel, LibreOffice or
// Google Sheets saved it, with the values each cell holds. Contents
// (read.go) stays the reader of this package's own output.

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Book is a workbook as it was saved: its sheets in workbook order and the
// facts about it that Excel can hide from a reader of its cells.
type Book struct {
	Sheets []BookSheet
	// Names are the workbook's own defined names (scoped to no sheet).
	Names []DefinedName
	// ManualCalc is set when the workbook was saved with calculation set
	// to manual (calcPr calcMode="manual"): its saved values may be stale.
	ManualCalc bool
	// ExternalLinks is set when the workbook links to other workbooks
	// (xl/externalLinks/).
	ExternalLinks bool
	// Date1904 is set for the 1904 date system (a Mac's old default).
	Date1904 bool
}

// BookSheet is one sheet: its name, its cells as saved (row by row, left
// to right; blank cells left out) and its own defined names.
type BookSheet struct {
	Name  string
	Cells []Value
	Names []DefinedName
	// Hidden is set for a sheet hidden or very hidden in Excel.
	Hidden bool
	// ExternalRefs is set when a formula on the sheet refers to another
	// workbook (a [n] reference).
	ExternalRefs bool
	// NotWorksheet is set for a chart sheet or other sheet that holds no
	// cells.
	NotWorksheet bool

	at map[[2]int]int // (row, col) → index in Cells
}

// ValueKind is what a cell holds.
type ValueKind int

const (
	KindText    ValueKind = iota // text: a shared or inline string, rich text joined, or a formula's text
	KindNumber                   // a number
	KindBool                     // TRUE or FALSE (Number 1 or 0)
	KindDate                     // a number in a date format (Date, and Number the serial)
	KindError                    // an error value (#N/A, #DIV/0!, ...: Text)
	KindNoValue                  // a formula with no saved value (never calculated)
)

// Value is one cell as saved.
type Value struct {
	Row, Col int // 0-based
	Kind     ValueKind
	Text     string    // KindText's text, KindError's code
	Number   float64   // KindNumber, KindDate's serial, KindBool's 1 or 0
	Date     time.Time // KindDate, in UTC
	// Formula is set when the cell holds a formula: its text, without the
	// "=", or "" for a cell sharing another cell's formula.
	Formula    string
	HasFormula bool
}

// Ref is the cell's A1 reference.
func (v Value) Ref() string { return Ref(v.Row, v.Col) }

// String is the value as text: its text, a number's shortest form, a
// date as YYYY-MM-DD (with the time when it has one), TRUE or FALSE, an
// error's code, "" for no saved value.
func (v Value) String() string {
	switch v.Kind {
	case KindNumber:
		return Number(v.Number)
	case KindBool:
		if v.Number != 0 {
			return "TRUE"
		}
		return "FALSE"
	case KindDate:
		if v.Date.Hour() == 0 && v.Date.Minute() == 0 && v.Date.Second() == 0 {
			return v.Date.Format("2006-01-02")
		}
		return v.Date.Format("2006-01-02 15:04:05")
	case KindNoValue:
		return ""
	}
	return v.Text
}

// At is the cell at a 0-based row and column, and whether it was saved.
func (s *BookSheet) At(row, col int) (Value, bool) {
	if s.at == nil {
		s.at = make(map[[2]int]int, len(s.Cells))
		for i, c := range s.Cells {
			s.at[[2]int{c.Row, c.Col}] = i
		}
	}
	i, ok := s.at[[2]int{row, col}]
	if !ok {
		return Value{}, false
	}
	return s.Cells[i], true
}

// ErrNotWorkbook is wrapped by the error for a file that is not an .xlsx
// workbook this reader can open: an encrypted file, an old .xls, anything
// else.
var ErrNotWorkbook = errors.New("not a workbook")

// notWorkbook is the one plain error for a file the reader cannot open.
func notWorkbook(why string) error { return fmt.Errorf("%w: %s", ErrNotWorkbook, why) }

const (
	whyEncrypted = "it is password-protected (encrypted); save it from Excel without a password and use that copy"
	whyXLS       = "it is an old Excel workbook (.xls); save it from Excel as an Excel Workbook (.xlsx) and use that copy"
	whyOther     = "it is not an Excel workbook (.xlsx)"
)

// ReadBook reads the workbook at path, through yamlx.Open, checking its
// size against yamlx.MaxWorkbookBytes first.
func ReadBook(p string) (*Book, error) {
	f, err := yamlx.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	b, err := ReadBookFrom(f, st.Size())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return b, nil
}

// ReadBookFrom reads a workbook of size bytes from r.
func ReadBookFrom(r io.ReaderAt, size int64) (*Book, error) {
	return readBook(r, size, defaultLimits)
}

// bookLimits are the reader's limits (yamlx's, named there); a test may
// read with smaller ones.
type bookLimits struct {
	file, part                  int64
	sheets, cells               int
	names, shared, styles, rels int
}

var defaultLimits = bookLimits{file: yamlx.MaxWorkbookBytes, part: yamlx.MaxWorkbookPartBytes, sheets: yamlx.MaxWorkbookSheets, cells: yamlx.MaxSheetCells,
	names: yamlx.MaxWorkbookNames, shared: yamlx.MaxSharedStrings, styles: yamlx.MaxWorkbookStyles, rels: yamlx.MaxPartRelationships}

// cfbMagic opens an OLE compound file: an old .xls, or an encrypted
// .xlsx (its EncryptedPackage stream inside).
var cfbMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

func readBook(r io.ReaderAt, size int64, lim bookLimits) (*Book, error) {
	if size > lim.file {
		return nil, yamlx.OverLimit("the workbook's size", size, lim.file, "bytes; split it into smaller workbooks")
	}
	head := make([]byte, 8)
	if n, _ := r.ReadAt(head, 0); n < 8 {
		return nil, notWorkbook(whyOther)
	}
	if bytes.Equal(head, cfbMagic) {
		if compoundHas(r, size, "EncryptedPackage") || compoundHas(r, size, "EncryptionInfo") {
			return nil, notWorkbook(whyEncrypted)
		}
		return nil, notWorkbook(whyXLS)
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, notWorkbook(whyOther)
	}
	br := &bookReader{z: z, lim: lim, files: map[string]*zip.File{}}
	for _, f := range z.File {
		br.files[strings.ToLower(f.Name)] = f
		if strings.HasPrefix(strings.ToLower(f.Name), "xl/externallinks/") {
			br.book.ExternalLinks = true
		}
	}
	return br.read()
}

// compoundHas reports whether a compound file's directory names a stream
// called name (its directory entries hold names in UTF-16LE). It scans the
// file in pieces, so it reads at most the file once.
func compoundHas(r io.ReaderAt, size int64, name string) bool {
	var want []byte
	for _, c := range name {
		want = append(want, byte(c), 0)
	}
	const piece = 1 << 20
	buf := make([]byte, piece+len(want))
	for off := int64(0); off < size; off += piece {
		n, _ := r.ReadAt(buf, off)
		if bytes.Contains(buf[:n], want) {
			return true
		}
	}
	return false
}

type bookReader struct {
	z     *zip.Reader
	lim   bookLimits
	files map[string]*zip.File // by lower-case name
	book  Book

	shared  []string
	dateFmt []bool // by cellXfs index: the style is a date format
}

// open opens a part, refusing one whose stated size is over the part
// limit and stopping one that inflates past it whatever it states.
func (br *bookReader) open(name string) (io.ReadCloser, error) {
	f, ok := br.files[strings.ToLower(strings.TrimPrefix(name, "/"))]
	if !ok {
		return nil, fmt.Errorf("the part %s is missing", name)
	}
	if f.UncompressedSize64 > uint64(br.lim.part) {
		return nil, yamlx.OverLimit("the workbook part "+f.Name+"'s size", f.UncompressedSize64, br.lim.part, "bytes; split the workbook")
	}
	rc, err := f.Open()
	if err != nil {
		return nil, notWorkbook(whyOther)
	}
	return &limitedPart{rc: rc, name: f.Name, left: br.lim.part}, nil
}

// partOver is a part over the part limit, or a count over its limit:
// kept whole through the XML decoder, so the message is the limit's.
type partOver struct{ err error }

func (p *partOver) Error() string { return p.err.Error() }
func (p *partOver) Unwrap() error { return p.err }

// xmlErr names the part in a decoding error, except a limit's.
func xmlErr(name string, err error) error {
	var over *partOver
	if errors.As(err, &over) {
		return over.err
	}
	if errors.Is(err, zip.ErrFormat) || errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrAlgorithm) {
		return notWorkbook(fmt.Sprintf("it is damaged (its part %s does not unpack)", name))
	}
	return fmt.Errorf("%s: %w", name, err)
}

// limitedPart stops a part at the part limit with yamlx.OverLimit.
type limitedPart struct {
	rc   io.ReadCloser
	name string
	left int64
	read int64
}

func (l *limitedPart) over() error {
	return &partOver{yamlx.OverLimit("the workbook part "+l.name+"'s size", fmt.Sprintf("more than %d", l.read), l.read, "bytes; split the workbook")}
}

func (l *limitedPart) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, l.over()
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.rc.Read(p)
	l.left -= int64(n)
	l.read += int64(n)
	if err == io.EOF {
		return n, err
	}
	if l.left <= 0 && err == nil {
		// The limit is reached: one more byte means the part is over it.
		var one [1]byte
		if m, _ := l.rc.Read(one[:]); m > 0 {
			return n, l.over()
		}
	}
	return n, err
}

func (l *limitedPart) Close() error { return l.rc.Close() }

// each streams a part's elements, calling fn for each start element with
// its parent's name; fn may decode the element (it then returns true, so
// that its end is not looked for). Callers count what they keep against a
// limit as they go, so that a small part holding millions of repeated
// elements stops at the limit before anything grows to it.
func (br *bookReader) each(name string, fn func(parent string, d *xml.Decoder, se xml.StartElement) (consumed bool, err error)) error {
	rc, err := br.open(name)
	if err != nil {
		return err
	}
	defer rc.Close()
	d := xml.NewDecoder(rc)
	var stack []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return xmlErr(name, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			consumed, err := fn(parent, d, t)
			if err != nil {
				var over *partOver
				if errors.As(err, &over) {
					return err
				}
				return xmlErr(name, err)
			}
			if !consumed {
				stack = append(stack, t.Name.Local)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

// overCount is the error for elements of a kind over their limit:
// yamlx.OverLimit's message, passed on as it is (partOver).
func overCount(what string, limit int, todo string) error {
	return &partOver{yamlx.OverLimit(what, fmt.Sprintf("more than %d", limit), limit, todo)}
}

// attr is a start element's attribute by its local name (and namespace
// space, when given).
func attr(se xml.StartElement, local string, space ...string) string {
	for _, a := range se.Attr {
		if a.Name.Local == local && (len(space) == 0 || a.Name.Space == space[0]) {
			return a.Value
		}
	}
	return ""
}

// rel is a relationship of a part.
type rel struct {
	ID     string
	Type   string
	Target string
}

// rels reads a part's relationships (none when it has no .rels part), at
// most yamlx.MaxPartRelationships.
func (br *bookReader) rels(part string) ([]rel, error) {
	dir, file := path.Split(part)
	name := dir + "_rels/" + file + ".rels"
	if _, ok := br.files[strings.ToLower(name)]; !ok {
		return nil, nil
	}
	var out []rel
	err := br.each(name, func(parent string, _ *xml.Decoder, se xml.StartElement) (bool, error) {
		if se.Name.Local != "Relationship" || parent != "Relationships" {
			return false, nil
		}
		if len(out) >= br.lim.rels {
			return false, overCount("the relationships of "+name, br.lim.rels, "the workbook is damaged or not one Excel saved")
		}
		out = append(out, rel{ID: attr(se, "Id"), Type: attr(se, "Type"), Target: attr(se, "Target")})
		return false, nil
	})
	return out, err
}

// target resolves a relationship's target against the part it is from.
func target(from, t string) string {
	if strings.HasPrefix(t, "/") {
		return strings.TrimPrefix(t, "/")
	}
	return path.Clean(path.Join(path.Dir(from), t))
}

// workbookPart is the main part's name, from the package's relationships
// (xl/workbook.xml when it has none).
func (br *bookReader) workbookPart() (string, error) {
	rs, err := br.rels("")
	if err != nil {
		return "", err
	}
	for _, r := range rs {
		if strings.HasSuffix(r.Type, "/officeDocument") {
			return target("", r.Target), nil
		}
	}
	if _, ok := br.files["xl/workbook.xml"]; ok {
		return "xl/workbook.xml", nil
	}
	return "", notWorkbook(whyOther)
}

func (br *bookReader) read() (*Book, error) {
	wbPart, err := br.workbookPart()
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(strings.ToLower(wbPart), ".xml") {
		return nil, notWorkbook(whyOther) // a binary workbook (.xlsb)
	}
	type sheetEntry struct{ name, state, rid string }
	type nameEntry struct {
		name, formula string
		local         int // -1 for the workbook's own
		hidden        bool
	}
	var sheets []sheetEntry
	var names []nameEntry
	const relNS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	err = br.each(wbPart, func(parent string, d *xml.Decoder, se xml.StartElement) (bool, error) {
		switch {
		case se.Name.Local == "workbookPr" && parent == "workbook":
			br.book.Date1904 = xmlTrue(attr(se, "date1904"))
		case se.Name.Local == "calcPr" && parent == "workbook":
			br.book.ManualCalc = attr(se, "calcMode") == "manual"
		case se.Name.Local == "externalReference" && parent == "externalReferences":
			br.book.ExternalLinks = true
		case se.Name.Local == "sheet" && parent == "sheets":
			if len(sheets) >= br.lim.sheets {
				return false, overCount("the workbook's sheets", br.lim.sheets, "split it into smaller workbooks")
			}
			sheets = append(sheets, sheetEntry{attr(se, "name"), attr(se, "state"), attr(se, "id", relNS)})
		case se.Name.Local == "definedName" && parent == "definedNames":
			if len(names) >= br.lim.names {
				return false, overCount("the workbook's defined names", br.lim.names, "remove names the workbook does not need")
			}
			n := nameEntry{name: attr(se, "name"), local: -1, hidden: xmlTrue(attr(se, "hidden"))}
			if v := attr(se, "localSheetId"); v != "" {
				if k, err := strconv.Atoi(v); err == nil {
					n.local = k
				}
			}
			var body struct {
				Formula string `xml:",chardata"`
			}
			if err := d.DecodeElement(&body, &se); err != nil {
				return true, err
			}
			n.formula = body.Formula
			names = append(names, n)
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		return nil, err
	}
	rs, err := br.rels(wbPart)
	if err != nil {
		return nil, err
	}
	byID := map[string]rel{}
	for _, r := range rs {
		byID[r.ID] = r
		switch {
		case strings.HasSuffix(r.Type, "/sharedStrings"):
			if err := br.readShared(target(wbPart, r.Target)); err != nil {
				return nil, err
			}
		case strings.HasSuffix(r.Type, "/styles"):
			if err := br.readStyles(target(wbPart, r.Target)); err != nil {
				return nil, err
			}
		case strings.HasSuffix(r.Type, "/externalLink"):
			br.book.ExternalLinks = true
		}
	}
	for _, s := range sheets {
		sh := BookSheet{Name: s.name, Hidden: s.state == "hidden" || s.state == "veryHidden"}
		r, ok := byID[s.rid]
		switch {
		case !ok:
			return nil, fmt.Errorf("sheet %s: its part is missing", s.name)
		case strings.HasSuffix(r.Type, "/worksheet"):
			if err := br.readSheet(target(wbPart, r.Target), &sh); err != nil {
				return nil, fmt.Errorf("sheet %s: %w", s.name, err)
			}
		default:
			sh.NotWorksheet = true
		}
		br.book.Sheets = append(br.book.Sheets, sh)
	}
	for _, n := range names {
		dn := DefinedName{Name: n.name, Formula: n.formula, Hidden: n.hidden}
		if n.local >= 0 && n.local < len(br.book.Sheets) {
			sh := &br.book.Sheets[n.local]
			sh.Names = append(sh.Names, dn)
			if externalRef.MatchString(stripQuoted(n.formula)) {
				sh.ExternalRefs = true
			}
			continue
		}
		br.book.Names = append(br.book.Names, dn)
	}
	return &br.book, nil
}

func xmlTrue(s string) bool { return s == "1" || strings.EqualFold(s, "true") }

// richText is a string item: plain (<t>) or runs (<r><t>), the phonetic
// guides (<rPh>) left out.
type richText struct {
	T    *string `xml:"t"`
	Runs []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (r richText) String() string {
	var b strings.Builder
	if r.T != nil {
		b.WriteString(*r.T)
	}
	for _, run := range r.Runs {
		b.WriteString(run.T)
	}
	return b.String()
}

// readShared reads the shared strings, at most yamlx.MaxSharedStrings.
func (br *bookReader) readShared(name string) error {
	return br.each(name, func(parent string, d *xml.Decoder, se xml.StartElement) (bool, error) {
		if se.Name.Local != "si" || parent != "sst" {
			return false, nil
		}
		if len(br.shared) >= br.lim.shared {
			return false, overCount("the workbook's shared strings", br.lim.shared, "split the workbook")
		}
		var si richText
		if err := d.DecodeElement(&si, &se); err != nil {
			return true, err
		}
		br.shared = append(br.shared, si.String())
		return true, nil
	})
}

// builtinDateFmts are the built-in number formats that show a date or a
// time (ECMA-376 18.8.30, with the East Asian ones).
var builtinDateFmts = map[int]bool{14: true, 15: true, 16: true, 17: true, 18: true, 19: true, 20: true, 21: true, 22: true,
	27: true, 28: true, 29: true, 30: true, 31: true, 32: true, 33: true, 34: true, 35: true, 36: true,
	45: true, 46: true, 47: true, 50: true, 51: true, 52: true, 53: true, 54: true, 55: true, 56: true, 57: true, 58: true}

// readStyles reads which cell formats show a date: the number formats and
// the cell formats (cellXfs), each at most yamlx.MaxWorkbookStyles.
func (br *bookReader) readStyles(name string) error {
	custom := map[int]bool{}
	formats := 0
	var xfs []int // each cell format's number format
	err := br.each(name, func(parent string, _ *xml.Decoder, se xml.StartElement) (bool, error) {
		switch {
		case se.Name.Local == "numFmt" && parent == "numFmts":
			if formats >= br.lim.styles {
				return false, overCount("the workbook's number formats", br.lim.styles, "the workbook is damaged or not one Excel saved")
			}
			id, err := strconv.Atoi(attr(se, "numFmtId"))
			if err != nil {
				return false, fmt.Errorf("a number format's id %q is not a number", attr(se, "numFmtId"))
			}
			formats++
			custom[id] = IsDateFormat(attr(se, "formatCode"))
		case se.Name.Local == "xf" && parent == "cellXfs":
			if len(xfs) >= br.lim.styles {
				return false, overCount("the workbook's cell formats", br.lim.styles, "the workbook is damaged or not one Excel saved")
			}
			id, _ := strconv.Atoi(attr(se, "numFmtId")) // absent: General (0)
			xfs = append(xfs, id)
		}
		return false, nil
	})
	if err != nil {
		return err
	}
	br.dateFmt = make([]bool, len(xfs))
	for i, id := range xfs {
		if d, ok := custom[id]; ok {
			br.dateFmt[i] = d
		} else {
			br.dateFmt[i] = builtinDateFmts[id]
		}
	}
	return nil
}

// IsDateFormat reports whether a number format code shows a date or a
// time: a y, m, d, h or s outside quoted text, escapes and brackets (an
// elapsed [h] counts), in its first section.
func IsDateFormat(code string) bool {
	code = strings.SplitN(code, ";", 2)[0]
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch c {
		case '"':
			j := strings.IndexByte(code[i+1:], '"')
			if j < 0 {
				return false
			}
			i += j + 1
		case '\\', '_', '*':
			i++
		case '[':
			j := strings.IndexByte(code[i:], ']')
			if j < 0 {
				return false
			}
			inner := strings.ToLower(code[i+1 : i+j])
			if inner != "" && strings.Trim(inner, "hms") == "" {
				return true // elapsed time: [h], [mm], [ss]
			}
			i += j
		default:
			switch c | 0x20 { // lower case
			case 'y', 'm', 'd', 'h', 's':
				return !strings.EqualFold(strings.TrimSpace(code), "general")
			}
		}
	}
	return false
}

// externalRef is a formula's reference to another workbook: [n] before a
// sheet or name (Excel and LibreOffice write externalLinks so).
var externalRef = regexp.MustCompile(`\[\d+\]`)

// stripQuoted drops a formula's text constants ("...") so that a [1]
// inside one is not taken for a link.
func stripQuoted(f string) string {
	if !strings.Contains(f, `"`) {
		return f
	}
	var b strings.Builder
	in := false
	for _, r := range f {
		if r == '"' {
			in = !in
			continue
		}
		if !in {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// sheetCell is a <c> element.
type sheetCell struct {
	R string `xml:"r,attr"`
	S int    `xml:"s,attr"`
	T string `xml:"t,attr"`
	F *struct {
		Text string `xml:",chardata"`
	} `xml:"f"`
	V  *string  `xml:"v"`
	IS richText `xml:"is"`
}

// readCell reads a <c> element by its tokens (faster than DecodeElement,
// which reflects for each cell): its attributes, its formula, its saved
// value and an inline string's text (the runs joined, phonetic guides left
// out).
func readCell(d *xml.Decoder, se xml.StartElement) (sheetCell, error) {
	var c sheetCell
	for _, a := range se.Attr {
		switch a.Name.Local {
		case "r":
			c.R = a.Value
		case "t":
			c.T = a.Value
		case "s":
			n, err := strconv.Atoi(a.Value)
			if err != nil {
				return c, fmt.Errorf("a cell's style %q is not a number", a.Value)
			}
			c.S = n
		}
	}
	var stack []string
	var f, v, is strings.Builder
	for {
		tok, err := d.Token()
		if err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return c, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, t.Name.Local)
			switch {
			case len(stack) == 1 && t.Name.Local == "f":
				c.F = &struct {
					Text string `xml:",chardata"`
				}{}
			case len(stack) == 1 && t.Name.Local == "v":
				empty := ""
				c.V = &empty
			}
		case xml.EndElement:
			if len(stack) == 0 {
				if c.F != nil {
					c.F.Text = f.String()
				}
				if c.V != nil {
					val := v.String()
					c.V = &val
				}
				text := is.String()
				c.IS.T = &text
				return c, nil
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			switch {
			case len(stack) == 1 && stack[0] == "f":
				f.Write(t)
			case len(stack) == 1 && stack[0] == "v":
				v.Write(t)
			case len(stack) >= 2 && stack[0] == "is" && stack[len(stack)-1] == "t" &&
				(len(stack) == 2 || (len(stack) == 3 && stack[1] == "r")):
				is.Write(t)
			}
		}
	}
}

func (br *bookReader) readSheet(name string, sh *BookSheet) error {
	rc, err := br.open(name)
	if err != nil {
		return err
	}
	defer rc.Close()
	d := xml.NewDecoder(rc)
	row, col := -1, -1
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return xmlErr(name, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "row":
			row, col = row+1, -1
			for _, a := range se.Attr {
				if a.Name.Local == "r" {
					n, err := strconv.Atoi(a.Value)
					if err != nil || n < 1 {
						return fmt.Errorf("a row's number %q is not a row", a.Value)
					}
					row = n - 1
				}
			}
		case "c":
			c, err := readCell(d, se)
			if err != nil {
				return xmlErr(name, err)
			}
			col++
			if c.R != "" {
				r, k, err := ParseRef(c.R)
				if err != nil {
					return err
				}
				row, col = r, k
			}
			if row < 0 {
				row = 0
			}
			v, keep, err := br.value(c, row, col)
			if err != nil {
				return fmt.Errorf("cell %s: %w", Ref(row, col), err)
			}
			if !keep {
				continue
			}
			if len(sh.Cells) >= br.lim.cells {
				return yamlx.OverLimit("the sheet's cells", fmt.Sprintf("more than %d", br.lim.cells), br.lim.cells, "split the sheet")
			}
			if v.HasFormula && externalRef.MatchString(stripQuoted(v.Formula)) {
				sh.ExternalRefs = true
			}
			sh.Cells = append(sh.Cells, v)
		}
	}
	sort.SliceStable(sh.Cells, func(i, j int) bool {
		a, b := sh.Cells[i], sh.Cells[j]
		return a.Row < b.Row || (a.Row == b.Row && a.Col < b.Col)
	})
	return nil
}

// value is a cell's saved value; keep is false for a blank cell (a style
// and nothing else).
func (br *bookReader) value(c sheetCell, row, col int) (Value, bool, error) {
	v := Value{Row: row, Col: col}
	if c.F != nil {
		v.HasFormula, v.Formula = true, c.F.Text
	}
	val := ""
	if c.V != nil {
		val = *c.V
	}
	switch c.T {
	case "s":
		if c.V == nil {
			return v, false, nil
		}
		i, err := strconv.Atoi(strings.TrimSpace(val))
		if err != nil || i < 0 || i >= len(br.shared) {
			return v, false, fmt.Errorf("shared string %q is not in the workbook", val)
		}
		v.Kind, v.Text = KindText, br.shared[i]
	case "inlineStr":
		v.Kind, v.Text = KindText, c.IS.String()
	case "str":
		if c.V == nil {
			if !v.HasFormula {
				return v, false, nil
			}
			v.Kind = KindNoValue
			break
		}
		v.Kind, v.Text = KindText, val
	case "b":
		if c.V == nil {
			return br.noValue(v)
		}
		v.Kind = KindBool
		if strings.TrimSpace(val) == "1" || strings.EqualFold(strings.TrimSpace(val), "true") {
			v.Number = 1
		}
	case "e":
		if c.V == nil {
			return br.noValue(v)
		}
		v.Kind, v.Text = KindError, strings.TrimSpace(val)
	case "d":
		if c.V == nil {
			return br.noValue(v)
		}
		t, err := parseISODate(strings.TrimSpace(val))
		if err != nil {
			return v, false, err
		}
		v.Kind, v.Date = KindDate, t
		v.Number = br.serial(t)
	case "", "n":
		if c.V == nil || strings.TrimSpace(val) == "" {
			return br.noValue(v)
		}
		x, err := yamlx.ParseFinite(strings.TrimSpace(val))
		if err != nil {
			return v, false, err
		}
		v.Kind, v.Number = KindNumber, x
		if c.S >= 0 && c.S < len(br.dateFmt) && br.dateFmt[c.S] {
			t, ok := br.date(x)
			if ok {
				v.Kind, v.Date = KindDate, t
			}
		}
	default:
		return v, false, fmt.Errorf("its type %q is not one this reader knows", c.T)
	}
	return v, true, nil
}

// noValue is a cell with no saved value: a formula never calculated, or
// a blank.
func (br *bookReader) noValue(v Value) (Value, bool, error) {
	if !v.HasFormula {
		return v, false, nil
	}
	v.Kind = KindNoValue
	return v, true, nil
}

// date is a date serial's date in the workbook's date system. In the 1900
// system serial 60 is Excel's 1900-02-29, which never was; serials before
// it count from 1899-12-31, after it from 1899-12-30.
func (br *bookReader) date(x float64) (time.Time, bool) {
	if x < 0 || x > 2958465 { // 9999-12-31
		return time.Time{}, false
	}
	days := math.Floor(x)
	frac := x - days
	var base time.Time
	switch {
	case br.book.Date1904:
		base = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	case days < 61:
		base = time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	default:
		base = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	}
	t := base.AddDate(0, 0, int(days))
	secs := math.Round(frac * 86400)
	return t.Add(time.Duration(secs) * time.Second), true
}

// serial is a date's serial in the workbook's date system (date's inverse).
func (br *bookReader) serial(t time.Time) float64 {
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	frac := float64(t.Sub(day)) / float64(24*time.Hour)
	var base time.Time
	switch {
	case br.book.Date1904:
		base = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	case day.Before(time.Date(1900, 3, 1, 0, 0, 0, 0, time.UTC)):
		base = time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC)
	default:
		base = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	}
	return math.Round(day.Sub(base).Hours()/24) + frac
}

func parseISODate(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("date %q is not an ISO 8601 date", s)
}

// refRE is an A1 reference, $ signs allowed.
var refRE = regexp.MustCompile(`^\$?([A-Za-z]{1,3})\$?([0-9]{1,7})$`)

// ParseRef is an A1 reference's 0-based row and column.
func ParseRef(ref string) (row, col int, err error) {
	m := refRE.FindStringSubmatch(strings.TrimSpace(ref))
	if m == nil {
		return 0, 0, fmt.Errorf("%q is not a cell reference", ref)
	}
	for _, c := range strings.ToUpper(m[1]) {
		col = col*26 + int(c-'A'+1)
	}
	row, _ = strconv.Atoi(m[2])
	if row < 1 {
		return 0, 0, fmt.Errorf("%q is not a cell reference", ref)
	}
	return row - 1, col - 1, nil
}
