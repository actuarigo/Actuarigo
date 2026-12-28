package yamlx

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

// readMeta reads a table's header lines and its body (the CSV after them).
func readMeta(t *testing.T, text string) (TableMetadata, string) {
	t.Helper()
	m, body, _, err := TableMetadataReader(strings.NewReader(text))
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	b, _ := io.ReadAll(body)
	return m, string(b)
}

// CL4a: a table with no kind line, a blank one or a word not on the list is
// "other", never an error; the list's words in any case are themselves.
func TestTableKindNeverAnError(t *testing.T) {
	for _, c := range []struct{ lines, kind, or string }{
		{"", "", TableKindOther},
		{"# kind:\n", "", TableKindOther},
		{"# kind:   \n", "", TableKindOther},
		{"# kind: rubbish\n", TableKindOther, TableKindOther},
		{"# kind: Mortality\n", TableKindMortality, TableKindMortality},
		{"# kind: mortality_improvement\n", TableKindImprovement, TableKindImprovement},
		{"# kind: MORTALITY  IMPROVEMENT\n", TableKindImprovement, TableKindImprovement},
		{"# kind: other\n", TableKindOther, TableKindOther},
	} {
		m, body := readMeta(t, "# actuarigo table: 1\n# name: x\n"+c.lines+"age,rate\n0,0\n")
		if m.Kind != c.kind || m.KindOrOther() != c.or {
			t.Errorf("%q: kind %q (or %q), want %q (%q)", c.lines, m.Kind, m.KindOrOther(), c.kind, c.or)
		}
		if body != "age,rate\n0,0\n" {
			t.Errorf("%q: body %q", c.lines, body)
		}
	}
	for _, k := range TableKinds {
		if TableKindOf(k) != k {
			t.Errorf("%q reads as %q", k, TableKindOf(k))
		}
	}
}

// The for line is free text; the table date a date, written back as
// YYYY-MM-DD; a date that is none is refused, as any header value outside
// its choices is.
func TestTableForAndDate(t *testing.T) {
	m, _ := readMeta(t, "# actuarigo table: 1\n# for: VM-20, life\n# table_date: 2015/07/01\nage,rate\n")
	if m.For != "VM-20, life" || m.TableDate != "2015-07-01" {
		t.Fatalf("%+v", m)
	}
	if _, _, _, err := TableMetadataReader(strings.NewReader("# actuarigo table: 1\n# table date: July 2015\nage,rate\n")); err == nil {
		t.Fatal("a table date that is no date was read")
	}
}

// WriteTo writes the tags and the date only when given, and what it
// writes reads back as written.
func TestTableTagsWritten(t *testing.T) {
	var none bytes.Buffer
	if _, err := (TableMetadata{Name: "x", Source: "y", Units: TableUnitRate}).WriteTo(&none); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"# kind", "# for", "# table date"} {
		if strings.Contains(none.String(), line) {
			t.Errorf("a table with no tags writes %q:\n%s", line, none.String())
		}
	}
	want := TableMetadata{Name: "2015 VBT, age nearest birthday", Kind: TableKindMortality, For: "life", Source: "SOA", TableDate: "2015-07-01", Units: TableUnitRate}
	var b bytes.Buffer
	if _, err := (TableMetadata{Name: want.Name, Kind: "Mortality", For: " life ", Source: "SOA", TableDate: "2015/07/01", Units: TableUnitRate}).WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	got, _ := readMeta(t, b.String()+"age,rate\n")
	if got != want {
		t.Fatalf("read back %+v, want %+v from\n%s", got, want, b.String())
	}
	if !strings.Contains(b.String(), "# kind: mortality\n# for: life\n# source: SOA\n# table date: 2015-07-01\n") {
		t.Errorf("written:\n%s", b.String())
	}
}

// Step 0 (CL4a): a table with the new header lines as Excel writes it back
// when opened and saved as CSV (CSV UTF-8: a byte-order mark and \r\n line
// endings; a header line holding a comma is two cells, joined by the comma
// again) still reads, tags and all.
func TestTableTagsAfterExcel(t *testing.T) {
	text := "\ufeff# actuarigo table: 1\r\n# name: 1980 CSO, age last birthday\r\n# kind: mortality\r\n# for: life\r\n# source: SOA\r\n# table date: 2015-07-01\r\n# units: rate\r\n# between rows: step\r\n# past last row: hold\r\n# past last column: hold\r\nsex,attained_age,rate\r\nM,0,0.001\r\n"
	m, body := readMeta(t, text)
	want := TableMetadata{Name: "1980 CSO, age last birthday", Kind: TableKindMortality, For: "life", Source: "SOA", TableDate: "2015-07-01", Units: TableUnitRate, Between: "step", PastLastRow: "hold", PastLastColumn: "hold"}
	if m != want {
		t.Fatalf("read %+v, want %+v", m, want)
	}
	if body != "sex,attained_age,rate\r\nM,0,0.001\r\n" {
		t.Errorf("body %q", body)
	}
}

