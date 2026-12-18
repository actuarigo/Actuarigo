package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/tablebook"
)

// importBook writes the model files' tables as a workbook at p, each with
// its first row's rate set to the rate given.
func importBook(t *testing.T, p string, files []string, rates []string) {
	t.Helper()
	var entries []tablebook.Entry
	for i, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		tb, err := tablebook.ParseTable(raw)
		if err != nil {
			t.Fatal(err)
		}
		tb.Rows[0] = slices.Clone(tb.Rows[0])
		tb.Rows[0][len(tb.Rows[0])-1] = rates[i]
		entries = append(entries, tablebook.Entry{Table: tb, File: f})
	}
	var b bytes.Buffer
	if err := tablebook.WriteWorkbook(&b, entries); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// importCall is POST path with req, its answer decoded into out.
func importCall(t *testing.T, s *Server, path string, req tablesImportReq, out any) int {
	t.Helper()
	raw, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	h := s.tablesImport
	if strings.HasSuffix(path, "/apply") {
		h = s.tablesImportApply
	}
	handle(h)(rec, httptest.NewRequest("POST", path, bytes.NewReader(raw)))
	if rec.Code == 200 && out != nil {
		decodeBody(t, rec.Body.Bytes(), out)
	}
	return rec.Code
}

// XL2b item 6: POST /api/tables/import answers the report with each table's
// Used by from the Used-by walk (a table the reserve basis names outside
// tables/ among them), the loud section first for the model's own tables
// matched by name; .../apply writes nothing without the overwrite choice
// and, with it, both tables in place with their provenance; the table's
// details then show its provenance line and the Tables view lists the
// workbook for a re-import.
func TestTablesImportAPI(t *testing.T) {
	s, model := packagedStarter(t)
	vbt := filepath.Join(model, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	rates := filepath.Join(model, "config", "reserves", "table_a_valuation_rates.csv")
	wb := filepath.Join(t.TempDir(), "Q3 assumptions.xlsx")
	importBook(t, wb, []string{vbt, rates}, []string{"0.0009", "0.041"})

	var rep modeltables.ImportReport
	if code := importCall(t, s, "/api/tables/import", tablesImportReq{Workbook: wb}, &rep); code != 200 {
		t.Fatalf("import: %d", code)
	}
	if rep.Edited != 2 || rep.Button != "Import and overwrite 2 edited tables" || len(rep.Sections) == 0 || !rep.Sections[0].Loud {
		t.Fatalf("report %+v", rep)
	}
	for _, l := range rep.Sections[0].Lines {
		used := ""
		for _, sub := range l.Sub {
			if strings.HasPrefix(sub, "Used by: ") {
				used = sub
			}
		}
		if used == "" || strings.Contains(used, "nothing in this model") {
			t.Errorf("%s: Used by %q", l.Text, used)
		}
	}
	if l := rep.Sections[0].Lines[1]; l.Text != "table_a_valuation_rates (config/reserves/table_a_valuation_rates.csv)" {
		t.Errorf("the reserve basis's rates: %q", l.Text)
	}

	before, _ := os.ReadFile(vbt)
	var res modeltables.ImportResult
	if code := importCall(t, s, "/api/tables/import/apply", tablesImportReq{Workbook: wb}, &res); code != 200 || !res.Stopped || len(res.Written) != 0 {
		t.Fatalf("apply without the choice: %d %+v", code, res)
	}
	if after, _ := os.ReadFile(vbt); !bytes.Equal(before, after) {
		t.Fatal("written without the choice")
	}
	// D10: the overwrite names the edited tables the report showed; a set
	// that is not the one found now (a table edited after the report was
	// shown) writes nothing, and the page shows the report again.
	var stale modeltables.ImportResult
	if code := importCall(t, s, "/api/tables/import/apply", tablesImportReq{Workbook: wb, OverwriteEdits: true, Edited: []string{vbt}}, &stale); code != 200 || !stale.Stopped || !stale.Reopen || len(stale.Written) != 0 {
		t.Fatalf("apply with another set of edits: %d %+v", code, stale)
	}
	if after, _ := os.ReadFile(vbt); !bytes.Equal(before, after) {
		t.Fatal("written though the edits confirmed were not those found")
	}
	var done modeltables.ImportResult
	if code := importCall(t, s, "/api/tables/import/apply", tablesImportReq{Workbook: wb, OverwriteEdits: true, Edited: []string{rates, vbt}}, &done); code != 200 || done.Stopped || !slices.Equal(done.Written, []string{vbt, rates}) {
		t.Fatalf("apply: %d %+v", code, done)
	}

	g := grid(t, s, rates)
	if g.Provenance != "Imported from Q3 assumptions.xlsx on "+g.Metadata.Imported+"." || g.Metadata.Imported == "" {
		t.Errorf("provenance %q", g.Provenance)
	}
	r := browse(t, s, url.Values{"view": {"1"}})
	if len(r.Workbooks) != 1 || r.Workbooks[0].Name != "Q3 assumptions.xlsx" || r.Workbooks[0].Tables != 2 {
		t.Errorf("workbooks %+v", r.Workbooks)
	}
	// A re-import of the same workbook: both unchanged.
	var again modeltables.ImportReport
	if code := importCall(t, s, "/api/tables/import", tablesImportReq{Workbook: wb, Old: "Q3 assumptions.xlsx"}, &again); code != 200 || again.ToApply != 0 || again.Nothing == "" {
		t.Errorf("again: %d %+v", code, again)
	}
	if code := importCall(t, s, "/api/tables/import", tablesImportReq{Workbook: "relative.xlsx"}, nil); code == 200 {
		t.Error("a relative path was taken")
	}
}

// grid is GET /api/table/grid?path=.
func grid(t *testing.T, s *Server, path string) tableGrid {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.tableGridAt)(rec, httptest.NewRequest("GET", "/api/table/grid?"+url.Values{"path": {path}}.Encode(), nil))
	var g tableGrid
	decodeBody(t, rec.Body.Bytes(), &g)
	return g
}

