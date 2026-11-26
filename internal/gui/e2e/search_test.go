//go:build e2e

package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// ctrlK presses Ctrl-K (⌘K with meta).
func (e *env) ctrlK(meta bool) {
	e.t.Helper()
	mod := input.ModifierCtrl
	if meta {
		mod = input.ModifierMeta
	}
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent("k", chromedp.KeyModifiers(mod))); err != nil {
		e.t.Fatal(err)
	}
}

// boxOpen reports whether the magnifier's box is open.
func (e *env) boxOpen() bool {
	var open bool
	e.js(`!!document.querySelector("dialog.gsearch") && document.querySelector("dialog.gsearch").open`, &open)
	return open
}

// searchFor opens the box (Ctrl-K) and searches, waiting for the results.
func (e *env) searchFor(q string) {
	e.t.Helper()
	if !e.boxOpen() {
		e.ctrlK(false)
	}
	e.wait(`!!document.querySelector("dialog.gsearch") && document.querySelector("dialog.gsearch").open`)
	e.typeIn(".gsinput", q)
	e.wait(`!/Reading the model/.test(document.getElementById("gsresults").textContent)`)
}

// groups are the result groups' menus, in order.
func (e *env) groups() []string {
	var out []string
	e.js(`[...document.querySelectorAll(".gsgroup")].map(g => g.dataset.menu)`, &out)
	return out
}

// rowSel finds a result row by its title (within a group's menu).
func rowSel(menu, title string) string {
	return fmt.Sprintf(`[...document.querySelectorAll('.gsgroup[data-menu=%q] .gsrow')].find(r => r.querySelector(".gstitle").textContent === %q)`, menu, title)
}

// expandAll shows every group's rows.
func (e *env) expandAll() {
	e.js(`(() => { let b; while ((b = document.querySelector(".gsmore"))) b.click(); return true; })()`, nil)
}

// inView reports whether the element with the id is in the window.
func (e *env) inView(id string) bool {
	var ok bool
	e.js(fmt.Sprintf(`(() => { const el = document.getElementById(%q); if (!el) return false; const r = el.getBoundingClientRect(); return r.height > 0 && r.top >= 0 && (r.bottom <= innerHeight || r.top < innerHeight / 2); })()`, id), &ok)
	return ok
}

// The box opens with Ctrl-K, ⌘K and / from the page body; / in a text
// field types a slash; Esc closes it, focus back where it was; the
// magnifier is 44 px, before the ?.
func TestSearchOpens(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	var btn struct {
		Label  string
		W, H   float64
		Before bool
	}
	e.js(`(() => { const b = document.getElementById("searchbtn"), r = b.getBoundingClientRect(); return { Label: b.getAttribute("aria-label"), W: r.width, H: r.height, Before: !!(b.compareDocumentPosition(document.getElementById("helpbtn")) & Node.DOCUMENT_POSITION_FOLLOWING) }; })()`, &btn)
	if btn.Label != "Search the model" || btn.W < 44 || btn.H < 44 || !btn.Before {
		t.Errorf("the magnifier: %+v", btn)
	}
	for _, how := range []string{"ctrl", "meta", "slash", "click"} {
		e.js(`document.getElementById("menubtn-assets").focus()`, nil)
		switch how {
		case "ctrl":
			e.ctrlK(false)
		case "meta":
			e.ctrlK(true)
		case "slash":
			e.js(`document.activeElement.blur(); document.body.focus()`, nil)
			e.key("/")
		case "click":
			e.js(`document.getElementById("searchbtn").click()`, nil)
		}
		e.wait(`!!document.querySelector("dialog.gsearch") && document.querySelector("dialog.gsearch").open`)
		var dlg struct{ Role, Modal, Focus string }
		e.js(`(() => { const d = document.querySelector("dialog.gsearch"); return { Role: d.getAttribute("role"), Modal: d.getAttribute("aria-modal"), Focus: document.activeElement.className }; })()`, &dlg)
		if dlg.Role != "dialog" || dlg.Modal != "true" || dlg.Focus != "gsinput" {
			t.Errorf("%s: %+v", how, dlg)
		}
		e.key(kb.Escape)
		if e.boxOpen() {
			t.Errorf("%s: Esc leaves the box open", how)
		}
		if f := e.focused(); how != "slash" && f != "menubtn-assets" {
			t.Errorf("%s: Esc returns focus to %q", how, f)
		}
	}
	// / in a text field types a slash.
	e.open("/product/term")
	e.js(`document.getElementById("search").focus()`, nil)
	e.key("/")
	var v string
	e.js(`document.getElementById("search").value`, &v)
	if v != "/" || e.boxOpen() {
		t.Errorf("/ in the rail search: value %q, box open %v", v, e.boxOpen())
	}
	e.noErrors("search opens")
}

