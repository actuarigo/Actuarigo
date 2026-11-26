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

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/reserves"
)

// shapedInputs are the rows declaring UP1c's three shapes: the yearly
// averages (the valuation file's net premium reserve series), a default
// cost by rating and WAL (NAIC Table A) and a spread by rating and WAL
// (Tables F and G, H and I), on the asset file's VM-20 default cost rows
// and their asset rules copies.
var shapedInputs = map[string]string{
	"us_stat.vm20.npr_rates.series":           tableAverages,
	"defaults.baseline_table":                 tableCostWAL,
	"defaults.current_spread_table":           tableSpreadWAL,
	"defaults.long_term_spread_table":         tableSpreadWAL,
	"replace.defaults.baseline_table":         tableCostWAL,
	"replace.defaults.current_spread_table":   tableSpreadWAL,
	"replace.defaults.long_term_spread_table": tableSpreadWAL,
}

// shapedFixtures are a fixture file of each shape (the engine's own test
// inputs), with a key declaring it.
var shapedFixtures = []struct{ shape, key, file string }{
	{tableAverages, "us_stat.vm20.npr_rates.series", "../../testdata/us_stat/moodys_june30.csv"},
	{tableCostWAL, "replace.defaults.baseline_table", "../../testdata/reporting/us_stat_two_entities/naic/2026-01-31/table_a.csv"},
	{tableSpreadWAL, "replace.defaults.current_spread_table", "../../testdata/reporting/us_stat_two_entities/naic/2026-01-31/tables_f_g.csv"},
	{tableSpreadWAL, "replace.defaults.long_term_spread_table", "../../testdata/reporting/us_stat_two_entities/naic/2026-01-31/tables_h_i.csv"},
}

// TestShapedTablesDeclared: each of the three shapes is declared on its
// rows (served as the field's table_shape) and gives the table page its
// input: the yearly averages as the file holds them (a row a year, the two
// averages as columns headed in words, rows added, a new table's columns);
// the cost and spread tables by WAL, varied by rating, read at the
// nearest row.
func TestShapedTablesDeclared(t *testing.T) {
	for key, shape := range shapedInputs {
		if got := tableShapeOf(key); got != shape {
			t.Errorf("%s: shape %q, want %q", key, got, shape)
		}
		in := inputOf(key, false, "")
		if in.Shape != shape || !in.Checked || !in.Writable {
			t.Errorf("%s: input %+v", key, in)
		}
		switch shape {
		case tableAverages:
			if in.Format != "averages" || in.Rows != "year" || !in.AddRows || !slices.Equal(in.NewHeader, []string{"year", "moodys_12m", "moodys_36m"}) ||
				in.ColumnWords["moodys_12m"] != "12 months to June 30" || in.ColumnWords["moodys_36m"] != "36 months to June 30" {
				t.Errorf("%s: input %+v", key, in)
			}
		default:
			if in.Format != "generic" || !slices.Equal(in.Indexes, assumptions.HoldingIndexes) || in.Default != assumptions.IndexWALAtValuation || !slices.Equal(in.KeyColumns, []string{"rating"}) ||
				in.IndexWords["wal_at_valuation"] != "Weighted average life (years)" || in.Between != "nearest" || in.BetweenWords == "" {
				t.Errorf("%s: input %+v", key, in)
			}
			if want := map[string]string{tableCostWAL: "rate", tableSpreadWAL: "spread"}[shape]; in.Value != want {
				t.Errorf("%s: value column %q, want %q", key, in.Value, want)
			}
		}
	}
	// The served field carries it.
	for _, f := range documentSchemas[docValuation].Fields {
		if f.Key == "us_stat.vm20.npr_rates.series" && f.TableShape != tableAverages {
			t.Errorf("the valuation's series is served with shape %q", f.TableShape)
		}
	}
}

// shapedModel is a model with a copy of each fixture beside it.
func shapedModel(t *testing.T) (*Server, string, map[string]string) {
	t.Helper()
	s, dir := newModel(t)
	paths := map[string]string{}
	for _, f := range shapedFixtures {
		raw, err := os.ReadFile(f.file)
		if err != nil {
			t.Fatal(err)
		}
		sub := filepath.Join(dir, "tables", filepath.Base(filepath.Dir(f.file)))
		os.MkdirAll(sub, 0o755)
		p := filepath.Join(sub, filepath.Base(f.file))
		os.WriteFile(p, raw, 0o644)
		paths[f.key] = p
	}
	return s, dir, paths
}

func shapedGridOf(t *testing.T, s *Server, path, key string) tableGrid {
	t.Helper()
	var g tableGrid
	getJSON(t, func(w *httptest.ResponseRecorder) {
		handle(s.tableGridAt)(w, httptest.NewRequest("GET", "/api/table/grid?"+url.Values{"path": {path}, "key": {key}}.Encode(), nil))
	}, &g)
	return g
}

