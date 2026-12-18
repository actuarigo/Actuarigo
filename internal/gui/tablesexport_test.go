package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/tablebook"
)

// XL2a item 4: GET /api/tables/export offers "<model folder> tables.xlsx"
// in the model's folder; POST /api/tables/export writes every table the
// model uses there (modeltables.Export, the command line's code), says how
// many went where, never writes over a file (" (2)"), and changes nothing
// in the model. This model's tables, the prescribed ones added, are the
// workbook's tabs.
func TestTablesExport(t *testing.T) {
	s, model := packagedStarter(t)
	start := func() map[string]string {
		rec := httptest.NewRecorder()
		handle(s.tablesExportStart)(rec, httptest.NewRequest("GET", "/api/tables/export", nil))
		var out map[string]string
		decodeBody(t, rec.Body.Bytes(), &out)
		return out
	}
	post := func(req tablesExportReq) (*httptest.ResponseRecorder, modeltables.ExportResult) {
		raw, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		handle(s.tablesExport)(rec, httptest.NewRequest("POST", "/api/tables/export", bytes.NewReader(raw)))
		var out modeltables.ExportResult
		if rec.Code == 200 {
			decodeBody(t, rec.Body.Bytes(), &out)
		}
		return rec, out
	}
	at := start()
	if at["dir"] != model || at["name"] != "model tables.xlsx" {
		t.Fatalf("start %v", at)
	}
	before := treeBytes(t, model)
	rec, r := post(tablesExportReq{Dir: at["dir"], Name: at["name"]})
	if rec.Code != 200 {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}
	file := filepath.Join(model, "model tables.xlsx")
	if r.File != file || r.Words != "20 tables written to model tables.xlsx in "+model+"." || len(r.Notes) != 0 {
		t.Errorf("export: %+v", r)
	}
	after := treeBytes(t, model)
	delete(after, "model tables.xlsx")
	if len(before) != len(after) {
		t.Error("the export added or removed a file of the model")
	}
	for k, v := range before {
		if !bytes.Equal(after[k], v) {
			t.Errorf("the export changed %s", k)
		}
	}
	// This model's rows (every named table) are among the tabs.
	m := browserPlaceOf(t, browse(t, s, map[string][]string{"view": {"1"}}), placeModel)
	var from []string
	for _, x := range r.Tabs {
		from = append(from, x.From)
	}
	for _, x := range m.Tables {
		if x.Small == smallNotUsed {
			continue
		}
		rel, _ := filepath.Rel(model, x.Path)
		if !slices.Contains(from, filepath.ToSlash(rel)) {
			t.Errorf("This model lists %s, the export does not", rel)
		}
	}
	wb, err := tablebook.ReadWorkbook(file)
	if err != nil || len(wb.Tabs) != len(r.Tabs) {
		t.Fatalf("read back: %v", err)
	}
	// The name offered next is free; a second export never writes over the
	// first.
	if at = start(); at["name"] != "model tables (2).xlsx" {
		t.Errorf("the name offered next %q", at["name"])
	}
	first, _ := os.ReadFile(file)
	if rec, r = post(tablesExportReq{Dir: model, Name: "model tables"}); rec.Code != 200 || r.File != filepath.Join(model, "model tables (2).xlsx") {
		t.Errorf("a taken name: %d %+v", rec.Code, r)
	}
	if again, _ := os.ReadFile(file); !bytes.Equal(again, first) {
		t.Error("the first workbook was written over")
	}
	for _, bad := range []tablesExportReq{{Dir: "relative", Name: "x.xlsx"}, {Dir: model, Name: ""}, {Dir: model, Name: "a/b.xlsx"}, {Dir: filepath.Join(model, "nope"), Name: "x.xlsx"}} {
		if rec, _ := post(bad); rec.Code == 200 {
			t.Errorf("%+v: written", bad)
		}
	}
}

// treeBytes is every file under dir (slash paths from it) and its bytes.
func treeBytes(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			raw, _ := os.ReadFile(p)
			out[filepath.ToSlash(rel)] = raw
		}
		return nil
	})
	return out
}
