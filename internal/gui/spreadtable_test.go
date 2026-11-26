package gui

import (
	"github.com/actuarigo/actuarigo/assumptions"

	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// spreadInputs are the engine's two spread table inputs (assets.go reads
// both through assets.LoadSpreadTable), whatever file holds them.
var spreadInputs = []string{"spreads.table", "spreads.long_term_table"}

// costInputs are the asset rules' default cost tables (VP2c: tableCost);
// the asset file's own rows (defaults.*, also read by WAL) declare none.
var costInputs = []string{"replace.defaults.expected_loss_table", "replace.defaults.downgrade_table"}

// TestSpreadTablesDeclared (VP1b): every row of a spread table input, in
// every document kind (the strategy file, the legacy asset file, the asset
// rules' replace. keys), declares the spread table's shape, and no other
// row does. A spread input drawn without the declaration would be a path
// box with no table page: this fails first.
// The asset file's own cost table rows (a model with no valuation) are as
// before VP2c: no declared shape, so no cost table small print and no
// table page fixed to projection_year (they also read a table by WAL);
// only the asset rules' rows declare the cost shape.
func TestAssetFileCostRowsUnchanged(t *testing.T) {
	for _, k := range []string{"defaults.expected_loss_table", "defaults.downgrade_table"} {
		for _, f := range documentSchemas[docAssets].Fields {
			if f.Key == k && (f.TableShape != "" || f.Kind != kindPath) {
				t.Errorf("assets %s: shape %q kind %q", k, f.TableShape, f.Kind)
			}
		}
		if in := inputOf(k, false, ""); in.Shape != "" || slices.Contains(in.Indexes, "projection_year") && in.OneIndex {
			t.Errorf("assets %s reads as shape %q (%v)", k, in.Shape, in.Indexes)
		}
		if in := inputOf("replace."+k, false, ""); in.Shape != tableCost {
			t.Errorf("asset rules replace.%s: shape %q", k, in.Shape)
		}
	}
}

func TestSpreadTablesDeclared(t *testing.T) {
	seen := 0
	for kind, sch := range documentSchemas {
		for _, f := range sch.Fields {
			spread := slices.Contains(spreadInputs, spreadKey(f.Key)) && (f.Kind == kindPath || f.Kind == kindText)
			if spread {
				seen++
			}
			cost := slices.Contains(costInputs, f.Key)
			shaped, isShaped := shapedInputs[f.Key] // UP1c's three shapes
			switch {
			case isShaped && f.TableShape != shaped:
				t.Errorf("%s %s: declares table shape %q, want %q", kind, f.Key, f.TableShape, shaped)
			case isShaped:
			case cost && f.TableShape != tableCost:
				t.Errorf("%s %s: a cost table input with no table shape declared (meta.Table: tableCost)", kind, f.Key)
			case cost:
			case spread && f.TableShape != tableSpread:
				t.Errorf("%s %s: a spread table input with no table shape declared (meta.Table: tableSpread)", kind, f.Key)
			case !spread && f.TableShape != "":
				t.Errorf("%s %s: declares table shape %q but is no spread table input", kind, f.Key, f.TableShape)
			}
		}
	}
	// The strategy file's two, the legacy asset file's and the asset rules'.
	if seen < 6 {
		t.Errorf("found %d spread table rows, want at least 6", seen)
	}
	// Undeclared, a key is not read as a spread table: the shape comes
	// from the row, never the key's name.
	if in := inputOf("spreads.pbr_rating_table", false, ""); in.Shape != "" {
		t.Errorf("spreads.pbr_rating_table read as shape %q", in.Shape)
	}
	if in := inputOf("not.a.spreads.table", false, ""); in.Shape != "" {
		t.Errorf("an undeclared key ending spreads.table read as shape %q", in.Shape)
	}
}

// writeSpreadModel is a model with a strategy naming a spread table
// (EF1b's layout) and one in the old layout, beside it.
func writeSpreadModel(t *testing.T) (*Server, string) {
	s, dir := newModel(t)
	body := "rating,years_to_maturity,value\nAAA,1,0.0030\nAAA,5,0.0040\nAAA,10,0.0050\nAAA,30,0.0060\nBBB,1,0.0120\nBBB,5,0.0150\nBBB,10,0.0175\nBBB,30,0.0190\n"
	os.WriteFile(filepath.Join(dir, "spreads.csv"), []byte(body), 0o644)
	os.WriteFile(filepath.Join(dir, "old_spreads.csv"), []byte("rating,1,5,10,30\nAAA,0.003,0.004,0.005,0.006\n"), 0o644)
	return s, dir
}

func getJSON(t *testing.T, h func(w *httptest.ResponseRecorder), out any) {
	rec := httptest.NewRecorder()
	h(rec)
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), out) != nil {
		t.Fatalf("%d: %s", rec.Code, rec.Body.String())
	}
}

