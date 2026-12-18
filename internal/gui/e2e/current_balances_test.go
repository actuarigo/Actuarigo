//go:build e2e

package e2e

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// balancesReadback matches Current balances' read-back: the records, then
// the totals.
var balancesReadback = regexp.MustCompile(`^[\d,]+ records?: `)

// Current balances (CB1): second in the index on every fixture line, its
// rows exactly the balance fields the product reads, in order, and its
// read-back the records' totals; an old link to the account value lands
// on it; a mapping changed there shows on Policies › In-force file, whose
// crumb leads back to it.
func TestCurrentBalances(t *testing.T) {
	e := newEnv(t)
	for _, c := range []struct {
		line string
		rows []string
	}{
		{"fda", []string{"policy_count", "account_value", "premiums_paid"}},
		{"fia", []string{"policy_count", "account_value", "premiums_paid"}},
		{"ul", []string{"policy_count", "face", "account_value", "premiums_paid"}},
	} {
		e.open("/product/" + c.line + "/balances")
		e.wait(`!!document.querySelector("[data-balances-readback] .readback") && /records?: /.test(document.querySelector("[data-balances-readback] .readback").textContent)`)
		if got := e.indexLabels(); len(got) < 2 || got[1] != "Current balances" {
			t.Errorf("%s: the index %v", c.line, got)
		}
		var page struct {
			Title, Readback string
			Rows, Groups    []string
		}
		e.js(`({ Title: document.getElementById("page-title").textContent,
			Rows: [...document.querySelectorAll("#main [data-inforce-key]")].map((r) => r.dataset.inforceKey),
			Groups: [...document.querySelectorAll("#main .kgroup > .gh")].map((g) => g.textContent),
			Readback: document.querySelector("[data-balances-readback] .readback").textContent })`, &page)
		if page.Title != "Current balances" || !slices.Equal(page.Rows, c.rows) || !slices.Equal(page.Groups, []string{"Current balances", "Read-back"}) {
			t.Errorf("%s: %+v, want rows %v", c.line, page, c.rows)
		}
		if !balancesReadback.MatchString(page.Readback) || !strings.Contains(page.Readback, "account value") || !strings.HasSuffix(page.Readback, ".") {
			t.Errorf("%s: the read-back %q", c.line, page.Readback)
		}
		if want := "12 records: 191 policies, 40 million face and 5 million account value. Premiums paid to date: no column picked."; c.line == "ul" && page.Readback != want {
			t.Errorf("ul: the read-back %q, want %q", page.Readback, want)
		}
		e.noErrors(c.line + " current balances")
		e.screenshot("CB1_" + c.line + "_current_balances")

		// An old link to the account value lands on Current balances.
		e.open("/product/" + c.line + "?s=field-account_value")
		e.wait(`location.hash.startsWith("#/product/` + c.line + `/balances")`)
	}

	// The Policies page no longer totals the balances (CB1: on Current
	// balances only).
	e.open("/product/ul/policies")
	e.wait(`!!document.querySelector("#policies-page .readback")`)
	var rb string
	e.js(`document.querySelector("#policies-page .readback").textContent`, &rb)
	if strings.Contains(rb, "face") || strings.Contains(rb, "account value") {
		t.Errorf("Policies' read-back totals the balances: %q", rb)
	}

	// The account value left to its default on Current balances: the
	// In-force file page no longer lists it; mapped again, it does, with
	// its crumb to Current balances.
	const av = `[data-inforce-key="account_value"]`
	e.open("/product/ul/balances")
	e.wait(`!!document.querySelector('` + av + ` .src')`)
	e.clickSel(av + " .src")
	e.wait(`!!document.querySelector('.kmenu button[data-value="default"]')`)
	e.clickSel(`.kmenu button[data-value="default"]`)
	e.waitMapped("account_value", "")
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector("[data-used]")`)
	if _, listed := e.usedRows()["account_value"]; listed {
		t.Error("the account value, left to its default, is still a column used by an input page")
	}
	e.toSection("balances")
	e.mapIn("account_value", "account_value")
	e.waitMapped("account_value", "account_value")
	e.toSection("policies/inforce")
	e.wait(`!!document.querySelector('[data-used="account_value"]')`)
	var crumb string
	e.js(`document.querySelector('[data-used="account_value"] a.chev').getAttribute("href")`, &crumb)
	if crumb != "#/product/ul/balances" {
		t.Errorf("the account value's crumb %q", crumb)
	}
	e.noErrors("current balances mapping")
}