// XL1a: "# prescribed: yes" sets Prescribed; no, a blank or no line leaves
// it false; anything else is refused. WriteTo writes the line only when
// set, after the table date, and it reads back.
func TestTablePrescribed(t *testing.T) {
	for lines, want := range map[string]bool{"": false, "# prescribed:\n": false, "# prescribed: no\n": false, "# prescribed: yes\n": true, "# prescribed: YES \n": true, "# Prescribed: Yes\n": true} {
		m, _ := readMeta(t, "# actuarigo table: 1\n# name: x\n"+lines+"age,rate\n")
		if m.Prescribed != want {
			t.Errorf("%q: prescribed %v, want %v", lines, m.Prescribed, want)
		}
	}
	if _, _, _, err := TableMetadataReader(strings.NewReader("# actuarigo table: 1\n# prescribed: maybe\nage,rate\n")); err == nil || !strings.Contains(err.Error(), "yes or no") {
		t.Errorf("prescribed: maybe: %v", err)
	}
	var b bytes.Buffer
	if _, err := (TableMetadata{Name: "x", Source: "y"}).WriteTo(&b); err != nil || strings.Contains(b.String(), "prescribed") {
		t.Errorf("a table not prescribed writes %q (%v)", b.String(), err)
	}
	b.Reset()
	in := TableMetadata{Name: "x", Source: "y", TableDate: "2015-07-01", Prescribed: true, Units: TableUnitRate}
	if _, err := in.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "# table date: 2015-07-01\n# prescribed: yes\n# units: rate\n") {
		t.Errorf("written:\n%s", b.String())
	}
	if got, _ := readMeta(t, b.String()+"age,rate\n"); got != in {
		t.Errorf("read back %+v, want %+v", got, in)
	}
}

// Set checks a value as the header line is checked when a file is read.
func TestTableMetadataSet(t *testing.T) {
	var m TableMetadata
	for k, v := range map[string]string{"Name": " x ", "Past_last_column": "continue_by_attained_age", "table date": "2015/07/01", "kind": "Mortality improvement", "prescribed": "Yes", "units": "per 1,000"} {
		if err := m.Set(k, v); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
	}
	want := TableMetadata{Name: "x", PastLastColumn: PastColumnContinueByAge, TableDate: "2015-07-01", Kind: TableKindImprovement, Prescribed: true, Units: TableUnitPerThousand}
	if m != want {
		t.Errorf("%+v, want %+v", m, want)
	}
	for k, v := range map[string]string{"units": "percent", "past last column": "continue by attained age", "description": "x", "table date": "soon"} {
		if err := m.Set(k, v); err == nil {
			t.Errorf("%s: %q is set", k, v)
		}
	}
}

// XL2b (P2): the provenance lines are read, written only when set (after
// the other lines) and read back; absent by default; a bad imported date
// is refused as the table date is.
func TestTableProvenance(t *testing.T) {
	m, _ := readMeta(t, "# actuarigo table: 1\n# name: x\nage,rate\n")
	if m.Provenance() != (TableMetadata{}) {
		t.Errorf("provenance by default: %+v", m.Provenance())
	}
	sum := strings.Repeat("ab", 32)
	m, _ = readMeta(t, "# actuarigo table: 1\n# name: x\n# workbook: Q3 assumptions.xlsx\n# imported: 2026/11/30\n# imported values: "+sum+"\nage,rate\n")
	if m.Workbook != "Q3 assumptions.xlsx" || m.Imported != "2026-11-30" || m.ImportedValues != sum {
		t.Errorf("read %+v", m)
	}
	var b bytes.Buffer
	if _, err := (TableMetadata{Name: "x", Source: "y"}).WriteTo(&b); err != nil || strings.Contains(b.String(), "workbook") || strings.Contains(b.String(), "imported") {
		t.Errorf("no provenance writes %q (%v)", b.String(), err)
	}
	b.Reset()
	in := TableMetadata{Name: "x", Source: "y", PastLastColumn: "hold", Workbook: "Q3 assumptions.xlsx", Imported: "2026-11-30", ImportedValues: sum}
	if _, err := in.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(b.String(), "# past last column: hold\n# workbook: Q3 assumptions.xlsx\n# imported: 2026-11-30\n# imported values: "+sum+"\n") {
		t.Errorf("written:\n%s", b.String())
	}
	if got, _ := readMeta(t, b.String()+"age,rate\n"); got != in {
		t.Errorf("read back %+v, want %+v", got, in)
	}
	if in.WithoutProvenance().Workbook != "" || in.WithoutProvenance().Name != "x" || in.Provenance().Name != "" {
		t.Error("WithoutProvenance / Provenance")
	}
	if _, _, _, err := TableMetadataReader(strings.NewReader("# actuarigo table: 1\n# imported: soon\nage,rate\n")); err == nil || !strings.Contains(err.Error(), "imported") {
		t.Errorf("imported: soon: %v", err)
	}
}

// ACT-197: "# index across columns: yes" is read, written only when set
// and read back; anything but yes or no is refused. It is the page's
// layout, not a header line a workbook's tab carries.
func TestTableAcrossColumns(t *testing.T) {
	for lines, want := range map[string]bool{"": false, "# index across columns: no\n": false, "# index across columns: yes\n": true} {
		if m, _ := readMeta(t, "# actuarigo table: 1\n"+lines+"attained_age,rate\n"); m.AcrossColumns != want {
			t.Errorf("%q: across %v, want %v", lines, m.AcrossColumns, want)
		}
	}
	if _, _, _, err := TableMetadataReader(strings.NewReader("# actuarigo table: 1\n# index across columns: maybe\nattained_age,rate\n")); err == nil || !strings.Contains(err.Error(), "yes or no") {
		t.Errorf("across: maybe: %v", err)
	}
	var b bytes.Buffer
	if _, err := (TableMetadata{Name: "x", Source: "y"}).WriteTo(&b); err != nil || strings.Contains(b.String(), "across") {
		t.Errorf("down the rows writes %q (%v)", b.String(), err)
	}
	b.Reset()
	in := TableMetadata{Name: "x", Source: "y", AcrossColumns: true}
	if _, err := in.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	if got, _ := readMeta(t, b.String()+"attained_age,rate\n"); got != in {
		t.Errorf("read back %+v, want %+v", got, in)
	}
	if in.WithoutProvenance().AcrossColumns {
		t.Error("the layout counts as a header line of a workbook's tab")
	}
}
