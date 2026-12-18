//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
	"github.com/goccy/go-yaml"
)

// CL4b: the table browser and the Tables view, on a blank model. From a
// product's mortality input the browser opens on Mortality in the Library
// (nothing in the folder or the model yet); a shipped table is chosen and
// used (copied into the model's tables/ folder, never a path typed), saved
// and run. From another product's mortality input the same table is found
// by search, "In this model". Tables, from the Liabilities menu: the table
// used by both products, both places under Used by, the foot saying a
// change applies to both; opened, a rate changed and saved, both products'
// projection is out of date on Home. A library table opened in the Tables
// view is read only, and Add to this model puts it on the disk. With
// VP_SHOTS set, both views are captured at 1400×1100 (cl4b_table_browser,
// cl4b_tables_view).
func TestCL4bTableBrowser(t *testing.T) {
	e, _, cfg := mf1aModel(t, emptyModel(t))
	model := filepath.Dir(cfg)
	os.MkdirAll(filepath.Join(cfg, "inforce"), 0o755)
	for i, n := range []string{"t1", "t2"} {
		os.WriteFile(filepath.Join(cfg, "inforce", n+".csv"), []byte("id,sex,issue_age,issue_date,face\nP1,M,45,2020-03-15,100000\nP2,F,50,2019-07-01,250000\n"), 0o644)
		dirs := []string{"inforce"}
		if i > 0 {
			dirs = nil // the picker opens where the last file was
		}
		e.newProductWith("term", n, "", dirs, n+".csv")
	}
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-projection")`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p1")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p1"`)

	const mort = `[id="field-mortality.table"]`
	const cso = "USA_Mortality/2017_cso_loaded_anb.csv"
	const csoName = "2017 CSO loaded, age nearest birthday"
	copied := filepath.Join(model, "tables", filepath.FromSlash(cso))

	// t1: the browser opens on Mortality in the Library.
	e.open("/product/t1/mortality")
	e.openMenu(mort)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-place].on") && !!document.querySelector(".kbrowser [data-col=group] .on")`)
	var open struct{ Place, Group, For, First, Pick string }
	e.js(`({ Place: document.querySelector(".kbrowser [data-place].on").dataset.place, Group: document.querySelector(".kbrowser [data-col=group] .on").dataset.group,
		For: document.querySelector("[data-browser-for]").textContent, First: (document.querySelector(".kbrowser [data-col=group] > *") || {}).textContent || "",
		Pick: (document.querySelector("[data-browser-pick]") || {}).textContent || "" })`, &open)
	if open.Place != "library" || open.Group != "kind:mortality/for:life" || open.First != "Mortality" || open.For != "t1 › Mortality table" {
		t.Errorf("the browser opened on %+v", open)
	}
	e.browserShow("library", cso)
	var det struct{ Name, Where, Tagged, Used, Note string }
	readDet := func() {
		e.js(`({ Name: document.querySelector("[data-browser-name]").textContent, Where: document.querySelector("[data-browser-where]").textContent,
			Tagged: document.querySelector("[data-browser-tagged]").textContent, Used: document.querySelector("[data-browser-used]").textContent,
			Note: document.querySelector("[data-browser-note]").textContent })`, &det)
	}
	readDet()
	if det.Name != csoName || det.Tagged != "Mortality, life" || det.Used != "Nothing in this model yet" || det.Note != "Using it puts a copy in this model's tables folder." {
		t.Errorf("the library table's details %+v", det)
	}
	e.vpShot("cl4b_table_browser")
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]") && (document.querySelector('` + mort + ` input') || {}).title?.endsWith("2017_cso_loaded_anb.csv")`)
	if _, err := os.Stat(copied); err != nil {
		t.Fatalf("using the library table made no copy in the model: %v", err)
	}
	e.save()
	t1File := assumptionsOf(t, cfg, "t1")
	if raw, _ := os.ReadFile(t1File); !strings.Contains(string(raw), "2017_cso_loaded_anb.csv") || strings.Contains(string(raw), model) {
		t.Errorf("t1's assumptions after the save (a link relative to the file):\n%s", raw)
	}

	// t2: found by search, "In this model".
	e.open("/product/t2/mortality")
	e.openMenu(mort)
	e.clickSel(".kmenu button[data-value=drawer]")
	e.wait(`!!document.querySelector(".kbrowser [data-browser-search]")`)
	e.typeIn(".kbrowser [data-browser-search]", "2017 cso loaded, age nearest")
	e.wait(`!document.querySelector(".kbrowser [data-col=results]").hidden && document.querySelectorAll(".kbrowser [data-col=results] button").length > 0`)
	var hits []string
	e.js(`[...document.querySelectorAll(".kbrowser [data-col=results] button")].map((b) => b.textContent)`, &hits)
	if strings.Join(hits, "|") != csoName+"This model › Mortality › LifeMortality|"+csoName+"Library › Mortality › LifeIn this model" {
		t.Errorf("the search %q", hits)
	}
	e.clickSel(`.kbrowser [data-col=results] button[data-place-of=library]`)
	e.wait(`!!document.querySelector(".kbrowser [data-browser-use]:not(:disabled)")`)
	e.clickSel(".kbrowser [data-browser-use]")
	e.wait(`!document.querySelector(".kbrowser[data-browser=sheet]") && (document.querySelector('` + mort + ` input') || {}).title?.endsWith("2017_cso_loaded_anb.csv")`)
	e.save()
	if raw, _ := os.ReadFile(assumptionsOf(t, cfg, "t2")); !strings.Contains(string(raw), "2017_cso_loaded_anb.csv") {
		t.Errorf("t2's assumptions after the save:\n%s", raw)
	}

	// Run.
	// (A policy's issue date needs the projection's valuation date: p1's
	// own, in its own file, set here.)
	pf := filepath.Join(cfg, "projections", "p1.projection.yaml")
	text, _ := os.ReadFile(pf)
	os.WriteFile(pf, append(bytes.TrimRight(text, "\n"), []byte("\nvaluation_date: 2026-01-31\nhorizon_years: 5\n")...), 0o644)
	e.open("/projection/p1")
	e.pressRun()

	// Tables, from the Liabilities menu.
	e.open("/home")
	e.clickSel("#menubtn-liabilities")
	e.wait(`!!document.querySelector("[data-item='liabilities/tables']")`)
	e.clickSel("[data-item='liabilities/tables']")
	e.wait(`location.hash === "#/liabilities/tables" && !!document.querySelector(".kbrowser[data-browser=view] [data-col=table] button")`)
	var view struct{ Where, Counts, On string }
	e.js(`({ Where: [...document.querySelectorAll(".kbrowser [data-place]")].map((b) => b.dataset.place).join("|"), Counts: document.querySelector("[data-browser-counts]").textContent,
		On: document.querySelector(".kbrowser [data-place].on").dataset.place })`, &view)
	if view.Where != "model|library" || view.On != "model" || !strings.HasPrefix(view.Counts, "1 table in this model, ") {
		t.Errorf("the Tables view %+v", view)
	}
	e.browserShow("model", "/tables/"+cso)
	readDet()
	if det.Name != csoName || det.Used != "t1 › Mortality tablet2 › Mortality table" || det.Note != "A change here applies to both places that use this table." {
		t.Errorf("the shared table's details %+v", det)
	}
	var links []string
	e.js(`[...document.querySelectorAll("[data-browser-used] a")].map((a) => a.getAttribute("href"))`, &links)
	if len(links) != 2 || !strings.HasPrefix(links[0], "#/product/t1") || !strings.HasPrefix(links[1], "#/product/t2") {
		t.Errorf("the Used by links %q", links)
	}
	e.vpShot("cl4b_tables_view")
	before, _ := os.ReadFile(copied)
	e.clickSel(".kbrowser [data-browser-open]")
	e.wait(`location.hash.startsWith("#/product/t1/mortality/table:mortality.table?file=") && !!document.querySelector("[data-table-page-of] input[data-row='0'][data-col='0']")`)
	var usedLine string
	e.wait(`document.querySelectorAll("[data-used-by] a").length === 2`)
	e.js(`document.querySelector("[data-used-by]").textContent`, &usedLine)
	if usedLine != "Used by t1 › Mortality table, t2 › Mortality table" {
		t.Errorf("the table page's Used by line %q", usedLine)
	}
	e.typeIn("[data-table-page-of] input[data-row='0'][data-col='0']", "0.5")
	e.save()
	if after, _ := os.ReadFile(copied); bytes.Equal(before, after) {
		t.Fatal("the table page's save left the model's copy as it was")
	}
	e.open("/home")
	e.wait(`document.querySelector("article[data-projection='p1'] .hfresh").dataset.state === "out_of_date"`)
	var status string
	e.js(`document.querySelector("article[data-projection='p1'] .hstatus").textContent`, &status)
	if !strings.Contains(status, "2017_cso_loaded_anb.csv") || !strings.Contains(status, "2 of 2 lines") {
		t.Errorf("Home after the shared table changed: %q", status)
	}

	// A library table in the Tables view: read only; Add to this model.
	e.open("/liabilities/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-place=library]")`)
	const vbt = "USA_Mortality/2015_vbt_anb.csv"
	e.browserShow("library", vbt)
	var lib struct {
		Open, Use bool
		Add, Note string
	}
	e.js(`({ Open: !!document.querySelector("[data-browser-open]"), Use: !!document.querySelector("[data-browser-use]"),
		Add: (document.querySelector("[data-browser-add]") || {}).textContent || "", Note: document.querySelector("[data-browser-note]").textContent })`, &lib)
	if lib.Open || lib.Use || lib.Add != "Add to this model" || lib.Note == "" {
		t.Errorf("a library table in the Tables view %+v", lib)
	}
	added := filepath.Join(model, "tables", filepath.FromSlash(vbt))
	e.clickSel("[data-browser-add]")
	e.wait(`(document.querySelector("[data-browser-note]") || {}).textContent === "Copied 2015 VBT, age nearest birthday into this model's tables folder."`)
	if _, err := os.Stat(added); err != nil {
		t.Errorf("Add to this model: %v", err)
	}
	e.wait(`(document.querySelector(".kbrowser [data-col=table] button.sel [data-small]") || {}).textContent === "In this model"`)
	e.noErrors("the table browser")
}

// CL4b items 6 and 7: a model with no tables says so in This model's Table
// column; a file the model names that is not on the disk is listed with
// "File not found", under its tags (XL1b, D14: a missing file has none, so
// Other); with no model open, no menu offers Tables.
func TestCL4bTablesViewQuiet(t *testing.T) {
	e, _, cfg := mf1aModel(t, emptyModel(t))
	e.open("/liabilities/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-browser-empty]")`)
	var empty string
	e.js(`document.querySelector(".kbrowser [data-browser-empty]").textContent`, &empty)
	if empty != "This model has no tables yet." {
		t.Errorf("no tables: %q", empty)
	}
	e.newProduct("term", "t1")
	file := assumptionsOf(t, cfg, "t1")
	os.WriteFile(file, []byte("mortality:\n  table: gone.csv\n"), 0o644)
	e.open("/liabilities/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-col=table] button")`)
	var row struct{ Group, Small string }
	e.js(`({ Group: document.querySelector(".kbrowser [data-col=group] .on").dataset.group, Small: document.querySelector(".kbrowser [data-col=table] button [data-small]").textContent })`, &row)
	if row.Group != "kind:other" || row.Small != "File not found" {
		t.Errorf("a missing file: %+v", row)
	}
	var amber bool
	e.js(`!!document.querySelector(".kbrowser .warn, .kbrowser .bad, .kbrowser .err")`, &amber)
	if amber {
		t.Error("a missing file is marked")
	}
	e.noErrors("the quiet Tables view")
}

// assumptionsOf is the assumptions file of the model's product line (its
// projection file's lines_of_business), absolute.
func assumptionsOf(t *testing.T, cfg, line string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(cfg, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Lines []struct{ Name, Assumptions string } `yaml:"lines_of_business"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, x := range doc.Lines {
		if x.Name == line {
			return filepath.Join(cfg, x.Assumptions)
		}
	}
	t.Fatalf("no line %s", line)
	return ""
}

