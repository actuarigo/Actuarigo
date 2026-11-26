//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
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

// projectionPage opens a projection's page and waits for it to draw.
func (e *env) projectionPage(name string) {
	e.t.Helper()
	route := "/projection"
	if name != "" {
		route += "/" + name
	}
	e.open(route)
	e.wait(`!!document.getElementById("proj-readback") && /^Projects /.test(document.getElementById("proj-readback").textContent) && !!document.querySelector("#scope-lines tbody tr")`)
}

// twoProjections writes a second projection, p2 (term only, its own
// valuation date), beside the model's e2e_run (preneed and term).
func (e *env) twoProjections() (p2, own string) {
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nreserves: reserves/reserves.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [preneed, term]\n"), 0o644)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	p2 = filepath.Join(e.td, "projections", "p2.yaml")
	own = filepath.Join(e.td, "projections", "p2.projection.yaml")
	os.WriteFile(p2, []byte("projection: p2.projection.yaml\nreserves: ../reserves/reserves.yaml\nnonforfeiture: none\nfinancials: ../financials.yaml\nout: "+filepath.Join(out, "p2")+"\nlines: [term]\n"), 0o644)
	os.WriteFile(own, []byte("extends: ../e2e_projection.yaml\nvaluation_date: 2026-06-30\n"), 0o644)
	return p2, own
}

// The projection page (SPEC_P1), reached from Home: clicking a row's name
// opens #/projection/<name>, which makes it current (All runs' chooser
// shows it) with no chooser of its own; the crumbs, the read-back, the
// rail, the cards in order, "Projection years"; an inherited value says
// so and an override reverts with Use <base>'s; the old route lands on
// the Scenarios card; an unknown name goes Home with a banner.
func TestProjectionPage(t *testing.T) {
	e := newEnv(t)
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
		Chooser bool
		Crumbs  string
		Rail    []string
		Cards   []string
		Label   string
		Marked  int
	}
	e.js(`({ Chooser: !!document.querySelector("#strip select"),
		Crumbs: document.getElementById("crumbs").textContent,
		Rail: [...document.querySelectorAll("#rail nav a")].map((a) => a.textContent),
		Cards: [...document.querySelectorAll(".projpage section.pcard h2")].map((h) => h.textContent),
		Label: document.querySelector("#field-horizon_years .label").textContent,
		Marked: document.querySelectorAll(".menubar .menu.full.active").length })`, &page)
	if page.Chooser {
		t.Error("the projection page shows the chooser")
	}
	if !strings.HasPrefix(page.Crumbs, "Home›p2") {
		t.Errorf("crumbs %q", page.Crumbs)
	}
	if strings.Join(page.Rail, "|") != "Products|Dates|Asset portfolio|Scenarios|Basis and statements|Sensitivities|Output" {
		t.Errorf("rail %v", page.Rail)
	}
	if strings.Join(page.Cards, "|") != "Products|Dates|Asset portfolio|Scenarios|Basis and statements|Sensitivities|Output" {
		t.Errorf("cards %v", page.Cards)
	}
	if page.Label != "Projection years" {
		t.Errorf("horizon_years is labelled %q", page.Label)
	}
	if page.Marked != 0 {
		t.Errorf("%d menus marked on the projection page", page.Marked)
	}
	e.screenshot("projection_page")

	// It is current now.
	if c := e.currentProjection(); c != "p2" {
		t.Errorf("after opening p2's page the current projection is %q", c)
	}

	// The read-back and the inherited wording.
	e.projectionPage("p2")
	var rb, date, years string
	e.wait(`/earning a fixed/.test(document.getElementById("proj-readback").textContent)`)
	e.js(`document.getElementById("proj-readback").textContent`, &rb)
	if !strings.HasPrefix(rb, "Projects term (in-force) from 2026-06-30 for 50 years, earning a fixed 5.00% a year, on no scenario set, with reserves reserves.") {
		t.Errorf("read-back %q", rb)
	}
	e.js(`document.querySelector("#field-valuation_date").textContent`, &date)
	e.js(`document.querySelector("#field-horizon_years").textContent`, &years)
	if !strings.Contains(date, "only this projection") || !strings.Contains(date, "Use e2e_run's (2026-01-31)") {
		t.Errorf("p2's own valuation date row: %q", date)
	}
	if !strings.Contains(years, "Inherited from e2e_run") {
		t.Errorf("p2's horizon row: %q", years)
	}
	// Use e2e_run's: the own file goes once saved.
	e.clickSel("#field-valuation_date [data-revert]")
	e.wait(`document.querySelector("#field-valuation_date input").value === "2026-01-31" && /Inherited from e2e_run/.test(document.querySelector("#field-valuation_date").textContent)`)
	e.wait(`/from 2026-01-31 /.test(document.getElementById("proj-readback").textContent)`)
	var saved bool
	e.js(saveClick, &saved)
	if _, err := os.Stat(own); !saved || !os.IsNotExist(err) {
		t.Errorf("saved %v; p2's own file after Use e2e_run's: %v", saved, err)
	}

	// On the base, the projections that inherit its dates are named.
	e.projectionPage("e2e_run")
	var heirs string
	e.js(`document.getElementById("dates-heirs") ? document.getElementById("dates-heirs").textContent : ""`, &heirs)
	if heirs != "p2 inherits these unless it sets its own." {
		t.Errorf("e2e_run's dates note %q", heirs)
	}
	if c := e.currentProjection(); c != "e2e_run" {
		t.Errorf("after opening e2e_run's page the current projection is %q", c)
	}

	// The old route lands on the page's Scenarios card.
	e.open("/projections/settings?s=scenarios-card")
	e.wait(`location.hash === "#/projection?s=scenarios-card" && !!document.querySelector("#scenarios-card.landed")`)

	// An unknown name: Home, saying so.
	e.open("/projection/nope")
	e.wait(`location.hash === "#/home" && /No projection named nope\./.test(document.getElementById("banners").textContent)`)
	e.noErrors("projection page")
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
	e.wait(`!!document.querySelector('input:checked + [data-income="asset_portfolio"]') && !!document.querySelector('#field-portfolios [data-portfolio="treaty_b"] input')`)
	var rb string
	e.js(`document.getElementById("proj-readback").textContent`, &rb)
	if !strings.Contains(rb, "backed by the treaty_b portfolio holding cash") {
		t.Errorf("read-back %q", rb)
	}
	if got := e.segChosen(`[id="field-opening_assets.scale_to"]`, "Scale opening assets"); got != "To reserves" {
		t.Errorf("Scale opening assets shows %q", got)
	}
	e.shotOf("", "projection_page_full")
	e.shotOf("#asset-portfolio-card", "projection_asset_portfolio")

	// A fixed rate: the rate, its words; saved, nier written, scale gone.
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input") && !document.getElementById("field-portfolios")`)
	e.typeIn("#field-nier input", "0.045")
	e.wait(`/earning a fixed 4.50% a year/.test(document.getElementById("proj-readback").textContent)`)
	e.shotOf("#asset-portfolio-card", "projection_asset_fixed_rate")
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
	e.wait(`!!document.getElementById("asset-none") && !!document.getElementById("statements-none")`)
	var state struct {
		Chosen int
		RB     string
	}
	e.js(`({ Chosen: document.querySelectorAll("#field-investment_income input:checked").length, RB: document.getElementById("proj-readback").textContent })`, &state)
	if state.Chosen != 0 || !strings.Contains(state.RB, "with no investment income") {
		t.Errorf("with no statements: %+v", state)
	}
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input") && !!document.querySelector("#field-initial_surplus")`)
	e.typeIn("#field-nier input", "0.04")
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
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [term]\n"), 0o644)
	e.projectionPage("")
	e.wait(`/records × .* = .* policy projections?\. Time unknown until the first run\./.test(document.getElementById("run-size").textContent)`)
	var size string
	e.js(`document.getElementById("run-size").textContent`, &size)
	if !strings.Contains(size, "× 1 scenario × 1 run (the base)") {
		t.Errorf("run size before a run: %q", size)
	}
	e.runFromPage(out)
	e.open("/home") // Run left the page on #/projection: away first, to draw it again
	e.projectionPage("")
	e.wait(`/About \d+ minutes?, at this projection's last run speed\./.test(document.getElementById("run-size").textContent)`)
	e.noErrors("run size")
}