// "lapse": the Liabilities group lists Lapse rates
// with the lines that take lapse as chips (SPIA not among them); a
// sensitivity that changes lapse is under Sensitivities; no Economics
// group. The term chip lands on the field on term's page, in view, the
// rail search reading "lapse" and the word marked.
func TestSearchLapse(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.searchFor("lapse")
	if g := e.groups(); slices.Contains(g, "economics") || !slices.Contains(g, "liabilities") || !slices.Contains(g, "sensitivities") {
		t.Errorf("groups %v", g)
	}
	if !slices.IsSortedFunc(e.groups(), func(a, b string) int {
		order := []string{"liabilities", "assets", "economics", "sensitivities", "projections", "outputs"}
		return slices.Index(order, a) - slices.Index(order, b)
	}) {
		t.Errorf("groups not in bar order: %v", e.groups())
	}
	e.expandAll()

	var chips []string
	e.js(`[...(`+rowSel("liabilities", "Lapse rate, by policy year")+`).querySelectorAll(".gschip")].map(c => c.dataset.line)`, &chips)
	// The lines that take lapse and call it lapse (an annuity's are its
	// surrender rates, a row of their own).
	takes := projection.ProductsTaking("lapse")
	var want []string
	for _, l := range []struct{ name, product string }{{"preneed", "preneed"}, {"term", "term"}, {"spia", "spia"}, {"fda", "fda"}, {"ul", "ul"}, {"ulsg", "ul"},
		{"fia", "fia"}, {"iul", "iul"}, {"iswl", "iswl"}, {"endowment", "endowment"}, {"preneed_re", "preneed"}} {
		if (len(takes) == 0 || slices.Contains(takes, l.product)) && l.product != "spia" && l.product != "fda" && l.product != "fia" {
			want = append(want, l.name)
		}
	}
	if strings.Join(chips, " ") != strings.Join(want, " ") {
		t.Errorf("Lapse rates chips %v, want %v", chips, want)
	}
	var sens bool
	e.js(`!!(`+rowSel("sensitivities", "lapse_down_20")+`)`, &sens)
	if !sens {
		t.Error("lapse_down_20 is not under Sensitivities")
	}
	e.screenshot("search_lapse")
	// A product page's section is found by its name.
	e.searchFor("commissions")
	e.expandAll()
	var group bool
	e.js(`!!(`+rowSel("liabilities", "Commissions")+`)`, &group)
	if !group {
		t.Error("no Commissions row")
	}
	e.searchFor("lapse")
	e.js(`(`+rowSel("liabilities", "Lapse rate, by policy year")+`).querySelector('.gschip[data-line=term]').click()`, nil)
	e.wait(`location.hash.startsWith("#/product/term/lapse?") && !!document.getElementById("field-lapse.rates_by_policy_year")`)
	e.wait(`document.getElementById("search") && document.getElementById("search").value === "lapse"`)
	if !e.inView("field-lapse.rates_by_policy_year") {
		t.Error("Lapse rates are not in view")
	}
	var marked string
	e.js(`[...document.querySelectorAll("[id='field-lapse.rates_by_policy_year'] mark")].map(m => m.textContent.toLowerCase()).join(",")`, &marked)
	if !strings.Contains(marked, "lapse") {
		t.Errorf("marked words: %q", marked)
	}
	if e.boxOpen() {
		t.Error("the box stays open")
	}
	e.noErrors("search lapse")
}

// A field whose feature is off on its lines (dynamic lapse) is greyed with
// "Turn on …"; choosing it lands on the feature's switch, as the rail
// search shows it.
func TestSearchFeatureOff(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.searchFor("dynamic lapse")
	e.wait(`(` + rowSel("liabilities", "Dynamic lapse") + `) && (` + rowSel("liabilities", "Dynamic lapse") + `).classList.contains("greyed")`)
	var title, line string
	e.js(`(`+rowSel("liabilities", "Dynamic lapse")+`).title`, &title)
	if title != "Turn on Dynamic lapse to use this" {
		t.Errorf("the greyed row's title %q", title)
	}
	e.js(`(() => { const r = `+rowSel("liabilities", "Dynamic lapse")+`; const c = r.querySelector(".gschip"); if (c && !c.classList.contains("off")) return "on"; if (c) { c.click(); return c.dataset.line; } r.click(); return "row"; })()`, &line)
	if line == "on" {
		t.Fatal("a chip of a greyed row is not greyed")
	}
	e.wait(`location.hash.startsWith("#/product/") && /s=field-lapse.dynamic/.test(location.hash)`)
	e.wait(`!!document.querySelector("#main [data-owns~='lapse.dynamic']")`)
	var ok bool
	e.js(`(() => { const el = document.querySelector("#main [data-owns~='lapse.dynamic']"); const r = el.getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight && /Dynamic lapse/.test(el.textContent); })()`, &ok)
	if !ok {
		t.Error("the dynamic lapse switch is not in view")
	}
	e.noErrors("feature off")
}

