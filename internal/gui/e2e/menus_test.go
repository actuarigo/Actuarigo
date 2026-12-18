//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// Each old route lands on its new one, keeping its query; Back from there
// does not return to the old route.
func TestOldRoutesRedirect(t *testing.T) {
	e := newEnv(t)
	for _, c := range [][2]string{
		{"#/assumptions", "#/liabilities/products"},
		{"#/assumptions?s=x", "#/liabilities/products?s=x"},
		{"#/run", "#/projection?run=1"},
		{"#/projections/run", "#/projection?run=1"},
		{"#/results", "#/outputs/latest"},
		{"#/results/%2Ftmp%2Fout", "#/outputs/run/%2Ftmp%2Fout"},
		{"#/assets", "#/assets/classes"},
		{"#/scenarios", "#/economics/sets"},
		{"#/economics/scenarios", "#/economics/sets"},
		{"#/sensitivities", "#/sensitivities/all"},
		{"#/projections/all", "#/home"},
		{"#/projections/settings", "#/projection"},
		{"#/projections/lines", "#/projection"},
		{"#/", "#/home"},
	} {
		e.open("/economics/sets")
		e.js(fmt.Sprintf(`location.hash = %q`, c[0]), nil)
		e.wait(fmt.Sprintf(`location.hash === %q`, c[1]))
		e.js(`history.back()`, nil)
		e.wait(`location.hash === "#/economics/sets"`)
	}
	e.noErrors("redirects")
}

// A line's override file opens from its sensitivity's page (SN3b) on the
// product page's frame (SN2b): its crumb leads back to the list and the
// page; the old route redirects.
func TestSensitivityOverrideRoute(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/all")
	e.wait(`!!document.querySelector("#main a[href='#/sensitivity/mort_up_10']")`)
	e.js(`document.querySelector("#main a[href='#/sensitivity/mort_up_10']").click()`, nil)
	e.wait(`!!document.querySelector("#main a[data-page='product:preneed']")`)
	e.js(`document.querySelector("#main a[data-page='product:preneed']").click()`, nil)
	e.wait(`location.hash.startsWith("#/sensitivity/mort_up_10/product/preneed/") && !!document.getElementById("page-title") && !/This file changes another/.test(document.getElementById("main").textContent)`)
	var back string
	e.js(`document.querySelector("#page-crumb a").getAttribute("href")`, &back)
	if back != "#/sensitivities/all" {
		t.Errorf("the crumb leads to %q", back)
	}
	e.open("/sensitivities/override/" + enc(filepath.Join(e.td, "sens", "preneed_mort_up_10.yaml")) + "?product=preneed&s=section-Mortality")
	e.wait(`location.hash.startsWith("#/sensitivity/mort_up_10/product/preneed/mortality")`)
	e.noErrors("override route")
}

// key presses a key in the page (on whatever has focus).
func (e *env) key(k string) {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent(k)); err != nil {
		e.t.Fatalf("key %q: %v", k, err)
	}
}

// focused is the focused element's id, or its data-item.
func (e *env) focused() string {
	var s string
	e.js(`(() => { const a = document.activeElement; return a ? (a.dataset.item || a.id || a.tagName) : ""; })()`, &s)
	return s
}

// barMenus is the full bar's menus and their items, as drawn (a
// conditional item its status hides, Deals with no deal, left out).
func (e *env) barMenus() [][]string {
	var out [][]string
	e.js(`[...document.querySelectorAll(".menubar .menu.full")].map(w => [w.dataset.menu, ...[...w.querySelectorAll("[role=menuitem]:not(.hidden)")].map(a => a.dataset.item)])`, &out)
	return out
}

