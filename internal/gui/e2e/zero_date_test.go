//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zeroDateText is everything a page says: its text, its inputs' values,
// titles, labels and placeholders, and any open dialog's.
const zeroDateText = `(() => { const out = [document.body.innerText];
	for (const x of document.querySelectorAll("input, select, textarea, [title], [aria-label], [placeholder]")) {
		if (x.value) out.push(x.value);
		for (const a of ["title", "aria-label", "placeholder"]) if (x.getAttribute(a)) out.push(x.getAttribute(a));
	}
	return out.join("\n"); })()`

// noZeroDate fails when the page shows the zero date (or a date worked out
// from it, such as 0001-03-31).
func (e *env) noZeroDate(where string) {
	e.t.Helper()
	var text string
	e.js(zeroDateText, &text)
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "0001-") {
			e.t.Errorf("%s shows the zero date: %q", where, l)
		}
	}
}

// Walk a blank model with no model valuation date and a separate projection date:
// New valuation with its first valuation date left blank asks for one in
// words; Home, every page of the valuation, Results with its first close's
// "This run", the Analysis of change and New close… never show the zero
// date. Then the valuation with no close (as Save model as leaves a copy):
// Results' line says no date, and no page or dialog shows the zero date.
func TestZeroDateNeverShown(t *testing.T) {
	w := walkToFirstClose(t)
	e := w.e
	const v = "/valuation/Bermuda_EBS/"
	visit := func(route, ready, where string) {
		t.Helper()
		e.open(route)
		e.wait(ready)
		e.noZeroDate(where)
	}
	sections := func(where string) {
		t.Helper()
		var routes []string
		e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.getAttribute("href").slice(1))`, &routes)
		if len(routes) < 5 {
			t.Fatalf("%s: the rail %v", where, routes)
		}
		for _, r := range routes {
			visit(r, `!!document.getElementById("valuation-page")`, where+" "+r)
		}
	}

	// The first close as run: "This run" says no model date.
	visit(v+"results", `!!document.querySelector(".kr-timeline .kr-period") && !!document.getElementById("valuation-status")`, "Results")
	var results string
	e.js(`document.getElementById("valuation-page").innerText`, &results)
	if strings.Contains(results, "The model's own valuation date") {
		t.Errorf("Results says the model's own valuation date: %q", results)
	}
	sections("the valuation's pages")
	visit("/home", `!!document.querySelector('[data-valuation="Bermuda_EBS"] .hfresh')`, "Home")

	// New valuation, its first valuation date left blank.
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.noZeroDate("New valuation")
	e.click("dialog", "Create")
	e.wait(`(document.querySelector('dialog[aria-label="New valuation"]')?.innerText || "").includes("Type the first valuation date: a valuation's dates are its own.")`)
	e.noZeroDate("New valuation with no date")
	e.vpShot("zero_date_new_valuation")
	e.click("dialog", "Cancel")
	e.wait(`!document.querySelector('dialog[aria-label="New valuation"]')`)

	// New close…, opened and left.
	visit(v+"results", `!!document.getElementById("results-new-close")`, "Results")
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.noZeroDate("New close…")
	e.click("dialog[open]", "Cancel")
	e.wait(`!document.querySelector("dialog[open]")`)

	// No close (Save model as copies none): Results says no date.
	if err := os.RemoveAll(filepath.Join(w.model, "config", "valuations", "Bermuda_EBS", "closes")); err != nil {
		t.Fatal(err)
	}
	visit("/home", `!!document.querySelector('[data-valuation="Bermuda_EBS"] .hfresh')`, "Home with no close")
	visit(v+"results", `!document.querySelector(".kr-timeline .kr-period") && !!document.getElementById("valuation-status")`, "Results with no close")
	var line string
	e.js(`document.getElementById("valuation-status").textContent`, &line)
	if line != "Not run" && line != "not run" {
		t.Errorf("Results' line with no close and no date: %q", line)
	}
	e.vpShot("zero_date_results_no_close")
	sections("the valuation's pages with no close")
	// Run with no close and no date: whatever it says, never the zero date.
	visit(v+"results", `!!document.getElementById("valuation-run")`, "Results with no close")
	e.clickSel("#valuation-run")
	e.wait(`document.body.innerText.includes("Type the first close's date in New close…: this model has no valuation date of its own.")`)
	e.noZeroDate("Run with no close and no date")
	e.vpShot("zero_date_run_no_close")
	e.noErrors("a model with no valuation date of its own")
}
