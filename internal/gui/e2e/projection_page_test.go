//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/chromedp/chromedp"
)

// shotOf saves a screenshot of the element sel (the whole page for "")
// into E2E_SHOTS, as screenshot does the window.
func (e *env) shotOf(sel, name string) {
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf []byte
	act := chromedp.FullScreenshot(&buf, 90)
	if sel != "" {
		act = chromedp.Screenshot(sel, &buf, chromedp.ByQuery)
	}
	if err := chromedp.Run(e.ctx, act); err == nil {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, name+".png"), buf, 0o644)
	}
}

// projectionPage opens a projection's page, Summary (the current
// projection for ""), and waits for its read-back.
func (e *env) projectionPage(name string) {
	e.t.Helper()
	route := "/projection"
	if name != "" {
		route += "/" + name
	}
	e.open(route)
	e.wait(`!!document.getElementById("proj-readback") && /^Projects /.test(document.getElementById("proj-readback").textContent)`)
}

// projSections are the projection page's sections after Summary: id,
// title (the rail's and the frame's) and the element its body is drawn
// in (today's card's id).
var projSections = [][3]string{{"liabilities", "Liabilities", "products-card"}, {"dates", "Dates", "dates-card"}, {"assets", "Assets", "asset-portfolio-card"},
	{"scenarios", "Scenarios", "scenarios-card"}, {"statements", "Statements", "basis-card"}, {"sensitivities", "Sensitivities", "field-sensitivities_run"},
	{"output", "Output", "output-card"}, {"advanced", "Advanced", "advanced-card"}}

// projCard is a section's element id.
func projCard(sec string) string {
	for _, s := range projSections {
		if s[0] == sec {
			return s[2]
		}
	}
	return ""
}

// projectionSection opens a section of a projection's page (the current
// projection for "": #/projection?s=<section>) and waits for it.
func (e *env) projectionSection(name, sec string) {
	e.t.Helper()
	route := "/projection?s=" + sec
	if name != "" {
		route = "/projection/" + name + "/" + sec
	}
	e.open(route)
	e.wait(`!!document.getElementById(` + jsString(projCard(sec)) + `) && ` + quiet)
}

// projGo moves to another section of the open projection page through its
// rail (within the page: unsaved changes kept), and waits for it.
func (e *env) projGo(sec string) {
	e.t.Helper()
	e.clickSel(`#rail nav a[data-section=` + jsString(sec) + `]`)
	if sec == "summary" {
		e.wait(`!!document.getElementById("proj-readback") && /^Projects /.test(document.getElementById("proj-readback").textContent)`)
		return
	}
	e.wait(`!!document.getElementById(` + jsString(projCard(sec)) + `)`)
}

// projOn moves the projection page to section sec when it is open on
// another and the element id is not on it (a helper reaching for a control
// that section holds).
func (e *env) projOn(sec, id string) {
	e.t.Helper()
	var move bool
	e.js(`!!document.getElementById("projection-page") && !document.getElementById(`+jsString(id)+`) && !!document.querySelector('#rail nav a[data-section=`+jsString(sec)+`]')`, &move)
	if move {
		e.projGo(sec)
	}
}

// twoProjections writes a second projection, p2 (term only, its own
// valuation date), beside the model's e2e_run (preneed and term).
func (e *env) twoProjections() (p2, own string) {
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [preneed, term]\n"), 0o644)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	p2 = filepath.Join(e.td, "projections", "p2.yaml")
	own = filepath.Join(e.td, "projections", "p2.projection.yaml")
	os.WriteFile(p2, []byte("projection: p2.projection.yaml\nnonforfeiture: none\nfinancials: ../financials.yaml\nout: "+filepath.Join(out, "p2")+"\nlines: [term]\n"), 0o644)
	// p2's own file holds its own dates (PJ1a: none is read from the model).
	os.WriteFile(own, []byte("extends: ../e2e_projection.yaml\nvaluation_date: 2026-06-30\nhorizon_years: 50\ntime_step: monthly\n"), 0o644)
	return p2, own
}

