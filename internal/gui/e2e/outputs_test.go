//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// runFromPage presses Run on the projection page and waits for the run
// panel to say the run writing to out is done.
func (e *env) runFromPage(out string) {
	e.t.Helper()
	e.open("/projection")
	e.startRun()
	var ok bool
	e.js(`(async (out) => {
		for (let i = 0; i < 600; i++) {
			const b = document.getElementById("runpanel-bar");
			if (b && b.dataset.running === "no") { const a = document.getElementById("runpanel-results"); return !!a && a.getAttribute("href") === "#/outputs/run/" + encodeURIComponent(out); }
			await new Promise(r => setTimeout(r, 500));
		}
		return false;
	})(`+strconv.Quote(out)+`)`, &ok)
	if !ok {
		var log string
		e.js(`document.getElementById("runpanel").textContent + "\n" + (document.getElementById("runpanel-log") || {}).textContent`, &log)
		e.t.Fatalf("the run did not finish:\n%s", log)
	}
}

// outputGroups is Latest run's headed groups and each one's block titles.
const outputGroups = `[...document.querySelectorAll("#main h2")].map((h) => {
	const s = h.closest(".outgroup");
	return [h.textContent].concat(s ? [...s.querySelectorAll("summary strong")].map((x) => x.textContent) : []).join("|");
})`

// Outputs: Latest run (#/outputs/latest, off the bar) lists the summaries
// first, then the whole run, then a block per line (and per scenario after
// a scenario run); before any run it and All runs link to where a run
// starts. All runs lists both output folders newest first, and opening the
// older shows its files, with Outputs › All runs marked on the bar.
func TestOutputsPages(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out1, out2 := filepath.Join(filepath.Dir(e.td), "out"), filepath.Join(filepath.Dir(e.td), "out_scenarios")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out1+"\nlines: [preneed, term]\n"), 0o644)

	e.open("/outputs/latest")
	var text string
	e.js(`document.getElementById("main").textContent`, &text)
	if !strings.Contains(text, "No run yet.") {
		t.Errorf("latest run before any run: %.300s", text)
	}
	var href string
	e.js(`document.querySelector("#main p.muted a").getAttribute("href")`, &href)
	if href != "#/projection" {
		t.Errorf("latest run before any run links to %q", href)
	}
	e.open("/outputs/runs")
	e.js(`document.getElementById("main").textContent + " " + document.querySelector("#main p.muted a").getAttribute("href")`, &text)
	if !strings.Contains(text, "No run yet. Run a projection from Home #/home") {
		t.Errorf("all runs before any run: %.300s", text)
	}

	e.runFromPage(out1)
	e.open("/outputs/latest")
	e.wait(`document.querySelector(".outgroup") !== null`)
	var groups []string
	e.js(outputGroups, &groups)
	if got := strings.Join(groups, " / "); !strings.HasPrefix(got, "Summaries / The whole run / Products|preneed|term") {
		t.Errorf("latest run groups: %s", got)
	}
	e.js(`document.getElementById("main").textContent`, &text)
	if !strings.Contains(text, "Written ") || !strings.Contains(text, out1) {
		t.Errorf("latest run heading: %.300s", text)
	}
	e.screenshot("outputs_latest")

	// A scenario run to another folder.
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out2+"\nlines: [fda]\nscenarios: \"1\"\n"), 0o644)
	e.runFromPage(out2)
	e.open("/outputs/latest")
	e.wait(`document.querySelector(".outgroup") !== null`)
	e.js(outputGroups, &groups)
	if got := strings.Join(groups, " / "); !strings.Contains(got, "Scenarios|Scenario 1") {
		t.Errorf("scenario run groups: %s", got)
	}

	// A newer run beside the configured folders belongs to neither
	// projection. It must not appear or displace the latest badge.
	other := filepath.Join(filepath.Dir(e.td), "unrelated")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "aggregate_summary.csv"), []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/outputs/runs")
	var rows [][]string
	e.js(`[...document.querySelectorAll("table.runs tbody tr")].map((tr) => [...tr.children].map((td) => td.textContent))`, &rows)
	if len(rows) != 2 || rows[0][1] != "e2e_run" || !strings.Contains(rows[0][2], "out_scenarios") || !strings.Contains(rows[0][2], "latest") || !strings.HasPrefix(rows[1][2], "out") || rows[1][3] != "preneed, term" || rows[0][4] != "1" {
		t.Fatalf("all runs: %q", rows)
	}
	e.js(`document.getElementById("main").textContent`, &text)
	if strings.Contains(text, "Each run replaces") {
		t.Error("the one-folder note shows with two folders")
	}
	e.screenshot("outputs_runs")
	e.js(`(async () => { document.querySelectorAll("table.runs tbody tr")[1].children[0].click(); await new Promise(r => setTimeout(r, 300)); return true; })()`, nil)
	e.wait(`location.hash.startsWith("#/outputs/run/") && document.querySelector(".outgroup") !== null`)
	e.js(outputGroups, &groups)
	if got := strings.Join(groups, " / "); !strings.Contains(got, "Products|preneed|term") || strings.Contains(got, "Scenarios") {
		t.Errorf("the older run: %s", got)
	}
	var marked bool
	e.js(`document.querySelector(".menubar .menu.full.active").dataset.menu === "outputs" && !!document.querySelector('.menubar .menu.full [data-item="outputs/runs"][aria-current=page]')`, &marked)
	if !marked {
		t.Error("a results folder does not mark Outputs › All runs")
	}
	e.noErrors("outputs")
}

