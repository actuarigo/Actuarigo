//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// SN2b: a product's sensitivity on the product page (
// SN2b_product_pages): the routes and the old ones' redirects, the
// frame, the crumb and the index; the widgets in sensitivity mode; the
// every-product union; the read-backs; a base table read only and copied;
// an untouched Save writing nothing. On the ALM starter (sn2aEnv: lapse_all
// over every product, lapse_fda over its one product) and the life
// fixture (newEnv).

func TestSN2bRoutesAndFrame(t *testing.T) {
	e, model := sn2aEnv(t)
	one := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	before, _ := os.ReadFile(one)
	// A sensitivity with an every-product file and fda's own.
	sp := filepath.Join(model, "sensitivities.yaml")
	raw, _ := os.ReadFile(sp)
	os.WriteFile(sp, append(raw, []byte("  - name: both\n    all_lines: sens/all_lapse_all.yaml\n    lines:\n      fda: sens/fda_lapse_fda.yaml\n")...), 0o644)

	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	e.wait(`!!document.getElementById("page-title") && !!document.querySelector("[id='field-lapse.scalar'] .num")`)
	var page struct {
		Crumb, Title, Head, Main string
		Rail                     []string
		Save, Strip              bool
	}
	read := func() {
		e.js(`({ Crumb: document.getElementById("page-crumb").textContent, Title: document.getElementById("page-title").textContent,
			Head: document.getElementById("sens-head").textContent, Main: document.getElementById("main").textContent,
			Rail: [...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent),
			Save: !!document.querySelector("#page-foot #btnSave"), Strip: !!document.querySelector("#strip:not(.hidden) #btnDone:not(.hidden)") })`, &page)
	}
	read()
	if page.Crumb != "Sensitivities › lapse_fda › fda › Surrenders" || page.Title != "Surrenders" {
		t.Errorf("the frame: crumb %q, title %q", page.Crumb, page.Title)
	}
	if !strings.HasPrefix(page.Head, "lapse_fdafda · Fixed deferred annuity") {
		t.Errorf("the index's head: %q", page.Head)
	}
	if slices.Contains(page.Rail, "Policies") || slices.Contains(page.Rail, "Reinsurance") || !slices.Contains(page.Rail, "Surrenders") {
		t.Errorf("the index: %v", page.Rail)
	}
	if !page.Save || strings.Contains(page.Main, "This file changes another") || strings.Contains(page.Main, "A new file") || strings.Contains(page.Main, ".yaml") {
		t.Errorf("the footer's Save, no banner, no file name: %+v", page)
	}
	e.screenshot("sn2b_one_lapse")
	// Scale × and Add + each lead to their help (§3.3).
	e.clickSel("[id='field-lapse.scalar'] .src")
	e.wait(`document.querySelectorAll(".kmenu [data-help='#/help/operators']").length === 2`)
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)

	// Moving between sections keeps the page; the crumb follows.
	e.clickSel("#rail nav.list a[data-section=mortality]")
	e.wait(`location.hash === "#/sensitivity/lapse_fda/product/fda/mortality" && document.getElementById("page-title").textContent === "Mortality"`)

	// An untouched Save writes nothing: the file is byte-identical.
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(one); string(after) != string(before) {
		t.Errorf("an untouched save wrote:\n%s", after)
	}

	// The old route goes to the new page, its section kept.
	e.open("/sensitivities/override/" + enc(one) + "?product=fda&line=fda&s=section-Mortality")
	e.wait(`location.hash.startsWith("#/sensitivity/lapse_fda/product/fda/mortality")`)
	all := filepath.Join(model, "sens", "all_lapse_all.yaml")
	e.open("/sensitivities/override/" + enc(all) + "?all=1&product=fda")
	e.wait(`location.hash.startsWith("#/sensitivity/lapse_all/products/")`)

	// Every product: its crumb, its head, the read-back per product.
	e.open(sensRoute("lapse_all", "", "lapse"))
	e.wait(`!!document.querySelector("[id='field-lapse.scalar'] .num") && !!document.querySelector("[data-per-product]")`)
	read()
	if page.Crumb != "Sensitivities › lapse_all › Every product › Surrenders" || page.Head != "lapse_allEvery product" {
		t.Errorf("every product's frame: %q, head %q", page.Crumb, page.Head)
	}
	var per string
	e.js(`document.querySelector("[data-per-product]").textContent`, &per)
	if !strings.HasPrefix(per, "Read-backs are per product: open a product") || !strings.Contains(per, "fda") {
		t.Errorf("every product's read-back: %q", per)
	}
	if strings.Contains(page.Main, "No commissions are paid") || strings.Contains(page.Main, "Changes every product") {
		t.Errorf("every product's page describes the file: %s", page.Main)
	}
	e.screenshot("sn2b_every_lapse")

	// A sensitivity with several files: the head's menu switches between
	// them, the section kept.
	e.open(sensRoute("both", "", "mortality"))
	e.wait(`!!document.getElementById("sens-products")`)
	e.clickSel("#sens-products")
	e.wait(`!!document.querySelector(".kmenu button[data-value=fda]")`)
	e.clickSel(".kmenu button[data-value=fda]")
	e.wait(`location.hash === "#/sensitivity/both/product/fda/mortality" && !!document.querySelector("#sens-head")`)
	e.noErrors("SN2b routes and frame")
}

