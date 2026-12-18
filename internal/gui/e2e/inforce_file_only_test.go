//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// fileLevelFields are the in-force fields of the file itself, the only
// ones the In-force file page maps outside the identity grid.
var fileLevelFields = []string{"cohort", "block", "treaty", "smoker", "uw_class"}

// UI02_3a: Policies › In-force file holds the file, its as-of date, the
// load filter, the identity fields, a read-only list of the inputs a
// column feeds and the file's own fields. No input's column mapping, no
// "To confirm" list, no list of what the file lacks, no warning note, and
// no "not in the in-force file" line. Checked on the FDA and the UL
// (screenshots with E2E_SHOTS).
func TestInforceFilePageHoldsOnlyTheFile(t *testing.T) {
	e := newEnv(t)
	for _, line := range []string{"fda", "ul"} {
		e.open("/product/" + line + "/policies/inforce")
		e.wait(`!!document.getElementById("identity-grid") && !!document.querySelector("[data-used]")`)
		var got struct {
			Groups    map[string][]string
			Order     []string
			Identity  []string
			Used      []string
			Others    []string
			MapChoice []string
			Banners   int
			Confirm   int
			Needs     int
			Text      string
			UnmapOdd  []string
			Readback  string
		}
		e.js(`(() => {
			const gh = (g) => (g.querySelector(".gh") || {}).textContent || "";
			const groups = {}, order = [];
			for (const g of document.querySelectorAll("#inforce-page .kgroup")) {
				order.push(gh(g));
				groups[gh(g)] = [...g.querySelectorAll(":scope .group > .row")].map((r) => (r.querySelector(".lbl span") || {}).textContent || r.id);
			}
			return {
				Groups: groups, Order: order,
				Identity: [...document.querySelectorAll("#identity-grid tr[data-identity]")].map((r) => r.dataset.identity),
				Used: [...document.querySelectorAll("[data-used]")].map((r) => r.dataset.used + "=" + (r.dataset.column || "")),
				Others: [...document.querySelectorAll("[data-other]")].map((r) => r.dataset.other),
				MapChoice: [...document.querySelectorAll("#map-another option")].map((o) => o.value).filter(Boolean),
				Banners: document.querySelectorAll("#inforce-page .banner.warn, #inforce-page .note.warn, #inforce-page .bad").length,
				Confirm: document.querySelectorAll("#to-confirm, [data-confirm], [data-fine]").length,
				Needs: document.querySelectorAll("#inforce-needs").length,
				Text: document.getElementById("inforce-page").textContent,
				UnmapOdd: [...document.querySelectorAll("#identity-grid tr.none td.n")].map((n) => n.className + ":" + n.textContent),
				Readback: (document.querySelector("#inforce-page .readback") || {}).textContent || "",
			};
		})()`, &got)
		for _, g := range got.Order {
			if !slices.Contains([]string{"", "Record identity and dates", "Columns used by input pages", "Also read from the file", "Not used", "Read-back"}, g) {
				t.Errorf("%s: unexpected group %q", line, g)
			}
		}
		if f := got.Groups[""]; !slices.Equal(f, []string{"File", "As of", "Load filter"}) {
			t.Errorf("%s: the file group: %v", line, f)
		}
		// The As of row states the convention, with no date (PJ1a §5).
		var asOf string
		e.js(`document.getElementById("inforce-as-of").textContent`, &asOf)
		if !strings.Contains(asOf, "Records are current as of the projection's valuation date. Issue dates snap to the 1st.") || regexp.MustCompile(`\d{4}-\d{2}-\d{2}`).MatchString(asOf) {
			t.Errorf("%s: the As of row: %q", line, asOf)
		}
		for _, id := range got.Identity {
			if _, ok := map[string]bool{"id": true, "issue_date": true, "plan_code": true, "sex": true, "issue_age": true, "smoker": true, "uw_class": true}[id]; !ok {
				t.Errorf("%s: %q is in the identity grid", line, id)
			}
		}
		for _, u := range got.Used {
			if strings.HasSuffix(u, "=") {
				t.Errorf("%s: a columns-used row with no column: %q", line, u)
			}
		}
		for _, o := range got.Others {
			if !slices.Contains(fileLevelFields, o) {
				t.Errorf("%s: %q is mapped on the In-force file page, not on its input page", line, o)
			}
		}
		for _, o := range got.MapChoice {
			if !slices.Contains(fileLevelFields, o) {
				t.Errorf("%s: Map another field offers %q", line, o)
			}
		}
		if got.Banners != 0 || got.Confirm != 0 || got.Needs != 0 {
			t.Errorf("%s: warnings %d, to-confirm items %d, needs lists %d, want none", line, got.Banners, got.Confirm, got.Needs)
		}
		for _, bad := range []string{"no column yet", "nothing points at a column", "not in the in-force file", "before this product can run", "Taking 0 is fine",
			"Target premium", "Surrender charge face", "Minimum cash value", "Premium by policy year", "Loan collateral", "Face at issue", "Months in default", "Assumptions use what the file lacks"} {
			if strings.Contains(got.Text, bad) {
				t.Errorf("%s: the page says %q", line, bad)
			}
		}
		if !strings.Contains(got.Readback, "feed input pages.") {
			t.Errorf("%s: read-back %q", line, got.Readback)
		}
		for _, o := range got.UnmapOdd {
			if !strings.HasPrefix(o, "n muted:") {
				t.Errorf("%s: an unmapped identity field's note is not muted: %q", line, o)
			}
		}
		e.noErrors("in-force file " + line)
		if dir := os.Getenv("E2E_SHOTS"); dir != "" {
			var buf []byte
			if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1200, 900), chromedp.FullScreenshot(&buf, 100)); err == nil {
				os.MkdirAll(dir, 0o755)
				os.WriteFile(filepath.Join(dir, "inforce_file_"+line+".png"), buf, 0o644)
			}
		}
	}
}

