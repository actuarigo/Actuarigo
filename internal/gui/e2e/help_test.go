//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// helpItem opens the Help menu with the mouse and follows one item.
func (e *env) helpItem(id string) {
	e.t.Helper()
	x, y := e.center("#helpbtn")
	if err := chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y)); err != nil {
		e.t.Fatal(err)
	}
	e.wait(`!document.getElementById("menu-help").classList.contains("hidden")`)
	e.js(fmt.Sprintf(`document.querySelector('#menu-help [data-item=%q]').click()`, id), nil)
}

// crumbs is the strip's crumbs as text.
func (e *env) crumbs() string {
	var s string
	e.js(`[...document.getElementById("crumbs").childNodes].map(n => n.textContent).join("")`, &s)
	return s
}

// The ? opens with the keyboard and the mouse; each item opens its page
// with no page error, under "Help ›" and with no bar menu marked; ← and →
// go round from the bar's last menu to it; Keyboard shortcuts lists the
// menu keys; About shows the version.
func TestHelpMenu(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	var label string
	e.js(`document.getElementById("helpbtn").getAttribute("aria-label")`, &label)
	if label != "Help" {
		t.Errorf("the ? button's label is %q", label)
	}
	var size []float64
	e.js(`(() => { const r = document.getElementById("helpbtn").getBoundingClientRect(); return [r.width, r.height]; })()`, &size)
	if size[0] < 44 || size[1] < 44 {
		t.Errorf("the ? target is %v px", size)
	}

	// Keyboard: Enter opens on the first item, ↓ moves, Esc returns.
	e.js(`document.getElementById("helpbtn").focus()`, nil)
	e.key(kb.Enter)
	e.wait(`document.getElementById("helpbtn").getAttribute("aria-expanded") === "true"`)
	if f := e.focused(); f != "help/quickstart" {
		t.Errorf("Enter on ? focuses %q", f)
	}
	e.key(kb.ArrowDown)
	if f := e.focused(); f != "help/operators" {
		t.Errorf("↓ reaches %q", f)
	}
	var descs []string
	e.js(`[...document.querySelectorAll("#menu-help [role=menuitem]")].map(a => a.textContent)`, &descs)
	if strings.Join(descs, "|") != "Quick startOpen the starter model, run it, and start a model of your own|Replace, scale or add to the baseSensitivities that set a number, or scale or add to the base's|Product documentationWhat the model calculates, product by product|Keyboard shortcuts|About ActuarigoVersion and license" {
		t.Errorf("the items: %q", descs)
	}
	e.key(kb.Escape)
	if f := e.focused(); f != "helpbtn" {
		t.Errorf("Esc returns focus to %q", f)
	}
	// ← and → go round: the last menu → ?, ? → the first, the first ← ?.
	e.js(`document.getElementById("menubtn-outputs").focus()`, nil)
	e.key(kb.ArrowRight)
	if f := e.focused(); f != "helpbtn" {
		t.Errorf("→ from the last menu reaches %q", f)
	}
	e.key(kb.ArrowLeft)
	if f := e.focused(); f != "menubtn-outputs" {
		t.Errorf("← from ? reaches %q", f)
	}
	e.js(`document.getElementById("menubtn-liabilities").focus()`, nil)
	e.key(kb.ArrowLeft)
	if f := e.focused(); f != "helpbtn" {
		t.Errorf("← from the first menu reaches %q", f)
	}

	// Mouse: a click opens it, a click outside closes it.
	x, y := e.center("#helpbtn")
	chromedp.Run(e.ctx, chromedp.MouseClickXY(x, y))
	e.wait(`!document.getElementById("menu-help").classList.contains("hidden")`)
	e.screenshot("help_menu")
	mx, my := e.center("#main")
	chromedp.Run(e.ctx, chromedp.MouseClickXY(mx, my+200))
	e.wait(`document.getElementById("menu-help").classList.contains("hidden")`)

	for _, c := range [][3]string{
		{"help/quickstart", "#/help/quickstart", "Help›Quick start"},
		{"help/docs", "#/help/docs", "Help›Product documentation"},
		{"help/shortcuts", "#/help/shortcuts", "Help›Keyboard shortcuts"},
	} {
		e.open("/liabilities/products")
		e.helpItem(c[0])
		e.wait(fmt.Sprintf(`location.hash === %q`, c[1]))
		if err := chromedp.Run(e.ctx, e.settle()); err != nil {
			t.Fatal(err)
		}
		e.wait(`document.getElementById("menu-help").classList.contains("hidden")`)
		if got := e.crumbs(); got != c[2] {
			t.Errorf("%s: crumbs %q, want %q", c[0], got, c[2])
		}
		var marked int
		e.js(`document.querySelectorAll(".menubar .menu.active, .menubar .mgroup.active, .menubar [aria-current=page]").length`, &marked)
		if marked != 0 {
			t.Errorf("%s: %d bar menus marked", c[0], marked)
		}
		e.noErrors(c[0])
	}

	// Keyboard shortcuts lists the menu keys and the rail search's Esc.
	e.open("/help/shortcuts")
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	for _, want := range []string{"Enter, Space or ↓", "← →", "↑ ↓", "In an open menu", "Clear the search"} {
		if !strings.Contains(text, want) {
			t.Errorf("Keyboard shortcuts lacks %q", want)
		}
	}

	e.helpItem("help/about")
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.screenshot("help_about")
	e.js(`document.querySelector("dialog[open]").textContent`, &text)
	if !strings.Contains(text, "Actuarigo e2e") || strings.Contains(text, " Go") {
		t.Errorf("About: %q", text)
	}
	// The build's full stamp (CL2a): under go test no commit is recorded.
	var build string
	e.js(`(document.getElementById("about-build") || {}).textContent || ""`, &build)
	if build != "actuarigo e2e (rev unknown)" {
		t.Errorf("About's build: %q", build)
	}
	e.vpShot("cl2a_help_about")
	// The license, the copyright line and where the notices are.
	for _, want := range []string{"Copyright 2026 The Actuarigo Authors", "Apache License, Version 2.0", "THIRD_PARTY_NOTICES.md"} {
		if !strings.Contains(text, want) {
			t.Errorf("About lacks %q: %q", want, text)
		}
	}
	e.click("dialog .dfoot", "Close")
	e.wait(`!document.querySelector("dialog[open]")`)
	e.noErrors("help menu")
}

