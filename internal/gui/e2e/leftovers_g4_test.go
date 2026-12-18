//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// g4Starter is a copy of the starter model at the depth it ships at, its
// tables beside it, edit run on its config folder first; the server opens it.
func g4Starter(t *testing.T, edit func(cfg string)) (*env, string) {
	t.Helper()
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	cfg := filepath.Join(model, "config")
	if edit != nil {
		edit(cfg)
	}
	e := startServer(t, bin, cfg, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenModel(filepath.Join(cfg, "projection.yaml"))
	})
	return e, cfg
}

// g4Replace rewrites one line of a model file.
func g4Replace(t *testing.T, path, old, new string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), old) {
		t.Fatalf("%s: no %q (%v)", path, old, err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The projection's Check, with holdings that mature on or before the
// valuation date (12-10 #13): the reason in the app's words, a count and a
// few ids, no setting key or generated file name, and a link to the
// holdings files.
func TestG4CheckHoldingsWords(t *testing.T) {
	e, _ := g4Starter(t, func(cfg string) {
		p := filepath.Join(cfg, "projections", "all_blocks.projection.yaml")
		g4Replace(t, p, "valuation_date: 2025-12-31", "valuation_date: 2026-01-31")
		g4Replace(t, p, "horizon_years: 60", "horizon_years: 2")
	})
	e.open("/projection")
	e.wait(`[...document.querySelectorAll("main button")].some((b) => b.textContent === "Check")`)
	e.js(`[...document.querySelectorAll("main button")].find((b) => b.textContent === "Check").click(), true`, nil)
	e.afterRun(`!!document.getElementById("check-errors") || !!document.getElementById("check-ok")`)
	var got struct{ Text, Href string }
	e.js(`({Text: document.getElementById("check-errors").innerText, Href: document.querySelector("#check-errors [data-check-link]")?.getAttribute("href") || ""})`, &got)
	if !regexp.MustCompile(`\d+ holdings? matures? on or before the valuation date \(m2_0028`).MatchString(got.Text) || got.Href != "#/assets/holdings" {
		t.Errorf("Check's words: %+v", got)
	}
	for _, bad := range []string{"structure:", "projection.yaml", "do not load:"} {
		if strings.Contains(got.Text, bad) {
			t.Errorf("Check says %q: %q", bad, got.Text)
		}
	}
	e.noErrors("Check")
}

// Bermuda EBS on a one-year horizon: the run panel's compact line says the
// step in words, never a node's key (12-01 N09); This run's final-year
// outflow is formatted as the page's other amounts (12-09 #15); signed
// off, New close's Create close is refused in the dialog, in words, not in
// red and not behind it (12-09 #4).
func TestG4EBSRunAndNewClose(t *testing.T) {
	e, _ := g4Starter(t, func(cfg string) {
		g4Replace(t, filepath.Join(cfg, "bermuda", "valuation.yaml"), "horizon_years: 45", "horizon_years: 1")
	})
	e.open("/valuation/bermuda_ebs/results")
	e.wait(`!!document.getElementById("valuation-run")`)
	// Every compact line the panel shows, kept as it changes.
	e.js(`(() => { window.__steps = new Set(); new MutationObserver(() => { const x = document.querySelector("#runpanel .rpprogress"); if (x) window.__steps.add(x.textContent); }).observe(document.getElementById("runpanel"), {subtree: true, childList: true, characterData: true}); return true; })()`, nil)
	e.clickSel("#valuation-run")
	e.waitRun(`true`)
	e.afterRun(`!!document.getElementById("results-sign")`)
	var steps []string
	e.js(`[...window.__steps]`, &steps)
	worded := false
	for _, s := range steps {
		if strings.Contains(s, "start ") || strings.Contains(s, "=") || strings.Contains(s, "lcf/") || strings.Contains(s, "ebs/") {
			t.Errorf("the panel shows a key: %q", s)
		}
		worded = worded || strings.Contains(s, "steps done")
	}
	if !worded {
		t.Errorf("the panel never said a step: %q", steps)
	}
	var page string
	e.js(`document.getElementById("main").innerText`, &page)
	out := regexp.MustCompile(`accounts for [^\n]* in net cash outflow \([^)]*\)`).FindAllString(page, -1)
	if len(out) == 0 {
		t.Errorf("no outflow line on Results:\n%s", page)
	}
	for _, l := range out {
		if !regexp.MustCompile(`^accounts for \d{1,3}(,\d{3})* in net cash outflow \(\d+\.\d% of the projected total\)$`).MatchString(l) {
			t.Errorf("an outflow line not formatted: %q", l)
		}
	}
	e.clickSel("#results-sign")
	e.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	e.clickSel("dialog[open] .dfoot button.primary")
	e.wait(`!document.querySelector("dialog[open]") && !!document.getElementById("results-new-close")`)
	e.clickSel("#results-new-close")
	e.wait(`!!document.querySelector("dialog[open] [data-close-input]")`)
	e.click("dialog[open] .dfoot", "Create close")
	e.afterRun(`!!document.querySelector("dialog[open] [data-close-problem]")?.textContent`)
	var got struct {
		Problem, Banners string
		Red              bool
	}
	e.js(`(() => { const p = document.querySelector("dialog[open] [data-close-problem]"); return {Problem: p.textContent, Banners: document.getElementById("banners").textContent, Red: p.matches(".errtext, .bad, [data-file-error]")}; })()`, &got)
	if !strings.Contains(got.Problem, "holdings mature on or before the valuation date") || strings.Contains(got.Problem, "structure:") || strings.Contains(got.Problem, ".yaml") || got.Red || got.Banners != "" {
		t.Errorf("New close's refusal: %+v", got)
	}
}

// A word typed in US statutory › Methodology's Projection horizon is said
// at that row, not under the group's first row (12-09 #23).
func TestG4NumberErrorAtItsRow(t *testing.T) {
	e, _ := g4Starter(t, nil)
	e.open("/valuation/us_stat/methodology")
	row := `[...document.querySelectorAll("main .row")].find((r) => r.querySelector(":scope > .lbl span")?.textContent === "Projection horizon")`
	e.wait(`!!` + row + `?.querySelector("input")`)
	e.js(`(() => { const i = `+row+`.querySelector("input"); i.value = "word"; i.dispatchEvent(new Event("input")); i.dispatchEvent(new Event("change")); i.dispatchEvent(new Event("blur")); return true; })()`, nil)
	e.wait(`!!document.querySelector("[data-num-err]")`)
	var at []string
	e.js(`[...document.querySelectorAll("[data-num-err]")].map((m) => m.closest(".row, .field").querySelector(":scope > .lbl span").textContent)`, &at)
	if len(at) != 1 || at[0] != "Projection horizon" {
		t.Errorf("the number's note is under %q", at)
	}
}

// The spread table's Used by on Bermuda EBS opens Reinvestment at Current
// spreads (12-01 B13).
func TestG4UsedByOpensTheRow(t *testing.T) {
	e, _ := g4Starter(t, nil)
	e.open("/valuation/bermuda_ebs/reinvestment/table:replace.spreads.table")
	link := `[...document.querySelectorAll("main a")].find((a) => a.textContent === "Bermuda EBS › Current spreads")`
	e.wait(`!!` + link)
	var href string
	e.js(link+`.getAttribute("href")`, &href)
	if href != "#/valuation/bermuda_ebs/reinvestment?field=rules%3Areplace.spreads.table" {
		t.Errorf("Used by's link: %q", href)
	}
	e.js(link+`.click(), true`, nil)
	e.wait(`document.activeElement?.closest("[data-row]")?.dataset.row === "rules:replace.spreads.table"`)
}

// Tables: Add CSV files… then Export to Excel…, then Add CSV files… again:
// only the latest result's notice shows (12-01 N15).
func TestG4TablesOneNotice(t *testing.T) {
	e, cfg := g4Starter(t, nil)
	csv := filepath.Join(filepath.Dir(cfg), "..", "g4_budget.csv")
	if err := os.WriteFile(csv, []byte("year,amount\n1,100\n2,110\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/liabilities/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-browser-add-csv]")`)
	e.js(`(async () => { const {api} = await import('/api.js'); api.reveal = () => Promise.resolve("ok"); return true; })()`, nil)
	shown := `({Added: !document.querySelector("[data-browser-added]").hidden, Exported: !document.querySelector("[data-browser-exported]").hidden})`
	type notes struct{ Added, Exported bool }
	var n notes
	e.clickSel(".kbrowser [data-browser-add-csv]")
	e.pickPath(csv)
	e.wait(`!document.querySelector("[data-browser-added]").hidden`)
	e.clickSel(".kbrowser [data-browser-export]")
	e.wait(`!!document.querySelector("dialog [data-pick-name]")`)
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!document.querySelector("dialog") && !document.querySelector("[data-browser-exported]").hidden`)
	e.js(shown, &n)
	if n != (notes{Exported: true}) {
		t.Errorf("after Export: %+v", n)
	}
	os.WriteFile(filepath.Join(filepath.Dir(csv), "g4_other.csv"), []byte("year,amount\n1,5\n"), 0o644)
	e.clickSel(".kbrowser [data-browser-add-csv]")
	e.pickPath(filepath.Join(filepath.Dir(csv), "g4_other.csv"))
	e.wait(`document.querySelector("[data-browser-added]").textContent.includes("g4_other")`)
	e.js(shown, &n)
	if n != (notes{Added: true}) {
		t.Errorf("after Add again: %+v", n)
	}
}

// A base file's own page (#/doc/liability/…): its crumb is the document's
// label and its choices the app's words (12-09 #13).
func TestG4BaseFileWords(t *testing.T) {
	e, cfg := g4Starter(t, nil)
	e.open("/doc/liability/" + enc(filepath.Join(cfg, "assumptions", "preneed_base.yaml")))
	e.wait(`!!document.querySelector("#field-mortality\\.toward\\.margins")`)
	var got struct{ Crumbs, Margins, Credibility string }
	e.js(`({Crumbs: document.getElementById("crumbs")?.innerText || "", Margins: document.querySelector("#field-mortality\\.toward\\.margins").innerText, Credibility: document.querySelector("#field-mortality\\.toward\\.credibility_method").innerText})`, &got)
	if strings.Contains(got.Crumbs, "liability") || !strings.Contains(got.Crumbs, "Liability assumptions") {
		t.Errorf("crumbs: %q", got.Crumbs)
	}
	if !strings.Contains(got.Margins, "VM-20 margins") || strings.Contains(got.Margins, "vm20") || !strings.Contains(got.Credibility, "Limited Fluctuation") || strings.Contains(got.Credibility, "buhlmann") {
		t.Errorf("choices: %+v", got)
	}
}

// New model with an overlong name: a short plain toast, the dialog stays,
// no folder made (12-09 #10).
func TestG4NewModelNameTooLong(t *testing.T) {
	e, cfg := g4Starter(t, nil)
	e.open("/home")
	e.modelMenuPick("New model…")
	e.wait(`!!document.querySelector("dialog #model-dialog")`)
	e.typeIn("#model-name", "m"+strings.Repeat("x", 300))
	e.click("dialog .dfoot", "Create")
	e.wait(`!!document.querySelector(".toast")`)
	var toast string
	e.js(`[...document.querySelectorAll(".toast")].map((x) => x.textContent).join(" | ")`, &toast)
	if !strings.Contains(toast, "Too long: a name has at most 80 characters") || strings.Contains(toast, "xxxxxxxx") || strings.Contains(toast, "mkdir") {
		t.Errorf("the toast: %q", toast)
	}
	if des, _ := os.ReadDir(filepath.Dir(filepath.Dir(cfg))); len(des) != 1 {
		t.Errorf("a folder was made beside the model: %v", des)
	}
}