// writeShaped writes a table through POST /api/table/write: its status
// and body.
func writeShaped(s *Server, path, key string, header []string, rows [][]string) (int, string) {
	body, _ := json.Marshal(tableWriteReq{Path: path, Key: key, Header: header, Rows: rows})
	rec := httptest.NewRecorder()
	handle(s.tableWrite)(rec, httptest.NewRequest("POST", "/api/table/write", bytes.NewReader(body)))
	return rec.Code, rec.Body.String()
}

// checkShapedAt asks POST /api/table/check.
func checkShapedAt(t *testing.T, s *Server, path, key string, header []string, rows [][]string) shapeChecked {
	t.Helper()
	body, _ := json.Marshal(tableCheckReq{Path: path, Key: key, Header: header, Rows: rows})
	var c shapeChecked
	getJSON(t, func(w *httptest.ResponseRecorder) {
		handle(s.tableCheck)(w, httptest.NewRequest("POST", "/api/table/check", bytes.NewReader(body)))
	}, &c)
	return c
}

// TestShapedTablesOnThePage (§3.1): each fixture opened on the table page
// (its grid read for its key): its small line and read-back the server's
// (the yearly averages' last year: "through 2025"); saved unchanged it is
// byte-identical, its source comment kept; one value changed, the file
// differs in that value only; a file of another shape is refused in words;
// a percent typed for a decimal is refused in words, nothing written.
func TestShapedTablesOnThePage(t *testing.T) {
	s, _, paths := shapedModel(t)
	for _, f := range shapedFixtures {
		p := paths[f.key]
		g := shapedGridOf(t, s, p, f.key)
		if g.Error != "" || g.Input == nil || g.Input.Shape != f.shape {
			t.Fatalf("%s: grid %+v", f.key, g)
		}
		orig, _ := os.ReadFile(p)
		if !strings.HasPrefix(string(orig), "#") {
			t.Fatalf("%s: the fixture no longer starts with a source note", f.file)
		}
		// Its words.
		switch f.shape {
		case tableAverages:
			if g.Summary != "by year · 45 years · through 2025" || g.Through != "through 2025" || g.Age != 0 || len(g.Keys) != 0 ||
				g.Words != "moodys_june30.csv: the averages of the 12 and of the 36 months to June 30, for each year from 1981 through 2025." {
				t.Errorf("%s: words %q %q %q (age %d, keys %v)", f.key, g.Summary, g.Words, g.Through, g.Age, g.Keys)
			}
		default:
			if g.Summary != "weighted average life · 4 rows · by rating" || len(g.Keys) != 1 || g.Keys[0].Name != "rating" || len(g.Keys[0].Values) < 2 {
				t.Errorf("%s: words %q keys %+v", f.key, g.Summary, g.Keys)
			}
			if !strings.Contains(g.Shape, "weighted average life (years)") || !strings.HasSuffix(g.Shape, "Varies by rating") {
				t.Errorf("%s: shape words %q", f.key, g.Shape)
			}
		}
		// Saved unchanged: byte-identical, the source note kept.
		if code, body := writeShaped(s, p, f.key, g.Header, g.Rows); code != 200 {
			t.Fatalf("%s: write: %s", f.key, body)
		}
		if now, _ := os.ReadFile(p); !bytes.Equal(now, orig) {
			t.Errorf("%s: saved unchanged, the file changed:\n%s", f.key, now)
		}
		// One value changed: that value only.
		rows := slices.Clone(g.Rows)
		r := slices.Clone(rows[1])
		was := strings.Join(r, ",")
		r[len(r)-1] = "0.0123"
		rows[1] = r
		if code, body := writeShaped(s, p, f.key, g.Header, rows); code != 200 {
			t.Fatalf("%s: write: %s", f.key, body)
		}
		now, _ := os.ReadFile(p)
		if want := strings.Replace(string(orig), was, strings.Join(r, ","), 1); string(now) != want {
			t.Errorf("%s: saved:\n%s\nwant one value changed", f.key, now)
		}
		// A percent: refused in words by the check and by the write.
		bad := slices.Clone(rows)
		b := slices.Clone(bad[2])
		b[len(b)-1] = "5.5"
		bad[2] = b
		c := checkShapedAt(t, s, p, f.key, g.Header, bad)
		if !strings.Contains(c.Problem, "looks like a percent") || !strings.Contains(c.Problem, "0.055 for 5.5%") || !strings.Contains(c.Problem, filepath.Base(p)) {
			t.Errorf("%s: percent: %q", f.key, c.Problem)
		}
		if code, body := writeShaped(s, p, f.key, g.Header, bad); code == 200 || !strings.Contains(body, "looks like a percent") {
			t.Errorf("%s: a percent written: %d %s", f.key, code, body)
		}
		if again, _ := os.ReadFile(p); !bytes.Equal(again, now) {
			t.Errorf("%s: a refused table was written", f.key)
		}
		if c := checkShapedAt(t, s, p, f.key, g.Header, rows); c.Problem != "" {
			t.Errorf("%s: the table as saved is refused: %q", f.key, c.Problem)
		}
	}
	// A file of another shape: refused in words, by its name, saying what
	// the shape holds.
	for _, w := range []struct{ key, file, holds string }{
		{"us_stat.vm20.npr_rates.series", paths["replace.defaults.baseline_table"], "averages by year of the 12 and 36 months to June 30"},
		{"replace.defaults.baseline_table", paths["us_stat.vm20.npr_rates.series"], "default costs by rating and weighted average life"},
		{"replace.defaults.current_spread_table", paths["replace.defaults.baseline_table"], "spreads by rating and weighted average life"},
	} {
		g := shapedGridOf(t, s, w.file, w.key)
		if !strings.Contains(g.Error, filepath.Base(w.file)+" is not a table of "+w.holds) {
			t.Errorf("%s on %s: %q", w.key, filepath.Base(w.file), g.Error)
		}
		noEngineNames(t, w.key+" on "+filepath.Base(w.file), g.Error)
	}
	// The columns are named by the page's own headings.
	for key, want := range map[string]string{
		"us_stat.vm20.npr_rates.series":         "with the columns Year, 12 months to June 30 and 36 months to June 30 (each average a decimal: 0.0559 for 5.59%)",
		"replace.defaults.baseline_table":       "with the columns Rating, Weighted average life (years) and Annual default cost (",
		"replace.defaults.current_spread_table": "with the columns Rating, Weighted average life (years) and Annual spread (",
	} {
		other := paths["replace.defaults.baseline_table"]
		if key == "replace.defaults.baseline_table" {
			other = paths["us_stat.vm20.npr_rates.series"]
		}
		if g := shapedGridOf(t, s, other, key); !strings.Contains(g.Error, want) {
			t.Errorf("%s: %q, want %q in it", key, g.Error, want)
		}
	}
	// The reader's own refusal names a column by its heading too.
	bad := filepath.Join(filepath.Dir(paths["replace.defaults.baseline_table"]), "bad_series.csv")
	if c := checkShapedAt(t, s, bad, "us_stat.vm20.npr_rates.series", []string{"year", "moodys_12m", "moodys_36m"}, [][]string{{"2025", "abc", "0.0544"}}); !strings.Contains(c.Problem, "12 months to June 30") {
		t.Errorf("the reader's refusal %q", c.Problem)
	} else {
		noEngineNames(t, "the reader's refusal", c.Problem)
	}
	// The spread table of years to maturity (VP1b's) is another shape too.
	sp := filepath.Join(filepath.Dir(paths["replace.defaults.baseline_table"]), "ytm.csv")
	os.WriteFile(sp, []byte("rating,years_to_maturity,value\nA,1,0.007\n"), 0o644)
	if g := shapedGridOf(t, s, sp, "replace.defaults.current_spread_table"); !strings.Contains(g.Error, "is not a table of spreads by rating and weighted average life") {
		t.Errorf("a spread table by years to maturity: %q", g.Error)
	}
}

