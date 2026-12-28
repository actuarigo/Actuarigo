//go:build e2e

package e2e

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

const salesClean = `!document.querySelector("dialog") && document.getElementById("unsaved").classList.contains("hidden")`

// filesOf reads files of the model's folder, by name; one not there is "".
func (e *env) filesOf(names ...string) map[string]string {
	out := map[string]string{}
	for _, n := range names {
		raw, _ := os.ReadFile(filepath.Join(e.td, n))
		out[n] = string(raw)
	}
	return out
}

// sameFiles fails for each file whose bytes are not as before.
func (e *env) sameFiles(where string, before map[string]string) {
	e.t.Helper()
	for n, text := range before {
		if got, err := os.ReadFile(filepath.Join(e.td, n)); err != nil || string(got) != text {
			e.t.Errorf("%s: %s changed (%v)", where, n, err)
		}
	}
}

// keptDialog waits for the question about files already there and gives its
// text and the name it suggests.
func (e *env) keptDialog() (text, name string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog #kept-files")`)
	e.js(`document.querySelector("dialog").textContent`, &text)
	e.js(`document.getElementById("kept-name").value`, &name)
	return text, name
}

// salesRun runs one line of the model as a run does and gives its cash flows
// and the policies it issues in all.
func (e *env) salesRun(line string) (cashflows string, issues float64) {
	e.t.Helper()
	cfg := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(cfg)
	o.Out, o.Lines, o.Sensitivities = filepath.Join(e.t.TempDir(), "out"), line, ""
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("the run of %s: %v", line, err)
	}
	raw, err := os.ReadFile(filepath.Join(o.Out, line, "aggregate_cashflows.csv"))
	if err != nil {
		e.t.Fatal(err)
	}
	rows := closeCSV(e.t, filepath.Join(o.Out, line, "aggregate_cashflows.csv"))
	col := slices.Index(rows[0], "new_issues")
	for _, r := range rows[1:] {
		if r[0] != "ALL" {
			continue // a group's rows, in the total's already
		}
		x, _ := strconv.ParseFloat(r[col], 64)
		issues += x
	}
	return string(raw), issues
}

