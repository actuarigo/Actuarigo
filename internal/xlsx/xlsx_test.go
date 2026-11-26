package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func sample() *Workbook {
	return &Workbook{Sheets: []*Sheet{{
		Name:      "Income statement",
		ColWidths: []float64{58, 13, 13},
		Rows: [][]Cell{
			{{Text: "Title", Style: Title, Merge: 2}},
			{},
			{{Text: "Premiums", Style: ItemLabelIndent}, {Number: 1234.5, IsNum: true, Style: Amount}, {Number: -0.0, IsNum: true, Style: Amount}},
			{{Text: "Other", Style: ItemLabelIndent}, {Number: 1e-7, IsNum: true, Style: Amount}, {Number: 2, IsNum: true, Style: Amount}},
			{{Text: "Total", Style: TotalLabel}, {Number: 1234.5000001, IsNum: true, Formula: "=SUM(B3:B4)", Style: TotalAmount}, {Number: 2, IsNum: true, Formula: "C3+C4", Style: TotalAmount}},
			{{Text: `A & B < C > D "E" 'F'` + "\x01\x1f tab\tnewline\n", Style: Footnote}},
		},
		FreezeRow: 2, FreezeCol: 1,
		Print: PrintSetup{Landscape: true, FitHeight: 1, RepeatRows: 2, RepeatCols: 1, Footer: "Page &P of &N"},
	}, {
		Name: "Notes",
		Rows: [][]Cell{{{Text: "Key", Style: NoteKey}, {Text: "Value", Style: NoteValue}}},
	}}}
}

func write(t *testing.T, w *Workbook) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := w.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDeterministic(t *testing.T) {
	a, b := write(t, sample()), write(t, sample())
	if !bytes.Equal(a, b) {
		t.Fatal("the same workbook written twice gave different bytes")
	}
	z, err := zip.NewReader(bytes.NewReader(a), int64(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		if f.Method != zip.Deflate {
			t.Errorf("%s is not deflated", f.Name)
		}
		if y, m, d := f.Modified.Date(); y != 1980 || m != 1 || d != 1 || f.Modified.Hour() != 0 || f.Modified.Minute() != 0 || f.Modified.Second() != 0 {
			t.Errorf("%s is dated %v", f.Name, f.Modified)
		}
	}
	want := "[Content_Types].xml _rels/.rels docProps/app.xml xl/workbook.xml xl/_rels/workbook.xml.rels xl/styles.xml xl/worksheets/sheet1.xml xl/worksheets/sheet2.xml"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("entries %s, want %s", got, want)
	}
}