// The GUI and the command line match among the same tables
// (modeltables.ImportTables): the same workbook gives the same tabs, in the
// same categories, against the same files; only Used by is the GUI's own.
func TestTablesImportSameAsCommandLine(t *testing.T) {
	s, model := packagedStarter(t)
	vbt := filepath.Join(model, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	rates := filepath.Join(model, "config", "reserves", "table_a_valuation_rates.csv")
	sc := filepath.Join(model, "config", "us", "naic", "current_spreads.csv")
	wb := filepath.Join(t.TempDir(), "Q3.xlsx")
	importBook(t, wb, []string{vbt, rates, sc}, []string{"0.0009", "0.041", "0.0123"})
	var gui modeltables.ImportReport
	if code := importCall(t, s, "/api/tables/import", tablesImportReq{Workbook: wb}, &gui); code != 200 {
		t.Fatalf("import: %d", code)
	}
	tables, err := modeltables.ImportTables(modeltables.DiskReader, filepath.Join(model, "config", "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cli, err := modeltables.PlanImport(modeltables.Disk, modeltables.ImportRequest{Root: model, Tables: tables, Workbook: wb})
	if err != nil {
		t.Fatal(err)
	}
	if len(gui.Tabs) != 3 || len(cli.Tabs) != 3 {
		t.Fatalf("tabs %d, %d", len(gui.Tabs), len(cli.Tabs))
	}
	for i := range gui.Tabs {
		g, c := gui.Tabs[i], cli.Tabs[i]
		if g.Sheet != c.Sheet || g.Category != c.Category || g.File != c.File || g.Category != modeltables.CatEdited || c.File == "" {
			t.Errorf("tab %d: GUI %s %s %s, command line %s %s %s", i, g.Sheet, g.Category, g.File, c.Sheet, c.Category, c.File)
		}
		if len(g.UsedBy) == 0 {
			t.Errorf("%s: no Used by in the GUI", g.Sheet)
		}
	}
	if gui.Button != cli.Button || gui.Edited != cli.Edited {
		t.Errorf("GUI %q, command line %q", gui.Button, cli.Button)
	}
}
