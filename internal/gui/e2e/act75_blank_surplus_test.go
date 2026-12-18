//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// act75Run presses Run on p1's page and waits for the run to end; it
// answers "" when the run wrote its results, else the run's log.
func (e *env) act75Run(cfg string) string {
	e.t.Helper()
	e.projectionPage("p1")
	e.startRun()
	var done bool
	e.js(`(async () => {
		for (let i = 0; i < 600; i++) {
			const b = document.getElementById("runpanel-bar");
			if (b && b.dataset.running === "no") return !!document.getElementById("runpanel-results");
			await new Promise(r => setTimeout(r, 300));
		}
		return false;
	})()`, &done)
	if done {
		return ""
	}
	var panel string
	e.js(`document.getElementById("runpanel").textContent`, &panel)
	log, _ := os.ReadFile(filepath.Join(filepath.Dir(cfg), "output", "p1", "run_log.txt"))
	return panel + "\n" + string(log)
}

// act75Model makes a model with New model…, adds one blank term product
// and one projection (p1) on Home, and returns the env and the new
// model's config folder. inforce: the product reads a two-policy in-force
// file (its layout's face and policy count mapped), else none.
func act75Model(t *testing.T, inforce bool) (*env, string) {
	t.Helper()
	parallel(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "Start", "config")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "projection.yaml"), []byte(emptyModel(t)), 0o644)
	native := &nativePicker{}
	e, srv := mf2aStart(t, dir, filepath.Join(cfg, "projection.yaml"), native, true)
	where := filepath.Join(dir, "models")
	os.MkdirAll(where, 0o755)
	e.open("/home")
	e.wait(modelBtn("Start"))
	e.modelMenuPick("New model…")
	e.fillModelDialog(native, "Blank", where)
	e.wait(`location.hash === "#/home" && ` + modelBtn("Blank") + ` && !!document.getElementById("home-first-product")`)
	// The rest in the page's own file browser, as newProduct expects.
	srv.SetPicker(nil)
	e.reload()
	model := filepath.Join(where, "Blank", "config")
	if inforce {
		os.MkdirAll(filepath.Join(model, "inforce"), 0o755)
		os.WriteFile(filepath.Join(model, "inforce", "t1.csv"), []byte("id,sex,issue_age,issue_date,face,policy_count\nP1,M,45,2020-03-15,100000,10\nP2,F,50,2019-07-01,250000,5\n"), 0o644)
		e.newProductWith("term", "t1", "", []string{"inforce"}, "t1.csv")
		layout := filepath.Join(model, "inforce", "t1_format.yaml")
		raw, _ := os.ReadFile(layout)
		os.WriteFile(layout, []byte(regexp.MustCompile(`(?m)^  # not used: .*$`).ReplaceAllString(string(raw), "  face:       {column: face}\n  policy_count: {column: policy_count}")), 0o644)
	} else {
		e.newProduct("term", "t1")
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-projection")`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p1")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p1"`)
	return e, model
}

// banners is the text of the page's banners.
func (e *env) banners() string {
	e.t.Helper()
	var b string
	e.js(`document.getElementById("banners").textContent`, &b)
	return b
}

// act75FixedRate opens p1's Assets, picks A fixed rate, types rate and
// saves; it answers whether the page saved.
func (e *env) act75FixedRate(rate string) bool {
	e.t.Helper()
	e.projectionSection("p1", "assets")
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input")`)
	e.typeIn("#field-nier input", rate)
	var saved bool
	e.js(saveClick, &saved)
	return saved
}

// ACT-75, step 1: on a blank model, A fixed rate of 0.1 saved: the
// statements file has no initial surplus and still loads (a blank initial
// surplus is 0); the page says nothing of it.
func TestACT75BlankInitialSurplusSaves(t *testing.T) {
	e, cfg := act75Model(t, false)
	saved := e.act75FixedRate("0.1")
	if b := e.banners(); !saved || strings.TrimSpace(b) != "" {
		t.Errorf("A fixed rate saved %v, banners %q", saved, b)
	}
	fin, _ := os.ReadFile(filepath.Join(cfg, "projections", "financials.yaml"))
	if !regexp.MustCompile(`(?m)^nier: 0\.1`).Match(fin) {
		t.Errorf("financials.yaml:\n%s", fin)
	}
	e.noErrors("A fixed rate on a blank model")
}