// ACT-193: new sales removed with their files kept, then set up again. The
// save asks before anything is written: Cancel leaves everything as it was;
// Use these files brings the earlier sales back byte for byte (and their
// run); another name writes a second set beside them. With the assumptions
// file deleted by the removal's box, the kept plan is used with a new one.
func TestNewSalesSetUpAgain(t *testing.T) {
	for _, line := range []string{"preneed", "fia"} {
		t.Run(line, func(t *testing.T) {
			own := map[string]string{
				"preneed": "  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}\n",
				"fia":     "  - {name: fia, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: liability_assumptions_fia.yaml}\n",
			}[line]
			e := newEnvWith(t, strings.Replace(salesProjection, "scenarios: {interest: interest_scenarios.yaml, run: 1}", "scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}", 1)+own)
			nb, route := line+"_nb", "/product/"+line+"/policies/new_sales"
			names := []string{"sales_" + nb + ".yaml", "sales_" + nb + "_cells.csv", "liability_assumptions_" + nb + ".yaml"}
			fillIn := func(amount string) {
				t.Helper()
				e.open(route + "?start=1")
				e.wait(`!!document.querySelector("#ns-sales")`)
				e.typeCell("#ns-sales", 0, 0, amount)
				e.clickSel("#copy-mix")
				e.wait(`!!document.querySelector("dialog #ns-copy")`)
				e.setSeg("Use policies issued", "At any time")
				e.wait(`!!document.querySelector("#copy-summary")`)
				e.click("dialog .dfoot", "Use this mix")
				e.wait(`!document.querySelector("dialog")`)
			}
			press := func() { e.js(`(() => { document.getElementById("btnSave").click(); return true; })()`, nil) }
			remove := func(deleteFiles bool) {
				t.Helper()
				e.coldOpen(route)
				e.wait(`!!document.querySelector("#ns-sales")`)
				e.clickSel("#feature-new_sales input")
				e.wait(`!document.querySelector("#ns-sales")`)
				press()
				e.dialogText()
				if deleteFiles {
					e.clickSel("#remove-delete-files")
				}
				e.click("dialog .dfoot", "Remove")
				e.wait(salesClean)
			}
			amount := func() string {
				t.Helper()
				e.coldOpen(route)
				e.wait(`!!document.querySelector("#ns-sales") && document.querySelector("#ns-sales input.cell[data-row='0'][data-col='0']").value !== ""`)
				var v string
				e.js(`document.querySelector("#ns-sales input.cell[data-row='0'][data-col='0']").value`, &v)
				return v
			}
			model := func() string { return e.filesOf("e2e_projection.yaml")["e2e_projection.yaml"] }

			fillIn("120")
			e.salesSave()
			kept := e.filesOf(names...)
			for n, text := range kept {
				if text == "" {
					t.Fatalf("%s was not written", n)
				}
			}
			// The preneed fixture's assumptions match on in-force attributes the
			// copied points do not carry, so its new sales do not run.
			run := func(name string) (string, float64) {
				if line == "preneed" {
					return "", 0
				}
				return e.salesRun(name)
			}
			flows, issues := run(nb)
			remove(false)
			e.sameFiles("removed", kept)
			without := model()

			// Cancel.
			fillIn("60")
			press()
			text, name := e.keptDialog()
			for _, n := range names {
				if !strings.Contains(text, n) {
					t.Errorf("the question does not name %s: %q", n, text)
				}
			}
			if name != nb+"_2" {
				t.Errorf("the name suggested is %q", name)
			}
			e.screenshot("act193-" + line)
			e.click("dialog .dfoot", "Cancel")
			e.wait(`!document.querySelector("dialog")`)
			e.sameFiles("canceled", kept)
			if model() != without {
				t.Error("Cancel changed the model")
			}

			// Use these files.
			press()
			e.keptDialog()
			e.click("dialog .dfoot", "Use these files")
			e.wait(salesClean)
			e.sameFiles("used", kept)
			if got := amount(); got != "120" {
				t.Errorf("the kept sales reopen at %s", got)
			}
			if !strings.Contains(model(), "name: "+nb) {
				t.Errorf("the model:\n%s", model())
			}
			if again, _ := run(nb); again != flows {
				t.Error("the kept sales do not run as they did")
			}
			e.sameFiles("reopened", kept)

			// Another name.
			remove(false)
			fillIn("60")
			press()
			e.keptDialog()
			e.click("dialog .dfoot", "Save under this name")
			e.wait(salesClean)
			e.sameFiles("another name", kept)
			if got := amount(); got != "60" {
				t.Errorf("the second sales reopen at %s", got)
			}
			second := nb + "_2"
			if got := salesFiles(e.td, second); len(got) != 3 || !strings.Contains(model(), "new_business: sales_"+second+".yaml") {
				t.Errorf("another name wrote %v, the model:\n%s", got, model())
			}
			// Half the policies a year issue half the policies in all.
			if _, n := run(second); line != "preneed" && issues == 0 || math.Abs(n-issues/2) > 1e-3 {
				t.Errorf("the second sales issue %v, the first %v", n, issues)
			}

			// The assumptions file deleted, the plan and cells kept.
			remove(true)
			secondKept := e.filesOf(names[0], names[1], "sales_"+second+".yaml", "sales_"+second+"_cells.csv")
			os.Remove(filepath.Join(e.td, names[2]))
			fillIn("30")
			press()
			if text, _ := e.keptDialog(); strings.Contains(text, names[2]) {
				t.Errorf("the question names a file that is gone: %q", text)
			}
			e.click("dialog .dfoot", "Use these files")
			e.wait(salesClean)
			e.sameFiles("plan and cells used", secondKept)
			if got := amount(); got != "120" {
				t.Errorf("the kept plan reopens at %s", got)
			}
			if again, _ := run(nb); again != flows {
				t.Error("the kept plan on a new assumptions file does not run as it did")
			}
			e.noErrors("new sales again")
		})
	}
}