// Every part is well-formed XML, and every part but the content types and
// the relationships is listed in [Content_Types].xml.
func TestPartsWellFormedAndListed(t *testing.T) {
	data := write(t, sample())
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		parts[f.Name] = string(b)
		d := xml.NewDecoder(bytes.NewReader(b))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Errorf("%s is not well-formed: %v", f.Name, err)
				break
			}
		}
	}
	ct := parts["[Content_Types].xml"]
	for name := range parts {
		if name == "[Content_Types].xml" || strings.HasSuffix(name, ".rels") {
			continue
		}
		if !strings.Contains(ct, `PartName="/`+name+`"`) {
			t.Errorf("%s is not listed in [Content_Types].xml", name)
		}
	}
	if strings.Contains(strings.Join(keys(parts), " "), "core.xml") {
		t.Error("docProps/core.xml is written (it carries timestamps)")
	}
	if !strings.Contains(parts["docProps/app.xml"], "<Application>Actuarigo</Application>") {
		t.Error("docProps/app.xml does not name Actuarigo")
	}
	s := parts["xl/worksheets/sheet1.xml"]
	for _, want := range []string{`<mergeCells count="1"><mergeCell ref="A1:C1"/></mergeCells>`, `<f>SUM(B3:B4)</f>`, `<f>C3+C4</f>`,
		`state="frozen"`, `orientation="landscape"`, `fitToHeight="1"`, `&amp;CPage &amp;P of &amp;N`} {
		if !strings.Contains(s, want) {
			t.Errorf("sheet1.xml has no %s", want)
		}
	}
	if !strings.Contains(parts["xl/workbook.xml"], `&apos;Income statement&apos;!$A:$A,&apos;Income statement&apos;!$1:$2`) {
		t.Errorf("workbook.xml has no print titles: %s", parts["xl/workbook.xml"])
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestSheetNames(t *testing.T) {
	for _, name := range []string{"", strings.Repeat("x", 32), "a/b", "a[b]", "a:b", "a*b", "a?b", `a\b`, "'quoted'"} {
		w := &Workbook{Sheets: []*Sheet{{Name: name}}}
		if err := w.Write(io.Discard); err == nil {
			t.Errorf("sheet name %q is accepted", name)
		}
	}
	if err := (&Workbook{Sheets: []*Sheet{{Name: strings.Repeat("x", 31)}}}).Write(io.Discard); err != nil {
		t.Errorf("a 31-character name is refused: %v", err)
	}
	if err := (&Workbook{Sheets: []*Sheet{{Name: "A"}, {Name: "a"}}}).Write(io.Discard); err == nil {
		t.Error("two sheets of the same name are accepted")
	}
}

func TestEscapeRoundTrip(t *testing.T) {
	data := write(t, sample())
	c, err := ReadContents(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	cell, ok := c.Sheet("Income statement").Cell("A6")
	if !ok {
		t.Fatal("no A6")
	}
	if want := `A & B < C > D "E" 'F' tab` + "\t" + "newline\n"; cell.Text != want {
		t.Errorf("text read back %q, want %q", cell.Text, want)
	}
	if got := Escape("a&<>\"'\x00\x07\r\t\n"); got != "a&amp;&lt;&gt;&quot;&apos;\t\n" {
		t.Errorf("Escape = %q", got)
	}
}

func TestNegativeZero(t *testing.T) {
	data := write(t, sample())
	z, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	for _, f := range z.File {
		if f.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		r.Close()
		if strings.Contains(string(b), "<v>-0</v>") || !strings.Contains(string(b), `<c r="C3" s="10"><v>0</v></c>`) {
			t.Errorf("−0 is not written as 0: %s", b)
		}
	}
	if Number(-0.0) != "0" || Number(1234.5) != "1234.5" {
		t.Errorf("Number(-0) = %s, Number(1234.5) = %s", Number(-0.0), Number(1234.5))
	}
}

func TestMergeAndDump(t *testing.T) {
	data := write(t, sample())
	c, err := ReadContents(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	s := c.Sheet("Income statement")
	if len(s.Merges) != 1 || s.Merges[0] != "A1:C1" {
		t.Errorf("merges %v, want [A1:C1]", s.Merges)
	}
	d := c.Dump()
	for _, want := range []string{
		"amount format = " + FormatThousands,
		`Income statement!A1 = "Title" |  | title`,
		"Income statement!B5 = 1234.5000001 | SUM(B3:B4) | total_amount",
		"Income statement!A1:C1 merged",
		`Notes!B1 = "Value" |  | note_value`,
	} {
		if !strings.Contains(d, want+"\n") {
			t.Errorf("dump has no line %q:\n%s", want, d)
		}
	}
}

func TestNonFinite(t *testing.T) {
	w := &Workbook{Sheets: []*Sheet{{Name: "S", Rows: [][]Cell{{{Number: 1 / zero(), IsNum: true}}}}}}
	if err := w.Write(io.Discard); err == nil {
		t.Error("an infinite number is written")
	}
}

func zero() float64 { return 0 }

func TestColName(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 27: "AB", 701: "ZZ", 702: "AAA"} {
		if got := ColName(i); got != want {
			t.Errorf("ColName(%d) = %s, want %s", i, got, want)
		}
	}
}
