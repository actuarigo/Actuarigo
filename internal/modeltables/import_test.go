package modeltables

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// importModel is a copy of the starter model in a temporary folder, the
// shipped tables in its tables/ folder and its links into them rewritten
// (as the package ships it), with two
// small tables of its own: tables/lapse_rates.csv (by policy year) and
// tables/premium_scale.csv (by issue age and policy year). Its tables are
// ImportTables' (each said to be used by one place, for the report's Used
// by lines).
func importModel(t *testing.T) (root string, tables func() []ModelTable) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "model")
	if err := os.CopyFS(root, os.DirFS(filepath.Join("..", "..", "examples", "starter", "model"))); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(root, "tables"), os.DirFS(filepath.Join("..", "..", "tables"))); err != nil {
		t.Fatal(err)
	}
	// Its links into the repository's tables/ as the package rewrites them.
	deep := regexp.MustCompile(`((?:\.\./){4,})tables/`)
	filepath.WalkDir(filepath.Join(root, "config"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".yaml" {
			return err
		}
		raw, _ := os.ReadFile(p)
		if out := deep.ReplaceAllStringFunc(string(raw), func(m string) string { return m[9:] }); out != string(raw) {
			os.WriteFile(p, []byte(out), 0o644)
		}
		return nil
	})
	write(t, filepath.Join(root, "tables", "lapse_rates.csv"), "# actuarigo table: 1\n# name: Lapse rates\n# source: Experience study\n# units: rate\npolicy_year,rate\n1,0.1\n2,0.08\n3,0.06\n")
	write(t, filepath.Join(root, "tables", "premium_scale.csv"), "# actuarigo table: 1\n# name: Premium scale\n# source: Pricing\nissue_age,policy_year,rate\n35,1,1\n35,2,1.1\n45,1,1.2\n45,2,1.3\n")
	return root, func() []ModelTable {
		out, err := ImportTables(DiskReader, filepath.Join(root, "config", "projection.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		for i := range out {
			out[i].UsedBy = []string{"Term › Lapse table"}
		}
		return out
	}
}