// TestSpreadTableAPI: the table API for a spread table input gives its
// shape (rows by years to maturity, varied by rating only, always read in
// a straight line between rows, the value an annual spread), its rows,
// its ratings and its small line; a file in the old layout gives EF1b's
// one message; a save lands in the named CSV in EF1b's layout, which the
// engine reads, and a save of the grid unchanged is byte-identical.
func TestSpreadTableAPI(t *testing.T) {
	s, dir := writeSpreadModel(t)
	for _, key := range []string{"spreads.table", "spreads.long_term_table", "replace.spreads.table"} {
		var in tableInput
		getJSON(t, func(w *httptest.ResponseRecorder) {
			handle(s.tableInputAt)(w, httptest.NewRequest("GET", "/api/table/input?key="+key, nil))
		}, &in)
		if in.Shape != tableSpread || in.Format != "generic" || !slices.Equal(in.Indexes, assumptions.HoldingIndexes) || in.Default != "years_to_maturity" ||
			!slices.Equal(in.KeyColumns, []string{"rating"}) || in.Value != "value" || in.Between != "interpolate" || in.BetweenWords == "" || in.ValueLabel != "Annual spread" || !in.Writable {
			t.Errorf("%s: input %+v", key, in)
		}
	}
	grid := func(path string) tableGrid {
		var g tableGrid
		getJSON(t, func(w *httptest.ResponseRecorder) {
			handle(s.tableGridAt)(w, httptest.NewRequest("GET", "/api/table/grid?"+url.Values{"path": {path}, "key": {"spreads.table"}}.Encode(), nil))
		}, &g)
		return g
	}
	p := filepath.Join(dir, "spreads.csv")
	g := grid(p)
	if g.Error != "" || len(g.Rows) != 8 || len(g.Keys) != 1 || g.Keys[0].Name != "rating" || !slices.Equal(g.Keys[0].Values, []string{"AAA", "BBB"}) {
		t.Fatalf("grid: %+v", g)
	}
	if g.Summary != "years to maturity · 4 rows · by rating" {
		t.Errorf("small line %q", g.Summary)
	}
	if old := grid(filepath.Join(dir, "old_spreads.csv")); !strings.Contains(old.Error, "a layout that is no longer read") || !strings.Contains(old.Error, "one row for each rating and years to maturity") {
		t.Errorf("old layout: %q", old.Error)
	}
	orig, _ := os.ReadFile(p)
	write := func(rows [][]string) {
		body, _ := json.Marshal(tableWriteReq{Path: p, Key: "spreads.table", Header: g.Header, Rows: rows})
		rec := httptest.NewRecorder()
		handle(s.tableWrite)(rec, httptest.NewRequest("POST", "/api/table/write", bytes.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("write: %s", rec.Body.String())
		}
	}
	write(g.Rows)
	if now, _ := os.ReadFile(p); !bytes.Equal(now, orig) {
		t.Errorf("saved unchanged, the file changed:\n%s", now)
	}
	rows := slices.Clone(g.Rows)
	rows[5] = []string{"BBB", "5", "0.0160"}
	write(rows)
	now, _ := os.ReadFile(p)
	if want := strings.Replace(string(orig), "BBB,5,0.0150", "BBB,5,0.0160", 1); string(now) != want {
		t.Errorf("saved:\n%s\nwant:\n%s", now, want)
	}
	tab, err := assets.LoadSpreadTable(p, "table")
	if err != nil {
		t.Fatal(err)
	}
	if x, _ := tab.At("BBB", 5); x != 0.016 {
		t.Errorf("BBB at 5 years: %v", x)
	}
}

// TestSpreadTableKeptAsName: the strategy's spread table, opened and saved
// through the generic document API unchanged, stays a plain file name (no
// {file, between}): the declaration adds and moves no key.
func TestSpreadTableKeptAsName(t *testing.T) {
	s, dir := writeSpreadModel(t)
	p := filepath.Join(dir, "strat.yaml")
	text := "format_version: 3\nkind: invest_new_money\ntemplates:\n  - {name: a, term_years: 5, frequency: 2, rating: AAA}\nweights: {a: 1}\nspreads: {table: spreads.csv}\nshortfall: sell_pro_rata\ncash: {rate: 0}\n"
	os.WriteFile(p, []byte(text), 0o644)
	d := apiGetDoc(t, s, docStrategy, p, "")
	if v := d.Values["spreads.table"]; v != "spreads.csv" {
		t.Fatalf("spreads.table read as %#v", v)
	}
	if r := apiSaveDoc(t, s, reqFrom(d, "")); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	if now, _ := os.ReadFile(p); string(now) != text {
		t.Errorf("saved unchanged, the strategy changed:\n%s", now)
	}
}

// TestSpreadTableComment: a spread table with comment lines above its
// header (as the engine reads it, yamlx.CommentRecord) keeps its spread
// shape on the table page: its ratings and small line; written back
// unchanged it is byte-identical, comments included. A VM-20 benchmark
// table (rating, wal_at_valuation, spread; the shipped fixtures start with
// a comment) is read past its comment too and stays a plain table, shown
// as written (no years to maturity, no ratings as tabs).
func TestSpreadTableComment(t *testing.T) {
	s, dir := writeSpreadModel(t)
	p := filepath.Join(dir, "commented.csv")
	body := "# source: made up for the test, every value\n# a second comment\nrating,years_to_maturity,value\nA,1,0.0070\nA,5,0.0090\nBBB,1,0.0120\nBBB,5,0.0150\n"
	os.WriteFile(p, []byte(body), 0o644)
	if _, err := assets.LoadSpreadTable(p, "table"); err != nil {
		t.Fatalf("the engine reads it: %v", err)
	}
	grid := func(path string) tableGrid {
		var g tableGrid
		getJSON(t, func(w *httptest.ResponseRecorder) {
			handle(s.tableGridAt)(w, httptest.NewRequest("GET", "/api/table/grid?"+url.Values{"path": {path}, "key": {"spreads.table"}}.Encode(), nil))
		}, &g)
		return g
	}
	g := grid(p)
	if g.Error != "" || !slices.Equal(g.Header, []string{"rating", "years_to_maturity", "value"}) || len(g.Rows) != 4 ||
		len(g.Keys) != 1 || !slices.Equal(g.Keys[0].Values, []string{"A", "BBB"}) || g.Summary != "years to maturity · 2 rows · by rating" {
		t.Fatalf("the commented spread table: %+v", g)
	}
	out, err := writeTableCSV([]byte(body), g.Header, g.Rows)
	if err != nil || string(out) != body {
		t.Errorf("written back unchanged: %q (%v)", out, err)
	}
	out, _ = writeTableCSV([]byte(body), g.Header, append(slices.Clone(g.Rows[:3]), []string{"BBB", "5", "0.0160"}))
	if want := strings.Replace(body, "BBB,5,0.0150", "BBB,5,0.0160", 1); string(out) != want {
		t.Errorf("an edit keeps the comments:\n%s", out)
	}
	vm, _ := os.ReadFile("../../testdata/reporting/vm20/tables_f_g.csv")
	if !strings.HasPrefix(string(vm), "#") {
		t.Fatal("the VM-20 fixture no longer starts with a comment")
	}
	vp := filepath.Join(dir, "tables_f_g.csv")
	os.WriteFile(vp, vm, 0o644)
	v := grid(vp)
	if v.Error != "" || !slices.Equal(v.Header, []string{"rating", "wal_at_valuation", "spread"}) || len(v.Keys) != 0 || v.Age != -1 || strings.Contains(v.Summary, "years to maturity") {
		t.Errorf("the VM-20 table: %+v", v)
	}
	if out, _ := writeTableCSV(vm, v.Header, v.Rows); !bytes.Equal(out, vm) {
		t.Errorf("the VM-20 table written back unchanged differs")
	}
}
