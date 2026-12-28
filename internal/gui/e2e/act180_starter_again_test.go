//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

var starterNames = []string{"assets/bonds_assumptions.yaml", "assets/holdings.csv", "assets/interest_scenarios.csv", "assets/interest_scenarios.yaml",
	"assets/portfolio_assumptions.yaml", "assets/spreads.csv", "formats/assets/starter_bonds.yaml", "strategies/starter_fixed.yaml"}

// ACT-180: the starter portfolio removed, then started from again. Its files
// are still there, so Start asks: Cancel changes nothing; Use these files
// sets the starter up on them as they are (an edited one too), copying again
// only those that are gone; another name copies the starter into a folder of
// its own. Moving the curve's file away, as the old message had the user do,
// leaves the projection unable to load; Start with the files kept brings
// back that file, and the model runs.
func TestStarterPortfolioAgain(t *testing.T) {
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\nlines_of_business:\n  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reserve_method: pv_cash_flows}\n")
	for _, d := range []string{"assets", "formats", "strategies"} { // the fixtures' own
		os.RemoveAll(filepath.Join(e.td, d))
	}
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\n"), 0o644)
	start := func() {
		t.Helper()
		e.open("/assets/portfolios")
		e.reload()
		e.wait(`!!document.getElementById("start-starter")`)
		e.clickSel("#start-starter")
		e.dialogText()
		e.click("dialog .dfoot", "Start")
	}
	opened := `!document.querySelector("dialog") && location.hash === "#/portfolio/starter" && !!document.querySelector('#portfolio-classes [data-item="Bonds"]')`
	loads := func(where string, assumptions string) {
		t.Helper()
		e.coldOpen("/portfolio/starter")
		e.wait(opened)
		var text string
		e.js(`document.getElementById("main").textContent`, &text)
		if !strings.Contains(text, "12 records") {
			t.Errorf("%s: the portfolio reopens as %.300s", where, text)
		}
		set, err := projection.LoadSettings(filepath.Join(e.td, "e2e_projection.yaml"))
		if err != nil || len(set.Portfolios) != 1 || len(set.Strategies) != 1 {
			t.Fatalf("%s: the model does not load: %v", where, err)
		}
		if got := e.filesOf("e2e_projection.yaml")["e2e_projection.yaml"]; !strings.Contains(got, "assumptions: "+assumptions) {
			t.Errorf("%s: the model:\n%s", where, got)
		}
	}
	remove := func(deleteFiles bool) {
		t.Helper()
		e.coldOpen("/assets/portfolios")
		e.wait(`!!document.querySelector("[data-remove='starter']")`)
		e.clickSel("[data-remove='starter']")
		e.dialogText()
		if deleteFiles {
			e.js(`document.querySelector("dialog input[type=checkbox]").click()`, nil)
		}
		e.click("dialog .dfoot", "Remove")
		e.wait(`!document.querySelector("dialog") && !!document.getElementById("start-starter")`)
	}
	income := func() string {
		t.Helper()
		e.runFromPage(out)
		raw, err := os.ReadFile(filepath.Join(out, "asset_cashflows.csv"))
		if err != nil {
			des, _ := os.ReadDir(out)
			t.Fatalf("%v: %v", err, des)
		}
		return string(raw)
	}

	start()
	e.wait(opened)
	first := e.filesOf(starterNames...)
	flows := income()

	// Kept as they are, one of them edited since; Cancel first.
	remove(false)
	edited := strings.Replace(first["assets/bonds_assumptions.yaml"], "investment_expense: 0.0010", "investment_expense: 0.0020", 1)
	os.WriteFile(filepath.Join(e.td, "assets/bonds_assumptions.yaml"), []byte(edited), 0o644)
	kept := e.filesOf(starterNames...)
	others := e.filesOf("e2e_projection.yaml", "e2e_run.yaml", "financials.yaml")
	start()
	text, name := e.keptDialog()
	if !strings.Contains(text, "assets/holdings.csv") || name != "starter_2" {
		t.Errorf("the question: %q, %q", text, name)
	}
	e.screenshot("act180")
	e.click("dialog .dfoot", "Cancel")
	e.wait(`!document.querySelector("dialog")`)
	e.sameFiles("canceled", kept)
	e.sameFiles("canceled", others)
	start()
	e.keptDialog()
	e.click("dialog .dfoot", "Use these files")
	e.wait(opened)
	e.sameFiles("used", kept)
	loads("used", "assets/portfolio_assumptions.yaml")
	if income() == flows {
		t.Error("the edited file kept does not move the asset cash flows")
	}

	// The old workaround: the assumptions file deleted with the portfolio,
	// the files the messages named moved away, the curve's among them.
	remove(true)
	os.WriteFile(filepath.Join(e.td, "assets/bonds_assumptions.yaml"), []byte(first["assets/bonds_assumptions.yaml"]), 0o644)
	os.Remove(filepath.Join(e.td, "assets/interest_scenarios.csv"))
	os.Remove(filepath.Join(e.td, "assets/holdings.csv"))
	if _, err := projection.LoadSettings(filepath.Join(e.td, "e2e_projection.yaml")); err == nil {
		t.Fatal("the projection loads without its curve: the test shows nothing")
	}
	start()
	e.keptDialog()
	e.click("dialog .dfoot", "Use these files")
	e.wait(opened)
	e.sameFiles("the missing files copied again", first)
	loads("the missing files copied again", "assets/portfolio_assumptions.yaml")
	if income() != flows {
		t.Error("the starter set up again does not run as it did")
	}

	// Another name.
	remove(false)
	start()
	e.keptDialog()
	e.click("dialog .dfoot", "Save under this name")
	e.wait(opened)
	e.sameFiles("another name", first)
	loads("another name", "starter_2/assets/portfolio_assumptions.yaml")
	if got := e.filesOf("starter_2/assets/holdings.csv")["starter_2/assets/holdings.csv"]; got != first["assets/holdings.csv"] {
		t.Errorf("the second holdings:\n%s", got)
	}
	if income() != flows {
		t.Error("the starter copied under another name does not run as the first did")
	}
	e.noErrors("the starter again")

	// The user's own holdings under the starter's name: only another name
	// is offered, and the holdings stay as they are.
	remove(false)
	own := strings.SplitAfterN(first["assets/holdings.csv"], "\n", 2)[0] + "MINE,fixed,700000,700000,700000,0.0300,2,2031-01-31,,,AA,\n"
	os.WriteFile(filepath.Join(e.td, "assets/holdings.csv"), []byte(own), 0o644)
	start()
	text, _ = e.keptDialog()
	if strings.Contains(text, "Use these files") || !strings.Contains(text, "Save under this name") {
		t.Errorf("the question on the user's own holdings: %q", text)
	}
	e.click("dialog .dfoot", "Save under this name")
	e.wait(opened)
	e.sameFiles("the user's own holdings", map[string]string{"assets/holdings.csv": own})
	loads("the user's own holdings", "starter_3/assets/portfolio_assumptions.yaml")
	if income() != flows {
		t.Error("the starter beside the user's own holdings does not run as the first did")
	}
}