// Product documentation opens the product page's document; the list is
// the index's table of documents that the app embeds: every product linked
// to its document (every product has one), the pages beside the index
// (asset classes, limitations ...) linked too, and tables.md and
// validation.md not shown: a page that names one shows the name as text,
// with no link.
// Following a row opens its document under "Help › Product documentation".
func TestHelpProductDocumentation(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda")
	e.helpItem("help/docs")
	e.wait(`location.hash === "#/help/docs/products/fixed_deferred_annuity.md"`)
	e.wait(`!!document.querySelector("#main article h2")`)
	if got := e.crumbs(); !strings.HasPrefix(got, "Help›Product documentation›Fixed deferred annuity") {
		t.Errorf("crumbs %q", got)
	}
	for _, c := range [][2]string{{"term", "term.md"}, {"preneed", "preneed.md"}, {"endowment", "endowment.md"}} {
		e.open("/product/" + c[0])
		e.helpItem("help/docs")
		e.wait(fmt.Sprintf(`location.hash === "#/help/docs/products/%s"`, c[1]))
		e.wait(`!!document.querySelector("#main article h2")`)
	}
	e.open("/help/docs")
	e.wait(`!!document.querySelector("#main table")`)
	e.screenshot("help_list")
	for _, c := range [][2]string{
		{`/\bpreneed\b/.test(r.dataset.products)`, "#/help/docs/products/preneed.md"},
		{`/\bendowment\b/.test(r.dataset.products)`, "#/help/docs/products/endowment.md"},
		{`r.dataset.products === "fda"`, "#/help/docs/products/fixed_deferred_annuity.md"},
		{`r.dataset.products === "term"`, "#/help/docs/products/term.md"},
		{`r.dataset.doc === "limitations.md"`, "#/help/docs/limitations.md"},
		{`r.dataset.doc === "asset_classes.md"`, "#/help/docs/asset_classes.md"},
	} {
		var href string
		e.js(fmt.Sprintf(`(() => { const r = [...document.querySelectorAll("#main tbody tr")].find(r => %s); return r ? r.querySelector("a").getAttribute("href") : ""; })()`, c[0]), &href)
		if href != c[1] {
			t.Errorf("the row where %s links to %q, want %q", c[0], href, c[1])
		}
	}
	var docs []string
	e.js(`[...document.querySelectorAll("#main tbody tr")].map(r => r.dataset.doc)`, &docs)
	if strings.Contains(strings.Join(docs, "|"), "tables.md") || strings.Contains(strings.Join(docs, "|"), "validation.md") || len(docs) < 13 {
		t.Errorf("the list: %q", docs)
	}
	var holds string
	e.js(`[...document.querySelectorAll("#main tbody tr")].find(r => r.dataset.doc === "limitations.md").cells[1].textContent`, &holds)
	if holds == "" {
		t.Errorf("Limitations' row says nothing of what it holds")
	}

	// A product overview and a page beside the index, followed from the list.
	for _, c := range [][3]string{
		{"products/whole_life.md", "#/help/docs/products/whole_life.md", "Help›Product documentation›Whole life"},
		{"limitations.md", "#/help/docs/limitations.md", "Help›Product documentation›Limitations"},
	} {
		e.open("/help/docs")
		e.wait(`!!document.querySelector("#main tbody tr")`)
		e.js(fmt.Sprintf(`[...document.querySelectorAll("#main tbody tr")].find(r => r.dataset.doc === %q).querySelector("a").click()`, c[0]), nil)
		e.wait(fmt.Sprintf(`location.hash === %q`, c[1]))
		e.wait(`!!document.querySelector("#main article h2")`)
		if got := e.crumbs(); !strings.HasPrefix(got, c[2]) {
			t.Errorf("%s: crumbs %q, want %q…", c[0], got, c[2])
		}
		var rail int
		e.js(`document.querySelectorAll("#rail nav a").length`, &rail)
		if rail == 0 {
			t.Errorf("%s: no headings in the rail", c[0])
		}
		e.noErrors(c[0])
	}

	// The documents the repository holds and Help does not show.
	for _, c := range [][2]string{{"README.md", "tables.md"}, {"README.md", "validation.md"}, {"quick_start.md", "validation.md"}, {"limitations.md", "validation.md"}} {
		e.open("/help/docs/" + c[0])
		e.wait(`!!document.querySelector("#main article h2")`)
		var links, named int
		e.js(fmt.Sprintf(`[...document.querySelectorAll("#main article a")].filter(a => a.getAttribute("href").includes(%q)).length`, c[1]), &links)
		e.js(fmt.Sprintf(`[...document.querySelectorAll("#main article .md-offline code")].filter(n => n.textContent === %q).length`, c[1]), &named)
		if links != 0 || named != 1 {
			t.Errorf("%s: %d links to %s and %d mentions as text, want 0 and 1", c[0], links, c[1], named)
		}
	}
	e.noErrors("product documentation")
}

