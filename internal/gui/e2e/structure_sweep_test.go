//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/session"
	"github.com/chromedp/chromedp"
)

// ST4: one walk over every Structure page on three models.
//
//  1. the shipped preneed starter (testdata/examples_legacy/preneed, as the beta
//     ships it): one entity, no structure files, no reporting: key;
//  2. the EBS fixture (testdata/reporting/ebs): one entity, a standalone
//     deal block and a pooled block, a reporting: key and a setup;
//  3. the group model (testdata/structure/group): HoldCo, two entities,
//     a deal with its own assets, a portfolio split between two blocks by
//     a holdings column, new sales following their product, a product in
//     no entity, a reporting: key and a setup; and the same model copied
//     without its reporting: key, every page compared.
//
// With E2E_SHOTS set, the pages of model 3 (and Mapping on model 1) are
// screenshots at 1400×1100, named after the mockup's tabs.

// groupModelEnv is a server on the group model, with its reporting: key or
// copied without it.
func groupModelEnv(t *testing.T, key bool) *env {
	t.Helper()
	e := newModelEnv(t, filepath.Join("structure", "group", "run.yaml"), "", func(td string) {
		if key {
			return
		}
		p := filepath.Join(td, "structure", "group", "projection.yaml")
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out := strings.Replace(string(raw), "valuations: [{name: ebs, file: reporting/setup.yaml}]\n", "", 1)
		if out == string(raw) {
			t.Fatal("the group model has no reporting: key to take out")
		}
		os.WriteFile(p, []byte(out), 0o644)
	})
	sweepDetails(t, e)
	return e
}

// sweepDetails logs the page when a test fails.
func sweepDetails(t *testing.T, e *env) {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			var body string
			e.js(`(document.querySelector("#main")?.innerText || "") + "\nRuns read-back: " + (document.getElementById("scope-readback")?.textContent || "")`, &body)
			t.Logf("page %s\nbrowser errors: %v", body, e.errors)
		}
	})
}

// sweepViewport sets the tab to the screenshots' 1400×1100.
func (e *env) sweepViewport() {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1400, 1100)); err != nil {
		e.t.Fatal(err)
	}
}

