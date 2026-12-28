//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A table or a column picked for one row of a varied value is read from the
// server. What is done on the page meanwhile (another row typed, a section
// switched on, which draws the page again, Save) is kept, and what the page
// shows once the pick is in is what is saved.
func TestLatePickKeepsEdits(t *testing.T) {
	const file = "liability_assumptions_fda.yaml"
	const box = `[id="field-lapse.scalar"]`
	const male, female = box + ` [data-branch="male"]`, box + ` [data-branch="female"]`
	for _, pick := range []string{"table", "column"} {
		for _, c := range []struct {
			name, do, male string
		}{
			{"switched on", "switch", "1"},
			{"typed", "type", "0.888"},
			{"switched on, typed", "switch type", "0.888"},
			{"switched on, typed, saved while it is read", "switch type save", "0.888"},
			{"switched on, another field typed", "switch other", "1"},
			{"another section and back", "away", "1"},
		} {
			t.Run(pick+", "+c.name, func(t *testing.T) {
				e := newEnv(t)
				writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "\nlapse:\n", "\nlapse:\n  scalar: [{sex: M, value: 1}, {sex: F, value: 1}]\n", 1))
				table := filepath.Join(filepath.Dir(e.td), "late.csv")
				writeTo(t, table, "sex,value\nM,0.7\nF,0.6\n")
				e.open("/product/fda/lapse")
				e.wait(`!!document.querySelector('` + box + ` [data-varied-toggle]')`)
				e.clickSel(box + " [data-varied-toggle]")
				e.wait(`!!document.querySelector('` + male + ` input') && !!document.querySelector('` + female + ` .src')`)
				e.js(`(() => { const f = window.fetch, held = new Promise((r) => { window.__release = r; });
					window.fetch = async (...a) => { if (a[0] === "/api/tables/pick" || a[0] === "/api/layouts/attribute") { window.__held = true; await held; } return f(...a); }; return true; })()`, nil)
				if pick == "table" {
					e.act355Pick(female, table)
				} else {
					e.srcPick(female, "inforce:account_value")
				}
				e.wait(`window.__held === true && !document.querySelector("dialog[open]")`)
				if strings.Contains(c.do, "switch") {
					e.js(`([...document.querySelectorAll("#main input[type=checkbox]")].find((x) => x.getAttribute("aria-label") === "Shock surrender at an anniversary").click(), true)`, nil)
				}
				if strings.Contains(c.do, "type") {
					e.typeIn(male+" input", "0.888")
				}
				if strings.Contains(c.do, "other") {
					e.typeIn(`[id="field-lapse.additive"] input`, "0.0123")
				}
				if strings.Contains(c.do, "away") {
					e.toSection("mortality")
					e.toSection("lapse")
				}
				if strings.Contains(c.do, "save") {
					e.js(`(document.getElementById("btnSave").click(), true)`, nil)
				}
				e.act378Release()
				source, want := "table", "from_table: tables/late.csv"
				if pick == "column" {
					source, want = "inforce", "from_inforce: "
				}
				// (A row left and drawn again is closed: opened to read it.)
				e.js(`(() => { if (!document.querySelector('`+female+`')) document.querySelector('`+box+` [data-varied-toggle]')?.click(); return true; })()`, nil)
				e.wait(`document.querySelector('` + female + ` .num')?.dataset.source === "` + source + `" && document.querySelector('` + male + ` input')?.value === "` + c.male + `"`)
				if strings.Contains(c.do, "save") {
					e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
				} else {
					var saved bool
					if e.js(saveClick, &saved); !saved {
						t.Fatalf("not saved: %s", e.banners())
					}
				}
				text := e.readFile(file)
				scalar := regexp.MustCompile(`(?m)^  scalar: \[.*\]$`).FindString(text)
				if !strings.Contains(scalar, "value: "+c.male) || !strings.Contains(scalar, want) {
					t.Errorf("the page shows %s and the %s, the file has %q", c.male, pick, scalar)
				}
				if strings.Contains(c.do, "switch") && !strings.Contains(text, "skew_by_policy_year") {
					t.Error("the section switched on is not in the file")
				}
				if strings.Contains(c.do, "other") && !strings.Contains(text, "additive: 0.0123") {
					t.Error("the other field typed is not in the file")
				}
				e.noErrors("a late pick")
			})
		}
	}
}

// A column still being read as its page is left is nobody's: the next page is
// not marked unsaved. The page asks before it is left, as for a table.
func TestLateColumnAfterLeaving(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/lapse")
	const field = `[id="field-lapse.additive"]`
	e.wait(`!!document.querySelector('` + field + ` .src')`)
	e.js(`(() => { const f = window.fetch, held = new Promise((r) => { window.__release = r; });
		window.fetch = async (...a) => { if (a[0] === "/api/layouts/attribute") { window.__held = true; await held; } return f(...a); }; return true; })()`, nil)
	e.srcPick(field, "inforce:account_value")
	e.wait(`window.__held === true`)
	e.js(`import("./shell.js").then((m) => { m.shell.mayLeave().then((ok) => { if (ok) location.hash = "#/product/term/lapse"; }); return true; })`, nil)
	e.js(`(window.__release(), true)`, nil) // the column's own write is waited for, then the page asks
	e.leaveBy("Discard")
	e.wait(`location.hash === "#/product/term/lapse" && !!document.querySelector("#page-foot #btnSave")`)
	e.quietPage()
	if !e.has("#unsaved.hidden") {
		t.Error("a column picked on the page left marks the next one")
	}
}
