package modeltables

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/actuarigo/actuarigo/internal/tablebook"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// XL3 question 1 (the walk's A8, A10, B3.6, B4.2): export the starter's
// tables, change two rates in one tab, import, then re-import that
// workbook and a renamed copy of it. The tabs whose tables are in the
// model and unchanged are Unchanged, never New, and nothing is written or
// added for them; a tab that is truly new is still New. The same holds
// when the workbook's hidden names (the origin record) were lost in a
// save: the tabs are then matched by name.
func TestReimportFindsUnchangedTables(t *testing.T) {
	for _, strip := range []bool{false, true} {
		name := "origin record kept"
		if strip {
			name = "hidden names stripped"
		}
		t.Run(name, func(t *testing.T) {
			Today = func() string { return "2026-12-01" }
			defer func() { Today = func() string { return "" } }()
			root, tables := importModel(t)
			dir := t.TempDir()
			p := filepath.Join(dir, "starter tables.xlsx")
			res, err := Export(DiskReader, Disk, filepath.Join(root, "config", "projection.yaml"), p, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Tabs) != 20 {
				t.Fatalf("the starter exports %d tabs, the walk 20", len(res.Tabs))
			}
			const rel = "config/reserves/table_a_valuation_rates.csv"
			sheet := 0
			for i, x := range res.Tabs {
				if x.From == rel {
					sheet = i + 1
				}
			}
			twoRates(t, p, sheet)
			if strip {
				stripNames(t, p)
			}
			files := func() map[string][]byte {
				out := map[string][]byte{}
				for _, m := range tables() {
					raw, err := os.ReadFile(m.File)
					if err != nil {
						t.Fatal(err)
					}
					out[m.File] = raw
				}
				return out
			}
			before := files()

			// The import: one table updated (loud when matched by name:
			// the model's own table), the rest unchanged.
			done, err := ApplyImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: p, Uses: true}, strip)
			if err != nil || done.Stopped || len(done.Written) != 1 || filepath.ToSlash(done.Written[0]) != filepath.ToSlash(filepath.Join(root, rel)) {
				t.Fatalf("the import: %+v %v", done, err)
			}
			counts := map[string]int{}
			for _, x := range done.Report.Tabs {
				counts[x.Category]++
			}
			// Without its record, the starter's copy of a shipped prescribed
			// table (the 2017 CSO) is the program's own copy, left out as a
			// plain import leaves it: not New, nothing written.
			prescribed := 1
			if strip {
				prescribed = 2
			}
			if counts[CatUnchanged] != 19-prescribed || counts[CatPrescribed] != prescribed {
				t.Fatalf("the import's categories %v", counts)
			}
			imported := files()
			if len(imported) != len(before) {
				t.Fatalf("the import added %d tables", len(imported)-len(before))
			}

			// Re-import the same workbook, then a renamed copy (Q4).
			raw, _ := os.ReadFile(p)
			q4 := filepath.Join(dir, "Q4 tables.xlsx")
			os.WriteFile(q4, raw, 0o644)
			for _, wb := range []string{p, q4} {
				req := ImportRequest{Root: root, Tables: tables(), Workbook: wb, Old: filepath.Base(p), Uses: true}
				rep, err := PlanImport(Disk, req)
				if err != nil {
					t.Fatal(err)
				}
				counts := map[string]int{}
				for _, x := range rep.Tabs {
					counts[x.Category]++
				}
				if counts[CatNew] != 0 || counts[CatUnchanged] != 20-prescribed || counts[CatPrescribed] != prescribed || rep.ToApply != 0 {
					t.Errorf("re-import from %s: categories %v, to apply %d", filepath.Base(wb), counts, rep.ToApply)
				}
				if s := section(rep, SecNew); s != nil {
					t.Errorf("re-import from %s lists New: %+v", filepath.Base(wb), s)
				}
				done, err := ApplyImport(Disk, req, false)
				if err != nil || done.Stopped {
					t.Fatalf("re-import from %s: %+v %v", filepath.Base(wb), done, err)
				}
				// Only the imported table's record may move (Q4); nothing
				// else is written and nothing is added.
				for _, f := range done.Written {
					if filepath.ToSlash(f) != filepath.ToSlash(filepath.Join(root, rel)) {
						t.Errorf("re-import from %s wrote %s", filepath.Base(wb), f)
					}
				}
				now := files()
				if len(now) != len(before) {
					t.Errorf("re-import from %s added %d tables", filepath.Base(wb), len(now)-len(before))
				}
				for f, b := range imported {
					if f != filepath.Join(root, rel) && !bytes.Equal(now[f], b) {
						t.Errorf("re-import from %s changed %s", filepath.Base(wb), f)
					}
				}
			}

			// A tab that is truly new is still New.
			extra := &tablebook.Table{Metadata: yamlx.TableMetadata{Name: "Brand new rates"}, Header: []string{"policy_year", "rate"}, Rows: [][]string{{"1", "0.5"}}}
			lapse := exported(t, root, "tables/lapse_rates.csv")
			if strip {
				lapse.from, lapse.rows = "", ""
			}
			q5 := book(t, dir, "Q5 tables.xlsx", lapse, tab{table: extra})
			rep, err := PlanImport(Disk, ImportRequest{Root: root, Tables: tables(), Workbook: q5, Old: "Q4 tables.xlsx", Uses: true})
			if err != nil {
				t.Fatal(err)
			}
			if got := category(t, rep, "Brand new rates"); got.Category != CatNew || got.Link != "tables/brand_new_rates.csv" {
				t.Errorf("the new tab: %+v", got)
			}
			if got := category(t, rep, "Lapse rates"); got.Category != CatUnchanged {
				t.Errorf("the model's own unchanged table: %+v", got)
			}
			if rep.ToApply != 1 {
				t.Errorf("to apply %d", rep.ToApply)
			}
		})
	}
}

