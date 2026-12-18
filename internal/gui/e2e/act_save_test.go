//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// formatLine is the format_version line a save writes into a file of an
// older format (emitDocText saves a file in the current format).
var formatLine = regexp.MustCompile(`(?m)^format_version: \d+\n\n?`)

// savedOnly fails unless the file at path is before with each old → new
// replacement made and nothing else: every comment and every other line as
// it was (the format_version line aside).
func savedOnly(t *testing.T, path string, before []byte, oldNew ...string) {
	t.Helper()
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(oldNew...).Replace(string(before))
	if formatLine.ReplaceAllString(string(after), "") != formatLine.ReplaceAllString(want, "") {
		t.Errorf("%s after the save:\n%s\nwant:\n%s", filepath.Base(path), after, want)
	}
}

// ACT-51: one Save on the starter's bm_fia › Valuation settings changes
// only the annuitization purchase rate; the file still loads and every
// bm_fia page still opens.
func TestACT51ValuationSettingsSave(t *testing.T) {
	e := appFixStarter(t)
	file := filepath.Join(e.td, "config", "assumptions", "indexed_annuity.yaml")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const rate = "[id='field-fixed_indexed_annuity.contract.annuitization_purchase.rate'] input"
	e.open("/product/bm_fia/valuation")
	e.wait(`document.querySelector(` + jsString(rate) + `)?.value === "0.015" && ` + quiet)
	e.typeIn(rate, "0.02")
	e.appFixSave()
	savedOnly(t, file, before, "rate: 0.015, current_rates_if_better", "rate: 0.02, current_rates_if_better")
	for _, route := range []string{"/product/bm_fia/valuation", "/product/bm_fia/strategies", "/product/bm_fia/mortality"} {
		e.open(route)
		e.wait(`!!document.querySelector("#main [id^='field-']") && ` + quiet)
		var banners string
		e.js(`document.getElementById("banners").textContent`, &banners)
		if banners != "" {
			t.Errorf("%s after the save: %s", route, banners)
		}
	}
	e.open("/product/bm_fia/valuation")
	e.wait(`document.querySelector(` + jsString(rate) + `)?.value === "0.02" && ` + quiet)
	e.noErrors("bm_fia after the save")
}

// ACT-52: a sensitivity's Every product page still lists the products'
// inputs after a Save on the projection page (Dates), which writes the
// projection's own file (all_blocks.projection.yaml, extending
// ../projection.yaml).
func TestACT52EveryProductAfterProjectionSave(t *testing.T) {
	e := appFixStarter(t)
	e.open("/sensitivities/new")
	e.wait(`!!document.getElementById("sensName")`)
	e.typeIn("#sensName", "walk_sensitivity")
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/walk_sensitivity/products") && !!document.querySelector("#rail nav.list a[data-section=lapse]")`)
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-readback")`)
	e.projGo("dates")
	const years = "#main input[aria-label='Projection horizon']"
	e.wait(`!!document.querySelector(` + jsString(years) + `) && ` + quiet)
	e.typeIn(years, "2")
	e.appFixSave()
	if _, err := os.Stat(filepath.Join(e.td, "config", "projections", "all_blocks.projection.yaml")); err != nil {
		t.Fatalf("the projection save wrote no file of its own: %v", err)
	}
	e.open("/sensitivity/walk_sensitivity/products")
	e.wait(quiet)
	var page struct {
		Sections int
		Text     string
	}
	e.js(`({Sections: document.querySelectorAll("#rail nav.list a[data-section]").length, Text: document.getElementById("main").textContent})`, &page)
	if page.Sections == 0 || strings.Contains(page.Text, "nothing to edit") {
		t.Fatalf("Every product after the projection save: %d sections, %q", page.Sections, page.Text)
	}
	e.wait(`!!document.querySelector("#rail nav.list a[data-section=lapse]")`)
	e.noErrors("Every product after the projection save")
}

// ACT-57: a Save keeps the file's comments and unchanged lines, a value
// inside a block written on one line ({rate: 0}) included; putting the
// value back gives the file as it was.
func TestACT57SaveKeepsComments(t *testing.T) {
	e := appFixStarter(t)
	file := filepath.Join(e.td, "config", "assets", "bond_assumptions.yaml")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const rate = "[id='field-defaults.rate'] input[type=text]"
	e.open("/asset/us_preneed%20bonds/credit")
	e.wait(`document.querySelector(` + jsString(rate) + `)?.value === "0" && ` + quiet)
	e.typeIn(rate, "0.002")
	e.appFixSave()
	savedOnly(t, file, before, "defaults: {rate: 0}", "defaults: {rate: 0.002}")
	e.reload()
	e.wait(`document.querySelector(` + jsString(rate) + `)?.value === "0.002" && ` + quiet)
	e.typeIn(rate, "0")
	e.appFixSave()
	savedOnly(t, file, before)
}
