//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// TB2a: the source field: the In-force column flyout (D2), purple for
// every set source (D11), amber for a table some records find no row in
// (D12), Varies by opened in place (D13).

// mouseTo moves the mouse to the middle of the element expr finds (a
// real pointer: hover handlers run).
func (e *env) mouseTo(expr string) {
	e.t.Helper()
	var r struct{ X, Y float64 }
	e.wait(`!!(` + expr + `)`)
	e.js(`(() => { const b = (`+expr+`).getBoundingClientRect(); return { X: b.left + b.width / 2, Y: b.top + b.height / 2 }; })()`, &r)
	if err := chromedp.Run(e.ctx, chromedp.ActionFunc(func(ctx2 context.Context) error {
		return input.DispatchMouseEvent(input.MouseMoved, r.X, r.Y).Do(ctx2)
	})); err != nil {
		e.t.Fatalf("mouse to %s: %v", expr, err)
	}
}

// mouseAt moves the mouse to (x, y) in the viewport: a real pointer,
// so whatever it leaves gets its mouseleave.
func (e *env) mouseAt(x, y float64) {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, input.DispatchMouseEvent(input.MouseMoved, x, y)); err != nil {
		e.t.Fatalf("mouse to (%v, %v): %v", x, y, err)
	}
}

// flyoutOpen reports whether the columns flyout is open, and its side.
func (e *env) flyoutSide() string {
	var side string
	e.js(`(() => { const f = document.querySelector(".kmenu.kflyout[data-menu=columns]"); return f && !f.hidden ? f.dataset.side || "" : ""; })()`, &side)
	return side
}

const columnsEntry = `document.querySelector(".kmenu button.kmsub[data-sub=columns]")`

