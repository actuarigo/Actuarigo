//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// walkStart is the close walk (CL_walk.md A, TestCLWalk) as far as its
// first close run: the server and its page, the model's folder, and what
// the steps read on the way (the run line in the run panel and on Outputs,
// the first close's total).
type walkStart struct {
	e                         *env
	srv                       *gui.Server
	native                    *nativePicker
	bin, dir                  string
	dirs                      userDirs
	model                     string
	panelLine, outLine, first string
}

// walkToFirstClose makes the walk from no model (CL_walk.md A1 to A8):
// the start screen, New model "Walk"; a term product whose mortality is a
// shipped table from the library; a projection p1 with its own valuation
// date, run; a Bermuda EBS valuation, its first valuation date typed; its
// inputs on its own pages; its first close run from Results, nothing left
// out. The model has no valuation date of its own.
func walkToFirstClose(t *testing.T) walkStart {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	native := &nativePicker{}
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	var srv *gui.Server
	e := startServerWithTimeout(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) {
		srv = s
		s.OpenAtStart("", "", nil)
		s.SetPicker(native)
	}, valuationSweepBrowserLifetime)
	where := filepath.Join(dir, "models")
	os.MkdirAll(where, 0o755)
	model := filepath.Join(where, "Walk")
	cfg := filepath.Join(model, "config")

	// 1. No model: the start screen. New model….
	e.open("/home")
	e.wait(`!!document.getElementById("home-start") && ` + modelBtn(""))
	e.clickSel(`[data-col="start"] [data-start="new-model"]`)
	e.fillModelDialog(native, "Walk", where)
	e.wait(`location.hash === "#/home" && ` + modelBtn("Walk") + ` && document.title === "Walk — Actuarigo" && !!document.getElementById("home-first-product")`)
	// The rest in a browser tab (the page's own file browser) until Save
	// model as.
	srv.SetPicker(nil)
	e.reload()

	// 2. A term product on an in-force file. (New product matches the
	// identity fields; the in-force pages are the golden path's, so the
	// layout's two other fields are written here.)
	os.MkdirAll(filepath.Join(cfg, "inforce"), 0o755)
	os.WriteFile(filepath.Join(cfg, "inforce", "t1.csv"), []byte("id,sex,issue_age,issue_date,face,policy_count\nP1,M,45,2020-03-15,100000,10\nP2,F,50,2019-07-01,250000,5\n"), 0o644)
	e.newProductWith("term", "t1", "", []string{"inforce"}, "t1.csv")
	layout := filepath.Join(cfg, "inforce", "t1_format.yaml")
	raw, _ := os.ReadFile(layout)
	os.WriteFile(layout, []byte(regexp.MustCompile(`(?m)^  # not used: .*$`).ReplaceAllString(string(raw), "  face:       {column: face}\n  policy_count: {column: policy_count}")), 0o644)

	// 3. Its mortality: a shipped table, from the library, through the
	// table browser (opening on Mortality in the Library).
	const mort = `[id="field-mortality.table"]`
	e.open("/product/t1/mortality")
	e.openMenu(mort)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`document.querySelector(".kbrowser [data-place].on")?.dataset.place === "library" && document.querySelector(".kbrowser [data-col=group] .on")?.dataset.group.startsWith("kind:mortality")`)
	e.browserShow("library", "USA_Mortality/2017_cso_loaded_anb.csv")
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]") && (document.querySelector('` + mort + ` input') || {}).title?.endsWith("2017_cso_loaded_anb.csv")`)
	e.save()
	if _, err := os.Stat(filepath.Join(model, "tables", "USA_Mortality", "2017_cso_loaded_anb.csv")); err != nil {
		t.Fatalf("the library table was not copied into the model: %v", err)
	}

	// 4. A projection, its date and horizon typed, run.
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-projection")`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p1")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p1" && !!document.getElementById("proj-readback")`)
	e.projGo("dates")
	e.typeIn("#field-valuation_date input", "2026-01-31")
	e.typeIn("#field-horizon_years input", "5")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("the projection's date did not save")
	}
	e.open("/projection/p1")
	e.pressRun()
	var panelLine string
	e.js(`document.getElementById("runpanel-ran-with")?.textContent || ""`, &panelLine)
	e.clickSel("#runpanel-results")
	e.wait(`location.hash.startsWith("#/outputs/run/") && !!document.getElementById("outputs-ran-with")`)
	var outLine string
	e.js(`document.getElementById("outputs-ran-with").textContent`, &outLine)

	// 5. A valuation: New valuation on Home (its first valuation date
	// typed: the date typed on the projection page is p1's own, not the
	// model's).
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash === "#/valuation/Bermuda_EBS/covered" && !!document.querySelector("#valuation-page")`)

	// 6. Its inputs, on its own pages: the block's method, the entity's
	// Modified ECR, the three curves.
	e.open("/valuation/Bermuda_EBS/liabilities")
	e.wait(`!!document.querySelector('[data-table="setting:bel_method"] tr[data-row="general"]')`)
	e.pick(`[data-table="setting:bel_method"] tr[data-row="general"]`, "Standard")
	e.save()
	e.open("/valuation/Bermuda_EBS/capital")
	e.wait(`!!document.querySelector('input[aria-label="Modified ECR: company"]')`)
	e.typeIn(`input[aria-label="Modified ECR: company"]`, "1000")
	e.typeIn(`[data-row="setting:coc_rate"] input`, "0.06")
	e.save()
	for _, c := range []string{"sba_curve", "sa_curve", "rm_curve"} {
		e.walkCurve("Bermuda_EBS", c, [][2]string{{"1y", "0.03"}, {"5y", "0.035"}, {"10y", "0.04"}})
	}

	// 7. Its first close run from Results: nothing left out, Sign off….
	e.open("/valuation/Bermuda_EBS/results")
	e.wait(`!!document.getElementById("valuation-run") && ` + cells + `.join("/") === "2026-01-31|Not run|—"`)
	e.clickSel("#valuation-run")
	e.waitRun(`/^2026-01-31\|Ran 20.*, not signed off\|[0-9,.]+$/.test(` + cells + `.join("/"))`)
	e.afterRun(`!!document.getElementById("results-sign")`)
	e.wait(foot + ` === "results-new-close valuation-run results-sign|"`)
	var first string
	e.js(`document.querySelector('.kr-period[data-close="2026-01-31"] [data-close-total]').textContent`, &first)
	return walkStart{e: e, srv: srv, native: native, bin: bin, dir: dir, dirs: dirs, model: model, panelLine: panelLine, outLine: outLine, first: first}
}

// walkCurve gives valuation v's curve row (sba_curve, sa_curve, rm_curve)
// a new table of the rates by tenor for the current close, through
// Table… › New table… and the table page, saved.
func (e *env) walkCurve(v, row string, rates [][2]string) {
	e.t.Helper()
	e.open("/valuation/" + v + "/scenarios")
	e.wait(`!!document.querySelector('[data-row="setting:` + row + `"] input')`)
	e.openMenu(`[data-row="setting:` + row + `"]`)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-new]")`)
	e.clickSel(".kbrowser [data-browser-new]")
	e.wait(`location.hash === "#/valuation/` + v + `/scenarios/table:` + row + `?new=1" && !!document.querySelector("[data-table-page-of] [data-shape-rows]")`)
	e.typeIn("select[data-shape-rows]", "tenor")
	for range rates[1:] {
		e.clickSel("[data-row-add]")
	}
	for i, tr := range rates {
		n := string(rune('0' + i))
		e.typeIn("[data-table-page-of] input[data-index-cell][data-row='"+n+"']", tr[0])
		e.typeIn("[data-table-page-of] input[data-row='"+n+"'][data-col='0']", tr[1])
	}
	e.save()
	e.wait(`location.hash === "#/valuation/` + v + `/scenarios/table:` + row + `" && document.getElementById("unsaved").classList.contains("hidden")`)
}
