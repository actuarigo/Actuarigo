//go:build e2e && sweep

package e2e

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// closeWord is a word of a close or its sign-off (CL_overview, "Closes
// stay inside valuations").
var closeWord = regexp.MustCompile(`(?i)\b(closes?|signed|sign off|sign-off)\b`)

// closeWordSweep opens Home, each product's sections, the projection page,
// Outputs (the latest run and the list of runs) and the Tables view, and
// returns, for each, the lines of its main area that say a close word,
// leaving out the elements skip selects (Home's valuation rows).
func (e *env) closeWordSweep(skip string) (found []string, pages int) {
	e.t.Helper()
	seen := map[string]bool{}
	var queue []string
	add := func(routes ...string) {
		for _, r := range routes {
			r = strings.TrimPrefix(r, "#")
			if i := strings.IndexAny(r, "?"); i >= 0 {
				r = r[:i]
			}
			if r != "" && !seen[r] {
				seen[r] = true
				queue = append(queue, r)
			}
		}
	}
	add("/home", "/liabilities/products", "/projection", "/outputs/latest", "/outputs/runs", "/liabilities/tables")
	for len(queue) > 0 {
		route := queue[0]
		queue = queue[1:]
		e.open(route)
		e.quietPage()
		pages++
		var text string
		e.js(`(() => { const m = document.getElementById("main").cloneNode(true); `+
			`for (const x of m.querySelectorAll(`+jsString(skip)+`)) x.remove(); `+
			`document.body.append(m); m.hidden = false; const t = m.innerText; m.remove(); return t; })()`, &text)
		for _, line := range strings.Split(text, "\n") {
			if closeWord.MatchString(filePath.ReplaceAllString(line, "")) {
				found = append(found, route+": "+strings.TrimSpace(line))
			}
		}
		var links []string
		switch {
		case route == "/liabilities/products":
			e.js(`[...document.querySelectorAll('#main a[href^="#/product/"]')].map((a) => a.getAttribute("href"))`, &links)
		case strings.HasPrefix(route, "/product/"):
			name := strings.Split(route, "/")[2]
			e.js(`[...document.querySelectorAll('#main a[href^="#/product/`+name+`/"], #rail a[href^="#/product/`+name+`/"]')].map((a) => a.getAttribute("href"))`, &links)
		case route == "/outputs/runs":
			e.js(`[...document.querySelectorAll('#main a[href^="#/outputs/run/"]')].map((a) => a.getAttribute("href")).slice(0, 3)`, &links)
		}
		add(links...)
	}
	return found, pages
}

