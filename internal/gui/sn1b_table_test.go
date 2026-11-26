package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SN1b §5 (P9): a table changed in an asset stress is the stress's own
// copy, on SN1a's for_sensitivity: a class input's table changed from a
// portfolio's stress, and a strategy variant's spread table. The base's
// file is byte-identical, the copy is in the stress's folder's tables/,
// and the stress reads the copy (the run's check fails without it), the
// base not.
func TestAssetStressTableCopy(t *testing.T) {
	s, files := sn1bStresses(t)
	dir := filepath.Dir(filepath.Dir(files["all"]))
	expense := filepath.Join(dir, "assets", "expense.csv")
	os.WriteFile(expense, []byte("rating,value\nA,0.001\nBBB,0.002\n"), 0o644)
	class := filepath.Join(dir, "assets", "bonds_assumptions.yaml")
	os.WriteFile(class, []byte(strings.Replace(sn1bText(t, class), "investment_expense: 0.0010", "investment_expense: {from_table: expense.csv}", 1)), 0o644)
	spreads := filepath.Join(dir, "assets", "spreads.csv")
	for _, c := range []struct {
		name, sens, table, key, kind, set, copy string
	}{
		{"class input", files["portfolio"], expense, "investment_expense", "portfolio_stress", "investment_expense: {from_table: tables/expense_starter_up.csv}\n", "expense_starter_up.csv"},
		{"spreads", files["strategy"], spreads, "spreads.table", "strategy", "spreads: {table: tables/spreads_strategy_variant.csv}\n", "spreads_strategy_variant.csv"},
	} {
		t.Run(c.name, func(t *testing.T) {
			before, _ := os.ReadFile(c.table)
			g := readTableGrid(c.table)
			if g.Error != "" {
				t.Fatal(g.Error)
			}
			rows := g.Rows
			rows[0][len(rows[0])-1] = "0.0123"
			body, _ := json.Marshal(tableWriteReq{Path: c.table, Key: c.key, Header: g.Header, Rows: rows, ForSensitivity: c.sens})
			rec := httptest.NewRecorder()
			handle(s.tableWrite)(rec, httptest.NewRequest("POST", "/api/table/write", bytes.NewReader(body)))
			var out map[string]any
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
				t.Fatalf("write: %s", rec.Body.String())
			}
			copyPath := filepath.Join(filepath.Dir(c.sens), "tables", c.copy)
			if out["path"] != copyPath || out["rel"] != "tables/"+c.copy {
				t.Fatalf("written to %v (%v), want the stress's copy", out["path"], out["rel"])
			}
			if now, _ := os.ReadFile(c.table); !bytes.Equal(now, before) {
				t.Fatal("the base's table changed")
			}
			os.WriteFile(c.sens, []byte(sn1bText(t, c.sens)+c.set), 0o644)
			if err := s.checkInRun(docKind(c.kind), c.sens); err != nil {
				t.Fatalf("the stress over its copy: %v", err)
			}
			os.Rename(copyPath, copyPath+".away")
			if err := s.checkInRun(docKind(c.kind), c.sens); err == nil || !strings.Contains(err.Error(), c.copy) {
				t.Errorf("the stress does not read its copy: %v", err)
			}
			os.Rename(copyPath+".away", copyPath)
		})
	}
	// The run with the stresses reads them: the class check over the
	// class's own file and the base's table still loads.
	if err := s.checkInRun(docAssetClass, class); err != nil {
		t.Errorf("the class's own file: %v", err)
	}
}
