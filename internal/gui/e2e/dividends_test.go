//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// parProjection is a projection of one participating whole life line, its
// in-force file the par fixture.
const parProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: wl, product: whole_life, inforce: modelpoints_wl_par.csv, inforce_layout: inforce/actuarigo_par.yaml, assumptions: liability_assumptions_wl_par.yaml}
`

// newParEnv is a server on the par projection, its cash policy
// PAR_CASH_M40_A holding paid-up additions from before (3,000 of face).
func newParEnv(t *testing.T) *env {
	t.Helper()
	e := newEnvWith(t, parProjection)
	csv := filepath.Join(e.td, "modelpoints_wl_par.csv")
	raw, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(csv, []byte(strings.Replace(string(raw), ",par,cash,,,\n", ",par,cash,3000,,\n", 1)), 0o644)
	return e
}

// divRows are the Dividends page's groups and sub-page rows, in order.
func (e *env) divRows() (heads, subs []string) {
	e.t.Helper()
	heads = e.groupHeads()
	e.js(`[...document.querySelectorAll("#main a[data-sub]")].map(a => a.dataset.sub)`, &subs)
	return heads, subs
}

// The Dividends page (UI01_4e, mockup wl_dividends_page): its master
// switch, Declared as, the option's row, More's sub-pages and the
// read-back; each sub-page opens from its row with its summary; the
// scale's rows only while declared as a scale.
func TestDividendsPage(t *testing.T) {
	e := newParEnv(t)
	e.open("/product/wl/dividends")
	e.wait(`!!document.querySelector("[data-master=dividends]") && !!document.querySelector("[data-readback-for]:not(.pending)")`)
	heads, subs := e.divRows()
	if !slices.Equal(heads, []string{"Declared as", "Option", "More", "Read-back"}) || !slices.Equal(subs, []string{"option", "terminal", "interest_adjustment", "exits"}) {
		t.Errorf("groups %v, sub-pages %v", heads, subs)
	}
	var page struct{ Scale, ReadBack, Option, Terminal string }
	e.wait(`(document.querySelector("a[data-sub=option] small")?.textContent || "") !== ""`)
	e.js(`(() => ({ Scale: !!document.getElementById("field-dividends.scale.table") ? "y" : "",
		ReadBack: document.querySelector("[data-readback-for]").textContent,
		Option: document.querySelector("a[data-sub=option] small").textContent,
		Terminal: document.querySelector("a[data-sub=terminal] small").textContent }))()`, &page)
	if page.Scale == "" || !strings.Contains(page.ReadBack, "Dividends follow div_scale_wl.csv") || page.Option == "" || page.Terminal == "" {
		t.Errorf("the page: %+v", page)
	}
	e.chargesShot("UI01_4e_dividends")
	for _, sub := range subs {
		e.clickSel("a[data-sub=" + sub + "]")
		e.wait(`location.hash.includes("/dividends/` + sub + `") && !!document.getElementById("page-title")`)
		e.quietPage()
		e.chargesShot("UI01_4e_dividends_" + sub)
		e.toSection("dividends")
	}
	// Reversionary bonus: the scale's rows and the option give way.
	e.clickSel(`[id='field-dividends.method'] label[data-value='reversionary_bonus']`)
	e.wait(`!!document.getElementById("field-dividends.bonus.kind") && !document.getElementById("field-dividends.scale.table") && !document.querySelector("a[data-sub=option]")`)
	e.chargesShot("UI01_4e_dividends_bonus")
	e.noErrors("dividends page")
}

// Dividends › Dividend option (UI01_4e): paid-up additions picked on the
// sub-page shows their purchase rates; saved, the file holds option: pua.
func TestDividendsOptionPUA(t *testing.T) {
	e := newParEnv(t)
	e.open("/product/wl/dividends/option")
	e.wait(`!!document.getElementById("field-dividends.option")`)
	e.typeIn(`[id='field-dividends.option'] select`, "cash")
	e.wait(`!document.getElementById("field-dividends.pua_purchase_rate.table")`)
	e.typeIn(`[id='field-dividends.option'] select`, "pua")
	e.wait(`!!document.getElementById("field-dividends.pua_purchase_rate.table") && !document.getElementById("field-dividends.accumulation_rate")`)
	var saved bool
	e.js(saveClick, &saved)
	if raw := e.readFile("liability_assumptions_wl_par.yaml"); !saved || !strings.Contains(raw, "\n  option: pua") {
		t.Errorf("saved %v without option: pua:\n%s", saved, raw)
	}
	e.toSection("dividends")
	e.wait(`(document.querySelector("a[data-sub=option] small")?.textContent || "").startsWith("Paid-up additions")`)
	e.noErrors("dividend option")
}

// Dividends › Interest adjustment (UI01_4e): its own master switch; on,
// its rows.
func TestDividendsInterestAdjustment(t *testing.T) {
	e := newParEnv(t)
	e.open("/product/wl/dividends/interest_adjustment")
	e.wait(`!!document.querySelector("[data-master=dividend_interest_adjustment]")`)
	if !e.has("[data-master=dividend_interest_adjustment].on") {
		e.clickSel("[data-master=dividend_interest_adjustment] .switch")
	}
	e.wait(`!!document.getElementById("field-dividends.interest_adjustment.dividend_rate")`)
	e.noErrors("interest adjustment")
}