func parse(t *testing.T, p string) *tablebook.Table {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	tb, err := tablebook.ParseTable(raw)
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

// tab is one tab of a fixture workbook: a table (with its origin record
// when from is set) or a sheet as it is.
type tab struct {
	table    *tablebook.Table
	from     string // the model file it was "exported" from, relative to the model's folder
	rows     string // its rows' fingerprint at the export
	settings string // its settings' fingerprint at the export
	sheet    *xlsx.Sheet
}

// exported is a tab as an export writes it: the model file's table with
// its origin record.
func exported(t *testing.T, root, rel string) tab {
	file := filepath.Join(root, filepath.FromSlash(rel))
	tb := parse(t, file)
	return tab{table: tb, from: rel, rows: exportRowsFingerprint(tb), settings: exportSettingsFingerprint(tb, EffectiveTags(root, file, tb.Metadata))}
}

// book writes a workbook of tabs at dir/name.
func book(t *testing.T, dir, name string, tabs ...tab) string {
	t.Helper()
	wb := &xlsx.Workbook{}
	taken := map[string]bool{}
	for _, x := range tabs {
		if x.sheet != nil {
			wb.Sheets = append(wb.Sheets, x.sheet)
			continue
		}
		s, err := tablebook.WriteTab(x.table, tablebook.SheetName(x.table.Metadata.Name, x.from, taken))
		if err != nil {
			t.Fatal(err)
		}
		if x.from != "" {
			s.Names = []xlsx.DefinedName{{Name: NameFile, Formula: xlsx.TextFormula(x.from), Hidden: true}, {Name: NameRows, Formula: xlsx.TextFormula(x.rows), Hidden: true}}
			if x.settings != "" {
				s.Names = append(s.Names, xlsx.DefinedName{Name: NameSettings, Formula: xlsx.TextFormula(x.settings), Hidden: true})
			}
		}
		wb.Sheets = append(wb.Sheets, s)
	}
	var b bytes.Buffer
	if err := wb.Write(&b); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// setRate is tb with row i's last cell set to v (a copy).
func setRate(tb *tablebook.Table, i int, v string) *tablebook.Table {
	out := *tb
	out.Rows = slices.Clone(tb.Rows)
	out.Rows[i] = slices.Clone(tb.Rows[i])
	out.Rows[i][len(out.Rows[i])-1] = v
	return &out
}

func category(t *testing.T, rep *ImportReport, name string) ImportTab {
	t.Helper()
	for _, x := range rep.Tabs {
		if x.Name == name || x.Sheet == name {
			return x
		}
	}
	t.Fatalf("no tab %q in %+v", name, rep.Tabs)
	return ImportTab{}
}

func section(rep *ImportReport, id string) *ReportSection {
	for i := range rep.Sections {
		if rep.Sections[i].ID == id {
			return &rep.Sections[i]
		}
	}
	return nil
}

func plan1(t *testing.T, root string, tables []ModelTable, wb, old string) *ImportReport {
	t.Helper()
	rep, err := PlanImport(Disk, ImportRequest{Root: root, Tables: tables, Workbook: wb, Old: old, Uses: true})
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// Every category, from fixture workbooks against a copy of the starter.
func TestImportCategories(t *testing.T) {
	root, tables := importModel(t)
	dir := t.TempDir()
	lapse := exported(t, root, "tables/lapse_rates.csv")
	scale := exported(t, root, "tables/premium_scale.csv")
	valuation := exported(t, root, "config/reserves/table_a_valuation_rates.csv")

	// Values changed: an exported tab with a rate changed in the workbook,
	// the model's file as it was at the export.
	changed := lapse
	changed.table = setRate(lapse.table, 1, "0.07")
	// Reshaped: one more policy year.
	reshaped := scale
	more := *scale.table
	more.Rows = append(slices.Clone(scale.table.Rows), []string{"45", "3", "1.4"})
	reshaped.table = &more
	// New: a name the model does not have.
	fresh := &tablebook.Table{Metadata: yamlx.TableMetadata{Name: "Q3 expense: per policy", Source: "Q3"}, Header: []string{"policy_year", "rate"}, Rows: [][]string{{"1", "50"}}}
	// A refused tab: a settings label out of place.
	refusedSheet, err := tablebook.WriteTab(fresh, "Broken")
	if err != nil {
		t.Fatal(err)
	}
	refusedSheet.Rows[3][0] = xlsx.Cell{Text: "Kinds"}
	notes := &xlsx.Sheet{Name: "Notes", Rows: [][]xlsx.Cell{{{Text: "Read me first"}}}}
	p := book(t, dir, "Q3 assumptions.xlsx", changed, reshaped, valuation, tab{table: fresh}, tab{sheet: refusedSheet}, tab{sheet: notes})

	rep := plan1(t, root, tables(), p, "")
	for name, want := range map[string]string{"Lapse rates": CatChanged, "Premium scale": CatReshaped, "Broken": CatUnreadable, "Q3 expense: per policy": CatNew} {
		if got := category(t, rep, name); got.Category != want {
			t.Errorf("%s: %s, want %s (%+v)", name, got.Category, want, got)
		}
	}
	// The valuation rates have no name: matched by their origin record,
	// unchanged.
	if got := category(t, rep, "table_a_valuation_rates"); got.Category != CatUnchanged {
		t.Errorf("valuation rates: %+v", got)
	}
	if got := category(t, rep, "Lapse rates"); got.Change != "1 row of values change." || got.Link != "tables/lapse_rates.csv" {
		t.Errorf("values changed: %+v", got)
	}
	if got := category(t, rep, "Premium scale"); got.Change != "Policy year: 1 to 2 in the model; 1 to 3 in the workbook." {
		t.Errorf("reshaped: %q", got.Change)
	}
	if got := category(t, rep, "Q3 expense: per policy"); got.Link != "tables/q3_expense_per_policy.csv" {
		t.Errorf("new: %q", got.Link)
	}
	if got := category(t, rep, "Broken"); !strings.HasPrefix(got.Why, "Broken, cell A4: ") {
		t.Errorf("refused: %q", got.Why)
	}
	if section(rep, SecEdited) != nil || rep.Edited != 0 || rep.ToApply != 3 || rep.Unreadable != 1 || rep.Button != "Import 3 tables" {
		t.Errorf("report: edited %d, to apply %d, unreadable %d, button %q", rep.Edited, rep.ToApply, rep.Unreadable, rep.Button)
	}
	if s := section(rep, SecSkipped); s == nil || s.Lines[0].Text != "Tabs with no Actuarigo table marker in A1: Notes." {
		t.Errorf("skipped: %+v", s)
	}
	if s := section(rep, SecUnchanged); s == nil || s.Lines[0].Text != "1 table is the same as in the model." || len(s.More) != 1 {
		t.Errorf("unchanged: %+v", s)
	}
	if s := section(rep, SecReshaped); s == nil || !slices.Contains(s.Lines[0].Sub, "Used by: Term › Lapse table.") {
		t.Errorf("reshaped's Used by: %+v", s)
	}
	var order []string
	for _, s := range rep.Sections {
		order = append(order, s.ID)
	}
	if !slices.Equal(order, []string{SecUnreadable, SecNew, SecReshaped, SecChanged, SecUnchanged, SecSkipped}) {
		t.Errorf("sections %v", order)
	}

	// Nothing was written by the report.
	if _, err := os.Stat(filepath.Join(root, "tables", "q3_expense_per_policy.csv")); err == nil {
		t.Error("the report wrote a file")
	}
}

// Your edits will be lost: an exported tab back while the model's file
// changed since the export; the user's own table matched by name; a table
// edited since its import, re-imported.
func TestImportEditsLost(t *testing.T) {
	root, tables := importModel(t)
	dir := t.TempDir()
	lapse := exported(t, root, "tables/lapse_rates.csv")
	atExport := tablebook.RowsSHA256(lapse.table)
	// The model's file changes after the export.
	write(t, filepath.Join(root, "tables", "lapse_rates.csv"), "# actuarigo table: 1\n# name: Lapse rates\n# source: Experience study\n# units: rate\npolicy_year,rate\n1,0.11\n2,0.08\n3,0.06\n")
	back := tab{table: setRate(lapse.table, 2, "0.05"), from: lapse.from, rows: atExport}
	// The user's own table, matched by name (no origin record).
	own := tab{table: setRate(parse(t, filepath.Join(root, "tables", "premium_scale.csv")), 0, "0.9")}
	p := book(t, dir, "Q3 assumptions.xlsx", back, own)
	rep := plan1(t, root, tables(), p, "")
	if got := category(t, rep, "Lapse rates"); got.Category != CatEdited || got.Why != "Its file changed since the workbook was exported from this model." {
		t.Errorf("exported, model changed: %+v", got)
	}
	if got := category(t, rep, "Premium scale"); got.Category != CatEdited || !strings.HasPrefix(got.Why, "This model's own table") {
		t.Errorf("own table by name: %+v", got)
	}
	if rep.Sections[0].ID != SecEdited || !rep.Sections[0].Loud || rep.Sections[0].Heading != EditedHeading || rep.Edited != 2 || rep.Button != "Import and overwrite 2 edited tables" {
		t.Errorf("loud section first: %+v, button %q", rep.Sections[0], rep.Button)
	}
	if l := rep.Sections[0].Lines[0]; l.Text != "Lapse rates (tables/lapse_rates.csv)" || !slices.Contains(l.Sub, "Used by: Term › Lapse table.") {
		t.Errorf("loud line %+v", l)
	}

	// Without the choice nothing is written.
	before, _ := os.ReadFile(filepath.Join(root, "tables", "lapse_rates.csv"))
	res, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: p, Uses: true}, false)
	if err != nil || !res.Stopped || len(res.Written) != 0 || !strings.Contains(res.Words, "Lapse rates, Premium scale") {
		t.Fatalf("stop: %+v, %v", res, err)
	}
	if after, _ := os.ReadFile(filepath.Join(root, "tables", "lapse_rates.csv")); !bytes.Equal(before, after) {
		t.Error("a stopped apply wrote a file")
	}
	// With it, both are overwritten in place, with their provenance.
	Today = func() string { return "2026-11-30" }
	defer func() { Today = func() string { return "" } }()
	res, err = ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: p, Uses: true}, true)
	if err != nil || res.Stopped || len(res.Written) != 2 || res.Words != "Imported from Q3 assumptions.xlsx: 2 tables updated." {
		t.Fatalf("overwrite: %+v, %v", res, err)
	}
	got := parse(t, filepath.Join(root, "tables", "lapse_rates.csv"))
	if got.Metadata.Workbook != "Q3 assumptions.xlsx" || got.Metadata.Imported != "2026-11-30" || got.Metadata.ImportedValues != importedFingerprint(got, EffectiveTags(root, filepath.Join(root, "tables", "lapse_rates.csv"), got.Metadata), tablebook.RowsSHA256(got)) || got.Rows[2][1] != "0.05" {
		t.Errorf("written %+v %v", got.Metadata, got.Rows)
	}

	// Edited since its import: change a rate in the model's copy, then
	// re-import the same workbook.
	raw, _ := os.ReadFile(filepath.Join(root, "tables", "lapse_rates.csv"))
	write(t, filepath.Join(root, "tables", "lapse_rates.csv"), strings.Replace(string(raw), "1,0.1\n", "1,0.12\n", 1))
	newer := tab{table: setRate(back.table, 0, "0.13")}
	p2 := book(t, dir, "Q4 assumptions.xlsx", newer)
	rep = plan1(t, root, tables(), p2, "Q3 assumptions.xlsx")
	if got := category(t, rep, "Lapse rates"); got.Category != CatEdited || got.Why != "Changed in Actuarigo since it was imported from Q3 assumptions.xlsx on 2026-11-30." {
		t.Errorf("edited since import: %+v", got)
	}
	if rep.Button != "Re-import and overwrite 1 edited table" {
		t.Errorf("button %q", rep.Button)
	}
	// Premium scale is no longer in the new workbook: said, left as it is.
	if s := section(rep, SecGone); s == nil || s.Lines[0].Text != "Left as they are: Premium scale." {
		t.Errorf("gone %+v", s)
	}
}