// In-force column is one entry; its flyout lists the file's columns with
// their types, a search box at its top with the count, and opens on a
// hover, a click or →. A pick with the mouse, and one with the keyboard
// (↓ to the entry, →, type, Enter), each read the column; the entry then
// shows the column read now. Near the window's right edge the flyout
// opens on the left.
func TestSourceFieldFlyout(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	e.open("/product/fda_q/mortality")
	e.openMenu(scalSel)
	var main []string
	e.js(`[...document.querySelectorAll(".kmenu:not(.kflyout) .kmitems > button .kml")].map(x => x.textContent)`, &main)
	if !strings.HasPrefix(strings.Join(main, "|"), "Default|Value|In-force column|") {
		t.Errorf("the menu %v", main)
	}
	if e.flyoutSide() != "" {
		t.Fatal("the flyout open before a hover")
	}
	// Hover: it opens after a short delay, beside the menu.
	e.mouseTo(columnsEntry)
	e.wait(`(() => { const f = document.querySelector(".kmenu.kflyout[data-menu=columns]"); return f && !f.hidden; })()`)
	var info struct {
		Placeholder string
		Types       map[string]string
	}
	e.js(`(() => { const f = document.querySelector(".kmenu.kflyout[data-menu=columns]"); const t = {};
		for (const b of f.querySelectorAll(".kmitems > button")) t[b.querySelector(".kml").textContent] = (b.disabled ? "grayed " : "") + (b.querySelector("small")?.textContent || "");
		return { Placeholder: f.querySelector(".kmsearch").placeholder, Types: t }; })()`, &info)
	if info.Placeholder != "Find a column (15)" {
		t.Errorf("the search box %q", info.Placeholder)
	}
	if info.Types["issue_age"] != "number" || info.Types["issue_date"] != "grayed date" || info.Types["plan_code"] != "grayed text" || info.Types["minimum_cash_value"] != "grayed blank in every record" {
		t.Errorf("the columns' types %v", info.Types)
	}
	// The mouse travels to the flyout across the entries between: it stays.
	e.mouseTo(`document.querySelector(".kmenu.kflyout[data-menu=columns] button[data-value='inforce:guaranteed_min_rate']")`)
	time.Sleep(400 * time.Millisecond)
	if e.flyoutSide() == "" {
		t.Fatal("the flyout closed on the way to it")
	}
	if err := chromedp.Run(e.ctx, chromedp.Click(`.kmenu.kflyout button[data-value='inforce:guaranteed_min_rate']`, chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	e.wait(`document.querySelector('` + scalSel + ` .num.linked .txt')?.textContent === "guaranteed_min_rate"`)
	e.openMenu(scalSel)
	var now string
	e.js(columnsEntry+`.querySelector(".kmnow")?.textContent || ""`, &now)
	if now != "guaranteed_min_rate" {
		t.Errorf("the entry shows %q now", now)
	}

	// The keyboard: ↓ to the entry, → opens it with the search box
	// focused, typing narrows, Enter picks; the focus is back on the field.
	// The mouse first leaves the menus: the pick above left the pointer
	// where the flyout opens again, and as typing shrinks the flyout's list
	// from under it, its mouseleave closes the flyout after FLY_CLOSE,
	// taking the focus from the search box. Under load the keys take longer
	// than that delay to arrive, and the rest of the word and the Enter
	// then reach the entry (ACT-257).
	e.mouseAt(1, 1)
	e.js(`(document.querySelector(".kmenu:not(.kflyout) button:not(:disabled)").focus(), true)`, nil)
	for i := 0; i < 6; i++ {
		var at bool
		e.js(`document.activeElement === `+columnsEntry, &at)
		if at {
			break
		}
		e.key(kb.ArrowDown)
	}
	e.key(kb.ArrowRight)
	e.wait(`document.activeElement?.classList.contains("kmsearch") && document.activeElement.closest(".kflyout")`)
	// Send Enter's text with its keydown, as a physical key does. The
	// chromedp helper sends a separate char event; after the picker
	// handles keydown, that event can hit the refocused source button
	// and open a new menu.
	if err := chromedp.Run(e.ctx,
		chromedp.KeyEvent("account"),
		input.DispatchKeyEvent(input.KeyDown).WithKey("Enter").WithCode("Enter").
			WithWindowsVirtualKeyCode(13).WithText("\r").WithUnmodifiedText("\r"),
		input.DispatchKeyEvent(input.KeyUp).WithKey("Enter").WithCode("Enter").
			WithWindowsVirtualKeyCode(13),
	); err != nil {
		t.Fatal(err)
	}
	e.wait(`document.querySelector('` + scalSel + ` .num.linked .txt')?.textContent === "account_value"`)
	e.wait(`!document.querySelector(".kmenu")`)
	e.wait(`!!document.activeElement?.closest('` + scalSel + `')`)

	// ← closes the flyout, Esc closes the menu.
	e.openMenu(scalSel)
	e.clickSel(".kmenu button.kmsub[data-sub=columns]")
	e.wait(`document.activeElement?.closest(".kflyout")`)
	e.key(kb.ArrowLeft)
	e.wait(`document.querySelector(".kmenu.kflyout").hidden && document.activeElement === ` + columnsEntry)
	e.key(kb.Escape)
	e.wait(`!document.querySelector(".kmenu")`)

	// A narrow window: the flyout opens on the menu's left.
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(900, 900)); err != nil {
		t.Fatal(err)
	}
	defer chromedp.Run(e.ctx, chromedp.EmulateViewport(1280, 900))
	e.js(`(document.querySelector('`+scalSel+`').scrollIntoView({block: "center"}), true)`, nil)
	e.openMenu(scalSel)
	e.clickSel(".kmenu button.kmsub[data-sub=columns]")
	e.wait(`!document.querySelector(".kmenu.kflyout").hidden`)
	var fit struct {
		Side        string
		Left, Right float64
		MenuLeft    float64
	}
	e.js(`(() => { const f = document.querySelector(".kmenu.kflyout").getBoundingClientRect(), m = document.querySelector(".kmenu:not(.kflyout)").getBoundingClientRect();
		return { Side: document.querySelector(".kmenu.kflyout").dataset.side, Left: f.left, Right: f.right, MenuLeft: m.left }; })()`, &fit)
	if fit.Side != "left" || fit.Right > fit.MenuLeft+1 || fit.Left < 0 {
		t.Errorf("near the edge: %+v", fit)
	}
	e.noErrors("the flyout")
}

// Purple means set (D11): a typed Value is tinted (its box still
// editable), a Default is not, and an In-force column is.
func TestSourceFieldPurple(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	e.open("/product/fda_q/mortality")
	field := `document.querySelector('` + scalSel + ` .num[data-source]')`
	e.wait(field + `?.dataset.source === "value"`)
	var st struct {
		Linked, Editable bool
		Color, Bg        string
	}
	read := func() {
		e.js(`(() => { const n = `+field+`, i = n.querySelector("input");
			return { Linked: n.classList.contains("linked"), Editable: !!i && !i.readOnly && !i.disabled, Color: i ? getComputedStyle(i).color : "", Bg: getComputedStyle(n).backgroundColor }; })()`, &st)
	}
	read()
	if !st.Linked || !st.Editable || st.Color != "rgb(91, 45, 170)" || st.Bg != "rgb(241, 236, 250)" {
		t.Errorf("a Value field: %+v, want purple and editable", st)
	}
	e.screenshot("tb2a_value_purple")
	// Back to Default: white.
	e.pickSource(scalSel, "default")
	e.wait(field + `?.dataset.source === "default"`)
	read()
	if st.Linked || st.Bg != "rgb(255, 255, 255)" {
		t.Errorf("a Default field: %+v, want white", st)
	}
	// Typing in the Default box gives a Value: purple as typed.
	e.js(`(() => { const i = `+field+`.querySelector("input"); i.focus(); i.value = "1.1"; i.dispatchEvent(new Event("input")); return true; })()`, nil)
	e.wait(field + `?.classList.contains("linked")`)
	e.noErrors("purple")
}

// Amber (D12) on a liability page: a table missing a plan makes the field
// amber with a "!" (an image with its words) and a tooltip, on hover and
// on keyboard focus, whose numbers are the records the run finds no row
// for (2 of the 4 records: SPDA5), and what they run at.
func TestSourceFieldAmberLiability(t *testing.T) {
	e := fdaQualified(t, nil, nil, "fda_q")
	os.WriteFile(filepath.Join(e.td, "scal.csv"), []byte("plan_code,value\nSPDA7,1.0\n"), 0o644)
	e.open("/product/fda_q/mortality")
	e.openMenu(scalSel)
	e.browserPick("scal.csv")
	field := `document.querySelector('` + scalSel + ` .num[data-source=table]')`
	e.wait(field + `?.classList.contains("warn")`)
	var st struct {
		Glyph, Role, Words, Described string
		Tab                           int
	}
	e.js(`(() => { const n = `+field+`, g = n.querySelector(".kwarn"), d = document.getElementById(n.getAttribute("aria-describedby"));
		return { Glyph: g ? g.getAttribute("aria-label") : "", Role: g ? g.getAttribute("role") : "", Words: n.querySelector("[data-warn-words]").textContent, Described: d ? d.textContent : "", Tab: n.tabIndex }; })()`, &st)
	want := "2 of 4 policies find no row in scal.csv: plan code SPDA5. They run at this input's default, 1."
	if st.Glyph != "Some policies find no row" || st.Role != "img" || st.Words != want || st.Described != want || st.Tab != 0 {
		t.Errorf("the amber field: %+v\nwant words %q", st, want)
	}
	// The engine's own count: the records whose plan the table lacks.
	raw, _ := os.ReadFile(filepath.Join(e.td, "modelpoints_fda_q.csv"))
	miss := strings.Count(string(raw), ",SPDA5,")
	if !strings.HasPrefix(st.Words, strconv.Itoa(miss)+" of 4 ") {
		t.Errorf("the tooltip's count %q, the file has %d records of SPDA5", st.Words, miss)
	}
	e.mouseTo(field)
	e.wait(`!!document.querySelector(".ktip[data-warn-tip]")`)
	var tip string
	e.js(`document.querySelector(".ktip[data-warn-tip]").textContent`, &tip)
	if tip != want+"Open the table" {
		t.Errorf("the tooltip %q", tip)
	}
	// Every field on Table has its table's page (TB2b): the tooltip's Open
	// the table leads there.
	var link string
	e.js(`(document.querySelector(".ktip[data-warn-tip] [data-warn-open]") || { getAttribute: () => "" }).getAttribute("href")`, &link)
	if link != "#/product/fda_q/mortality/table:mortality.scalar" {
		t.Errorf("Open the table leads to %q", link)
	}
	e.screenshot("tb2a_amber_liability")
	e.mouseTo(`document.querySelector("h1, .kpage h2, #main")`)
	e.wait(`!document.querySelector(".ktip[data-warn-tip]")`)
	e.js(`(`+field+`.focus(), true)`, nil)
	e.wait(`!!document.querySelector(".ktip[data-warn-tip]")`)
	// A table with a page of its own (ctx.tableHref): the tooltip's "Open
	// the table" leads there.
	e.js(`(async () => { const { sourceField } = await import("./kit.js");
		const el = sourceField({ name: "With a page", mode: "table", value: "scal.csv", tableHref: "#/product/fda_q/mortality/table",
			coverage: { line: "fda_q", key: "mortality.scalar", file: "scal.csv", shape: "number" } });
		el.dataset.withPage = ""; document.getElementById("main").prepend(el); return true; })()`, nil)
	paged := `document.querySelector(".num[data-with-page]")`
	e.wait(paged + `?.classList.contains("warn")`)
	e.mouseTo(paged)
	e.wait(`!!document.querySelector(".ktip[data-warn-tip] [data-warn-open]")`)
	var href string
	e.js(`(() => { const a = [...document.querySelectorAll(".ktip[data-warn-tip] [data-warn-open]")].pop(); return a.getAttribute("href") + "|" + a.textContent; })()`, &href)
	if href != "#/product/fda_q/mortality/table|Open the table" {
		t.Errorf("the tooltip's link %q", href)
	}
	// Every record finds its row: purple, no "!".
	os.WriteFile(filepath.Join(e.td, "scal.csv"), []byte("plan_code,value\nSPDA7,1.0\nSPDA5,1.0\n"), 0o644)
	time.Sleep(3500 * time.Millisecond) // the page asks again past its moment's memo (kit.js coverageOf)
	e.open("/product/fda_q/lapse")
	e.open("/product/fda_q/mortality")
	e.wait(field + ` && ` + field + `.classList.contains("linked")`)
	time.Sleep(1500 * time.Millisecond)
	var amber bool
	e.js(field+`.classList.contains("warn") || !!`+field+`.querySelector(".kwarn")`, &amber)
	if amber {
		t.Error("amber with every record finding its row")
	}
	e.noErrors("amber")
}

// Amber on an asset class page: a class key's table missing ratings, the
// holdings counted by the run's own load.
func TestSourceFieldAmberClass(t *testing.T) {
	e, model := newStarterEnv(t, "alm")
	os.WriteFile(filepath.Join(model, "assets", "inv_exp.csv"), []byte("rating,value\nAAA,0.0010\nAA,0.0012\n"), 0o644)
	cf := filepath.Join(model, "assets", "bonds_assumptions.yaml")
	raw, _ := os.ReadFile(cf)
	s := strings.Replace(string(raw), "investment_expense: 0.0010", "investment_expense: {from_table: inv_exp.csv}", 1)
	if s == string(raw) {
		t.Fatal("test setup: no investment_expense line")
	}
	os.WriteFile(cf, []byte(s), 0o644)
	holdings, _ := os.ReadFile(filepath.Join(model, "assets", "holdings.csv"))
	rows := strings.Split(strings.TrimSpace(string(holdings)), "\n")[1:]
	miss := 0
	for _, r := range rows {
		if !strings.Contains(r, ",AA,") && !strings.Contains(r, ",AAA,") {
			miss++
		}
	}
	e.open("/asset/Bonds/expenses")
	field := `document.querySelector('[id="field-investment_expense"] .num[data-source=table]')`
	e.wait(field + `?.classList.contains("warn")`)
	var words, glyph string
	e.js(field+`.querySelector("[data-warn-words]").textContent`, &words)
	e.js(field+`.querySelector(".kwarn").getAttribute("aria-label")`, &glyph)
	if !strings.HasPrefix(words, strconv.Itoa(miss)+" of "+strconv.Itoa(len(rows))+" holdings find no row in inv_exp.csv: rating ") || glyph != "Some holdings find no row" {
		t.Errorf("the class's amber field: %q, %q (want %d of %d)", words, glyph, miss, len(rows))
	}
	e.mouseTo(field)
	e.wait(`!!document.querySelector(".ktip[data-warn-tip]")`)
	e.screenshot("tb2a_amber_class")
	e.noErrors("amber on a class")
}

// Varies by opens in place (D13): the field says what it varies by and
// how many rules; clicking it opens the rows under it (a row per value
// with its records, Any other naming who falls into it, "+ Row for" a
// value with no row), each row's value the standard source field; a row
// set to an In-force column through the flyout is saved as a rule reading
// that column and the file loads; Table on a row is offered only for the
// whole field; clicking outside folds the rows.
func TestSourceFieldVariesInPlace(t *testing.T) {
	e, model := newStarterEnv(t, "preneed")
	af := filepath.Join(model, "liability_assumptions.yaml")
	raw, _ := os.ReadFile(af)
	s := strings.Replace(string(raw), "    - {channel: DIRECT, value: 1.10}\n", "", 1)
	if s == string(raw) {
		t.Fatal("test setup: no DIRECT rule")
	}
	os.WriteFile(af, []byte(s), 0o644)
	e.open("/product/preneed/mortality")
	box := `[id="field-mortality.scalar"]`
	e.wait(`!!document.querySelector('` + box + ` [data-varied-summary]')`)
	var sum string
	e.js(`document.querySelector('`+box+` [data-varied-summary]').textContent`, &sum)
	if sum != "Channel · 2 rules" {
		t.Errorf("the field says %q", sum)
	}
	e.clickSel(box + ` [data-varied-summary]`)
	e.wait(`document.querySelector('` + box + ` [data-varied]').dataset.view === "expanded"`)
	var st struct {
		Bar, Rows, Rest, Adds, Readback string
	}
	read := func() {
		e.js(`(() => { const b = document.querySelector('`+box+`');
			return { Bar: b.querySelector("[data-varied-bar]").textContent,
				Rows: [...b.querySelectorAll("[data-branch]")].map(r => r.dataset.branch + ":" + r.querySelector(".lbl small").textContent).join("|"),
				Rest: b.querySelector("[data-branch-rest] .lbl small").textContent,
				Adds: [...b.querySelectorAll("[data-row-for]")].map(x => x.textContent).join("|"),
				Readback: b.querySelector("[data-varied-readback]").textContent }; })()`, &st)
	}
	read()
	if st.Bar != "Varies byChannel×+ Another fieldThe first row that matches a policy applies." || !regexpMatch(`^FH:[\d,]+ policies$`, st.Rows) ||
		!regexpMatch(`^DIRECT · [\d,]+ policies, blank · [\d,]+ policies$`, st.Rest) || st.Adds != "+ Row for DIRECT" ||
		st.Readback != "For FH, 0.95 × table. For any other channel (DIRECT), 1 × table." {
		t.Errorf("opened: %+v", st)
	}
	e.screenshot("tb2a_varies_open")
	// + Row for DIRECT: a row of its own, at what it ran at (Any other's).
	e.clickSel(box + ` [data-row-for="DIRECT"]`)
	e.wait(`!!document.querySelector('` + box + ` [data-branch="DIRECT"] input')`)
	var v string
	e.js(`document.querySelector('`+box+` [data-branch="DIRECT"] input').value`, &v)
	if v != "1" {
		t.Errorf("the new row's value %q, want Any other's 1", v)
	}
	// A row on an In-force column, through the flyout.
	e.clickSel(box + ` [data-branch="DIRECT"] .src`)
	e.wait(`!!document.querySelector(".kmenu")`)
	e.clickSel(`.kmenu button.kmsub[data-sub=columns]`)
	e.wait(`!document.querySelector(".kmenu.kflyout").hidden`)
	e.clickSel(`.kmenu.kflyout button[data-value="inforce:GROWTH_PCT"]`)
	e.wait(`document.querySelector('` + box + ` [data-branch="DIRECT"] .num')?.dataset.source === "inforce"`)
	e.js(`document.querySelector('`+box+` [data-varied-readback]').textContent`, &st.Readback)
	if !strings.Contains(st.Readback, "For DIRECT, each policy's GROWTH_PCT column.") {
		t.Errorf("the read-back %q", st.Readback)
	}
	var linked bool
	e.js(`document.querySelector('`+box+` [data-branch="DIRECT"] .num').classList.contains("linked")`, &linked)
	if !linked {
		t.Error("a row on an In-force column is not purple")
	}
	// A row's own table covers plan MP5 and takes its first policy-year
	// value. Both messages share the existing amber state on the FH row.
	os.WriteFile(filepath.Join(model, "fh_scal.csv"), []byte("plan_code,policy_year,rate\nMP5,1,1.05\nMP5,2,1.1\n"), 0o644)
	fh, missed := 0, 0
	inforce, _ := os.ReadFile(filepath.Join(model, "sunset_preneed.txt"))
	for _, line := range strings.Split(strings.TrimSpace(string(inforce)), "\n") {
		c := strings.Split(strings.TrimSpace(line), "|")
		if len(c) >= 17 && c[16] == "FH" {
			fh++
			if c[1] != "MP5" {
				missed++
			}
		}
	}
	e.clickSel(box + ` [data-branch="FH"] .src`)
	e.browserPick("fh_scal.csv")
	row := `document.querySelector('` + box + ` [data-branch="FH"] .num')`
	e.wait(row + `?.dataset.source === "table" && ` + row + `.classList.contains("warn")`)
	var words string
	e.js(row+`.querySelector("[data-warn-words]").textContent`, &words)
	if !strings.HasPrefix(words, strconv.Itoa(missed)+" of "+strconv.Itoa(fh)+" policies find no row in this table") ||
		!strings.Contains(words, "only its first value (policy year 1) is used") {
		t.Errorf("the row's amber words %q, want %d of %d and the first-value note", words, missed, fh)
	}
	e.js(`document.querySelector('`+box+` [data-varied-readback]').textContent`, &st.Readback)
	if !strings.Contains(st.Readback, "For FH, the table fh_scal.csv.") {
		t.Errorf("the read-back %q", st.Readback)
	}
	e.mouseTo(row)
	e.wait(`!!document.querySelector(".ktip[data-warn-tip]")`)
	e.screenshot("tb2a_varies_row_table")
	e.save()
	e.wait(`!document.querySelector(".unsaved:not(.hidden)")`)
	got, _ := os.ReadFile(af)
	if !strings.Contains(string(got), "from_inforce") || !strings.Contains(string(got), "DIRECT") || !strings.Contains(string(got), "from_table: fh_scal.csv") {
		t.Errorf("saved:\n%s", got)
	}
	if _, err := loadBasis(af); err != nil {
		t.Errorf("the saved file does not load: %v", err)
	}
	// Clicking outside folds the rows.
	e.open("/product/preneed/mortality")
	e.wait(`!!document.querySelector('` + box + ` [data-varied-summary]')`)
	e.js(`(() => { const b = document.querySelector('`+box+` [data-varied]'); if (b.dataset.view !== "expanded") document.querySelector('`+box+` [data-varied-summary]').click(); return true; })()`, nil)
	e.wait(`document.querySelector('` + box + ` [data-varied]').dataset.view === "expanded"`)
	if err := chromedp.Run(e.ctx, chromedp.Click(`h1`, chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	e.wait(`document.querySelector('` + box + ` [data-varied]').dataset.view === "collapsed"`)
	e.noErrors("varies in place")
}

// regexpMatch reports whether s matches the pattern.
func regexpMatch(pattern, s string) bool { return regexp.MustCompile(pattern).MatchString(s) }

// D11 as answered (2026-11-09): purple for numbers and rates
// only, for now. A typed name or month (sourceField's text) stays
// untinted on Value, as drawn and as typed; a number turns purple once
// typed; both are purple on any other source.
func TestSourceFieldTextUntinted(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	var st struct{ Name, NameTyped, Number, NumberTyped, NameInforce bool }
	e.js(`(async () => {
		const { sourceField } = await import("./kit.js");
		const main = document.getElementById("main");
		const type = (el, v) => { const i = el.querySelector("input"); i.value = v; i.dispatchEvent(new Event("input")); };
		const name = sourceField({ name: "Deal name", value: "Treaty A", tab: "Value", text: true, onValue: () => {} });
		const empty = sourceField({ name: "Starts", value: "", unit: "month", text: true, onValue: () => {} });
		const number = sourceField({ name: "Per policy", value: "", onValue: () => {} });
		const col = sourceField({ name: "Plan name", mode: "inforce", value: "plan_code", text: true });
		main.prepend(name, empty, number, col);
		const out = { Name: name.classList.contains("linked") };
		type(empty, "2027-01"); out.NameTyped = empty.classList.contains("linked");
		out.Number = number.classList.contains("linked");
		type(number, "12"); out.NumberTyped = number.classList.contains("linked");
		out.NameInforce = col.classList.contains("linked");
		return out; })()`, &st)
	if st.Name || st.NameTyped || st.Number || !st.NumberTyped || !st.NameInforce {
		t.Errorf("tints: %+v; want a name and a month untinted on Value, a number purple once typed, any field purple on In-force", st)
	}
	e.noErrors("text fields")
}