// The FDA document: every in-page link has its target, following the first
// one (or the first heading's) scrolls to it, no comment shows, every
// table of the source is a table, every formula a formula, and the rail
// lists the ## headings and filters them.
func TestHelpFDADocument(t *testing.T) {
	e := newEnv(t)
	raw, err := os.ReadFile("../../../docs/actuarial/products/fixed_deferred_annuity.md")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	e.open("/help/docs/products/fixed_deferred_annuity.md")
	e.wait(`!!document.querySelector("#main article h2")`)
	e.screenshot("help_fda")

	seen := map[string]bool{}
	var missing, order []string
	for _, m := range regexp.MustCompile(`\]\(#([^)\s]+)\)`).FindAllStringSubmatch(src, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		order = append(order, m[1])
		var ok bool
		e.js(fmt.Sprintf(`!!document.getElementById(%q) && !!document.querySelector('#main a[data-anchor=%q]')`, m[1], m[1]), &ok)
		if !ok {
			missing = append(missing, m[1])
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d anchors; without a target or a link: %v", len(seen), missing)
	}

	tables, inFence := 0, false
	lines := strings.Split(src, "\n")
	delim := regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)
	var heads []string
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			inFence = !inFence
		}
		if !inFence && i > 0 && strings.Contains(lines[i-1], "|") && strings.Contains(l, "-") && delim.MatchString(l) {
			tables++
		}
		if h, ok := strings.CutPrefix(l, "## "); ok && !inFence {
			heads = append(heads, strings.TrimSpace(h))
		}
	}
	var got int
	e.js(`document.querySelectorAll("#main table").length`, &got)
	if got != tables || tables < 1 {
		t.Errorf("%d tables drawn, the source has %d", got, tables)
	}
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if strings.Contains(text, "<!--") || strings.Contains(text, "code: projection/") || strings.Contains(text, "check:") {
		t.Errorf("a comment shows")
	}
	if strings.Contains(text, `<a id=`) {
		t.Errorf("an anchor tag shows as text")
	}
	var formulas int
	e.js(`document.querySelectorAll("#main figure.md-formula").length`, &formulas)
	if want := strings.Count(src, "```math"); formulas != want {
		t.Errorf("%d formulas drawn, the source has %d", formulas, want)
	}

	if len(order) > 0 {
		e.js(fmt.Sprintf(`document.querySelector('#main a[data-anchor=%q]').click()`, order[0]), nil)
		e.wait(fmt.Sprintf(`(() => { const t = document.getElementById(%q).getBoundingClientRect().top; return t >= 0 && t < 200; })()`, order[0]))
		e.screenshot("help_fda_31")
	}

	var rail []string
	e.js(`[...document.querySelectorAll("#rail nav a")].map(a => a.textContent)`, &rail)
	if strings.Join(rail, "|") != strings.Join(heads, "|") || len(rail) < 5 {
		t.Errorf("the rail: %q, the ## headings %q", rail, heads)
	}
	var inputs []string
	for _, h := range heads {
		if strings.Contains(strings.ToLower(h), "inputs") {
			inputs = append(inputs, h)
		}
	}
	e.typeIn("#search", "inputs")
	e.wait(fmt.Sprintf(`[...document.querySelectorAll("#rail nav a")].map(a => a.textContent).join("|") === %q`, strings.Join(inputs, "|")))
	e.noErrors("FDA document")
}