// Re-import matches the tables recorded as from OLD first, by name; a table
// imported and not edited is values changed, quietly. A tab it does not
// find there is matched as an import matches it: the model's own table of
// its name, with other rows, is an update of that table under D10's loud
// rule, never a new file.
func TestReimport(t *testing.T) {
	root, tables := importModel(t)
	dir := t.TempDir()
	Today = func() string { return "2026-09-30" }
	defer func() { Today = func() string { return "" } }()
	lapse := exported(t, root, "tables/lapse_rates.csv")
	q3 := book(t, dir, "Q3.xlsx", tab{table: setRate(lapse.table, 2, "0.05")})
	// An import by name of the user's own table is loud; overwrite it.
	if _, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: q3, Uses: true}, true); err != nil {
		t.Fatal(err)
	}
	// Q3 is gone from the disk; Q4 has a new rate and a new table.
	os.Remove(q3)
	extra := &tablebook.Table{Metadata: yamlx.TableMetadata{Name: "Premium scale"}, Header: []string{"policy_year", "rate"}, Rows: [][]string{{"1", "2"}}}
	q4 := book(t, dir, "Q4.xlsx", tab{table: setRate(lapse.table, 0, "0.2")}, tab{table: extra})
	rep := plan1(t, root, tables(), q4, filepath.Join("gone", "Q3.xlsx"))
	if got := category(t, rep, "Lapse rates"); got.Category != CatChanged {
		t.Errorf("lapse: %+v", got)
	}
	// Premium scale is in the model but not from Q3: matched by its name,
	// the model's own table, loud.
	if got := category(t, rep, "Premium scale"); got.Category != CatEdited || got.Link != "tables/premium_scale.csv" || got.Why != "This model's own table, not imported from a workbook: matched by its name." {
		t.Errorf("not from Q3: %+v", got)
	}
	if rep.Title != "Re-import Q3.xlsx from Q4.xlsx" || rep.Button != "Re-import and overwrite 1 edited table" {
		t.Errorf("%q %q", rep.Title, rep.Button)
	}
	ws := Workbooks(Disk, root, tables())
	if len(ws) != 1 || ws[0].Name != "Q3.xlsx" || ws[0].Tables != 1 || ws[0].Words != "1 table, last imported 2026-09-30" {
		t.Errorf("workbooks %+v", ws)
	}
}

