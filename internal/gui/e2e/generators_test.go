//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// genConfigs puts the generator test configs in the model's scenarios
// folder (next to the projection).
func (e *env) genConfigs() string {
	e.t.Helper()
	dir := filepath.Join(e.td, "scenarios")
	os.MkdirAll(dir, 0o755)
	for _, f := range []string{"airg.yaml", "ust20_history.csv", "ny7_shape.yaml", "ny7_shape.config.yaml"} {
		raw, err := os.ReadFile(filepath.Join(e.td, "generate", f))
		if err != nil {
			e.t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, f), raw, 0o644)
	}
	return dir
}

const generateClick = `document.getElementById("btn-generate").click(), true`

// A seven-scenario deterministic set (the NY7-shaped test definition):
// generate it with sba current and Use in sba names it in sba's own
// projection file, not the model, and opens sba's Settings Scenarios card,
// which reports 7 scenarios on the starting curve's tenors.
func TestGenerateDeterministicAndUse(t *testing.T) {
	e, _, _ := scenarioSetsEnv(t)
	dir := e.genConfigs()
	modelBefore, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	e.onSettings("sba")
	e.open("/economics/generators")
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if !strings.Contains(text, "ny7_shape.config.yaml") || !strings.Contains(text, "Custom deterministic set") {
		t.Fatalf("the list: %.400s", text)
	}
	e.open("/economics/generators/" + url.PathEscape(filepath.Join(dir, "ny7_shape.config.yaml")))
	e.wait(`/7 scenarios × 241 months/.test((document.getElementById("generate-plan") || {}).textContent || "")`)
	var secs string
	e.js(formSections, &secs)
	if strings.Contains(secs, "AIRG") || strings.Contains(secs, "Forward") || !strings.Contains(secs, "Deterministic set") {
		t.Errorf("sections %q: only the chosen generator's block shows", secs)
	}
	var ok bool
	e.js(generateClick, &ok)
	e.wait(`/Generated 7 scenarios/.test(document.getElementById("generate-status").textContent)`)
	e.js(`document.getElementById("generate-panel").scrollIntoView(), true`, &ok)
	e.wait(`document.getElementById("btn-use-set").textContent === "Use in sba"`)
	e.screenshot("generators-done")
	e.js(`document.getElementById("btn-use-set").click(), true`, &ok)
	e.wait(`location.hash.startsWith("#/projection?") && /7 scenarios on tenors 1y, 5y, 10y, 30y/.test((document.getElementById("field-scenarios.interest") || {}).textContent || "")`)
	e.js(`document.getElementById("field-scenarios.index").textContent`, &text)
	if !strings.Contains(text, "ny7_shape") || !strings.Contains(text, "7 scenarios of SP500") {
		t.Errorf("the index row: %.600s", text)
	}
	own, _ := os.ReadFile(filepath.Join(e.td, "projections", "sba.projection.yaml"))
	if !strings.Contains(string(own), "../scenarios/out/ny7_shape_interest.yaml") {
		t.Errorf("sba's own projection file:\n%s", own)
	}
	if after, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml")); string(after) != string(modelBefore) {
		t.Errorf("Use in sba changed the model:\n%s", after)
	}
	e.noErrors("deterministic")
}

// An AIRG config with 5 scenarios generates, reporting its progress and
// the files it wrote.
func TestGenerateAIRG(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	path := filepath.Join(dir, "airg.yaml")
	raw, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(raw), "months: 360", "months: 120", 1)), 0o644)
	e.open("/economics/generators/" + url.PathEscape(path))
	e.wait(`/5 scenarios × 121 months × 10 tenors/.test(document.getElementById("generate-plan").textContent) && /mean reversion point 3.75%/.test(document.getElementById("generate-plan").textContent)`)
	var mrp string
	e.js(`(document.getElementById("generate-mrp") || {}).textContent || ""`, &mrp)
	if mrp != "AIRG mean reversion point: 3.75%, from the 20-year Treasury history (ust20_history.csv) at December 2023, the December before the valuation date 2024-12-31." {
		t.Errorf("the MRP line: %q", mrp)
	}
	var warned bool
	e.js(`document.getElementById("generate-mrp").classList.contains("warn")`, &warned)
	if warned {
		t.Error("the standard case is shown as a warning")
	}
	var ok bool
	e.js(generateClick, &ok)
	e.wait(`/Generated 5 scenarios of 120 months/.test(document.getElementById("generate-status").textContent)`)
	var text string
	e.js(`document.getElementById("generate-status").textContent`, &text)
	if !strings.Contains(text, "airg_index.yaml") || !strings.Contains(text, "airg_stats.csv") {
		t.Errorf("status: %s", text)
	}
	if _, err := os.Stat(filepath.Join(dir, "out", "airg_interest.csv")); err != nil {
		t.Error(err)
	}
	e.noErrors("airg")
}