// Offline: with every request not to the local server blocked, opening
// every Help page asks for nothing outside.
func TestHelpOffline(t *testing.T) {
	e := newEnv(t)
	base := strings.SplitN(e.url, "/?", 2)[0] + "/"
	var mu sync.Mutex
	var blocked []string
	chromedp.ListenTarget(e.ctx, func(ev any) {
		p, ok := ev.(*fetch.EventRequestPaused)
		if !ok {
			return
		}
		go func() {
			ctx := cdp.WithExecutor(e.ctx, chromedp.FromContext(e.ctx).Target)
			if strings.HasPrefix(p.Request.URL, base) {
				fetch.ContinueRequest(p.RequestID).Do(ctx)
				return
			}
			mu.Lock()
			blocked = append(blocked, p.Request.URL)
			mu.Unlock()
			fetch.FailRequest(p.RequestID, network.ErrorReasonBlockedByClient).Do(ctx)
		}()
	})
	if err := chromedp.Run(e.ctx, fetch.Enable()); err != nil {
		t.Fatal(err)
	}
	// The control: a request outside is caught.
	e.open("/help/quickstart")
	e.js(`new Image().src = "https://example.invalid/control.png"`, nil)
	e.wait(`new Promise(r => setTimeout(() => r(true), 300))`)
	mu.Lock()
	caught := len(blocked) == 1 && strings.Contains(blocked[0], "control.png")
	blocked = nil
	mu.Unlock()
	if !caught {
		t.Fatalf("the interception did not catch the control request")
	}
	for _, r := range []string{"/help/quickstart", "/help/docs", "/help/docs/README.md", "/help/docs/products/fixed_deferred_annuity.md", "/help/docs/limitations.md", "/help/shortcuts"} {
		e.open(r)
		e.noErrors(r)
	}
	e.helpItem("help/about")
	e.wait(`!!document.querySelector("dialog[open]")`)
	var fonts bool
	e.js(`document.fonts.ready.then(() => true)`, &fonts)
	mu.Lock()
	defer mu.Unlock()
	if len(blocked) > 0 {
		t.Errorf("requests outside the app: %v", blocked)
	}
}

// Help › Quick start is the documentation's quick start (DC3), drawn as
// Product documentation draws a document: under "Help › Quick start", its
// ## headings in the rail, and each of its pictures loaded from the app
// (img/, served at /help/img/), none broken; a link to another document
// opens it in Help.
func TestHelpQuickStart(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	e.helpItem("help/quickstart")
	e.wait(`location.hash === "#/help/quickstart" && !!document.querySelector("#main article.helpdoc h1")`)
	if got := e.crumbs(); got != "Help›Quick start" {
		t.Errorf("crumbs %q", got)
	}
	var page struct {
		Title  string
		Heads  int
		Images []string
		Links  []string
	}
	e.wait(`[...document.querySelectorAll("#main img.md-img")].length >= 5 && [...document.querySelectorAll("#main img.md-img")].every((i) => (i.scrollIntoView(), i.complete))`)
	e.js(`({Title: document.querySelector("#main h1").textContent,
		Heads: document.querySelectorAll("#main h2").length,
		Images: [...document.querySelectorAll("#main img.md-img")].map((i) => i.getAttribute("src") + " " + i.naturalWidth + " " + (i.alt ? "alt" : "")),
		Links: [...document.querySelectorAll("#main article a[href^='#/help/docs/']")].map((a) => a.getAttribute("href"))})`, &page)
	if page.Title != "Quick start" || page.Heads < 7 {
		t.Errorf("the quick start: %+v", page)
	}
	for _, im := range page.Images {
		f := strings.Fields(im)
		if len(f) != 3 || !strings.HasPrefix(f[0], "/help/img/") || f[1] == "0" || f[2] != "alt" {
			t.Errorf("a picture not loaded, or with no caption: %q", im)
		}
	}
	found := false
	for _, l := range page.Links {
		if l == "#/help/docs/ebs.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("no link to the EBS document: %v", page.Links)
	}
	var rail int
	e.js(`document.querySelectorAll("#rail [data-section], #rail a, #rail button").length`, &rail)
	if rail < 7 {
		t.Errorf("the rail lists %d headings", rail)
	}
	e.noErrors("Help › Quick start")
}