// The bar is Home and six menus, no unlisted one and no flat tabs; from the page, Tab reaches
// the wordmark and the Home link (each a link to Home), then the menus as
// one stop; every item routes to its page with the keyboard; ← and →
// move between open menus and along the closed bar; Esc closes a menu and
// returns to its button; Tab closes it.
func TestMenusKeyboard(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	menus := e.barMenus()
	var names []string
	for _, m := range menus {
		names = append(names, m[0])
	}
	if strings.Join(names, " ") != "liabilities assets structure economics sensitivities outputs" {
		t.Fatalf("the bar: %v", names)
	}
	var home, unlisted bool
	e.js(`!!document.querySelector(".topbar #homelink") && document.getElementById("homelink").textContent === "Home"`, &home)
	e.js(`!!document.querySelector(".menubar [data-menu='pages'], .menubar [data-item='projection'], .menubar [data-item='outputs/latest'], .menubar [data-item='projections/run']")`, &unlisted)
	if !home || unlisted {
		t.Errorf("the bar: Home link %v, an unlisted menu or item drawn %v", home, unlisted)
	}
	var tabs int
	e.js(`document.querySelectorAll("#nav, .nav").length`, &tabs)
	if tabs != 0 {
		t.Errorf("the flat tabs are still there")
	}
	e.js(`document.activeElement.blur(); document.body.focus()`, nil)
	for _, want := range []string{"brand", "homelink", "modelbtn", "menubtn-liabilities"} { // the model menu after Home (MF1b)
		e.key(kb.Tab)
		if f := e.focused(); f != want {
			t.Fatalf("Tab from the page reaches %q, want %q", f, want)
		}
	}
	e.key(kb.ArrowRight)
	if f := e.focused(); f != "menubtn-assets" {
		t.Errorf("→ on the closed bar reaches %q", f)
	}
	e.key(kb.Tab)
	if f := e.focused(); strings.HasPrefix(f, "menubtn-") {
		t.Errorf("the bar is more than one tab stop: Tab reaches %q", f)
	}

	for _, m := range menus {
		for j, item := range m[1:] {
			e.js(fmt.Sprintf(`document.getElementById("menubtn-%s").focus()`, m[0]), nil)
			e.key(kb.Enter)
			e.wait(fmt.Sprintf(`document.getElementById("menubtn-%s").getAttribute("aria-expanded") === "true"`, m[0]))
			for k := 0; k < j; k++ {
				e.key(kb.ArrowDown)
			}
			if f := e.focused(); f != item {
				t.Fatalf("%s: ↓ %d times reaches %q", m[0], j, f)
			}
			e.key(kb.Enter)
			// The hash changes before the router runs: wait for the route
			// (it marks the item) before the page settles.
			e.wait(fmt.Sprintf(`!!document.querySelector('.menubar .menu.full [data-item=%q][aria-current=page]')`, item))
			if err := chromedp.Run(e.ctx, e.settle()); err != nil {
				t.Fatalf("%s: %v", item, err)
			}
			var openMenus int
			e.js(`document.querySelectorAll(".menubar .menupanel:not(.hidden)").length`, &openMenus)
			if openMenus != 0 {
				t.Errorf("%s: following the item left a menu open", item)
			}
			e.noErrors(item)
		}
	}

	// ↓ wraps; ← and → open the neighbors; Esc returns to the button.
	e.open("/liabilities/products")
	e.js(`document.getElementById("menubtn-liabilities").focus()`, nil)
	e.key(kb.Enter)
	for range menus[0][1:] {
		e.key(kb.ArrowDown)
	}
	if f := e.focused(); f != menus[0][1] {
		t.Errorf("↓ past the last item reaches %q", f)
	}
	e.key(kb.ArrowRight)
	if f := e.focused(); f != menus[1][1] {
		t.Errorf("→ in an open menu reaches %q", f)
	}
	e.key(kb.ArrowLeft)
	e.key(kb.ArrowLeft)
	if f := e.focused(); f != "help/quickstart" {
		t.Errorf("← ← from the second menu reaches %q, not Help's first item", f)
	}
	e.key(kb.ArrowLeft)
	if f := e.focused(); f != menus[len(menus)-1][1] {
		t.Errorf("← from Help reaches %q", f)
	}
	var open int
	e.js(`document.querySelectorAll(".menubar .menupanel:not(.hidden)").length`, &open)
	if open != 1 {
		t.Errorf("%d menus open", open)
	}
	e.key(kb.Escape)
	if f := e.focused(); f != "menubtn-"+menus[len(menus)-1][0] {
		t.Errorf("Esc returns focus to %q", f)
	}
	e.js(`document.querySelectorAll(".menubar .menupanel:not(.hidden)").length`, &open)
	if open != 0 {
		t.Errorf("Esc left %d menus open", open)
	}
	e.key(kb.Enter)
	e.key(kb.Tab)
	e.wait(`document.querySelectorAll(".menubar .menupanel:not(.hidden)").length === 0`)
	e.noErrors("keyboard")
}

// center is an element's center on the screen.
func (e *env) center(sel string) (float64, float64) {
	var xy []float64
	e.js(fmt.Sprintf(`(() => { const r = document.querySelector(%q).getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; })()`, sel), &xy)
	return xy[0], xy[1]
}

