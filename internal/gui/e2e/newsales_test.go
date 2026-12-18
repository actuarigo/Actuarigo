//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// newSalesProjection is the e2e projection with a linked new-sales line of
// fda, a new-sales-only line, and term's plan in the old form.
var newSalesProjection = strings.Replace(e2eProjection,
	"  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml, reserve_method: pv_cash_flows}\n",
	"  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml, reserve_method: pv_cash_flows, new_business: nb_term.yaml}\n", 1) +
	"  - {name: spda, product: fda, new_business: nb_fda.yaml, assumptions: liability_assumptions_fda.yaml, inforce_layout: inforce/actuarigo_fda.yaml, reserve_method: pv_cash_flows}\n" +
	"  - {name: fda_new_sales, new_sales_of: fda, new_business: nb_fda.yaml}\n"

// New sales on the pages (SPEC_44a): Products in this model puts the
// linked line's card right after its parent's, indented, titled
// "fda · new sales" with its plan and "Same as fda", and shows no chip on the
// new-sales-only line; the linked line's page opens; an in-force line's
// plan in the old form is noted on its page; Projections › Settings shows
// fda as one row with In-force | New sales | Both, which writes the names
// into the run file's lines; Remove of fda lists its new sales and removes
// both.
func TestNewSalesLines(t *testing.T) {
	e := newEnvWith(t, newSalesProjection)
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector(".pcard[data-line='fda_new_sales'] .same") && !!document.querySelector(".pcard[data-line='spda'] .plan")`)
	e.screenshot("products_new_sales")
	var order []string
	e.js(`[...document.querySelectorAll(".pcard[data-line]")].map((c) => c.dataset.line)`, &order)
	if i := slices.Index(order, "fda"); i < 0 || i+1 >= len(order) || order[i+1] != "fda_new_sales" {
		t.Errorf("cards in order %v: fda_new_sales is not right after fda", order)
	}
	var card struct {
		Linked     bool
		Title      string
		Plan, Same string
		SalesOnly  bool
	}
	e.js(`(() => { const c = document.querySelector(".pcard[data-line='fda_new_sales']"); const s = document.querySelector(".pcard[data-line='spda']");
		return { Linked: c.classList.contains("linked"), Title: c.querySelector(".title").textContent, Plan: c.querySelector(".plan").textContent,
			Same: c.querySelector(".same").textContent, SalesOnly: !!s.querySelector(".salesonly, .tag") }; })()`, &card)
	if !card.Linked || !strings.HasPrefix(card.Title, "fda · new sales") || !strings.Contains(card.Title, "fda_new_sales") ||
		card.Plan != "$5m a month from Feb 2026, then more" || card.Same != "Same as fda" || card.SalesOnly {
		t.Errorf("the new sales cards: %+v", card)
	}

	// The linked line's page: its treaties are its parent's, its in-force
	// section names its plan, and nothing asks for an in-force file.
	e.open("/product/fda_new_sales")
	e.wait(`!!document.querySelector("#new-sales-inforce") && !!document.querySelector("#readiness")`)
	var ask bool
	e.js(`!!document.querySelector("#ready-inforce")`, &ask)
	if ask {
		t.Error("the linked line's page asks for an in-force file")
	}
	e.open("/product/term/policies")
	e.wait(`!!document.querySelector("#policies-inforce")`)
	var oldForm bool
	e.js(`!!document.querySelector("#policies-page #old-form-plan") && !document.querySelector("#field-line-new_business")`, &oldForm)
	if !oldForm {
		t.Error("term's Policies page does not note its plan's old form, or the page still offers the old field")
	}

	// The projection page: one row for fda and its new sales.
	run := filepath.Join(e.td, "e2e_run.yaml")
	setMode := func(mode string) []string {
		t.Helper()
		e.open("/projections/settings?s=liabilities")
		e.pickRuns("custom") // the modes are Custom…'s (ST3b)
		e.wait(`!!document.querySelector("select[data-modes='fda']")`)
		e.js(`(() => { const s = document.querySelector("select[data-modes='fda']"); s.value = "`+mode+`"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
		var saved bool
		e.js(saveClick, &saved)
		rf, err := runner.LoadRunFile(run)
		if err != nil {
			t.Fatal(err)
		}
		return rf.Lines
	}
	var own bool
	e.open("/projections/settings?s=liabilities")
	e.wait(`!!document.querySelector("#scope-lines [data-scope-line='fda']")`)
	e.js(`!!document.querySelector("#scope-lines [data-scope-line='fda_new_sales'], input[aria-label='Include fda_new_sales']")`, &own)
	if own {
		t.Error("the linked line has a row of its own")
	}
	var est string
	e.projGo("summary")
	e.wait(`/fda \(in-force and new sales\)/.test(document.getElementById("proj-readback").textContent)`)
	e.js(`document.getElementById("proj-readback").textContent`, &est)
	if !strings.Contains(est, "fda (in-force and new sales)") || !strings.Contains(est, "spda (new sales)") {
		t.Errorf("the read-back says %q", est)
	}
	if got := setMode("inforce"); slices.Contains(got, "fda_new_sales") || !slices.Contains(got, "fda") {
		t.Errorf("In-force: lines %v", got)
	}
	if got := setMode("sales"); slices.Contains(got, "fda") || !slices.Contains(got, "fda_new_sales") {
		t.Errorf("New sales: lines %v", got)
	}
	if got := setMode("both"); len(got) != 0 {
		t.Errorf("Both: lines %v, want every line", got)
	}

	// Remove fda: its new sales go with it; their files stay.
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector("[data-remove='fda']") && !document.querySelector("[data-remove='fda']").disabled`)
	e.clickSel("[data-remove='fda']")
	if text := e.dialogText(); !strings.Contains(text, "Its new sales go with it") || !strings.Contains(text, "fda_new_sales") {
		t.Errorf("the dialog: %q", text)
	}
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("dialog") && !document.querySelector(".pcard[data-line='fda']")`)
	proj, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	if strings.Contains(string(proj), "name: fda,") || strings.Contains(string(proj), "fda_new_sales") || !strings.Contains(string(proj), "name: spda") {
		t.Errorf("the model after Remove:\n%s", proj)
	}
	if _, err := os.Stat(filepath.Join(e.td, "nb_fda.yaml")); err != nil {
		t.Error("the sales plan was deleted")
	}
	e.noErrors("new sales")
}
