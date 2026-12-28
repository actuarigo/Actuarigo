//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// act442Shared is the projection with a second line on the FDA's file format, so
// that a column read for the first time asks whose format to change.
const act442Shared = e2eProjection + "  - {name: fda2, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: liability_assumptions_fda.yaml}\n"

// act442Dialogs answers each question a column picked asks: read for both
// fields, the format changed for every product.
func (e *env) act442Dialogs() {
	e.t.Helper()
	e.js(`(async () => { for (let i = 0; i < 12; i++) { const bs = [...document.querySelectorAll("dialog[open] .dfoot button")], b = bs.find((x) => x.textContent === "Read it for both") || bs.find((x) => x.matches(".primary")); if (b) b.click(); await new Promise((r) => setTimeout(r, 100)); } return true; })()`, nil)
}

// act442Saved is what sel shows, on the page and once saved and opened again.
func (e *env) act442Saved(sel, want string) {
	e.t.Helper()
	if got := e.act442Shown(sel); got != want {
		e.t.Errorf("the page shows %q, want %q", got, want)
	}
	if !e.has("#unsaved.hidden") {
		e.act442Save()
	} else {
		e.reload()
		e.wait(`!!document.querySelector("#main .kpage")`)
		e.quietPage()
	}
	if got := e.act442Shown(sel); got != want {
		e.t.Errorf("opened again, the page shows %q, want %q", got, want)
	}
}

// A second pick in an input that ends with nothing (its question canceled, its
// table refused, its column to vary by canceled), and the entry the input is on
// chosen again, are no newer choice: the first pick is in the input, on the
// page and in the file, and nothing is said of it.
func TestPickSurvivesNoNewerChoice(t *testing.T) {
	cancel := func(e *env) {
		e.wait(`!!document.querySelector("dialog[open] .dfoot")`)
		e.click("dialog[open] .dfoot", "Cancel")
		e.wait(`!document.querySelector("dialog[open]")`)
	}
	for _, c := range []struct {
		name, first string
		do          func(t *testing.T, e *env)
	}{
		{"a column canceled", "table", func(_ *testing.T, e *env) { e.srcPick(act421Scale, "inforce:issue_age"); cancel(e) }},
		{"another column canceled", "column", func(_ *testing.T, e *env) { e.srcPick(act421Scale, "inforce:policy_count"); cancel(e) }},
		{"a table refused", "table", func(t *testing.T, e *env) {
			e.js(`(() => { const f = window.fetch; window.fetch = async (...a) => (a[0] === "/api/tables/pick" ? new Response(JSON.stringify({ error: "not read" }), { status: 400 }) : f(...a)); return true; })()`, nil)
			second := filepath.Join(filepath.Dir(e.td), "act442_second.csv")
			writeTo(t, second, act355BySex)
			e.act355Pick(act421Scale, second)
			e.wait(`!document.querySelector("dialog[open]")`)
		}},
		{"the file dialog canceled", "table", func(_ *testing.T, e *env) {
			e.srcPick(act421Scale, "drawer")
			e.wait(`!!document.querySelector(".kbrowser [data-browser-browse]")`)
			e.clickSel(".kbrowser [data-browser-browse]")
			cancel(e)
		}},
		{"Default again", "table", func(_ *testing.T, e *env) { e.srcPick(act421Scale, "default") }},
		{"a column to vary by canceled", "table", func(t *testing.T, e *env) {
			e.srcPick(act421Scale, "more:Varies by…")
			e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by]")`)
			var col string
			e.js(`(() => { const b = [...document.querySelectorAll(".kmenu button")].find((x) => (x.dataset.value || "").startsWith("col:") && !x.disabled); if (b) b.click(); return b ? b.dataset.value : ""; })()`, &col)
			if col == "" {
				t.Fatal("no unused column to vary by")
			}
			cancel(e)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, act442Shared)
			act442Column(t, e, "modelpoints_fda.csv")
			e.open("/product/fda/lapse")
			e.act442Pick(c.first, act421Scale, act355BySex)
			c.do(t, e)
			e.act378Release()
			e.act421Landed()
			for _, n := range e.act421Notes() {
				if strings.Contains(n, "not used") {
					t.Errorf("the page says %q", n)
				}
			}
			e.act442Saved(act421Scale, map[string]string{"table": "table tables/act442_late.csv", "column": "inforce issue_age"}[c.first])
			e.noErrors("a first pick kept")
		})
	}
}

