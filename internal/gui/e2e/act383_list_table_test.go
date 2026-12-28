//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-383: a rate table saved as a list by policy year. A cell that is not
// a number left its row out of the list, and the next year's rate took its
// place: Save is refused, naming the cell, and the list stays as it was.
func TestListTableTextThatIsNotANumber(t *testing.T) {
	const (
		page = "/product/term/lapse/table:lapse.rates_by_policy_year"
		list = "{plan: T10, value: [0.10, 0.08, 0.06, 0.05]}"
		rate = "[data-table-page-of] input[data-row='%'][data-col='0']"
		year = "[data-table-page-of] input[data-index-cell][data-row='%']"
	)
	for _, c := range []struct {
		name, cell, row, said, was string
		texts                      []string
		paste                      bool
	}{
		{"year 1's rate", rate, "0", "Policy year 1 (T10)", "0.1", []string{"5%", "1,000"}, false},
		{"year 2's rate", rate, "1", "Policy year 2 (T10)", "0.08", []string{"5%", "1,000"}, false},
		{"a year", year, "1", "Policy year, row 2 (T10)", "2", []string{"2nd"}, false},
		{"a rate pasted", rate, "0", "Policy year 1 (T10)", "0.1", []string{"5%"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			if !strings.Contains(e.readFile("liability_assumptions_term.yaml"), list) {
				t.Fatal("the model's T10 lapse rates are not the ones this test reads")
			}
			box := strings.ReplaceAll(c.cell, "%", c.row)
			value := `(document.querySelector(` + jsString(box) + `) || {}).value`
			e.open(page)
			e.wait(value + ` === ` + jsString(c.was))
			files := moreFiles(e.td)
			for _, text := range c.texts {
				if c.paste {
					var ok bool
					e.js(`(() => { const b = document.querySelector(`+jsString(box)+`); b.focus(); b.select();
						const ok = document.execCommand("insertText", false, `+jsString(text)+`);
						b.dispatchEvent(new Event("change", { bubbles: true })); return ok; })()`, &ok)
				} else {
					e.act350Type(box, text)
				}
				e.act383Refused(text, c.said, files)
				e.wait(value + ` === ` + jsString(text)) // the page keeps the text
			}
			// Left with Discard and opened again: every rate as it was.
			e.js(`(location.hash = "#/liabilities/products", true)`, new(bool))
			e.wait(`!!document.querySelector("dialog .dfoot")`)
			e.click("dialog .dfoot", "Discard")
			e.wait(`location.hash === "#/liabilities/products" && !document.querySelector("[data-table-page-of]")`)
			e.open(page)
			e.wait(value + ` === ` + jsString(c.was))
			if got := e.readFile("liability_assumptions_term.yaml"); !strings.Contains(got, list) {
				t.Errorf("opened again, the file:\n%s", got)
			}
		})
	}
}

// A list has no place for year 0 or 1.5: Save said saved, the list the same.
// In a table file the loader refuses them: the file is as it was.
func TestListTableYearsTheListCannotHold(t *testing.T) {
	const year = "[data-table-page-of] input[data-index-cell][data-row='%']"
	e := newEnv(t)
	e.open("/product/term/lapse/table:lapse.rates_by_policy_year")
	for _, c := range []struct{ row, text, was string }{{"0", "0", "1"}, {"1", "1.5", "2"}, {"1", "-2", "2"}} {
		box := strings.ReplaceAll(year, "%", c.row)
		e.wait(`(document.querySelector(` + jsString(box) + `) || {}).value === ` + jsString(c.was))
		files := moreFiles(e.td)
		e.act350Type(box, c.text)
		e.wait(`document.querySelector(` + jsString(box) + `).parentNode.classList.contains("bad")`)
		e.act383Refused(c.text, "Policy year, row "+itoa(int(c.row[0]-'0')+1)+" (T10)", files)
		if b := e.banners(); !strings.Contains(b, "is not a whole number, 1 or more") {
			t.Errorf("%s: the page says %q", c.text, b)
		}
		// Nothing is left out while Save is refused, and the page says so.
		if e.has("[data-table-left-out]") {
			t.Errorf("%s: the page says a row is left out", c.text)
		}
		e.act350Type(box, c.was)
	}
	e.act350Type("[data-table-page-of] input[data-row='1'][data-col='0']", "0.09")
	e.saveNow("corrected")
	// The file keeps its own text for the rates not typed (0.10), and holds the
	// numbers wanted however they are spelled.
	if got := e.readFile("liability_assumptions_term.yaml"); !strings.Contains(got, "value: [0.10, 0.09, 0.06, 0.05]") {
		t.Errorf("corrected, the file:\n%s", got)
	}
	rules, _ := savedKey(t, filepath.Join(e.td, "liability_assumptions_term.yaml"), "lapse.rates_by_policy_year").([]any)
	if held := jsonText(t, rules); held != `[{"plan":"T10","value":[0.1,0.09,0.06,0.05]},{"value":[0.08,0.06,0.05,0.04,0.035,0.03]}]` {
		t.Errorf("corrected, the file holds %s", held)
	}

	for _, c := range []struct{ row, text string }{{"0", "0"}, {"1", "1.5"}} {
		e = termLapseCSV(t)
		writeTo(t, filepath.Join(e.td, "lapse.csv"), "policy_year,rate\n1,0.09\n2,0.08\n3,0.07\n")
		e.open(lapsePage)
		box := strings.ReplaceAll(year, "%", c.row)
		e.wait(`!!document.querySelector(` + jsString(box) + `)`)
		files := moreFiles(e.td)
		e.act350Type(box, c.text)
		var saved bool
		e.js(saveClick, &saved)
		if d := act350Texts(files, moreFiles(e.td)); saved || d != "" || !strings.Contains(e.banners(), "is not a policy year") {
			t.Errorf("year %s in a table file: saved %v, the page says %q, the files changed:\n%s", c.text, saved, e.banners(), d)
		}
	}
}