// The projection page (SPEC_P1, PJ2a), reached from Home: clicking a row's
// name opens #/projection/<name>, Summary, which makes it current (All
// runs' chooser shows it) with no chooser of its own; the crumbs, the
// frame's title (the projection's name), the rail (its name, Projection,
// Summary, a rule, the sections in order), Summary's line, read-back and
// run size; the dates are plain fields of its own on Dates, "Projection
// years", with no inherited wording; each section reached by its route and
// by its old ?s= id; the old route lands on Scenarios; an unknown name
// goes Home with a banner.
func TestProjectionPage(t *testing.T) {
	e := newEnvWith(t, e2eProjectionNoScenarios) // its runs read no scenario
	_, own := e.twoProjections()

	e.open("/home")
	e.wait(`!!document.querySelector("[data-projection='p2'] a.hname")`)
	var href string
	e.js(`document.querySelector("[data-projection='p2'] a.hname").getAttribute("href")`, &href)
	if href != "#/projection/p2" {
		t.Errorf("p2's name links to %q", href)
	}
	e.clickSel("[data-projection='p2'] a.hname")
	e.wait(`location.hash === "#/projection/p2" && !!document.getElementById("proj-readback") && /^Projects /.test(document.getElementById("proj-readback").textContent)`)
	var page struct {
		Chooser      bool
		Crumbs       string
		Crumb, Title string
		Product      string
		Rail         []string
		Rule         []string
		On           string
		Fresh        string
		Size         string
		Foot         []string
		Save         bool
		Marked       int
	}
	e.wait(`document.getElementById("proj-fresh").textContent !== ""`)
	e.js(`({ Chooser: !!document.querySelector("#strip select"),
		Crumbs: document.getElementById("crumbs").textContent,
		Crumb: document.getElementById("page-crumb").textContent, Title: document.getElementById("page-title").textContent,
		Product: document.querySelector("#rail .product").textContent,
		Rail: [...document.querySelectorAll("#rail nav a")].map((a) => a.textContent),
		Rule: [...document.querySelectorAll("#rail nav a.rule")].map((a) => a.textContent),
		On: document.querySelector("#rail nav a.on").textContent,
		Fresh: document.getElementById("proj-fresh").textContent,
		Size: document.querySelector("[data-group='This run']").textContent,
		Foot: [...document.querySelectorAll("#page-foot button:not(.hidden)")].filter((b) => b.offsetParent).map((b) => b.textContent),
		Save: !document.getElementById("btnSave").classList.contains("hidden"),
		Marked: document.querySelectorAll(".menubar .menu.full.active").length })`, &page)
	if page.Chooser {
		t.Error("the projection page shows the chooser")
	}
	if !strings.HasPrefix(page.Crumbs, "Home›p2") {
		t.Errorf("crumbs %q", page.Crumbs)
	}
	if page.Crumb != "p2 › Summary" || page.Title != "p2" || page.Product != "p2Projection" || page.On != "Summary" {
		t.Errorf("Summary's frame: %+v", page)
	}
	if strings.Join(page.Rail, "|") != "Summary|Liabilities|Dates|Assets|Scenarios|Statements|Sensitivities|Output" || strings.Join(page.Rule, "|") != "Liabilities" {
		t.Errorf("rail %v, a rule above %v", page.Rail, page.Rule)
	}
	if page.Fresh != "Not run yet" || !strings.HasPrefix(page.Size, "This runRun size") || !strings.Contains(page.Size, "records ×") {
		t.Errorf("Summary's line %q, run size %q", page.Fresh, page.Size)
	}
	if strings.Join(page.Foot, "|") != "Check|Run" || page.Save {
		t.Errorf("Summary's footer %v (Save shown %v)", page.Foot, page.Save)
	}
	if page.Marked != 0 {
		t.Errorf("%d menus marked on the projection page", page.Marked)
	}
	e.shotOf("", "projection_summary")
	e.screenshot("projection_page")

	// It is current now.
	if c := e.currentProjection(); c != "p2" {
		t.Errorf("after opening p2's page the current projection is %q", c)
	}

	// The read-back, its parts links to the sections that set them.
	e.projectionPage("p2")
	var rb, date, years string
	e.wait(`/earning a fixed/.test(document.getElementById("proj-readback").textContent)`)
	e.js(`document.getElementById("proj-readback").textContent`, &rb)
	if !strings.HasPrefix(rb, "Projects term (in-force) from 2026-06-30 for 50 years, earning a fixed 5.00% a year, on no scenario set. Writes to ") {
		t.Errorf("read-back %q", rb)
	}
	var links []string
	e.js(`[...document.querySelectorAll("#proj-readback a")].map((a) => a.textContent + "=" + a.getAttribute("href"))`, &links)
	for _, want := range []string{"term (in-force)=#/projection/p2/liabilities", "2026-06-30=#/projection/p2/dates", "50 years=#/projection/p2/dates",
		"earning a fixed 5.00% a year=#/projection/p2/assets", "on no scenario set=#/projection/p2/scenarios"} {
		if !slices.Contains(links, want) {
			t.Errorf("the read-back's links %v lack %q", links, want)
		}
	}
	e.clickSel(`#proj-readback a[href="#/projection/p2/dates"]`)
	e.wait(`location.hash === "#/projection/p2/dates" && !!document.querySelector("#dates-card #field-valuation_date")`)
	var label string
	e.js(`document.querySelector("#field-horizon_years .lbl > span").textContent`, &label)
	if label != "Projection horizon" {
		t.Errorf("horizon_years is labeled %q", label)
	}
	e.js(`document.querySelector("#field-valuation_date").textContent`, &date)
	e.js(`document.querySelector("#field-horizon_years").textContent`, &years)
	// PJ1a §4: the dates are plain fields; no inherited wording, no Use
	// e2e_run's.
	var revert bool
	e.js(`!!document.querySelector("#dates-card [data-revert]")`, &revert)
	if strings.Contains(date, "only this projection") || strings.Contains(date, "Use e2e_run") || revert {
		t.Errorf("p2's own valuation date row: %q (a revert control %v)", date, revert)
	}
	if strings.Contains(years, "Inherited") {
		t.Errorf("p2's horizon row: %q", years)
	}
	if raw, _ := os.ReadFile(own); !strings.Contains(string(raw), "valuation_date: 2026-06-30") {
		t.Errorf("p2's own file: %s", raw)
	}
	// A section's frame: its title, the crumb, Reset and Save in its footer.
	var sec struct {
		Crumb, Title string
		Foot         []string
	}
	e.js(`({ Crumb: document.getElementById("page-crumb").textContent, Title: document.getElementById("page-title").textContent,
		Foot: [...document.querySelectorAll("#page-foot button")].filter((b) => b.offsetParent).map((b) => b.textContent) })`, &sec)
	if sec.Crumb != "p2 › Dates" || sec.Title != "Dates" || strings.Join(sec.Foot, "|") != "Reset|Save" {
		t.Errorf("Dates' frame: %+v", sec)
	}

	// On the base, the projections that inherit its dates are named.
	e.projectionSection("e2e_run", "dates")
	var heirs string
	e.js(`document.getElementById("dates-heirs") ? document.getElementById("dates-heirs").textContent : ""`, &heirs)
	if heirs != "" { // PJ1a §4: no projection inherits dates
		t.Errorf("e2e_run's dates note %q", heirs)
	}
	if c := e.currentProjection(); c != "e2e_run" {
		t.Errorf("after opening e2e_run's page the current projection is %q", c)
	}

	// Each section by its route, its title the rail's; Advanced only with
	// Advanced on.
	for _, s := range projSections {
		if s[0] == "advanced" {
			e.js(`document.querySelector("#advSwitch input").click()`, nil)
			e.wait(`[...document.querySelectorAll("#rail nav a")].some((a) => a.textContent === "Advanced")`)
		}
		e.open("/projection/e2e_run/" + s[0])
		e.wait(`!!document.getElementById(` + jsString(s[2]) + `) && document.getElementById("page-title").textContent === ` + jsString(s[1]) +
			` && document.querySelector("#rail nav a.on").textContent === ` + jsString(s[1]))
		e.shotOf("", "projection_"+s[0])
	}
	// Advanced off, on Advanced: Summary.
	e.js(`document.querySelector("#advSwitch input").click()`, nil)
	e.wait(`document.getElementById("page-title").textContent === "e2e_run" && location.hash === "#/projection/e2e_run"`)
	e.open("/projection/e2e_run/advanced")
	e.wait(`document.getElementById("page-title").textContent === "e2e_run" && !!document.getElementById("proj-readback") && ![...document.querySelectorAll("#rail nav a")].some((a) => a.textContent === "Advanced")`)

	// Old links: each of today's card and field ids lands on the section
	// that holds it, at the row.
	for id, want := range map[string]string{"products-card": "Liabilities", "scope-menu": "Liabilities", "field-runs": "Liabilities",
		"dates-card": "Dates", "field-valuation_date": "Dates", "field-horizon_years": "Dates", "field-cash_flow_timing": "Dates",
		"asset-portfolio-card": "Assets", "field-investment_income": "Assets", "field-nier": "Assets",
		"scenarios-card": "Scenarios", "field-scenarios.interest": "Scenarios", "field-scenarios.index": "Scenarios", "field-scenarios": "Scenarios",
		"basis-card": "Statements", "field-nonforfeiture": "Liabilities", "field-initial_surplus": "Statements",
		"field-sensitivities_run": "Sensitivities", "output-card": "Output", "field-out": "Output", "liabilities": "Liabilities", "output": "Output"} {
		e.open("/projection?s=" + id)
		e.wait(`document.getElementById("page-title").textContent === ` + jsString(want))
		if !strings.HasPrefix(id, "field-") || id == "field-runs" || id == "field-sensitivities_run" || want == "Liabilities" {
			continue
		}
		e.wait(`!!document.querySelector(` + jsString(`[id="`+id+`"].landed`) + `)`)
	}

	// The old route lands on the page's Scenarios.
	e.open("/projections/settings?s=scenarios-card")
	e.wait(`location.hash === "#/projection?s=scenarios-card" && !!document.querySelector("#scenarios-card.landed") && document.getElementById("page-title").textContent === "Scenarios"`)

	// An unknown name: Home, saying so.
	e.open("/projection/nope")
	e.wait(`location.hash === "#/home" && /No projection named nope\./.test(document.getElementById("banners").textContent)`)
	e.noErrors("projection page")
}

