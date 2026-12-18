package tablebook

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

const root = "../.."

// layouts are the table layouts the loaders accept (step 0's list), one
// fixture each: the round trip's set beside every shipped table.
var layouts = []struct{ file, layout string }{
	{"tables/USA_Mortality/2015_vbt_anb.csv", "keys, two indexes and a rate: a grid (the standard long form, TB5)"},
	{"tables/USA_Mortality/2001_cso_alb.csv", "a grid whose keys have blank cells"},
	{"testdata/tableindex/lapse_age_policy_year.csv", "two indexes and a rate, no keys: a grid"},
	{"testdata/tableindex/lapse_age_calendar_year.csv", "attained age by calendar year: a grid"},
	{"testdata/docs/iswl/coi.csv", "issue age by policy year: a grid"},
	{"tables/USA_Improvements/scale_g2_anb.csv", "keys, one index and a rate"},
	{"testdata/tableindex/lapse_rule_t10.csv", "keys, policy year and a rate"},
	{"testdata/term_premium_rates.csv", "keys, issue age and a rate"},
	{"testdata/tableindex/allowance_calendar_year.csv", "one index (calendar year) and a rate"},
	{"testdata/tableindex/pw_projection_year.csv", "one index (projection year) and a rate"},
	{"testdata/par/div_np_wl.csv", "one index (issue age) and a rate"},
	{"testdata/par/bonus_cv_years.csv", "one index (years to maturity) and a rate"},
	{"testdata/assets/tables/expense_by_time_held.csv", "a holding index (time held) and a value"},
	{"testdata/assets/tables/cpr_by_loan_age.csv", "a key and a holding index (loan age) and a value"},
	{"testdata/assets/spreads_by_rating_term.csv", "a key, years to maturity and a value"},
	{"testdata/audit2_s3/mini_table_a.csv", "a key, WAL at valuation and a rate (a second index only VM-20's tables read)"},
	{"testdata/assets/tables/default_by_rating.csv", "a text key and a value"},
	{"tables/USA_Assets/vm20_table_k.csv", "text keys, prescribed, with notes"},
	{"tables/USA_Mortality/vm20_grading.csv", "one column of credibility and several value columns"},
	{"tables/USA_Mortality/vm20_margins/company_buhlmann.csv", "attained age and credibility (not an index) and a margin"},
	{"tables/USA_Lapse/vm20_npr_shock_lapse.csv", "ranges (from and to columns) and a value, with notes"},
	{"testdata/us_stat/ny_table_a_series.csv", "a year and several rates, notes and no header lines"},
	{"testdata/us_stat/ny_tables_d_e_f.csv", "columns named in capitals (D_A_le5)"},
	{"testdata/us_stat/ag9b_plan_a.csv", "issue year, a duration band and a rate"},
	{"tables/no_mortality.csv", "the shipped zero table"},
}

// shipped are every table under tables/.
func shipped(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(filepath.Join(root, "tables"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".csv") {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 24 {
		t.Fatalf("%d shipped tables", len(out))
	}
	return out
}

func readTable(t *testing.T, file string) (*Table, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, file))
	if err != nil {
		t.Fatal(err)
	}
	tb, err := ParseTable(raw)
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return tb, raw
}

