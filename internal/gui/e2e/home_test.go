//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// homeProjection is a model of three products: preneed and term, and
// broken, a term product whose assumptions do not load yet.
const homeProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}
  - {name: broken, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_broken.yaml}
`

// Home (SPEC_H1b): the app opens on it, a row per projection; the
// wordmark and the bar's Home link return to it; a projection with an
// incomplete product tags it and cannot run; Run on a row runs that
// projection and the row then shows its run; a product link on a row not
// current makes it current and opens the product; no row says which is
// current, and no page shows a projection chooser; New projection opens
// the new projection's page.
func TestHome(t *testing.T) {
	e := newEnvWith(t, homeProjection)
	os.WriteFile(filepath.Join(e.td, "liability_assumptions_broken.yaml"), []byte("basis_name: broken\nmortality: {table: not_there.csv}\n") /* a table that cannot be found: the one thing that holds a product out (UI02_2a) */, 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	raw, _ := os.ReadFile(run)
	os.WriteFile(run, append(raw, "lines: [preneed, term]\n"...), 0o644)
	out := filepath.Join(filepath.Dir(e.td), "out_p2")
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	os.WriteFile(filepath.Join(e.td, "projections", "p2.yaml"), []byte("projection: ../e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [term]\nout: "+out+"\n"), 0o644)
	os.WriteFile(filepath.Join(e.td, "projections", "p3.yaml"), []byte("projection: ../e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [broken]\nout: "+out+"_p3\n"), 0o644)

	// Opening the app lands on Home: a row each, the current first (nothing
	// says so).
	e.open("")
	e.wait(`location.hash === "#/home" && document.querySelectorAll("article.hrow").length === 3`)
	var rows []string
	e.js(`[...document.querySelectorAll("article.hrow")].map((r) => r.dataset.projection)`, &rows)
	if strings.Join(rows, " ") != "e2e_run p2 p3" {
		t.Errorf("Home's rows %v", rows)
	}
	var marked bool
	e.js(`document.getElementById("homelink").classList.contains("active") && !document.querySelector(".menubar .menu.full.active") && !document.getElementById("projChooser") && !document.querySelector("#strip select")`, &marked)
	if !marked {
		t.Error("on Home the bar does not mark Home alone, or the strip has a projection chooser")
	}
	var current int
	e.js(`[...document.querySelectorAll("article.hrow .tag, article.hrow.current")].filter((x) => x.classList.contains("current") || x.textContent === "current").length`, &current)
	if current != 0 {
		t.Errorf("%d rows or tags say current", current)
	}
	var text string
	e.js(`document.querySelector("article[data-projection='e2e_run']").textContent`, &text)
	for _, want := range []string{"Valued 2026-01-31 · 50 years", "Not run yet", "preneed", "term", "No results yet", "Sensitivities"} {
		if !strings.Contains(text, want) {
			t.Errorf("e2e_run's row has no %q: %q", want, text)
		}
	}
	e.wait(`/record/.test(document.querySelector("article[data-projection='e2e_run'] [data-product='term']").textContent)`)

	// The incomplete product: no chip on it (UI02_2b); its row's Run is
	// disabled and the row says why, in words.
	e.wait(`!!document.querySelector("[data-cant-run='p3']") && document.querySelector("[data-run='p3']").disabled`)
	var chip int
	e.js(`document.querySelectorAll("article[data-projection='p3'] [data-product='broken'] .tag").length`, &chip)
	if chip != 0 {
		t.Errorf("a status chip on the incomplete product: %d", chip)
	}
	var title string
	e.js(`document.querySelector("[data-run='p3']").title`, &title)
	if !strings.HasPrefix(title, "Can't run broken") || strings.Contains(title, "inish") {
		t.Errorf("p3's Run is titled %q", title)
	}
	e.screenshot("home")

	// Run on p2 (not current): it runs p2's run file, and the row shows the run.
	e.wait(`!document.querySelector("[data-run='p2']").disabled`)
	e.js(`document.querySelector("[data-run='p2']").click()`, nil)
	e.wait(`/^Up to date · ran /.test(document.querySelector("article[data-projection='p2'] .hstatus").textContent) && !!document.querySelector("[data-results='p2']")`)
	if _, err := os.Stat(filepath.Join(out, "aggregate_summary.csv")); err != nil {
		t.Errorf("p2's run wrote no summary: %v", err)
	}
	e.js(`document.querySelector("article[data-projection='e2e_run'] .hstatus").textContent`, &text)
	if text != "Not run yet" {
		t.Errorf("e2e_run's status after p2 ran: %q", text)
	}

	// A product link on a row not current: p2 becomes current, and the
	// product opens.
	e.js(`document.querySelector("article[data-projection='p2'] [data-product='term']").click()`, nil)
	e.wait(`location.hash.split("?")[0].split("/").slice(0, 3).join("/") === "#/product/term" && !!document.getElementById("page-title")`)
	if c := e.currentProjection(); c != "p2" {
		t.Errorf("after the product link on p2's row the current projection is %q", c)
	}
	e.open("/outputs/runs")
	var chooser bool
	e.js(`!!document.querySelector("#strip select")`, &chooser)
	if chooser {
		t.Error("All runs has a projection chooser")
	}

	// The wordmark and the Home link return to Home.
	e.js(`document.querySelector(".topbar .brand").click()`, nil)
	e.wait(`location.hash === "#/home" && !!document.querySelector("article.hrow") && document.querySelector("article.hrow").dataset.projection === "p2"`)
	e.open("/liabilities/products")
	e.js(`document.getElementById("homelink").click()`, nil)
	e.wait(`location.hash === "#/home" && document.querySelectorAll("article.hrow").length === 3`)

	// New projection opens the new projection's page; Home has its row.
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p4")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p4" && document.getElementById("crumbs").textContent.startsWith("Home›p4")`)
	e.open("/home")
	e.wait(`document.querySelectorAll("article.hrow").length === 4 && !!document.querySelector("article.hrow[data-projection='p4']")`)
	e.noErrors("home")
}

