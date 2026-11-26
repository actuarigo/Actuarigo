//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// premiumsShot opens a line's Premiums page, waits for its read-back and
// takes its screenshot (UI01_4e: mockups/UI/screens/UI01_4e_premiums_<line>).
func (e *env) premiumsShot(line, name string) {
	e.t.Helper()
	e.open("/product/" + line)
	e.toSection("premiums")
	e.wait(`!!document.querySelector("[data-readback-for]:not(.pending)")`)
	e.chargesShot("UI01_4e_premiums_" + name)
}

// Premiums on every product (UI01_4e): each page draws, with no error.
func TestPremiumsPagesEveryProduct(t *testing.T) {
	e := newEnv(t)
	for _, l := range []struct{ line, name string }{{"fia", "fia"}, {"fda", "fda"}, {"iul", "iul"}, {"iswl", "iswl"}, {"term", "term"}, {"ul", "ul"}, {"endowment", "endowment"}, {"preneed", "preneed"}} {
		e.premiumsShot(l.line, l.name)
		e.noErrors("premiums " + l.line)
	}
	// FIA flexible, the bonus on (fia_premiums_page's state).
	e.open("/product/fia")
	e.toSection("premiums")
	e.pick("[id='field-fixed_indexed_annuity.premium_type']", "Flexible")
	e.wait(`!!document.querySelector("[data-scheduled-premium] .num.linked") && !!document.querySelector("[id='field-premium.mode'] [data-varied]")`)
	e.clickSel("#feature-premium_bonus .switch input")
	e.wait(`!!document.querySelector("#feature-premium_bonus.on")`)
	e.chargesShot("UI01_4e_premiums_fia_flexible")
	e.noErrors("premiums fia flexible")
	w := newParEnv(t)
	w.premiumsShot("wl", "whole_life")
	w.noErrors("premiums whole life")
}

// The choice source field (UI01_4e) on whole life's Mode: In-force at
// rest (the in-force premium_mode column first in its menu); Value a
// dropdown of the modes, Monthly saved as premium.mode: monthly; Varies
// by… sex, a dropdown per branch, saved as rules and reopened collapsed;
// a value the loader refuses is the row's error.
func TestPremiumModeChoiceSourceField(t *testing.T) {
	e := newParEnv(t)
	const file = "liability_assumptions_wl_par.yaml"
	mode := "[id='field-premium.mode']"
	view := `document.querySelector("` + mode + ` [data-varied]")?.dataset.view`
	e.open("/product/wl/premiums")
	e.wait(view + ` === "inforce"`)
	e.clickSel(mode + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value^='inforce:']")`)
	var first string
	e.js(`document.querySelector(".kmenu button[data-value^='inforce:']").dataset.value`, &first)
	if first != "inforce:premium_mode" {
		t.Errorf("the in-force columns start with %q", first)
	}
	e.clickSel(".kmenu button[data-value='value']")
	e.wait(view + ` === "one" && !!document.querySelector("` + mode + ` .num.choice select")`)
	var opts []string
	e.js(`[...document.querySelectorAll("`+mode+` select option")].map(o => o.value)`, &opts)
	if strings.Join(opts, "|") != "annual|semiannual|quarterly|monthly" {
		t.Errorf("the options %v", opts)
	}
	e.typeIn(mode+" select", "monthly")
	e.chargesShot("UI01_4e_mode_value")
	var saved bool
	e.js(saveClick, &saved)
	if raw := e.readFile(file); !saved || !strings.Contains(raw, "\n  mode: monthly\n") {
		t.Fatalf("saved %v:\n%s", saved, raw)
	}
	// Varies by sex: a dropdown per branch.
	e.clickSel(mode + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='more:Varies by…']")`)
	e.clickSel(".kmenu button[data-value='more:Varies by…']")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:sex']")`)
	e.clickSel(".kmenu button[data-value='dim:sex']")
	e.wait(view + ` === "expanded"`)
	e.typeIn(mode+" [data-branch=male] select", "monthly")
	e.typeIn(mode+" [data-branch=female] select", "annual")
	e.chargesShot("UI01_4e_mode_varied")
	e.clickSel(mode + " [data-varied-toggle]")
	e.wait(view + ` === "collapsed"`)
	e.js(saveClick, &saved)
	raw := e.readFile(file)
	if !saved || !strings.Contains(raw, "{sex: male, value: monthly}") || !strings.Contains(raw, "{sex: female, value: annual}") {
		t.Fatalf("saved %v:\n%s", saved, raw)
	}
	e.open("/product/wl/premiums")
	e.wait(view + ` === "collapsed"`)
	var sum string
	e.js(`document.querySelector("`+mode+` [data-varied-summary]").textContent`, &sum)
	if !strings.HasPrefix(sum, "Sex · ") || !strings.HasSuffix(sum, " rules") {
		t.Errorf("reopened: %q", sum)
	}
	// Back to In-force: the key left out.
	e.clickSel(mode + " [data-varied-toggle]")
	e.wait(`!!document.querySelector("` + mode + ` [data-varied-collapse]")`)
	e.clickSel(mode + " [data-varied-collapse]")
	e.wait(`!!document.querySelector("dialog [data-keep-branch]")`)
	e.click("dialog", "Keep it")
	e.wait(view + ` === "one"`)
	e.clickSel(mode + " .num .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='inforce:premium_mode']")`)
	e.clickSel(".kmenu button[data-value='inforce:premium_mode']")
	e.wait(view + ` === "inforce"`)
	e.js(saveClick, &saved)
	if raw := e.readFile(file); strings.Contains(raw, "\n  mode:") {
		t.Errorf("In-force saved premium.mode:\n%s", raw)
	}
	// An error: a mode the loader refuses, said on the row.
	text := e.readFile(file)
	if strings.Contains(text, "\npremium:\n") {
		text = strings.Replace(text, "\npremium:\n", "\npremium:\n  mode: fortnightly\n", 1)
	} else {
		text += "premium:\n  mode: fortnightly\n"
	}
	os.WriteFile(filepath.Join(e.td, file), []byte(text), 0o644)
	e.open("/")
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main")); err != nil {
		t.Fatal(err)
	}
	e.open("/product/wl/premiums")
	e.wait(`(document.querySelector("` + mode + `")?.textContent || "").includes("fortnightly")`)
	e.chargesShot("UI01_4e_mode_error")
	e.noErrors("premium mode")
}
