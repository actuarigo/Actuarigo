package tablebook

import (
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/internal/xlsx"
)

// Entry is one table to write as a tab.
type Entry struct {
	Table *Table
	// File is the table's file name (or path): its stem names the tab
	// when the table has no name.
	File string
	// Names are defined names the tab carries, scoped to it (XL2a's record
	// of the model file a tab came from, P6); hidden as given.
	Names []xlsx.DefinedName
}

// WriteWorkbook writes the tables as a workbook, one tab each, in the
// order given.
func WriteWorkbook(w io.Writer, entries []Entry) error {
	if len(entries) == 0 {
		return errors.New("there are no tables to write")
	}
	taken := map[string]bool{}
	wb := &xlsx.Workbook{}
	for _, e := range entries {
		name := SheetName(e.Table.Metadata.Name, e.File, taken)
		s, err := WriteTab(e.Table, name)
		if err != nil {
			return fmt.Errorf("table %s: %w", name, err)
		}
		s.Names = e.Names
		wb.Sheets = append(wb.Sheets, s)
	}
	return wb.Write(w)
}

// maxSheetName is a sheet name's most characters (xlsx.CheckSheetName).
const maxSheetName = 31

// SheetName is a valid, unused sheet name for a table: its name with
// []:*?/\ as spaces, cut to 31 characters (the file name's stem when the
// name is blank, "Table" when both are); a name taken (any case) gets
// " (2)", " (3)" within the cut. It marks the name taken.
func SheetName(name, file string, taken map[string]bool) string {
	base := clean(name)
	if base == "" {
		stem := path.Base(strings.ReplaceAll(file, `\`, "/"))
		base = clean(strings.TrimSuffix(stem, path.Ext(stem)))
	}
	if base == "" {
		base = "Table"
	}
	out := cut(base, maxSheetName)
	for n := 2; taken[strings.ToLower(out)]; n++ {
		suffix := " (" + strconv.Itoa(n) + ")"
		out = cut(base, maxSheetName-utf8.RuneCountInString(suffix)) + suffix
	}
	taken[strings.ToLower(out)] = true
	return out
}

// clean makes text a sheet name's: []:*?/\ and control characters as
// spaces, no apostrophe at either end, spaces trimmed.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) || r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	return strings.Trim(strings.TrimSpace(s), "'")
}

// cut is s cut to n characters, without a trailing space or apostrophe.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimRight(string(r), " '")
}

// Tab is one tab of a workbook read back.
type Tab struct {
	Sheet string
	// Table is the tab's table, nil when Err says why there is none:
	// ErrNotTableTab, or a *CellError refusing it.
	Table *Table
	Err   error
	// Names are the tab's own defined names (P6's record, when XL2a wrote
	// it and the tool that saved the workbook kept it).
	Names []xlsx.DefinedName
	// ExternalRefs is set when a formula on the tab pulls from another
	// workbook.
	ExternalRefs bool
}

// Workbook is a workbook of tables read back: each tab, in workbook order,
// and the facts Excel can hide (D12).
type Workbook struct {
	Tabs []Tab
	// ManualCalc: the workbook was saved with calculation set to manual.
	ManualCalc bool
	// ExternalLinks: the workbook links to other workbooks.
	ExternalLinks bool
}

// ReadWorkbook reads the workbook at path (xlsx.ReadBook: through
// yamlx.Open, under its limits) into its tabs.
func ReadWorkbook(p string) (*Workbook, error) {
	b, err := xlsx.ReadBook(p)
	if err != nil {
		return nil, err
	}
	return tabsOf(b), nil
}

// ReadWorkbookFrom reads a workbook of size bytes from r into its tabs.
func ReadWorkbookFrom(r io.ReaderAt, size int64) (*Workbook, error) {
	b, err := xlsx.ReadBookFrom(r, size)
	if err != nil {
		return nil, err
	}
	return tabsOf(b), nil
}

func tabsOf(b *xlsx.Book) *Workbook {
	out := &Workbook{ManualCalc: b.ManualCalc, ExternalLinks: b.ExternalLinks}
	for i := range b.Sheets {
		s := &b.Sheets[i]
		tab := Tab{Sheet: s.Name, Names: s.Names, ExternalRefs: s.ExternalRefs}
		tab.Table, tab.Err = ReadTab(s)
		out.Tabs = append(out.Tabs, tab)
	}
	return out
}