// The crediting rates on one product: each number its own field, on Base
// while it is the base's; the renewal choice Base first; one number
// changed saves the block and nothing else; Base puts it back.
func TestSN2bCreditingParts(t *testing.T) {
	e, model := sn2aEnv(t)
	one := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	base := filepath.Join(model, "liability_assumptions.yaml")
	baseBefore, _ := os.ReadFile(base)
	e.open(sensRoute("lapse_fda", "fda", "crediting"))
	const spread = "[data-spread-of=renewal]"
	e.wait(`!!document.querySelector("` + spread + ` .num")`)
	var st struct {
		Spread, Floor, Stub string
		Seg                 []string
		Tinted              int
	}
	read := func() {
		e.js(`({ Spread: document.querySelector("`+spread+` .num").dataset.source, Floor: document.querySelector("[data-part=floor] .num").dataset.source,
			Stub: document.querySelector("[data-part=stub] .num").dataset.source,
			Seg: [...document.querySelectorAll(".kcrediting .seg[data-seg='Renewal rate is'] label")].map((l) => l.textContent),
			Tinted: document.querySelectorAll(".kcrediting .num.linked").length })`, &st)
	}
	read()
	if st.Spread != "base" || st.Floor != "base" || st.Stub != "base" || st.Tinted != 0 || len(st.Seg) == 0 || !strings.HasPrefix(st.Seg[0], "Base · ") {
		t.Errorf("crediting on Base: %+v", st)
	}
	e.screenshot("sn2b_one_crediting")
	e.sensPick(spread, "value")
	e.wait(`document.querySelector("` + spread + ` .num").dataset.source === "value"`)
	e.typeIn(spread+" .num input", "-0.02")
	e.wait(`document.querySelector("` + spread + ` .num").classList.contains("linked")`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	got := sensKeys(t, one)
	if !strings.Contains(got, "spread: -0.02") || strings.Contains(got, "lapse:") || strings.Contains(got, "mortality") {
		t.Errorf("the override: %s", got)
	}
	if after, _ := os.ReadFile(base); string(after) != string(baseBefore) {
		t.Error("the base's assumptions file changed")
	}
	// A route naming no section opens the one holding the first change.
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_fda", "fda", ""))
	e.wait(`location.hash.startsWith("#/sensitivity/lapse_fda/product/fda/crediting")`)
	// Reopened: the spread the sensitivity's, the floor still on Base.
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_fda", "fda", "crediting"))
	e.wait(`!!document.querySelector("` + spread + ` .num")`)
	read()
	if st.Spread == "base" || st.Floor != "base" {
		t.Errorf("reopened: %+v", st)
	}
	// Base on the spread puts the base's back (asked first).
	e.sensPick(spread, "base")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Use the base")
	e.wait(`document.querySelector("` + spread + ` .num").dataset.source === "base"`)
	e.noErrors("SN2b crediting")
}

// Every product: a block its widget draws whole is on Base, the products'
// own; Value draws the product page's widget, blank, nothing written until
// typed.
func TestSN2bEveryProductBlock(t *testing.T) {
	e, model := sn2aEnv(t)
	all := filepath.Join(model, "sens", "all_lapse_all.yaml")
	before, _ := os.ReadFile(all)
	e.open(sensRoute("lapse_all", "", "crediting"))
	const cred = "[id='field-account_value.crediting']"
	e.wait(`!!document.querySelector("` + cred + ` .num[data-source=base]")`)
	var text string
	e.js(`document.querySelector("`+cred+` .num .txt").textContent`, &text)
	if text == "" {
		t.Error("the crediting's Base reads nothing")
	}
	e.screenshot("sn2b_every_crediting")
	e.sensPick(cred, "value")
	e.wait(`!!document.querySelector("` + cred + ` .kcrediting")`)
	var saved bool
	e.js(saveClick, &saved)
	if after, _ := os.ReadFile(all); string(after) != string(before) {
		t.Errorf("Value picked and nothing typed wrote:\n%s", after)
	}
	e.noErrors("SN2b every product block")
}

// A table the base reads opens read only from a sensitivity; "Change it in
// this sensitivity" copies it into the sensitivity's folder, and the
// field reads the copy (P9).
func TestSN2bBaseTableCopied(t *testing.T) {
	e, model := sn2aEnv(t)
	one := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	e.open(sensRoute("lapse_fda", "fda", "mortality"))
	e.wait(`!!document.querySelector("[id='field-mortality.table'] .num[data-source=base]")`)
	e.open(sensRoute("lapse_fda", "fda", "mortality/table"))
	e.wait(`!!document.querySelector("[data-sens-base-table]") && document.querySelector("[data-group=Values]").inert`)
	e.screenshot("sn2b_base_table")
	e.clickSel("[data-sens-copy]")
	e.wait(`!document.querySelector("[data-sens-base-table]") && !!document.querySelector(".ktablepage")`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	got := sensKeys(t, one)
	if !strings.Contains(got, "tables/") {
		t.Errorf("the override does not read the copy: %s", got)
	}
	copies, _ := filepath.Glob(filepath.Join(model, "sens", "tables", "*.csv"))
	if len(copies) != 1 {
		t.Errorf("the sensitivity's copies: %v", copies)
	}
	// The copy's Used by names the sensitivity.
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_fda", "fda", "mortality/table"))
	e.wait(`/fda in lapse_fda/.test((document.querySelector("[data-used-by]") || {}).textContent || "")`)
	e.noErrors("SN2b base table")
}

// A by-year list the base writes in its own file opens read only from a
// sensitivity too, its shape and values inert, with "Change it in this
// sensitivity"; nothing is written until a cell is typed, then the list
// is the sensitivity's (P3, P9). The product page's is edited as before.
func TestSN2bBaseListTableReadOnly(t *testing.T) {
	e, model := sn2aEnv(t)
	one := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	before := sensKeys(t, one)
	const page = "lapse/table:lapse.rates_by_policy_year"
	const cell = `.ktablepage [data-group=Values] input[data-row="0"][data-col="0"]`
	e.open("/product/fda/" + page)
	e.wait(`!!document.querySelector('` + cell + `')`)
	var st struct{ Base, ValuesInert, ShapeInert bool }
	read := func() {
		e.js(`({ Base: !!document.querySelector("[data-sens-base-table]"), ValuesInert: document.querySelector("[data-group=Values]").inert,
			ShapeInert: document.querySelector("[data-group=Shape]").inert })`, &st)
	}
	read()
	if st.Base || st.ValuesInert || st.ShapeInert {
		t.Errorf("the product page's table page: %+v", st)
	}
	e.open(sensRoute("lapse_fda", "fda", page))
	e.wait(`!!document.querySelector("[data-sens-base-table]") && !!document.querySelector('` + cell + `')`)
	read()
	if !st.ValuesInert || !st.ShapeInert {
		t.Errorf("the base's list on a sensitivity: %+v", st)
	}
	e.screenshot("sn2b_base_list_table")
	var saved bool
	e.js(saveClick, &saved)
	if got := sensKeys(t, one); got != before {
		t.Errorf("an untouched Save wrote: %s", got)
	}
	e.clickSel("[data-sens-copy]")
	e.wait(`!document.querySelector("[data-sens-base-table]") && !document.querySelector("[data-group=Values]").inert && !!document.querySelector('` + cell + `')`)
	if got := sensKeys(t, one); got != before {
		t.Errorf("Change it in this sensitivity wrote before a cell was typed: %s", got)
	}
	e.typeIn(cell, "0.07")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	if got := sensKeys(t, one); !strings.Contains(got, "rates_by_policy_year") || !strings.Contains(got, "0.07") {
		t.Errorf("the sensitivity's list: %s", got)
	}
	e.noErrors("SN2b base list table")
}

// Every product over several product types (the life fixture): the
// union of their layouts, a row once, a row some products do not take
// saying which in its tooltip; no Policies or Reinsurance.
func TestSN2bEveryProductUnion(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.td, "sens", "all_union.yaml")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("format_version: 2\n"), 0o644)
	e.openSens("union", "", file, "charges")
	if r := e.railSections(); slices.Contains(r, "Policies") || slices.Contains(r, "Reinsurance") || !slices.Contains(r, "Lapse") {
		t.Errorf("the index: %v", r)
	}
	var u struct {
		Takers string
		Dups   []string
	}
	e.js(`(() => { const ids = [...document.querySelectorAll(".kpage [id^='field-']")].map((x) => x.id);
		return { Takers: (document.querySelector("[data-takers]") || { dataset: {} }).dataset.takers || "", Dups: ids.filter((x, i) => ids.indexOf(x) !== i) }; })()`, &u)
	if !strings.Contains(u.Takers, "; not ") || len(u.Dups) != 0 {
		t.Errorf("the union: %+v", u)
	}
	e.screenshot("sn2b_every_union")
	e.noErrors("SN2b union")
}
