package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// SN1a §5 (P9): a table changed in a sensitivity is the sensitivity's own
// copy. Without for_sensitivity, POST /api/table/write writes the file the
// page names, which on a sensitivity's page is the base's table (the
// defect §5.1 confirms on main); with it, the sensitivity's copy in its
// folder's tables/, and the base's file is untouched.
func TestSensitivityTableCopy(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	tables := filepath.Join(dir, "tables")
	os.MkdirAll(tables, 0o755)
	mort, _ := os.ReadFile(filepath.Join(td, "../tables/USA_Mortality/2015_preneed_basic_alb.csv"))
	os.WriteFile(filepath.Join(tables, "mort.csv"), mort, 0o644)
	raw = bytes.ReplaceAll(raw, []byte("../tables/USA_Mortality/2015_preneed_basic_alb.csv"), []byte("tables/mort.csv"))
	raw = bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/"))
	base := filepath.Join(dir, "liability_assumptions.yaml")
	os.WriteFile(base, raw, 0o644)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	over := filepath.Join(dir, "sens", "preneed_mort.yaml")
	os.WriteFile(over, []byte("format_version: 2\n\nextends: ../liability_assumptions.yaml\nbasis_name: preneed mort\n"), 0o644)
	baseTable := filepath.Join(tables, "mort.csv")

	write := func(path string) map[string]any {
		g := readTableGrid(path)
		if g.Error != "" {
			t.Fatal(g.Error)
		}
		rows := g.Rows
		rows[0][len(rows[0])-1] = "0.5" // a change in the first row's last rate
		body, _ := json.Marshal(tableWriteReq{Path: path, Key: "mortality.table", Header: g.Header, Rows: rows, ForSensitivity: over})
		rec := httptest.NewRecorder()
		handle(s.tableWrite)(rec, httptest.NewRequest("POST", "/api/table/write", bytes.NewReader(body)))
		var out map[string]any
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("write: %s", rec.Body.String())
		}
		return out
	}
	out := write(baseTable)
	copyPath := filepath.Join(dir, "sens", "tables", "mort_preneed_mort.csv")
	if out["path"] != copyPath || out["rel"] != "tables/mort_preneed_mort.csv" {
		t.Fatalf("written to %v (%v), want the sensitivity's copy", out["path"], out["rel"])
	}
	if now, _ := os.ReadFile(baseTable); !bytes.Equal(now, mort) {
		t.Fatalf("the base's table changed")
	}
	// The page sets the key on the copy and saves the override.
	d := apiGetDoc(t, s, docLiability, over, "preneed")
	req := reqFrom(d, "preneed")
	req.Values["mortality.table"] = []any{map[string]any{"when": map[string]any{}, "value": "tables/mort_preneed_mort.csv"}}
	req.Overrides = append(req.Overrides, "mortality.table")
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	if _, err := assumptions.LoadBasis(over); err != nil {
		t.Fatal(err)
	}
	// The sensitivity reads the copy, the base does not: without the copy
	// the sensitivity no longer loads, the base still does.
	os.Rename(copyPath, copyPath+".away")
	if _, err := assumptions.LoadBasis(over); err == nil || !strings.Contains(err.Error(), "mort_preneed_mort.csv") {
		t.Errorf("the sensitivity does not read its copy: %v", err)
	}
	if _, err := assumptions.LoadBasis(base); err != nil {
		t.Errorf("the base reads the copy: %v", err)
	}
	os.Rename(copyPath+".away", copyPath)
	// A second edit rewrites the sensitivity's own copy.
	if out := write(copyPath); out["path"] != copyPath {
		t.Errorf("a second edit wrote %v", out["path"])
	}
	// A file of that name the sensitivity does not read is never written over.
	if p := sensitivityCopy(filepath.Join(dir, "sens", "x.yaml"), baseTable); p != filepath.Join(dir, "sens", "tables", "mort_x.csv") {
		t.Errorf("copy name %s", p)
	}
	os.WriteFile(filepath.Join(dir, "sens", "tables", "mort_x.csv"), []byte("taken"), 0o644)
	os.WriteFile(filepath.Join(dir, "sens", "x.yaml"), []byte("format_version: 2\n"), 0o644)
	if p := sensitivityCopy(filepath.Join(dir, "sens", "x.yaml"), baseTable); p != filepath.Join(dir, "sens", "tables", "mort_2_x.csv") {
		t.Errorf("over a file the sensitivity does not read: %s", p)
	}
}
