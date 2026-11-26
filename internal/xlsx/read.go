package xlsx

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Contents are the cells of a workbook this package wrote, read back for
// the tests and the golden cell dump (Dump). It reads this package's own
// output only: inline strings, numbers and formulas, no shared strings.
type Contents struct {
	AmountFormat string
	Sheets       []SheetContents
}

// SheetContents are one sheet's cells, in the order written, and its
// merged ranges.
type SheetContents struct {
	Name   string
	Cells  []CellContents
	Merges []string
}

// CellContents is one cell as written.
type CellContents struct {
	Ref     string
	Text    string
	Number  float64
	IsNum   bool
	Formula string // without its "="
	Style   StyleID
}

// Cell returns the cell at ref, and whether the sheet has it.
func (s *SheetContents) Cell(ref string) (CellContents, bool) {
	for _, c := range s.Cells {
		if c.Ref == ref {
			return c, true
		}
	}
	return CellContents{}, false
}

// Sheet returns the sheet named name, or nil.
func (c *Contents) Sheet(name string) *SheetContents {
	for i := range c.Sheets {
		if c.Sheets[i].Name == name {
			return &c.Sheets[i]
		}
	}
	return nil
}

// ReadFile reads the workbook at path (ReadContents).
func ReadFile(path string) (*Contents, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	c, err := ReadContents(f, st.Size())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// ReadContents reads a workbook this package wrote.
func ReadContents(r io.ReaderAt, size int64) (*Contents, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	part := func(name string, v any) error {
		f, err := z.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := xml.NewDecoder(f).Decode(v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := part("xl/workbook.xml", &wb); err != nil {
		return nil, err
	}
	var st struct {
		NumFmts []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
	}
	if err := part("xl/styles.xml", &st); err != nil {
		return nil, err
	}
	out := &Contents{}
	for _, f := range st.NumFmts {
		if f.ID == amountFmtID {
			out.AmountFormat = f.Code
		}
	}
	for i, s := range wb.Sheets {
		var ws struct {
			Rows []struct {
				Cells []struct {
					R  string `xml:"r,attr"`
					S  int    `xml:"s,attr"`
					T  string `xml:"t,attr"`
					F  string `xml:"f"`
					V  string `xml:"v"`
					IS string `xml:"is>t"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
			Merges []struct {
				Ref string `xml:"ref,attr"`
			} `xml:"mergeCells>mergeCell"`
		}
		if err := part(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), &ws); err != nil {
			return nil, err
		}
		sc := SheetContents{Name: s.Name}
		for _, row := range ws.Rows {
			for _, c := range row.Cells {
				cc := CellContents{Ref: c.R, Style: StyleID(c.S), Formula: c.F}
				switch {
				case c.T == "inlineStr":
					cc.Text = c.IS
				case c.V != "":
					x, err := yamlx.ParseFinite(c.V)
					if err != nil {
						return nil, fmt.Errorf("sheet %s, cell %s: %w", s.Name, c.R, err)
					}
					cc.Number, cc.IsNum = x, true
				}
				sc.Cells = append(sc.Cells, cc)
			}
		}
		for _, m := range ws.Merges {
			sc.Merges = append(sc.Merges, m.Ref)
		}
		out.Sheets = append(out.Sheets, sc)
	}
	return out, nil
}

// Dump is the cells as text, one line each ("sheet!cell = value | formula |
// style"), then the merged ranges: the golden subset compares it in place
// of the zip's bytes, so that a difference is readable. Blank styled cells
// are left out.
func (c *Contents) Dump() string {
	var b strings.Builder
	fmt.Fprintf(&b, "amount format = %s\n", c.AmountFormat)
	for _, s := range c.Sheets {
		for _, cell := range s.Cells {
			var v string
			switch {
			case cell.IsNum:
				v = strconv.FormatFloat(cell.Number, 'f', -1, 64)
			case cell.Text != "":
				v = strconv.Quote(cell.Text)
			default:
				continue
			}
			fmt.Fprintf(&b, "%s!%s = %s | %s | %s\n", s.Name, cell.Ref, v, cell.Formula, cell.Style.Name())
		}
		for _, m := range s.Merges {
			fmt.Fprintf(&b, "%s!%s merged\n", s.Name, m)
		}
	}
	return b.String()
}