// CL4b review 1: on the starter, the Tables view lists the valuation's and
// the reserve basis's tables with their places. The NAIC current spreads
// (a shared table updated each quarter): its one place, the US
// statutory valuation's Reinvestment row (the asset rules' spreads key is
// written with it), opened from the Tables view on its table page. A reserve basis's table: its place, and the foot says truly
// that no page opens it (never that nothing names it). With VP_SHOTS set,
// This model by tag is captured at 1400×1100 (xl1b_starter_tables_by_tag).
func TestCL4bTablesViewValuationTables(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "examples", "starter", "model")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	dirs := userDirs{config: filepath.Join(dir, "prefs"), home: dir}
	e := startServer(t, bin, filepath.Join(dir, "nothing"), dirs, nil, func(s *gui.Server) { s.OpenModel(filepath.Join(model, "config", "projection.yaml")) })
	e.open("/assets/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-col=table] button")`)
	e.vpShot("xl1b_starter_tables_by_tag") // XL1b: This model by tag, on the starter
	e.browserShow("model", "/naic/current_spreads.csv")
	var det struct{ Used, Note string }
	read := func() {
		e.js(`({ Used: [...document.querySelectorAll("[data-browser-used] [data-use]")].map((x) => x.textContent).join("|"), Note: document.querySelector("[data-browser-note]").textContent })`, &det)
	}
	read()
	// One place: the asset rules' spreads key is written with the
	// Reinvestment row, so it is that row, and no "both places".
	if det.Used != "US statutory › Current spreads, NAIC Tables F and G" || strings.Contains(det.Note, "both places") {
		t.Errorf("the NAIC current spreads %+v", det)
	}
	e.clickSel(".kbrowser [data-browser-open]")
	e.wait(`location.hash.startsWith("#/doc/asset_overlay/") && location.hash.includes("/table:replace.") && !!document.querySelector("[data-table-page-of] [data-table-name]")`)
	var name string
	e.js(`document.querySelector("[data-table-name]").textContent`, &name)
	if name != "current_spreads.csv" {
		t.Errorf("the table page opened on %q", name)
	}
	e.open("/assets/tables")
	e.wait(`!!document.querySelector(".kbrowser[data-browser=view] [data-col=table] button")`)
	e.browserShow("model", "/reserves/table_a_valuation_rates.csv")
	read()
	var open bool
	e.js(`document.querySelector("[data-browser-open]").disabled`, &open)
	if !strings.HasPrefix(det.Used, "us_preneed › Legacy US statutory settings|us_wl › Legacy US statutory settings|us_fda › Legacy US statutory settings") || strings.Contains(det.Used, "legacy_basis.yaml") || det.Note != "A change here applies to all three places that use this table. None of the places that use it has a page that opens this table, so it is changed in its file." || !open {
		t.Errorf("a reserve basis's table %+v (open disabled %v)", det, open)
	}
	e.noErrors("the starter's Tables view")
}
