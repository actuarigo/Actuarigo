//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TB4 (D4, D5): a treaty's YRT rates on Table and its expense allowance
// by policy year each open the one table page (tablepage.js on the
// treaty's key, reinsurance/<n>/table:<key>); untouched, Save leaves the
// treaty file and the rate table byte-identical; an allowance edited on
// its page is written back inline, in its own form.
func TestTB4TreatyTablePages(t *testing.T) {
	e := newEnv(t)
	tf := filepath.Join(e.td, "reinsurance_preneed.yaml")
	rt := filepath.Join(e.td, "yrt_rates_made_up.csv")
	before, _ := os.ReadFile(tf)
	rates, _ := os.ReadFile(rt)

	// The YRT treaty (1): its rates on Table open their table page.
	e.open("/product/preneed_re/reinsurance/1")
	e.wait(`!!document.querySelector('#treaty-page [data-row="rates"] a[data-table-open], #treaty-page .num[data-field="YRT rates"] a[data-table-open]')`)
	var href string
	e.js(`document.querySelector('#treaty-page .num[data-field="YRT rates"] a[data-table-open]').getAttribute("href")`, &href)
	if href != "#/product/preneed_re/reinsurance/1/table:rates" {
		t.Errorf("YRT rates open %q", href)
	}
	e.clickSel(`#treaty-page .num[data-field="YRT rates"] a[data-table-open]`)
	e.wait(`location.hash === "#/product/preneed_re/reinsurance/1/table:rates" && !!document.querySelector("#treaty-table-page [data-table-page-of='treaty.rates'] td input")`)
	var st struct{ Name, Title, Format string }
	e.js(`({ Name: document.querySelector("[data-table-name]").textContent, Title: document.getElementById("page-title").textContent, Format: document.querySelector("[data-table-page-of]").dataset.tableFormat || "" })`, &st)
	if st.Name != "yrt_rates_made_up.csv" || st.Title != "YRT rates" || st.Format != "generic" {
		t.Errorf("the YRT rates' table page: %+v", st)
	}
	e.wait(`document.querySelector("[data-used-by]").textContent !== ""`)
	var used string
	e.js(`document.querySelector("[data-used-by]").textContent`, &used)
	if used != "Used by preneed_re › YRT rates of yrt_xs_600" {
		t.Errorf("the YRT table's Used by %q", used)
	}
	e.screenshot("tb4_treaty_yrt_table")
	e.save()
	e.wait(`!document.querySelector(".unsaved:not(.hidden)")`)
	if a, _ := os.ReadFile(tf); !bytes.Equal(a, before) {
		t.Errorf("an untouched save changed the treaty file:\n%s", a)
	}
	if a, _ := os.ReadFile(rt); !bytes.Equal(a, rates) {
		t.Error("an untouched save changed the rate table")
	}

	// The coinsurance (0): its allowance by policy year is a Table field,
	// no ranges under it, opening its page.
	e.open("/product/preneed_re/reinsurance/0")
	al := `[data-keys="allowance_pct_of_premium_by_policy_year"]`
	e.wait(`!!document.querySelector('` + al + ` a[data-table-open]')`)
	var ranges bool
	e.js(`!!document.querySelector('`+al+` [data-list-ranges], `+al+` .ranges')`, &ranges)
	if ranges {
		t.Error("the allowance still shows its years as ranges under the field")
	}
	e.clickSel(al + ` a[data-table-open]`)
	e.wait(`location.hash === "#/product/preneed_re/reinsurance/0/table:allowance_pct_of_premium_by_policy_year" && !!document.querySelector("[data-table-page-of='treaty.allowance_pct_of_premium_by_policy_year'] [data-index-cell]")`)
	e.screenshot("tb4_treaty_allowance_table")
	e.save()
	e.wait(`!document.querySelector(".unsaved:not(.hidden)")`)
	if a, _ := os.ReadFile(tf); !bytes.Equal(a, before) {
		t.Errorf("an untouched save of the allowance changed the treaty file:\n%s", a)
	}
	// An edit on the page: year 2's share; saved inline in its own form.
	// The save before it draws the table again: act waits for the page to be quiet and the cell drawn.
	if !e.act(`(() => { const i = document.querySelectorAll("[data-table-page-of] td input:not([data-index-cell])")[1]; if (!i) return false; i.value = "0.12"; i.dispatchEvent(new Event("input")); return true; })()`) {
		t.Fatal("no second share on the allowance's table page")
	}
	e.save()
	e.wait(`!document.querySelector(".unsaved:not(.hidden)")`)
	got, _ := os.ReadFile(tf)
	// The year edited, and nothing else in the file: its first year's
	// spelling, and the other treaty with its rates' lines and note.
	if want := strings.Replace(string(before), "allowance_pct_of_premium_by_policy_year: [0.60, 0.10]", "allowance_pct_of_premium_by_policy_year: [0.60, 0.12]", 1); want == string(before) || string(got) != want {
		t.Errorf("the treaty file after the edit:\n%s", strings.Join(lineDiff([]byte(want), got), "\n"))
	}
	e.noErrors("treaty table pages")
}

