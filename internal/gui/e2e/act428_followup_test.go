//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// ctrlV pastes text as a user does: from the clipboard, by the browser's own
// paste, which fires no change event of its own.
func (e *env) ctrlV(text string) {
	e.t.Helper()
	if err := chromedp.Run(e.ctx, browser.GrantPermissions([]browser.PermissionType{browser.PermissionTypeClipboardReadWrite, browser.PermissionTypeClipboardSanitizedWrite})); err != nil {
		e.t.Fatal(err)
	}
	var got string
	e.js(`navigator.clipboard.writeText(`+jsonString(text)+`).then(() => "ok", (x) => String(x))`, &got)
	if got != "ok" {
		e.t.Fatalf("the clipboard: %s", got)
	}
	key := func(k input.KeyType) *input.DispatchKeyEventParams {
		return input.DispatchKeyEvent(k).WithKey("v").WithCode("KeyV").WithModifiers(input.ModifierCtrl)
	}
	if err := chromedp.Run(e.ctx, key(input.KeyDown).WithCommands([]string{"paste"}), key(input.KeyUp), chromedp.KeyEvent(kb.Tab)); err != nil {
		e.t.Fatal(err)
	}
	e.js(`new Promise((r) => setTimeout(r, 60))`, nil)
}

// A column pasted with Ctrl-V into the one-line "Paste a column" box is read
// at once: it was shown and never used. One with a blank line is refused,
// and closing the box lets it go; one pasted beside a value keeps apart from
// it; rows of two columns are not pasted.
func TestPasteAColumnFromTheClipboard(t *testing.T) {
	e := newCoverageEnv(t)
	file := filepath.Join(e.td, "assets_scheduled", "class_assumptions.yaml")
	const ranges = `document.querySelector('[id="field-prepayment.cpr"] [data-ranges]')`
	orig := mustRead(t, file)
	for _, c := range []struct{ name, at, text, wrote, said string }{
		{"a column", "i.select()", "0.01\r\n0.02\r\n0.03\r\n", "[0.01, 0.02, 0.03]", ""},
		{"a row", "i.select()", "0.01\t0.02\t0.03", "[0.01, 0.02, 0.03]", ""},
		{"after a value", "i.setSelectionRange(i.value.length, i.value.length)", "0.06\n0.07", "[0, 0.02, 0.05, 0.06, 0.07]", ""},
		{"before a value", "i.setSelectionRange(0, 0)", "0.06\n0.07", "[0.06, 0.07, 0, 0.02, 0.05]", ""},
		{"a blank line", "i.select()", "0.01\n\n0.03", "", "Must be a number in place 2 of the list — you typed a blank"},
		{"a thousands comma", "i.select()", "0.01\n1,000", "", "Must be a number in place 2 of the list — you typed 1,000: type 1000" + act428How},
		{"two columns", "i.select()", "1\t0.01\n2\t0.02", "", "Paste one column: these rows have more. Nothing was pasted."},
	} {
		if err := os.WriteFile(file, orig, 0o644); err != nil {
			t.Fatal(err)
		}
		e.open("/liabilities/products")
		e.open("/doc/asset_class/" + enc(file))
		e.wait(`!!` + ranges + `?.querySelector("[data-paste]")`)
		files := moreFiles(e.td)
		e.js(`(() => { const r = `+ranges+`; r.querySelector("[data-paste]").click(); const i = r.querySelector("input.mono"); i.focus(); `+c.at+`; return i.value; })()`, new(string))
		var hint bool
		e.js(ranges+`.querySelector("[data-paste-hint]").getClientRects().length > 0`, &hint)
		if !hint {
			t.Errorf("%s: the box does not say that a space separates", c.name)
		}
		e.ctrlV(c.text)
		if c.wrote != "" {
			e.saveNow(c.name)
			if got := string(mustRead(t, file)); !strings.Contains(got, "value: "+c.wrote) {
				t.Errorf("%s: want %s in the file:\n%s", c.name, c.wrote, act350Texts(files, moreFiles(e.td)))
			}
			continue
		}
		var said string
		e.js(ranges+`.querySelector("[data-list-err]").textContent`, &said)
		if said != c.said {
			t.Errorf("%s: says %q, want %q", c.name, said, c.said)
		}
		var marked string
		e.js(`(() => { const i = `+ranges+`.querySelector("input.mono"); return i.getAttribute("aria-invalid") + " " + i.classList.contains("invalid") + " " + i.title; })()`, &marked)
		if marked != "true true "+c.said {
			t.Errorf("%s: the box is marked %q", c.name, marked)
		}
		if strings.HasPrefix(c.said, "Must") {
			e.act383Said(c.said, files)
		}
		// Closed, the box lets the text go: nothing is said, Save goes on.
		var left struct{ Said, Text string }
		e.js(`(() => { const r = `+ranges+`; r.querySelector("[data-paste]").click(); return { Said: r.querySelector("[data-list-err]").textContent, Text: r.querySelector("input.mono").value }; })()`, &left)
		if left.Said != "" || left.Text != "0, 0.02, 0.05" {
			t.Errorf("%s, the box closed: %+v", c.name, left)
		}
		e.saveNow(c.name + ", the box closed")
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("%s: the files changed:\n%s", c.name, d)
		}
	}
}

