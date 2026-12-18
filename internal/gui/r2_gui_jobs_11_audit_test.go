package gui

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func auditSalesPlan(t *testing.T, s *Server, path string, line string) map[string]any {
	t.Helper()
	var out map[string]any
	serve(t, handle(s.salesPlan), "GET", "/api/newsales/plan?path="+url.QueryEscape(path)+"&line="+url.QueryEscape(line), nil, &out)
	return out
}

func auditSaveSales(t *testing.T, s *Server, req salesSaveReq) map[string]any {
	t.Helper()
	var out map[string]any
	serve(t, handle(s.saveSalesPlan), "POST", "/api/newsales/plan", req, &out)
	return out
}

func salesAuditFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const auditCells = "plan_code,sex,issue_age,face,face_growth,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,weight\n" +
	"T10,M,35,250000,0.00,annual,10,190.00,N,,,N,,10,,standard,nonsmoker,,1\n"

const auditSalesIssues = "issues:\n  - {from: 2027-01, to: 2027-12, policies_per_month: 10}\n"

// The two plans' schedules remain separate. Both see the edit to the
// inherited cells, while a child with its own cells is not in the note.
func TestAuditEditSalesRewritesSharedCells(t *testing.T) {
	s, td := recentServer(t)
	w := func(n, c string) { salesAuditFile(t, filepath.Join(td, n), c) }
	w("shared_cells.csv", auditCells)
	w("own_cells.csv", auditCells)
	w("base_plan.yaml", "cells: shared_cells.csv\ncells_layout: builtin:standard\n"+auditSalesIssues)
	w("a_plan.yaml", "extends: mid_plan.yaml\n")
	w("mid_plan.yaml", "extends: base_plan.yaml\n")
	w("b_plan.yaml", "extends: base_plan.yaml\nissues:\n  - {from: 2027-01, to: 2027-12, policies_per_month: 99}\n")
	w("own_plan.yaml", "extends: base_plan.yaml\ncells: own_cells.csv\n")
	w("recent_projection.yaml", "valuation_date: 2026-12-31\nhorizon_years: 15\nlines_of_business:\n"+
		"  - {name: a, product: term, new_business: a_plan.yaml}\n"+
		"  - {name: b, product: term, new_business: b_plan.yaml}\n"+
		"  - {name: own, product: term, new_business: own_plan.yaml}\n")

	pa := filepath.Join(td, "a_plan.yaml")
	a := auditSalesPlan(t, s, pa, "a")
	if names := anyStrings(a["shared_with"]); !slices.Equal(names, []string{"b"}) {
		t.Errorf("other lines using the shared mix: %v, want [b]", names)
	}
	bPath := filepath.Join(td, "b_plan.yaml")
	bBefore := read(t, bPath)
	edited := strings.Replace(auditCells, "T10,M,35", "T10,F,60", 1)
	out := auditSaveSales(t, s, salesSaveReq{Line: "a", Path: pa, Values: map[string]any{"cells_layout": "builtin:standard"}, Cells: edited})
	if out["ok"] != true {
		t.Fatalf("shared save: %v", out)
	}
	for _, line := range []string{"a", "b"} {
		out := auditSalesPlan(t, s, filepath.Join(td, line+"_plan.yaml"), line)
		got := out["rows"].([]any)[0].([]any)
		if got[1] != "F" || got[2] != "60" {
			t.Errorf("%s did not see the edit to the shared mix: sex %v age %v", line, got[1], got[2])
		}
	}
	if read(t, bPath) != bBefore || read(t, filepath.Join(td, "own_cells.csv")) != auditCells {
		t.Error("the other schedule or independent cells changed")
	}
	if read(t, filepath.Join(td, "shared_cells.csv")) != edited {
		t.Error("the edit did not write to the shared cells")
	}
}

func TestAuditNewSalesCellsNoExistsCheck(t *testing.T) {
	for _, name := range []string{"sales_x.yaml", "sales_x_cells.csv", "Sales_X_Cells.csv", "liability_assumptions_x.yaml"} {
		t.Run(name, func(t *testing.T) {
			s, td := recentServer(t)
			dst := filepath.Join(td, name)
			before := "another sales mix's file\n"
			salesAuditFile(t, dst, before)
			req := salesSaveReq{Line: "x", Path: filepath.Join(td, "sales_x.yaml"), Cells: auditCells,
				Values: map[string]any{"cells_layout": "builtin:standard"}, Create: &productsReq{Product: "term"}}
			out := auditSaveSales(t, s, req)
			if out["ok"] != false || !strings.Contains(strings.Join(anyStrings(out["errors"]), " "), "already in use") {
				t.Errorf("creation at an occupied name was not refused: %v", out)
			}
			if changed := read(t, dst); changed != before {
				t.Errorf("changed the file already in use: %q", changed)
			}
			for _, n := range []string{"sales_x.yaml", "sales_x_cells.csv", "liability_assumptions_x.yaml"} {
				if !strings.EqualFold(n, name) && s.files().Exists(filepath.Join(td, n)) {
					t.Errorf("created %s even though %s was taken", n, name)
				}
			}
		})
	}
}