// TB4 (D13): Varies by… on the YRT rates opens the field picker in place;
// on a dynamic lapse input, a field picked draws the varied block at once.
func TestTB4TreatyAndDynamicVaries(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed_re/reinsurance/1")
	src := `#treaty-page .num[data-field="YRT rates"] .src`
	e.wait(`!!document.querySelector('` + src + `')`)
	e.clickSel(src)
	e.wait(`!!document.querySelector('.kmenu button[data-value="more:Varies by…"]')`)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by]')`)
	var under bool
	e.js(`(() => { const m = document.querySelector('.kmenu[data-menu=varies-by]'); return !!m.anchor && !!m.anchor.closest('#treaty-page'); })()`, &under)
	if !under {
		t.Error("the picker is not under the YRT rates")
	}
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="dim:plan"]`)
	e.wait(`!!document.querySelector('#treaty-page [data-row="rates"] .varies, #treaty-page [data-keys="rates"] .varies')`)

	e.noErrors("varies by on the treaty")

	// Dynamic lapse on the UL line.
	e = newEnv(t)
	e.open("/product/ul/lapse/dynamic")
	e.js(`(async () => { for (const s of document.querySelectorAll('[data-master]:not(.on) .switch input')) { s.click(); await new Promise(r => setTimeout(r, 80)); } return true; })()`, nil)
	sc := `[data-dyn="scalar"] .src`
	e.wait(`!!document.querySelector('` + sc + `')`)
	e.clickSel(sc)
	e.wait(`!!document.querySelector('.kmenu button[data-value="more:Varies by…"]')`)
	e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="dim:sex"]')`)
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="dim:sex"]`)
	// The block's rules in place, a rule per sex (no longer the one block).
	e.wait(`!!document.querySelector('#main .varies') && ![...document.querySelectorAll('#main [data-dyn="scalar"]')].some((x) => !x.closest('.varies'))`)
	e.noErrors("varies by on the treaty and dynamic lapse")
}

// TB4 (D4): a key a lifetime income rider's page draws as a table file
// (its withdrawal table) opens its own table page, not the rider's.
func TestTB4RiderTablePage(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	f := filepath.Join(e.td, "fia_glwb.yaml")
	raw, _ := os.ReadFile(f)
	s := string(raw)
	at := strings.Index(s, "      withdrawal_pct_by_age:\n")
	end := strings.Index(s, "      utilization_by_age:")
	if at < 0 || end < at {
		t.Fatal("test setup: fia_glwb.yaml's withdrawal steps moved")
	}
	os.WriteFile(f, []byte(s[:at]+"      withdrawal_pct_table: glwb_wd.csv\n"+s[end:]), 0o644)
	os.WriteFile(filepath.Join(e.td, "glwb_wd.csv"), []byte("attained_age,years_waited,rate\n60,0,0.04\n60,1,0.045\n61,0,0.041\n61,1,0.046\n"), 0o644)
	e.open("/product/fiag/riders/0")
	e.wait(`!!document.querySelector('a[data-table-page$="withdrawal_pct_table"], a[href$="withdrawal_pct_table"]')`)
	var href string
	e.js(`document.querySelector('a[href*="/table:"][href$="withdrawal_pct_table"]')?.getAttribute("href") || [...document.querySelectorAll('a.chev[data-table-page]')].map(a => a.getAttribute("href")).join(" ")`, &href)
	if href != "#/product/fiag/riders/table:fixed_indexed_annuity.contract.glwb.withdrawal_pct_table" {
		t.Errorf("the withdrawal table opens %q", href)
	}
	e.noErrors("a rider's table page")
}

// TB4 (D13): Varies by… picked for real on an income rider's steps by
// attained age and on a secondary guarantee's minimum premium table shows
// the rules in place at once (each before showed only "varies by
// policy", or nothing).
func TestTB4VariesInPlaceWidgets(t *testing.T) {
	pick := func(e *env, src string) {
		e.t.Helper()
		e.wait(`!!document.querySelector('` + src + `')`)
		e.js(`(document.querySelector('`+src+`').scrollIntoView({ block: "center" }), true)`, nil)
		e.clickSel(src)
		e.wait(`!!document.querySelector('.kmenu button[data-value="more:Varies by…"]')`)
		e.clickSel(`.kmenu button[data-value="more:Varies by…"]`)
		e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value="dim:sex"]')`)
		e.clickSel(`.kmenu[data-menu=varies-by] button[data-value="dim:sex"]`)
	}
	e := newEnvWith(t, walkProjection)
	e.open("/product/fiag/riders/0")
	pick(e, `[data-table-key$="utilization_by_age"] .num .src`)
	e.wait(`!!document.querySelector('[data-steps-rules="utilization_by_age"] .rules [data-age-steps]')`)
	var n int
	e.js(`document.querySelectorAll('[data-steps-rules="utilization_by_age"] .rules [data-age-steps]').length`, &n)
	if n < 2 {
		t.Errorf("the utilization varied by sex shows %d rules' steps in place, want one per rule", n)
	}
	e.noErrors("an income rider's steps varied")

	e = newEnvWith(t, walkProjection)
	e.open("/product/ulsg/features/secondary_guarantees")
	e.js(`(async () => { for (const s of document.querySelectorAll('[data-master]:not(.on) .switch input')) { s.click(); await new Promise(r => setTimeout(r, 80)); } for (const hd of document.querySelectorAll('#main .item .ihead')) { if (!hd.closest('.item').querySelector('.ibody')) { hd.click(); await new Promise(r => setTimeout(r, 80)); } } return true; })()`, nil)
	pick(e, `[data-part="minimum_premium_annual"] .num .src`)
	e.wait(`!!document.querySelector('#main [data-part="minimum_premium_annual"] .rules')`)
	e.noErrors("a guarantee's minimum premium table varied")
}