// A bucket's term band refused in a sensitivity stays refused from another
// section: Save goes back to it, and the server is never sent text or a
// blank in the list.
func TestTermBandRefusedFromAnotherSection(t *testing.T) {
	e, model := sn3aEnv(t, "alm", `{name: "hold", strategy: "none"}`)
	bases, _ := filepath.Glob(filepath.Join(model, "strategies", "starter_fixed.yaml"))
	if len(bases) != 1 {
		t.Fatalf("the model's strategy: %v", bases)
	}
	writeTo(t, bases[0], mixStrategy)
	e.open("/sensitivity/hold/strategy")
	e.wait(`!!document.getElementById("sens-strategy")`)
	e.js(`(() => { const s = document.querySelector("#sens-strategy select"); s.value = "*variant"; s.dispatchEvent(new Event("change")); return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/sensitivity/hold/strategy/") && !!document.querySelector(".kpage")`)
	const mix, kind = "/sensitivity/hold/strategy/mix", "/sensitivity/hold/strategy/kind"
	const row = "[data-item-groups=buckets] [data-row='term_band']"
	const box = row + " input"
	e.open(mix)
	e.wait(`!!document.querySelector("` + row + ` .src")`)
	if !e.has(box + ":not([readonly])") {
		e.sensPick(row, "value")
		e.wait(`!!document.querySelector("` + box + `:not([readonly])")`)
	}
	files := moreFiles(model)
	const commaHow = ", and separate values with a comma and a space"
	for _, c := range []struct{ text, said string }{
		{"1,000", "Must be a number in Term, place 1 — you typed 1,000: type 1000" + commaHow},
		{"1 000", "Must be a number in Term, place 1 — you typed 1 000: type 1000" + commaHow},
		{"0 6", "Must be a number in Term, place 1 — you typed 0 6: separate values with a comma and a space"},
		{"0, , 6", "Must be a number in Term, place 2 — you typed a blank"},
		{"0, 10,15", "Must be a number in Term, place 2 — you typed 10,15: type 10.15 for one number, or 10, 15 for two"},
	} {
		e.act350Type(box, c.text)
		e.act350To(kind)
		var saved bool
		e.js(saveClick, &saved)
		if b := e.banners(); saved || !strings.Contains(b, "“"+c.text+"” in ") || strings.Contains(b, "term_band") {
			t.Errorf("%q, from another section: saved %v, the page says %q", c.text, saved, b)
		}
		e.wait(`location.hash.startsWith("#` + mix + `") && !!document.querySelector("` + box + `")`)
		e.quietPage()
		var back struct{ Text, Said string }
		e.js(`({ Text: document.querySelector("`+box+`").value, Said: document.querySelector("[data-item-groups=buckets] [data-list-err]").textContent })`, &back)
		if back.Text != c.text || back.Said != c.said {
			t.Errorf("%q, back on the section: %+v, want it to say %q", c.text, back, c.said)
		}
		e.js(saveClick, &saved)
		if d := act350Texts(files, moreFiles(model)); saved || d != "" {
			t.Errorf("%q: saved %v, the files changed:\n%s", c.text, saved, d)
		}
	}
	e.act350Type(box, "0, 6")
	e.act350To(kind)
	e.saveNow("0, 6 from another section")
	if d := act350Texts(files, moreFiles(model)); !strings.Contains(d, "term_band: [0, 6]") {
		t.Errorf("0, 6: the files changed:\n%s", d)
	}
}

