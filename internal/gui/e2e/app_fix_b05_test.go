//go:build e2e

package e2e

import (
	"testing"
)

func TestAppFixB05(t *testing.T) {
	e := appFixStarter(t)
	e.newProductWith("endowment", "endowment_walk", "", []string{"inforce"}, "us_wl.csv")
	e.toSection("features")
	const ft = "#feature-survival_benefits"
	e.clickSel(ft + " .switch")
	e.clickSel(ft + " [data-sb-add]")
	e.typeIn(ft+` input[aria-label="Share of face"]`, "0.25")
	e.appFixSave()
	e.clickSel(ft + " .switch")
	e.wait(`!!document.querySelector("dialog[open] #turn-off")`)
	e.click("dialog", "Turn off")
	e.appFixSave()
	e.wait(`!document.querySelector("` + ft + `.on")`)
	e.reload()
	e.wait(`!!document.querySelector("` + ft + ` .switch") && ` + quiet)
	e.act(`(() => { document.querySelector("` + ft + `").scrollIntoView({block:"center"}); return true; })()`)
	var on bool
	e.js(`!!document.querySelector("`+ft+`.on, `+ft+` [data-survival]")`, &on)
	if on {
		e.screenshot("b05_before")
		t.Fatal("survival benefits reopens on")
	}
	e.screenshot("b05_after")
}