// ACT-75, step 2: Initial surplus typed as 0 on Statements is written as
// 0, read back as 0, and no banner from an earlier save stays on screen
// once the file loads.
func TestACT75ZeroInitialSurplusClears(t *testing.T) {
	e, cfg := act75Model(t, false)
	e.act75FixedRate("0.1")
	e.projGo("statements")
	e.wait(`!!document.querySelector("#field-initial_surplus input")`)
	e.typeIn("#field-initial_surplus input", "0")
	var saved bool
	e.js(saveClick, &saved)
	fin, _ := os.ReadFile(filepath.Join(cfg, "projections", "financials.yaml"))
	if !regexp.MustCompile(`(?m)^initial_surplus: 0\s*$`).Match(fin) {
		t.Errorf("Initial surplus 0 is not in the file:\n%s", fin)
	}
	if b := e.banners(); !saved || strings.TrimSpace(b) != "" {
		t.Errorf("Initial surplus 0 saved %v, banners %q", saved, b)
	}
	e.projectionSection("p1", "statements")
	var v string
	e.js(`document.querySelector("#field-initial_surplus input").value`, &v)
	if v != "0" {
		t.Errorf("Initial surplus reads back %q, want 0", v)
	}
	e.noErrors("Initial surplus 0")
}

// ACT-75, step 2's banner: a save's "does not load" banner about the
// statements file stays while the file does not load, moving between the
// projection's sections included; it goes when the user moves to another
// section once the file loads, and when the file next saves and loads.
func TestACT75SaveBannerClears(t *testing.T) {
	e, cfg := act75Model(t, false)
	if !e.act75FixedRate("0.1") {
		t.Fatalf("A fixed rate not saved: %s", e.banners())
	}
	fin := filepath.Join(cfg, "projections", "financials.yaml")
	good, _ := os.ReadFile(fin)
	bad := func() {
		os.WriteFile(fin, append(append([]byte{}, good...), "tax: {rate: 2}\n"...), 0o644)
	}
	const shown = `document.getElementById("banners").textContent.includes("does not load")`
	// The file does not load; a save says so.
	bad()
	e.open("/home") // the projection's page read afresh
	e.projectionSection("p1", "statements")
	e.typeIn("#field-company_name input", "Co A")
	e.js(saveClick, nil)
	e.wait(shown)
	// Moving while it still does not load: the banner stays.
	e.projGo("dates")
	e.projGo("statements")
	var still bool
	e.js(shown, &still)
	if !still {
		t.Errorf("the banner went while the file still does not load")
	}
	// The file mended on the disk, then another section: the banner goes.
	os.WriteFile(fin, good, 0o644)
	e.projGo("dates")
	e.wait(`!(` + shown + `)`)

	// Again, mended this time on the page and saved: the banner goes.
	bad()
	e.open("/home") // the projection's page read afresh
	e.projectionSection("p1", "statements")
	e.typeIn("#field-company_name input", "Co B")
	e.js(saveClick, nil)
	e.wait(shown)
	e.typeIn(`[id="field-tax.rate"] input`, "0.2")
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); !saved || strings.Contains(b, "does not load") {
		t.Errorf("mended and saved %v, banners %q", saved, b)
	}
	e.noErrors("the statements file's banner")
}

