//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// act383Paste pastes text in the box sel, as the keyboard does.
func (e *env) act383Paste(sel, text string) {
	e.t.Helper()
	e.js(`(() => { const i = document.querySelector(`+jsString(sel)+`), d = new DataTransfer(); d.setData("text", `+jsq(text)+`); i.focus(); i.dispatchEvent(new ClipboardEvent("paste", { clipboardData: d, bubbles: true, cancelable: true })); return true; })()`, nil)
}

// ACT-383: a block pasted on a table page fills down and across from its
// cell; it landed in one cell as one text. A cell of it that is not a
// number, or blank, is kept in its place and refuses Save.
func TestTablePagePaste(t *testing.T) {
	const (
		page = "/product/term/lapse/table:lapse.rates_by_policy_year"
		file = "liability_assumptions_term.yaml"
	)
	rate := func(row, col string) string {
		return "[data-table-page-of] input[data-row='" + row + "'][data-col='" + col + "']"
	}
	year := func(row string) string { return "[data-table-page-of] input[data-index-cell][data-row='" + row + "']" }
	list := func(t *testing.T) *env {
		e := newEnv(t)
		e.open(page)
		e.wait(`!!document.querySelector(` + jsString(rate("3", "0")) + `)`)
		return e
	}
	// saved checks what a paste saved: the text of the plan's list in the file,
	// its numbers whatever their spelling, the other plans' list as it was; that
	// the file runs as one with those numbers typed by hand, that the page shows
	// them when opened again (rows: a year where the value changes), and that a
	// save of nothing then changes no byte.
	saved := func(t *testing.T, e *env, was, text string, want []float64, rows [][2]string) {
		t.Helper()
		got := e.readFile(file)
		if wantFile := strings.Replace(was, "value: [0.10, 0.08, 0.06, 0.05]", "value: "+text, 1); wantFile == was || got != wantFile {
			t.Errorf("want %s and the rest of the file as it was, got:\n%s", text, got)
		}
		rules, _ := savedKey(t, filepath.Join(e.td, file), "lapse.rates_by_policy_year").([]any)
		var held []float64
		if len(rules) == 2 {
			list, _ := rules[0].(map[string]any)["value"].([]any)
			for _, x := range list {
				f, err := strconv.ParseFloat(fmt.Sprint(x), 64)
				if err != nil {
					t.Fatal(err)
				}
				held = append(held, f)
			}
		}
		if !slices.Equal(held, want) {
			t.Errorf("the file holds %v, want %v", held, want)
		}
		hand, _ := json.Marshal(want)
		run := e.kb8Run("term", "")
		writeTo(t, filepath.Join(e.td, file), strings.Replace(got, text, string(hand), 1))
		if byHand := e.kb8Run("term", ""); len(run) == 0 || !maps.Equal(run, byHand) {
			t.Errorf("the saved file does not run as one with %s", hand)
		}
		writeTo(t, filepath.Join(e.td, file), was)
		if before := e.kb8Run("term", ""); maps.Equal(run, before) {
			t.Error("the pasted rates move nothing in the run")
		}
		writeTo(t, filepath.Join(e.td, file), got)
		e.open("/liabilities/products")
		e.open(page)
		last := strconv.Itoa(len(rows) - 1)
		e.wait(`!!document.querySelector(` + jsString(rate(last, "0")) + `)`)
		for i, x := range rows {
			if y, v := e.appFixValue(year(strconv.Itoa(i))), e.appFixValue(rate(strconv.Itoa(i), "0")); y != x[0] || v != x[1] {
				t.Errorf("opened again, row %d shows year %s, %s; want %s, %s", i+1, y, v, x[0], x[1])
			}
		}
		e.saveNow("nothing changed")
		if again := e.readFile(file); again != got {
			t.Errorf("a save of nothing changed the file:\n%s", again)
		}
	}
	t.Run("down, past the last row", func(t *testing.T) {
		e := list(t)
		was := e.readFile(file)
		e.act383Paste(rate("1", "0"), "0.09\r\n0.07\r\n0.05\r\n0.04\r\n0.03\r\n")
		e.saveNow("pasted")
		saved(t, e, was, "[0.10, 0.09, 0.07, 0.05, 0.04, 0.03]", []float64{0.1, 0.09, 0.07, 0.05, 0.04, 0.03},
			[][2]string{{"1", "0.1"}, {"2", "0.09"}, {"3", "0.07"}, {"4", "0.05"}, {"5", "0.04"}, {"6", "0.03"}})
	})
	t.Run("years and rates", func(t *testing.T) {
		e := list(t)
		was := e.readFile(file)
		e.act383Paste(year("0"), "1\t0.2\n3\t0.1\n5\t0.05\n6\t0.04\n")
		e.saveNow("pasted")
		// (The file's 0.10 is the same number as the 0.1 pasted at year 3, and
		// is kept there as the file spells it.)
		saved(t, e, was, "[0.2, 0.2, 0.10, 0.1, 0.05, 0.04]", []float64{0.2, 0.2, 0.1, 0.1, 0.05, 0.04},
			[][2]string{{"1", "0.2"}, {"3", "0.1"}, {"5", "0.05"}, {"6", "0.04"}})
	})
	t.Run("a bad cell and a blank line", func(t *testing.T) {
		e := list(t)
		files := moreFiles(e.td)
		e.act383Paste(rate("0", "0"), "0.09\n5%\n\n0.03\n")
		e.act383Refused("5%", "Policy year 2 (T10)", files)
		e.act350Type(rate("1", "0"), "0.05")
		e.act383Said("A blank was pasted in Policy year 3 (T10). Type its value or remove the row, then save again.", files)
		if got := e.appFixValue(rate("3", "0")); got != "0.03" {
			t.Errorf("year 4 holds %q after the blank line, want 0.03", got)
		}
		e.act350Type(rate("2", "0"), "0.04")
		e.saveNow("corrected")
		if got := e.readFile(file); !strings.Contains(got, "value: [0.09, 0.05, 0.04, 0.03]") {
			t.Errorf("the file:\n%s", got)
		}
	})
	t.Run("across a table by age and year", func(t *testing.T) {
		e := termLapseCSV(t)
		writeTo(t, filepath.Join(e.td, "lapse.csv"), act383Grid)
		e.open(lapsePage)
		e.wait(`!!document.querySelector(` + jsString(rate("1", "2")) + `)`)
		files := moreFiles(e.td)
		e.act383Paste(rate("0", "1"), "1\t2\t3\n4\t5\t6\n")
		if got := e.appFixValue(rate("0", "1")); got != "0.08" {
			t.Errorf("a block too wide was pasted: %q", got)
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("the files changed:\n%s", d)
		}
		e.act383Paste(rate("0", "1"), "0.081\t0.071\n0.051\t0.041\n")
		e.saveNow("pasted")
		got := e.readFile("lapse.csv")
		for _, want := range []string{"30,1,0.09", "30,2,0.081", "30,3,0.071", "50,1,0.06", "50,2,0.051", "50,3,0.041"} {
			if !strings.Contains(got, "\n"+want+"\n") {
				t.Errorf("no %s in the file:\n%s", want, got)
			}
		}
	})
}
