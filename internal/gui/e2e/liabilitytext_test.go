//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An older key (a loan utilization by policy year at its none value, on a
// copy of the UL loans file: a key the loader still reads) gets one
// banner, only on a file that sets it, and the UL layout leaves it off the
// page, under Advanced too; a choice with one option (loan repayment) is
// not drawn at all.
func TestLegacyKeys(t *testing.T) {
	e := newEnvWith(t, e2eProjection+
		"  - {name: ul_loans, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: ul_loans.yaml}\n"+
		"  - {name: ul_loans_older, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: ul_loans_older.yaml}\n")
	raw, err := os.ReadFile(filepath.Join(e.td, "ul_loans.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	older := strings.Replace(string(raw), "basis_name: ul_loans\n", "basis_name: ul_loans_older\n", 1) + "  utilization_by_policy_year: [0]\n"
	if err := os.WriteFile(filepath.Join(e.td, "ul_loans_older.yaml"), []byte(older), 0o644); err != nil {
		t.Fatal(err)
	}
	banners := func() int {
		var n int
		e.js(`document.querySelectorAll("#legacy-keys").length`, &n)
		return n
	}
	e.open("/product/ul_loans_older?s=field-policy_loans.charged_rate")
	e.wait(`!!document.getElementById("field-policy_loans.charged_rate")`)
	if n := banners(); n != 1 {
		t.Errorf("ul_loans_older, whose file sets an older loan key: %d older-key banners, want 1", n)
	}
	e.advanced(true)
	e.wait(`!!document.querySelector("#main .key")`)
	var drawn bool
	e.js(`!!document.getElementById("field-policy_loans.utilization_by_policy_year")`, &drawn)
	if drawn {
		t.Errorf("ul_loans_older: the older key is drawn under Advanced; the UL layout leaves it off the page")
	}
	e.advanced(false)
	e.noErrors("ul_loans_older")

	e.open("/product/term/lapse")
	e.wait(`!!document.getElementById("page-title")`)
	if n := banners(); n != 0 {
		t.Errorf("term, with no older key: %d older-key banners", n)
	}

	e.open("/product/ul_loans?s=field-policy_loans.charged_rate")
	e.wait(`!!document.getElementById("field-policy_loans.charged_rate")`)
	e.wait(`!!document.querySelector("[data-loans]")`)
	for _, k := range []string{"policy_loans.repayment", "policy_loans.interest", "policy_loans.automatic_premium_loan", "policy_loans.direct_recognition"} {
		var drawn bool
		e.js(`!!document.getElementById("field-`+k+`")`, &drawn)
		if drawn {
			t.Errorf("ul_loans: %s, a choice with one option, is drawn", k)
		}
	}
	e.noErrors("ul_loans")
}

// A yes/no assumption is a Yes/No pick-one, or, where the layout makes it
// a switch (Modeling's lapse everything at the horizon, UI01_4d), a
// switch; saved as the file has always held it.
func TestYesNoAssumption(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term?s=field-lapse_at_horizon")
	e.wait(`!!document.getElementById("page-title")`)
	e.wait(`!!document.querySelector("#field-lapse_at_horizon .switch input")`)
	var on bool
	e.js(`document.querySelector("#field-lapse_at_horizon .switch input").checked`, &on)
	if on {
		t.Fatal("lapse at the horizon: the switch is on, the file says false")
	}
	e.js(`(document.querySelector("#field-lapse_at_horizon .switch input").click(), true)`, nil)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	raw, _ := os.ReadFile(filepath.Join(e.td, "liability_assumptions_term.yaml"))
	if !strings.Contains(string(raw), "lapse_at_horizon: \"true\"") {
		t.Errorf("saved file lacks lapse_at_horizon: \"true\":\n%s", raw)
	}
	e.noErrors("yes/no")
}

// A list by policy year on the product page is a Table (TB3) whose page
// says whether its last value repeats ("Holds the last row") or stops ("0
// after the last row"), with no line under the field.
func TestVectorAndRateFootLines(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda?s=field-account_value.contract.surrender_charge_by_policy_year")
	charge := "[id='field-account_value.contract.surrender_charge_by_policy_year']"
	e.wait(`!!document.querySelector("` + charge + ` a[data-table-open]")`)
	if e.has(charge + " .vfoot") {
		t.Error("a line under the surrender charge")
	}
	e.clickSel(charge + " a[data-table-open]")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-past]")`)
	var past, rb string
	e.js(`document.querySelector("[data-shape-past]").textContent`, &past)
	e.js(`document.querySelector("[data-table-readback]").textContent`, &rb)
	if past != "0 after the last row" || !strings.Contains(rb, "0 after the last row") {
		t.Errorf("the surrender charge's page: past %q, read-back %q", past, rb)
	}
	e.open("/product/fda/crediting")
	e.wait(`!!document.getElementById("field-account_value.crediting")`)
	// The crediting block's rates each say what they are by their choice
	// (SPEC_V15): no "Each rate: …" line under them.
	var rate bool
	e.js(`document.getElementById("field-account_value.crediting").textContent.includes("fixed annual rate, or a tenor of the interest rate scenarios, scaled, plus a spread.")`, &rate)
	if rate {
		t.Errorf("fda: the rate source line is still under the credited rates")
	}
	e.open("/product/fda/lapse")
	lapse := "[id='field-lapse.rates_by_policy_year']"
	e.wait(`!!document.querySelector("` + lapse + ` a[data-table-open]")`)
	e.clickSel(lapse + " a[data-table-open]")
	e.wait(`!!document.querySelector("[data-table-page-of] [data-shape-past]")`)
	e.js(`document.querySelector("[data-shape-past]").textContent`, &past)
	if past != "Holds the last row" {
		t.Errorf("the lapse rates' page: past %q", past)
	}
	e.noErrors("foot lines")
}
