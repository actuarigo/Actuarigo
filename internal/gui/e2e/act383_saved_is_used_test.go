//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// ACT-383: a page that says Saved has saved what it shows.

// act383Put types text in the nth box of sel.
func (e *env) act383Put(sel string, n int, text string) {
	e.t.Helper()
	e.wait(`document.querySelectorAll(` + jsString(sel) + `).length > ` + itoa(n))
	e.js(`(() => { document.querySelectorAll("[data-act383]").forEach((x) => x.removeAttribute("data-act383")); document.querySelectorAll(`+jsString(sel)+`)[`+itoa(n)+`].setAttribute("data-act383", ""); return true; })()`, nil)
	e.act350Type("[data-act383]", text)
}

// act383PutBack presses Save: the loader refuses the file, so every file is
// as it was, the page keeps its edit and says words.
func (e *env) act383PutBack(words string, files map[string]string) {
	e.t.Helper()
	var saved, unsaved bool
	e.js(saveClick, &saved)
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	if saved || !unsaved {
		e.t.Errorf("%s: saved %v, unsaved changes %v", words, saved, unsaved)
	}
	e.wait(`document.body.textContent.includes(` + jsString(words) + `)`)
	if d := act350Texts(files, moreFiles(e.td)); d != "" {
		e.t.Errorf("%s: the refused save changed the files:\n%s", words, d)
	}
}

// A limited death benefit's month blank above the last row, or 0: the page
// said so beside the box, and "Saved", the file as it was.
func TestLimitedMonthNotUsedIsNotSaved(t *testing.T) {
	const page, month = "/product/preneed/features/limited_death_benefit", "#main input.rto"
	e := newEnv(t)
	e.open(page)
	e.wait(`!!document.querySelector("` + month + `")`)
	was := e.appFixValue(month)
	files := moreFiles(e.td)
	for _, c := range []struct{ text, said string }{{"", "A blank in "}, {"0", "“0” in "}, {"1.5", "“1.5” in "}} {
		e.act383Put(month, 0, c.text)
		var saved bool
		e.js(saveClick, &saved)
		if b := e.banners(); saved || !strings.Contains(b, c.said+"Through month") || !strings.Contains(b, "must be a whole number from 1") {
			t.Errorf("%q: saved %v, the page says %q", c.text, saved, b)
		}
		if d := act350Texts(files, moreFiles(e.td)); d != "" {
			t.Errorf("%q: the files changed:\n%s", c.text, d)
		}
	}
	e.act383Put(month, 0, "9")
	e.saveNow("9")
	if was == "9" || !strings.Contains(act350Texts(files, moreFiles(e.td)), "to_month: 9") {
		t.Errorf("9 typed over %s is not in the files", was)
	}
	e.open("/liabilities/products")
	e.open(page)
	e.wait(`(document.querySelector("` + month + `") || {}).value === "9"`)
}

// An endowment payment whose year or share is cleared is left out of the
// file: the page says so. A payment just added says nothing.
func TestSurvivalPaymentLeftOutIsSaid(t *testing.T) {
	const page, line = "/product/endowment/features", "[data-sb-left-out]"
	for _, box := range []string{`[data-sb-row="1"] .sb-year input`, `[data-sb-row="1"] .sb-share input`} {
		e := newEnv(t)
		e.open(page)
		e.wait(`!!document.querySelector(` + jsString(box) + `) && document.querySelector("` + line + `").textContent === ""`)
		e.act383Put(box, 0, "")
		e.wait(`document.querySelector("` + line + `").textContent === "One payment is left out when saved: the year or the share is blank."`)
		e.saveNow(box)
		if got := e.readFile("liability_assumptions_endowment.yaml"); strings.Contains(got, "policy_year: 10,") || !strings.Contains(got, "policy_year: 15") {
			t.Errorf("%s cleared, the file:\n%s", box, got)
		}
		e.open("/liabilities/products")
		e.open(page)
		e.wait(`document.querySelectorAll("[data-sb-row]").length === 2 && document.querySelector("` + line + `").textContent === ""`)
	}
}

// Moneyness points: a value left blank runs as 1, shown in its box; a point
// with no moneyness is not used, and the page says so. Points out of order
// are not saved.
func TestMoneynessPointsShowWhatIsUsed(t *testing.T) {
	const page, file, boxes, unused = "/product/fia/riders/0", "liability_assumptions_fia.yaml", `[data-points="lapse_factor_by_moneyness"] [data-point="1"] input`, "[data-points-unused]"
	e := newEnv(t)
	writeTo(t, filepath.Join(e.td, file), strings.Replace(e.readFile(file), "  contract:\n", "  contract:\n    glwb:\n      withdrawal_pct: 0.05\n      lapse_factor_by_moneyness: [{moneyness: 1, value: 1}, {moneyness: 1.5, value: 0.6}, {moneyness: 2, value: 0.3}]\n", 1))
	e.open(page)
	e.wait(`document.querySelectorAll(` + jsString(boxes) + `).length === 2 && document.querySelector("` + unused + `").textContent === ""`)
	files := moreFiles(e.td)
	e.act383Put(boxes, 0, "1")
	e.act383PutBack("must be above the moneyness before it (1)", files)
	e.act383Put(boxes, 0, "1.5")
	e.act383Put(boxes, 1, "")
	blank := `(() => { const b = document.querySelectorAll(` + jsString(boxes) + `)[1]; return !!b && b.value === "" && b.placeholder === "1"; })()`
	e.wait(blank)
	e.saveNow("a value left blank")
	e.open("/liabilities/products")
	e.open(page)
	e.wait(blank)
	const words = "One point is not used: the moneyness is blank."
	e.act383Put(boxes, 0, "")
	e.wait(`document.querySelector("` + unused + `").textContent === "` + words + `"`)
	e.saveNow("a moneyness left blank")
	e.open("/liabilities/products")
	e.open(page)
	e.wait(`(document.querySelector("` + unused + `") || {}).textContent === "` + words + `"`)
}

// A jump table the loader refuses (points out of order, a shock lapse of 1)
// was written, "Saved" beside the loader's error: the file is put back.
func TestJumpTableRefusedIsPutBack(t *testing.T) {
	const table = `[data-key="post_level_term.shock_lapse_by_jump_ratio"] `
	e := newEnvWith(t, strings.Replace(e2eProjection, "assumptions: liability_assumptions_term.yaml,", "assumptions: liability_assumptions_term_plt.yaml,", 1))
	e.open("/product/term/features/post_level_term")
	ratio, lapse := table+`input[aria-label="jump ratio"]`, table+`input[aria-label="shock lapse"]`
	e.wait(`!!document.querySelector(` + jsString(ratio) + `)`)
	files := moreFiles(e.td)
	e.act383Put(ratio, 1, "1.5")
	e.act383PutBack("jump ratio 1.5 must be above the one before (1.5)", files)
	e.act383Put(ratio, 1, "2.5")
	e.act383Put(lapse, 1, "1")
	e.act383PutBack("shock lapse 1 is outside [0, 1)", files)
	e.act383Put(lapse, 1, "0.31")
	e.saveNow("corrected")
	if got := e.readFile("liability_assumptions_term_plt.yaml"); !strings.Contains(got, "[2.5, 0.31]") {
		t.Errorf("corrected, the file:\n%s", got)
	}
}
