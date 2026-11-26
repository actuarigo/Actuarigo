//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/chromedp/chromedp/kb"
)

// SN3b: the sensitivity's own page, the list and New sensitivity on the
// kit (SN3b_list_new_and_sensitivity_page).

// sensRowInfo is a sensitivity's row on All sensitivities.
type sensRowInfo struct {
	Name, Summary, Kind, Kinds, Href string
	Hidden                           bool
}

// sensRows are All sensitivities' rows, once drawn.
func (e *env) sensRows() []sensRowInfo {
	e.t.Helper()
	e.wait(`!!document.querySelector("[data-list=sensitivities] [data-item]") || !!document.getElementById("sens-empty")`)
	var out []sensRowInfo
	e.js(`[...document.querySelectorAll("[data-list=sensitivities] [data-item]")].map((a) => ({ Name: a.dataset.item, Summary: (a.querySelector(".lbl small") || {}).textContent || "",
		Kind: a.querySelector(".val").textContent, Kinds: a.dataset.kinds, Href: (a.querySelector("a.rowlink") || a).getAttribute("href"), Hidden: a.classList.contains("hidden") }))`, &out)
	return out
}

// sensRow is one sensitivity's row (its name, summary and kind as text).
func (e *env) sensRow(name string) sensRowInfo {
	e.t.Helper()
	for _, r := range e.sensRows() {
		if r.Name == name {
			return r
		}
	}
	e.t.Fatalf("no row for %s", name)
	return sensRowInfo{}
}

// sensPageInfo is what a sensitivity's page shows.
type sensPageInfo struct {
	Title   string
	Changes [][4]string // label, small (where · section), text, href
	Effects []string
	Nothing bool
	Pages   [][3]string // id, text, href
	Note    string
	Rail    []string
	Head    string
}

// sensPage opens a sensitivity's page and reads it.
func (e *env) sensPage(name string) sensPageInfo {
	e.t.Helper()
	e.open("/sensitivity/" + name)
	return e.readSensPage()
}

func (e *env) readSensPage() sensPageInfo {
	e.t.Helper()
	e.wait(`!!document.querySelector("[data-group=Pages]") || !!document.querySelector("[data-group=Changes]")`)
	var p sensPageInfo
	e.js(`({ Title: document.getElementById("page-title").textContent,
		Changes: [...document.querySelectorAll("[data-group=Changes] [data-change]")].map((r) => [r.querySelector(".lbl span").textContent, (r.querySelector(".lbl small") || {}).textContent || "", (r.querySelector(".val") || {}).textContent || "", r.getAttribute("href") || ""]),
		Effects: [...document.querySelectorAll("[data-group=Changes] [data-effect]")].map((r) => r.textContent),
		Nothing: !!document.querySelector("[data-group=Changes] [data-row=nothing]"),
		Pages: [...document.querySelectorAll("[data-group=Pages] [data-page]")].map((r) => [r.dataset.page, (r.querySelector(".val") || {}).textContent || "", r.getAttribute("href") || ""]),
		Note: [...document.querySelectorAll("#page-notes .note")].map((n) => n.textContent).join(" | "),
		Rail: [...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent),
		Head: (document.querySelector("#rail .product b") || {}).textContent || "" })`, &p)
	return p
}