// After a run with statements, Latest run lists the company's workbook
// first under Summaries as "Financial statements (Excel)"; clicking it shows
// a card, not a text preview, whose Open asks the server to open the
// workbook (the stub opener records it). The server refuses a CSV and a
// workbook outside the outputs with 400.
func TestOutputsWorkbook(t *testing.T) {
	e := newEnv(t)
	run := filepath.Join(e.td, "e2e_run.yaml")
	out := filepath.Join(filepath.Dir(e.td), "out")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\nlines: [preneed]\n"), 0o644)
	e.runFromPage(out)
	e.open("/outputs/latest")
	e.wait(`document.querySelector(".outgroup") !== null`)
	var first string
	e.js(`document.querySelector("#main section.card .outlist a").firstChild.textContent`, &first)
	if first != "Financial statements (Excel)" {
		t.Errorf("first summary %q", first)
	}
	var whole string
	e.js(`[...document.querySelectorAll("#main section.card")][1].textContent`, &whole)
	if strings.Contains(whole, "financial_statements.xlsx") {
		t.Error("the company workbook is listed again under The whole run")
	}
	e.js(`(() => { document.querySelector("#main section.card .outlist a").click(); return true; })()`, nil)
	e.wait(`document.querySelector(".card.workbook") !== null`)
	var card string
	e.js(`document.querySelector(".card.workbook").textContent`, &card)
	if !strings.Contains(card, "financial_statements.xlsx") || !strings.Contains(card, "Opens in the spreadsheet app.") || !strings.Contains(card, "Show in folder") {
		t.Errorf("workbook card: %s", card)
	}
	var pre bool
	e.js(`document.querySelector("#main pre.preview") !== null`, &pre)
	if pre {
		t.Error("the workbook shows as text")
	}
	e.screenshot("outputs_workbook")
	e.js(`(() => { [...document.querySelectorAll(".card.workbook button")].find((b) => b.textContent === "Open").click(); return true; })()`, nil)
	want, _ := filepath.EvalSymlinks(filepath.Join(out, "financial_statements.xlsx"))
	select {
	case got := <-e.opened:
		if got != want {
			t.Errorf("opened %s, want %s", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Open did not ask the server to open the workbook")
	}
	e.wait(`document.querySelector(".card.workbook").textContent.includes("Opened in the spreadsheet app.")`)
	outside := filepath.Join(e.td, "outside.xlsx")
	os.WriteFile(outside, []byte("x"), 0o644)
	var codes []int
	e.js(`(async (paths) => {
		const t = new URLSearchParams(location.search).get("t");
		const out = [];
		for (const path of paths) out.push((await fetch("/api/open", { method: "POST", headers: { "X-Token": t, "Content-Type": "application/json" }, body: JSON.stringify({ path }) })).status);
		return out;
	})(`+"["+strconv.Quote(filepath.Join(out, "income_statement_annual.csv"))+","+strconv.Quote(outside)+"]"+`)`, &codes)
	if len(codes) != 2 || codes[0] != 400 || codes[1] != 400 {
		t.Errorf("a CSV and a workbook outside the outputs: %v, want 400 and 400", codes)
	}
	e.noErrors("outputs workbook")
}