// act442Column adds a column nothing reads to an in-force file of the model.
func act442Column(t *testing.T, e *env, file string) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(e.readFile(file), "\n"), "\n")
	for i := range lines {
		add := ",A"
		if i == 0 {
			add = ",CHANNEL"
		}
		lines[i] = strings.TrimRight(lines[i], "\r") + add
	}
	writeTo(t, filepath.Join(e.td, file), strings.Join(lines, "\n")+"\n")
}

// Two columns picked in one input, the first answered last: the second is in
// the input.
func TestLaterColumnWins(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/lapse")
	e.wait(`!!document.querySelector(` + jsString(act421Scale+" .src") + `)`)
	e.act421Hold()
	e.js(`(() => { const f = window.fetch; let n = 0, first; window.__first = () => first(); window.fetch = async (...a) => { if (a[0] === "/api/layouts/attribute" && ++n === 1) { const r = await f(...a); await new Promise((r) => { first = r; }); return r; } return f(...a); }; return true; })()`, nil)
	for _, col := range []string{"issue_age", "policy_count"} {
		e.srcPick(act421Scale, "inforce:"+col)
		e.act442Dialogs()
	}
	e.act378Release()
	e.js(`(window.__first(), true)`, nil)
	e.act421Landed()
	if notes := e.act421Notes(); len(notes) > 0 {
		t.Errorf("the page says %q", notes)
	}
	e.act442Saved(act421Scale, "inforce policy_count")
	e.noErrors("two columns in one input")
}

// A choice made in another input leaves a pick alone: both are saved.
func TestChoiceElsewhereLeavesPick(t *testing.T) {
	for _, kind := range []string{"table", "column"} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			e.open("/product/fda/lapse")
			e.act442Pick(kind, act421Scale, act355BySex)
			e.srcPick(act421Additive, "more:Varies by…")
			e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
			e.clickSel(`.kmenu button[data-value="dim:sex"]`)
			e.act378Release()
			e.act421Landed()
			if notes := e.act421Notes(); len(notes) > 0 {
				t.Errorf("the page says %q", notes)
			}
			varied := e.act442Shown(act421Additive)
			if strings.HasPrefix(varied, "value") || strings.HasPrefix(varied, "default") {
				t.Errorf("the other input shows %q", varied)
			}
			e.act442Saved(act421Scale, map[string]string{"table": "table tables/act442_late.csv", "column": "inforce issue_age"}[kind])
			if got := e.act442Shown(act421Additive); got != varied {
				t.Errorf("opened again, the other input shows %q, want %q", got, varied)
			}
		})
	}
}

