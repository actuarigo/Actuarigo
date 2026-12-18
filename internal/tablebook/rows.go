package tablebook

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/xlsx"
)

// RowsSHA256 is the fingerprint of a table's header and rows (P6): the
// SHA-256, in hex, of them as a tab gives them back, so a table file and
// the same table exported and read back unchanged have the same one. The
// rows are taken in ReadTab's normalized form (WriteTab then ReadTab, in
// memory): numbers in their shortest decimal form, column names through
// the tab's words, a grid's rows in its order. A table a tab cannot hold
// as it is (a cell too long, text in an index) is hashed as it stands.
// Only the header and rows count: the header lines and notes do not.
func RowsSHA256(t *Table) string {
	return rowsSHA256(t, nil)
}

// ProtectedRowsSHA256 is the model-side fingerprint for overwrite checks.
// Numeric rates keep the workbook fingerprint's normalization, but a policy
// text key such as plan_code retains its spelling even when it looks numeric.
// An older workbook fingerprint (workbookRows) remains valid if it retained
// all of the actual text key values.
func ProtectedRowsSHA256(t *Table, workbookRows string) string {
	textColumns := TextKeyColumns(t.Header)
	if textColumns == nil {
		return workbookRows
	}
	for _, row := range t.Rows {
		for i, value := range row {
			if textColumns[i] {
				if n, ok := asNumber(value); ok && numberText(n) != value {
					return rowsSHA256(t, textColumns)
				}
			}
		}
	}
	return workbookRows
}

// TextKeyColumns marks the header's policy text key columns (a built-in
// in-force field that is not an index, such as plan_code): their cells are
// identifiers, kept as written. Nil when the header has none.
func TextKeyColumns(header []string) []bool {
	var textColumns []bool
	for i, name := range header {
		field, builtin, _ := assumptions.RateTableField(name)
		if !builtin || assumptions.IsTableIndex(field) {
			continue
		}
		if textColumns == nil {
			textColumns = make([]bool, len(header))
		}
		textColumns[i] = true
	}
	return textColumns
}

func rowsSHA256(t *Table, textColumns []bool) string {
	header, rows := t.Header, t.Rows
	if s, err := writeTab(t, "Table", textColumns); err == nil {
		if back, err := ReadTab(bookSheet(s)); err == nil {
			header, rows = back.Header, back.Rows
		}
	}
	h := sha256.New()
	w := csv.NewWriter(h)
	w.Write(header)
	for _, r := range rows {
		w.Write(r)
	}
	w.Flush()
	return hex.EncodeToString(h.Sum(nil))
}

// bookSheet is a written sheet's cells as the workbook reader gives them
// back: a number as a number, text as text, a blank cell left out.
func bookSheet(s *xlsx.Sheet) *xlsx.BookSheet {
	out := &xlsx.BookSheet{Name: s.Name}
	for r, row := range s.Rows {
		for c, x := range row {
			switch {
			case x.IsNum:
				out.Cells = append(out.Cells, xlsx.Value{Row: r, Col: c, Kind: xlsx.KindNumber, Number: x.Number})
			case x.Text != "":
				out.Cells = append(out.Cells, xlsx.Value{Row: r, Col: c, Kind: xlsx.KindText, Text: x.Text})
			}
		}
	}
	return out
}