// CL5 item 5a, closes stay inside valuations. A model with a product and a
// projection, run, and no valuation: Home, the product's pages, the
// projection page, Outputs and the Tables view say no "close", "signed"
// or "sign off". The same walk on the EBS fixture with a signed close
// finds them only on Home's valuation row, and the valuation's own page
// has them; a run of the fixture's projection after the close was signed
// reads no file under the valuation's closes folder.
func TestCLClosesStayInside(t *testing.T) {
	e, _, cfg := mf1aModel(t, emptyModel(t))
	os.MkdirAll(filepath.Join(cfg, "inforce"), 0o755)
	os.WriteFile(filepath.Join(cfg, "inforce", "t1.csv"), []byte("id,sex,issue_age,issue_date,face\nP1,M,45,2020-03-15,100000\n"), 0o644)
	e.newProductWith("term", "t1", "", []string{"inforce"}, "t1.csv")
	e.open("/home")
	e.wait(`!!document.getElementById("home-new-projection")`)
	e.js(`document.getElementById("home-new-projection").click()`, nil)
	e.wait(`!!document.querySelector("dialog #new-lines")`)
	e.typeIn(`dialog input[aria-label='Name']`, "p1")
	e.click("dialog .dfoot", "Create")
	e.wait(`location.hash === "#/projection/p1" && !!document.getElementById("proj-readback")`)
	e.projGo("dates")
	e.typeIn("#field-valuation_date input", "2026-01-31")
	e.typeIn("#field-horizon_years input", "5")
	e.js(saveClick, nil)
	e.open("/projection/p1")
	e.pressRun()
	found, pages := e.closeWordSweep("#home-valuations")
	t.Logf("a model with no valuation: %d pages", pages)
	if pages < 8 {
		t.Errorf("only %d pages swept", pages)
	}
	for _, f := range found {
		t.Errorf("no valuation: %s", f)
	}
	e.noErrors("a model with no valuation")

	// The EBS fixture, its first close run and signed off.
	f := newReportingFixtureEnv(t, "ebs")
	_, dir := signOffFolder(t, f)
	f.open("/valuation/ebs/results")
	f.wait(`!!document.getElementById("valuation-run")`)
	f.clickSel("#valuation-run")
	f.waitRun(`/^2026-01-31\|Ran /.test(` + cells + `[0])`)
	f.afterRun(`!!document.getElementById("results-sign")`)
	f.clickSel("#results-sign")
	f.wait(`!!document.querySelector("dialog[open] [data-sign-name]")`)
	f.clickSel("dialog[open] .dfoot button.primary")
	f.wait(`!document.querySelector("dialog[open]") && ` + cells + `[0].startsWith("2026-01-31|Signed off")`)
	var page string
	f.js(`document.getElementById("main").innerText`, &page)
	if !closeWord.MatchString(page) {
		t.Errorf("the valuation's Results says no close word:\n%s", page)
	}
	// Home's valuation row says it; nothing else there or elsewhere does.
	f.open("/home")
	f.wait(`document.querySelector('[data-valuation="ebs"] .hfresh')?.textContent === "Signed off"`)
	var row string
	f.js(`document.querySelector('[data-valuation="ebs"]').innerText`, &row)
	if !closeWord.MatchString(row) {
		t.Errorf("Home's valuation row says no close word: %q", row)
	}
	found, pages = f.closeWordSweep("[data-valuation]")
	t.Logf("the EBS fixture with a signed close: %d pages", pages)
	for _, x := range found {
		t.Errorf("EBS fixture, outside the valuation: %s", x)
	}

	// The projection run after the close was signed: nothing it read is
	// under the valuation's closes folder.
	// (A run file of the fixture's projection with its statements, run as
	// the projection page's Run calls it.)
	runFile := filepath.Join(f.td, "cl5_run.yaml")
	os.WriteFile(runFile, []byte("projection: reporting/ebs/projection.yaml\nnonforfeiture: none\nfinancials: reporting/ebs/financials.yaml\nout: cl5_out\n"), 0o644)
	var runErr string
	f.js(`(async () => {
		const {api} = await import('/api.js');
		await api.run({path: `+jsString(runFile)+`, no_save: true});
		for (;;) { await new Promise((r) => setTimeout(r, 300)); const st = await api.runStatus(); if (st.started && !st.running) return st.error || ""; }
	})()`, &runErr)
	if runErr != "" {
		t.Fatalf("the fixture's projection run: %s", runErr)
	}
	closes := filepath.Join(dir, "reporting", "periods")
	if _, err := os.Stat(closes); err != nil {
		t.Fatalf("the valuation's closes folder: %v", err)
	}
	inputs := filepath.Join(f.td, "cl5_out", "run_inputs.csv")
	raw, err := os.ReadFile(inputs)
	if err != nil {
		t.Fatalf("the projection's run: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil || len(rows) < 3 {
		t.Fatalf("run_inputs.csv: %v, %d rows", err, len(rows))
	}
	read := 0
	for _, r := range rows {
		for _, c := range r {
			if filepath.IsAbs(c) {
				read++
				if strings.HasPrefix(filepath.Clean(c), closes+string(filepath.Separator)) {
					t.Errorf("the projection read a close's file: %s", c)
				}
			}
		}
	}
	t.Logf("the projection's run read %d files, none under %s", read, closes)
	if read == 0 {
		t.Errorf("run_inputs.csv names no file:\n%s", raw)
	}
	f.noErrors("the EBS fixture")
}