// Check and Run are Summary's (its footer), through the run panel: a
// check that passes, one that finds errors; an unsaved change on a section
// saved by Run; moving between sections keeps it, and leaving the page
// asks; Open results once the run finished.
func TestProjectionSummaryRun(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [term]\n"), 0o644)

	e.projectionPage("")
	e.clickSel("#proj-check")
	e.wait(`!!document.getElementById("check-ok")`)

	// A change on Output, kept through Summary and Dates, saved by Run.
	e.projectionSection("", "output")
	out2 := filepath.Join(filepath.Dir(e.td), "out2")
	os.MkdirAll(out2, 0o755)
	e.clickSel(`#field-out [data-browse]`)
	e.pickFolder(out2)
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.projGo("dates")
	e.projGo("summary")
	var kept struct {
		Dirty bool
		RB    string
	}
	e.js(`({ Dirty: !document.getElementById("unsaved").classList.contains("hidden"), RB: document.getElementById("proj-readback").textContent })`, &kept)
	if !kept.Dirty || !strings.Contains(kept.RB, "Writes to "+out2) {
		t.Errorf("after moving between sections: %+v", kept)
	}
	// Leaving the page asks (Cancel stays).
	e.js(`location.hash = "#/home"`, nil)
	e.wait(`!!document.querySelector("dialog[open]") && /Save changes to e2e_run\?/.test(document.querySelector("dialog[open]").textContent)`)
	e.js(`[...document.querySelectorAll("dialog[open] button")].find((b) => b.textContent === "Cancel").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]") && location.hash.startsWith("#/projection")`)
	e.startRun()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
	if rf, _ := runner.LoadRunFile(run); filepath.Join(e.td, rf.Out) != out2 {
		t.Errorf("Run did not save the change: out %q", rf.Out)
	}
	e.wait(`(() => { const b = document.getElementById("runpanel-bar"); return !!b && b.dataset.running === "no"; })()`)
	// Summary's line and Open results follow the finished run.
	e.wait(`/^Up to date · ran /.test(document.getElementById("proj-fresh").textContent) && !!document.getElementById("proj-open-results")`)
	e.clickSel("#proj-open-results")
	e.wait(`location.hash === "#/outputs/run/" + encodeURIComponent(` + jsString(out2) + `)`)

	// A check that finds errors: the run panel lists them.
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: missing_financials.yaml\nout: "+out+"\nlines: [term]\n"), 0o644)
	e.projectionPage("")
	e.clickSel("#proj-check")
	e.wait(`!!document.getElementById("check-errors")`)
	e.noErrors("summary run")
}