// A projection whose own file lists its products opens read-only: the
// banner, the read-back, no Save. Its row on Home is tagged "edit as
// text", the warning in the tag's title, and its Run is there as on any
// row.
func TestProjectionReadOnly(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	os.WriteFile(filepath.Join(e.td, "projections", "hand.yaml"), []byte("projection: hand.projection.yaml\nreserves: none\nnonforfeiture: none\nfinancials: none\nout: "+filepath.Join(filepath.Dir(e.td), "out_hand")+"\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "projections", "hand.projection.yaml"), []byte("extends: ../e2e_projection.yaml\nlines_of_business:\n  - {name: term, product: term, inforce: ../modelpoints_term.csv, inforce_layout: ../inforce/actuarigo_standard.yaml, assumptions: ../liability_assumptions_term.yaml}\n"), 0o644)
	e.open("/projection/hand")
	e.wait(`!!document.getElementById("proj-readonly") && !!document.querySelector("fieldset.readonly[disabled]") && /^Projects /.test(document.getElementById("proj-readback").textContent)`)
	var st struct {
		Banner string
		Save   bool
	}
	e.js(`({ Banner: document.getElementById("proj-readonly").textContent, Save: !document.getElementById("btnSave").classList.contains("hidden") })`, &st)
	if !strings.Contains(st.Banner, "defines its own products; edit it as text") || !strings.HasSuffix(st.Banner, "Open it") || st.Save {
		t.Errorf("read-only page: %+v", st)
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
	e.projectionPage("")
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
	e.projectionPage("")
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
	e.projectionPage("")
	e.wait(`!!document.querySelector('` + rate + `') && document.querySelector('` + rate + `').value !== ""`)
	var back struct{ Rate, Factor string }
	e.js(`({ Rate: document.querySelector('`+rate+`').value, Factor: document.querySelector('`+factor+`').value })`, &back)
	if back.Rate != "0.21" || back.Factor != "0.9281" {
		t.Errorf("read back: %+v", back)
	}
	e.noErrors("income tax")
}
