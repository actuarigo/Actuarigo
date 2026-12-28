//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The guaranteed minimum rate's row on an FDA's Crediting page, which a
// table may give.
const act378Floor = `[data-crediting="account_value.crediting"] [data-part="floor"]`

// act378Hold keeps the server's answer to a picked table back until
// act378Release.
func (e *env) act378Hold() {
	e.t.Helper()
	e.js(`(() => { const f = window.fetch, held = new Promise((r) => { window.__release = r; });
		window.fetch = async (...a) => { if (a[0] === "/api/tables/pick") await held; return f(...a); }; return true; })()`, nil)
}

func (e *env) act378Release() {
	e.t.Helper()
	e.js(`(window.__release(), new Promise((r) => setTimeout(() => r(true), 600)))`, nil)
}

// act378PickHeld picks a table outside the model on the FDA's Crediting
// page, its answer kept back; the file picked.
func (e *env) act378PickHeld() string {
	e.t.Helper()
	picked := filepath.Join(filepath.Dir(e.td), "act355.csv")
	writeTo(e.t, picked, act355BySex)
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector('` + act378Floor + `')`)
	e.act378Hold()
	e.act355Pick(act378Floor, picked)
	e.wait(`!document.querySelector("dialog[open]")`)
	return picked
}

const act378Copying = `document.getElementById("btnSave").textContent === "Copying…"`

// leaveBy answers the question asked on leaving with the button label.
func (e *env) leaveBy(label string) {
	e.t.Helper()
	e.wait(`!!document.querySelector("dialog[open] .dfoot button")`)
	e.click("dialog[open] .dfoot", label)
}

// ACT-378: a table still being copied is its own page's. The page asks
// before it is left; once left, the next page's Save does not wait for it, and
// its late answer marks, draws and says nothing there.
func TestPendingPickIsItsPages(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	fda := e.readFile("liability_assumptions_fda.yaml")
	e.act378PickHeld()
	e.js(`(location.hash = "#/product/endowment/lapse", true)`, nil)
	e.leaveBy("Discard")
	const basis = `document.querySelector("#main") && location.hash === "#/product/endowment/lapse" && !!document.querySelector("#page-foot #btnSave")`
	e.wait(basis)
	e.quietPage()
	// The next page saves at once.
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(`[...document.querySelectorAll(".toast")].some((x) => x.textContent.startsWith("Saved"))`)
	e.js(`(document.querySelectorAll(".toast").forEach((x) => x.remove()), true)`, nil)
	e.act378Release()
	var after struct {
		Unsaved bool
		Said    string
	}
	e.js(`({ Unsaved: !document.getElementById("unsaved").classList.contains("hidden"), Said: [...document.querySelectorAll(".toast, #banners *")].map((x) => x.textContent).join("|") })`, &after)
	if after.Unsaved || after.Said != "" {
		t.Errorf("a late answer on the next page: %+v", after)
	}
	if e.readFile("liability_assumptions_fda.yaml") != fda {
		t.Error("the page left was written")
	}
	if _, err := os.Stat(filepath.Join(e.td, "tables", "act355.csv")); err != nil {
		t.Errorf("the copy: %v", err)
	}
	e.noErrors("a pending pick, its page left")
}

// Save reads Copying… while it waits. A section opened meanwhile stops it and
// says so; the table still lands, and the next Save writes it.
func TestSaveSaysItWaits(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	e.act378PickHeld()
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(act378Copying + ` && document.getElementById("btnSave").disabled`)
	e.js(`(location.hash = "#/product/fda/lapse", true)`, nil)
	e.wait(`document.getElementById("banners").textContent.includes("the table was still being copied into the model. Save again.")`)
	e.wait(`!(` + act378Copying + `) && !document.getElementById("btnSave").disabled`)
	e.act378Release()
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	var saved bool
	if e.js(saveClick, &saved); !saved || !strings.Contains(e.readFile("liability_assumptions_fda.yaml"), "tables/act355.csv") {
		t.Errorf("the next save: %v %s", saved, e.banners())
	}
}

// Save chosen in the question on leaving waits too, and does not hold the
// user: another link asks again, and Discard leaves.
func TestLeaveWhilePickPending(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	before := e.readFile("liability_assumptions_fda.yaml")
	e.act378PickHeld()
	e.js(`(location.hash = "#/liabilities/products", true)`, nil)
	e.leaveBy("Save")
	e.wait(act378Copying)
	e.js(`(location.hash = "#/assets/portfolios", true)`, nil)
	e.leaveBy("Discard")
	e.wait(`location.hash === "#/assets/portfolios" && !/^Opening/.test(document.getElementById("main").textContent)`)
	e.act378Release()
	if !e.has("#unsaved.hidden") || e.readFile("liability_assumptions_fda.yaml") != before {
		t.Error("the page left was saved, or the next one marked")
	}
}

// A control that writes at once does not wait for a table being copied, nor
// stop when it is refused or the wait ends.
func TestImmediateWriteIgnoresPick(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	e.act378PickHeld()
	e.js(`(document.getElementById("btnSave").click(), true)`, nil) // the page's save waits first
	e.wait(act378Copying)
	e.js(`import("./shell.js").then((m) => { window.__wrote = 0; m.shell.queueSave(async () => { window.__wrote++; }); return true; })`, nil)
	e.js(`(location.hash = "#/product/fda/lapse", true)`, nil) // the wait ends: the page's save alone stops
	e.wait(`window.__wrote === 1 && document.getElementById("banners").textContent.includes("Not saved:")`)
	e.js(`import("./shell.js").then((m) => m.shell.queueSave(async () => { window.__wrote++; return true; }))`, nil) // the pick still pending
	e.wait(`window.__wrote === 2`)

	// A choice kept in the statements' file, on a page whose table is then
	// refused: written while the table is still being copied.
	l := newEnvWith(t, act355Projection)
	act355Pages[0].setUp(t, l) // the loans line
	text := filepath.Join(filepath.Dir(l.td), "act355.txt")
	writeTo(t, text, act355BySex)
	l.open("/product/act355_loans/loans")
	l.wait(`!!document.querySelector("#loan-statements-asset") && !!document.querySelector("[data-loan-rate]")`)
	l.act378Hold()
	l.act355Pick("[data-loan-rate]", text)
	l.wait(`!document.querySelector("dialog[open]")`)
	l.clickSel("#loan-statements-asset")
	waitFor(t, func() bool { return strings.Contains(l.readFile("financials.yaml"), "policy_loans: asset") })
	l.act378Release()
	l.wait(`document.getElementById("banners").textContent.includes("act355.txt was not added")`)
	l.wait(`!document.querySelector("[data-loan-statements]").textContent.includes("Saving…")`)
}

// Discard forgets the table being copied: switching the model asks once.
func TestDiscardForgetsPick(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	e.act378PickHeld()
	e.js(`(import("./shell.js").then(async (m) => { window.__may = await m.shell.mayLeave(); location.hash = "#/home"; }), true)`, nil)
	e.leaveBy("Discard")
	e.wait(`window.__may === true && location.hash === "#/home" && !!document.getElementById("home-new-projection")`)
	if e.has("dialog[open]") {
		t.Error("asked again after Discard")
	}
}

// On a page with no Save, whose fields write as they are set, Save in the
// question on leaving waits for the table, lets it be written, and leaves.
func TestLeaveAutosavePageWithPick(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	picked := filepath.Join(filepath.Dir(e.td), "act355.csv")
	writeTo(t, picked, "sex,value\nM,100000\nF,120000\n")
	e.open("/product/ul/balances")
	const face = `[data-inforce-key="face"]`
	e.wait(`!!document.querySelector('` + face + `')`)
	e.js(`import("./shell.js").then((m) => (m.shell.setSave(null), true))`, nil)
	e.act378Hold()
	e.act355Pick(face, picked)
	e.wait(`!document.querySelector("dialog[open]")`)
	e.js(`(location.hash = "#/liabilities/products", true)`, nil)
	e.leaveBy("Save")
	e.act378Release()
	e.wait(`location.hash === "#/liabilities/products"`)
	waitFor(t, func() bool { return strings.Contains(e.readFile("inforce/actuarigo_ul.yaml"), "../tables/act355.csv") })
	if e.has("dialog[open]") {
		t.Error("asked again")
	}
}

// Ctrl+S (Cmd+S on a Mac) on a page whose only change is the table being
// copied waits for it and saves.
func TestSaveKeyWaitsForPick(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	e.act378PickHeld()
	e.modKey("s")
	e.wait(act378Copying)
	e.act378Release()
	waitFor(t, func() bool {
		return strings.Contains(e.readFile("liability_assumptions_fda.yaml"), "tables/act355.csv")
	})
}

// Every way a page is saved waits for the table: Done and Save as… on a
// file's own page, and Run.
func TestEverySaveWaitsForPick(t *testing.T) {
	const field = `[id="field-mortality.table"]`
	for _, by := range []string{"Done", "Save as…"} {
		t.Run(by, func(t *testing.T) {
			e := newEnv(t)
			picked := filepath.Join(filepath.Dir(e.td), "act355.csv")
			writeTo(t, picked, e.readFile("../tables/USA_Mortality/2015_preneed_basic_alb.csv"))
			writeTo(t, filepath.Join(e.td, "act378_template.yaml"), "format_version: 2\nmortality:\n  table: ../tables/USA_Mortality/2012_iam_period_anb.csv\n")
			e.open("/doc/liability/" + enc(filepath.Join(e.td, "act378_template.yaml")) + "?template=1")
			e.wait(`!!document.querySelector('` + field + `') && !document.getElementById("btnDone").classList.contains("hidden")`)
			e.js(`document.querySelector("#advSwitch input").click()`, nil)
			e.wait(`[...document.querySelectorAll("button")].some((b) => b.textContent === "Save as…")`)
			e.act378Hold()
			e.act378PickIn(field, picked)
			if by == "Done" {
				e.js(`(document.getElementById("btnDone").click(), true)`, nil)
			} else {
				e.js(`([...document.querySelectorAll("button")].find((b) => b.textContent === "Save as…").click(), true)`, nil)
			}
			e.wait(act378Copying)
			e.act378Release()
			file := "act378_template.yaml"
			if by != "Done" {
				e.wait(`!!document.querySelector("dialog .browser .entry")`)
				e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
				e.wait(`!!document.querySelector("dialog [data-ask-text]")`)
				e.askedText("act378_copy.yaml")
				file = "../act378_copy.yaml" // the folder the picker listed last
			}
			waitFor(t, func() bool {
				raw, _ := os.ReadFile(filepath.Join(e.td, file))
				return strings.Contains(string(raw), "tables/act355.csv")
			})
			e.js(`localStorage.setItem("actuarigo.advanced", "0")`, nil)
		})
	}
	t.Run("Run", func(t *testing.T) {
		e := newEnv(t)
		picked := filepath.Join(filepath.Dir(e.td), "act355.csv")
		writeTo(t, picked, "projection_year,value\n1,0.05\n2,0.04\n")
		e.projectionSection("", "assets")
		e.clickSel(`[data-income="nier"]`)
		e.wait(`!!document.querySelector("#field-nier .src")`)
		e.act378Hold()
		e.act378PickIn("#field-nier", picked)
		e.projOn("summary", "proj-run")
		e.js(`(document.getElementById("proj-run").click(), true)`, nil)
		e.wait(act378Copying)
		if strings.Contains(e.readFile("financials.yaml"), "act355") {
			t.Error("saved before the table was in")
		}
		e.act378Release()
		waitFor(t, func() bool { return strings.Contains(e.readFile("financials.yaml"), "tables/act355.csv") })
	})
}

// act378PickIn picks the file at path in the row sel: its Table… menu, or its
// Browse button.
func (e *env) act378PickIn(sel, path string) {
	e.t.Helper()
	if e.has(sel + " .src") {
		e.act355Pick(sel, path)
	} else {
		e.js(`([...document.querySelectorAll(`+jsString(sel+" button")+`)].find((b) => b.textContent === "Browse").click(), true)`, nil)
		e.pickPath(path)
	}
	e.wait(`!document.querySelector("dialog[open]")`)
}

// A table refused for what it is (not a CSV, too large) is said in amber, with
// what the field still uses; one that cannot be found is red (owner,
// 2026-12-23). The banner stays until it is dismissed.
func TestRefusedTableBanner(t *testing.T) {
	e := newEnvWith(t, act355Projection)
	e.importLapseTable(e.writeTable("act378_lapse.csv", "policy_year,rate\n1,0.09\n"))
	const field = `[data-rate-table="lapse.rates_table"]`
	out := filepath.Dir(e.td)
	text, big, gone := filepath.Join(out, "rates_2026.txt"), filepath.Join(out, "big.csv"), filepath.Join(out, "gone.csv")
	for _, p := range []string{text, big, gone} {
		writeTo(t, p, "policy_year,rate\n1,0.05\n")
	}
	if err := os.Truncate(big, yamlx.MaxTableBytes+1); err != nil {
		t.Fatal(err)
	}
	var name string
	e.js(`document.querySelector('`+field+`').closest(".row").querySelector(".lbl > span").textContent`, &name)
	kept := " " + name + " still uses act378_lapse.csv."
	for _, c := range []struct{ file, class, want string }{
		{text, "warn", "rates_2026.txt was not added: it is not a CSV file." + kept},
		{big, "warn", "big.csv was not added: it is larger than 100 MB, the most a table may be." + kept},
		{gone, "bad", "gone.csv was not added: it cannot be found or read."},
	} {
		e.act378Hold()
		e.act355Pick(field, c.file)
		e.wait(`!document.querySelector("dialog[open]")`)
		if c.file == gone { // between the pick and its reading
			if err := os.Remove(gone); err != nil {
				t.Fatal(err)
			}
		}
		e.act378Release()
		e.wait(`document.querySelector("#banners .banner strong")?.textContent.startsWith(` + jsString(filepath.Base(c.file)) + `)`)
		var got struct {
			Class, Text string
			Banners     int
		}
		e.js(`(() => { const b = document.querySelectorAll("#banners .banner"); return { Class: b[0].className, Text: b[0].querySelector("strong").textContent, Banners: b.length }; })()`, &got)
		if got.Class != "banner "+c.class || got.Text != c.want || got.Banners != 1 {
			t.Errorf("%s: %+v, want %s %q", filepath.Base(c.file), got, c.class, c.want)
		}
		e.clickSel("#banners .banner .x")
	}
	if !e.has("#unsaved.hidden") {
		t.Error("a refused table changed the page")
	}

	// A field with no table: only why it was not added.
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector('` + act378Floor + `')`)
	e.act378Hold()
	e.act355Pick(act378Floor, text)
	e.act378Release()
	e.wait(`document.querySelector("#banners .banner.warn strong")?.textContent === "rates_2026.txt was not added: it is not a CSV file."`)
}
