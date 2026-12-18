//go:build e2e

package e2e

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"path/filepath"
	"testing"
)

func TestAppFixB10(t *testing.T) {
	e := appFixStarter(t)
	e.newProduct("iul", "iul_walk")
	e.toSection("expenses")
	const list = "expenses.items"
	e.wait(`!!document.querySelector("[data-add-item='` + list + `']")`)
	e.addCostItem(list, "Maintenance per policy", map[string]string{"charged_on": "per_policy", "rate": "120"})
	input := costRow(list, "rate") + " input"
	e.appFixSave()
	e.reload()
	e.wait(`!!document.querySelector("[data-cost-list='` + list + `'] a.row")`)
	e.openCostItem(list, 0)
	e.wait(`document.querySelector(` + jsString(input) + `)?.value === "120"`)
	e.typeIn(input, "")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.screenshot("b10_before")
		var note string
		e.js(`document.getElementById("banners").textContent`, &note)
		t.Fatalf("Save did not accept the blank annual expense: %s", note)
	}
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(input) + `) && ` + quiet)
	if val := e.appFixValue(input); val != "" {
		e.screenshot("b10_before")
		t.Fatalf("annual expense reopens as %q", val)
	}
	e.screenshot("b10_after")
	basis, err := loadBasis(filepath.Join(e.td, "config", "liability_assumptions_iul_walk.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := basis.For(assumptions.Policy{})
	if expense := assumptions.SumAt(pb.ExpenseItems, assumptions.OnPerPolicy, 1); err != nil || expense != 0 {
		t.Fatalf("the saved blank projects annual expense %v, error %v", expense, err)
	}
}