// A number condition: 1,000 was two values, 1 and 000, and a highest beside
// a list was dropped, both saved with nothing said.
func TestNumberConditionThousandsComma(t *testing.T) {
	const sel = `#field-mortality\\.scalar`
	e := newEnv(t)
	withColumns(t, e.td)
	e.open("/product/fia/mortality")
	e.toRulesEditor(sel)
	e.wait(`!!document.querySelector('` + sel + ` .vary-by')`)
	e.js(`(document.querySelector('`+sel+` .vary-by button.varyby').click(), true)`, nil)
	e.js(`(document.querySelector('`+sel+` .othercols input[data-col="QNQ"]').click(), true)`, nil)
	const full = sel + ` table.rules input[aria-label="qnq"]`
	e.wait(`!!document.querySelector('` + full + `')`)
	files := moreFiles(e.td)
	refused := func(what, words string) {
		t.Helper()
		var saved bool
		e.js(saveClick, &saved)
		if b := e.banners(); saved || !strings.Contains(b, words) {
			t.Errorf("%s: saved %v, the page says %q, want %q", what, saved, b, words)
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("%s: the files changed:\n%s", what, d)
		}
	}
	put := func(text string) {
		e.js(`(() => { const i = document.querySelector('`+full+`'); i.value = `+jsonString(text)+`; i.dispatchEvent(new Event("input", { bubbles: true })); return true; })()`, nil)
		e.settleKeys()
	}
	// (A space separates no values in a condition: 1 000 was 1 and 000.)
	const commaHow = "eparate values with a comma and a space"
	for _, c := range []struct{ text, how string }{
		{"1,000", ": type 1000, and s" + commaHow}, {"1 000", ": type 1000, and s" + commaHow},
		{"1,2", ": type 1.2 for one number, or 1, 2 for two"}, {"1 2", ": s" + commaHow}, {"1; 2", ": s" + commaHow},
		{"1,000..2,000", ": type 1000"}, {"1..2,000", ": type 2000"}, {"1 000..2 000", ": type 1000"}, {"abc", ""},
	} {
		put(c.text)
		refused(c.text, "“"+c.text+"” in qnq (Mortality) is not a number"+c.how+". Correct it or clear it, then save again.")
		var title string
		e.js(`document.querySelector('`+full+`').title`, &title)
		want := "Not a number: this value is not saved."
		if c.how != "" {
			want += " " + strings.ToUpper(c.how[2:3]) + c.how[3:] + "."
		}
		if title != want {
			t.Errorf("%s: the box says %q, want %q", c.text, title, want)
		}
	}
	put("1..3")
	e.js(`(() => { const b = [...document.querySelectorAll('`+sel+` button')].find(b => b.textContent === "simpler view"); if (b) b.click(); return true; })()`, nil)
	e.wait(`!!document.querySelector('` + sel + ` table.rules [data-from]')`)
	for _, c := range []struct{ from, to, words string }{
		{"1,000", "", "“1,000” in qnq from (Mortality) is not a number: type 1000, and separate values with a comma and a space"}, {"1,2", "", "“1,2” in qnq from (Mortality) is not a number: type 1.2 for one number, or 1, 2 for two"}, {"1 000", "", "“1 000” in "}, {"1 2", "", "“1 2” in "}, {"", "2 000", "“2 000” in "}, {"", "1,2", "is not a number: type 1.2. "}, {"", "2,000", "“2,000” in "}, {"1, 2", "5", "“5” in qnq to"},
	} {
		e.js(setRow+`('`+sel+`', 1, `+jsonString(c.from)+`, `+jsonString(c.to)+`, "0.9")`, nil)
		refused(c.from+" to "+c.to, c.words)
	}
	for _, c := range []struct{ from, to, wrote string }{
		{"1, 2", "", `{qnq: ["1", "2"], value: 0.9}`}, {"1000", "2000", "{qnq: {between: [1000, 2000]}, value: 0.9}"},
	} {
		e.js(setRow+`('`+sel+`', 1, `+jsonString(c.from)+`, `+jsonString(c.to)+`, "0.9")`, nil)
		e.saveNow(c.from + " to " + c.to)
		e.open("/product/fia/mortality")
		e.toRulesEditor(sel)
		e.wait(`!!document.querySelector('` + sel + ` table.rules [data-from]')`)
		if got := e.readFile("liability_assumptions_fia.yaml"); !strings.Contains(got, c.wrote) {
			t.Errorf("%s to %s: want %s in:\n%s", c.from, c.to, c.wrote, act350Texts(files, moreFiles(e.td)))
		}
	}
	// Left for another section and saved there, it says the same.
	files = moreFiles(e.td)
	e.act350Type(`[id="field-mortality.scalar"] table.rules tr:nth-child(2) [data-from]`, "1,2")
	e.act350To("/product/fia/lapse")
	refused("1,2, from another section", "“1,2” in qnq from (Mortality) is not a number: type 1.2 for one number, or 1, 2 for two. Correct it or clear it, then save again.")
}

