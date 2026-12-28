//go:build e2e

package e2e

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// act421HoldPath keeps the server's answers to requests for path back until
// window.__let(). window.__held is how many wait.
func (e *env) act421HoldPath(path string) {
	e.t.Helper()
	e.js(`(() => { const f = window.fetch, waiting = []; let open = false; window.__held = 0;
		window.__let = () => { open = true; waiting.splice(0).forEach((r) => r()); return true; };
		window.fetch = async (...a) => { if (String(a[0]).startsWith(`+jsString(path)+`) && !open) { window.__held++; await new Promise((r) => waiting.push(r)); } return f(...a); };
		return true; })()`, nil)
}

// act421CreditedRate opens the FDA's Crediting page and picks a column another
// field reads for the current credited rate, read for both.
func (e *env) act421CreditedRate() {
	e.t.Helper()
	const col = `.kmenu button[data-value="inforce:issue_age"]`
	e.clickSel(`[data-part="stub"] .src`)
	e.wait(`!!document.querySelector('` + col + `')`)
	e.clickSel(col)
	e.click("dialog[open] .dfoot", "Read it for both")
}

func (e *env) act421OpenCrediting() {
	e.t.Helper()
	e.open("/product/fda/crediting")
	e.wait(`!!document.querySelector('[data-part="stub"] .src')`)
	e.quietPage()
}