// The sensitivity's page (§1): its changes, each linking to its field
// (the route lands on it and focuses it); its pages, Add making a
// product's file; the index its name and pages; the UI02 rule.
func TestSN3bSensitivityPage(t *testing.T) {
	e := newEnv(t)
	p := e.sensPage("mort_up_10")
	if p.Title != "mort_up_10" || p.Head != "mort_up_10" {
		t.Errorf("title %q, index head %q", p.Title, p.Head)
	}
	if len(p.Changes) != 1 || p.Changes[0][0] != "Mortality scalar" || p.Changes[0][1] != "preneed · Mortality" || !strings.Contains(p.Changes[0][2], "1.1") ||
		!strings.HasPrefix(p.Changes[0][3], "#/sensitivity/mort_up_10/product/preneed/mortality?field=") {
		t.Errorf("changes: %v", p.Changes)
	}
	pages := map[string][3]string{}
	for _, r := range p.Pages {
		pages[r[0]] = r
	}
	if r := pages["products"]; r[1] != "Not changed · Add ›" || r[2] != "" {
		t.Errorf("Every product: %v", r)
	}
	if r := pages["product:preneed"]; r[1] != "Changes 1 input" || !strings.HasPrefix(r[2], "#/sensitivity/mort_up_10/product/preneed") {
		t.Errorf("preneed: %v", r)
	}
	if r := pages["product:term"]; r[1] != "Not changed · Add ›" {
		t.Errorf("term: %v", r)
	}
	if p.Note != "" {
		t.Errorf("a note on a liability sensitivity: %q", p.Note)
	}
	if len(p.Rail) < 3 || p.Rail[0] != "Every product" || p.Rail[1] != "preneed" {
		t.Errorf("index: %v", p.Rail)
	}
	e.ruleCheck("sensitivity's page")
	e.kitShot("SN3b_sensitivity_page")

	// The change's row: the field, focused.
	e.clickSel("[data-group=Changes] a[data-change]")
	e.wait(`location.hash.startsWith("#/sensitivity/mort_up_10/product/preneed/mortality") && !!document.activeElement && !!document.activeElement.closest("[id='field-mortality.scalar']")`)
	// The crumb leads back to the page.
	var crumb string
	e.js(`[...document.querySelectorAll("#page-crumb a")].map((a) => a.getAttribute("href")).join(" ")`, &crumb)
	if !strings.Contains(crumb, "#/sensitivity/mort_up_10") {
		t.Errorf("crumb: %s", crumb)
	}

	// Add on a product: its file (as New sensitivity makes it), opened.
	e.open("/sensitivity/mort_up_10")
	e.wait(`!!document.querySelector("[data-add='product:term']")`)
	e.clickSel("[data-add='product:term']")
	e.wait(`location.hash.startsWith("#/sensitivity/mort_up_10/product/term/") && !!document.getElementById("page-title")`)
	text, err := os.ReadFile(filepath.Join(e.td, "sens", "term_mort_up_10.yaml"))
	if err != nil || !strings.Contains(string(text), "extends: ../liability_assumptions_term.yaml") {
		t.Errorf("term's file (%v):\n%s", err, text)
	}
	p = e.sensPage("mort_up_10")
	for _, r := range p.Pages {
		if r[0] == "product:term" && (r[1] != "Changes nothing yet" || r[2] == "") {
			t.Errorf("term after Add: %v", r)
		}
	}
	e.noErrors("sensitivity page")
}

// An every-product sensitivity's page: under its change, muted, what it
// does to each product (the server's sentences, no engine key); with an
// asset change too, the one note.
func TestSN3bEveryProductEffects(t *testing.T) {
	e := newEnv(t)
	sens := filepath.Join(e.td, "sensitivities.yaml")
	e.open("/sensitivities/all")
	var ok bool
	e.js(`(async () => { const { api } = await import("./api.js");
		return (await api.createSensitivity({ path: `+jsString(sens)+`, name: "lapse_all", lines: [], financials: false, all_lines: true })).ok; })()`, &ok)
	if !ok {
		t.Fatal("create failed")
	}
	file := filepath.Join(e.td, "sens", "all_lapse_all.yaml")
	raw, _ := os.ReadFile(file)
	os.WriteFile(file, append(raw, []byte("lapse:\n  scalar: {times: 1.1}\n")...), 0o644)
	p := e.sensPage("lapse_all")
	if len(p.Changes) != 1 || p.Changes[0][0] != "Lapse scalar" || p.Changes[0][2] != "× 1.1" || !strings.HasPrefix(p.Changes[0][1], "Every product") {
		t.Errorf("changes: %v", p.Changes)
	}
	if !strings.Contains(strings.Join(p.Effects, "\n"), "spia (Payout annuity (SPIA / DIA)) does not take Lapse inputs") {
		t.Errorf("effects: %v", p.Effects)
	}
	e.ruleCheck("every-product sensitivity's page")
	e.kitShot("SN3b_sensitivity_page_every")
	// Both kinds: the one quiet note.
	e.js(`(async () => { const { api } = await import("./api.js");
		const doc = await api.doc("sensitivities", `+jsString(sens)+`);
		const items = doc.values.sensitivities.map((s) => s.name === "lapse_all" ? { ...s, financials: "sens/financials_nier_down_100bp.yaml" } : s);
		return (await api.saveDoc({ kind: "sensitivities", path: `+jsString(sens)+`, values: { ...doc.values, sensitivities: items } })).ok; })()`, &ok)
	if !ok {
		t.Fatal("not saved")
	}
	e.open("/sensitivities/all")
	p = e.sensPage("lapse_all")
	if p.Note != "Changes both liabilities and assets." {
		t.Errorf("note: %q", p.Note)
	}
	e.ruleCheck("both kinds")
	e.noErrors("every product's effects")
}