// throughWorkbook writes the tables as a workbook and reads it back.
func throughWorkbook(t *testing.T, entries []Entry) *Workbook {
	t.Helper()
	var b bytes.Buffer
	if err := WriteWorkbook(&b, entries); err != nil {
		t.Fatal(err)
	}
	wb, err := ReadWorkbookFrom(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return wb
}

// body is a table file's CSV after its header lines.
func body(t *testing.T, raw []byte) []byte {
	t.Helper()
	_, r, _, err := yamlx.TableMetadataReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	b.ReadFrom(r)
	return b.Bytes()
}

// sameValues reports how two tables' rows differ in value: numbers as
// numbers, text as text; "" for none.
func sameValues(a, b *Table) string {
	if !slices.Equal(a.Header, b.Header) {
		return "header " + strings.Join(b.Header, ",") + ", want " + strings.Join(a.Header, ",")
	}
	if len(a.Rows) != len(b.Rows) {
		return "rows differ in number"
	}
	for i := range a.Rows {
		ra, rb := a.Rows[i], b.Rows[i]
		for c := range a.Header {
			va, vb := "", ""
			if c < len(ra) {
				va = ra[c]
			}
			if c < len(rb) {
				vb = rb[c]
			}
			if va == vb {
				continue
			}
			xa, ea := yamlx.ParseFinite(va)
			xb, eb := yamlx.ParseFinite(vb)
			if ea != nil || eb != nil || xa != xb {
				return "row " + strings.Join(rb, ",") + ", want " + strings.Join(ra, ",")
			}
		}
	}
	return ""
}

// shortest reports whether every number in the table is in its shortest
// decimal form and every row is as wide as the header, so its body comes
// back byte for byte.
func shortest(tb *Table, raw []byte) bool {
	if bytes.Contains(raw, []byte("\r\n")) {
		return false
	}
	for _, r := range tb.Rows {
		if len(r) != len(tb.Header) {
			return false
		}
		for _, v := range r {
			if x, ok := asNumber(v); ok && numberText(x) != v {
				return false
			}
		}
	}
	return true
}

// Every table in step 0's list and every shipped table: table → tab →
// table gives the same header lines, notes, column order and values; the
// body is byte for byte the same wherever the source's numbers are in
// shortest form (the test says which are not).
func TestRoundTrip(t *testing.T) {
	files := shipped(t)
	for _, l := range layouts {
		if !slices.Contains(files, l.file) {
			files = append(files, l.file)
		}
	}
	var entries []Entry
	var tables []*Table
	var raws [][]byte
	for _, f := range files {
		tb, raw := readTable(t, f)
		entries = append(entries, Entry{Table: tb, File: f})
		tables, raws = append(tables, tb), append(raws, raw)
	}
	wb := throughWorkbook(t, entries)
	if len(wb.Tabs) != len(files) || wb.ManualCalc || wb.ExternalLinks {
		t.Fatalf("%d tabs for %d tables", len(wb.Tabs), len(files))
	}
	var notShortest []string
	for i, f := range files {
		tab := wb.Tabs[i]
		if tab.Err != nil {
			t.Errorf("%s (tab %s): %v", f, tab.Sheet, tab.Err)
			continue
		}
		want, got := tables[i], tab.Table
		if got.Metadata != want.Metadata {
			t.Errorf("%s: header lines %+v, want %+v", f, got.Metadata, want.Metadata)
		}
		if !slices.Equal(got.Notes, want.Notes) {
			t.Errorf("%s: notes %q, want %q", f, got.Notes, want.Notes)
		}
		if d := sameValues(want, got); d != "" {
			t.Errorf("%s: %s", f, d)
		}
		out, err := got.Bytes()
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		again, err := ParseTable(out)
		if err != nil || again.Metadata != want.Metadata || !slices.Equal(again.Notes, want.Notes) || sameValues(want, again) != "" {
			t.Errorf("%s: the file written back reads differently (%v)", f, err)
		}
		source := body(t, raws[i])
		if !shortest(want, raws[i]) {
			notShortest = append(notShortest, f)
			source = shortestBody(t, want)
		}
		if !bytes.Equal(body(t, out), source) {
			t.Errorf("%s: the body is not byte for byte the same", f)
		}
	}
	// The fixtures that spell some numbers in other than their shortest
	// decimal form: trailing zeros (0.010, 38.00, 0.000160) or an exponent
	// (9E-05 in the 2015 VBT and the 2017 CSO loaded tables). A tab holds
	// the number, not its spelling, so their bodies come back with each
	// number in shortest form, byte for byte otherwise.
	wantNot := []string{
		"tables/USA_Improvements/scale_g2_anb.csv", "tables/USA_Lapse/vm20_npr_shock_lapse.csv",
		"tables/USA_Mortality/1980_cet_alb.csv", "tables/USA_Mortality/1980_cet_anb.csv", "tables/USA_Mortality/1980_cso_alb.csv",
		"tables/USA_Mortality/1980_cso_anb.csv", "tables/USA_Mortality/1980_cso_selection_factors.csv", "tables/USA_Mortality/1980_cso_ultimate_alb.csv",
		"tables/USA_Mortality/1983_table_a.csv", "tables/USA_Mortality/2012_iam_period_anb.csv", "tables/USA_Mortality/2015_vbt_anb.csv",
		"tables/USA_Mortality/2017_cso_loaded_alb.csv", "tables/USA_Mortality/2017_cso_loaded_anb.csv", "tables/USA_Mortality/annuity_2000.csv",
		"tables/USA_Mortality/ssa_2023_period_alb.csv",
		"testdata/tableindex/lapse_age_policy_year.csv", "testdata/docs/iswl/coi.csv", "testdata/tableindex/lapse_rule_t10.csv",
		"testdata/term_premium_rates.csv", "testdata/tableindex/allowance_calendar_year.csv", "testdata/par/div_np_wl.csv",
		"testdata/par/bonus_cv_years.csv", "testdata/assets/tables/expense_by_time_held.csv", "testdata/assets/tables/cpr_by_loan_age.csv",
		"testdata/assets/spreads_by_rating_term.csv", "testdata/assets/tables/default_by_rating.csv", "testdata/us_stat/ag9b_plan_a.csv",
	}
	if !slices.Equal(notShortest, wantNot) {
		t.Errorf("fixtures not byte for byte: %q, want %q", notShortest, wantNot)
	}
}

// shortestBody is a table's CSV body with every number in its shortest
// decimal form.
func shortestBody(t *testing.T, tb *Table) []byte {
	t.Helper()
	n := &Table{Header: tb.Header}
	for _, r := range tb.Rows {
		row := slices.Clone(r)
		for i, v := range row {
			if x, ok := asNumber(v); ok {
				row[i] = numberText(x)
			}
		}
		n.Rows = append(n.Rows, row)
	}
	out, err := n.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The loader reads a round-tripped table to exactly the same rates: the
// mortality reader over every issue age and policy year of the grids.
func TestRoundTripLoader(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"tables/USA_Mortality/2015_vbt_anb.csv", "tables/USA_Mortality/2017_cso_loaded_anb.csv", "tables/USA_Mortality/1980_cso_alb.csv"} {
		tb, raw := readTable(t, f)
		wb := throughWorkbook(t, []Entry{{Table: tb, File: f}})
		if wb.Tabs[0].Err != nil {
			t.Fatal(wb.Tabs[0].Err)
		}
		out, err := wb.Tabs[0].Table.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		before, after := filepath.Join(dir, "before.csv"), filepath.Join(dir, "after.csv")
		os.WriteFile(before, raw, 0o644)
		os.WriteFile(after, out, 0o644)
		a, err := assumptions.LoadSelectUltimateCSV(before)
		if err != nil {
			t.Fatal(err)
		}
		b, err := assumptions.LoadSelectUltimateCSV(after)
		if err != nil {
			t.Fatalf("%s written back: %v", f, err)
		}
		for _, blk := range []struct {
			a, b *assumptions.SelectUltimateTable
		}{{a, b}} {
			ab, bb := blk.a.Blocks(), blk.b.Blocks()
			if len(ab) != len(bb) {
				t.Fatalf("%s: %d blocks, want %d", f, len(bb), len(ab))
			}
			if len(ab) == 0 {
				ab, bb = []*assumptions.SelectUltimateTable{blk.a}, []*assumptions.SelectUltimateTable{blk.b}
			}
			for k := range ab {
				for age := 0; age <= 100; age++ {
					for year := 1; year <= 121-age; year++ {
						if x, y := ab[k].Qx(age, year), bb[k].Qx(age, year); x != y {
							t.Fatalf("%s block %d: q(%d, %d) = %v, want %v", f, k, age, year, y, x)
						}
					}
				}
			}
		}
	}
}

// dump is the written sheet's cells, rows 1 to last, as xlsx's golden cell
// dump writes them (without the sheet's name).
func dump(t *testing.T, s *xlsx.Sheet, last, lastCol int) []string {
	t.Helper()
	var b bytes.Buffer
	if err := (&xlsx.Workbook{Sheets: []*xlsx.Sheet{s}}).Write(&b); err != nil {
		t.Fatal(err)
	}
	c, err := xlsx.ReadContents(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(c.Dump()), "\n")[1:] {
		line = strings.TrimPrefix(line, s.Name+"!")
		r, c, err := xlsx.ParseRef(strings.Fields(line)[0])
		if err != nil {
			t.Fatal(err)
		}
		if r < last && c < lastCol {
			out = append(out, line)
		}
	}
	return out
}

// patchZip replaces text in a workbook's sheet parts, pairs of old and
// new: a cell as another tool writes it (an error, a formula).
func patchZip(t *testing.T, data []byte, pairs ...string) []byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	done := make([]bool, len(pairs)/2)
	for _, f := range z.File {
		r, _ := f.Open()
		body, _ := io.ReadAll(r)
		r.Close()
		if strings.HasPrefix(f.Name, "xl/worksheets/") {
			for i := 0; i < len(pairs); i += 2 {
				if bytes.Contains(body, []byte(pairs[i])) {
					body = bytes.Replace(body, []byte(pairs[i]), []byte(pairs[i+1]), 1)
					done[i/2] = true
				}
			}
		}
		out, _ := w.Create(f.Name)
		out.Write(body)
	}
	w.Close()
	for i, ok := range done {
		if !ok {
			t.Fatalf("no %s to patch", pairs[2*i])
		}
	}
	return b.Bytes()
}