// A column the file format is written to read, another source chosen in the
// input while it is being written: the format reads the column, so the page
// never says that it was not used, and shows what the files hold.
func TestWrittenColumnAfterAnotherChoice(t *testing.T) {
	for _, c := range []struct {
		name, route, sel, col, choice string
		then                          string // typed in the choice made, once the page is drawn again
		setUp                         func(t *testing.T, e *env)
		want, said                    string
		file, holds, format, field    string
	}{
		{name: "scheduled premium", route: "/product/term/premiums", sel: "[data-scheduled-premium]", col: "issue_age", choice: "value", then: "0.03",
			want: "value 0.03", file: "liability_assumptions_term.yaml", holds: "type: fixed_pct", format: "inforce/actuarigo_standard.yaml", field: "modal_premium"},
		{name: "loan rate", route: "/product/act355_loans/loans", sel: "[data-loan-rate]", col: "issue_age", choice: "default", setUp: act355Pages[0].setUp,
			want: "inforce issue_age", said: "replaced the choice made there since", format: "inforce/act355_loans.yaml", field: "loan_rate"},
		{name: "current credited rate", route: "/product/fda/crediting", sel: `[data-part="stub"]`, col: "issue_age", choice: "tenor:5y",
			want: "inforce issue_age", said: "replaced the choice made there since", format: "inforce/actuarigo_fda.yaml", field: "credited_rate"},
		{name: "premium mode", route: "/product/term/premiums", sel: `[id="field-premium.mode"]`, col: "sex", choice: "value",
			want: "value", format: "inforce/actuarigo_standard.yaml", field: "premium_mode"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, act355Projection)
			if c.setUp != nil {
				c.setUp(t, e)
			}
			e.open(c.route)
			e.wait(`!!document.querySelector(` + jsString(c.sel+" .src") + `)`)
			e.quietPage()
			e.act421HoldPath("/api/layouts/save")
			e.srcPick(c.sel, "inforce:"+c.col)
			e.act442Dialogs()
			e.wait(`window.__held > 0`)
			e.srcPick(c.sel, c.choice)
			e.js(`window.__let()`, nil)
			e.act421Landed()
			if c.then != "" {
				e.wait(`!!document.querySelector(` + jsString(c.sel+" .num input") + `)`)
				e.typeIn(c.sel+" .num input", c.then)
			}
			got := e.act442Shown(c.sel)
			if !strings.HasPrefix(got, c.want) {
				t.Errorf("the page shows %q, want %q", got, c.want)
			}
			notes := strings.Join(e.act421Notes(), "\n")
			if strings.Contains(notes, "not used") || (c.said == "") != (notes == "") || !strings.Contains(notes, c.said) {
				t.Errorf("the page says %q, want %q", notes, c.said)
			}
			e.act442Saved(c.sel, got)
			if text := e.readFile(c.format); !regexp.MustCompile(c.field + `:\s*\{?\s*column: ` + c.col).MatchString(text) {
				t.Errorf("the format holds\n%s", text)
			}
			if c.file != "" && !strings.Contains(e.readFile(c.file), c.holds) {
				t.Errorf("the product's file holds\n%s", e.readFile(c.file))
			}
			e.noErrors("a written column after another choice")
		})
	}
}

// Text typed in an open row, not yet a number or not yet left, is there as a
// pick lands in the row, and what is typed next goes on from it.
func TestTypingSurvivesLanding(t *testing.T) {
	head := func(e *env) { e.clickSel(sgItem("nlg") + " .ihead") }
	const box = ` [data-part="negative_balance_rate"] input`
	for _, c := range []struct{ typed, next, want string }{{"0.0", "5", "0.05"}, {"0.05x", "", ""}} {
		t.Run(c.typed, func(t *testing.T) {
			e := newEnv(t)
			e.open("/product/ulsg/features/secondary_guarantees")
			e.wait(`!!document.querySelector(` + jsString(sgItem("nlg")) + `)`)
			e.openGuarantee("nlg")
			e.act442Pick("table", sgItem("nlg")+` [data-part="to_age"]`, "sex,value\nM,95\nF,90\n")
			head(e)
			head(e)
			in := `document.querySelector(` + jsString(sgItem("nlg")+box) + `)`
			if !e.has(sgItem("nlg") + box) {
				e.srcPick(sgItem("nlg")+` [data-part="negative_balance_rate"]`, "value")
			}
			e.js(`(() => { const i = `+in+`; i.focus(); i.value = ""; return document.execCommand("insertText", false, `+jsString(c.typed)+`); })()`, nil)
			e.act378Release()
			e.act421Landed()
			var got string
			if e.js(in+`.value`, &got); got != c.typed {
				t.Errorf("the box holds %q, want %q", got, c.typed)
			}
			if e.js(`document.activeElement === `+in+` ? "" : document.activeElement.outerHTML.slice(0, 200)`, &got); got != "" {
				t.Errorf("the caret is in %s", got)
			}
			if shown := e.act442Shown(sgItem("nlg") + ` [data-part="to_age"]`); shown != "table tables/act442_late.csv" {
				t.Errorf("the pick's input shows %q", shown)
			}
			if notes := e.act421Notes(); len(notes) > 0 {
				t.Errorf("the page says %q", notes)
			}
			if c.want == "" {
				if !e.has(sgItem("nlg") + ` [data-part="negative_balance_rate"] .num.err`) {
					t.Error("the text that is not a number is not marked")
				}
				return
			}
			e.js(`document.execCommand("insertText", false, `+jsString(c.next)+`)`, nil)
			e.act442Save()
			if text := e.readFile("liability_assumptions_ulsg.yaml"); !regexp.MustCompile(`negative_balance_rate: (\[\{when: \{\}, value: )?`+c.want+`\b`).MatchString(text) || !strings.Contains(text, "act442_late") {
				t.Errorf("the file holds\n%s", text)
			}
			e.noErrors("typing as a pick lands")
		})
	}
}