// The column mappings that left the In-force file page are on the input
// pages that use them: the UL's target premium on Premiums, its surrender
// charge face on COI and charges. Remapped from the page, saved.
func TestMovedMappingsLiveOnInputPages(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ul/premiums")
	// Each a standard in-force field in one of the page's groups, no "From
	// the in-force file" group (UI04).
	e.wait(`!!document.querySelector('#main .kgroup [data-inforce="target_premium"] .num[data-source]')`)
	var col string
	e.js(`(() => { const n = document.querySelector('[data-inforce="target_premium"] .num'); const i = n.querySelector("input"); return (i ? i.value : (n.querySelector(".txt") || {}).textContent || "").trim(); })()`, &col)
	if col != "target_premium" {
		t.Fatalf("Premiums reads the target premium from %q", col)
	}
	e.mapOther("premium_face", "face", "")
	var kind string
	e.js(`document.querySelector('[data-inforce="premium_face"] .num').dataset.source`, &kind)
	if kind != "inforce" {
		t.Errorf("premium_face after mapping: %q", kind)
	}
	var group bool
	e.js(`[...document.querySelectorAll("#main .kgroup .gh")].some(g => g.textContent.trim() === "From the in-force file") || !!document.querySelector("#main [data-chip]")`, &group)
	if group {
		t.Error("an input page still has a From the in-force file group or a Change… picker")
	}
	e.open("/product/ul/charges")
	e.wait(`!!document.querySelector('#main .kgroup [data-inforce="surrender_charge_face"] .num[data-source]')`)
	if dir := os.Getenv("E2E_SHOTS"); dir != "" {
		var buf []byte
		if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1200, 900), chromedp.FullScreenshot(&buf, 100)); err == nil {
			os.WriteFile(filepath.Join(dir, "ul_charges_from_file.png"), buf, 0o644)
		}
	}
	// And it is no longer on the In-force file page.
	e.open("/product/ul/policies/inforce")
	e.wait(`!!document.getElementById("identity-grid")`)
	var there bool
	e.js(`!!document.querySelector('[data-other="target_premium"], [data-other="premium_face"], [data-other="surrender_charge_face"]')`, &there)
	if there {
		t.Error("a product input's mapping is still on the In-force file page")
	}
	e.noErrors("moved mappings")
}
