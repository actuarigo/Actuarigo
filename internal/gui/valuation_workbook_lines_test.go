package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/xlsx"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// A close whose requirements hold a message of several lines (any failure
// can write one: an internal error's stack, a file's own error) still gets
// its results workbook and its Results page, neither with the stack; the
// run's log says it by the one plain line, once.
func TestValuationWorkbookFailureOfSeveralLines(t *testing.T) {
	s, dir := valuationServer(t, false)
	ebsCloseMade(t, dir, "ebs")
	if end := runValuationOf(t, s, "ebs"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	_, path := closeBook(t, filepath.Join(dir, "reporting", "periods"), "ebs", "2026-01-31")
	file := filepath.Join(filepath.Dir(path), period.RequirementsFile)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const none = "failed: []\n"
	if strings.Count(string(raw), none) != 1 {
		t.Fatalf("the fixture's close has no empty failed list:\n%s", raw)
	}
	failed := "failed:\n" +
		"  - \"ebs/bel_sba/block=deal_7: internal error: index out of range\\ngoroutine 7 [running]:\\n\\tsolve.go:1686\"\n" +
		"  - \"ebs/lapse/block=deal_7: the first line\\nand the second\"\n"
	if err := os.WriteFile(file, []byte(strings.Replace(string(raw), none, failed, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	book, err := Workbooks{Version: s.version}.Workbook(period.ExhibitClose{Model: s.modelPath(), Valuation: "ebs", Date: "2026-01-31", Dir: filepath.Dir(path)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, book, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := xlsx.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, sh := range c.Sheets {
		for _, cell := range sh.Cells {
			if strings.Contains(cell.Text, "goroutine") {
				t.Errorf("%s!%s holds the stack: %q", sh.Name, cell.Ref, cell.Text)
			}
		}
	}
	// The Results page reads the same lines; the run's log says them once.
	resultsOf(t, s, "ebs")
	read, err := closeEntries(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, causes := newReportingWords(nil).closeCauses(read); len(causes) != 1 || causes[0].text != unreadRequirementWords {
		t.Errorf("the causes: %+v, want the one plain line", causes)
	}
}