// A valuation date whose December before is past the history's end reads
// the history's latest December, and the page says so as a warning.
func TestGenerateAIRGMRPFallbackWarning(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	path := filepath.Join(dir, "airg.yaml")
	raw, _ := os.ReadFile(path)
	os.WriteFile(path, []byte(strings.Replace(string(raw), `valuation_date: "2024-12-31"`, `valuation_date: "2026-01-31"`, 1)), 0o644)
	e.open("/economics/generators/" + url.PathEscape(path))
	e.wait(`!!document.getElementById("generate-mrp")`)
	var mrp string
	var warned bool
	e.js(`document.getElementById("generate-mrp").textContent`, &mrp)
	e.js(`document.getElementById("generate-mrp").classList.contains("warn")`, &warned)
	want := "Warning: AIRG mean reversion point: the 20-year Treasury history (ust20_history.csv) ends at December 2024, but the standard date is December 2025 (the December before the valuation date 2026-01-31). Using December 2024 instead: 4.00%. Add the history through December 2025 to use the standard date."
	if mrp != want || !warned {
		t.Errorf("the MRP warning (warn class %v): %q", warned, mrp)
	}
	e.noErrors("airg fallback")
}

// A bad config shows the loader's errors in the banner.
func TestGenerateBadConfigBanner(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	path := filepath.Join(dir, "bad.yaml")
	os.WriteFile(path, []byte("generator: forward\nseed: 3\nmonths: 12\nvaluation_date: 2026-01-31\nstarting_curve: {values: {1y: 0.04}}\noutput: {interest: x.yaml}\n"), 0o644)
	e.open("/economics/generators/" + url.PathEscape(path))
	var ok bool
	e.js(generateClick, &ok)
	e.wait(`/seed is for generator airg, not forward/.test(document.getElementById("banners").textContent)`)
}