// Save asked for while the in-force file is being looked at for a column just
// picked, before the column's own write: both are made, whichever was asked
// for first.
func TestSaveBeforeColumnIsWritten(t *testing.T) {
	e := newEnv(t)
	e.act421OpenCrediting()
	e.act421HoldPath("/api/layouts/sniff")
	e.act421CreditedRate()
	e.wait(`window.__held > 0`)
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "s", ctrlKey: true, bubbles: true, cancelable: true })), true)`, nil)
	e.wait(act421Copying)
	e.js(`window.__let()`, nil)
	e.wait(`!(` + act421Copying + `) && document.getElementById("unsaved").classList.contains("hidden")`)
	shown := e.act421Page()
	if !slices.Contains(shown, "Current credited rate [inforce] issue_age") {
		t.Errorf("the page shows\n%s", strings.Join(shown, "\n"))
	}
	e.open("/home")
	e.act421OpenCrediting()
	if saved := e.act421Page(); !slices.Equal(saved, shown) {
		t.Errorf("the page showed\n%s\nthe file holds\n%s", strings.Join(shown, "\n"), strings.Join(saved, "\n"))
	}
	e.noErrors("a save before a column's write")
}

// act421Answer answers the question a column asks as it is picked ("": it asks
// none).
func (e *env) act421Answer(answer string) {
	e.t.Helper()
	if answer == "" {
		return
	}
	e.click("dialog[open] .dfoot", answer)
	e.wait(`![...document.querySelectorAll("dialog[open] .dfoot button")].some((b) => b.textContent === ` + jsString(answer) + `)`)
}

// Another table picked from a table's page, its copy on its way while the page
// is opened again: with a cell typed there the pick is not used, and that is
// said; with nothing typed, the page shows the table picked.
func TestAnotherTablePickedLate(t *testing.T) {
	for _, typed := range []bool{true, false} {
		t.Run(map[bool]string{true: "cell typed", false: "nothing typed"}[typed], func(t *testing.T) {
			e := termLapseCSV(t)
			picked := filepath.Join(filepath.Dir(e.td), "act421_other.csv")
			writeTo(t, picked, "policy_year,rate\n1,0.21\n2,0.22\n")
			section := func(id, route string) {
				e.js(`(location.hash = `+jsString("#"+route)+`, true)`, nil)
				e.wait(`document.querySelector("#main .kpage")?.dataset.section === ` + jsString(id))
			}
			e.open(lapsePage)
			e.wait(`!!document.querySelector("` + act348Cell + `")`)
			e.act421HoldPath("/api/tables/pick")
			e.clickSel("#main [data-table-file] [data-table-pick]")
			e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
			e.clickSel(".kbrowser [data-browser-browse]")
			e.pickPath(picked)
			e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
			section("mortality", "/product/term/mortality")
			section("lapse", lapsePage)
			e.wait(`!!document.querySelector("` + act348Cell + `")`)
			if typed {
				e.typeIn(act348Cell, "0.33")
			}
			e.js(`window.__let()`, nil)
			e.wait(`import("./picker.js").then((m) => !m.pickPending())`)
			e.quietPage()
			var name, cell string
			e.js(`document.querySelector("[data-table-name]").textContent`, &name)
			e.js(`document.querySelector("`+act348Cell+`").value`, &cell)
			wantName, wantCell := "act421_other.csv", "0.21"
			if typed {
				wantName, wantCell = "lapse.csv", "0.33"
				if !strings.Contains(e.banners(), "so the pick was not used") {
					t.Errorf("nothing says the pick was not used: %q", e.banners())
				}
			}
			if name != wantName || cell != wantCell {
				t.Errorf("the page shows %s, %s; want %s, %s", name, cell, wantName, wantCell)
			}
			var ok bool
			if e.js(saveClick, &ok); !ok {
				t.Fatalf("not saved: %s", e.banners())
			}
			model := e.readFile("liability_assumptions_term.yaml")
			if strings.Contains(model, "act421_other.csv") == typed {
				t.Errorf("the model names the table picked: %v", !typed)
			}
			if typed != strings.Contains(e.readFile("lapse.csv"), "1,0.33") {
				t.Errorf("lapse.csv holds:\n%s", e.readFile("lapse.csv"))
			}
			if got := e.readFile("tables/act421_other.csv"); !strings.Contains(got, "1,0.21") {
				t.Errorf("the table picked was changed:\n%s", got)
			}
			e.noErrors("another table picked")
		})
	}
}

// A pick given up whose write the server then makes: the page shows what the
// file holds, and what was said of it is true.
func TestGivenUpColumnIsWrittenAnyway(t *testing.T) {
	e := newEnv(t)
	e.act421OpenCrediting()
	e.js(`import("./picker.js").then((m) => { Object.assign(m.holdLimit, { ms: 2000, note: 300 }); return true; })`, nil)
	e.act421HoldPath("/api/layouts/save")
	e.act421CreditedRate()
	e.wait(`window.__held > 0`)
	e.js(`(document.querySelector("#advSwitch input, #advSwitch button, #advSwitch").click(), true)`, nil)
	e.wait(`/after .* minutes/.test(document.getElementById("banners").textContent)`)
	said := e.banners()
	e.js(`window.__let()`, nil)
	e.wait(`[...document.querySelectorAll('[data-part="stub"] .num')].some((n) => n.dataset.source === "inforce")`)
	e.quietPage()
	shown := e.act421Page()
	e.js(`import("./shell.js").then((m) => { m.shell.setDirty(false); return true; })`, nil)
	e.open("/home")
	e.act421OpenCrediting()
	saved := e.act421Page()
	if !slices.Equal(saved, shown) {
		t.Errorf("the page showed\n%s\nthe file holds\n%s", strings.Join(shown, "\n"), strings.Join(saved, "\n"))
	}
	if !slices.Contains(saved, "Current credited rate [inforce] issue_age") {
		t.Errorf("the file has not the column:\n%s", strings.Join(saved, "\n"))
	}
	if strings.Contains(said, "not used") || !strings.Contains(said, "no longer waits for it") {
		t.Errorf("the file has the pick, and the page said: %s", said)
	}
}

// A redraw held after one that was not needed any more is bounded as well.
func TestHeldRedrawKeepsItsLimit(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	var drawn int
	e.js(`(async () => {
		const m = await import("./picker.js"), wait = (ms) => new Promise((r) => setTimeout(r, ms));
		Object.assign(m.holdLimit, { ms: 400 });
		let n = 0;
		const redraw = m.heldDraw(() => { n++; }, () => true);
		m.readingColumn(() => new Promise(() => {}));
		redraw(); redraw.drop();
		await wait(800);
		redraw();
		await wait(1500);
		return n; })()`, &drawn)
	if drawn != 1 {
		t.Errorf("drawn %d times, want once, at the limit", drawn)
	}
}

// A column refused while Save waits for it: that nothing was saved is said,
// another banner on the page or not.
func TestColumnRefusedUnderAnotherBanner(t *testing.T) {
	e := newEnv(t)
	e.act421Open()
	e.js(`import("./shell.js").then((m) => { m.shell.banner("info", "Another matter.", []); return true; })`, nil)
	e.act421Pick("column", "female")
	e.js(`(document.getElementById("btnSave").click(), true)`, nil)
	e.wait(act421Copying)
	e.js(`(window.__refuse = "The column cannot be read.", true)`, nil)
	e.act378Release()
	e.wait(`!(` + act421Copying + `)`)
	if s := e.act421Saved(); s != "" {
		t.Errorf("saved:%s", s)
	}
	if !strings.Contains(e.banners(), "Not saved:") {
		t.Errorf("nothing says it was not saved: %q", e.banners())
	}
}