// twoRates changes two rates of sheet n of the workbook at p: the last
// number of rows 15 and 16, each up by 0.001.
func twoRates(t *testing.T, p string, n int) {
	t.Helper()
	rewrite(t, p, func(name string, raw []byte) []byte {
		if name != "xl/worksheets/sheet"+strconv.Itoa(n)+".xml" {
			return raw
		}
		for _, row := range []string{"15", "16"} {
			re := regexp.MustCompile(`<c r="([A-Z]+)` + row + `"( s="\d+")?><v>([^<]*)</v></c>`)
			all := re.FindAllSubmatchIndex(raw, -1)
			if len(all) == 0 {
				t.Fatalf("sheet %d has no number in row %s", n, row)
			}
			m := all[len(all)-1]
			v, err := strconv.ParseFloat(string(raw[m[6]:m[7]]), 64)
			if err != nil {
				t.Fatal(err)
			}
			cell := []byte(`<c r="` + string(raw[m[2]:m[3]]) + row + `"` + string(raw[m[4]:m[5]]) + `><v>` + strconv.FormatFloat(v+0.001, 'f', -1, 64) + `</v></c>`)
			raw = append(append(append([]byte{}, raw[:m[0]]...), cell...), raw[m[1]:]...)
		}
		return raw
	})
}

// stripNames drops every defined name from the workbook at p, as a save
// that loses the export's hidden names would.
func stripNames(t *testing.T, p string) {
	t.Helper()
	re := regexp.MustCompile(`(?s)<definedNames>.*?</definedNames>`)
	found := false
	rewrite(t, p, func(name string, raw []byte) []byte {
		if name != "xl/workbook.xml" {
			return raw
		}
		found = re.Match(raw)
		return re.ReplaceAll(raw, nil)
	})
	if !found {
		t.Fatal("the export has no defined names to strip")
	}
	wb, err := tablebook.ReadWorkbook(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range wb.Tabs {
		if origin(x).file != "" || len(x.Names) > 0 {
			t.Fatalf("tab %s keeps its names", x.Sheet)
		}
	}
}

// rewrite rewrites each part of the workbook at p through f.
func rewrite(t *testing.T, p string, f func(name string, raw []byte) []byte) {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, zf := range zr.File {
		rc, _ := zf.Open()
		raw, _ := io.ReadAll(rc)
		rc.Close()
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: zf.Name, Method: zip.Deflate})
		w.Write(f(zf.Name, raw))
	}
	zr.Close()
	zw.Close()
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