// The Asset portfolio card: A fixed rate writes nier and drops the
// opening assets' scaling; Portfolio writes investment_income:
// asset_portfolio and drops nier, the run file's portfolios and strategy
// kept through a switch to a fixed rate and back, and the rate back when
// switching back; the read-back follows.
func TestProjectionAssetPortfolio(t *testing.T) {
	e := newALMEnv(t)
	fin := filepath.Join(e.td, "financials.yaml")
	os.WriteFile(fin, []byte("format_version: 3\n\ninvestment_income: asset_portfolio\nopening_assets: {scale_to: liabilities}\ninitial_surplus: 0\n"), 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, append(raw, []byte("portfolios: [treaty_b]\n")...), 0o644)

	e.projectionPage("")
	e.wait(`/backed by/.test(document.getElementById("proj-readback").textContent)`)
	var rb string
	e.js(`document.getElementById("proj-readback").textContent`, &rb)
	if !strings.Contains(rb, "backed by the treaty_b portfolio holding cash") {
		t.Errorf("read-back %q", rb)
	}
	e.projGo("assets")
	e.wait(`!!document.querySelector('input:checked + [data-income="asset_portfolio"]') && !!document.querySelector('#field-portfolios [data-portfolio="treaty_b"] input')`)
	if got := e.segChosen(`[id="field-opening_assets.scale_to"]`, "Scale opening assets"); got != "To reserves" {
		t.Errorf("Scale opening assets shows %q", got)
	}
	e.shotOf("", "projection_page_full")
	e.shotOf("#asset-portfolio-card", "projection_asset_portfolio")

	// A fixed rate: the rate, its words; saved, nier written, scale gone.
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input") && !document.getElementById("field-portfolios")`)
	e.typeIn("#field-nier input", "0.045")
	e.shotOf("#asset-portfolio-card", "projection_asset_fixed_rate")
	e.projGo("summary")
	e.wait(`/earning a fixed 4.50% a year/.test(document.getElementById("proj-readback").textContent)`)
	e.projGo("assets")
	var saved bool
	e.js(saveClick, &saved)
	b, _ := os.ReadFile(fin)
	if !saved || !regexp.MustCompile(`(?m)^nier: 0\.045`).Match(b) || !strings.Contains(string(b), "investment_income: nier") || strings.Contains(string(b), "scale_to") {
		t.Errorf("saved %v, financials after A fixed rate:\n%s", saved, b)
	}
	if rf, _ := runner.LoadRunFile(run); strings.Join(rf.Portfolios, ",") != "treaty_b" {
		t.Errorf("the run file's portfolios after A fixed rate: %v", rf.Portfolios)
	}

	// Portfolio again: the list kept; scaled to reserves plus surplus.
	e.clickSel(`[data-income="asset_portfolio"]`)
	e.wait(`!!document.querySelector('#field-portfolios [data-portfolio="treaty_b"] input:checked') && !document.querySelector("#field-nier")`)
	e.pick(`[id="field-opening_assets.scale_to"]`, "To reserves plus surplus")
	e.js(saveClick, &saved)
	b, _ = os.ReadFile(fin)
	if !saved || !strings.Contains(string(b), "investment_income: asset_portfolio") || strings.Contains(string(b), "nier:") || !strings.Contains(string(b), "liabilities_plus_surplus") {
		t.Errorf("saved %v, financials after Portfolio:\n%s", saved, b)
	}
	if rf, _ := runner.LoadRunFile(run); strings.Join(rf.Portfolios, ",") != "treaty_b" {
		t.Errorf("the run file's portfolios after Portfolio: %v", rf.Portfolios)
	}
	// Back to A fixed rate: the rate cleared on the way is there again.
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input") && document.querySelector("#field-nier input").value === "0.045"`)
	e.noErrors("asset portfolio")
}