// A model with no products: Home's rows say so, and "Add your first
// product" opens New product.
func TestHomeEmptyModel(t *testing.T) {
	e := newEnvWith(t, "valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business: []\n")
	e.open("")
	e.wait(`location.hash === "#/home" && !!document.getElementById("home-first-product")`)
	var text string
	e.js(`document.querySelector("article.hrow").textContent`, &text)
	if !strings.Contains(text, "No products yet") {
		t.Errorf("the empty model's row: %q", text)
	}
	e.screenshot("home_empty")
	e.click("#home-first-product", "New product…")
	e.wait(`!!document.querySelector("dialog select[aria-label='Product type']")`)
	e.noErrors("home, empty model")
}

// Out of date on Home (SPEC_H2): Run what's out of date runs the rows that
// need it, naming the one it skips for an incomplete product; after the
// run the row is up to date; a lapse rate saved on the product page makes
// it out of date, naming the assumptions file, with its results marked;
// Run what's out of date brings it back.
func TestHomeOutOfDate(t *testing.T) {
	e := newEnvWith(t, homeProjection)
	os.WriteFile(filepath.Join(e.td, "liability_assumptions_broken.yaml"), []byte("basis_name: broken\nmortality: {table: not_there.csv}\n") /* a table that cannot be found: the one thing that holds a product out (UI02_2a) */, 0o644)
	run := filepath.Join(e.td, "e2e_run.yaml")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [preneed]\nout: "+filepath.Join(filepath.Dir(e.td), "out")+"\n"), 0o644)
	os.MkdirAll(filepath.Join(e.td, "projections"), 0o755)
	os.WriteFile(filepath.Join(e.td, "projections", "p2.yaml"), []byte("projection: ../e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [broken]\nout: "+filepath.Join(filepath.Dir(e.td), "out_p2")+"\n"), 0o644)

	row := func(name string) string { return "article[data-projection='" + name + "']" }
	status := func(name string) string {
		var text string
		e.js(`document.querySelector("`+row(name)+` .hstatus").textContent`, &text)
		return text
	}
	e.open("")
	e.wait(`document.querySelectorAll("article.hrow").length === 2 && !document.getElementById("home-run-queue").disabled`)
	var text string
	e.js(`document.getElementById("home-run-queue").textContent + " | " + document.getElementById("home-skips").textContent + " | " + document.getElementById("home-summary").textContent`, &text)
	if !strings.HasPrefix(text, "Run what's out of date (1) | Skips p2: ") || strings.Contains(text, "inish") || !strings.HasSuffix(text, " | 2 projections · 2 not run yet") {
		t.Errorf("before any run: %q", text)
	}
	if s := status("p2"); s != "Not run yet" {
		t.Errorf("p2 before any run: %q", s)
	}

	// Run what's out of date runs e2e_run, not p2.
	e.clickSel("#home-run-queue")
	e.wait(`document.querySelector("` + row("e2e_run") + ` .hfresh").dataset.state === "up_to_date" && !document.querySelector("[data-stop]")`)
	if s := status("e2e_run"); !strings.HasPrefix(s, "Up to date · ran ") {
		t.Errorf("e2e_run after the run: %q", s)
	}
	if s := status("p2"); s != "Not run yet" {
		t.Errorf("p2, skipped: %q", s)
	}
	e.js(`document.getElementById("home-summary").textContent`, &text)
	if text != "2 projections · 1 not run yet" {
		t.Errorf("the summary after the run: %q", text)
	}
	e.screenshot("home_up_to_date")

	// A lapse rate saved on the product page: out of date, naming the file.
	e.open("/product/preneed?s=field-lapse.rates_by_policy_year")
	e.wait(`!!document.querySelector("[id='field-lapse.rates_by_policy_year']")`)
	e.pasteList("[id='field-lapse.rates_by_policy_year']", "0.02")
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		e.js(`document.getElementById("banners").textContent`, &text)
		t.Fatalf("not saved: %s", text)
	}
	e.open("")
	e.wait(`document.querySelector("` + row("e2e_run") + ` .hfresh").dataset.state === "out_of_date"`)
	if s := status("e2e_run"); s != "Out of date · liability_assumptions.yaml changed (1 of 1 line and the company statements)" {
		t.Errorf("after the lapse rate changed: %q", s)
	}
	e.js(`document.querySelector("`+row("e2e_run")+` .hcard.results").textContent`, &text)
	if !strings.Contains(text, "Results are out of date") || !strings.Contains(text, "Open last results →") {
		t.Errorf("the results card when out of date: %q", text)
	}
	e.screenshot("home_out_of_date")

	// Run what's out of date: up to date again.
	e.wait(`!document.getElementById("home-run-queue").disabled`)
	e.clickSel("#home-run-queue")
	e.wait(`document.querySelector("` + row("e2e_run") + ` .hfresh").dataset.state === "up_to_date" && !document.querySelector("[data-stop]")`)
	e.wait(`document.getElementById("home-run-queue").disabled`)
	e.noErrors("home, out of date")
}