// The list (§2): a kit row per sensitivity, in the file's order, its
// changes in the server's words and its kind; the filter; each row opens
// the page; its ⋯ Duplicate, Rename, Remove; ?show= opens the page.
func TestSN3bList(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/all")
	rows := e.sensRows()
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "mort_up_10,lapse_down_20,nier_down_100bp" {
		t.Errorf("order: %v", names)
	}
	if r := e.sensRow("mort_up_10"); r.Summary != "Mortality scalar 1 → 1.1 on preneed" || r.Kind != "Liability" || r.Href != "#/sensitivity/mort_up_10" {
		t.Errorf("mort_up_10: %+v", r)
	}
	if r := e.sensRow("nier_down_100bp"); !strings.Contains(r.Summary, "on the financials") || r.Kind != "Asset" {
		t.Errorf("nier_down_100bp: %+v", r)
	}
	var intro string
	e.js(`document.getElementById("sens-intro").textContent`, &intro)
	if intro != "Each reruns the model with one thing changed against the base." {
		t.Errorf("intro: %q", intro)
	}
	e.ruleCheck("All sensitivities")
	e.kitShot("SN3b_list")
	// The filter.
	e.pick("#main", "Asset 1")
	var shown []string
	for _, r := range e.sensRows() {
		if !r.Hidden {
			shown = append(shown, r.Name)
		}
	}
	if strings.Join(shown, ",") != "nier_down_100bp" {
		t.Errorf("Asset shows %v", shown)
	}
	e.pick("#main", "All 3")
	// The help moved to the page's ⋯.
	e.clickSel("[data-page-more]")
	e.wait(`[...document.querySelectorAll(".kmenu button")].some((b) => b.textContent === "Open the help page")`)
	e.key(kb.Escape)

	// A row's ⋯: Duplicate asks only the name and opens the copy's page.
	e.clickSel("[data-row-more=mort_up_10]")
	e.wait(`[...document.querySelectorAll(".kmenu button")].map((b) => b.textContent).join(",") === "Duplicate…,Rename…,Remove…"`)
	e.js(`[...document.querySelectorAll(".kmenu button")].find((b) => b.textContent === "Duplicate…").click(), true`, nil)
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.nameIn("mort_copy")
	e.wait(`location.hash === "#/sensitivity/mort_copy" && document.getElementById("page-title").textContent === "mort_copy"`)
	if _, err := os.Stat(filepath.Join(e.td, "sens", "preneed_mort_copy.yaml")); err != nil {
		t.Errorf("the copy's file: %v", err)
	}
	// Rename from the page's ⋯, its files too.
	e.clickSel("[data-page-more]")
	e.js(`[...document.querySelectorAll(".kmenu button")].find((b) => b.textContent === "Rename…").click(), true`, nil)
	e.wait(`!!document.querySelector('dialog input[aria-label="Name"]')`)
	e.kitShot("SN3b_rename")
	e.nameIn("mort_renamed")
	e.wait(`location.hash === "#/sensitivity/mort_renamed" && document.getElementById("page-title").textContent === "mort_renamed"`)
	l, err := runner.LoadSensitivities(filepath.Join(e.td, "sensitivities.yaml"))
	if err != nil || len(l) != 4 || l[3].Name != "mort_renamed" || filepath.Base(l[3].Lines["preneed"]) != "preneed_mort_renamed.yaml" {
		t.Errorf("renamed: %+v %v", l, err)
	}
	// Remove from the list's ⋯: its files stay.
	e.open("/sensitivities/all")
	e.clickSel("[data-row-more=mort_renamed]")
	e.js(`[...document.querySelectorAll(".kmenu button")].find((b) => b.textContent === "Remove…").click(), true`, nil)
	if text := e.dialogText(); !strings.Contains(text, "Its files stay on disk.") {
		t.Errorf("remove asks: %s", text)
	}
	e.js(`[...document.querySelectorAll("dialog button")].find((b) => b.textContent === "Remove").click(), true`, nil)
	e.wait(`!document.querySelector("[data-item=mort_renamed]") && !!document.querySelector("[data-item=mort_up_10]")`)
	if _, err := os.Stat(filepath.Join(e.td, "sens", "preneed_mort_renamed.yaml")); err != nil {
		t.Errorf("its file went: %v", err)
	}
	// The old ?show= opens the page.
	e.open("/sensitivities/all?show=mort_up_10")
	e.wait(`location.hash === "#/sensitivity/mort_up_10" && document.getElementById("page-title").textContent === "mort_up_10"`)
	// The magnifier finds it by name and lands on its page (§4).
	e.open("/home")
	e.searchFor("nier_down_100bp")
	e.wait(`!!(` + rowSel("sensitivities", "nier_down_100bp") + `)`)
	e.js(`(`+rowSel("sensitivities", "nier_down_100bp")+`).click(), true`, nil)
	e.wait(`location.hash === "#/sensitivity/nier_down_100bp" && document.getElementById("page-title").textContent === "nier_down_100bp"`)
	e.noErrors("list")
}