// itemsOf are a model's products (its lines, new sales included) and
// portfolios, as its projection file lists them.
func itemsOf(t *testing.T, projectionFile string) (products, portfolios []string) {
	t.Helper()
	set, err := projection.LoadSettings(projectionFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range set.Lines {
		products = append(products, l.Name)
	}
	for _, p := range set.Portfolios {
		portfolios = append(portfolios, p.Name)
	}
	return products, portfolios
}

// engineWords are the words of the engine's files no Structure page shows.
var engineWords = regexp.MustCompile(`(?i)\b(fungibility|segments?|lines_of_business|assumed_by)\b|intragroup`)

// knownWords is what a page shows of them that is recorded (the open questions list,
// ST4: "segment" on Mapping's split-portfolio row and in its import note,
// and in the projection page's read-back of a selection holding a split
// portfolio): ST2a's and ST1b's specs give those sentences.
var knownWords = []string{"Split by the holdings' segment column", "split by its holdings' segment column", "is split by its segment column"}

// noEngineWords fails on an engine word in the visible text of the page,
// its rail, an open menu or dialog.
func (e *env) noEngineWords(where string) {
	e.t.Helper()
	var text string
	e.js(`[document.getElementById("main"), document.getElementById("rail"), ...document.querySelectorAll(".kmenu, .menupanel:not(.hidden), dialog[open]")].filter(Boolean).map(x => x.innerText).join("\n")`, &text)
	for _, k := range knownWords {
		text = strings.ReplaceAll(text, k, "")
	}
	if m := engineWords.FindAllString(text, -1); len(m) > 0 {
		e.t.Errorf("%s: engine words on the page: %q", where, m)
	}
}

// fileNamed are the rule's engine-key breaks that are a user's file shown
// by its name: the EBS fixture's scenario set is the file
// interest_scenarios.yaml, which the projection page names
// "interest_scenarios", the name of an engine key.
var fileNamed = []string{"an engine key: interest_scenarios: "}

// sweepRule is the UI02 rule and the engine words on the page open now,
// and no file note: every file of the three models loads, so the one red
// the rule allows is a defect here.
func (e *env) sweepRule(where string) {
	e.t.Helper()
	var notes []string
	e.js(`[...document.querySelectorAll("#main [data-file-error]")].map(x => x.textContent)`, &notes)
	if len(notes) > 0 {
		e.t.Errorf("%s: a file note on a model whose files load: %q", where, notes)
	}
	_, breaks := e.ruleBreaks(where)
	for _, b := range breaks {
		if !slices.ContainsFunc(fileNamed, func(f string) bool { return strings.Contains(b, f) }) {
			e.t.Errorf("%s", b)
		}
	}
	e.noEngineWords(where)
}

// pageShape is what a page shows: its visible text, its controls and its
// notes (compared with and without the reporting: key).
type pageShape struct {
	Text     string
	Controls []string
	Notes    int
}

func (e *env) pageShape() pageShape {
	var s pageShape
	e.js(`(() => { const m = document.getElementById("main"); return {
		Text: m.innerText,
		Controls: [...m.querySelectorAll("select, input, textarea, button, a[href]")].map(x => x.tagName + ":" + (x.getAttribute("aria-label") || x.getAttribute("href") || x.textContent.trim()) + (x.disabled ? ":disabled" : "")),
		Notes: m.querySelectorAll(".note, .banner, .zeronote").length,
	}; })()`, &s)
	return s
}

// sweepMenus: the Structure menu is between Assets and Economics with
// Mapping and Entities; no Reporting menu, with or without a valuation
// (VP3c); no Treaties page; the old routes land on Mapping.
func (e *env) sweepMenus(reporting bool) {
	e.t.Helper()
	e.open("/structure/mapping")
	e.wait(`!!document.querySelector('.menubar [data-menu="structure"]')`)
	var names []string
	var structure, reportingItems []string
	for _, m := range e.barMenus() {
		names = append(names, m[0])
		switch m[0] {
		case "structure":
			structure = m[1:]
		case "reporting":
			reportingItems = m[1:]
		}
	}
	at := slices.Index(names, "structure")
	if at < 1 || names[at-1] != "assets" || at+1 >= len(names) || names[at+1] != "economics" {
		e.t.Errorf("the bar: %v", names)
	}
	if !slices.Equal(structure, []string{"structure/mapping", "structure/entities"}) {
		e.t.Errorf("the Structure menu: %v", structure)
	}
	if slices.Contains(names, "reporting") {
		e.t.Errorf("a Reporting menu (valuation %v): %v", reporting, names)
	}
	for _, it := range reportingItems {
		if strings.Contains(it, "structure") {
			e.t.Errorf("Reporting has a Structure item: %v", reportingItems)
		}
	}
	for _, old := range []string{"/structure", "/reporting/structure"} {
		e.open(old)
		e.wait(`location.hash === "#/structure/mapping" && document.querySelector('#page-title')?.textContent === "Mapping"`)
	}
	e.open("/structure/treaties")
	e.wait(`document.querySelector('#main')?.textContent.includes('No such page.')`)
}

// mappingRow is a row of the Mapping table as drawn.
type mappingRow struct {
	Key, Href, Text, Group string
	ReadOnly               bool
}

// mappingRows are the table's rows (each with the group heading above it).
func (e *env) mappingRows() []mappingRow {
	var rows []mappingRow
	e.js(`(() => { let g = ""; const out = [];
		for (const r of document.querySelectorAll('[data-table="mapping"] tbody tr')) {
			if (r.dataset.groupRow !== undefined) { g = r.dataset.groupRow; continue; }
			if (!r.dataset.row) continue;
			out.push({ Key: r.dataset.row, ReadOnly: r.hasAttribute("data-read-only"), Href: r.querySelector("td.chev a")?.getAttribute("href") || "", Text: r.innerText, Group: g });
		}
		return out; })()`, &rows)
	return rows
}

// mappingGroups are the group headings drawn.
func (e *env) mappingGroups() []string {
	var gs []string
	e.js(`[...document.querySelectorAll('[data-table="mapping"] tbody tr[data-group-row]')].map(r => r.dataset.groupRow)`, &gs)
	return gs
}

// pickToolbar sets the Mapping toolbar's Group by or Show to value.
func (e *env) pickToolbar(label, value string) {
	e.t.Helper()
	e.act(`(() => { const x = document.querySelector('#mapping-toolbar select[aria-label=` + jsString(label) + `]'); if (!x) return false; x.value = ` + jsString(value) + `; x.dispatchEvent(new Event("change", { bubbles: true })); return true; })()`)
	e.wait(`document.querySelector('#mapping-toolbar select[aria-label=` + jsString(label) + `]')?.value === ` + jsString(value))
}

// sweepMapping walks Mapping: a row per product and portfolio, the read-only
// rows' links, Group by and Show, and an export imported back changing
// nothing. It returns the rows.
func (e *env) sweepMapping(products, portfolios []string, where string) []mappingRow {
	e.t.Helper()
	e.open("/structure/mapping")
	e.wait(`document.querySelectorAll('[data-table="mapping"] tbody tr[data-row]').length > 0 && !!document.getElementById("mapping-readback")`)
	rows := e.mappingRows()
	keys := map[string]bool{}
	for _, r := range rows {
		_, item, _ := strings.Cut(r.Key, ":")
		keys[item+"|"+map[bool]string{true: "portfolio", false: "product"}[strings.HasPrefix(r.Key, "portfolio:")]] = true
	}
	for _, p := range products {
		if !keys[p+"|product"] {
			e.t.Errorf("%s: no Mapping row for product %s: %+v", where, p, rows)
		}
	}
	for _, p := range portfolios {
		if !keys[p+"|portfolio"] {
			e.t.Errorf("%s: no Mapping row for portfolio %s: %+v", where, p, rows)
		}
	}
	if len(rows) != len(products)+len(portfolios) {
		e.t.Errorf("%s: %d rows for %d products and %d portfolios", where, len(rows), len(products), len(portfolios))
	}
	e.sweepRule("Mapping, " + where)

	// Group by and Show.
	total := len(rows)
	for _, c := range []struct {
		value string
		ok    func([]string) bool
	}{
		{"block", func(g []string) bool { return len(g) > 0 }},
		{"kind", func(g []string) bool {
			for _, x := range g {
				if !slices.Contains([]string{"Products", "New sales", "Portfolios"}, x) {
					return false
				}
			}
			return len(g) > 0
		}},
		{"none", func(g []string) bool { return len(g) == 0 }},
		{"entity", func(g []string) bool { return len(g) > 0 }},
	} {
		e.pickToolbar("Group by", c.value)
		if g, n := e.mappingGroups(), len(e.mappingRows()); !c.ok(g) || n != total {
			e.t.Errorf("%s: Group by %s: groups %v, %d rows of %d", where, c.value, g, n, total)
		}
	}
	for _, c := range []struct {
		value string
		keep  func(mappingRow) bool
	}{
		{"products", func(r mappingRow) bool { return !strings.HasPrefix(r.Key, "portfolio:") }},
		{"portfolios", func(r mappingRow) bool { return strings.HasPrefix(r.Key, "portfolio:") }},
		{"none", func(r mappingRow) bool { return r.Group == "In no entity" }},
		{"all", func(mappingRow) bool { return true }},
	} {
		e.pickToolbar("Show", c.value)
		var want []string
		for _, r := range rows {
			if c.keep(r) {
				want = append(want, r.Key)
			}
		}
		var got []string
		for _, r := range e.mappingRows() {
			got = append(got, r.Key)
		}
		if !slices.Equal(got, want) {
			e.t.Errorf("%s: Show %s: rows %v, want %v", where, c.value, got, want)
		}
	}

	// The read-only rows link to their source, and the source opens.
	for _, r := range rows {
		if !r.ReadOnly {
			continue
		}
		if r.Href != "#/liabilities/deals" && !strings.HasPrefix(r.Href, "#/doc/segments/") {
			e.t.Errorf("%s: read-only row %s links to %q", where, r.Key, r.Href)
			continue
		}
		e.open(strings.TrimPrefix(r.Href, "#"))
		e.wait(`!document.querySelector('#main')?.textContent.includes('No such page.') && /Deals|Segments/.test(document.querySelector('#main')?.innerText || "")`)
	}

	// Export, import the export back: nothing to save, the same export.
	e.open("/structure/mapping")
	e.wait(`!!document.querySelector("#mapping-import")`)
	var before string
	e.js(`(async()=>{const {api}=await import('./api.js');return api.structureMappingCSV()})()`, &before)
	if !strings.HasPrefix(before, "item,kind,entity,block,set_in\n") {
		e.t.Fatalf("%s: export:\n%s", where, before)
	}
	path := filepath.Join(filepath.Dir(e.td), "sweep_mapping.csv")
	os.WriteFile(path, []byte(before), 0o644)
	e.act(`(()=>{document.querySelector('#mapping-import').click();return true})()`)
	e.pickPath(path)
	e.wait(quiet + ` && !document.querySelector("dialog[open]")`)
	var dirty bool
	var note string
	e.js(`!document.querySelector('#unsaved').classList.contains('hidden')`, &dirty)
	e.js(`document.querySelector('#main .note')?.textContent || ""`, &note)
	var after string
	e.js(`(async()=>{const {api}=await import('./api.js');return api.structureMappingCSV()})()`, &after)
	if dirty || after != before {
		e.t.Errorf("%s: importing the export changed something (unsaved %v, note %q):\n%s\nwant\n%s", where, dirty, note, after, before)
	}
	if note != "" {
		e.t.Logf("%s: importing the export: %q", where, note)
	}
	e.sweepRule("Mapping after importing its export, " + where)
	return rows
}

// sweepEntities checks Entities: the group row, both tables, no Valuations
// column and no intragroup words.
func (e *env) sweepEntities(where string) entitiesShape {
	e.t.Helper()
	e.open("/structure/entities")
	e.wait(`!!document.querySelector('[data-table="entities"] [data-entity-name]') && !!document.querySelector('[data-table="blocks"]')`)
	s := e.entitiesShape()
	if s.Entities != "Entity|Jurisdiction|Year end|Currency|" || s.Blocks != "Block|Entity|Standalone|Reinvestment strategy|Products|Portfolios|" || !s.Group || s.Valuations {
		e.t.Errorf("%s: Entities: %+v", where, s)
	}
	e.sweepRule("Entities, " + where)
	return s
}

// blockView is what the block view shows.
type blockView struct {
	Title, Header          string
	Liabilities, Assets    []string
	LiabTotal, AssetTotal  string
	LiabHeading, AssetHead string
	Valuations             bool
}

// sweepBlock opens a block's view.
func (e *env) sweepBlock(name, where string) blockView {
	e.t.Helper()
	e.open("/structure/block/" + name)
	e.wait(`!!document.querySelector('#block-view') && !!document.querySelector('#block-change')`)
	var v blockView
	e.js(`(()=>{const q=(s)=>document.querySelector(s), t=(s)=>q(s)?.textContent||"";
		return {Title: t('#page-title'), Header: t('#block-header'),
			Liabilities: [...document.querySelectorAll('#block-view [data-group="Liabilities"] a.row')].map(x=>x.innerText.replace(/\s+/g," ").trim()),
			Assets: [...document.querySelectorAll('#block-view [data-group="Assets"] a.row')].map(x=>x.innerText.replace(/\s+/g," ").trim()),
			LiabTotal: t('[data-total="liabilities"]'), AssetTotal: t('[data-total="assets"]'),
			LiabHeading: t('[data-heading="liabilities"]'), AssetHead: t('[data-heading="assets"]'),
			Valuations: /Valuations covering|Valued under/.test(document.querySelector('#main').textContent)}})()`, &v)
	if v.Title != name && !(v.Title == "General" && strings.HasSuffix(name, "general")) || v.Valuations {
		e.t.Errorf("%s: block %s: %+v", where, name, v)
	}
	e.sweepRule("block view " + name + ", " + where)
	return v
}

// sweepBelongs opens a product's Valuation settings or a portfolio's page
// and gives its "Belongs to" row (its text and link).
func (e *env) sweepBelongs(route, sel, where string) string {
	e.t.Helper()
	e.open(route)
	e.wait(`!!document.querySelector('` + sel + ` a.row')`)
	var row struct{ Text, Href, Main string }
	e.js(`(()=>({Text: document.querySelector('`+sel+` a.row').innerText.replace(/\s+/g," ").trim(), Href: document.querySelector('`+sel+` a.row').getAttribute('href'), Main: document.querySelector('#main').textContent}))()`, &row)
	if strings.Contains(row.Main, "Valued under") || !strings.HasPrefix(row.Text, "Belongs to") {
		e.t.Errorf("%s: %s: %+v", where, route, row.Text)
	}
	e.sweepRule(route + ", " + where)
	return row.Text + " -> " + row.Href
}

// sweepRunsOptions opens a projection's page and gives the Runs menu's
// items (but its dividers).
func (e *env) sweepRunsOptions(where string) []string {
	e.t.Helper()
	e.open("/projection?s=liabilities")
	e.wait(`!!document.querySelector("#scope-menu") && /^Runs /.test(document.getElementById("scope-readback")?.textContent || "")`)
	var opts []string
	for _, it := range e.openRuns() {
		if it.Value != "rule" {
			opts = append(opts, it.Value)
		}
	}
	e.sweepRule("projection page, Runs menu open, " + where)
	e.closeRuns()
	e.sweepRule("projection page, " + where)
	return opts
}

// Model 1, the shipped preneed starter: one entity, no structure files.
func TestStructureSweepStarter(t *testing.T) {
	e, model := newStarterEnv(t, "preneed")
	sweepDetails(t, e)
	e.sweepViewport()
	products, portfolios := itemsOf(t, filepath.Join(model, "projection.yaml"))
	e.sweepMenus(false)
	rows := e.sweepMapping(products, portfolios, "model 1")
	for _, r := range rows {
		if r.ReadOnly || r.Group != "Company" {
			t.Errorf("model 1: row %+v", r)
		}
	}
	e.open("/structure/entities") // a fresh Mapping, without the import's note
	e.open("/structure/mapping")
	e.wait(`!!document.getElementById("mapping-readback")`)
	e.screenshot("ST2a_mapping_model1")
	e.sweepEntities("model 1")
	for _, p := range products {
		if got := e.sweepBelongs("/product/"+p+"/valuation", "#product-belongs-to", "model 1"); got != "Belongs to Set on Structure › Mapping Company · General (pooled) › -> #/structure/block/general" {
			t.Errorf("model 1: %s belongs to %q", p, got)
		}
	}
	if opts := e.sweepRunsOptions("model 1"); !slices.Equal(opts, []string{"all", "custom"}) {
		t.Errorf("model 1: the Runs menu: %v", opts)
	}
	e.noErrors("model 1")
}

// Model 2, the EBS fixture: one entity, a standalone deal block and a
// pooled block, a reporting: key.
func TestStructureSweepEBS(t *testing.T) {
	e := newModelEnv(t, filepath.Join("reporting", "ebs", "run.yaml"), "projection: projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: out\n", nil)
	sweepDetails(t, e)
	dir := filepath.Join(e.td, "reporting", "ebs")
	products, portfolios := itemsOf(t, filepath.Join(dir, "projection.yaml"))
	e.sweepMenus(true)
	e.sweepMapping(products, portfolios, "model 2")
	e.sweepEntities("model 2")
	for _, b := range []string{"deal_7", "general"} {
		e.sweepBlock(b, "model 2")
	}
	for _, p := range products {
		e.sweepBelongs("/product/"+p+"/valuation", "#product-belongs-to", "model 2")
	}
	for _, p := range portfolios {
		e.sweepBelongs("/portfolio/"+p, "#portfolio-belongs-to", "model 2")
	}
	if opts := e.sweepRunsOptions("model 2"); !slices.Equal(opts, []string{"all", "entity:reinsurer_a", "block:deal_7", "block:general", "custom"}) {
		t.Errorf("model 2: the Runs menu: %v", opts)
	}
	e.noErrors("model 2")
}

// groupBlocks are the group model's blocks; groupOptions its Runs menu.
var (
	groupBlocks  = []string{"deal_7", "life", "annuities"}
	groupOptions = []string{"all", "entity:reinsurer_a", "block:deal_7", "entity:us_sub", "block:life", "block:annuities", "custom"}
)

// groupWalk walks every Structure page of the group model open in e and
// gives each page's shape, by route; shots names the screenshots (with
// E2E_SHOTS set).
func groupWalk(t *testing.T, e *env, key bool, shots bool) map[string]pageShape {
	t.Helper()
	where := "model 3"
	if !key {
		where = "model 3 without its reporting: key"
	}
	shot := func(name string) {
		if shots {
			e.screenshot(name)
		}
	}
	dir := filepath.Join(e.td, "structure", "group")
	products, portfolios := itemsOf(t, filepath.Join(dir, "projection.yaml"))
	shapes := map[string]pageShape{}
	e.sweepMenus(key)

	rows := e.sweepMapping(products, portfolios, where)
	byKey := map[string]mappingRow{}
	for _, r := range rows {
		byKey[r.Key] = r
	}
	for key, want := range map[string]string{
		"product:spia": "Reinsurer A", "product:fda": "Reinsurer A", "portfolio:fw_7": "Reinsurer A",
		"product:term": "US Sub", "new_sales:term_nb": "US Sub", "product:us_annuity": "US Sub", "portfolio:us_bonds": "US Sub",
		"product:wl": "In no entity",
	} {
		if byKey[key].Group != want {
			t.Errorf("%s: %s is under %q, want %q", where, key, byKey[key].Group, want)
		}
	}
	for _, k := range []string{"product:spia", "product:fda", "portfolio:fw_7", "portfolio:us_bonds"} {
		if !byKey[k].ReadOnly {
			t.Errorf("%s: %s is not read-only", where, k)
		}
	}
	if r := byKey["new_sales:term_nb"]; !strings.Contains(r.Text, "Follows term") {
		t.Errorf("%s: the new sales row: %q", where, r.Text)
	}
	if r := byKey["portfolio:us_bonds"]; !strings.Contains(r.Text, "2 blocks") || !strings.Contains(r.Text, "life, annuities") {
		t.Errorf("%s: the split row: %q", where, r.Text)
	}
	e.open("/structure/entities") // a fresh Mapping, without the import's note
	e.open("/structure/mapping")
	e.wait(`!!document.getElementById("mapping-readback")`)
	var readback string
	e.js(`document.getElementById("mapping-readback").textContent`, &readback)
	if readback != "8 items across 2 entities and 3 blocks. wl is in no entity: projections run it, and valuations leave it out until it is given one." {
		t.Errorf("%s: Mapping's read-back: %q", where, readback)
	}
	shapes["mapping"] = e.pageShape()
	shot("ST2a_mapping")

	e.sweepEntities(where)
	var group struct {
		Name     string
		Entities []string
		Blocks   []string
	}
	e.js(`({Name: document.querySelector('#group-name')?.value || "",
		Entities: [...document.querySelectorAll('[data-table="entities"] tbody tr[data-row]')].map(r => r.innerText.replace(/\s+/g," ").trim()),
		Blocks: [...document.querySelectorAll('[data-table="blocks"] tbody tr[data-row]')].map(r => r.innerText.replace(/\s+/g," ").trim())})`, &group)
	if group.Name != "holdco" || len(group.Entities) != 2 || len(group.Blocks) != len(groupBlocks) {
		t.Errorf("%s: Entities: %+v", where, group)
	}
	shapes["entities"] = e.pageShape()
	shot("ST2b_entities")

	totals, noTotals := 0, 0
	for _, b := range groupBlocks {
		v := e.sweepBlock(b, where)
		for _, tot := range []string{v.LiabTotal, v.AssetTotal} {
			if tot == "" {
				noTotals++
			} else {
				totals++
			}
		}
		shapes["block/"+b] = e.pageShape()
		if b == "deal_7" {
			shot("ST3a_block_view")
		} else {
			shot("ST3a_block_view_" + b)
		}
	}
	if totals == 0 || noTotals == 0 {
		t.Errorf("%s: the block views have %d columns with a total and %d without, want some of each", where, totals, noTotals)
	}

	belongs := map[string]string{}
	for _, p := range products {
		route := "/product/" + p + "/valuation"
		belongs[p] = e.sweepBelongs(route, "#product-belongs-to", where)
		shapes[route] = e.pageShape()
		switch p {
		case "fda":
			shot("ST3a_product_read_back")
		case "term_nb", "wl":
			shot("ST3a_product_read_back_" + p)
		}
	}
	for _, p := range portfolios {
		route := "/portfolio/" + p
		belongs[p] = e.sweepBelongs(route, "#portfolio-belongs-to", where)
		shapes[route] = e.pageShape()
		if p == "us_bonds" {
			shot("ST3a_product_read_back_portfolio")
		}
	}
	for item, want := range map[string]string{
		"spia": "Reinsurer A · deal_7 (standalone)", "term": "US Sub · life (pooled)", "us_annuity": "US Sub · annuities (pooled)",
		"term_nb": "following term", "wl": "In no entity", "fw_7": "Reinsurer A · deal_7 (standalone)",
	} {
		if !strings.Contains(belongs[item], want) {
			t.Errorf("%s: %s belongs to %q, want it to say %q", where, item, belongs[item], want)
		}
	}
	t.Logf("%s: Belongs to: %v", where, belongs)

	if opts := e.sweepRunsOptions(where); !slices.Equal(opts, groupOptions) {
		t.Errorf("%s: the Runs menu: %v", where, opts)
	}
	shapes["projection"] = e.pageShape()
	if shots {
		e.pickRuns("block:deal_7")
		e.waitScope("Runs everything in deal_7: 2 products and 1 portfolio. A product added to deal_7 later is included without changing this projection.")
		shot("ST3b_projection_scope")
		e.openRuns()
		shot("ST3b_projection_scope_menu_open")
		e.closeRuns()
	}
	return shapes
}

// Model 3, the group model, and the same model without its reporting:
// key: every Structure page, the block views and the "Belongs to" rows
// show the same columns, rows, controls and notes.
func TestStructureSweepGroup(t *testing.T) {
	e := groupModelEnv(t, true)
	e.sweepViewport()
	with := groupWalk(t, e, true, true)
	e.noErrors("model 3")

	n := groupModelEnv(t, false)
	without := groupWalk(t, n, false, false)
	n.noErrors("model 3 without its reporting: key")
	for route, w := range with {
		o, ok := without[route]
		if !ok {
			t.Errorf("%s: not walked without the key", route)
			continue
		}
		wj, _ := json.Marshal(w)
		oj, _ := json.Marshal(o)
		if !bytes.Equal(wj, oj) {
			t.Errorf("%s differs without the reporting: key:\nwith    %s\nwithout %s", route, wj, oj)
		}
	}
}

const usSubSentence = "Runs everything in US Sub: 2 products and 1 portfolio. A product added to US Sub later is included without changing this projection. us_bonds is split by its segment column; this run holds the whole portfolio."

// On model 3: a projection on an entity runs, and its line files equal the
// same products ticked under Custom; the run of everything finishes with
// the product in no entity; a period lists one requirement naming it, and
// none once Mapping gives it an entity.
func TestStructureSweepGroupRuns(t *testing.T) {
	e := groupModelEnv(t, true)
	e.sweepViewport()
	out := filepath.Join(e.td, "structure", "group", "out")
	entityLines := []string{"term", "term_nb", "us_annuity"}

	e.open("/projection?s=liabilities")
	e.waitScope("Runs every product in the model: 5 products.")
	e.pickRuns("entity:us_sub")
	e.waitScope(usSubSentence)
	e.sweepRule("projection page on US Sub, model 3")
	e.projGo("summary")
	e.pressRun()
	byEntity := map[string]map[string][]byte{}
	for _, l := range entityLines {
		byEntity[l] = lineFiles(t, filepath.Join(out, l))
	}
	for _, l := range []string{"spia", "fda", "wl"} {
		if _, err := os.Stat(filepath.Join(out, l)); err == nil {
			t.Errorf("the run on US Sub wrote %s", l)
		}
	}
	os.RemoveAll(out)

	e.open("/projection?s=liabilities")
	e.waitScope(usSubSentence)
	e.pickRuns("custom")
	e.waitScope("Runs 2 products. A product added to the model later is not included until it is ticked here.")
	e.projGo("summary")
	e.pressRun()
	for _, l := range entityLines {
		got := lineFiles(t, filepath.Join(out, l))
		if len(got) != len(byEntity[l]) {
			t.Errorf("%s: %d files by entity, %d ticked", l, len(byEntity[l]), len(got))
		}
		for f, b := range byEntity[l] {
			if !bytes.Equal(b, got[f]) {
				t.Errorf("%s/%s differs between US Sub and its products ticked", l, f)
			}
		}
	}
	os.RemoveAll(out)

	e.open("/projection?s=liabilities")
	e.waitScope("Runs 2 products. A product added to the model later is not included until it is ticked here.")
	e.pickRuns("all")
	e.waitScope("Runs every product in the model: 5 products.")
	e.projGo("summary")
	e.pressRun()
	if _, err := os.Stat(filepath.Join(out, "wl", "aggregate_cashflows.csv")); err != nil {
		t.Errorf("the run of everything did not write the product in no entity: %v", err)
	}

	// A close: one requirement naming wl; none once it has an entity. The
	// close is made with the curves bound (as Home's New period made it,
	// VP3c: that page went with the Reporting menu) and run by the
	// valuation's Run (VP3a), which takes the files as saved.
	market := filepath.Join(e.td, "reporting", "thin_slice", "reporting", "market.yaml")
	model := filepath.Join(e.td, "structure", "group", "projection.yaml")
	st, err := projection.LoadSettings(model)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := period.LoadValuation(st, "ebs")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := period.Open(setup, model, session.Options("e2e", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := folder.New(period.Model{Projection: model, Files: map[string][]string{"market": {market}}}, "2026-01-31", "none"); err != nil {
		t.Fatal(err)
	}
	// The close's open requirements, as its run wrote them (the period
	// page's route went with it, CL1b).
	requirements := func() []string {
		p, err := folder.Get("2026-01-31")
		if err != nil {
			t.Fatal(err)
		}
		req, err := p.ReadRequirements(period.ReadbackOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return req.Open
	}
	// runClose presses Run on the valuation's row on Home and waits for
	// that run to finish.
	runClose := func() {
		e.open("/home")
		e.wait(`!!document.querySelector('[data-valuation="ebs"] [data-run-valuation]') && !document.querySelector('[data-valuation="ebs"] [data-run-valuation]').disabled`)
		var before int
		e.js(`(async()=>{const {api}=await import('/api.js');return (await api.runStatus()).seq})()`, &before)
		e.clickSel(`[data-valuation="ebs"] [data-run-valuation]`)
		var status string
		e.js(`(async()=>{const {api}=await import('/api.js');
			for(let i=0;i<1200;i++){const s=await api.runStatus();if(s.seq>`+strconv.Itoa(before)+`&&!s.running)return s.error||s.stopped||"done";await new Promise(r=>setTimeout(r,250));}
			return "not finished"})()`, &status)
		if status != "done" {
			t.Fatalf("the valuation's run: %s", status)
		}
	}
	runClose()
	// ACT-53: a product in no entity is not in the valuation's covered
	// business, so it does not stop Sign off: nothing is open, and This
	// run says once, quietly, that the valuation does not value it.
	if got := requirements(); len(got) != 0 {
		t.Errorf("the close's requirements with wl in no entity: %q, want none", got)
	}
	e.open("/valuation/ebs/results")
	e.wait(`location.hash === "#/valuation/ebs/results" && !!document.querySelector("#valuation-page") && document.getElementById("page-title").textContent === "Results"`)
	e.wait(`!!document.querySelector("#results-sign")`)
	var shown struct {
		Foot, ThisRun string
	}
	e.js(`({Foot: document.querySelector("#results-foot-sentence")?.textContent || "", ThisRun: document.querySelector("#results-this-run")?.textContent || ""})`, &shown)
	if shown.Foot != "" {
		t.Errorf("the foot says %q with wl in no entity, want Sign off alone", shown.Foot)
	}
	if !strings.Contains(shown.ThisRun, "wl: in no entity, so Bermuda EBS does not value it") {
		t.Errorf("This run does not say wl is not valued: %q", shown.ThisRun)
	}
	e.ruleCheck("valuation Results with wl in no entity")
	e.screenshot("ST4_period_in_no_entity")

	e.open("/structure/mapping")
	e.pickMapping("entity", "wl", "us_sub")
	e.wait(`document.querySelector('[data-entity-of="wl"]')?.value === 'us_sub'`)
	e.saveMapping()
	runClose()
	if got := requirements(); len(got) != 0 {
		t.Errorf("the close's requirements once wl is mapped: %q", got)
	}
	e.noErrors("model 3 runs")
}