// A re-import whose old workbook no table records is refused, naming the
// workbooks the tables do record (XL3: a typo in OLD made every tab New).
func TestReimportOldNotRecorded(t *testing.T) {
	root, tables := importModel(t)
	dir := t.TempDir()
	lapse := exported(t, root, "tables/lapse_rates.csv")
	q4 := book(t, dir, "Q4.xlsx", tab{table: setRate(lapse.table, 0, "0.2")})
	req := ImportRequest{Root: root, Tables: tables(), Workbook: q4, Old: "Q3.xlsx"}
	if _, err := PlanImport(Disk, req); err == nil || err.Error() != "no table in this model records Q3.xlsx as the workbook it was imported from, and none records a workbook yet: bring tables in with an import first" {
		t.Errorf("no workbook recorded: %v", err)
	}
	Today = func() string { return "2026-09-30" }
	defer func() { Today = func() string { return "" } }()
	q3 := book(t, dir, "Q3.xlsx", tab{table: setRate(lapse.table, 2, "0.05")})
	if _, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: q3}, true); err != nil {
		t.Fatal(err)
	}
	req = ImportRequest{Root: root, Tables: tables(), Workbook: q4, Old: "Q3 typo.xlsx"}
	if _, err := PlanImport(Disk, req); err == nil || err.Error() != "no table in this model records Q3 typo.xlsx as the workbook it was imported from; the workbooks its tables record: Q3.xlsx (1 table, last imported 2026-09-30)" {
		t.Errorf("another workbook recorded: %v", err)
	}
	if res, err := ApplyImport(Disk, req, true); err == nil || res != nil {
		t.Errorf("applied: %+v %v", res, err)
	}
	req.Old = filepath.Join("gone", "q3.XLSX")
	if _, err := PlanImport(Disk, req); err != nil {
		t.Errorf("the recorded workbook, another folder and case: %v", err)
	}
}

// Two model tables of one name: the tab is not imported; the report names
// them.
func TestImportSeveralMatches(t *testing.T) {
	root, tables := importModel(t)
	write(t, filepath.Join(root, "tables", "lapse", "lapse_rates.csv"), "# actuarigo table: 1\n# name: Lapse rates\npolicy_year,rate\n1,0.2\n")
	p := book(t, t.TempDir(), "Q3.xlsx", tab{table: parse(t, filepath.Join(root, "tables", "lapse_rates.csv"))})
	rep := plan1(t, root, tables(), p, "")
	got := category(t, rep, "Lapse rates")
	if got.Category != CatSeveral || !strings.Contains(got.Why, "tables/lapse/lapse_rates.csv, tables/lapse_rates.csv") || rep.ToApply != 0 || rep.Nothing == "" {
		t.Errorf("%+v, to apply %d", got, rep.ToApply)
	}
}

// A prescribed tab: the program's own copy is left out, said once; changed,
// it is new with its line.
func TestImportPrescribed(t *testing.T) {
	root, tables := importModel(t)
	k, ok := LibraryAt("USA_Assets/vm20_table_k.csv")
	if !ok {
		t.Fatal("no Table K")
	}
	own, err := tablebook.ParseTable(k.Raw)
	if err != nil {
		t.Fatal(err)
	}
	// An export records a prescribed table's origin as prescribed:<path>.
	p := book(t, t.TempDir(), "same.xlsx", tab{table: own, from: PrescribedFile + "USA_Assets/vm20_table_k.csv", rows: tablebook.RowsSHA256(own)})
	rep := plan1(t, root, tables(), p, "")
	if got := category(t, rep, own.Metadata.Name); got.Category != CatPrescribed {
		t.Errorf("unchanged prescribed: %+v", got)
	}
	if s := section(rep, SecSkipped); s == nil || !strings.HasPrefix(s.Lines[0].Text, "Prescribed tables the program ships: left out (") {
		t.Errorf("skipped %+v", s)
	}
	p = book(t, t.TempDir(), "changed.xlsx", tab{table: setRate(own, 0, "2")})
	rep = plan1(t, root, tables(), p, "")
	got := category(t, rep, own.Metadata.Name)
	if got.Category != CatNew || got.Note != "The program reads its own copy of this table; this copy is used only where an input names it." || !strings.HasPrefix(got.Link, "tables/vm_20_table_k") {
		t.Errorf("changed prescribed: %+v", got)
	}
}

