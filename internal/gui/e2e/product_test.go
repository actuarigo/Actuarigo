//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var lines = map[string]string{"preneed": "liability_assumptions.yaml", "term": "liability_assumptions_term.yaml", "spia": "liability_assumptions_spia.yaml",
	"fda": "liability_assumptions_fda.yaml", "ul": "liability_assumptions_ul.yaml", "ulsg": "liability_assumptions_ulsg.yaml", "fia": "liability_assumptions_fia.yaml",
	"iul": "liability_assumptions_iul.yaml", "iswl": "liability_assumptions_iswl.yaml", "endowment": "liability_assumptions_endowment.yaml"}

// save clicks Save and waits for the save to finish.
func (e *env) save() {
	e.t.Helper()
	// An earlier save's toast, still up (3.5 s), is not this save's answer.
	e.js(`(async () => { document.querySelectorAll(".toast").forEach(t => t.remove()); document.getElementById("btnSave").click(); for (let i = 0; i < 50; i++) { await new Promise(r => setTimeout(r, 100)); if (document.querySelector(".toast") || document.querySelector(".banner.bad")) return true; } return false; })()`, nil)
}

// Every product opens on its page, and Save with no edit leaves its file
// as it was. The exhaustive feature toggles are in product_sweep_test.go.
func TestProductPagesRoundTrip(t *testing.T) {
	e := newEnv(t)
	for line, file := range lines {
		p := filepath.Join(e.td, file)
		before, _ := os.ReadFile(p)
		e.open("/product/" + line)
		e.save()
		if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
			t.Errorf("%s: open and Save changed the file", line)
		}
		e.noErrors(line)
	}
}

// Searching for each section's name finds it (its matches under its
// title); Escape shows the section's page again.
func TestSearchFindsSections(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fia/premiums")
	secs := e.indexLabels()
	if len(secs) < 5 {
		t.Fatalf("sections %v", secs)
	}
	for _, s := range secs {
		if s == "Policies" || s == "Reinsurance" || s == "Valuation settings" || s == "Fixed account" {
			continue // the page's own: no inputs of the file's; the Fixed account a view of Index strategies' list
		}
		var found []string
		e.js(fmt.Sprintf(`(async () => { const i = document.getElementById("search"); i.value = %q; i.dispatchEvent(new Event("input")); await new Promise(r => setTimeout(r, 50));
			return [...document.querySelectorAll(".search-section h2")].map(h => h.textContent); })()`, strings.ToLower(s)), &found)
		if !slices.Contains(found, s) {
			t.Errorf("search %q finds %v", s, found)
		}
	}
	var title string
	e.js(`(async () => { const i = document.getElementById("search"); i.dispatchEvent(new KeyboardEvent("keydown", {key: "Escape"})); await new Promise(r => setTimeout(r, 50));
		return document.querySelectorAll(".search-section").length + ":" + document.getElementById("page-title").textContent; })()`, &title)
	if title != "0:Premiums" {
		t.Errorf("after Escape: %q, want Premiums' page", title)
	}
	e.noErrors("search")
}

// A search result's section link takes the user to that section's page: the
// search ends (the box empties) and the page shows, not the matches again.
func TestSearchResultGoesToSection(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fia/premiums")
	e.wait(`!!document.getElementById("search")`)
	var got string
	e.js(`(async () => { const i = document.getElementById("search"); i.value = "mortality"; i.dispatchEvent(new Event("input")); await new Promise(r => setTimeout(r, 50));
		if (document.getElementById("page-title").textContent !== "Search results") return "title " + document.getElementById("page-title").textContent;
		const a = [...document.querySelectorAll(".search-section h2 a")].find((x) => x.textContent === "Mortality"); if (!a) return "no result";
		a.click(); await new Promise(r => setTimeout(r, 300));
		return document.querySelectorAll(".search-section").length + ":" + document.getElementById("search").value + ":" + document.getElementById("page-title").textContent; })()`, &got)
	if got != "0::Mortality" {
		t.Errorf("after following a result: %q, want the Mortality page with the search cleared", got)
	}
	e.noErrors("search result")
}

