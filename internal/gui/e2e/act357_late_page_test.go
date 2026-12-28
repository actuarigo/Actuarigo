//go:build e2e

package e2e

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// holdFrom holds the page's next request whose address contains part, and
// says when it is held (window.held) and answered (window.letGo()).
func (e *env) holdFrom(part string) {
	e.t.Helper()
	e.js(`(() => {
		const send = window.fetch;
		window.held = false; window.answered = false;
		let first = true;
		window.fetch = async function (...args) {
			if (!first || !(String(args[0]) + " " + (args[1]?.body || "")).includes(`+jsString(part)+`)) return send.apply(this, args);
			first = false;
			const answer = await send.apply(this, args);
			window.held = true;
			await new Promise((r) => { window.letGo = r; });
			window.answered = true;
			return answer;
		};
	})()`, nil)
}

const act357Rate = `[data-crediting="account_value.crediting"] [data-part="floor"] input`

// ACT-357: a product page left while it loads, its file answered after an
// edit on the page opened instead: the newer page, its edit, its unsaved
// mark and its Save stay as they were.
func TestLateProductPage(t *testing.T) {
	e := newEnv(t)
	term := e.readFile("liability_assumptions_term.yaml")
	e.open("/help")
	e.holdFrom("liability_assumptions_term.yaml")
	e.js(`(location.hash = "#/product/term/lapse", true)`, nil)
	e.wait(`window.held`)
	e.js(`(location.hash = "#/product/fda/crediting", true)`, nil)
	e.wait(`!!document.querySelector('` + act357Rate + `')`)
	e.quietPage()
	e.typeIn(act357Rate, "0.012")
	e.js(`(window.letGo(), true)`, nil)
	e.wait(`window.answered`)
	e.js(`new Promise((r) => setTimeout(() => r(true), 1500))`, nil)
	e.quietPage()
	var got struct {
		Hash, Title, Rate, Crumbs string
		Unsaved, Save             bool
	}
	e.js(`({ Hash: location.hash, Title: document.getElementById("page-title")?.textContent || "", Crumbs: document.getElementById("page-crumb")?.textContent || "",
		Rate: document.querySelector('`+act357Rate+`')?.value || "", Unsaved: !document.getElementById("unsaved")?.classList.contains("hidden"),
		Save: !!document.querySelector("#main #btnSave") })`, &got)
	t.Logf("after the late page: %+v", got)
	if got.Rate != "0.012" || !got.Unsaved || !got.Save || !strings.Contains(got.Crumbs, "fda") {
		t.Errorf("the late page changed the newer one: %+v", got)
	}
	var saved bool
	e.js(saveClick, &saved)
	if !strings.Contains(e.readFile("liability_assumptions_fda.yaml"), "floor: 0.012") {
		t.Errorf("Save (%v) did not write the edit", saved)
	}
	if e.readFile("liability_assumptions_term.yaml") != term {
		t.Error("Save changed the other product's file")
	}
	e.noErrors("a late product page")
}

// Every kind of page left while it reads, for a page with an edit not
// saved: answered late, it changes nothing there. A product page and a
// valuation page are the newer page in turn, and a valuation the late one.
func TestLatePagesKeepTheEdit(t *testing.T) {
	// A late page of each way of opening: a list, a document, a frame.
	lateFew := []string{"/liabilities/products", "/assets/portfolios", "/doc/liability/TERM", "/structure/entities", "/outputs/runs"}
	ebs := func(t *testing.T) *env { return newReportingFixtureEnv(t, "ebs") }
	const coc = `[data-row="setting:coc_rate"] input`
	for _, c := range []struct {
		name         string
		env          func(t *testing.T) *env
		newer, input string
		late         []string
	}{
		{"liabilities and assets over a product", newEnv, "/product/fda/crediting", act357Rate, []string{
			"/product/term/lapse", "/liabilities/products", "/liabilities/inforce", "/liabilities/formats", "/liabilities/deals",
			"/assets/portfolios", "/assets/classes", "/assets/holdings", "/assets/strategies", "/assets/formats", "/assets/formats/new"}},
		{"the rest over a product", newEnv, "/product/fda/crediting", act357Rate, []string{
			"/economics/sets", "/economics/generators", "/structure/mapping", "/structure/entities", "/projection", "/sensitivities/all",
			"/sensitivities/new", "/outputs/latest", "/outputs/runs", "/help/docs", "/help/quickstart", "/home", "/doc/liability/TERM"}},
		{"over a valuation", ebs, "/valuation/ebs/capital", coc, []string{"/home", "/liabilities/products", "/structure/entities", "/outputs/runs", "/projection", "/valuation/ebs/covered"}},
		{"a valuation over a product", ebs, "/product/spia/mortality", "[id='field-mortality.scalar'] .num input", []string{"/valuation/ebs/capital", "/valuation/ebs"}},
		{"over a sensitivity", func(t *testing.T) *env {
			e := newEnv(t)
			p := e.sensFile("late", "liability_assumptions_term.yaml")
			writeTo(t, p, string(mustRead(t, p))+"\nmortality:\n  scalar: 1.2\n")
			e.addSens("late", "term", p)
			return e
		}, sensRoute("late", "term", "mortality"), "[id='field-mortality.scalar'] .num input", lateFew},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := c.env(t)
			e.lateOver(c.newer, c.input, c.late)
		})
	}
	// The starter model's asset class and strategy pages (a portfolio's own
	// sections hold no number to type).
	t.Run("over the asset pages", func(t *testing.T) {
		e, _ := starterEnv(t, nil)
		late := []string{"/liabilities/products", "/assets/strategies", "/structure/entities", "/outputs/runs"}
		e.lateOver("/asset/us_preneed%20bonds/credit", `#main input[aria-label="Net default rate"]`, late)
		e.lateOver("/strategy/a_rated_bonds", `#main input[aria-label="Minimum cash share"]`, late)
	})
}