// A projection with financials: none: neither option chosen, the
// statements say how they are added; the first choice creates
// financials.yaml beside the run file and points the run file at it.
func TestProjectionFirstAssetChoice(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, []byte(strings.Replace(string(raw), "financials: financials.yaml", "financials: none", 1)), 0o644)
	fin := filepath.Join(e.td, "financials.yaml")
	os.Remove(fin)

	e.projectionPage("")
	var state struct {
		Chosen int
		RB     string
	}
	e.js(`({ RB: document.getElementById("proj-readback").textContent })`, &state)
	e.projectionSection("", "statements")
	e.wait(`!!document.getElementById("statements-none")`)
	e.projGo("assets")
	e.wait(`!!document.getElementById("asset-none")`)
	e.js(`document.querySelectorAll("#field-investment_income input:checked").length`, &state.Chosen)
	if state.Chosen != 0 || !strings.Contains(state.RB, "with no investment income") {
		t.Errorf("with no statements: %+v", state)
	}
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input")`)
	e.typeIn("#field-nier input", "0.04")
	e.projGo("statements")
	e.wait(`!!document.querySelector("#field-initial_surplus")`)
	e.typeIn("#field-initial_surplus input", "0")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var b string
		e.js(`document.getElementById("banners").textContent`, &b)
		t.Fatalf("not saved: %s", b)
	}
	if rf, err := runner.LoadRunFile(run); err != nil || rf.Financials != "financials.yaml" {
		t.Errorf("the run file's financials: %q %v", rf.Financials, err)
	}
	if b, err := os.ReadFile(fin); err != nil || !strings.Contains(string(b), "investment_income: nier") || !regexp.MustCompile(`(?m)^nier: 0\.04`).Match(b) {
		t.Errorf("financials.yaml (%v):\n%s", err, b)
	}
	e.noErrors("first asset choice")
}