// A click opens a menu and a click outside closes it; hovering opens none.
func TestMenusMouse(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	x, y := e.center("#menubtn-assets")
	if err := chromedp.Run(e.ctx, chromedp.MouseEvent(input.MouseMoved, x, y), chromedp.MouseEvent(input.MouseMoved, x+3, y+1)); err != nil {
		t.Fatal(err)
	}
	var open int
	e.js(`new Promise(r => setTimeout(() => r(document.querySelectorAll(".menubar .menupanel:not(.hidden)").length), 300))`, &open)
	if open != 0 {
		t.Errorf("hovering opened a menu")
	}
	if err := chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y)); err != nil {
		t.Fatal(err)
	}
	e.wait(`!document.getElementById("menu-assets").classList.contains("hidden")`)
	mx, my := e.center("#main")
	if err := chromedp.Run(e.ctx, chromedp.MouseClickXY(mx, my+200)); err != nil {
		t.Fatal(err)
	}
	e.wait(`document.getElementById("menu-assets").classList.contains("hidden")`)
	// A click on an item follows it and closes the menu.
	chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y))
	e.wait(`!document.getElementById("menu-assets").classList.contains("hidden")`)
	ix, iy := e.center(`#menu-assets [data-item="assets/portfolios"]`)
	chromedp.Run(e.ctx, chromedp.MouseClickXY(ix, iy))
	e.wait(`location.hash === "#/assets/portfolios" && document.getElementById("menu-assets").classList.contains("hidden")`)
	e.noErrors("mouse")
}

// Exactly one menu is marked, the one holding the page, on every item's
// route and on the pages under an item's route prefixes; none on a page
// of the unlisted menu (the projection page, the statements under it, Run
// and Latest run); a results folder marks Outputs (All runs owns it).
func TestMenusActiveMark(t *testing.T) {
	e := newEnv(t)
	routes := [][2]string{
		{"/product/term", "liabilities"},
		{"/doc/reinsurance/" + enc(filepath.Join(e.td, "reinsurance_preneed.yaml")) + "?line=preneed_re", "liabilities"},
		{"/sensitivity/mort_up_10/product/preneed", "sensitivities"},
		{"/outputs/run/" + enc(filepath.Join(e.td, "nowhere")), "outputs"},
		{"/doc/financials/" + enc(filepath.Join(e.td, "financials.yaml")), ""},
		{"/projection", ""},
		{"/projections/run", ""},
		{"/outputs/latest", ""},
	}
	e.open("/liabilities/products")
	for _, m := range e.barMenus() {
		for _, it := range m[1:] {
			routes = append(routes, [2]string{"/" + it, m[0]})
		}
	}
	for _, r := range routes {
		e.open(r[0])
		var marked []string
		e.js(`[...document.querySelectorAll(".menubar .menu.full.active")].map(w => w.dataset.menu)`, &marked)
		if r[1] == "" && len(marked) > 0 || r[1] != "" && (len(marked) != 1 || marked[0] != r[1]) {
			t.Errorf("%s: marked %v, want %s", r[0], marked, r[1])
		}
		e.noErrors(r[0])
	}
}

// At 600 px the Menu button lists the six menus as groups, and an item
// routes.
func TestMenusNarrow(t *testing.T) {
	e := newEnv(t)
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(600, 900)); err != nil {
		t.Fatal(err)
	}
	e.open("/liabilities/products")
	var fullShown bool
	e.js(`[...document.querySelectorAll(".menubar .menu.full")].some(w => w.offsetParent !== null)`, &fullShown)
	if fullShown {
		t.Errorf("the full bar shows at 600 px")
	}
	x, y := e.center("#menubtn-compact")
	chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y))
	e.wait(`!document.getElementById("menu-compact").classList.contains("hidden")`)
	var groups []string
	e.js(`[...document.querySelectorAll("#menu-compact .mgroup-head")].map(g => g.textContent)`, &groups)
	if strings.Join(groups, ",") != "Liabilities,Assets,Structure,Economics,Sensitivities,Outputs" {
		t.Errorf("the Menu's groups: %v", groups)
	}
	e.screenshot("menus_narrow")
	// (The Menu scrolls when its items run past the window: CL4b's Tables
	// items made it longer than 900 px.)
	e.js(`(document.querySelector('#menu-compact [data-item="economics/sets"]').scrollIntoView({ block: "center" }), true)`, nil)
	ix, iy := e.center(`#menu-compact [data-item="economics/sets"]`)
	chromedp.Run(e.ctx, chromedp.MouseClickXY(ix, iy))
	e.wait(`location.hash === "#/economics/sets"`)
	e.noErrors("narrow")
}