// Back to a page fully drawn, taken while the next one loads, draws it
// again: the one left is not asked to go on, and the late one stays away.
func TestBackWhileTheNextPageLoads(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/lapse")
	e.wait(`document.getElementById("page-crumb")?.textContent.startsWith("term")`)
	e.holdFrom("liability_assumptions_fda.yaml")
	e.js(`(location.hash = "#/product/fda/crediting", true)`, nil)
	e.wait(`window.held`)
	e.js(`(history.back(), true)`, nil)
	e.wait(`location.hash === "#/product/term/lapse" && document.getElementById("page-crumb")?.textContent.startsWith("term")`)
	e.js(`(window.letGo(), new Promise((r) => setTimeout(() => r(true), 800)))`, nil)
	e.quietPage()
	var got string
	e.js(`location.hash + " " + document.getElementById("page-crumb").textContent + " " + (document.querySelector("#rail .product b")?.textContent || "") + " " + document.querySelectorAll("#main > .pframe").length`, &got)
	if !strings.HasPrefix(got, "#/product/term/lapse term") || !strings.HasSuffix(got, "term 1") {
		t.Errorf("after Back: %q", got)
	}
	e.noErrors("Back while loading")
}

// A product page left before its in-force summary is read: the summary,
// answered late, does not draw its rail over the next page's.
func TestLateSummaryKeepsTheRail(t *testing.T) {
	e := newEnv(t)
	e.open("/help")
	e.js(`(() => {
		const send = window.fetch, opened = new Promise((r) => { window.letGo = r; });
		window.fetch = async function (...args) {
			// (The page reads it before it draws too: that one goes through.)
			const drawn = document.getElementById("page-crumb")?.textContent.startsWith("term");
			const answer = await send.apply(this, args);
			if (drawn && String(args[0]).includes("/api/inforce/summary")) { window.held = true; await opened; }
			return answer;
		};
	})()`, nil)
	e.js(`(location.hash = "#/product/term/lapse", true)`, nil)
	e.wait(`window.held && document.getElementById("page-crumb")?.textContent.startsWith("term")`)
	e.js(`(location.hash = "#/doc/liability/" + `+jsString(url.QueryEscape(filepath.Join(e.td, "liability_assumptions_fda.yaml")))+`, true)`, nil)
	e.wait(`document.getElementById("main").querySelector("[id^='field-']") && !document.querySelector("#rail .product")`)
	e.js(`new Promise((r) => setTimeout(() => r(true), 800))`, nil)
	var before, after string
	e.js(`document.getElementById("rail").textContent`, &before)
	e.js(`(window.letGo(), new Promise((r) => setTimeout(() => r(true), 800)))`, nil)
	e.js(`document.getElementById("rail").textContent`, &after)
	if before != after {
		t.Errorf("the rail was %q, and is %q", before, after)
	}
	e.noErrors("a late summary")
}

// An asset class page left while its schema or holdings are read takes its
// field router with it: an error's link on the next page never opens it.
func TestLateClassLeavesNoRouter(t *testing.T) {
	e := newALMEnv(t)
	e.open("/outputs/runs")
	e.holdFrom("/api/asset-classes/summary")
	e.js(`(location.hash = "#/asset/treaty_b", true)`, nil)
	e.wait(`window.held`)
	e.js(`(location.hash = "#/liabilities/deals", true)`, nil)
	e.wait(`/Deals/.test(document.getElementById("main").textContent)`)
	e.js(`(window.letGo(), new Promise((r) => setTimeout(() => r(true), 500)))`, nil)
	e.js(`import("./pages/doc.js").then((d) => d.scrollToField("defaults.rate")).then(() => true, () => true)`, nil)
	if got := e.hash(); got != "#/liabilities/deals" {
		t.Errorf("a field's link went to %s", got)
	}
	e.noErrors("a late class page")
}