// "default method" lands on the first portfolio's page, the Assets menu
// marked (AC1: investment expense is a class's now, which AC2a's pages
// show); an in-force file's name on its card.
func TestSearchLandsOnPages(t *testing.T) {
	e := newALMEnv(t)
	e.open("/liabilities/products")
	e.searchFor("default method")
	e.js(`(`+rowSel("assets", "Default method")+`).click()`, nil)
	e.wait(`location.hash.startsWith("#/portfolio/treaty_b/ratings?") && !!document.getElementById("field-defaults.method")`)
	if m := e.marked(); m != "assets assets/portfolios" {
		t.Errorf("marked %q", m)
	}
	if !e.inView("field-defaults.method") {
		t.Error("default method is not in view")
	}
	e.searchFor("modelpoints_term.csv")
	e.js(`(`+rowSel("liabilities", "modelpoints_term.csv")+`).click()`, nil)
	e.wait(`location.hash.startsWith("#/liabilities/inforce") && !!document.getElementById("inforce-modelpoints_term.csv")`)
	if !e.inView("inforce-modelpoints_term.csv") {
		t.Error("the in-force file's card is not in view")
	}
	e.noErrors("lands on pages")
}

// Keyboard only: open, type, ↓ to the third row, Enter routes; Esc closes,
// focus back where it was; the query is kept for the session.
func TestSearchKeyboard(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	// Hold the background feature-status reads so they finish after the
	// keyboard has selected a row. The search index is free to load.
	e.js(`(() => {
		const fetch = window.fetch;
		const features = new Promise(resolve => {
			window.releaseSearchFeatures = () => { window.fetch = fetch; resolve(); };
		});
		window.fetch = async function (...args) {
			const url = new URL(args[0], location.href);
			if (url.pathname === "/api/doc" && url.searchParams.get("kind") === "liability") {
				await features;
			}
			return fetch.apply(this, args);
		};
	})()`, nil)
	e.js(`document.getElementById("menubtn-liabilities").focus()`, nil)
	e.ctrlK(false)
	e.wait(`!!document.querySelector("dialog.gsearch") && document.querySelector("dialog.gsearch").open`)
	if err := chromedp.Run(e.ctx, chromedp.KeyEvent("lapse")); err != nil {
		t.Fatal(err)
	}
	e.wait(`document.querySelectorAll(".gsrow").length >= 3`)
	e.key(kb.ArrowDown)
	e.key(kb.ArrowDown)
	e.key(kb.ArrowDown)
	const activeThirdRow = `document.querySelectorAll(".gsrow")[2].classList.contains("active") ? document.querySelectorAll(".gsrow")[2].querySelector(".gstitle").textContent : ""`
	var want string
	e.js(activeThirdRow, &want)
	if want == "" {
		t.Fatal("↓↓↓ does not choose the third row")
	}
	e.js(`window.searchRowBeforeRefresh = document.querySelectorAll(".gsrow")[2]; window.releaseSearchFeatures()`, nil)
	e.wait(`!window.searchRowBeforeRefresh.isConnected`)
	var refreshed string
	e.js(activeThirdRow, &refreshed)
	if refreshed != want {
		t.Fatalf("feature status refresh selected %q, want %q", refreshed, want)
	}
	e.key(kb.Enter)
	e.wait(`!document.querySelector("dialog.gsearch") && location.hash !== "#/liabilities/products"`)
	e.settleRoute()
	e.js(`document.getElementById("menubtn-outputs").focus()`, nil)
	e.ctrlK(false)
	e.wait(`!!document.querySelector("dialog.gsearch") && document.querySelector("dialog.gsearch").open`)
	var q string
	e.js(`document.querySelector(".gsinput").value`, &q)
	if q != "lapse" {
		t.Errorf("the query on reopening: %q", q)
	}
	e.key(kb.Escape)
	if f := e.focused(); f != "menubtn-outputs" {
		t.Errorf("Esc returns focus to %q", f)
	}
	e.noErrors("keyboard")
}

// settleRoute waits for the page a route opened to draw.
func (e *env) settleRoute() {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, e.settle()); err != nil {
		e.t.Fatal(err)
	}
}

// A sensitivity saved on New sensitivity is found without reloading.
func TestSearchAfterSave(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/new")
	e.searchFor("lapse_e2e")
	if g := e.groups(); slices.Contains(g, "sensitivities") {
		t.Fatalf("found before it exists: %v", g)
	}
	e.key(kb.Escape)
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "lapse_e2e")
	e.js(`(() => { const i = document.querySelector("#main input[type=checkbox][aria-label=term]"); i.click(); return true; })()`, nil)
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/lapse_e2e/products/")`)
	e.settleRoute()
	e.searchFor("lapse_e2e")
	e.wait(`!!(` + rowSel("sensitivities", "lapse_e2e") + `)`)
	e.noErrors("after save")
}
