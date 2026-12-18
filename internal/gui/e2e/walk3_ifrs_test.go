//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// walk3IFRSProducts are the starter's eight products, the US life
// company's five and the Bermuda reinsurer's three.
var walk3IFRSProducts = []string{"us_preneed", "us_wl", "us_fda", "us_ulsg", "us_term", "bm_myga", "bm_fia", "bm_spia"}

// Walk finding 26: on an IFRS 17 valuation of the starter covering both
// legal entities, Liabilities' Measurement, by product lists every product
// of the two entities, in scope or not. Some products switched out (a
// whole entity's), saved and reopened: all eight rows. Every product
// switched out, saved and reopened: all eight rows, each switch off. One
// switched back in, saved and reopened: it is in scope again, the file
// marking only the other seven out.
func TestWalk3IFRSOutOfScopeRowsStay(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	model := filepath.Join(dir, "a", "b", "starter")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	cfg := filepath.Join(model, "config")
	// The starter's own IFRS 17 valuation holds the Bermuda entity: leave
	// it out, so the new valuation covers both entities.
	proj := filepath.Join(cfg, "projection.yaml")
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	const own = "  - {name: ifrs17, file: bermuda/ifrs17.yaml}\n"
	if !strings.Contains(string(raw), own) {
		t.Fatalf("the starter's projection.yaml no longer lists %q", own)
	}
	if err := os.WriteFile(proj, []byte(strings.Replace(string(raw), own, "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	e := startServer(t, bin, cfg, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenModel(filepath.Join(cfg, "projection.yaml"))
	})

	// New valuation on IFRS 17 (both legal entities: none is held by
	// another IFRS 17 valuation).
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-valuation")`)
	e.clickSel("#home-new-valuation")
	e.wait(`!!document.querySelector('dialog[aria-label="New valuation"] #new-valuation-name')`)
	e.pick(`dialog[aria-label="New valuation"]`, "IFRS 17")
	e.typeIn("#new-valuation-name", "walk_ifrs")
	e.typeIn("#new-valuation-date", "2026-01-31")
	e.click("dialog", "Create")
	e.wait(`location.hash.startsWith("#/valuation/walk_ifrs/") && !!document.querySelector("#valuation-page")`)
	read := func() string {
		files, _ := filepath.Glob(filepath.Join(cfg, "*", "walk_ifrs.yaml"))
		more, _ := filepath.Glob(filepath.Join(cfg, "walk_ifrs*.yaml"))
		files = append(files, more...)
		if len(files) == 0 {
			t.Fatal("the new valuation's file is not found")
		}
		raw, _ := os.ReadFile(files[0])
		return string(raw)
	}

	scope := func(p string) string { return `input[aria-label="In scope: ` + p + `"]` }
	everyRow := `["` + strings.Join(walk3IFRSProducts, `","`) + `"].every((p) => !!document.querySelector('input[aria-label="In scope: ' + p + '"]'))`
	openLiabilities := func() {
		e.open("/home")
		e.open("/valuation/walk_ifrs/liabilities")
		e.wait(`!!document.querySelector("[data-member-table]")`)
	}
	checked := func() map[string]bool {
		var got map[string]bool
		e.js(`Object.fromEntries(["`+strings.Join(walk3IFRSProducts, `","`)+`"].map((p) => { const i = document.querySelector('input[aria-label="In scope: ' + p + '"]'); return [p, !!i && i.checked]; }))`, &got)
		return got
	}
	turnOut := func(products ...string) {
		for _, p := range products {
			e.wait(`!!document.querySelector('` + scope(p) + `') && document.querySelector('` + scope(p) + `').checked`)
			e.act(`(() => { document.querySelector('` + scope(p) + `').click(); return true; })()`)
			e.wait(`!document.querySelector('` + scope(p) + `').checked`)
		}
		e.save()
		e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.getElementById("valuation-refused")`)
	}

	openLiabilities()
	e.wait(everyRow)

	// Some products out: the Bermuda reinsurer's three.
	turnOut("bm_myga", "bm_fia", "bm_spia")
	e.reload()
	e.wait(`!!document.querySelector("[data-member-table]")`)
	e.wait(everyRow)
	if got := checked(); got["bm_myga"] || got["bm_fia"] || got["bm_spia"] || !got["us_preneed"] || !got["us_term"] {
		t.Fatalf("after switching the Bermuda products out, the switches read %v", got)
	}

	// Every product out.
	turnOut("us_preneed", "us_wl", "us_fda", "us_ulsg", "us_term")
	if text := read(); strings.Count(text, "in_scope: false") != 8 {
		t.Fatalf("every product switched out saved:\n%s", text)
	}
	e.reload()
	e.wait(`!!document.querySelector("[data-member-table]")`)
	var rows int
	e.js(`document.querySelectorAll("[data-member-table] tbody [data-row]").length`, &rows)
	if !e.act(everyRow) {
		t.Fatalf("with every product out of scope, the products' rows are gone after reopening (%d rows)", rows)
	}
	for p, on := range checked() {
		if on {
			t.Errorf("after reopening, %s is shown in scope", p)
		}
	}

	// One back in: bm_spia.
	e.act(`(() => { document.querySelector('` + scope("bm_spia") + `').click(); return true; })()`)
	e.wait(`document.querySelector('` + scope("bm_spia") + `').checked`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.getElementById("valuation-refused")`)
	if text := read(); strings.Count(text, "in_scope: false") != 7 {
		t.Fatalf("bm_spia switched back in saved:\n%s", text)
	}
	openLiabilities()
	e.wait(everyRow)
	got := checked()
	for _, p := range walk3IFRSProducts {
		if got[p] != (p == "bm_spia") {
			t.Errorf("after switching bm_spia back in and reopening, %s reads in scope %v", p, got[p])
		}
	}
	e.noErrors("IFRS 17 products switched out and back in")
}