// The run size: records × scenarios × runs, the time unknown before the
// first run, from the last run's speed after it.
func TestProjectionRunSize(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [term]\n"), 0o644)
	e.projectionPage("")
	e.wait(`/records × .* = .* policy projections?\. Time unknown until the first run\./.test(document.getElementById("run-size").textContent) && document.querySelector("#run-size").closest("[data-group]").dataset.group === "This run"`)
	var size string
	e.js(`document.getElementById("run-size").textContent`, &size)
	if !strings.Contains(size, "× 1 scenario × 1 run (the base)") {
		t.Errorf("run size before a run: %q", size)
	}
	e.runFromPage(out)
	e.open("/home") // Run left the page on #/projection: away first, to draw it again
	e.projectionPage("")
	e.wait(`/About \d+ minutes?, at this projection's last run speed\./.test(document.getElementById("run-size").textContent)`)
	var fast struct{ Warn bool }
	e.js(`({ Warn: document.getElementById("run-size").classList.contains("warn") })`, &fast)
	if fast.Warn {
		t.Error("a quick run's size is marked slow")
	}
	// A run over an hour at the last run's speed (the speed read as a
	// billion seconds): the size is marked, in today's color for it (the
	// quiet amber rule: muted, as the old page's slow run size).
	e.js(`(async () => { const { api } = await import("/api.js"); const orig = api.projections;
		api.projections = async (...a) => { const r = await orig(...a); for (const p of r.projections) if (p.last_run) p.last_run.seconds = 1e9; return r; }; return true; })()`, nil)
	e.open("/home")
	e.projectionPage("")
	e.wait(`/About .*, at this projection's last run speed\./.test(document.getElementById("run-size").textContent) && document.getElementById("run-size").classList.contains("warn")`)
	var slow struct{ Color, Muted string }
	e.js(`(() => { const p = document.createElement("span"); p.style.color = "var(--muted)"; document.body.append(p);
		const r = { Color: getComputedStyle(document.getElementById("run-size")).color, Muted: getComputedStyle(p).color }; p.remove(); return r; })()`, &slow)
	if slow.Color != slow.Muted {
		t.Errorf("a slow run's size is in %s, not today's %s", slow.Color, slow.Muted)
	}
	e.noErrors("run size")
}