// A list drawn again from newer items with the form as it was: a pick landing
// in the list drawn before does not write the items as they were, and that is
// said.
func TestLatePickInListDrawnAgain(t *testing.T) {
	e := newEnv(t)
	e.open("/product/ulsg/features/secondary_guarantees")
	e.wait(`!!document.querySelector(` + jsString(sgItem("nlg")) + `)`)
	var got string
	e.js(`(async () => {
		const [{ listEditor }, picker] = await Promise.all([import("./lists.js"), import("./picker.js")]);
		const host = document.createElement("div"), form = {}, wrote = [];
		form.drawn = () => form;
		document.getElementById("main").append(host);
		let put;
		const f = { key: "act442", name: "Items", shape: "list", item: [{ key: "name", name: "Name", kind: "text" }, { key: "v", name: "V", kind: "number" }] };
		const draw = (items) => host.replaceChildren(listEditor(f, items, (x) => wrote.push(x), { form, itemBody: (s, it, on) => { put = (v) => { it.v = v; on(it); }; return document.createElement("span"); } }));
		draw([{ name: "a", v: 1 }]);
		host.querySelector(".ihead").click();
		const old = put;
		let answer;
		const read = picker.readingColumn(() => new Promise((r) => { answer = r; })).then(() => old(2));
		draw([{ name: "a", v: 1 }, { name: "b", v: 3 }]);
		answer("x");
		await read;
		return JSON.stringify(wrote);
	})()`, &got)
	if got != "[]" {
		t.Errorf("the older list wrote %s", got)
	}
	e.wait(`document.querySelectorAll("#banners .banner").length > 0`)
	e.act442Lost("was changed while your pick for it was being read")
}

// A column nothing reads yet chosen to vary by while a table picked there is on
// its way is the later choice: the value varies by it, and the pick is not used.
func TestLatePickYieldsToNewColumn(t *testing.T) {
	e := newEnv(t)
	act442Column(t, e, "modelpoints_fda.csv")
	e.open("/product/fda/lapse")
	picked := filepath.Join(filepath.Dir(e.td), "act442_late.csv")
	writeTo(t, picked, act355BySex)
	e.act421HoldPath("/api/tables/pick")
	e.act355Pick(act421Scale, picked)
	e.wait(`window.__held > 0 && !document.querySelector("dialog[open]")`)
	e.srcPick(act421Scale, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="col:CHANNEL"]')`)
	e.clickSel(`.kmenu button[data-value="col:CHANNEL"]`)
	e.act442Dialogs()
	e.quietPage()
	e.js(`window.__let()`, nil)
	e.act421Landed()
	e.act442Lost(act442Overtaken)
	page := strings.Join(e.act421Page(), "\n")
	if strings.Contains(page, "act442_late") || !strings.Contains(strings.ToLower(page), "channel") {
		t.Errorf("the page shows\n%s", page)
	}
	e.noErrors("a new column to vary by over a late pick")
}