// The anchor (D3): the mockup's three tabs, cell by cell through row 15
// and column E (the mockup's rates and ages are a cut of the file's; the
// layout is the mockup's, the values the files').
func TestAnchor(t *testing.T) {
	settings := func(values ...string) []string {
		out := []string{`A1 = "Actuarigo table" |  | heading`}
		for i, l := range Labels {
			row := strings.TrimPrefix(xlsx.Ref(settingsRow+i, 0), "A")
			out = append(out, "A"+row+` = "`+l+`" |  | memo`)
			if values[i] != "" {
				out = append(out, "B"+row+` = "`+values[i]+`" |  | item`)
			}
		}
		return out
	}
	for _, c := range []struct {
		file, sheet string
		want        []string
		freeze      int
	}{
		{"tables/USA_Mortality/2015_vbt_anb.csv", "2015 VBT, age nearest birthday", append(settings("2015 VBT, age nearest birthday", "mortality", "life", "Society of Actuaries mortality table collection", "2015-07-01", "", "rate", "step", "hold", "continue by attained age", ""),
			`A14 = "Sex" |  | note_key`, `B14 = "Smoker" |  | note_key`, `C14 = "Issue age \\ Policy year" |  | note_key`,
			`D14 = 1 |  | column_header`, `E14 = 2 |  | column_header`,
			`A15 = "M" |  | default`, `C15 = 0 |  | default`, `D15 = 0.00024 |  | default`, `E15 = 0.00014 |  | default`), 3},
		{"tables/USA_Improvements/scale_g2_anb.csv", "Scale G2, age nearest birthday", append(settings("Scale G2, age nearest birthday", "mortality improvement", "annuity", "Society of Actuaries mortality table collection", "", "", "", "", "", "", ""),
			`A14 = "Sex" |  | note_key`, `B14 = "Attained age" |  | note_key`, `C14 = "Rate" |  | note_key`,
			`A15 = "male" |  | default`, `B15 = 0 |  | default`, `C15 = 0.01 |  | default`), 2},
		{"tables/USA_Assets/vm20_table_k.csv", "VM-20 Table K, rating conversio", append(settings("VM-20 Table K, rating conversion", "asset", "VM-20", "NAIC, Table K Conversion to PBR Numeric Rating (VM-20 9.F.3, App2.H)", "", "yes", "", "", "", "",
			`VM-20 Table K: conversion from NAIC ARO ratings and NAIC designations to the PBR numeric rating (VM-20 9.F.3, App2.H).\nThese calculations have not been vetted. Do not rely on them for valuation reporting.\nSource: NAIC, Table K Conversion to PBR Numeric Rating, https://content.naic.org/sites/default/files/inline-files/pbr_data_table_k_conversion.xlsx (sha256 19a8628714606410c29c6573a8f8aba7139d88bea1ba883e64bcf13c60653758), retrieved 2026-11-12; transcribed 2026-11-12.\nOne row per scale and rating. Scales: moodys, sp (S&P), fitch, dbrs, realpoint, am_best, naic (the NAIC designation: one row per numeric rating it spans), cm (the NAIC commercial mortgage designation, written CM1 to CM5 as the holdings carry it; the source writes 1 to 5).\nA rating of lower quality than any here is PBR rating 21 (9.F.3.a).`),
			`A14 = "Scale" |  | note_key`, `B14 = "Rating" |  | note_key`, `C14 = "Pbr rating" |  | note_key`,
			`A15 = "moodys" |  | default`, `B15 = "Aaa" |  | default`, `C15 = 1 |  | default`), 2},
	} {
		tb, _ := readTable(t, c.file)
		s, err := WriteTab(tb, SheetName(tb.Metadata.Name, c.file, map[string]bool{}))
		if err != nil {
			t.Fatal(err)
		}
		if s.Name != c.sheet || s.FreezeRow != 14 || s.FreezeCol != c.freeze {
			t.Errorf("%s: sheet %q, frozen below row %d and right of %d columns", c.file, s.Name, s.FreezeRow, s.FreezeCol)
		}
		got := dump(t, s, 15, 5)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s: cells\n%s\nwant\n%s", c.file, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
}

// Long form (D4): a tab whose row 14 is the 2015 VBT's own long columns
// reads to the same file as its grid.
func TestLongForm(t *testing.T) {
	tb, _ := readTable(t, "tables/USA_Mortality/2015_vbt_anb.csv")
	grid, err := WriteTab(tb, "Grid")
	if err != nil {
		t.Fatal(err)
	}
	long, err := WriteTab(tb, "Long")
	if err != nil {
		t.Fatal(err)
	}
	long.Rows = long.Rows[:headerRow]
	var header []xlsx.Cell
	for _, c := range tb.Header {
		header = append(header, xlsx.Cell{Text: ColumnWord(c)})
	}
	long.Rows = append(long.Rows, header)
	for _, r := range tb.Rows {
		var row []xlsx.Cell
		for _, v := range r {
			row = append(row, cell(v, xlsx.Default))
		}
		long.Rows = append(long.Rows, row)
	}
	var b bytes.Buffer
	if err := (&xlsx.Workbook{Sheets: []*xlsx.Sheet{grid, long}}).Write(&b); err != nil {
		t.Fatal(err)
	}
	wb, err := ReadWorkbookFrom(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	a, err := wb.Tabs[0].Table.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	l, err := wb.Tabs[1].Table.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, l) {
		t.Error("the long form does not read to the grid's file")
	}
}

// tabOf is a table tab of the given settings values, row 14 and rows,
// each cell as given (a string, a float64, or an xlsx.Cell).
func tabOf(name string, header []any, rows ...[]any) *xlsx.Sheet {
	s := &xlsx.Sheet{Name: name, Rows: make([][]xlsx.Cell, headerRow)}
	s.Rows[0] = []xlsx.Cell{{Text: Marker}}
	for i, l := range Labels {
		s.Rows[settingsRow+i] = []xlsx.Cell{{Text: l}}
	}
	s.Rows[1] = append(s.Rows[1], xlsx.Cell{Text: name})
	conv := func(vs []any) []xlsx.Cell {
		var out []xlsx.Cell
		for _, v := range vs {
			switch v := v.(type) {
			case string:
				out = append(out, xlsx.Cell{Text: v})
			case float64:
				out = append(out, xlsx.Cell{Number: v, IsNum: true})
			case int:
				out = append(out, xlsx.Cell{Number: float64(v), IsNum: true})
			case xlsx.Cell:
				out = append(out, v)
			case nil:
				out = append(out, xlsx.Cell{})
			}
		}
		return out
	}
	s.Rows = append(s.Rows, conv(header))
	for _, r := range rows {
		s.Rows = append(s.Rows, conv(r))
	}
	return s
}

// readSheets writes sheets as a workbook (this package's writer) and reads
// their tabs back; cells are patched in the sheet XML by patch (old, new).
func readSheets(t *testing.T, sheets []*xlsx.Sheet, patch ...string) *Workbook {
	t.Helper()
	var b bytes.Buffer
	if err := (&xlsx.Workbook{Sheets: sheets}).Write(&b); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	if len(patch) > 0 {
		data = patchZip(t, data, patch...)
	}
	wb, err := ReadWorkbookFrom(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return wb
}

// Formulas: "" reads as blank; #N/A refuses the tab naming the cell; a
// formula with no saved value refuses it; a sparse grid reads back to only
// the rows that exist.
func TestFormulasAndSparse(t *testing.T) {
	sparse := tabOf("Sparse", []any{"Sex", `Issue age \ Policy year`, 1, 2, 3},
		[]any{"M", 40, 0.1, nil, 0.3},
		[]any{"M", 41, nil, 0.2, nil},
		[]any{"F", 40, xlsx.Cell{Number: 0.4, IsNum: true, Formula: "0.2*2"}, nil, nil},
		[]any{nil, nil, nil, nil, nil},
		[]any{"F", 41, nil, nil, 0.5})
	errTab := tabOf("Errors", []any{"Age", "Rate"}, []any{40, 0.1}, []any{41, "NA_HERE"})
	noValue := tabOf("No value", []any{"Age", "Rate"}, []any{40, "NOVALUE_HERE"})
	blankFormula := tabOf("Blank formula", []any{"Sex", "Age", "Rate"}, []any{"BLANK_HERE", 40, 0.1})
	notTable := &xlsx.Sheet{Name: "Notes", Rows: [][]xlsx.Cell{{{Text: "Assumption notes"}}}}
	wb := readSheets(t, []*xlsx.Sheet{sparse, errTab, noValue, blankFormula, notTable},
		`<c r="B16" s="0" t="inlineStr"><is><t>NA_HERE</t></is></c>`, `<c r="B16" t="e"><f>NA()</f><v>#N/A</v></c>`,
		`<c r="B15" s="0" t="inlineStr"><is><t>NOVALUE_HERE</t></is></c>`, `<c r="B15"><f>B14*2</f></c>`,
		`<c r="A15" s="0" t="inlineStr"><is><t>BLANK_HERE</t></is></c>`, `<c r="A15" t="str"><f>IF(1,"","x")</f><v></v></c>`)
	got, err := wb.Tabs[0].Table.Bytes()
	if err != nil || wb.Tabs[0].Err != nil {
		t.Fatal(err, wb.Tabs[0].Err)
	}
	want := "# actuarigo table: 1\n# name: Sparse\n# source:\n# units:\n# between rows:\n# past last row:\n# past last column:\nsex,issue_age,policy_year,rate\nM,40,1,0.1\nM,40,3,0.3\nM,41,2,0.2\nF,40,1,0.4\nF,41,3,0.5\n"
	if string(got) != want {
		t.Errorf("sparse grid:\n%s\nwant\n%s", got, want)
	}
	var ce *CellError
	if err := wb.Tabs[1].Err; !errors.As(err, &ce) || ce.Cell != "B16" || !strings.Contains(err.Error(), "#N/A") {
		t.Errorf("#N/A: %v", err)
	}
	if err := wb.Tabs[2].Err; !errors.As(err, &ce) || ce.Cell != "B15" || !strings.Contains(err.Error(), "no saved value") {
		t.Errorf("no saved value: %v", err)
	}
	if tb := wb.Tabs[3].Table; wb.Tabs[3].Err != nil || len(tb.Rows) != 1 || tb.Rows[0][0] != "" {
		t.Errorf("a formula's \"\": %+v %v", tb, wb.Tabs[3].Err)
	}
	if !errors.Is(wb.Tabs[4].Err, ErrNotTableTab) || wb.Tabs[4].Table != nil {
		t.Errorf("a tab with no marker: %v", wb.Tabs[4].Err)
	}
}

// What refuses a tab, naming the cell: a label missing or out of place, a
// setting outside its choices, text where an index or a rate is a number
// (in a grid and in long form alike),
// a cell right of the header, a grid's blank across value.
func TestRefusals(t *testing.T) {
	moved := tabOf("Moved", []any{"Age", "Rate"}, []any{40, 0.1})
	moved.Rows[6], moved.Rows[7] = moved.Rows[7], moved.Rows[6]
	missing := tabOf("Missing", []any{"Age", "Rate"}, []any{40, 0.1})
	missing.Rows[11] = nil
	units := tabOf("Units", []any{"Age", "Rate"}, []any{40, 0.1})
	units.Rows[7] = append(units.Rows[7], xlsx.Cell{Text: "percent"})
	textIndex := tabOf("Text index", []any{"Attained age", "Rate"}, []any{"forty", 0.1})
	textRate := tabOf("Text rate", []any{"Sex", `Issue age \ Policy year`, 1}, []any{"M", 40, "n/a"})
	right := tabOf("Right", []any{"Age", "Rate"}, []any{40, 0.1, 9})
	across := tabOf("Across", []any{"Sex", `Issue age \ Policy year`, 1, nil, 3}, []any{"M", 40, 0.1, nil, 0.3})
	longRate := tabOf("Long rate", []any{"Sex", "Issue age", "Policy year", "Rate"}, []any{"M", 40, 1, 0.1}, []any{"M", 40, 2, "n/a"})
	date := tabOf("Date", []any{"Age", "Rate"}, []any{40, 0.1})
	date.Rows[5] = append(date.Rows[5], xlsx.Cell{Text: "July 2015"})
	wb := readSheets(t, []*xlsx.Sheet{moved, missing, units, textIndex, textRate, right, across, longRate, date})
	for i, want := range []struct{ cell, text string }{
		{"A7", `reads "Units" where the row's label "Prescribed" belongs`},
		{"A12", `is blank where the row's label "Notes" belongs`},
		{"B8", `units "percent" must be`},
		{"A15", `holds the text "forty" where the index attained age is a number`},
		{"C15", `holds the text "n/a" where a rate is a number`},
		{"C15", "is right of the table's last column"},
		{"D14", "is blank where a policy year across the grid belongs"},
		{"D16", `holds the text "n/a" where a rate is a number`}, // long form, as the grid
		{"B6", "table date"},
	} {
		var ce *CellError
		err := wb.Tabs[i].Err
		if !errors.As(err, &ce) || ce.Cell != want.cell || !strings.Contains(err.Error(), want.text) {
			t.Errorf("tab %s: %v, want cell %s: %s", wb.Tabs[i].Sheet, err, want.cell, want.text)
		}
	}
}

// Read back: a number in a key column is its text, a date cell in the
// table date its date, a number stored as text in a rate a number, a
// setting's word in any case; words for past last column.
func TestReadValues(t *testing.T) {
	s := tabOf("Values", []any{"Band", "Policy year", "Rate"}, []any{1, 1, "0.25"}, []any{2.5, 2, 0.5})
	s.Rows[2] = append(s.Rows[2], xlsx.Cell{Text: "Lapse"})
	s.Rows[5] = append(s.Rows[5], xlsx.Cell{Number: 42186, IsNum: true})
	s.Rows[6] = append(s.Rows[6], xlsx.Cell{Text: "Yes"})
	s.Rows[10] = append(s.Rows[10], xlsx.Cell{Text: " continue  by attained AGE "})
	s.Rows[11] = append(s.Rows[11], xlsx.Cell{Text: "first\r\nsecond"})
	// The table date as a date cell (an ISO date cell, as strict files hold
	// one; a date-formatted number reads the same, internal/xlsx's tests).
	wb := readSheets(t, []*xlsx.Sheet{s}, `<c r="B6" s="0"><v>42186</v></c>`, `<c r="B6" t="d"><v>2015-07-01T00:00:00</v></c>`)
	tab := wb.Tabs[0]
	if tab.Err != nil {
		t.Fatal(tab.Err)
	}
	m := tab.Table.Metadata
	if m.Kind != yamlx.TableKindLapse || m.TableDate != "2015-07-01" || !m.Prescribed || m.PastLastColumn != yamlx.PastColumnContinueByAge {
		t.Errorf("metadata %+v", m)
	}
	if !slices.Equal(tab.Table.Notes, []string{"first", "second"}) {
		t.Errorf("notes %q", tab.Table.Notes)
	}
	if got := tab.Table.Rows; len(got) != 2 || got[0][0] != "1" || got[0][2] != "0.25" || got[1][0] != "2.5" {
		t.Errorf("rows %q", got)
	}
}

func TestColumnWords(t *testing.T) {
	for name, word := range map[string]string{"issue_age": "Issue age", "rate": "Rate", "pbr_rating": "Pbr rating", "dur1": "Dur1", "1y": "1y",
		"SP500": "SP500", "D_A_le5": "D_A_le5", "Asset ID": "Asset ID", "": ""} {
		if got := ColumnWord(name); got != word {
			t.Errorf("ColumnWord(%q) = %q, want %q", name, got, word)
		}
		if got := ColumnName(word); got != name {
			t.Errorf("ColumnName(%q) = %q, want %q", word, got, name)
		}
	}
	if ColumnName("issue age") != "issue_age" || ColumnName(" Issue age ") != "issue_age" {
		t.Error("a word in lower case or with spaces round it")
	}
}

func TestSheetNames(t *testing.T) {
	taken := map[string]bool{}
	long := "VM-20 mortality margins, company experience, limited fluctuation"
	for _, c := range []struct{ name, file, want string }{
		{"2015 VBT, age nearest birthday", "x.csv", "2015 VBT, age nearest birthday"},
		{"a/b:c*d?e[f]g\\h", "", "a b c d e f g h"},
		{"", "tables/lapse/my_rates.csv", "my_rates"},
		{"", "", "Table"},
		{long, "", "VM-20 mortality margins, compan"},
		{long, "", "VM-20 mortality margins, co (2)"},
		{strings.ToUpper(long), "", "VM-20 MORTALITY MARGINS, CO (3)"},
		{"'quoted'", "", "quoted"},
	} {
		got := SheetName(c.name, c.file, taken)
		if got != c.want || xlsx.CheckSheetName(got) != nil {
			t.Errorf("SheetName(%q, %q) = %q, want %q", c.name, c.file, got, c.want)
		}
	}
}

// Layouts the loaders no longer read but a user may still keep (select
// columns, one column per sex) are written as their columns and come back.
func TestOtherColumnLayouts(t *testing.T) {
	for _, text := range []string{
		"age,dur1,dur2,ultimate\n18,0.001,0.002,0.003\n19,0.0011,,0.0031\n",
		"age,male,female\n0,0.01,0.009\n",
		"issue_age,policy_year,value\n35,1,0.5\n",          // two indexes and a value not named rate: columns
		"issue_age,policy_year,rate\n35,1,0.5\n35,1,0.6\n", // the same cell twice: columns
		"issue_age,policy_year,rate\n35,1,\n",              // a blank rate: columns
	} {
		tb, err := ParseTable([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		wb := throughWorkbook(t, []Entry{{Table: tb}})
		if wb.Tabs[0].Err != nil {
			t.Fatal(wb.Tabs[0].Err)
		}
		got, _ := wb.Tabs[0].Table.Bytes()
		if string(got) != text {
			t.Errorf("%q came back as %q", text, got)
		}
		s, _ := WriteTab(tb, "S")
		if corner := s.Rows[headerRow]; strings.Contains(corner[len(corner)-1].Text+corner[0].Text, Corner) {
			t.Errorf("%q is written as a grid", text)
		}
	}
}

// Hidden defined names the caller gives travel with their tab.
func TestNamesCarried(t *testing.T) {
	tb, _ := readTable(t, "tables/no_mortality.csv")
	names := []xlsx.DefinedName{{Name: "actuarigo_file", Formula: xlsx.TextFormula("tables/no_mortality.csv"), Hidden: true}}
	wb := throughWorkbook(t, []Entry{{Table: tb, Names: names}, {Table: tb}})
	if len(wb.Tabs[0].Names) != 1 || wb.Tabs[0].Names[0] != names[0] || len(wb.Tabs[1].Names) != 0 {
		t.Errorf("names %+v / %+v", wb.Tabs[0].Names, wb.Tabs[1].Names)
	}
	if wb.Tabs[1].Sheet != "No deaths (2)" && !strings.HasSuffix(wb.Tabs[1].Sheet, " (2)") {
		t.Errorf("the second tab is %q", wb.Tabs[1].Sheet)
	}
}

// resaveTables are the tables of libreoffice_resaved_tablebook.xlsx, each
// with the hidden names its tab was written with.
var resaveTables = []string{"tables/USA_Assets/vm20_table_k.csv", "testdata/tableindex/lapse_age_policy_year.csv", "tables/USA_Mortality/vm20_grading.csv"}

func resaveEntries(t *testing.T) []Entry {
	var out []Entry
	for _, f := range resaveTables {
		tb, _ := readTable(t, f)
		out = append(out, Entry{Table: tb, File: f, Names: []xlsx.DefinedName{
			{Name: "actuarigo_file", Formula: xlsx.TextFormula(f), Hidden: true},
			{Name: "actuarigo_rows", Formula: xlsx.TextFormula("sha256 of " + f), Hidden: true},
		}})
	}
	return out
}

// TestWriteResaveFixture writes the workbook libreoffice_resave.py opens in
// LibreOffice and saves again (testdata/xlsx/README.md), when
// TABLEBOOK_RESAVE_SOURCE names where; otherwise it is skipped.
func TestWriteResaveFixture(t *testing.T) {
	out := os.Getenv("TABLEBOOK_RESAVE_SOURCE")
	if out == "" {
		t.Skip("TABLEBOOK_RESAVE_SOURCE is not set")
	}
	var b bytes.Buffer
	if err := WriteWorkbook(&b, resaveEntries(t)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A workbook this package wrote, opened and saved again in LibreOffice
// 24.2: every tab reads back to its table, and its hidden names survive.
func TestLibreOfficeResave(t *testing.T) {
	wb, err := ReadWorkbook(filepath.Join(root, "testdata/xlsx/libreoffice_resaved_tablebook.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	entries := resaveEntries(t)
	if len(wb.Tabs) != len(entries) || wb.ManualCalc || wb.ExternalLinks {
		t.Fatalf("%d tabs", len(wb.Tabs))
	}
	for i, e := range entries {
		tab := wb.Tabs[i]
		if tab.Err != nil {
			t.Errorf("%s: %v", resaveTables[i], tab.Err)
			continue
		}
		if tab.Table.Metadata != e.Table.Metadata || !slices.Equal(tab.Table.Notes, e.Table.Notes) || sameValues(e.Table, tab.Table) != "" {
			t.Errorf("%s: read back differently: %+v", resaveTables[i], tab.Table.Metadata)
		}
		var names []xlsx.DefinedName
		for _, n := range tab.Names {
			if strings.HasPrefix(n.Name, "actuarigo_") {
				names = append(names, n)
			}
		}
		if len(names) != 2 {
			t.Errorf("%s: names %+v", resaveTables[i], tab.Names)
			continue
		}
		for k, n := range names {
			text, ok := n.Text()
			want, _ := e.Names[k].Text()
			if n.Name != e.Names[k].Name || !ok || text != want || !n.Hidden {
				t.Errorf("%s: name %+v, want %+v", resaveTables[i], n, e.Names[k])
			}
		}
	}
}

// A workbook of Excel's structure (testdata/xlsx/README.md): its facts
// (manual calculation, an external link, the tab that pulls from it), a
// tab with the marker but no settings rows refused at the cell, and a tab
// with no marker that is not a table.
func TestReadWorkbookFacts(t *testing.T) {
	wb, err := ReadWorkbook(filepath.Join(root, "testdata/xlsx/handbuilt_excel_structure.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	if !wb.ManualCalc || !wb.ExternalLinks || len(wb.Tabs) != 2 || !wb.Tabs[0].ExternalRefs || wb.Tabs[1].ExternalRefs {
		t.Fatalf("%+v", wb)
	}
	var ce *CellError
	if err := wb.Tabs[0].Err; !errors.As(err, &ce) || ce.Cell != "A2" {
		t.Errorf("tab %s: %v", wb.Tabs[0].Sheet, err)
	}
	if len(wb.Tabs[0].Names) != 1 || wb.Tabs[0].Names[0].Name != "actuarigo_file" {
		t.Errorf("names %+v", wb.Tabs[0].Names)
	}
	if !errors.Is(wb.Tabs[1].Err, ErrNotTableTab) {
		t.Errorf("tab %s: %v", wb.Tabs[1].Sheet, wb.Tabs[1].Err)
	}
	if _, err := ReadWorkbook(filepath.Join(root, "testdata/xlsx/libreoffice_old.xls")); !errors.Is(err, xlsx.ErrNotWorkbook) {
		t.Errorf("an .xls: %v", err)
	}
}

// Reading a tab costs the cells it holds, not the rectangle they span: a
// row far down (A9999999) on a narrow tab reads at once, and a tab whose
// rows times its header's width is over yamlx.MaxSheetCells (a header cell
// at ZZZ14 over 61 rows) is refused before its cells are read.
func TestTabArea(t *testing.T) {
	far := `<row r="9999999"><c r="A9999999"><v>99</v></c><c r="B9999999"><v>0.5</v></c></row></sheetData>`
	narrow := tabOf("Narrow", []any{"Age", "Rate"}, []any{40, 0.1})
	wb := readSheets(t, []*xlsx.Sheet{narrow}, `</sheetData>`, far)
	if tab := wb.Tabs[0]; tab.Err != nil || len(tab.Table.Rows) != 2 || tab.Table.Rows[1][0] != "99" {
		t.Fatalf("a far row: %+v %v", tab.Table, tab.Err)
	}
	header := make([]any, 18278) // A to ZZZ
	header[0], header[len(header)-1] = "Age", "Rate"
	var rows [][]any
	for i := 0; i < 60; i++ {
		rows = append(rows, []any{40 + i})
	}
	wide := tabOf("Wide", header, rows...)
	wb = readSheets(t, []*xlsx.Sheet{wide}, `</sheetData>`, far)
	if err := wb.Tabs[0].Err; err == nil || !strings.Contains(err.Error(), "61 rows by 18278 columns") || !strings.Contains(err.Error(), "is over the limit") {
		t.Errorf("a wide tab: %v", err)
	}
}

// A tab's cells are typed by their column's role: a plan code is text as
// written (2.0 stays 2.0, not 2), and an index the engine reads as a
// number is one, also when the file writes it 01 or a person types it as
// text in Excel.
func TestCellsTypedByColumn(t *testing.T) {
	tb := &Table{Header: []string{"plan_code", "issue_age", "policy_year", "rate"}, Rows: [][]string{{"2.0", "35", "01", "1.1"}, {"3", "35", "02", "1.2"}}}
	s, err := WriteTab(tb, "Table")
	if err != nil {
		t.Fatal(err)
	}
	back, err := ReadTab(bookSheet(s))
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"2.0", "35", "1", "1.1"}, {"3", "35", "2", "1.2"}}
	if !slices.EqualFunc(back.Rows, want, slices.Equal) {
		t.Fatalf("rows read back %v, want %v", back.Rows, want)
	}
	typed := &xlsx.BookSheet{Cells: bookSheet(s).Cells}
	for i, c := range typed.Cells {
		if c.Kind == xlsx.KindNumber && c.Row == dataRow && c.Col == 1 {
			typed.Cells[i] = xlsx.Value{Row: c.Row, Col: c.Col, Kind: xlsx.KindText, Text: "01"}
		}
	}
	back, err = ReadTab(typed)
	if err != nil || back.Rows[0][1] != "1" {
		t.Fatalf("text 01 in an index cell: %v %v", back, err)
	}
}