// ACT-75, the sweep: on a blank model whose one product reads an in-force
// file, each section of the projection page saved with one value changed
// and the rest blank. Every save says nothing more than Saved, and the
// projection runs after each. (The valuation date is the first value
// typed: a blank one stops the run, which this test does not change; so
// do the scenarios to run with no scenario set, and a portfolio when the
// model has none, below.)
func TestACT75SweepProjectionSections(t *testing.T) {
	e, cfg := act75Model(t, true)
	steps := []struct {
		name   string
		change func()
	}{
		{"Dates: the valuation date", func() {
			e.projectionSection("p1", "dates")
			e.typeIn("#field-valuation_date input", "2026-01-31")
		}},
		{"Liabilities: Runs, Custom…", func() {
			e.projectionSection("p1", "liabilities")
			e.pickRuns("custom")
		}},
		{"Assets: a fixed rate", func() {
			e.projectionSection("p1", "assets")
			e.clickSel(`[data-income="nier"]`)
			e.wait(`!!document.querySelector("#field-nier input")`)
			e.typeIn("#field-nier input", "0.04")
		}},
		{"Statements: the company name", func() {
			e.projectionSection("p1", "statements")
			e.typeIn("#field-company_name input", "Blank Co")
		}},
		{"Output: the output folder", func() {
			e.projectionSection("p1", "output")
			out := filepath.Join(filepath.Dir(cfg), "elsewhere")
			os.MkdirAll(out, 0o755)
			e.clickSel(`#field-out [data-browse]`)
			e.pickFolder(out)
			e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
		}},
	}
	for _, s := range steps {
		s.change()
		var saved bool
		e.js(saveClick, &saved)
		if b := e.banners(); !saved || strings.TrimSpace(b) != "" {
			t.Errorf("%s: saved %v, banners %q", s.name, saved, b)
		}
		if why := e.act75Run(cfg); why != "" {
			t.Errorf("%s: the projection did not run:\n%s", s.name, why)
		}
	}
	// Scenarios, the scenarios to run: saved and loads; with no scenario
	// set chosen the run stops ("no line in this run reads the interest
	// rate scenarios"), which this test does not change, so only the save
	// is checked, and the scenarios cleared again.
	e.projectionSection("p1", "scenarios")
	e.typeIn(`input[aria-label="Scenarios to run"]`, "1")
	var ran bool
	e.js(saveClick, &ran)
	if b := e.banners(); !ran || strings.TrimSpace(b) != "" {
		t.Errorf("Scenarios: saved %v, banners %q", ran, b)
	}
	e.typeIn(`input[aria-label="Scenarios to run"]`, "")
	e.js(saveClick, nil)
	// Assets, a portfolio: saved and loads; with no portfolio in the model
	// the run stops ("selects no portfolios"), an open question for the
	// owner (what statements earn on an empty pool), so only the save is
	// checked here.
	e.projectionSection("p1", "assets")
	e.clickSel(`[data-income="asset_portfolio"]`)
	e.wait(`!!document.querySelector('[id="field-opening_assets.scale_to"]')`)
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); !saved || strings.TrimSpace(b) != "" {
		t.Errorf("Assets, a portfolio: saved %v, banners %q", saved, b)
	}
	// Sensitivities: a blank model has none, so nothing there to change.
	e.projectionSection("p1", "sensitivities")
	var inputs int
	e.js(`document.querySelectorAll("#field-sensitivities_run input").length`, &inputs)
	if inputs != 0 {
		t.Errorf("Sensitivities offers %d inputs on a blank model", inputs)
	}
	e.noErrors("the sweep")
}

// ACT-75, zeros: every number on the projection page's sections that takes
// 0 (cash flow timing; the fixed rate; initial surplus, the income tax rate
// and the tax reserve) typed as 0 is written as 0, read back as 0 by the
// page, and the projection runs.
func TestACT75ZerosSavedAsTyped(t *testing.T) {
	e, cfg := act75Model(t, true)
	proj := filepath.Join(cfg, "projections")
	e.projectionSection("p1", "dates")
	e.typeIn("#field-valuation_date input", "2026-01-31")
	e.typeIn("#field-cash_flow_timing input", "0")
	e.projGo("assets")
	e.clickSel(`[data-income="nier"]`)
	e.wait(`!!document.querySelector("#field-nier input")`)
	e.typeIn("#field-nier input", "0")
	e.projGo("statements")
	e.wait(`!!document.querySelector("#field-initial_surplus input")`)
	zeros := []string{"initial_surplus", "tax.rate", "tax.tax_reserve_factor"}
	for _, k := range zeros {
		e.typeIn(`[id="field-`+k+`"] input`, "0")
	}
	var saved bool
	e.js(saveClick, &saved)
	if b := e.banners(); !saved || strings.TrimSpace(b) != "" {
		t.Fatalf("zeros saved %v, banners %q", saved, b)
	}
	fin, _ := os.ReadFile(filepath.Join(proj, "financials.yaml"))
	for _, re := range []string{`(?m)^nier: 0\s*$`, `(?m)^initial_surplus: 0\s*$`, `(?m)^\s+rate: 0\s*$`, `(?m)^\s+tax_reserve_factor: 0\s*$`} {
		if !regexp.MustCompile(re).Match(fin) {
			t.Errorf("financials.yaml has no %s:\n%s", re, fin)
		}
	}
	pf, _ := os.ReadFile(filepath.Join(proj, "p1.projection.yaml"))
	if !regexp.MustCompile(`(?m)^cash_flow_timing: 0\s*$`).Match(pf) {
		t.Errorf("p1.projection.yaml has no cash_flow_timing: 0:\n%s", pf)
	}
	// Read back by the page afresh.
	e.open("/home")
	read := func(sec, key string) string {
		e.projectionSection("p1", sec)
		var v string
		e.js(`document.querySelector('[id="field-`+key+`"] input').value`, &v)
		return v
	}
	for sec, keys := range map[string][]string{"dates": {"cash_flow_timing"}, "assets": {"nier"}, "statements": zeros} {
		for _, k := range keys {
			if v := read(sec, k); v != "0" {
				t.Errorf("%s reads back %q, want 0", k, v)
			}
		}
	}
	if why := e.act75Run(cfg); why != "" {
		t.Errorf("the projection did not run:\n%s", why)
	}
	e.noErrors("zeros")
}
