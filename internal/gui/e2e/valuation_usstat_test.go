//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// upShot writes the viewport, 1400 × 1100, to UP_SHOTS/<name>.png when
// UP_SHOTS names a folder (the UP series' screenshots).
func (e *env) upShot(name string) {
	dir := os.Getenv("UP_SHOTS")
	if dir == "" {
		return
	}
	e.js(`(() => { document.activeElement && document.activeElement.blur(); document.querySelectorAll(".toasts, .toast").forEach((t) => t.remove()); return true; })()`, nil)
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100), chromedp.Sleep(150_000_000), chromedp.CaptureScreenshot(&buf)); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
}

// usStatSections are a US statutory valuation's sections after Results:
// no Capital (UP D7).
var usStatSections = []struct{ id, title string }{
	{"covered", "Covered business"}, {"methodology", "Methodology"}, {"liabilities", "Liabilities"}, {"assets", "Assets"},
	{"reinvestment", "Reinvestment"}, {"scenarios", "Scenarios and rates"},
}

// UP1a: a US statutory valuation's page on the two-entity fixture. A new
// valuation made on Home with basis US statutory has the rail Results,
// the Analysis of change (CL1b), Covered business, Methodology, Liabilities, Assets, Reinvestment,
// Scenarios and rates, and no Capital. On the fixture's valuation a_stat
// every row the server places is on its page or subpage with its label
// and small print (a row drawn only while another input holds a value
// left out while it does not), each section and subpage opens with the
// basis's note, and no banned word is on any (valuationRuleCheck with the
// overview's additions).
func TestUSStatValuationPlaced(t *testing.T) {
	e := newReportingFixtureEnv(t, "us_stat_two_entities")
	want := []string{"Results", "Analysis of change"}
	for _, s := range usStatSections {
		want = append(want, s.title)
	}
	var rail []string
	e.open("/valuation/a_stat/covered")
	e.wait(`!!document.querySelector("#valuation-page")`)
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent.trim())`, &rail)
	if !slices.Equal(rail, want) {
		t.Fatalf("a_stat's rail: %v, want %v", rail, want)
	}
	// Each section and subpage: every row the server places for it, with
	// its label and small print, the basis's note first.
	type place struct{ sec, sub, title string }
	places := []place{}
	for _, s := range usStatSections {
		places = append(places, place{s.id, "", s.title})
	}
	for _, sub := range []struct{ id, title string }{{"exclusion_groups", "Exclusion test groups"}, {"aggregation", "Stochastic reserve aggregation"}, {"amounts", "Amounts by group"}} {
		places = append(places, place{"liabilities", sub.id, sub.title})
	}
	shots := map[string]string{"covered": "us_covered", "methodology": "us_methodology", "liabilities": "us_liabilities", "assets": "us_assets",
		"reinvestment": "us_reinvestment", "scenarios": "us_scenarios", "liabilities/exclusion_groups": "us_test_groups",
		"liabilities/aggregation": "us_aggregation", "liabilities/amounts": "us_amounts"}
	for _, p := range places {
		path := p.sec
		if p.sub != "" {
			path += "/" + p.sub
		}
		e.open("/valuation/a_stat/" + path)
		e.wait(`document.getElementById("page-title").textContent === ` + jsString(p.title) + ` && !!document.querySelector("#valuation-page > .note")`)
		var missing []string
		e.js(`(async () => {
			const res = await fetch("/api/valuation?name=a_stat", {headers: {"X-Token": new URLSearchParams(location.search).get("t") || ""}});
			const page = await res.json();
			const sec = page.sections.find((s) => s.id === `+jsString(p.sec)+`);
			const sub = `+jsString(p.sub)+`;
			const groups = sub ? sec.subs.find((x) => x.id === sub).groups : sec.groups;
			const text = document.querySelector("#valuation-page").innerText;
			const out = [];
			for (const g of groups) {
				if (g.rows.some((r) => !r.show_when) && !text.includes(g.heading)) out.push("group " + g.heading);
				for (const r of g.rows) {
					// (A row drawn only while another input holds a value; the
					// entities' table, whose small print the frame never draws.)
					if (r.show_when || r.kind === "entities") continue;
					const want = r.kind === "line" ? [r.note] : [r.label, r.small || ""];
					for (const w of want) if (w && !text.includes(w)) out.push(r.input + ": " + w);
				}
			}
			return out; })()`, &missing)
		for _, m := range missing {
			t.Errorf("%s: not on the page: %s", path, m)
		}
		var first bool
		e.js(`(() => { const n = document.querySelector("#valuation-page > .note"); const p = document.querySelector("#valuation-page"); const lead = p.firstElementChild && p.firstElementChild.hasAttribute("data-subtitle") ? p.firstElementChild.nextElementSibling : p.firstElementChild; return n === lead && n.textContent.trim() === `+strconv.Quote(yamlx.UnvettedNote)+`; })()`, &first)
		if !first {
			t.Errorf("%s: the basis's note is not above the first group", path)
		}
		valuationRuleCheck(e, "US statutory "+path)
		e.upShot(shots[path])
		e.noErrors(path)
	}
	// A row drawn only while the split is by typed shares: not drawn on the
	// blank (by statutory reserve).
	var shares bool
	e.open("/valuation/a_stat/assets")
	e.wait(`!!document.querySelector("#valuation-page")`)
	e.js(`document.querySelector("#valuation-page").innerText.includes("Share for VM-20")`, &shares)
	if shares {
		t.Error("the shares are drawn while the split is by statutory reserve")
	}
	// Results lists the section as every basis does; its page opens.
	e.open("/valuation/a_stat/results")
	e.wait(`document.getElementById("page-title").textContent === "Results" && !!document.querySelector("#valuation-page > .note")`)
	valuationRuleCheck(e, "US statutory results")
	e.noErrors("results")
	// A new valuation made on Home with basis US statutory (last: it
	// takes the entities no other valuation's tick holds).
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.pick(`dialog[aria-label="New valuation"]`, "US statutory")
	e.wait(`document.getElementById("new-valuation-name").placeholder === "US statutory"`)
	e.typeIn("#new-valuation-name", "us_new")
	// PJ1a: New valuation offers no date; the dialog's date is typed.
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash === "#/valuation/us_new/covered" && !!document.querySelector("#valuation-page")`)
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent.trim())`, &rail)
	if !slices.Equal(rail, want) {
		t.Fatalf("the new valuation's rail: %v, want %v", rail, want)
	}
	e.noErrors("a new US statutory valuation")

}
