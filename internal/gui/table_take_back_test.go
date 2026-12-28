package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A table file is taken back only by the write that wrote it, once, while it
// is as written and no file of the model names it.
func TestTableTakeBack(t *testing.T) {
	s, files := sn1bStresses(t)
	dir := filepath.Join(filepath.Dir(filepath.Dir(files["all"])), "assets")
	class := filepath.Join(dir, "bonds_assumptions.yaml")
	post := func(h func(*http.Request) (any, error), body any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		handle(h)(rec, httptest.NewRequest("POST", "/", bytes.NewReader(raw)))
		var out map[string]any
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatal(rec.Body.String())
		}
		return out
	}
	table := filepath.Join(dir, "tables", "made.csv")
	write := func() string {
		t.Helper()
		out := post(s.tableWrite, tableWriteReq{Path: table, Key: "investment_expense", Header: []string{"value"}, Rows: [][]string{{"0.01"}}})
		made, _ := out["made"].(string)
		return made
	}
	removed := func(made string) bool {
		t.Helper()
		out := post(s.tableTakeBack, map[string][]string{"made": {made}})
		_, err := os.Stat(table)
		undone := len(out["undone"].([]any)) == 1
		if gone := os.IsNotExist(err); undone != gone {
			t.Errorf("undone %v, the file gone %v", undone, gone)
		}
		return undone
	}
	made := write()
	if made == "" || !removed(made) {
		t.Error("a file just created was not taken back")
	}
	made = write()
	os.WriteFile(table, []byte("value\n0.02\n"), 0o644)
	if removed(made) || removed(made) || removed("no such receipt") || removed("") {
		t.Error("a file changed since was removed")
	}
	os.Remove(table)
	made = write()
	text := sn1bText(t, class)
	if now := strings.Replace(text, "investment_expense: 0.0010", "investment_expense: {from_table: tables/made.csv}", 1); now != text {
		os.WriteFile(class, []byte(now), 0o644)
	} else {
		t.Fatal("the class's file has no investment_expense: 0.0010")
	}
	if removed(made) {
		t.Error("a file the model names was removed")
	}
}