func TestSalesSaveRefusesTakenCellsWhenConvertingInlineMix(t *testing.T) {
	s, td := recentServer(t)
	cells, plan := filepath.Join(td, "sales_x_cells.csv"), filepath.Join(td, "x_plan.yaml")
	inline := "mix: {every_policy: {sex: F}}\n" + auditSalesIssues
	salesAuditFile(t, plan, inline)
	salesAuditFile(t, cells, auditCells)
	out := auditSaveSales(t, s, salesSaveReq{Line: "x", Path: plan, Cells: strings.Replace(auditCells, "T10,M,35", "T10,F,60", 1)})
	if out["ok"] != false || !strings.Contains(strings.Join(anyStrings(out["errors"]), " "), "already in use") {
		t.Errorf("conversion at an occupied destination was not refused: %v", out)
	}
	if read(t, plan) != inline || read(t, cells) != auditCells {
		t.Error("an existing plan or table was replaced")
	}
}

// A conflicting plan can appear after preflight. The cells just written
// are removed, but the competing writer's new plan stays intact.
func TestSalesSaveExclusivePairRollback(t *testing.T) {
	s, td := recentServer(t)
	plan := filepath.Join(td, "sales_x.yaml")
	s.fs = &salesPlanRace{Files: s.files(), plan: plan}
	out := auditSaveSales(t, s, salesSaveReq{Line: "x", Path: plan, Cells: auditCells, Create: &productsReq{Product: "term"}})
	if out["ok"] != false || !strings.Contains(strings.Join(anyStrings(out["errors"]), " "), "already in use") {
		t.Errorf("late collision was not refused: %v", out)
	}
	if read(t, plan) != "other writer\n" || s.files().Exists(filepath.Join(td, "sales_x_cells.csv")) ||
		s.files().Exists(filepath.Join(td, "liability_assumptions_x.yaml")) {
		t.Error("the files ended in a partial save")
	}
}

type salesPlanRace struct {
	Files
	plan string
}

func (f *salesPlanRace) WriteNew(path string, data []byte) error {
	if path != f.plan {
		return f.Files.WriteNew(path, data)
	}
	if err := f.Files.WriteNew(path, []byte("other writer\n")); err != nil {
		return err
	}
	return yamlx.DestinationInUse(path)
}

func TestSalesSaveSharedPlanAndCellsThroughSymbolicPaths(t *testing.T) {
	s, td := recentServer(t)
	plan, cells := filepath.Join(td, "plan.yaml"), filepath.Join(td, "cells.csv")
	linkPlan, linkCells := filepath.Join(td, "linked_plan.yaml"), filepath.Join(td, "linked_cells.csv")
	salesAuditFile(t, plan, "cells: linked_cells.csv\ncells_layout: builtin:standard\n"+auditSalesIssues)
	salesAuditFile(t, cells, auditCells)
	for alias, target := range map[string]string{linkPlan: plan, linkCells: cells} {
		if err := os.Symlink(filepath.Base(target), alias); err != nil {
			t.Skipf("symbolic links unavailable: %v", err)
		}
	}
	otherDir := filepath.Join(td, "other")
	if err := os.Mkdir(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}
	otherPlan, otherCells := filepath.Join(otherDir, "linked_plan.yaml"), filepath.Join(otherDir, "linked_cells.csv")
	if err := os.Symlink("../plan.yaml", otherPlan); err != nil {
		t.Fatal(err)
	}
	salesAuditFile(t, otherCells, auditCells)
	salesAuditFile(t, filepath.Join(td, "recent_projection.yaml"), "valuation_date: 2026-12-31\nlines_of_business:\n"+
		"  - {name: a, product: term, new_business: linked_plan.yaml}\n"+
		"  - {name: b, product: term, new_business: plan.yaml}\n"+
		"  - {name: other, product: term, new_business: other/linked_plan.yaml}\n")
	if names := anyStrings(auditSalesPlan(t, s, linkPlan, "a")["shared_with"]); !slices.Equal(names, []string{"b"}) {
		t.Errorf("shared with %v, want [b]", names)
	}
	out := auditSaveSales(t, s, salesSaveReq{Line: "a", Path: linkPlan, Cells: strings.Replace(auditCells, "T10,M,35", "T10,F,60", 1),
		Values: map[string]any{"cells_layout": "builtin:standard", "issues": []any{map[string]any{"from": "2027-01", "to": "2027-12", "policies_per_month": 25.0}}}})
	if out["ok"] != true {
		t.Fatalf("edit through symbols: %v", out)
	}
	for _, p := range []string{linkPlan, linkCells} {
		if _, err := os.Readlink(p); err != nil {
			t.Errorf("edit replaced the link %s: %v", p, err)
		}
	}
	if !strings.Contains(read(t, cells), "T10,F,60") || !strings.Contains(read(t, plan), "policies_per_month: 25") {
		t.Error("edit did not reach the actual plan and cells")
	}
	if read(t, otherCells) != auditCells {
		t.Error("the plan alias with its own relative cells should keep its mix")
	}
}