// The workbook's facts: calculation set to manual, and tabs that pull from
// other workbooks.
func TestImportWorkbookFacts(t *testing.T) {
	root, tables := importModel(t)
	rep := plan1(t, root, tables(), filepath.Join("..", "..", "testdata", "xlsx", "handbuilt_excel_structure.xlsx"), "")
	s := section(rep, SecWorkbook)
	if s == nil || s.Lines[0].Text != "Saved with calculation set to manual: values may be out of date." {
		t.Fatalf("facts %+v", s)
	}
	if len(s.Lines) < 2 || !strings.HasPrefix(s.Lines[1].Text, "Tabs that pull from other workbooks: ") {
		t.Errorf("external: %+v", s.Lines)
	}
	rep = plan1(t, root, tables(), filepath.Join("..", "..", "testdata", "xlsx", "libreoffice_external_link.xlsx"), "")
	if s := section(rep, SecWorkbook); s == nil || !strings.Contains(s.Lines[0].Text, "other workbooks") {
		t.Errorf("external link %+v", s)
	}
	if _, err := PlanImport(Disk, ImportRequest{Root: root, Workbook: filepath.Join("..", "..", "testdata", "xlsx", "libreoffice_old.xls")}); err == nil {
		t.Error("an .xls was read")
	}
}

// Applying: new files with their provenance lines; a refused tab is
// skipped and the rest applied; an updated file keeps its path.
func TestApplyImport(t *testing.T) {
	root, tables := importModel(t)
	Today = func() string { return "2026-11-30" }
	defer func() { Today = func() string { return "" } }()
	lapse := exported(t, root, "tables/lapse_rates.csv")
	lapse.table = setRate(lapse.table, 0, "0.09")
	other := &tablebook.Table{Metadata: yamlx.TableMetadata{Name: "Expenses", Source: "Q3"}, Header: []string{"policy_year", "rate"}, Rows: [][]string{{"1", "50"}}}
	refused, _ := tablebook.WriteTab(other, "Broken")
	refused.Rows[1][0] = xlsx.Cell{}
	write(t, filepath.Join(root, "tables", "expenses.csv"), "# actuarigo table: 1\n# name: Budget\nbudget\n1\n")
	p := book(t, t.TempDir(), "Q3.xlsx", lapse, tab{table: other}, tab{sheet: refused})
	res, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: p, Uses: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Report.Unreadable != 1 || len(res.Written) != 2 || res.Words != "Imported from Q3.xlsx: 1 new table added, 1 table updated. 1 tab could not be read and was left out." {
		t.Fatalf("%+v", res)
	}
	if res.Written[0] != filepath.Join(root, "tables", "lapse_rates.csv") || res.Written[1] != filepath.Join(root, "tables", "expenses_2.csv") {
		t.Errorf("written %v", res.Written)
	}
	got := parse(t, res.Written[1])
	if got.Metadata.Workbook != "Q3.xlsx" || got.Metadata.Imported != "2026-11-30" || got.Metadata.ImportedValues != importedFingerprint(got, EffectiveTags(root, res.Written[1], got.Metadata), tablebook.RowsSHA256(got)) {
		t.Errorf("provenance %+v", got.Metadata)
	}
	if raw, _ := os.ReadFile(filepath.Join(root, "tables", "expenses.csv")); !strings.HasSuffix(string(raw), "budget\n1\n") {
		t.Error("a taken name was overwritten")
	}
	// No temporary file is left beside them.
	des, _ := os.ReadDir(filepath.Join(root, "tables"))
	for _, de := range des {
		if strings.HasPrefix(de.Name(), ".") || strings.HasSuffix(de.Name(), ".tmp") {
			t.Errorf("left %s", de.Name())
		}
	}
	// The same workbook again: unchanged, nothing to apply.
	rep := plan1(t, root, tables(), p, "")
	if rep.ToApply != 0 || category(t, rep, "Lapse rates").Category != CatUnchanged {
		t.Errorf("again: %+v", rep.Tabs)
	}
}

// A tag the file takes from its folder is not written into it.
func TestImportKeepsFolderTags(t *testing.T) {
	root, tables := importModel(t)
	write(t, filepath.Join(root, "tables", "lapse", "shock.csv"), "# actuarigo table: 1\n# name: Shock\n# source: S\npolicy_year,rate\n1,0.1\n")
	tb := parse(t, filepath.Join(root, "tables", "lapse", "shock.csv"))
	tb.Metadata.Kind = yamlx.TableKindLapse // the export writes the effective tag
	same := tab{table: tb, from: "tables/lapse/shock.csv", rows: tablebook.RowsSHA256(tb)}
	rep := plan1(t, root, tables(), book(t, t.TempDir(), "a.xlsx", same), "")
	if got := category(t, rep, "Shock"); got.Category != CatUnchanged {
		t.Errorf("a folder's tag on the tab: %+v", got)
	}
	changed := same
	changed.table = setRate(tb, 0, "0.2")
	if _, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: book(t, t.TempDir(), "b.xlsx", changed)}, false); err != nil {
		t.Fatal(err)
	}
	if got := parse(t, filepath.Join(root, "tables", "lapse", "shock.csv")); got.Metadata.Kind != "" || got.Rows[0][1] != "0.2" {
		t.Errorf("written %+v %v", got.Metadata, got.Rows)
	}
}