// An empty model's list: "No sensitivities yet." and New sensitivity.
func TestSN3bListEmpty(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(filepath.Join(e.td, "sensitivities.yaml"), []byte("format_version: 2\n\nsensitivities: []\n"), 0o644)
	e.open("/sensitivities/all")
	e.wait(`!!document.getElementById("sens-empty")`)
	var text string
	e.js(`document.querySelector(".pframe .pbody").textContent + "|" + [...document.querySelectorAll("#page-foot button")].filter((b) => !b.classList.contains("hidden")).map((b) => b.textContent).join(",")`, &text)
	if text != "No sensitivities yet.|New sensitivity…" {
		t.Errorf("empty list: %q", text)
	}
	e.noErrors("empty list")
}

// New sensitivity (§3): the next free name, selected; a name that cannot
// be used says why and Create uses the next free one; nothing ticked
// makes one that changes nothing yet, on its page; no help line, no red.
func TestSN3bNewSensitivity(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	var st struct {
		Value      string
		Start, End int
		Help       int
		Tip        string
	}
	e.js(`(() => { const i = document.getElementById("sensName"); return { Value: i.value, Start: i.selectionStart, End: i.selectionEnd,
		Help: document.querySelectorAll("#main .help").length,
		Tip: [...document.querySelectorAll("#main .lbl")].map((l) => l.title).join("|") }; })()`, &st)
	if st.Value != "sensitivity_1" || st.Start != 0 || st.End != len("sensitivity_1") || st.Help != 0 || !strings.Contains(st.Tip, "Scenarios are set for the whole projection") {
		t.Errorf("New sensitivity: %+v", st)
	}
	e.ruleCheck("New sensitivity")
	e.kitShot("SN3b_new")
	// A taken name: why, and Create uses the next free name.
	e.typeIn("#sensName", "mort_up_10")
	var small string
	e.js(`document.querySelector("[data-name-note]").textContent`, &small)
	if small != `"mort_up_10" is already used · Create uses sensitivity_1` {
		t.Errorf("taken: %q", small)
	}
	e.ruleCheck("New sensitivity, a taken name")
	e.kitShot("SN3b_new_taken")
	e.click("#main", "Create")
	// Every product (the default), one target: its page over every product.
	e.wait(`location.hash.startsWith("#/sensitivity/sensitivity_1/products/") && !!document.querySelector("#page-crumb a")`)
	var back string
	e.js(`[...document.querySelectorAll("#page-crumb a")].map((a) => a.getAttribute("href")).join(" ")`, &back)
	if !strings.Contains(back, "#/sensitivity/sensitivity_1") {
		t.Errorf("crumb: %s", back)
	}

	// Nothing ticked: made, changing nothing yet, on its page.
	e.open("/sensitivities/new")
	e.wait(`document.getElementById("sensName").value === "sensitivity_2"`)
	e.pick("#main", "Choose products")
	e.click("#main", "Create")
	e.wait(`location.hash === "#/sensitivity/sensitivity_2"`)
	p := e.readSensPage()
	if !p.Nothing || len(p.Changes) != 0 {
		t.Errorf("nothing ticked: %+v", p)
	}
	e.open("/sensitivities/all")
	if r := e.sensRow("sensitivity_2"); r.Summary != "changes nothing yet" || r.Kind != "" {
		t.Errorf("its row: %+v", r)
	}
	// Two products chosen: the page.
	e.open("/sensitivities/new")
	e.wait(`document.getElementById("sensName").value === "sensitivity_3"`)
	e.pick("#main", "Choose products")
	e.js(`(() => { for (const n of ["term", "spia"]) document.querySelector("#main input[type=checkbox][aria-label="+n+"]").click(); return true; })()`, nil)
	e.click("#main", "Create")
	e.wait(`location.hash === "#/sensitivity/sensitivity_3"`)
	p = e.readSensPage()
	n := 0
	for _, r := range p.Pages {
		if (r[0] == "product:term" || r[0] == "product:spia") && r[1] == "Changes nothing yet" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("two products: %v", p.Pages)
	}
	e.noErrors("new sensitivity")
}