// A projection whose own file lists its products opens read-only: the
// banner, the read-back, no Save. Its row on Home is tagged "edit as
// text", the warning in the tag's title, and its Run is there as on any
// row.
func TestProjectionReadOnly(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	os.WriteFile(filepath.Join(e.td, "projections", "hand.yaml"), []byte("projection: hand.projection.yaml\nnonforfeiture: none\nfinancials: none\nout: "+filepath.Join(filepath.Dir(e.td), "out_hand")+"\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "projections", "hand.projection.yaml"), []byte("extends: ../e2e_projection.yaml\nlines_of_business:\n  - {name: term, product: term, inforce: ../modelpoints_term.csv, inforce_layout: ../inforce/actuarigo_standard.yaml, assumptions: ../liability_assumptions_term.yaml}\n"), 0o644)
	e.open("/projection/hand")
	e.wait(`!!document.getElementById("proj-readonly") && /^Projects /.test(document.getElementById("proj-readback").textContent) && !!document.getElementById("proj-run")`)
	var st struct {
		Banner string
		Notes  int
		Save   bool
	}
	e.js(`({ Banner: document.getElementById("proj-readonly").textContent, Notes: document.querySelectorAll("#page-notes .note").length, Save: !document.getElementById("btnSave").classList.contains("hidden") })`, &st)
	if !strings.Contains(st.Banner, "defines its own products; edit it as text") || !strings.HasSuffix(st.Banner, "Open it") || st.Save || st.Notes != 1 {
		t.Errorf("read-only page: %+v", st)
	}
	// Every section's controls disabled, the note on each, no Save, no Reset.
	for _, sec := range []string{"liabilities", "dates", "statements", "output"} {
		e.projGo(sec)
		e.wait(`!!document.querySelector("fieldset.readonly[disabled] #` + projCard(sec) + `") && !!document.getElementById("proj-readonly")`)
		e.js(`({ Banner: document.getElementById("proj-readonly").textContent, Notes: document.querySelectorAll("#page-notes .note").length,
			Save: !document.getElementById("btnSave").classList.contains("hidden") || !!document.getElementById("proj-reset") })`, &st)
		if st.Save || st.Notes != 1 {
			t.Errorf("read-only %s: %+v", sec, st)
		}
	}
	e.open("/home")
	e.wait(`!!document.querySelector("article[data-projection='hand'] [data-readonly='hand']")`)
	var tag struct{ Text, Title string }
	e.js(`(() => { const t = document.querySelector("[data-readonly='hand']"); return { Text: t.textContent, Title: t.title }; })()`, &tag)
	if tag.Text != "edit as text" || !strings.Contains(tag.Title, "defines its own products; edit it as text") {
		t.Errorf("hand's tag on Home: %+v", tag)
	}
	var others int
	e.js(`document.querySelectorAll("[data-readonly]").length`, &others)
	if others != 1 {
		t.Errorf("%d rows tagged edit as text, want hand's alone", others)
	}
	e.wait(`!!document.querySelector("[data-run='hand']")`)
	e.screenshot("home_readonly")
	e.noErrors("read-only projection")
}

// A mid-month valuation date (SPEC_G2a): saving the projection page shows
// the loader's refusal, which names the month-end to use, and the file
// keeps its date.
func TestProjectionMidMonthDate(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "e2e_projection.yaml")
	before, _ := os.ReadFile(p)
	e.projectionSection("", "dates")
	e.js(`(() => { const i = document.querySelector("#field-valuation_date input");
		i.value = "2026-01-15"; i.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`, nil)
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	var saved bool
	e.js(saveClick, &saved)
	if saved {
		t.Error("a mid-month valuation date saved")
	}
	e.wait(`/Valuation date 2026-01-15 is not the last day of its month: a projection is valued at a month-end \(2026-01-31\)/.test(document.body.textContent)`)
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Errorf("the projection file changed:\n%s", after)
	}
}

// The income tax's two inputs are rows of the projection page's Statements:
// typed, saved into the statements file's tax block, and read back; left
// blank, the file holds no tax key.
func TestProjectionIncomeTax(t *testing.T) {
	e := newEnv(t)
	fin := filepath.Join(e.td, "financials.yaml")
	e.projectionSection("", "statements")
	rate, factor := `[id="field-tax.rate"] input`, `[id="field-tax.tax_reserve_factor"] input`
	e.wait(`!!document.querySelector('` + rate + `') && !!document.querySelector('` + factor + `')`)
	var blank struct{ Rate, Factor string }
	e.js(`({ Rate: document.querySelector('`+rate+`').value, Factor: document.querySelector('`+factor+`').value })`, &blank)
	if b, _ := os.ReadFile(fin); blank.Rate != "" || blank.Factor != "" || strings.Contains(string(b), "tax") {
		t.Fatalf("before typing: %+v\n%s", blank, b)
	}
	e.typeIn(rate, "0.21")
	e.typeIn(factor, "0.9281")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		var b string
		e.js(`document.getElementById("banners").textContent`, &b)
		t.Fatalf("not saved: %s", b)
	}
	cfg, err := financials.LoadConfig(fin)
	if err != nil || cfg.TaxRate != 0.21 || cfg.TaxReserveFactor != 0.9281 {
		b, _ := os.ReadFile(fin)
		t.Fatalf("financials.yaml (%v): %+v\n%s", err, cfg, b)
	}
	e.projectionSection("", "statements")
	e.wait(`!!document.querySelector('` + rate + `') && document.querySelector('` + rate + `').value !== ""`)
	var back struct{ Rate, Factor string }
	e.js(`({ Rate: document.querySelector('`+rate+`').value, Factor: document.querySelector('`+factor+`').value })`, &back)
	if back.Rate != "0.21" || back.Factor != "0.9281" {
		t.Errorf("read back: %+v", back)
	}
	e.noErrors("income tax")
}

