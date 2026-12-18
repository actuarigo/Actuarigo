package tablebook

import (
	"slices"
	"testing"
)

// The fingerprint of every fixture and shipped table is the same before
// and after a trip through a workbook written and read back, and again
// after the table read back is written as a file and parsed; a changed
// rate or a changed column name changes it, a changed header line does
// not.
func TestRowsSHA256(t *testing.T) {
	files := shipped(t)
	for _, l := range layouts {
		if !slices.Contains(files, l.file) {
			files = append(files, l.file)
		}
	}
	var entries []Entry
	var tables []*Table
	for _, f := range files {
		tb, _ := readTable(t, f)
		entries = append(entries, Entry{Table: tb, File: f})
		tables = append(tables, tb)
	}
	wb := throughWorkbook(t, entries)
	seen := map[string]string{}
	for i, f := range files {
		want := RowsSHA256(tables[i])
		if len(want) != 64 {
			t.Fatalf("%s: %q is not a SHA-256 in hex", f, want)
		}
		if other, ok := seen[want]; ok && !sameRows(tables[i], tables[slices.Index(files, other)]) {
			t.Errorf("%s and %s share a fingerprint", f, other)
		}
		seen[want] = f
		back := wb.Tabs[i].Table
		if back == nil {
			t.Fatalf("%s: %v", f, wb.Tabs[i].Err)
		}
		if got := RowsSHA256(back); got != want {
			t.Errorf("%s: read back from its tab %s, want %s", f, got, want)
		}
		out, err := back.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		again, err := ParseTable(out)
		if err != nil {
			t.Fatal(err)
		}
		if got := RowsSHA256(again); got != want {
			t.Errorf("%s: written back as a file %s, want %s", f, got, want)
		}
	}

	tb, _ := readTable(t, "testdata/tableindex/lapse_age_policy_year.csv")
	base := RowsSHA256(tb)
	named := *tb
	named.Metadata.Name, named.Notes = "Another name", []string{"a note"}
	if RowsSHA256(&named) != base {
		t.Error("a header line or a note changed the fingerprint")
	}
	edited := *tb
	edited.Rows = slices.Clone(tb.Rows)
	edited.Rows[0] = slices.Clone(tb.Rows[0])
	edited.Rows[0][len(edited.Rows[0])-1] = "0.123456"
	if RowsSHA256(&edited) == base {
		t.Error("a changed rate kept the fingerprint")
	}
	renamed := *tb
	renamed.Header = slices.Clone(tb.Header)
	renamed.Header[len(renamed.Header)-1] = "value"
	if RowsSHA256(&renamed) == base {
		t.Error("a renamed column kept the fingerprint")
	}
	// Numbers spelled otherwise (0.010, 1E-2) are the same number.
	a := &Table{Header: []string{"issue_age", "rate"}, Rows: [][]string{{"35", "0.010"}, {"36", "1E-2"}}}
	b := &Table{Header: []string{"issue_age", "rate"}, Rows: [][]string{{"35", "0.01"}, {"36", "0.01"}}}
	if RowsSHA256(a) != RowsSHA256(b) {
		t.Error("the same numbers spelled otherwise have different fingerprints")
	}
}

func sameRows(a, b *Table) bool {
	return sameValues(a, b) == ""
}
