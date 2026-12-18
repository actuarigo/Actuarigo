//go:build e2e

package e2e

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mainText is the framed page's text as drawn.
func (e *env) mainText() string {
	e.t.Helper()
	var s string
	e.js(`document.getElementById("main").innerText`, &s)
	return s
}

// filesHolding are the model's YAML files whose text holds s.
func filesHolding(t *testing.T, dir, s string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".yaml") {
			if raw, _ := os.ReadFile(p); strings.Contains(string(raw), s) {
				out = append(out, p)
			}
		}
		return nil
	})
	return out
}

// A new endowment's survival benefits: + Add a payment, the row left
// untouched, shows no message (the blank row is not written); its share
// typed, it is saved.
func TestLeftoversG3SurvivalBlankRow(t *testing.T) {
	e := appFixStarter(t)
	e.newProduct("endowment", "g3_endowment")
	e.toSection("features")
	const ft = "#feature-survival_benefits"
	e.clickSel(ft + " .switch")
	e.wait(`!!document.querySelector("` + ft + ` [data-sb-add]")`)
	e.clickSel(ft + " [data-sb-add]")
	e.wait(`!!document.querySelector("` + ft + ` [data-sb-row='0']")`)
	time.Sleep(1500 * time.Millisecond)
	e.quietPage()
	if txt := e.mainText(); strings.Contains(txt, "[0]") || strings.Contains(txt, "pct_of_face") || strings.Contains(txt, "policy_year") {
		e.screenshot("g3_survival_blank_row")
		t.Errorf("an untouched new payment shows a message:\n%s", txt)
	}
	e.typeIn(ft+` [data-sb-row="0"] input[aria-label="Share of face"]`, "0.25")
	e.appFixSave()
	if got := filesHolding(t, e.td, "pct_of_face: 0.25"); len(got) == 0 {
		t.Error("the payment with its share typed is not saved")
	}
	e.noErrors("survival benefits blank row")
}

// A new IUL on us_ulsg.csv: Current balances' read-back says the fields
// with no column picked are not picked (the file has columns of those
// names); Add strategy opens a strategy with a blank name, the crumb a
// plain "Strategy n", and saving writes no name.
func TestLeftoversG3NewIUL(t *testing.T) {
	e := appFixStarter(t)
	e.newProductWith("iul", "g3_iul", "", []string{"inforce"}, "us_ulsg.csv")
	e.toSection("balances")
	e.wait(`/records/.test(document.getElementById("main").innerText)`)
	if txt := e.mainText(); strings.Contains(txt, "not in the file") || !strings.Contains(txt, "no column picked") {
		t.Errorf("Current balances' read-back:\n%s", txt)
	}
	e.toSection("strategies")
	e.wait(`!!document.querySelector("[data-add-strategy]")`)
	e.clickSel("[data-add-strategy]")
	e.wait(`!!document.querySelector(".kstrat[data-strategy='']")`)
	var got struct{ Name, Title, Crumb string }
	e.js(`({ Name: document.querySelector("[data-field=Name] input").value, Title: document.getElementById("page-title").textContent,
		Crumb: document.getElementById("page-crumb").textContent })`, &got)
	if got.Name != "" || !strings.HasPrefix(got.Title, "Strategy ") || strings.Contains(got.Crumb, "STRATEGY") {
		t.Errorf("a new strategy: %+v, want a blank name and a plain Strategy n", got)
	}
	e.appFixSave()
	if fs := filesHolding(t, e.td, "STRATEGY"); len(fs) > 0 {
		t.Errorf("a name written for the new strategy: %v", fs)
	}
	e.noErrors("a new IUL strategy")
}

// The starter's pages: bm_fia's Fixed account › File columns says nothing
// of no strategy columns found beside its working mapping; bm_spia's
// improvement scale gets no "read once per policy" warning and its
// read-back names the scale plainly; us_wl's reversionary bonus has no
// note about strategies; bm_myga's Rate declared every takes no fraction
// of a month.
func TestLeftoversG3StarterPages(t *testing.T) {
	e := appFixStarter(t)

	e.open("/product/bm_fia/fixed")
	e.wait(`[...document.querySelectorAll("#main a, #main .row")].some((x) => /File columns/.test(x.textContent))`)
	e.act(`(() => { const a = [...document.querySelectorAll("#main a")].find((x) => /File columns/.test(x.textContent)); if (!a) return false; a.click(); return true; })()`)
	e.wait(`!!document.querySelector("dialog#file-columns[open]")`)
	e.quietPage()
	var note string
	e.js(`document.querySelector("dialog#file-columns").innerText`, &note)
	if strings.Contains(note, "No strategy columns found") || !strings.Contains(note, "One column, | between strategies") {
		t.Errorf("File columns:\n%s", note)
	}
	e.js(`(() => { document.querySelector("dialog#file-columns").close(); return true; })()`, nil)

	e.open("/product/bm_spia/mortality")
	e.wait(`/scale_g2_anb\.csv's rates by attained age/.test((document.querySelector('[data-readback-for="mortality"]') || {}).textContent || "")`)
	time.Sleep(time.Second)
	e.quietPage()
	var warns string
	e.js(`[...document.querySelectorAll("[data-warn-words], [data-warn-tip]")].map((x) => x.textContent).join(" | ")`, &warns)
	if txt := e.mainText(); strings.Contains(warns+txt, "only its first value") || strings.Contains(txt, "the scale scale_g2") {
		t.Errorf("Mortality: warnings %q\n%s", warns, txt)
	}

	e.open("/product/us_wl/dividends")
	e.wait(`!!document.querySelector("#feature-dividends .switch")`)
	e.clickSel("#feature-dividends .switch")
	e.wait(`[...document.querySelectorAll("#main label")].some((l) => l.textContent.trim() === "Reversionary bonus")`)
	e.act(`(() => { [...document.querySelectorAll("#main label")].find((l) => l.textContent.trim() === "Reversionary bonus").click(); return true; })()`)
	e.wait(`/Declared from a date/.test(document.getElementById("main").innerText)`)
	if txt := e.mainText(); strings.Contains(txt, "no strategy yet") {
		t.Errorf("the reversionary bonus shows the strategies' note:\n%s", txt)
	}

	// Left unsaved: Discard.
	e.js(`(() => { location.hash = "#/product/bm_myga/crediting"; return true; })()`, nil)
	e.wait(`!!document.querySelector("dialog[open]")`)
	e.click("dialog", "Discard")
	const gm = `input[aria-label="Rate declared every (months)"]`
	e.wait(`!!document.querySelector('` + gm + `')`)
	// Typed a key at a time: 39 on the way is a whole number, 39.6 not.
	e.typeIn(gm, "39")
	e.typeIn(gm, "39.6")
	var msg string
	e.js(`document.querySelector('[data-part=guarantee_months] [data-num-err]').textContent`, &msg)
	if msg != "Must be a whole number of months — you typed 39.6" {
		t.Errorf("39.6 months: %q", msg)
	}
	e.save()
	if fs := filesHolding(t, e.td, "guarantee_months: 39.6"); len(fs) > 0 {
		t.Errorf("a fraction of a month saved: %v", fs)
	}
	if fs := filesHolding(t, e.td, "guarantee_months: 36"); len(fs) == 0 {
		t.Error("the months before the edit are not kept")
	}
	e.noErrors("starter pages")
}