// Run again with nothing changed (with the result store on, as a release
// build has it): the line's results come from the store and its last run
// notes that (lcf_reused, with the key's hash). Home still reads that run
// as up to date: the row says so and Run what's out of date has nothing
// to run, where before it stayed "Run again to track changes" however
// often it was run.
func TestHomeRunAgainReused(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	e := newEnvWith(t, homeProjection)
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: none\nlines: [preneed]\nout: "+out+"\n"), 0o644)

	row := "article[data-projection='e2e_run']"
	state := `document.querySelector("` + row + ` .hfresh")?.dataset.state`
	e.open("")
	e.wait(`!!document.querySelector("[data-run='e2e_run']") && !document.querySelector("[data-run='e2e_run']").disabled`)
	e.clickSel("[data-run='e2e_run']")
	e.wait(state + ` === "up_to_date" && !document.querySelector("[data-stop]")`)

	// Without its record of inputs the run is untracked, as Home showed
	// it after every run before; running again must write one Home reads.
	inputs := filepath.Join(out, "run_inputs.csv")
	if err := os.Remove(inputs); err != nil {
		t.Fatal(err)
	}
	e.open("")
	e.wait(state + ` === "untracked" && !document.querySelector("[data-run='e2e_run']").disabled`)
	e.clickSel("[data-run='e2e_run']")
	e.wait(state + ` === "up_to_date" && !document.querySelector("[data-stop]")`)
	if raw, err := os.ReadFile(inputs); err != nil || !strings.Contains(string(raw), "\nlcf_reused,preneed,") {
		t.Fatalf("the second run reused no line, so this test checks nothing (%v):\n%s", err, raw)
	}
	var text string
	e.js(`document.querySelector("`+row+` .hstatus").textContent + " | " + document.getElementById("home-run-queue").textContent`, &text)
	if !strings.HasPrefix(text, "Up to date · ran ") || !strings.HasSuffix(text, " | Projections are up to date") {
		t.Errorf("after running again with nothing changed: %q", text)
	}
	e.noErrors("home, run again reused")
}

