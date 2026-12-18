package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAuditRemoveLayoutUsedByPlan(t *testing.T) {
	s, model := removeModel(t, map[string]string{
		"plan.yaml":        "extends: plan_middle.yaml\n",
		"plan_middle.yaml": "extends: plan_base.yaml\n",
		"plan_base.yaml":   "cells: cells.csv\ncells_layout: inforce/free.yaml\n",
	})
	code, plan, body := postRemove(t, s, removeReq{Kind: "layout", Path: filepath.Join(model, "inforce/free.yaml"), Dry: true})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if len(plan.Refused) == 0 || !slices.ContainsFunc(plan.UsedBy, func(u removeUser) bool { return u.Name == "a" && u.Kind == "sales_mix" }) {
		t.Errorf("inforce/free.yaml, read by line a's plan (plan.yaml cells_layout), is removable: refused %v, deletable %v", plan.Refused, plan.Deletable)
	}
	code, _, body = postRemove(t, s, removeReq{Kind: "layout", Path: filepath.Join(model, "inforce/free.yaml")})
	if _, err := os.Stat(filepath.Join(model, "inforce/free.yaml")); err != nil {
		t.Errorf("removed (%d %s): the plan's cells_layout is now missing", code, body)
	}
}
