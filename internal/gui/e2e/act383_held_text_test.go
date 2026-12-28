//go:build e2e

package e2e

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// act383RunErr is the line's run from the model's files, its error in words.
func (e *env) act383RunErr(line string) string {
	e.t.Helper()
	err := runner.Run(context.Background(), runner.Options{Projection: filepath.Join(e.td, "e2e_projection.yaml"), Lines: line, Nonforfeiture: "none", Financials: "none", Out: e.t.TempDir(), Workers: 2, Batch: 100})
	if err == nil {
		return ""
	}
	return err.Error()
}

// ACT-383: text already in a table's file (a percent cell from a
// spreadsheet). The run refuses the file, naming the line; its page, saved
// after another edit, dropped the row, and the run then took the table
// without it. Save is refused, naming the cell, until it is corrected.
func TestTableTextAlreadyInTheFile(t *testing.T) {
	cell := func(row, col int) string {
		return "[data-table-page-of] input[data-row='" + itoa(row) + "'][data-col='" + itoa(col) + "']"
	}
	for _, c := range []struct {
		name, csv, text, box, said, good string
		edit, editSaid                   string // another cell of the table, and its words
	}{
		{"a rate", "policy_year,rate\n1,0.1\n2,0.08\n3,0.05\n4,5%\n", "5%", cell(3, 0), "Policy year 4", "0.05", cell(1, 0), "Policy year 2"},
		{"a year", "policy_year,rate\n1,0.1\n2,0.08\n3,0.05\n4+,0.04\n", "4+", "[data-table-page-of] input[data-index-cell][data-row='3']", "Policy year, row 4", "4", cell(1, 0), "Policy year 2"},
		{"a rate by age and year", "issue_age,policy_year,rate\n30,1,0.09\n30,2,0.08\n50,1,0.06\n50,2,5%\n", "5%", cell(1, 1), "Issue age 50, policy year 2", "0.05", cell(0, 1), "Issue age 30, policy year 2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := termLapseCSV(t)
			writeTo(t, filepath.Join(e.td, "lapse.csv"), c.csv)
			refused := e.act383RunErr("term")
			if !strings.Contains(refused, c.text) {
				t.Fatalf("the run of the file as it was: %q", refused)
			}
			open := func() {
				e.open("/liabilities/products")
				e.open(lapsePage)
				e.wait(`(document.querySelector(` + jsString(c.box) + `) || {}).value === ` + jsString(c.text))
			}
			open()
			files := moreFiles(e.td)
			e.act350Type(c.edit, "0.09")
			e.act383Refused(c.text, c.said, files)
			if b := e.banners(); !strings.Contains(b, "is not a number: the table already held it. Correct it, then save again.") {
				t.Errorf("the page says %q", b)
			}
			if got := e.act383RunErr("term"); got != refused {
				t.Errorf("after the refused save the run says %q, before %q", got, refused)
			}
			// The same text typed in another cell is refused as any other.
			e.act350Type(c.box, c.good)
			e.act350Type(c.edit, c.text)
			e.act383Refused(c.text, c.editSaid, files)
			if b := e.banners(); strings.Contains(b, "already held") {
				t.Errorf("typed, the page says %q", b)
			}
			e.act350Type(c.edit, "0.09")
			e.saveNow("corrected")
			if got := e.readFile("lapse.csv"); strings.Count(got, ",0") < strings.Count(c.csv, "\n")-1 || !strings.Contains(got, ",0.09\n") {
				t.Errorf("corrected, the file:\n%s", got)
			}
			if got := e.act383RunErr("term"); got != "" {
				t.Errorf("corrected, the run says %q", got)
			}
			c.text = c.good
			open()
		})
	}
}