// A table edit alone must put the run back in Home's queue. Both
// layouts use tables relative to the format, not the run file.
func TestHomeMappingTables(t *testing.T) {
	dir := t.TempDir()
	copyInputs(t, filepath.Join(dir, "testdata"), filepath.Join(dir, "tables"))
	model := filepath.Join(dir, "testdata", "earned_portfolio")
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(model, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	replace := func(name, old, new string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(model, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), old) {
			t.Fatalf("%s missing %s", name, old)
		}
		write(name, strings.Replace(string(raw), old, new, 1))
	}
	replace("formats/assets/starter_bonds.yaml", "{column: default_rate}", "{from_table: ../../assets/defaults.csv}")
	replace("iul_inforce_layout.yaml", "{column: face}", "{from_table: faces.csv}")
	write("assets/defaults.csv", "rating,value\nAAA,0\nAA,0\nA,0.0005\nBBB,0.003\nBB,0.005\n")
	write("faces.csv", "plan_code,value\nIUL1,250000\n")
	write("other.csv", "rating,value\nA,0.01\n")
	write("e2e_run.yaml", "projection: projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nstrategy: starter_fixed\nout: "+filepath.Join(dir, "out")+"\n")
	e := startStarter(t, model)
	state := `document.querySelector("article[data-projection='e2e_run'] .hfresh")?.dataset.state`
	current := func() { e.wait(state + ` === "up_to_date" && !document.querySelector("[data-stop]")`) }
	stale := func(reason string) {
		t.Helper()
		e.open("")
		e.wait(state + ` === "out_of_date"`)
		var status string
		e.js(`document.querySelector("article[data-projection='e2e_run'] .hstatus").textContent`, &status)
		if !strings.Contains(status, reason) {
			t.Fatalf("want %s, got %s", reason, status)
		}
	}
	e.open("")
	e.wait(`document.querySelector("[data-run='e2e_run']")?.disabled === false`)
	e.clickSel("[data-run='e2e_run']")
	current()
	replace("other.csv", "0.01", "0.5")
	e.open("")
	current()
	for _, edit := range []struct{ file, old, new string }{
		{"assets/defaults.csv", "0.0005", "0.05"},
		{"faces.csv", "250000", "300000"},
	} {
		replace(edit.file, edit.old, edit.new)
		stale(edit.file + " changed")
		e.wait(`!document.getElementById("home-run-queue").disabled`)
		e.clickSel("#home-run-queue")
		current()
		raw, err := os.ReadFile(filepath.Join(model, edit.file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(model, edit.file)); err != nil {
			t.Fatal(err)
		}
		stale(edit.file + " removed")
		write(edit.file, string(raw))
		e.open("")
		current()
	}
	e.noErrors("mapping tables")
}
