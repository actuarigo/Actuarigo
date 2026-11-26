//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// AC2a: asset classes work like products: Assets › Asset classes and
// assumptions (a card per class), New asset class, the class page with its
// index of the type's sections only, the old portfolio sections' routes,
// overrides mode on a class whose file extends another.

// newClassesEnv is a server on a copy of the coverage starter as it ships
// (testdata/examples_legacy/assets_coverage/, its tables beside it): five classes,
// bonds, a CML, a CMBS, a CLO and an ABS, in portfolio coverage.
func newClassesEnv(t *testing.T) (*env, string) {
	t.Helper()
	return newStarterEnv(t, "assets_coverage")
}

// newStarterEnv is a server on a copy of the starter example in
// testdata/examples_legacy/<folder> as it ships, its tables beside it, its run
// writing to the test's folder.
func newStarterEnv(t *testing.T, folder string) (*env, string) {
	t.Helper()
	parallel(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "testdata", "examples_legacy", folder)
	copyExcept(t, filepath.Join("../../..", "testdata", "examples_legacy", folder), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	run, _ := os.ReadFile(filepath.Join(model, "run.yaml"))
	run = []byte(strings.Replace(string(run), "out: ../../../output/starter_"+folder, "out: "+filepath.Join(dir, "out"), 1))
	os.WriteFile(filepath.Join(model, "e2e_run.yaml"), run, 0o644)
	return startStarter(t, model), model
}

// startStarter is a server and a tab of their own on a starter example
// newStarterEnv copied (a fresh env on the files as they are now).
func startStarter(t *testing.T, model string) *env {
	t.Helper()
	dir := filepath.Dir(filepath.Dir(filepath.Dir(model)))
	runFile := filepath.Join(model, "e2e_run.yaml")
	return startServer(t, needChrome(t), model, userDirs{config: filepath.Join(dir, "config"), home: dir}, nil, func(s *gui.Server) { s.OpenRunFile(runFile) })
}

// railNames are the class page's index entries' text, whole.
func (e *env) railNames() []string {
	var out []string
	e.js(`[...document.querySelectorAll("#rail [data-section]")].map((a) => a.textContent.trim())`, &out)
	return out
}

func TestAssetClassPages(t *testing.T) {
	e, model := newClassesEnv(t)

	// 1. The class list: one card per class, its name and its type.
	e.open("/assets/classes")
	e.wait(`document.querySelectorAll(".pcard[data-class]").length === 5`)
	var cards [][2]string
	e.js(`[...document.querySelectorAll(".pcard[data-class]")].map((c) => [c.querySelector(".title a").textContent, c.querySelector(".ptype").textContent])`, &cards)
	want := [][2]string{{"Bonds", "Bonds"}, {"Commercial mortgage loans", "Commercial mortgage loans"}, {"CMBS tranches", "CMBS"}, {"CLO tranches", "CLO"}, {"ABS tranches", "ABS"}}
	if len(cards) != len(want) {
		t.Fatalf("cards %v", cards)
	}
	for i, w := range want {
		if cards[i] != w {
			t.Errorf("card %d: %v, want %v", i, cards[i], w)
		}
	}
	e.fullShot("ac2a_class_list")

	// 2. The CML index: exactly the overview's eight sections, names only.
	e.open("/asset/Commercial%20mortgage%20loans")
	e.wait(`location.hash === "#/asset/Commercial%20mortgage%20loans/holdings" && document.querySelectorAll("#rail [data-section]").length > 0 && !!document.getElementById("class-file")`)
	if got := strings.Join(e.railNames(), "|"); got != "Holdings|Current balances|Classification|Principal|Coupon|Prepayments|Credit|Investment expenses" {
		t.Errorf("the CML index %q", got)
	}
	var head struct {
		Name, Type, Crumb, Title string
	}
	e.js(`(() => ({ Name: document.querySelector("#rail .product b").textContent, Type: document.querySelector("#rail .product span").textContent,
		Crumb: document.getElementById("page-crumb").textContent, Title: document.getElementById("page-title").textContent }))()`, &head)
	if head.Name != "Commercial mortgage loans" || head.Type != "Commercial mortgage loans" || head.Crumb != "Commercial mortgage loans › Holdings" || head.Title != "Holdings" {
		t.Errorf("the class page's header: %+v", head)
	}
	e.fullShot("ac2a_cml_holdings")

	// A bond class's index has Calls and no Prepayments.
	e.open("/asset/Bonds/calls")
	e.wait(`location.hash === "#/asset/Bonds/calls" && document.getElementById("page-title").textContent === "Calls"`)
	bonds := e.railNames()
	if !slices.Contains(bonds, "Calls") || slices.Contains(bonds, "Prepayments") {
		t.Errorf("the bond index %v", bonds)
	}
	// Credit: the default multiplier is the standard source field with By
	// projection year in its menu; the holdings' own rate is "Own default
	// rate"; Default survival is a read-only row, no source menu.
	e.open("/asset/Bonds/credit")
	e.wait(`!!document.querySelector('[id="field-defaults.scalar_by_projection_year"] .src') && !!document.getElementById("inforce-default_survival")`)
	e.clickSel(`[id="field-defaults.scalar_by_projection_year"] .src`)
	e.wait(`!!document.querySelector(".kmenu")`)
	var credit struct {
		Menu     string   `json:"menu"`
		Blank    string   `json:"blank"`
		Ordered  bool     `json:"ordered"`
		Labels   []string `json:"labels"`
		ReadOnly bool     `json:"readonly"`
	}
	e.js(`(() => ({ menu: document.querySelector(".kmenu").textContent, blank: (() => { const n = document.querySelector('[id="field-defaults.scalar_by_projection_year"] .num'); const i = n.querySelector("input"); return n.textContent + " " + (i ? i.placeholder + " " + i.value : ""); })(),
		ordered: !!(document.querySelector('[id="field-defaults.rate"]').compareDocumentPosition(document.getElementById("inforce-default_rate")) & Node.DOCUMENT_POSITION_FOLLOWING),
		labels: [...document.querySelectorAll("#main .row .lbl > span:first-child, #main .row .lbl .fname")].map((x) => x.textContent),
		readonly: !document.querySelector("#inforce-default_survival .src") && document.getElementById("inforce-default_survival").classList.contains("dim") }))()`, &credit)
	if strings.Contains(credit.Menu, "By projection year") || strings.Contains(credit.Menu, "By policy year") || !strings.Contains(credit.Menu, "Table…") {
		t.Errorf("the default multiplier's menu %q", credit.Menu)
	}
	if !strings.Contains(credit.Blank, "× 1") {
		t.Errorf("the default multiplier's blank reads %q, want the declared unit multiplier", credit.Blank)
	}
	// D12: the class's rate, then the record's own.
	if !credit.Ordered || !slices.Contains(credit.Labels, "Own default rate") || !credit.ReadOnly {
		t.Errorf("Credit: labels %v (Default rate, then Own default rate), default survival read-only %v", credit.Labels, credit.ReadOnly)
	}
	e.fullShot("ac2a_bonds_credit")
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)

	// D12: a CML class has no own default rate row; its default survival
	// is the read-only row.
	e.open("/asset/Commercial%20mortgage%20loans/credit")
	e.wait(`!!document.getElementById("inforce-default_survival") && !!document.querySelector('[id="field-defaults.rate"]')`)
	var cml []string
	e.js(`[...document.querySelectorAll("#main .row .lbl > span:first-child, #main .row .lbl .fname")].map((x) => x.textContent)`, &cml)
	var own bool
	e.js(`!!document.getElementById("inforce-default_rate")`, &own)
	if slices.Contains(cml, "Own default rate") || own {
		t.Errorf("CML Credit labels %v: no Own default rate (D12)", cml)
	}

	// The header's "used by": CLO tranches shares its file with the CMBS
	// and ABS classes.
	e.open("/asset/CLO%20tranches/holdings")
	e.wait(`!!document.getElementById("extended-by")`)
	var used string
	e.js(`document.getElementById("extended-by").textContent`, &used)
	if !strings.Contains(used, "CMBS tranches") || !strings.Contains(used, "ABS tranches") || strings.Contains(used, "CLO tranches") {
		t.Errorf("CLO tranches's used by %q", used)
	}

	// 3. The old portfolio sections' routes go to the class pages.
	for _, c := range [][2]string{
		{"/portfolio/coverage/prepayment", "#/asset/Commercial%20mortgage%20loans/prepayments"},
		{"/portfolio/coverage/expenses", "#/asset/Bonds/expenses"},
	} {
		e.open(c[0])
		e.wait(`location.hash === ` + jsString(c[1]) + ` && !!document.getElementById("page-title")`)
	}
	// The portfolio page: Classes, Ratings and defaults, Sales.
	e.open("/portfolio/coverage")
	e.wait(`!!document.getElementById("portfolio-classes") && document.querySelectorAll("#rail [data-section]").length === 3`)
	if got := strings.Join(e.railNames(), "|"); got != "Classes|Ratings and defaults|Sales" {
		t.Errorf("the portfolio index %q", got)
	}
	var rows []string
	e.js(`[...document.querySelectorAll('#portfolio-classes [data-item]')].map((r) => r.dataset.item)`, &rows)
	if strings.Join(rows, "|") != "Bonds|Commercial mortgage loans|CMBS tranches|CLO tranches|ABS tranches" {
		t.Errorf("the portfolio's classes %v", rows)
	}
	e.fullShot("ac2a_portfolio")

	// 4. New asset class: a CML class named with spaces, based on
	// Commercial mortgage loans's file, no holdings file yet; it lands on its Holdings
	// page.
	e.open("/assets/classes")
	e.wait(`!!document.getElementById("new-asset-class")`)
	e.clickSel("#new-asset-class")
	e.wait(`document.querySelectorAll('dialog .kind-opt[data-kind]').length === 7`)
	var kinds []string
	e.js(`[...document.querySelectorAll('dialog .kind-opt .kind-name')].map((k) => k.textContent)`, &kinds)
	if strings.Join(kinds, "|") != "Bonds|Commercial mortgage loans|CMBS|CLO|ABS|Schedule BA debt|External cash flows" {
		t.Errorf("the class types %v", kinds)
	}
	e.fullShot("ac2a_new_class_type")
	// Nothing to refuse: a type with no class offers only blank; a new
	// portfolio starts with a name.
	e.js(`(() => { const r = document.querySelector('dialog .kind-opt[data-kind="clo"] input'); r.click(); r.dispatchEvent(new Event("change")); return true; })()`, nil)
	var starts []string
	e.js(`[...document.querySelector('dialog select[aria-label="Assumptions"]').options].map((o) => o.value)`, &starts)
	if strings.Join(starts, "|") != "blank|copy of…|based on…" {
		t.Errorf("CLO's starts %v: CLO tranches has a file to start from", starts)
	}
	e.js(`(() => { const r = document.querySelector('dialog .kind-opt[data-kind="schedule_ba"] input'); r.click(); r.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.js(`[...document.querySelector('dialog select[aria-label="Assumptions"]').options].map((o) => o.value)`, &starts)
	if strings.Join(starts, "|") != "blank" {
		t.Errorf("Schedule BA's starts %v: no class to start from, so blank only", starts)
	}
	e.js(`(() => { const s = document.querySelector('dialog select[aria-label="Portfolio"]'); s.value = "+ New portfolio"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	var fresh string
	e.js(`document.querySelector('dialog input[aria-label="New portfolio\'s name"]').value`, &fresh)
	if fresh != "portfolio" {
		t.Errorf("the new portfolio's name starts as %q", fresh)
	}
	e.js(`(() => { const s = document.querySelector('dialog select[aria-label="Portfolio"]'); s.value = "coverage"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.js(`(() => { const r = document.querySelector('dialog .kind-opt[data-kind="cml"] input'); r.click(); r.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.typeIn(`dialog input[aria-label="Name"]`, "CML 2025")
	e.fullShot("ac2a_new_class_name")
	e.js(`(() => { const s = document.querySelector('dialog select[aria-label="Assumptions"]'); s.value = "based on…"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`!!document.querySelector('dialog select[aria-label="From class"]')`)
	var from []string
	e.js(`[...document.querySelector('dialog select[aria-label="From class"]').options].map((o) => o.value)`, &from)
	if strings.Join(from, "|") != "Commercial mortgage loans" {
		t.Errorf("based on offers %v: want the CML classes only", from)
	}
	e.fullShot("ac2a_new_class_assumptions")
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	// The holdings file picker: cancelled (none yet).
	e.wait(`!!document.querySelector('dialog input[aria-label="Go to a folder or file"]')`)
	e.fullShot("ac2a_new_class_file")
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click()`, nil)
	e.wait(`location.hash === "#/asset/CML%202025/holdings" && !!document.getElementById("class-file")`)
	if got := strings.Join(e.railNames(), "|"); got != "Holdings|Current balances|Classification|Principal|Coupon|Prepayments|Credit|Investment expenses" {
		t.Errorf("the new class's index %q", got)
	}
	var file string
	e.js(`document.getElementById("class-file").textContent`, &file)
	if !strings.Contains(file, "None") {
		t.Errorf("the File row with no file: %q", file)
	}
	raw, err := os.ReadFile(filepath.Join(model, "assets", "CML_2025_assumptions.yaml"))
	if err != nil || !strings.Contains(string(raw), "extends: mortgage_assumptions.yaml") {
		t.Errorf("the new class's file (%v):\n%s", err, raw)
	}
	proj, _ := os.ReadFile(filepath.Join(model, "projection.yaml"))
	if !strings.Contains(string(proj), "name: CML 2025") || !strings.Contains(string(proj), "type: cml") {
		t.Errorf("the class in the model:\n%s", proj)
	}

	// 5. Overrides mode: an inherited input says "from Base".
	e.open("/asset/CML%202025/prepayments")
	e.wait(`!!document.querySelector('[id="field-prepayment.cpr"] [data-inherited]')`)
	var tag string
	e.js(`document.querySelector('[id="field-prepayment.cpr"] [data-inherited]').textContent`, &tag)
	if tag != "from Base" {
		t.Errorf("the inherited tag %q", tag)
	}
	e.fullShot("ac2a_overrides")
	// The base's page says the new class extends it.
	e.open("/asset/Commercial%20mortgage%20loans/holdings")
	e.wait(`!!document.getElementById("extended-by") && document.getElementById("extended-by").textContent.includes("CML 2025")`)
	e.noErrors("asset class pages")
}