// New sensitivity on a model with no asset portfolio: Asset portfolios
// says so, muted, with the way to Assets; Create still makes it.
func TestSN3bNewNoPortfolio(t *testing.T) {
	e := newEnv(t)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.pick("#main", "Asset portfolios")
	e.wait(`!!document.querySelector("[data-row=no-portfolio] a[href='#/assets/portfolios']") && !!document.querySelector("[data-row=no-portfolio]").offsetParent`)
	e.ruleCheck("New sensitivity, no portfolio")
	e.kitShot("SN3b_new_no_portfolio")
	e.click("#main", "Create")
	e.wait(`location.hash === "#/sensitivity/sensitivity_1"`)
	e.noErrors("no portfolio")
}

// The Strategy row (SN3a §3.2 on this page): a strategy sensitivity's
// dropdown, Base first; a variant made from it; Base again.
func TestSN3bStrategyRow(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "hold")
	e.pick("#main", "Asset portfolios")
	e.pick("#main", "Strategy")
	// The projection's own strategy is the base's: not offered (QA 2).
	var offered []string
	e.js(`[...document.getElementById("sensStrategy").options].map((o) => o.value)`, &offered)
	if strings.Contains(strings.Join(offered, ","), "starter_fixed") {
		t.Errorf("New offers the projection's own strategy: %v", offered)
	}
	e.js(`(() => { const s = document.getElementById("sensStrategy"); s.value = "none"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.click("#main", "Create")
	// The page places SN3a's Strategy row (sensasset.js strategyRow).
	const sel = "[data-page=strategy] select"
	e.wait(`location.hash === "#/sensitivity/hold" && !!document.querySelector("` + sel + `")`)
	var st struct{ Value, First, Small string }
	e.js(`(() => { const s = document.querySelector("`+sel+`"); return { Value: s.value, First: s.options[0].textContent,
		Small: (document.querySelector("[data-page=strategy] .lbl small") || {}).textContent || "" }; })()`, &st)
	if st.Value != "none" || !strings.HasPrefix(st.First, "Base · ") || !strings.Contains(st.Small, "→ None") {
		t.Errorf("strategy row: %+v", st)
	}
	var choices []string
	e.js(`[...document.querySelector("`+sel+`").options].map((o) => o.value)`, &choices)
	if strings.Contains(strings.Join(choices, ","), "starter_fixed") {
		t.Errorf("the page offers the projection's own strategy: %v", choices)
	}
	e.ruleCheck("strategy row")
	e.kitShot("SN3b_strategy_row")
	pick := func(v string) {
		e.js(`(() => { const s = document.querySelector("`+sel+`"); s.value = `+jsString(v)+`; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	}
	pick("*variant")
	e.wait(`!!document.querySelector("` + sel + `") && document.querySelector("` + sel + `").value === "*variant" && !!document.querySelector("[data-strategy-open]")`)
	if _, err := os.Stat(filepath.Join(model, "sens", "strategy_hold.yaml")); err != nil {
		t.Errorf("the variant's file: %v", err)
	}
	e.clickSel("[data-strategy-open]")
	e.wait(`location.hash.startsWith("#/sensitivity/hold/strategy") && [...document.querySelectorAll("#page-crumb a")].some((a) => a.getAttribute("href") === "#/sensitivity/hold")`)
	e.open("/sensitivity/hold")
	e.wait(`!!document.querySelector("` + sel + `")`)
	pick("\u0000base")
	e.wait(`!!document.querySelector("` + sel + `") && document.querySelector("` + sel + `").dataset.sensChoice === "base"`)
	l, err := runner.LoadSensitivities(filepath.Join(model, "sensitivities.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range l {
		if x.Name == "hold" && x.Strategy != "" {
			t.Errorf("Base kept a strategy: %+v", x)
		}
	}
	e.noErrors("strategy row")
}

// The target look the screenshots sit beside: the products list and New
// product.
func TestSN3bTargetShots(t *testing.T) {
	if os.Getenv("UI_SCREENS") == "" && os.Getenv("E2E_SHOTS") == "" {
		t.Skip("screenshots only")
	}
	e := newEnv(t)
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector(".pcard")`)
	e.kitShot("SN3b_target_products")
	e.open("/product/preneed/mortality")
	e.wait(`!!document.getElementById("page-title")`)
	e.kitShot("SN3b_target_product_page")
	e.open("/liabilities/products")
	e.wait(`!!document.querySelector(".pcard")`)
	e.js(`[...document.querySelectorAll("button")].find(b => b.textContent === "New product…").click()`, nil)
	e.wait(`!!document.querySelector("dialog")`)
	e.kitShot("SN3b_target_new_product")
}

// A sensitivities file that does not read is said once, as Home says it,
// on the list, a sensitivity's page and New sensitivity, whose Create says
// why it made nothing; a file a sensitivity names that cannot be found is
// the one red on its list row and its page's row, and the page's note says
// the run stops on it (SN3b QA).
func TestSN3bFileProblems(t *testing.T) {
	e := newEnv(t)
	sens := filepath.Join(e.td, "sensitivities.yaml")
	raw, _ := os.ReadFile(sens)
	os.WriteFile(sens, []byte(strings.Replace(string(raw), "  - name: lapse_down_20\n", "  - name: gone\n    lines:\n      preneed: sens/preneed_gone.yaml\n  - name: lapse_down_20\n", 1)), 0o644)
	e.open("/sensitivities/all")
	if r := e.sensRow("gone"); r.Summary != "File can't be found: preneed_gone.yaml" {
		t.Errorf("gone's row: %+v", r)
	}
	// The one red, as drawn (rgb(180, 18, 46): --err), on its row's line.
	var color string
	e.js(`(() => { const x = document.querySelector("[data-item=gone][data-file-error] small.errtext"); return x ? getComputedStyle(x).color : ""; })()`, &color)
	if color != "rgb(180, 18, 46)" {
		t.Errorf("gone's line is %q, not the file's red", color)
	}
	e.ruleCheck("a missing file on the list")
	p := e.sensPage("gone")
	if !strings.Contains(p.Note, "File can't be found: preneed_gone.yaml. The run stops on it") {
		t.Errorf("gone's note: %q", p.Note)
	}
	for _, r := range p.Pages {
		if r[0] == "product:preneed" && r[1] != "File can't be found: preneed_gone.yaml" {
			t.Errorf("preneed's row: %v", r)
		}
	}
	e.js(`getComputedStyle(document.querySelector("[data-page='product:preneed'][data-file-error] .val")).color`, &color)
	if color != "rgb(180, 18, 46)" {
		t.Errorf("preneed's row is %q, not the file's red", color)
	}
	if p.Nothing {
		t.Error(`"Changes nothing yet." beside the missing file`)
	}
	e.ruleCheck("a missing file on its page")
	e.kitShot("SN3b_missing_file")

	// The file does not read.
	os.WriteFile(sens, append(raw, []byte("bogus_key: 1\n")...), 0o644)
	note := func() string {
		e.wait(`!!document.getElementById("sens-unread")`)
		var text string
		e.js(`[...document.querySelectorAll("#page-notes .note")].map((n) => n.textContent).join(" | ") + " #" + document.querySelectorAll("#page-notes .note").length`, &text)
		return text
	}
	e.open("/sensitivities/all")
	if n := note(); !strings.HasPrefix(n, "Sensitivities file can't be read") || !strings.HasSuffix(n, "#1") {
		t.Errorf("list: %q", n)
	}
	var empty bool
	e.js(`!!document.getElementById("sens-empty")`, &empty)
	if empty {
		t.Error("the list says there are none")
	}
	e.ruleCheck("an unreadable file on the list")
	e.kitShot("SN3b_unreadable_list")
	e.open("/sensitivity/mort_up_10")
	if n := note(); !strings.HasPrefix(n, "Sensitivities file can't be read") || strings.Contains(n, "no sensitivity") {
		t.Errorf("page: %q", n)
	}
	e.open("/sensitivities/new")
	if n := note(); !strings.HasPrefix(n, "Sensitivities file can't be read") {
		t.Errorf("New: %q", n)
	}
	e.ruleCheck("an unreadable file on New sensitivity")
	e.click("#main", "Create")
	e.wait(`!!document.getElementById("sens-unread") && location.hash === "#/sensitivities/new"`)
	if after, _ := os.ReadFile(sens); !strings.Contains(string(after), "bogus_key") {
		t.Error("the file was rewritten")
	}
	e.noErrors("file problems")
}