// TestShapedNewTables (§3.2): a new table of each shape, as its table page
// writes it (the averages' own columns; a long table by rating and WAL),
// saves a file the engine's reader accepts, read back through the reader.
func TestShapedNewTables(t *testing.T) {
	s, dir, _ := shapedModel(t)
	// The yearly averages: the input's own new header.
	in := inputOf("us_stat.vm20.npr_rates.series", false, "")
	p := filepath.Join(dir, "tables", "new_series.csv")
	empty := checkShapedAt(t, s, p, in.Key, in.NewHeader, nil)
	if empty.Problem != "" || empty.Words != textNoYears {
		t.Errorf("a new table with no rows: %+v", empty)
	}
	if code, body := writeShaped(s, p, in.Key, in.NewHeader, [][]string{{"2024", "0.0557", "0.0475"}, {"2025", "0.0559", "0.0544"}}); code != 200 {
		t.Fatalf("write: %s", body)
	}
	series, err := reserves.LoadRateSeries(p)
	if err != nil {
		t.Fatal(err)
	}
	avg, err := series.Averages("moodys_12m", "moodys_36m")
	if err != nil || len(avg) != 2 || avg[2025].M12 != 559 || avg[2025].M36 != 544 {
		t.Errorf("read back: %v %v", avg, err)
	}
	if g := shapedGridOf(t, s, p, in.Key); g.Through != "through 2025" {
		t.Errorf("the new table holds %q", g.Through)
	}
	// The shipped fixture the engine's tests read has the same columns.
	fx, _ := os.ReadFile("../../testdata/us_stat/moodys_june30.csv")
	if !strings.Contains(string(fx), "\n"+strings.Join(in.NewHeader, ",")+"\n") {
		t.Errorf("the engine's fixture's header is not the new table's %v", in.NewHeader)
	}
	// Cost and spread by WAL.
	for _, sh := range []struct{ key, value string }{{"replace.defaults.baseline_table", "rate"}, {"replace.defaults.current_spread_table", "spread"}} {
		in := inputOf(sh.key, false, "")
		header := []string{"rating", in.Default, in.Value}
		p := filepath.Join(dir, "tables", "new_"+sh.value+".csv")
		rows := [][]string{{"PBR3", "1", "0.0010"}, {"PBR3", "10", "0.0020"}, {"PBR6", "1", "0.0030"}, {"PBR6", "10", "0.0040"}}
		if code, body := writeShaped(s, p, sh.key, header, rows); code != 200 {
			t.Fatalf("%s: write: %s", sh.key, body)
		}
		tab, err := assumptions.LoadHoldingTable(p, sh.key, sh.value, []string{assumptions.IndexWALAtValuation})
		if err != nil || tab.Index() != assumptions.IndexWALAtValuation {
			t.Errorf("%s: read back: %v (index %q)", sh.key, err, tab.Index())
		}
	}
}