// ACT-197: a table laid out across the columns is unchanged by its own
// export (a tab does not say the layout), and an import of new rates keeps
// the layout.
func TestImportKeepsAcrossColumns(t *testing.T) {
	root, tables := importModel(t)
	p := filepath.Join(root, "tables", "lapse", "across.csv")
	write(t, p, "# actuarigo table: 1\n# name: Across\n# kind: lapse\n# source: S\n# index across columns: yes\npolicy_year,rate\n1,0.1\n")
	same := exported(t, root, "tables/lapse/across.csv")
	if got := category(t, plan1(t, root, tables(), book(t, t.TempDir(), "a.xlsx", same), ""), "Across"); got.Category != CatUnchanged {
		t.Errorf("its own export: %+v", got)
	}
	changed := same
	changed.table = setRate(same.table, 0, "0.2")
	if _, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: book(t, t.TempDir(), "b.xlsx", changed)}, false); err != nil {
		t.Fatal(err)
	}
	if got := parse(t, p); !got.Metadata.AcrossColumns || got.Rows[0][1] != "0.2" {
		t.Errorf("written %+v %v", got.Metadata, got.Rows)
	}
}

func TestFileStem(t *testing.T) {
	for in, want := range map[string]string{"2015 VBT, age nearest birthday": "2015_vbt_age_nearest_birthday", "  ": "table", "Con": "con_table", "COM1": "com1_table", "Lapse – Q3!": "lapse_q3"} {
		if got := FileStem(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// formulaAt rewrites the workbook at p: on each sheet of sheets (1 for the
// first), the last number of row 15 (the table's first data row) becomes a
// formula, its saved value x (as Excel saves a cell typed =2*x/2).
func formulaAt(t *testing.T, p string, sheets map[int]float64) {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	cellRE := regexp.MustCompile(`<c r="([A-Z]+)15" s="(\d+)"><v>[^<]*</v></c>`)
	done := 0
	for _, f := range zr.File {
		rc, _ := f.Open()
		raw, _ := io.ReadAll(rc)
		rc.Close()
		for n, x := range sheets {
			if f.Name != "xl/worksheets/sheet"+strconv.Itoa(n)+".xml" {
				continue
			}
			all := cellRE.FindAllSubmatchIndex(raw, -1)
			if len(all) == 0 {
				t.Fatalf("sheet %d has no number in row 15", n)
			}
			m := all[len(all)-1]
			v := strconv.FormatFloat(x, 'f', -1, 64)
			cell := `<c r="` + string(raw[m[2]:m[3]]) + `15" s="` + string(raw[m[4]:m[5]]) + `"><f>2*` + v + `/2</f><v>` + v + `</v></c>`
			raw = append(append(append([]byte{}, raw[:m[0]]...), cell...), raw[m[1]:]...)
			done++
		}
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate})
		w.Write(raw)
	}
	zr.Close()
	zw.Close()
	if done != len(sheets) {
		t.Fatalf("rewrote %d of %d sheets", done, len(sheets))
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The round trip (XL2b, P6): export the starter (XL2a's Export), change
// three rates in the workbook with a formula and one of those tables in the
// model, import it back: two values changed quietly, the one edited in the
// model in the loud section; with the overwrite, every table reads back to
// the workbook's values, each in its own file.
func TestImportRoundTrip(t *testing.T) {
	root, tables := importModel(t)
	proj := filepath.Join(root, "config", "projection.yaml")
	p := filepath.Join(t.TempDir(), "starter tables.xlsx")
	res, err := Export(DiskReader, Disk, proj, p, false)
	if err != nil {
		t.Fatal(err)
	}
	changed := map[string]float64{"config/reserves/table_a_valuation_rates.csv": 0.0425, "config/reserves/payout_valuation_rates.csv": 0.0515, "config/reserves/table_a_nonforfeiture_rates.csv": 0.0475}
	sheets := map[int]float64{}
	for i, x := range res.Tabs {
		if v, ok := changed[x.From]; ok {
			sheets[i+1] = v
		}
	}
	if len(sheets) != 3 {
		t.Fatalf("the export's tabs %+v", res.Tabs)
	}
	formulaAt(t, p, sheets)
	// One of the three is edited in the model since the export.
	rates := filepath.Join(root, "config", "reserves", "table_a_valuation_rates.csv")
	raw, _ := os.ReadFile(rates)
	if !strings.Contains(string(raw), "2016,gt20,0.035") {
		t.Fatalf("the valuation rates moved:\n%s", raw)
	}
	os.WriteFile(rates, []byte(strings.Replace(string(raw), "2016,gt20,0.035", "2016,gt20,0.036", 1)), 0o644)

	req := ImportRequest{Root: root, Tables: tables(), Workbook: p, Uses: true}
	rep, err := PlanImport(Disk, req)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, x := range rep.Tabs {
		counts[x.Category]++
	}
	// Every tab is matched by its origin record (the prescribed Table K,
	// the same as the program's copy, is left out).
	if counts[CatChanged] != 2 || counts[CatEdited] != 1 || counts[CatPrescribed] != 1 || counts[CatUnchanged] != len(res.Tabs)-4 || len(counts) != 4 {
		t.Errorf("categories %v of %d tabs", counts, len(res.Tabs))
	}
	if got := category(t, rep, "table_a_valuation_rates"); got.Category != CatEdited || got.Why != "Its file changed since the workbook was exported from this model." {
		t.Errorf("the table edited in the model: %+v", got)
	}
	done, err := ApplyImport(Disk, req, true)
	if err != nil || len(done.Written) != 3 {
		t.Fatalf("%+v %v", done, err)
	}
	back, err := tablebook.ReadWorkbook(p)
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range res.Tabs {
		if x.From == "prescribed" {
			continue
		}
		f := filepath.Join(root, filepath.FromSlash(x.From))
		if got, want := tablebook.RowsSHA256(parse(t, f)), tablebook.RowsSHA256(back.Tabs[i].Table); got != want {
			t.Errorf("%s does not read back to the workbook's values", x.From)
		}
	}
	if got := parse(t, rates); got.Rows[0][2] != "0.0425" || got.Metadata.Workbook != "starter tables.xlsx" {
		t.Errorf("the overwritten rate %v %+v", got.Rows[0], got.Metadata)
	}
}

// A table the model names outside its folder (a ../ path, as an export
// records it) is never matched, never written: a tab of its name, or with
// its file in the origin record, is a new table in the model's tables/
// folder, and the outside file keeps its bytes even with the overwrite.
func TestImportNeverWritesOutside(t *testing.T) {
	root, tables := importModel(t)
	shared := filepath.Join(filepath.Dir(root), "shared", "2015_vbt_anb.csv")
	inside := filepath.Join(root, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	raw, err := os.ReadFile(inside)
	if err != nil {
		t.Fatal(err)
	}
	write(t, shared, string(raw))
	os.Remove(inside)
	term := filepath.Join(root, "config", "assumptions", "term_base.yaml")
	y, _ := os.ReadFile(term)
	if !strings.Contains(string(y), "tables/USA_Mortality/2015_vbt_anb.csv") {
		t.Fatalf("the term line's mortality moved:\n%.600s", y)
	}
	rel, _ := filepath.Rel(filepath.Dir(term), shared)
	os.WriteFile(term, regexp.MustCompile(`\S*tables/USA_Mortality/2015_vbt_anb.csv`).ReplaceAll(y, []byte(filepath.ToSlash(rel))), 0o644)
	if !slices.ContainsFunc(tables(), func(m ModelTable) bool { return m.File == shared }) {
		t.Fatal("the outside file is not among the model's tables")
	}
	vbt := parse(t, shared)
	from := filepath.ToSlash(yamlx.RelTo(root, shared))
	if !strings.HasPrefix(from, "../") {
		t.Fatalf("origin %q", from)
	}
	p := book(t, t.TempDir(), "Q3.xlsx", tab{table: setRate(vbt, 0, "0.5"), from: from, rows: tablebook.RowsSHA256(vbt)})
	rep := plan1(t, root, tables(), p, "")
	got := category(t, rep, vbt.Metadata.Name)
	if got.Category != CatNew || !strings.HasPrefix(got.Link, "tables/") {
		t.Errorf("the outside table's tab: %+v", got)
	}
	if _, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: p, Uses: true}, true); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(shared); !bytes.Equal(after, raw) {
		t.Error("the file outside the model was written")
	}
}

// Three quarters (review round 1): a re-import moves the record of the
// tables it leaves unchanged to the new workbook (their provenance lines
// only), so the next quarter's re-import finds every table and adds no
// duplicate, an identical copy of the workbook in between included.
func TestReimportQuarters(t *testing.T) {
	root, tables := importModel(t)
	dir := t.TempDir()
	Today = func() string { return "2026-11-30" }
	defer func() { Today = func() string { return "" } }()
	lapse := parse(t, filepath.Join(root, "tables", "lapse_rates.csv"))
	scale := parse(t, filepath.Join(root, "tables", "premium_scale.csv"))
	rates := parse(t, filepath.Join(root, "config", "reserves", "table_a_valuation_rates.csv"))
	apply := func(p, old string, overwrite bool) *ImportResult {
		t.Helper()
		res, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: p, Old: old, Uses: true}, overwrite)
		if err != nil || res.Stopped {
			t.Fatalf("%s: %+v %v", p, res, err)
		}
		return res
	}
	noDuplicates := func() {
		t.Helper()
		for _, m := range tables() {
			if strings.Contains(filepath.Base(m.File), "_2.") {
				t.Fatalf("a duplicate: %s", m.File)
			}
		}
	}
	// Q5: all three imported (the model's own tables: overwritten).
	q5 := book(t, dir, "Q5.xlsx", tab{table: setRate(lapse, 0, "0.11")}, tab{table: setRate(scale, 0, "0.95")}, tab{table: setRate(rates, 0, "0.041"), from: "config/reserves/table_a_valuation_rates.csv", rows: tablebook.RowsSHA256(rates)})
	apply(q5, "", true)
	lapse5, scale5, rates5 := setRate(lapse, 0, "0.11"), setRate(scale, 0, "0.95"), setRate(rates, 0, "0.041")
	// Q6: one table changes; the other two are unchanged and move to Q6.
	q6 := book(t, dir, "Q6.xlsx", tab{table: setRate(lapse5, 1, "0.081")}, tab{table: scale5}, tab{table: rates5, from: "config/reserves/table_a_valuation_rates.csv", rows: tablebook.RowsSHA256(rates5)})
	rep := plan1(t, root, tables(), q6, "Q5.xlsx")
	if rep.ToApply != 1 || rep.Moved != 2 || rep.Button != "Import 1 table" {
		t.Errorf("Q6: to apply %d, moved %d, button %q", rep.ToApply, rep.Moved, rep.Button)
	}
	if s := section(rep, SecUnchanged); s == nil || !slices.Contains(s.Lines[0].Sub, "Their record moves to Q6.xlsx (only the lines that say where they were imported from).") {
		t.Errorf("Q6's unchanged section %+v", s)
	}
	before, _ := os.ReadFile(filepath.Join(root, "tables", "premium_scale.csv"))
	res := apply(q6, "Q5.xlsx", false)
	if len(res.Written) != 3 || res.Words != "Imported from Q6.xlsx: 1 table updated, the record of 2 unchanged tables moved to Q6.xlsx." {
		t.Errorf("Q6 applied: %+v", res)
	}
	after, _ := os.ReadFile(filepath.Join(root, "tables", "premium_scale.csv"))
	if want := strings.Replace(string(before), "# workbook: Q5.xlsx\n", "# workbook: Q6.xlsx\n", 1); string(after) != want {
		t.Errorf("only the record moves:\n%s\nwant:\n%s", after, want)
	}
	noDuplicates()
	// Q7, a byte copy of Q6: nothing to import, every record moves.
	raw, _ := os.ReadFile(q6)
	q7 := filepath.Join(dir, "Q7.xlsx")
	os.WriteFile(q7, raw, 0o644)
	rep = plan1(t, root, tables(), q7, "Q6.xlsx")
	if rep.ToApply != 0 || rep.Moved != 3 || rep.Button != "Move the record of 3 tables to Q7.xlsx" || rep.Nothing != "" {
		t.Errorf("Q7: %d %d %q %q", rep.ToApply, rep.Moved, rep.Button, rep.Nothing)
	}
	apply(q7, "Q6.xlsx", false)
	noDuplicates()
	// Q8: every table found among Q7's; one changes.
	q8 := book(t, dir, "Q8.xlsx", tab{table: setRate(setRate(lapse5, 1, "0.081"), 2, "0.05")}, tab{table: scale5}, tab{table: rates5, from: "config/reserves/table_a_valuation_rates.csv", rows: tablebook.RowsSHA256(rates5)})
	rep = plan1(t, root, tables(), q8, "Q7.xlsx")
	for _, x := range rep.Tabs {
		if x.Category == CatNew {
			t.Errorf("Q8: %s is new", x.Name)
		}
	}
	if rep.ToApply != 1 || rep.Moved != 2 {
		t.Errorf("Q8: to apply %d, moved %d", rep.ToApply, rep.Moved)
	}
	apply(q8, "Q7.xlsx", false)
	noDuplicates()
	if ws := Workbooks(Disk, root, tables()); len(ws) != 1 || ws[0].Name != "Q8.xlsx" || ws[0].Tables != 3 {
		t.Errorf("workbooks %+v", ws)
	}
}

// moveRecord sets only the provenance lines: replaced in place, a missing
// one added after the header lines, every other byte kept.
func TestMoveRecord(t *testing.T) {
	raw := []byte("# note\r\n# actuarigo table: 1\r\n# name: X\r\n# source: S\r\n# workbook: Q5.xlsx\r\n# units: rate\r\nage,rate\r\n1,0.1\r\n")
	m, _ := yamlx.ReadTableMetadata(bytes.NewReader(raw))
	m.Workbook, m.Imported, m.ImportedValues = "Q6.xlsx", "2026-11-30", "abc"
	got, err := moveRecord(raw, m)
	want := "# note\r\n# actuarigo table: 1\r\n# name: X\r\n# source: S\r\n# workbook: Q6.xlsx\r\n# units: rate\r\n# imported: 2026-11-30\r\n# imported values: abc\r\nage,rate\r\n1,0.1\r\n"
	if err != nil || string(got) != want {
		t.Errorf("%v\n%q\nwant\n%q", err, got, want)
	}
}

// D10 (review round 1): an apply confirmed for the edits a report showed
// writes nothing when the edits found then are others (a table edited
// after the report was shown), and says to look at the report again.
func TestApplyConfirmedEdits(t *testing.T) {
	root, tables := importModel(t)
	lapse := exported(t, root, "tables/lapse_rates.csv")
	lapse.table = setRate(lapse.table, 0, "0.2")
	p := book(t, t.TempDir(), "Q3.xlsx", lapse)
	rep := plan1(t, root, tables(), p, "")
	if rep.Edited != 0 || rep.ToApply != 1 {
		t.Fatalf("the report: %+v", rep.Tabs)
	}
	// The table is edited in Actuarigo after the report was shown.
	f := filepath.Join(root, "tables", "lapse_rates.csv")
	raw, _ := os.ReadFile(f)
	edited := []byte(strings.Replace(string(raw), "2,0.08", "2,0.085", 1))
	os.WriteFile(f, edited, 0o644)
	req := ImportRequest{Root: root, Tables: tables(), Workbook: p, Uses: true, Confirm: true}
	for _, overwrite := range []bool{false, true} {
		res, err := ApplyImport(Disk, req, overwrite)
		if err != nil || !res.Stopped || !res.Reopen || len(res.Written) != 0 {
			t.Errorf("overwrite %v: %+v %v", overwrite, res, err)
		}
		if after, _ := os.ReadFile(f); !bytes.Equal(after, edited) {
			t.Fatal("the edit made after the report was overwritten")
		}
	}
	// Shown again, the edit is in the report; confirmed, it is overwritten.
	req.ConfirmedEdits = []string{f}
	if res, err := ApplyImport(Disk, req, true); err != nil || res.Stopped || len(res.Written) != 1 {
		t.Errorf("confirmed: %+v %v", res, err)
	}
}