// The fixed rate is the standard source field (PJ3b, D6): its menu is
// Value and Table… only; a table picked through the table browser writes
// {from_table: file} into the statements file, the field purple; Summary's
// read-back and Home say the rate is from a table; the field's chevron
// opens the table page, by projection year; a number typed again saves as
// a number.
func TestProjectionFixedRateTable(t *testing.T) {
	e := newEnv(t)
	fin := filepath.Join(e.td, "financials.yaml")
	table := filepath.Join(e.td, "tables", "earned_rate.csv")
	os.MkdirAll(filepath.Dir(table), 0o755)
	os.WriteFile(table, []byte("projection_year,value\n1,0.05\n2,0.045\n"), 0o644)

	e.projectionSection("e2e_run", "assets")
	e.wait(`!!document.querySelector("#field-nier .num .src")`)
	if got := e.menuText("#field-nier"); got != "Value|Table…" {
		t.Errorf("the rate's menu reads %q, want Value|Table…", got)
	}
	e.chooseTable("#field-nier", table)
	e.wait(`(() => { const n = document.querySelector("#field-nier .num"); return !!n && n.classList.contains("table") && n.classList.contains("linked"); })()`)
	e.shotOf("#asset-portfolio-card", "projection_asset_rate_table")
	var saved bool
	e.js(saveClick, &saved)
	raw, _ := os.ReadFile(fin)
	if !saved || !strings.Contains(string(raw), "nier: {from_table: tables/earned_rate.csv}") {
		t.Fatalf("saved %v, financials after a table:\n%s", saved, raw)
	}
	if cfg, err := financials.LoadConfig(fin); err != nil || cfg.NIERTable == "" {
		t.Errorf("the statements file loads %v, its table %q", err, cfg.NIERTable)
	}
	e.projGo("summary")
	e.wait(`/earning a rate by projection year from the table earned_rate,/.test(document.getElementById("proj-readback").textContent)`)
	e.open("/home")
	e.wait(`!!document.querySelector("[data-projection='e2e_run'] [data-income=nier]")`)
	var home string
	e.js(`document.querySelector("[data-projection='e2e_run'] [data-income=nier]").textContent`, &home)
	if home != "Fixed earned rate from the table earned_rate" {
		t.Errorf("Home's assets read %q", home)
	}

	// The chevron: the table page, in the projection's rail, by projection
	// year.
	e.projectionSection("e2e_run", "assets")
	e.wait(`!!document.querySelector("#field-nier [data-table-page]")`)
	e.clickSel(`#field-nier [data-table-page]`)
	e.wait(`location.hash === "#/projection/e2e_run/assets/table:nier" && !!document.querySelector("[data-table-page-of=nier] [data-shape-rows]")`)
	var page struct {
		Rows    string
		Options []string
		On      string
		Extra   bool
	}
	// Its schema row declares projection_year alone: no Columns, no Varies by.
	e.js(`({ Rows: document.querySelector("[data-shape-rows]").value, Options: [...document.querySelectorAll("[data-shape-rows] option")].map((o) => o.value),
		On: (document.querySelector("#rail nav a.on") || {}).textContent || "",
		Extra: !!document.querySelector("[data-shape-cols], [data-varies-add]") })`, &page)
	if page.Rows != "projection_year" || strings.Join(page.Options, ",") != ",projection_year" || page.On != "Assets" || page.Extra {
		t.Errorf("the rate's table page: %+v", page)
	}
	e.shotOf("", "projection_rate_table_page")

	// A number again: saved as a number.
	e.projectionSection("e2e_run", "assets")
	e.openMenu("#field-nier")
	e.clickSel(`.kmenu button[data-value=value]`)
	e.wait(`!!document.querySelector("#field-nier .num[data-source=value] input")`)
	e.typeIn("#field-nier input", "0.04")
	e.js(saveClick, &saved)
	raw, _ = os.ReadFile(fin)
	if !saved || !regexp.MustCompile(`(?m)^nier: 0\.04\s`).Match(raw) {
		t.Errorf("saved %v, financials after a number:\n%s", saved, raw)
	}
	e.noErrors("fixed rate table")
}
