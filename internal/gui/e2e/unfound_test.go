//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// A table the product's file names that cannot be found is the one red
// message on its page (UI02_2a, "Unfound files"): "Before this product can
// run" lists it once, naming the file in plain words, never led by an
// engine key; and the run check names an in-force file that cannot be
// found the same way.
func TestUnfoundFileIsTheOneRedMessage(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("term", "t1")
	file := filepath.Join(e.td, "liability_assumptions_t1.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\nmortality:\n") {
		t.Fatalf("no mortality block in:\n%s", raw)
	}
	os.WriteFile(file, []byte(strings.Replace(string(raw), "\nmortality:\n", "\nmortality:\n  table: not_there.csv\n", 1)), 0o644)
	later := time.Now().Add(2 * time.Second) // past the page's read of the new file (its cache is by modification time)
	os.Chtimes(file, later, later)
	e.open("/product/t1/mortality")
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main")); err != nil { // the page reads the file as written
		t.Fatal(err)
	}
	e.wait(`!!document.getElementById("readiness")`)
	e.save()
	var errs []string
	e.js(`(async () => { await new Promise(r => setTimeout(r, 500)); return [...document.querySelectorAll("#readiness [data-item=error]")].map(li => li.textContent); })()`, &errs)
	if len(errs) != 1 || errs[0] != "The mortality table file can't be found: not_there.csv" {
		var all string
		e.js(`document.getElementById("readiness").textContent + " || " + document.getElementById("main").textContent.slice(0, 600)`, &all)
		now, _ := os.ReadFile(file)
		t.Errorf("the page's red messages: %q, want the mortality table file, by label and relative path: %s\n%s", errs, all, now)
	}
	var red int
	// The red messages; the table's own input is outlined red as well,
	// marking where the file is named.
	e.js(`document.querySelectorAll("#main .note.err, #main .werr:not(:empty), #main .bad, #main .help.err, #main .errtext:not(:empty), #main [data-table-err]:not([hidden])").length`, &red)
	if red > 1 {
		var which []string
		e.js(`[...document.querySelectorAll("#main .note.err, #main .werr:not(:empty), #main .bad, #main .help.err, #main .errtext:not(:empty), #main [data-table-err]:not([hidden])")].map(x => x.className + ": " + x.textContent.slice(0, 120))`, &which)
		t.Errorf("%d red elements on the page, want the one: %q", red, which)
	}
	var raw2 string
	e.js(`document.getElementById("main").textContent + " " + document.getElementById("banners").textContent`, &raw2)
	if strings.Contains(raw2, e.td) || strings.Contains(raw2, "no such file") || strings.Contains(raw2, "open /") || strings.Contains(raw2, "can't be read:") {
		t.Errorf("an absolute path or operating-system text on the page: %q", raw2)
	}
	e.screenshot("unfound_table")

	// The in-force file: the run check names it.
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	p, _ := os.ReadFile(proj)
	if !strings.Contains(string(p), "name: t1") {
		t.Fatalf("no line t1 in:\n%s", p)
	}
	os.WriteFile(file, raw, 0o644) // the table back as it was: blank, no deaths
	text := strings.Replace(string(p), "    product: term\n", "    product: term\n    inforce: no_such_inforce.csv\n    inforce_layout: inforce/actuarigo_standard.yaml\n", 1)
	os.WriteFile(proj, []byte(text), 0o644)
	var check string
	e.js(`(async () => { const { api } = await import("./api.js"); return JSON.stringify(await api.check({ path: `+jsString(filepath.Join(e.td, "e2e_run.yaml"))+` })); })()`, &check)
	if !strings.Contains(check, "no_such_inforce.csv cannot be found") {
		t.Errorf("the run check: %s", check)
	}
}

// A lapse rates table that cannot be found: the table's row is outlined
// and says nothing more; the page's one red line names it (UI02_2b).
func TestUnfoundLapseTableIsOneRedLine(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.newProduct("ul", "u1")
	file := filepath.Join(e.td, "liability_assumptions_u1.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\nlapse:\n") {
		t.Fatalf("no lapse block in:\n%s", raw)
	}
	os.WriteFile(file, []byte(strings.Replace(string(raw), "\nlapse:\n", "\nlapse:\n  rates_table: no_lapse_table.csv\n", 1)), 0o644)
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(file, later, later)
	e.open("/product/u1/lapse")
	if err := chromedp.Run(e.ctx, chromedp.Reload(), chromedp.WaitReady("#main")); err != nil {
		t.Fatal(err)
	}
	e.wait(`!!document.getElementById("readiness")`)
	e.save()
	e.js(`(async () => { await new Promise(r => setTimeout(r, 800)); return true; })()`, nil)
	var errs []string
	e.js(`[...document.querySelectorAll("#readiness [data-item=error]")].map(li => li.textContent)`, &errs)
	if len(errs) != 1 || !strings.Contains(errs[0], "no_lapse_table.csv") || strings.Contains(errs[0], e.td) {
		t.Errorf("the red line: %q", errs)
	}
	var text string
	e.js(`document.getElementById("main").textContent + " " + document.getElementById("banners").textContent`, &text)
	if strings.Contains(text, e.td) || strings.Contains(text, "can't be read") || strings.Contains(text, "no such file") {
		t.Errorf("a second message or an absolute path on the page: %q", text)
	}
	var red int
	e.js(`document.querySelectorAll("#main .note.err, #main .werr:not(:empty), #main .bad, #main .help.err, #main .errtext:not(:empty), #main .wtext:not(:empty), #main [data-table-err]:not([hidden])").length`, &red)
	if red > 1 {
		t.Errorf("%d red elements, want the one line", red)
	}
}