// At 1024 px (the e2e layout width) the whole bar fits beside the wordmark.
func TestMenusFit1024(t *testing.T) {
	e := newEnv(t)
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1024, 900)); err != nil {
		t.Fatal(err)
	}
	e.open("/liabilities/products")
	var fits bool
	e.js(`(() => { const bar = document.querySelector(".topbar"); const last = [...document.querySelectorAll(".menubar .menu.full")].pop().getBoundingClientRect();
		return bar.getBoundingClientRect().height <= 53 && last.right <= document.documentElement.clientWidth && document.documentElement.scrollWidth <= document.documentElement.clientWidth; })()`, &fits)
	if !fits {
		t.Errorf("the bar does not fit at 1024 px")
	}
}

// The crumbs start with the owning menu and item; the page adds its own
// part below the item.
func TestCrumbs(t *testing.T) {
	e := newEnv(t)
	for _, c := range [][2]string{
		{"/liabilities/products", "Liabilities›Products and assumptions"},
		{"/product/term", "Liabilities›Products and assumptions›term · Term life"},
		{"/economics/sets", "Economics›Scenario sets"},
		{"/sensitivity/mort_up_10/product/preneed", "Sensitivities›All sensitivities›mort_up_10 · preneed"},
		{"/outputs/run/" + enc(filepath.Join(e.td, "nowhere")), "Outputs›All runs"},
	} {
		e.open(c[0])
		var text, href string
		e.js(`[...document.getElementById("crumbs").childNodes].filter(n => !n.classList.contains("file")).map(n => n.textContent).join("")`, &text)
		if text != c[1] {
			t.Errorf("%s: crumbs %q, want %q", c[0], text, c[1])
		}
		e.js(`document.querySelector("#crumbs a").getAttribute("href")`, &href)
		if !strings.HasPrefix(href, "#/") || strings.Count(href, "/") != 2 {
			t.Errorf("%s: the item crumb links to %q", c[0], href)
		}
	}
	e.noErrors("crumbs")
}

// Advanced is in the strip on a page that has Advanced content (the
// projection page; a product page's footer), and not drawn elsewhere (Home); on a product page it shows the
// technical keys.
func TestAdvancedInStrip(t *testing.T) {
	e := newEnv(t)
	shown := func() bool {
		var on bool
		// In the strip, or a framed page's footer (the product page).
		e.js(`(() => { const s = document.getElementById("advSwitch"); return !!s.closest("#strip, #page-foot") && !s.classList.contains("hidden") && s.offsetParent !== null; })()`, &on)
		return on
	}
	for _, c := range []struct {
		route string
		want  bool
	}{{"/product/term", true}, {"/projection", true}, {"/home", false}, {"/liabilities/products", false}, {"/economics/sets", false}} {
		e.open(c.route)
		if shown() != c.want {
			t.Errorf("%s: Advanced shown %v", c.route, !c.want)
		}
	}
	e.open("/product/term/modeling")
	var keys int
	e.js(`document.querySelectorAll(".field .label .key").length`, &keys)
	if keys != 0 {
		t.Fatalf("%d technical keys before Advanced", keys)
	}
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.wait(`document.querySelectorAll(".field .label .key").length > 0`)
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.noErrors("advanced")
}

// Products and assumptions carries no status in the menu (UI02_2b): no
// "N incomplete", no "N No mortality", no dot on Liabilities, for a payout
// annuity with no mortality table or a blank UL.
func TestMenuStatus(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("spia", "t1")
	item := "#menu-liabilities [data-item='liabilities/products'] .mi-tags"
	e.newProduct("ul", "u1")
	var st struct {
		Tags  string
		Dot   bool
		Label string
	}
	e.js(`(async () => { await new Promise(r => setTimeout(r, 1000)); return { Tags: (document.querySelector("`+item+`") || { textContent: "" }).textContent, Dot: !document.querySelector("#menubtn-liabilities .mdot").classList.contains("hidden"),
		Label: document.getElementById("menubtn-liabilities").getAttribute("aria-label") || "" }; })()`, &st)
	if st.Tags != "" || st.Dot || st.Label != "" {
		t.Errorf("the status: %+v, want none", st)
	}
	e.open("/product/t1/mortality")
	e.wait(`!!document.getElementById("field-mortality.table")`)
	x, y := e.center("#menubtn-liabilities")
	chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y))
	e.screenshot("menus_status")
	e.key(kb.Escape)
	e.noErrors("status")
}