// New asks for a name and a generator and opens the new config with the
// defaults; the Scenario sets page links to the generators.
func TestNewGenerator(t *testing.T) {
	e := newEnv(t)
	e.open("/economics/sets")
	e.wait(`!!document.getElementById("generate-a-set")`)
	e.open("/economics/generators")
	var ok bool
	e.js(`[...document.querySelectorAll("#main button")].find((b) => /New generator/.test(b.textContent)).click(), true`, &ok)
	e.wait(`!!document.querySelector("dialog input[aria-label=Name]")`)
	e.js(`(() => { const i = document.querySelector("dialog input[aria-label=Name]"); i.value = "fwd_test"; [...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Create").click(); return true; })()`, &ok)
	e.wait(`/fwd_test\.yaml/.test(location.hash) && !!document.getElementById("generate-plan")`)
	raw, err := os.ReadFile(filepath.Join(e.td, "scenarios", "fwd_test.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// Its date is its own, pre-filled with today's, never the projection's
	// (PJ1a §5).
	if today := time.Now().UTC().Format("2006-01-02"); !strings.Contains(string(raw), today) || strings.Contains(string(raw), "2026-01-31") {
		t.Errorf("the new generator's date is not today's %s:\n%s", today, raw)
	}
	e.wait(`/1000 scenarios × 601 months × 10 tenors/.test(document.getElementById("generate-plan").textContent)`)
	e.noErrors("new generator")
}

// A GOES import (OT1e). With no file named the panel shows one plain line,
// no Generate button and no "Use in" button (US1a defect 2: it showed
// "0 scenarios × 1 months × 0 tenors ()" and a button that would empty the
// projection's interest file). With a file, the plan line shows the start
// date read from the file's name and, for the stochastic set, what is
// assumed of the layout; a typed valuation date overrides the name's.
func TestGenerateGOESPlanLine(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	raw, err := os.ReadFile(filepath.Join(e.td, "generate", "goes_stochastic_20261130.csv"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "goes_stochastic_20261130.csv"), raw, 0o644)
	path := filepath.Join(dir, "goes.yaml")
	planText := `(document.getElementById("generate-plan") || {}).textContent || ""`
	var text string
	var ok bool

	os.WriteFile(path, []byte("generator: goes_import\noutput: {interest: out/goes_interest.yaml}\n"), 0o644)
	e.open("/economics/generators/" + url.PathEscape(path))
	e.wait(`!!document.getElementById("generate-nothing")`)
	e.js(planText, &text)
	if text != "No GOES file is named, so nothing is imported or written." {
		t.Errorf("a blank file: the plan reads %q", text)
	}
	e.js(`(() => { const b = document.getElementById("btn-generate"); return !b || b.offsetParent === null; })() && !document.getElementById("btn-use-set") && document.getElementById("generate-status").textContent === ""`, &ok)
	if !ok {
		t.Error("a blank file: a Generate or Use in button, or a status, shows")
	}
	e.screenshot("generators-goes-nothing")
	if _, err := os.Stat(filepath.Join(dir, "out", "goes_interest.yaml")); err == nil {
		t.Error("a blank file wrote scenarios")
	}

	os.WriteFile(path, []byte("generator: goes_import\nfile: goes_stochastic_20261130.csv\noutput: {interest: out/goes_interest.yaml}\n"), 0o644)
	e.open("/economics/generators")
	e.open("/economics/generators/" + url.PathEscape(path))
	e.wait(`/3 scenarios × 4 months × 33 tenors/.test(` + planText + `)`)
	e.js(`(document.getElementById("generate-start") || {}).textContent || ""`, &text)
	if text != "The scenarios start on 30 Nov 2026, the date in the file's name." {
		t.Errorf("the start line: %q", text)
	}
	e.js(`(document.getElementById("generate-assumed") || {}).textContent || ""`, &text)
	if text != "The GOES exclusion-test file's layout is checked against a published sample; the stochastic file is assumed to have the same columns." {
		t.Errorf("the assumed line: %q", text)
	}
	e.js(generateClick, &ok)
	e.wait(`/Generated 3 scenarios of 3 months/.test(document.getElementById("generate-status").textContent) && !!document.getElementById("btn-use-set")`)
	e.screenshot("generators-goes-plan")

	os.WriteFile(path, []byte("generator: goes_import\nfile: goes_stochastic_20261130.csv\nvaluation_date: 2026-10-31\noutput: {interest: out/goes_interest.yaml}\n"), 0o644)
	e.open("/economics/generators")
	e.open("/economics/generators/" + url.PathEscape(path))
	e.wait(`(document.getElementById("generate-start") || {}).textContent === "The scenarios start on 31 Oct 2026, the start date typed."`)
	e.noErrors("goes")
}

// The page's one note (DC2p): an AIRG config's page says its scenario k is
// not the Academy's scenario k; a deterministic set's page, a GOES
// import's and a forward curve's do not.
func TestGeneratorNote(t *testing.T) {
	e := newEnv(t)
	dir := e.genConfigs()
	const want = "Scenario 5 generated here is not scenario 5 of the Academy's generator: the distribution is matched, the random numbers are not. Where the Academy's exact scenarios are needed, load its own scenario file as the projection's scenario set."
	noteText := `(() => { const n = document.getElementById("generator-note"); return n && !n.classList.contains("hidden") ? n.textContent : ""; })()`
	var text string

	e.open("/economics/generators/" + url.PathEscape(filepath.Join(dir, "airg.yaml")))
	e.wait(`/scenarios ×/.test((document.getElementById("generate-plan") || {}).textContent || "")`)
	e.js(noteText, &text)
	if text != want {
		t.Errorf("the AIRG's note: %q", text)
	}
	var notes int
	e.js(`document.querySelectorAll("#main #generator-note").length`, &notes)
	if notes != 1 {
		t.Errorf("%d notes on the page, want one", notes)
	}
	e.screenshot("generators-airg-note")

	others := map[string]string{
		"ny7_shape.config.yaml": "",
		"goes.yaml":             "generator: goes_import\noutput: {interest: out/goes_interest.yaml}\n",
		"fwd.yaml":              "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\nstarting_curve: {values: {1y: 0.04}}\nforward: {shifts: [0]}\noutput: {interest: out/fwd.yaml}\n",
	}
	for name, body := range others {
		if body != "" {
			os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644)
		}
		e.open("/economics/generators")
		e.open("/economics/generators/" + url.PathEscape(filepath.Join(dir, name)))
		e.wait(`((document.getElementById("generate-plan") || {}).textContent || "") !== ""`)
		e.js(noteText, &text)
		if text != "" {
			t.Errorf("%s shows the note: %q", name, text)
		}
	}
	e.noErrors("generator note")
}

// Enter both values through the browser, save, read the files through the
// loaders, then navigate away and reopen the pages.
func TestReadBackSeedAndBasisName(t *testing.T) {
	e := newEnv(t)
	genPath := filepath.Join(e.genConfigs(), "airg.yaml")
	const seed = "9007199254740993"
	genRoute := "/economics/generators/" + url.PathEscape(genPath)
	e.open(genRoute)
	e.typeIn("#main input[aria-label='Seed']", seed)
	e.save()
	if cfg, err := generate.Load(genPath); err != nil || cfg.Seed != 9007199254740993 {
		t.Fatalf("saved generator = %+v, error %v", cfg, err)
	}

	const basis = ".inf"
	const basisInput = "#main input[aria-label='Basis name']"
	e.open("/product/term")
	e.toSection("modeling")
	e.typeIn(basisInput, basis)
	e.save()
	var doc map[string]any
	if _, err := yamlx.Load(filepath.Join(e.td, "liability_assumptions_term.yaml"), &doc); err != nil || doc["basis_name"] != basis {
		t.Fatalf("saved basis name = %#v, error %v", doc["basis_name"], err)
	}

	e.open(genRoute)
	e.wait(`document.querySelector("#main input[aria-label='Seed']")?.value === "` + seed + `"`)
	e.open("/product/term")
	e.toSection("modeling")
	e.wait(`document.querySelector("#main input[aria-label='Basis name']")?.value === "` + basis + `"`)
	e.noErrors("exact read-back")
}
