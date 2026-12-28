//go:build e2e

package e2e

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// A table its input cannot read, or that is shown read only, has nothing Save
// could write: the page draws no made-up grid for it, and Save does not say
// "Saved" but why there is nothing to save, whatever key it opens under. With
// something else on the product unsaved, Save saves that.
func TestReadOnlyTableIsNotSaidSaved(t *testing.T) {
	for _, c := range []struct{ name, line, page, key, file, head, says string }{
		{"a part", "ulsg", "features", "universal_life.secondary_guarantees.minimum_premium_annual.table", "ulsg_min_prem.csv", "# actuarigo table: 1\n# units: rate\n", `expects "per 1,000"`},
		{"an input of its own", "term", "lapse", "lapse.rates_by_policy_year", "act427_unread.csv", "# actuarigo table: 1\n# units: per 1,000\n", `expects "rate"`},
		{"not a table", "term", "lapse", "lapse.rates_by_policy_year", "act427_unread.csv", "", "empty"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			file := filepath.Join(e.td, c.file)
			body := "policy_year,rate\n1,0.1\n2,0.2\n"
			if c.name == "a part" {
				body = string(mustRead(t, file))
			}
			if c.head == "" {
				body = ""
			}
			writeTo(t, file, c.head+body)
			files := moreFiles(e.td)
			section := "/product/" + c.line + "/" + c.page
			e.open(section + "/table:" + c.key + "?file=" + url.QueryEscape(file))
			e.wait(`!!document.querySelector(".ktablepage [data-table-err]")`)
			if said := e.textOfSel(".ktablepage [data-table-err]"); !strings.Contains(said, c.says) {
				t.Errorf("the page says %q", said)
			}
			if e.visible427(".ktablepage table.tsheet") {
				t.Error("a grid is drawn for a table that was not read")
			}
			var page string
			e.js(`document.querySelector(".ktablepage").innerText`, &page) // (what is shown)
			if strings.Contains(page, "Saved to") || strings.Contains(page, "blank.") {
				t.Errorf("the page says of a table not read:\n%s", page)
			}
			e.clickSel("#btnSave")
			e.wait(`document.getElementById("banners").textContent.includes("Nothing to save") || !!document.querySelector(".toast")`)
			if b := e.banners(); !strings.Contains(b, "Nothing to save") || !strings.Contains(b, c.file) {
				t.Errorf("Save says %q", b)
			}
			var toast bool
			e.js(`[...document.querySelectorAll(".toast")].some((x) => x.textContent.startsWith("Saved"))`, &toast)
			if toast {
				t.Error("Save says Saved")
			}
			if d := act350Texts(files, moreFiles(e.td)); d != "" {
				t.Errorf("Save changed\n%s", d)
			}
		})
	}
}

// The base's table on a sensitivity, read only: the same. Something else changed
// on the product, Save saves that.
func TestReadOnlyTableSavesTheRest(t *testing.T) {
	t.Run("the base's table on a sensitivity", func(t *testing.T) {
		e := newItemSrcEnv(t)
		e.act427OpenScale(sensRoute(itemSrcSens, "fdag", "mortality"))
		files := moreFiles(e.td)
		if msg := e.isSave(); !strings.Contains(msg, "Nothing to save") && !strings.Contains(e.banners(), "Nothing to save") {
			t.Errorf("Save says %q, %q", msg, e.banners())
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("Save changed\n%s", d)
		}
	})
	t.Run("another input changed", func(t *testing.T) {
		e := newEnv(t)
		file := filepath.Join(e.td, "act427_unread.csv")
		writeTo(t, file, "# actuarigo table: 1\n# units: per 1,000\npolicy_year,rate\n1,0.1\n")
		e.open("/product/fda/mortality")
		e.segIn("#main", "Improvement", "Static")
		e.js(`(location.hash = "#/product/fda/lapse/table:lapse.rates_by_policy_year?file=" + `+jsString(url.QueryEscape(file))+`, true)`, nil)
		e.wait(`!!document.querySelector(".ktablepage [data-table-err]")`)
		if msg := e.isSave(); msg != "" {
			t.Fatalf("Save: %s", msg)
		}
		if got := e.readFile("liability_assumptions_fda.yaml"); !strings.Contains(got, "static") {
			t.Errorf("the improvement changed is not saved:\n%s", improvementOf(got))
		}
	})
}

// visible427 is whether something of sel is on the screen.
func (e *env) visible427(sel string) bool {
	e.t.Helper()
	var ok bool
	e.js(`[...document.querySelectorAll(`+jsString(sel)+`)].some((x) => x.getClientRects().length > 0)`, &ok)
	return ok
}