// Paste from Excel: a share that is not a number was 0, with nothing said.
func TestPasteFromExcelShareNotANumber(t *testing.T) {
	e := newEnvWith(t, salesProjection)
	e.open("/product/fda/policies/new_sales?start=1")
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.clickSel("[data-summary-row='Model points']")
	e.wait(`!!document.querySelector("[aria-label='Model points are']")`)
	e.setSeg("Model points are", "A table")
	e.wait(`!!document.querySelector("#mix-table")`)
	const rows = `[...document.querySelectorAll("#mix-table tr:not(.blank)")].map((r) => [...r.querySelectorAll("input.cell")].at(-1)?.value).filter((x) => x !== undefined).join("|")`
	paste := func(share string) (shares, toasts string) {
		e.js(`document.querySelectorAll(".toast").forEach((x) => x.remove())`, nil)
		e.clickSel("#paste")
		e.wait(`!!document.querySelector("dialog #paste-text")`)
		e.js(`(() => { document.querySelector("#paste-text").value = `+jsonString("plan_code\tSex\tissue_age\tShare\nSPDA7\tM\t60\t"+share+"\nSPDA5\tF\t65\t0.5\n")+`; return true; })()`, nil)
		e.click("dialog .dfoot", "Paste")
		e.wait(`!document.querySelector("dialog #paste-text")`)
		e.js(`new Promise((r) => setTimeout(r, 60))`, nil)
		e.js(rows, &shares)
		e.js(`[...document.querySelectorAll(".toast")].map((x) => x.textContent).join("/")`, &toasts)
		return
	}
	for _, share := range []string{"1,000", "abc", "0,5", "0,25", "12,5%"} {
		shares, said := paste(share)
		if shares != "" || !strings.Contains(said, "Must be a number in Share, row 1 — you typed "+strings.TrimSuffix(share, "%")) || !strings.Contains(said, "Nothing was pasted.") || strings.Contains(said, "for two") || strings.Contains(said, "separate values") {
			t.Errorf("%q: the table's shares %q, the page says %q", share, shares, said)
		}
	}
	for share, want := range map[string]string{"0.5": "0.5|0.5", "50%": "0.5|0.5", "50 %": "0.5|0.5", "": "0|0.5"} {
		if shares, said := paste(share); shares != want || said != "" {
			t.Errorf("%q: the table's shares %q, want %q; the page says %q", share, shares, want, said)
		}
	}
}