// TestShapedDrawerList (§2.3): the drawer's list for a key of the three
// shapes is the model's tables of that shape, wherever in the model's
// folder they are (both closes' tables, each with its folder), and the
// field's own folder's; a spread table by years to maturity lists its
// folder as before ({listed: false}).
func TestShapedDrawerList(t *testing.T) {
	s, dir, paths := shapedModel(t)
	other := filepath.Join(dir, "naic", "2027-01-31")
	os.MkdirAll(other, 0o755)
	raw, _ := os.ReadFile(paths["replace.defaults.current_spread_table"])
	os.WriteFile(filepath.Join(other, "tables_f_g.csv"), raw, 0o644)
	// A run's output folder is passed over.
	out := filepath.Join(dir, "out", "base")
	os.MkdirAll(out, 0o755)
	os.WriteFile(filepath.Join(out, "run_inputs.csv"), []byte("file\n"), 0o644)
	os.WriteFile(filepath.Join(out, "copy.csv"), raw, 0o644)
	list := func(key, at string) (bool, []shapedTableFile) {
		var r struct {
			Listed bool              `json:"listed"`
			Tables []shapedTableFile `json:"tables"`
		}
		getJSON(t, func(w *httptest.ResponseRecorder) {
			handle(s.tableShaped)(w, httptest.NewRequest("GET", "/api/table/shaped?"+url.Values{"key": {key}, "dir": {at}}.Encode(), nil))
		}, &r)
		return r.Listed, r.Tables
	}
	listed, ts := list("replace.defaults.current_spread_table", "")
	var got []string
	for _, x := range ts {
		got = append(got, x.Folder+"/"+x.Name)
	}
	// Tables F and G and H and I are both spreads by rating and WAL.
	if want := []string{"naic/2027-01-31/tables_f_g.csv", "tables/2026-01-31/tables_f_g.csv", "tables/2026-01-31/tables_h_i.csv"}; !listed || !slices.Equal(got, want) {
		t.Errorf("listed %v: %v, want %v", listed, got, want)
	}
	if _, ts := list("replace.defaults.baseline_table", ""); len(ts) != 1 || ts[0].Name != "table_a.csv" {
		t.Errorf("Table A's list: %+v", ts)
	}
	// A folder outside the model's (the series beside the engine's fixtures).
	ext := t.TempDir()
	fx, _ := os.ReadFile("../../testdata/us_stat/moodys_june30.csv")
	os.WriteFile(filepath.Join(ext, "moodys.csv"), fx, 0o644)
	if _, ts := list("us_stat.vm20.npr_rates.series", ext); len(ts) != 2 || !slices.ContainsFunc(ts, func(x shapedTableFile) bool { return x.Name == "moodys.csv" && x.Folder == filepath.ToSlash(ext) }) {
		t.Errorf("the series' list: %+v", ts)
	}
	if listed, _ := list("spreads.table", ""); listed {
		t.Error("a spread table by years to maturity is listed by shape")
	}
}

// noEngineNames fails when a refusal shown on a page names a column as the
// engine's file does (moodys_12m, wal_at_valuation, ...): the page's words
// only.
func noEngineNames(t *testing.T, what, text string) {
	t.Helper()
	for _, n := range []string{"moodys_12m", "moodys_36m", "wal_at_valuation", "years_to_maturity", "rating,", "rate,", "spread)"} {
		if strings.Contains(text, n) {
			t.Errorf("%s: %q names the engine's column %q", what, text, strings.Trim(n, " ,)"))
		}
	}
}
