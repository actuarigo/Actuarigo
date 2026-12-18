//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A configured cash rate supplies the default borrowing rate. Choosing Borrow
// must not block a save solely because the separate borrowing rate is blank.
func TestAuditBorrowUsesDefaultRateFromCash(t *testing.T) {
	e, model := newClassesEnv(t)
	path := filepath.Join(model, "strategies", "coverage_fixed.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "cash: {rate: ") || strings.Contains(string(raw), "borrowing_rate:") {
		t.Fatalf("fixture needs a cash rate and no borrowing rate:\n%s", raw)
	}
	e.open("/strategy/coverage_fixed")
	const borrow = `#field-shortfall input[value="borrow"]`
	e.wait(`!!document.querySelector('` + borrow + `')`)
	e.clickSel(borrow)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the GUI refused to save Borrow with a configured Cash rate and blank Borrowing rate")
	}
	raw, err = os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "shortfall: borrow") || strings.Contains(string(raw), "borrowing_rate:") {
		t.Fatalf("the saved strategy should retain blank Borrowing rate under Borrow: %v\n%s", err, raw)
	}
	e.runFromPage(filepath.Join(model, "..", "..", "..", "out"))
}