// openStrategy opens a strategy's sub-page from the line's Index
// strategies list.
func (e *env) openStrategy(line, name string) {
	e.t.Helper()
	e.open("/product/" + line + "/strategies")
	sel := `[data-index-strategies] .klist a.row[data-item=` + jsString(name) + `]`
	e.wait(`!!document.querySelector(` + jsString(sel) + `)`)
	e.clickSel(sel)
	e.wait(`!!document.querySelector(` + jsString(`[data-strategy=`+jsString(name)+`]`) + `)`)
}

// pageMenu picks an item of the frame's ⋯ menu.
func (e *env) pageMenu(label string) {
	e.t.Helper()
	e.clickSel("[data-page-more]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=page-more]")`)
	e.js(`[...document.querySelectorAll(".kmenu[data-menu=page-more] button")].find(b => b.textContent === `+jsString(label)+`).click()`, nil)
}

// The FIA strategies on their sub-pages (UI01_3b): one duplicated and one
// removed through the ⋯ menu, saved; the file loads with the strategies
// in that order.
func TestFIAListEdits(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fia.yaml")
	b, err := loadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range b.FixedIndexedAnnuity.Strategies {
		names = append(names, s.Name)
	}
	e.openStrategy("fia", names[2])
	e.pageMenu("Duplicate")
	e.wait(`document.getElementById("page-title").textContent === ` + jsString(names[2]+"_COPY"))
	e.openStrategy("fia", names[3])
	e.pageMenu("Remove strategy")
	e.wait(`!!document.querySelector("dialog")`)
	e.js(`[...document.querySelectorAll("dialog button")].find(b => b.textContent === "Remove").click()`, nil)
	e.wait(`!document.querySelector("dialog") && /\/strategies$/.test(location.hash)`)
	e.save()
	want := slices.Clone(names)
	want = slices.Insert(want, 3, want[2]+"_COPY")
	want = slices.Delete(want, 4, 5)
	b, err = loadBasis(p)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	var got []string
	for _, s := range b.FixedIndexedAnnuity.Strategies {
		got = append(got, s.Name)
	}
	if !slices.Equal(got, want) {
		t.Errorf("strategies %v, want %v", got, want)
	}
	e.noErrors("fia list")
}

// A strategy's index takes a dividend yield (a sub-row of Index):
// NDX_CAP shows its 0.02, a new value is saved into its index, and a
// strategy left blank keeps a plain index name.
func TestFIAIndexDividendYield(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fia.yaml")
	e.openStrategy("fia", "NDX_CAP")
	var shown string
	e.js(`document.querySelector('[data-row="index.dividend_yield"] input').value`, &shown)
	if shown != "0.02" {
		t.Fatalf("NDX_CAP's dividend yield shown as %q, want 0.02", shown)
	}
	e.typeIn(`[data-row="index.dividend_yield"] input`, "0.03")
	e.save()
	b, err := loadBasis(p)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	for _, s := range b.FixedIndexedAnnuity.Strategies {
		want := 0.0
		if s.Name == "NDX_CAP" {
			want = 0.03
		}
		if s.IndexDividendYield != want {
			t.Errorf("%s: dividend yield %v, want %v", s.Name, s.IndexDividendYield, want)
		}
	}
	if raw, _ := os.ReadFile(p); !bytes.Contains(raw, []byte("dividend_yield: 0.03")) || bytes.Count(raw, []byte("dividend_yield")) != 1 {
		t.Errorf("saved file:\n%s", raw)
	}
	e.noErrors("fia dividend yield")
}

// A strategy's index may be a fixed growth rate: SP500_CAP's Index set to
// A fixed growth rate of 6% saves index: {fixed_growth: 0.06}, which
// loads, and shows again as a fixed growth rate.
func TestFIAIndexFixedGrowth(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions_fia.yaml")
	e.openStrategy("fia", "SP500_CAP")
	e.js(`(() => { const s = document.querySelector("select[aria-label=Index]"); s.value = "__fixed_growth"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector('[data-row="index.fixed_growth"] input')`)
	e.typeIn(`[data-row="index.fixed_growth"] input`, "0.06")
	e.save()
	b, err := loadBasis(p)
	if err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
	for _, s := range b.FixedIndexedAnnuity.Strategies {
		if fixed := s.IndexFixedGrowth != nil; fixed != (s.Name == "SP500_CAP") || fixed && (*s.IndexFixedGrowth != 0.06 || s.IndexName != "") {
			t.Errorf("%s: fixed growth %v, index %q", s.Name, s.IndexFixedGrowth, s.IndexName)
		}
	}
	if raw, _ := os.ReadFile(p); !bytes.Contains(raw, []byte("index: {fixed_growth: 0.06}")) {
		t.Errorf("saved file:\n%s", raw)
	}
	e.openStrategy("fia", "SP500_CAP")
	var on string
	e.js(`document.querySelector("select[aria-label=Index]").value + " " + document.querySelector('[data-row="index.fixed_growth"] input').value`, &on)
	if on != "__fixed_growth 0.06" {
		t.Errorf("reopened: %q, want a fixed growth rate of 0.06", on)
	}
	e.noErrors("fia fixed growth")
}

func firstDiff(a, b []byte) string {
	la, lb := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := 0; i < max(len(la), len(lb)); i++ {
		var x, y string
		if i < len(la) {
			x = la[i]
		}
		if i < len(lb) {
			y = lb[i]
		}
		if x != y {
			return fmt.Sprintf("line %d:\n- %s\n+ %s", i+1, x, y)
		}
	}
	return ""
}

// The Nonforfeiture options block (SPEC_V2): a preneed line electing
// extended term in a projection with no nonforfeiture basis (the tests'
// run has none) shows the note under the election, with a link to the
// projection page's Nonforfeiture basis row on Liabilities, and its
// read-back says extended term; the block's
// pick-one Takes the cash value writes eti_election 0, hides the note and
// what extended term needs,
// and the read-back says so; Extended term writes 1 again. The note's link
// opens the projection page at the card.
func TestETINoNonforfeitureNote(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "liability_assumptions.yaml")
	b, _ := os.ReadFile(p)
	s := strings.Replace(string(b), "\nrpu_election: 0.00 ", "\neti_election: 1\nrpu_election: 0.00 ", 1)
	if s == string(b) {
		t.Fatal("rpu_election not found")
	}
	os.WriteFile(p, []byte(s), 0o644)
	e.open("/product/preneed/features")
	note := func() bool {
		var on bool
		e.js(`(async () => { await new Promise(r => setTimeout(r, 300)); const n = document.getElementById("eti-no-nonforfeiture");
			return !!n && !n.classList.contains("hidden") && !!n.closest("#field-eti_election") && !!n.querySelector("a[data-goto=projection-basis]"); })()`, &on)
		return on
	}
	readBack := func(want string) {
		t.Helper()
		e.wait(`(() => { const r = document.querySelector("[data-readback-for='features:life']"); return !!r && r.textContent.includes(` + strconv.Quote(want) + `); })()`)
	}
	if !note() {
		t.Fatal("no note under the extended term election with no nonforfeiture basis")
	}
	var text string
	e.js(`document.getElementById("eti-no-nonforfeiture").textContent`, &text)
	if !strings.Contains(text, "Extended term needs a nonforfeiture basis, and this projection has none.") {
		t.Errorf("the note says %q", text)
	}
	readBack("goes to extended term for its face less any loan, for as long as its cash value buys. After premiums end, a lapse takes the cash value.")
	e.wait(`!!document.querySelector("[id='field-eti_amount'] [data-seg]") && !!document.querySelector("[id='field-eti_mortality_scalar']")`)

	// The block's pick-one: the cash value.
	e.clickSel(`[id='field-eti_election'] label[data-value='0']`)
	e.wait(`!document.querySelector("[id='field-eti_amount']") && !document.querySelector("[id='field-eti_mortality_scalar']")`)
	if note() {
		t.Error("the note still shows with every lapse taking the cash value")
	}
	readBack("Extended term is off.")
	e.save()
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "\neti_election: 0\n") {
		t.Errorf("Takes the cash value saved:\n%s", raw)
	}
	// And back to extended term, for the full face.
	e.clickSel(`[id='field-eti_election'] label[data-value='1']`)
	e.wait(`!!document.querySelector("[id='field-eti_amount'] label[data-value='face']")`)
	e.clickSel(`[id='field-eti_amount'] label[data-value='face']`)
	readBack("goes to extended term for its full face,")
	e.save()
	if raw, _ := os.ReadFile(p); !strings.Contains(string(raw), "\neti_election: 1\n") || !strings.Contains(string(raw), "\neti_amount: face\n") {
		t.Errorf("Extended term saved:\n%s", raw)
	}
	e.wait(`!!document.querySelector("#eti-no-nonforfeiture a[data-goto=projection-basis]") && document.querySelector("#eti-no-nonforfeiture a").textContent === "Choose one on the projection page"`)
	e.js(`document.querySelector("#eti-no-nonforfeiture a").click()`, nil)
	// The row is below the window until the link's landing scrolls to it: landed on, and in view.
	e.wait(`location.hash === "#/projection/e2e_run?s=field-nonforfeiture" && document.getElementById("page-title").textContent === "Liabilities" && ` + landedOn("field-nonforfeiture") + ` && ((r) => r.top >= 0 && r.bottom <= innerHeight)(document.getElementById("field-nonforfeiture").getBoundingClientRect())`)
	e.noErrors("eti note")
}

// readiness is the product page's one red line: its items, once drawn
// (none while every file the product points at is found), and the page's
// one muted note as the open section shows it ("" while hidden).
func (e *env) readiness() (items []string, note string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("#readiness")`)
	e.js(`(async () => { await new Promise(r => setTimeout(r, 400)); return true; })()`, nil)
	e.js(`[...document.querySelectorAll("#readiness [data-item]")].map(li => li.dataset.item)`, &items)
	e.js(`(() => { const n = document.getElementById("zero-note"); return n && !n.classList.contains("hidden") ? n.textContent : ""; })()`, &note)
	return items, note
}

// A new blank FDA: the page lists nothing to do. Blank experience inputs
// are one muted note (no list, no link, no red) on the first section only;
// an FDA with no in-force file is a blank, not a missing file (it runs with
// no records), so nothing asks for one. The In-force file page's File row
// says there is none.
func TestProductReadinessNewProduct(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("fda", "f1")
	e.toSection("policies")
	items, note := e.readiness()
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if len(items) != 0 || strings.Contains(text, "Before this product can run") || strings.Contains(text, "Choose an in-force file") || strings.Contains(text, "enter a value") {
		t.Fatalf("the page lists %v (%s), want nothing to do", items, text)
	}
	if !strings.HasPrefix(note, "This product projects no deaths") {
		t.Errorf("the muted note %q", note)
	}
	var shape struct {
		Muted, Red, Parts bool
		Notes             int
	}
	e.js(`(() => { const n = document.getElementById("zero-note"); return { Muted: n.classList.contains("muted"), Red: !!document.querySelector("#main .note.err, #main .note.warn, #main .banner.bad"), Parts: !!n.querySelector("a, li, ul, button"),
		Notes: [...document.querySelectorAll("#page-notes .note")].filter((x) => !x.classList.contains("hidden") && getComputedStyle(x).display !== "none").length }; })()`, &shape)
	if !shape.Muted || shape.Red || shape.Parts || shape.Notes != 1 {
		t.Errorf("the note: %+v, want one muted note, no red, no list or link", shape)
	}
	e.screenshot("product_note_blank")
	e.toSection("mortality")
	if _, again := e.readiness(); again != "" {
		t.Errorf("the note is repeated on the Mortality section: %q", again)
	}
	var none string
	e.toSection("policies/inforce")
	e.js(`document.getElementById("inforce-file").textContent`, &none)
	if !strings.Contains(none, "No in-force file yet") || !strings.Contains(none, "Choose a file…") {
		t.Errorf("the In-force file section: %q", none)
	}
	e.noErrors("readiness of a new product")
}

// A line with an in-force file and no format: the page lists nothing about
// it (no "Map the columns" link); its In-force file page maps the columns
// (UI01_6a), and no banner says it.
func TestProductReadinessNoFormat(t *testing.T) {
	e := newEnvWith(t, `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: term, product: term, inforce: modelpoints_term.csv, assumptions: liability_assumptions_term.yaml}
`)
	e.open("/product/term")
	items, _ := e.readiness()
	if len(items) != 0 {
		t.Fatalf("the page lists %v, want nothing", items)
	}
	var said string
	e.js(`document.getElementById("banners").textContent + " " + document.getElementById("main").textContent`, &said)
	if strings.Contains(said, "file format") || strings.Contains(said, "Map the columns") {
		t.Errorf("the page still says it: %q", said)
	}
	e.open("/product/term/policies/inforce")
	e.wait(`!!document.getElementById("identity-grid")`)
	// Its identity fields matched by header, from the file itself.
	if g := e.identityGrid(); g["sex"].Column != "sex" || g["issue_age"].Column != "issue_age" {
		t.Errorf("the draft's grid: %+v", g)
	}
	e.noErrors("readiness with no format")
}

// A complete line: no red line, no "Ready to run" box; Policies' read-back counts the records
// In-force files counts for its file, and the In-force file page names the
// format's other lines.
func TestProductReadinessComplete(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed/policies")
	items, note := e.readiness()
	// The fixture's lapse rates are 0: that is the page's one muted note.
	if len(items) != 0 || strings.Contains(note, "Ready to run") {
		t.Errorf("the page says %q with %v, want no red line", note, items)
	}
	e.wait(`/policies in force/.test((document.querySelector("#policies-page .readback") || {}).textContent || "")`)
	var policies string
	e.js(`document.querySelector("#policies-page .readback b").textContent`, &policies)
	e.screenshot("product_inforce_file")
	e.toSection("policies/inforce")
	e.wait(`/also read by/.test(document.getElementById("inforce-file").textContent)`)
	var file string
	e.js(`document.getElementById("inforce-file").textContent`, &file)
	if !strings.Contains(file, "modelpoints.csv") || !strings.Contains(file, "also read by") || !strings.Contains(file, "preneed_re") {
		t.Errorf("the File row: %q", file)
	}
	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('.card.ifile[data-file="modelpoints.csv"] [data-records]')`)
	var records string
	e.js(`document.querySelector('.card.ifile[data-file="modelpoints.csv"] [data-records]').textContent`, &records)
	if policies != records+" policies" {
		t.Errorf("In-force files counts %s, Policies says %s", records, policies)
	}
	e.noErrors("readiness of a complete line")
}

// Which projections include a product is the projection's business: a
// product left out of every run, once given a file, says nothing about it
// on its own page (no "Left out of the runs", no Add to runs).
func TestProductPageSaysNothingOfRuns(t *testing.T) {
	e := newEnv(t)
	e.newProduct("term", "t2")
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	// The run's out: holds the temporary folder, whose random name may itself contain t2.
	raw = bytes.ReplaceAll(raw, []byte(filepath.Dir(e.td)), nil)
	if !bytes.Contains(raw, []byte("lines:")) || bytes.Contains(raw, []byte("t2")) {
		t.Fatalf("New product did not leave t2 out of the run:\n%s", raw)
	}
	e.js(`document.getElementById("inforce-file").click()`, nil)
	e.pickPath(filepath.Join(e.td, "modelpoints_term.csv"))
	e.js(`(async () => { await new Promise(r => setTimeout(r, 600)); return true; })()`, nil)
	var said string
	e.js(`document.getElementById("main").textContent`, &said)
	if strings.Contains(said, "Left out of the runs") || strings.Contains(said, "Add to runs") {
		t.Errorf("t2's page speaks of the runs: %q", said)
	}
	e.noErrors("a product left out of the runs")
}

// A treaty file that does not load still says so in a banner.
func TestTreatyErrorsStayInBanner(t *testing.T) {
	e := newEnv(t)
	p := filepath.Join(e.td, "reinsurance_preneed.yaml")
	raw, _ := os.ReadFile(p)
	os.WriteFile(p, append(raw, []byte("\nnot_a_key: 1\n")...), 0o644)
	e.open("/doc/reinsurance/" + url.PathEscape(p) + "?line=preneed_re")
	e.wait(`!!document.querySelector("#banners .banner.bad")`)
	var panel bool
	e.js(`!!document.getElementById("readiness")`, &panel)
	if panel {
		t.Error("the treaty page shows the product's panel")
	}
	e.noErrors("treaty errors")
}

// A product naming a list of treaty files lists every file's treaties,
// names the files on its Treaty file row, whose menu edits its own as text
// and the list of files; its card says both; a one-file product has no
// list to edit.
func TestProductTreatyFileList(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "reinsurance: reinsurance_preneed.yaml,",
		"reinsurance: [reinsurance_preneed.yaml, {file: reinsurance_bonus.yaml, allowance_overrides: {coins_wp_40: [0.05]}}],", 1))
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.wait(`!!document.querySelector("#reins-foot")`)
	var text string
	e.js(`document.querySelector("#reins-foot").textContent`, &text)
	for _, want := range []string{"reinsurance_preneed.yaml", "reinsurance_bonus.yaml"} {
		if !strings.Contains(text, want) {
			t.Errorf("the treaty file row %q: no %q", text, want)
		}
	}
	menu := func(e *env) []string {
		e.clickSel("#reins-file")
		e.wait(`!!document.querySelector(".kmenu")`)
		var items []string
		e.js(`[...document.querySelectorAll(".kmenu button")].map((b) => b.textContent)`, &items)
		e.js(`(() => { document.querySelectorAll(".kmenu").forEach((m) => m.remove()); return true; })()`, nil)
		return items
	}
	if items := strings.Join(menu(e), "|"); !strings.Contains(items, "Edit reinsurance_preneed.yaml as text") || !strings.Contains(items, "Edit the list of files") {
		t.Errorf("the treaty file menu %q", items)
	}
	// Every file's treaties are listed.
	var drawn []string
	e.js(`[...document.querySelectorAll("#reinsurance [data-list='treaties'] a.row")].map(c => c.dataset.item).sort()`, &drawn)
	if strings.Join(drawn, ",") != "coins_mp5_50,coins_wp_40,yrt_xs_600,yrt_xs_60k" {
		t.Errorf("listed %v", drawn)
	}
	// The line's allowance override is said on the treaty's page.
	e.openTreaty("coins_wp_40")
	e.wait(`!!document.getElementById("allowance-override")`)
	e.noErrors("treaty file list")
	e.open("/liabilities/products")
	e.wait(`((document.querySelector("[data-line='preneed_re'] .meta") || {}).textContent || "") !== ""`)
	e.noErrors("products with a list of treaty files")

	one := newEnv(t)
	one.open("/product/preneed_re/reinsurance")
	one.reinsOn()
	one.wait(`!!document.getElementById("reins-file")`)
	if items := strings.Join(menu(one), "|"); !strings.Contains(items, "as text") || strings.Contains(items, "list of files") {
		t.Errorf("one file's menu %q", items)
	}
	one.noErrors("one treaty file")
}