// A holdings file added through its address (the wizard's way back) is
// added once: the address goes before the request, so that Back, from a
// page opened before it answered, does not add it again.
func TestHoldingsAddedOnce(t *testing.T) {
	e := newALMEnv(t)
	e.open("/outputs/runs")
	e.js(`(() => {
		const send = window.fetch;
		window.adds = 0;
		window.fetch = async function (...args) {
			if (!String(args[1]?.body || "").includes('"add_file"')) return send.apply(this, args);
			window.adds++;
			const answer = await send.apply(this, args);
			await new Promise((r) => { window.letGo = r; });
			return answer;
		};
		location.hash = "#/assets/holdings?add=treaty_b&file=" + encodeURIComponent(`+jsString(filepath.Join(e.td, "assets", "asset_inforce.csv"))+`) + "&layout=" + encodeURIComponent("builtin:legacy_holdings");
	})()`, nil)
	e.wait(`!!window.letGo`)
	e.js(`(location.hash = "#/liabilities/deals", true)`, nil)
	e.wait(`/Deals/.test(document.getElementById("main").textContent)`)
	e.js(`(window.letGo(), new Promise((r) => setTimeout(() => r(true), 300)))`, nil)
	e.js(`(history.back(), true)`, nil)
	e.wait(`location.hash.startsWith("#/assets/holdings") && /Holdings files/.test(document.getElementById("main").textContent)`)
	e.quietPage()
	var adds int
	e.js(`window.adds`, &adds)
	if adds != 1 || strings.Contains(e.hash(), "add=") {
		t.Errorf("added %d times; the address %s", adds, e.hash())
	}
}

// lateOver opens each late page and, once it is reading, leaves it for
// newer, edits input there, then lets the late page's answers through.
func (e *env) lateOver(newer, input string, late []string) {
	e.t.Helper()
	e.open("/help/shortcuts")
	// gate holds the answers of the requests made while it is set. The
	// router reads the state before it draws a page: that is let through.
	e.js(`(() => {
		const send = window.fetch;
		window.fetch = async function (...args) {
			const gate = String(args[0]).startsWith("/api/state") && !window.gate?.n ? null : window.gate;
			if (gate) gate.n++;
			const answer = await send.apply(this, args);
			if (gate) { await gate.opened; gate.n--; }
			return answer;
		};
		window.newGate = () => { const g = { n: 0 }; g.opened = new Promise((r) => { g.open = r; }); return (window.late = window.gate = g); };
		return true;
	})()`, nil)
	type page struct {
		Value, Title, Crumbs, Hash, Rail, Banners string
		Frames, Parts                             int
		Unsaved, Save, Framed                     bool
	}
	look := func() (p page) {
		e.js(`({ Value: document.querySelector(`+jsString(input)+`)?.value || "", Title: document.getElementById("page-title")?.textContent || "",
			Crumbs: document.getElementById("page-crumb")?.textContent || "", Hash: location.hash, Rail: document.getElementById("rail").textContent,
			Banners: document.getElementById("banners").textContent, Frames: document.querySelectorAll("#main > .pframe").length,
			Parts: document.getElementById("main").children.length, Unsaved: !document.getElementById("unsaved")?.classList.contains("hidden"),
			Save: !!document.querySelector("#btnSave:not(.hidden)"), Framed: !!document.querySelector("#main #btnSave") })`, &p)
		return p
	}
	pause := func(ms string) { e.js(`new Promise((r) => setTimeout(() => r(true), `+ms+`))`, nil) }
	for _, route := range late {
		route = strings.Replace(route, "TERM", url.QueryEscape(filepath.Join(e.td, "liability_assumptions_term.yaml")), 1)
		e.js(`(location.hash = "#/help/shortcuts", true)`, nil)
		e.quietPage()
		e.js(`(window.newGate(), location.hash = `+jsString("#"+route)+`, true)`, nil)
		pause("400")
		var held int
		e.js(`window.late.n`, &held)
		if held == 0 {
			e.t.Errorf("%s: nothing held: not a late page", route)
			continue
		}
		e.js(`(window.gate = null, location.hash = `+jsString("#"+newer)+`, true)`, nil)
		// What both pages read (the schema, kept once read) comes to the
		// newer one with the late one's: wait for its field, not for quiet.
		e.wait(`!!document.querySelector(` + jsString(input) + `)`)
		pause("300")
		e.typeIn(input, "0.0123")
		before := look()
		e.js(`(window.late.open(), true)`, nil)
		e.wait(`window.late.n === 0`)
		pause("300")
		e.quietPage()
		after := look()
		if before.Value != "0.0123" || !before.Unsaved || !before.Save {
			e.t.Errorf("%s: test setup, before it is answered: %+v", route, before)
		}
		if after != before {
			e.t.Errorf("%s, answered late, changed %s:\n before %+v\n after  %+v", route, newer, before, after)
		}
		e.js(`import("./shell.js").then((m) => (m.shell.setDirty(false), true))`, nil)
	}
	e.noErrors("late pages")
}
